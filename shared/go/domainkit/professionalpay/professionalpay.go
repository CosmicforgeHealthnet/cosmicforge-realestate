// Package professionalpay is how a payer's own service pays a professional
// charge. Professional Services owns the invoice and the beneficiary
// authority; the payer's service locks the quote, starts the collection and
// allocates it; Payment alone holds money and decides whether it arrived.
package professionalpay

import (
	"context"
	"net/http"
	"net/mail"
	"slices"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Policy selectors of professional work and of the platform's own plans.
const (
	PolicyKey    = "PROFESSIONAL_SERVICE"
	ContractType = "PROFESSIONAL_MANDATE"
	Product      = "PROFESSIONAL_WORK"

	PlanComponent    = "SUBSCRIPTION"
	PlanPolicyKey    = "PROMOTION_SUBSCRIPTION"
	PlanContractType = "PROFESSIONAL_SUBSCRIPTION"
	PlanProduct      = "WORKSPACE_PLAN"
)

// Terms are what Professional Services answers for one approved charge. The
// charge id is also the Payment quote id: one charge can be locked once.
type Terms struct {
	Charge    ids.ID    `json:"charge_id"`
	Invoice   ids.ID    `json:"invoice_id"`
	Number    string    `json:"invoice_number"`
	Mandate   ids.ID    `json:"mandate_id"`
	Agreement string    `json:"agreement_digest"`
	Component string    `json:"component"`
	Amount    int64     `json:"amount_minor"`
	Currency  string    `json:"currency"`
	Country   string    `json:"country"`
	Digest    string    `json:"digest"`
	Authority ids.ID    `json:"authority_id"`
	Expires   time.Time `json:"expires_at"`
}

// plan is a fee owed to the platform. It names no beneficiary.
func (t Terms) plan() bool { return t.Component == PlanComponent }

func (t Terms) business() string {
	if t.plan() {
		return "professional-subscription:" + t.Charge.String()
	}
	return BusinessRef(t.Charge)
}

func (t Terms) policyKey() string {
	if t.plan() {
		return PlanPolicyKey
	}
	return PolicyKey
}

// BusinessRef ties the quote, the authority and the payout to the charge.
func BusinessRef(charge ids.ID) string { return "professional-charge:" + charge.String() }

// Payer is the signed-in user of the payer's service.
type Payer struct {
	Domain       platform.Domain
	Account      ids.ID
	Organization ids.ID // the sponsoring company, for a business payer
	Type         string // BUYER, OWNER, BUSINESS, PROFESSIONAL or PROFESSIONAL_FIRM
	Wallet       ids.ID
	Email        string
}

func (p Payer) party() string {
	if !p.Organization.IsZero() {
		return string(p.Domain) + ":" + p.Organization.String()
	}
	return string(p.Domain) + ":" + p.Account.String()
}

func (p Payer) context(ctx context.Context) context.Context {
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(p.Domain), ID: p.Account})
	if !p.Organization.IsZero() {
		ctx = requestcontext.WithOrganization(ctx, p.Organization)
	}
	return ctx
}

type policy struct {
	ID              ids.ID   `json:"policy_id"`
	Version         string   `json:"version"`
	Schedules       []string `json:"schedules"`
	RequiresCustody bool     `json:"requires_custody"`
	CommissionBPS   int      `json:"owner_commission_bps"`
}

// net is the professional's share. Payment itself posts the commission of
// its policy and refuses any other share; a recharged expense carries none.
func (p policy) net(t Terms) (int64, error) {
	if t.Component == "EXPENSE" {
		return t.Amount, nil
	}
	fee, err := money.Rate{BPS: p.CommissionBPS, Rounding: "DOWN"}.Apply(t.Amount)
	return t.Amount - fee, err
}

// Checkout is a started collection.
type Checkout struct {
	Intent   ids.ID `json:"intent_id"`
	Wallet   ids.ID `json:"wallet_id"`
	State    string `json:"state"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
	URL      string `json:"checkout_url,omitempty"`
}

// Receipt is what Payment confirms about a collection.
type Receipt struct {
	Intent     ids.ID `json:"intent_id"`
	Collection string `json:"collection_state"`
	Settlement string `json:"settlement_state"`
	Funded     bool   `json:"funding_confirmed"`
	Review     bool   `json:"remedy_review_required"`
	Refunded   int64  `json:"refunded_minor"`
	Pending    int64  `json:"refund_pending_minor"`
	Reversed   int64  `json:"reversed_minor"`
	Allocation ids.ID `json:"allocation_id"`
}

// Failed reports a collection that Payment settled as unsuccessful.
func (r Receipt) Failed() bool {
	return slices.Contains([]string{"VERIFIED_FAILURE", "CANCELLED"}, r.Collection)
}

func changed() error {
	return apperrors.Conflict("PAYMENT_CONTEXT_CHANGED", "Payment answered for different terms. Nothing was paid; reload and try again.")
}

func post[T any](ctx context.Context, c *httpx.Client, path, key string, body any) (T, error) {
	var out struct{ Data T }
	err := c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1" + path, IdempotencyKey: key, Body: body}, &out)
	if err != nil {
		return out.Data, httpx.ToAppError(err)
	}
	return out.Data, nil
}

func resolve(ctx context.Context, pay *httpx.Client, t Terms, now time.Time) (policy, error) {
	contract, product := ContractType, Product
	if t.plan() {
		contract, product = PlanContractType, PlanProduct
	}
	p, err := post[policy](ctx, pay, "/financial-policies/resolve", "professional-policy-"+t.Charge.String(), map[string]any{"policy_key": t.policyKey(), "jurisdiction": t.Country, "currency": t.Currency, "contract_type": contract, "product": product, "effective_at": now.UTC()})
	if err == nil && (p.ID.IsZero() || p.Version == "") {
		err = changed()
	}
	return p, err
}

// Start locks the exact charge and starts its collection. Repeating it
// returns the same collection: the quote and every key derive from the
// charge, so a lost answer never collects twice.
func Start(ctx context.Context, pay *httpx.Client, t Terms, by Payer, now time.Time) (Checkout, error) {
	if pay == nil {
		return Checkout{}, apperrors.Unavailable("Payment is not configured.")
	}
	if a, err := mail.ParseAddress(by.Email); err != nil || a.Address != by.Email {
		return Checkout{}, apperrors.Unprocessable("EMAIL_REQUIRED", "A receipt email is required.")
	}
	if t.Amount <= 0 || t.Charge.ValidateV7() != nil || t.Authority.IsZero() != t.plan() || len(t.Digest) != 64 || !t.Expires.After(now) {
		return Checkout{}, changed()
	}
	ctx = by.context(ctx)
	p, err := resolve(ctx, pay, t, now)
	if err != nil {
		return Checkout{}, err
	}
	party := by.party()
	component := map[string]any{"component_ref": "work", "kind": t.Component, "amount_minor": t.Amount, "payer_ref": party, "recurrence": "ONE_TIME"}
	if !t.plan() {
		component["beneficiary_authority_id"] = t.Authority
	}
	quote := map[string]any{"quote_id": t.Charge, "domain": by.Domain, "business_ref": t.business(), "payer_wallet_id": by.Wallet, "payer_type": by.Type, "payer_consent_ref": "professional-approval:" + t.Digest, "legal_party_ref": party,
		"quote_version": t.Digest, "agreement_ref": t.Mandate.String(), "agreement_version": t.Agreement, "policy_id": p.ID, "currency": t.Currency, "jurisdiction": t.Country, "schedule": "ONE_TIME", "amount_minor": t.Amount, "expires_at": t.Expires.UTC(),
		"components": []any{component}}
	locked, err := post[struct {
		ID     ids.ID `json:"quote_id"`
		Amount int64  `json:"amount_minor"`
	}](ctx, pay, "/locked-quotes", "professional-quote-"+t.Charge.String(), quote)
	if err != nil {
		return Checkout{}, err
	}
	if locked.ID != t.Charge || locked.Amount != t.Amount {
		return Checkout{}, changed()
	}
	out, err := post[Checkout](ctx, pay, "/payment-intents", "professional-collect-"+t.Charge.String(), map[string]any{"locked_quote_id": t.Charge, "wallet_id": by.Wallet, "amount_minor": t.Amount, "currency": t.Currency, "country": t.Country, "category": t.policyKey(),
		"evidence_ref": t.Digest, "policy_version": p.Version, "requires_custody": p.RequiresCustody, "required_liquidity_minor": 0, "email": by.Email})
	if err == nil && (out.Intent.ValidateV7() != nil || out.Wallet != by.Wallet || out.Amount != t.Amount || out.Currency != t.Currency || out.State == "") {
		return Checkout{}, changed()
	}
	return out, err
}

func read(ctx context.Context, pay *httpx.Client, t Terms) (Receipt, error) {
	var out struct {
		Data struct {
			Receipt
			Quote struct {
				ID       ids.ID `json:"quote_id"`
				Business string `json:"business_ref"`
				Amount   int64  `json:"amount_minor"`
				Currency string `json:"currency"`
				Version  string `json:"quote_version"`
			} `json:"quote"`
			Allocations []struct {
				ID      ids.ID `json:"allocation_id"`
				Quote   ids.ID `json:"quote_id"`
				Version int    `json:"version"`
			} `json:"allocations"`
		} `json:"data"`
	}
	if err := pay.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/locked-quotes/" + t.Charge.String() + "/receipt"}, &out); err != nil {
		return Receipt{}, httpx.ToAppError(err)
	}
	q, r := out.Data.Quote, out.Data.Receipt
	if q.ID != t.Charge || q.Business != t.business() || q.Amount != t.Amount || q.Currency != t.Currency || q.Version != t.Digest {
		return Receipt{}, changed()
	}
	r.Allocation = ids.Nil
	best := 0
	for _, a := range out.Data.Allocations {
		if a.Quote == t.Charge && a.Version > best {
			best, r.Allocation = a.Version, a.ID
		}
	}
	return r, nil
}

// Sync reads the collection and, once Payment confirms it, allocates the
// professional's share to the authority of this charge, once.
func Sync(ctx context.Context, pay *httpx.Client, t Terms, by Payer, now time.Time) (Receipt, error) {
	if pay == nil {
		return Receipt{}, apperrors.Unavailable("Payment is not configured.")
	}
	ctx = by.context(ctx)
	r, err := read(ctx, pay, t)
	if err != nil || !r.Allocation.IsZero() || r.Collection != "VERIFIED_SUCCESS" || !r.Funded || r.Review || r.Refunded+r.Pending+r.Reversed != 0 {
		return r, err
	}
	p, err := resolve(ctx, pay, t, now)
	if err != nil {
		return r, err
	}
	lines := []any{}
	if !t.plan() {
		net, err := p.net(t)
		if err != nil {
			return r, err
		}
		lines = append(lines, map[string]any{"authority_id": t.Authority, "component_ref": "work", "kind": "BENEFICIARY", "amount_minor": net, "currency": t.Currency})
	}
	_, submitted := post[struct{}](ctx, pay, "/allocations", "professional-allocation-"+t.Charge.String(), map[string]any{"intent_id": r.Intent, "version": 1, "lines": lines})
	if r, err = read(ctx, pay, t); err == nil && r.Allocation.IsZero() && submitted != nil {
		err = submitted
	}
	return r, err
}

// Commission is the platform's share that Payment's policy sets.
type Commission struct {
	PolicyID ids.ID `json:"policy_id"`
	Version  string `json:"version"`
	BPS      int    `json:"commission_bps"`
}

// CurrentCommission reads the policy that a new professional charge would get.
func CurrentCommission(ctx context.Context, pay *httpx.Client, country, currency string, now time.Time) (Commission, error) {
	if pay == nil {
		return Commission{}, apperrors.Unavailable("Payment is not configured.")
	}
	p, err := resolve(ctx, pay, Terms{Charge: ids.New(), Country: country, Currency: currency}, now)
	return Commission{p.ID, p.Version, p.CommissionBPS}, err
}
