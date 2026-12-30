// Package projectcharge asks Payment to collect, set aside and release one
// approved charge of a building project. Whoever acts for the payer calls it:
// the origins of Property Operations for owners and companies, Marketplace
// for customers. It approves nothing itself.
package projectcharge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/mail"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Changed says that the approval no longer matches what it was given for.
func Changed() error {
	return apperrors.Conflict("PROJECT_CHARGE_CHANGED", "Refresh the exact project payable, phase and payment authorization.")
}

// Unavailable says that Payment cannot be reached.
func Unavailable() error {
	return apperrors.Unavailable("The project payment service is unavailable. Retry with the same charge reference.")
}

type component struct {
	Ref        string  `json:"component_ref"`
	Kind       string  `json:"kind"`
	Amount     int64   `json:"amount_minor"`
	Fee        int64   `json:"fee_minor"`
	Payer      string  `json:"payer_ref"`
	Recurrence string  `json:"recurrence"`
	Authority  *ids.ID `json:"beneficiary_authority_id,omitempty"`
	Category   string  `json:"category_key,omitempty"`
	TaxBase    string  `json:"tax_base_ref,omitempty"`
}

type quote struct {
	Project    domainkit.ProjectCharge `json:"project"`
	ID         ids.ID                  `json:"quote_id"`
	Domain     platform.Domain         `json:"domain"`
	Business   string                  `json:"business_ref"`
	Wallet     ids.ID                  `json:"payer_wallet_id"`
	Payer      string                  `json:"payer_type"`
	Consent    string                  `json:"payer_consent_ref"`
	Party      string                  `json:"legal_party_ref"`
	Version    string                  `json:"quote_version"`
	Agreement  string                  `json:"agreement_ref"`
	Revision   string                  `json:"agreement_version"`
	Policy     ids.ID                  `json:"policy_id"`
	Currency   string                  `json:"currency"`
	Country    string                  `json:"jurisdiction"`
	Schedule   string                  `json:"schedule"`
	Amount     int64                   `json:"amount_minor"`
	Components []component             `json:"components"`
	Expires    time.Time               `json:"expires_at"`
}

type Checkout struct {
	Intent   ids.ID `json:"intent_id"`
	Wallet   ids.ID `json:"wallet_id"`
	State    string `json:"state"`
	Amount   int64  `json:"amount_minor"`
	Currency string `json:"currency"`
	URL      string `json:"checkout_url,omitempty"`
}

type AllocationLine struct {
	ID        ids.ID `json:"line_id"`
	Authority ids.ID `json:"authority_id"`
	Component string `json:"component_ref"`
	Kind      string `json:"kind"`
	Amount    int64  `json:"amount_minor"`
	Released  int64  `json:"released_minor"`
}

type Allocation struct {
	ID      ids.ID           `json:"allocation_id"`
	Quote   ids.ID           `json:"quote_id"`
	Intent  ids.ID           `json:"intent_id"`
	Policy  ids.ID           `json:"policy_id"`
	Version int              `json:"version"`
	Lines   []AllocationLine `json:"lines"`
}

type Receipt struct {
	Intent     ids.ID          `json:"intent_id"`
	Collection string          `json:"collection_state"`
	Settlement string          `json:"settlement_state"`
	Funded     bool            `json:"funding_confirmed"`
	Review     bool            `json:"remedy_review_required"`
	Refunded   int64           `json:"refunded_minor"`
	Reversed   int64           `json:"reversed_minor"`
	Pending    int64           `json:"refund_pending_minor"`
	Allocation *Allocation     `json:"allocation,omitempty"`
	External   json.RawMessage `json:"external,omitempty"`
}

type ExternalReference struct {
	Provider  ids.ID `json:"provider_account_id"`
	Reference string `json:"reference"`
}

func paymentContext(ctx context.Context, c domainkit.ProjectCharge) (context.Context, error) {
	actor := requestcontext.From(ctx).Actor
	if actor.Domain != string(c.Source) || actor.ID != c.Actor {
		return ctx, Changed()
	}
	if c.Source == platform.DomainBusinessOperations {
		ctx = requestcontext.WithOrganization(ctx, c.Sponsor)
	}
	return ctx, nil
}

func paymentQuote(c domainkit.ProjectCharge) quote {
	payer, kind := "OWNER", "GOODS"
	switch c.Source {
	case platform.DomainBusinessOperations:
		payer = "BUSINESS"
	case platform.DomainMarketplace:
		payer = "CUSTOMER"
	}
	category := c.Payable.Category
	if c.Payable.Kind == domainkit.ProjectTrade {
		kind, category = "MILESTONE", ""
	}
	party := string(c.Source) + ":" + c.Sponsor.String()
	q := quote{Project: c, ID: c.ID, Domain: c.Source, Business: c.BusinessRef(), Wallet: c.PayerWallet, Payer: payer,
		Consent: c.ConsentRef(), Party: party, Version: c.Digest, Agreement: c.Payable.Reference.String(), Revision: c.Payable.EvidenceDigest,
		Policy: c.Policy, Currency: c.Payable.Currency, Country: "NG", Schedule: "ONE_TIME", Amount: c.Amount, Expires: c.Expires.UTC()}
	if c.Phase == "DEPOSIT" {
		q.Components = []component{{Ref: "deposit", Kind: "DEPOSIT", Amount: c.Amount, Payer: party, Recurrence: "REFUNDABLE_DEPOSIT"}}
		return q
	}
	q.Components = []component{{Ref: "payee", Kind: kind, Amount: c.Amount - c.Tax, Fee: c.Fee, Payer: party, Recurrence: "ONE_TIME", Authority: &c.ID, Category: category}}
	if c.Mode == domainkit.ProjectExternal {
		q.Components[0].Authority = nil
	}
	if c.Tax > 0 {
		q.Components = append(q.Components, component{Ref: "tax", Kind: "TAX", Amount: c.Tax, Payer: party, Recurrence: "TAX", TaxBase: "payee"})
	}
	return q
}

func lockQuote(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge, now time.Time) (context.Context, quote, error) {
	q := paymentQuote(c)
	if pay == nil {
		return ctx, q, Unavailable()
	}
	if !c.Valid(now) {
		return ctx, q, Changed()
	}
	ctx, err := paymentContext(ctx, c)
	if err != nil {
		return ctx, q, err
	}
	locked, err := post[quote](ctx, pay, "/internal/v1/locked-quotes", "project-quote-"+c.ID.String(), q)
	if err == nil && !reflect.DeepEqual(locked, q) {
		err = Changed()
	}
	return ctx, q, err
}

func Start(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge, email string, now time.Time) (Checkout, error) {
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || c.Mode != domainkit.ProjectInApp {
		return Checkout{}, Changed()
	}
	ctx, q, err := lockQuote(ctx, pay, c, now)
	if err != nil {
		return Checkout{}, err
	}
	category := "VENDOR_GOODS"
	if c.Payable.Kind == domainkit.ProjectTrade {
		category = "ARTISAN_TRADE"
	}
	in := map[string]any{"locked_quote_id": q.ID, "wallet_id": q.Wallet, "amount_minor": q.Amount, "currency": q.Currency,
		"country": q.Country, "category": category, "evidence_ref": q.Version, "policy_version": c.PolicyVersion,
		"requires_custody": c.RequiresCustody, "required_liquidity_minor": 0, "email": email}
	out, err := post[Checkout](ctx, pay, "/internal/v1/payment-intents", "project-collect-"+q.ID.String(), in)
	if err == nil && (out.Intent.ValidateV7() != nil || out.Wallet != q.Wallet || out.Amount != q.Amount || out.Currency != q.Currency || out.State == "") {
		return Checkout{}, Changed()
	}
	return out, err
}

func RecordExternal(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge, in ExternalReference, now time.Time) (json.RawMessage, error) {
	if c.Mode != domainkit.ProjectExternal || c.Phase == "DEPOSIT" || in.Provider.ValidateV7() != nil || len(in.Reference) < 3 || len(in.Reference) > 160 {
		return nil, Changed()
	}
	ctx, q, err := lockQuote(ctx, pay, c, now)
	if err != nil {
		return nil, err
	}
	return post[json.RawMessage](ctx, pay, "/internal/v1/project-external-records", "project-external:"+q.ID.String(),
		map[string]any{"quote_id": q.ID, "provider_account_id": in.Provider, "reference": in.Reference})
}

func ReadReceipt(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge) (Receipt, error) {
	var result struct {
		Data struct {
			Receipt
			Quote       quote        `json:"quote"`
			Allocations []Allocation `json:"allocations"`
		} `json:"data"`
	}
	if pay == nil {
		return Receipt{}, Unavailable()
	}
	ctx, err := paymentContext(ctx, c)
	if err != nil {
		return Receipt{}, err
	}
	path := "/internal/v1/locked-quotes/" + c.ID.String() + "/receipt"
	if err = pay.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path}, &result); err != nil {
		return Receipt{}, httpx.ToAppError(err)
	}
	r := result.Data.Receipt
	if !reflect.DeepEqual(result.Data.Quote, paymentQuote(c)) || r.Refunded < 0 || r.Reversed < 0 || r.Pending < 0 || r.Refunded > c.Amount || r.Reversed > c.Amount || r.Pending > c.Amount {
		return Receipt{}, Changed()
	}
	for _, a := range result.Data.Allocations {
		if a.ID.ValidateV7() != nil || a.Quote != c.ID || a.Intent != r.Intent || a.Policy != c.Policy || a.Version < 1 {
			return Receipt{}, Changed()
		}
		if r.Allocation == nil || a.Version > r.Allocation.Version {
			r.Allocation = &a
		}
	}
	return r, nil
}

func Allocate(ctx context.Context, pay *httpx.Client, c domainkit.ProjectCharge) (Receipt, error) {
	r, err := ReadReceipt(ctx, pay, c)
	if err != nil || r.Allocation != nil {
		return r, err
	}
	if c.Mode != domainkit.ProjectInApp || r.Intent.ValidateV7() != nil || r.Collection != "VERIFIED_SUCCESS" || !r.Funded || r.Review || r.Refunded != 0 || r.Reversed != 0 || r.Pending != 0 {
		return r, Changed()
	}
	ctx, err = paymentContext(ctx, c)
	if err != nil {
		return Receipt{}, err
	}
	lines := []any{}
	if c.Phase != "DEPOSIT" {
		lines = append(lines, map[string]any{"authority_id": c.ID, "component_ref": "payee", "kind": "BENEFICIARY", "amount_minor": c.Amount - c.Tax - c.Fee, "currency": c.Payable.Currency})
	}
	_, submitted := post[Allocation](ctx, pay, "/internal/v1/allocations", "project-allocation-"+c.ID.String(),
		map[string]any{"intent_id": r.Intent, "version": 1, "lines": lines})
	r, err = ReadReceipt(ctx, pay, c)
	if err == nil && r.Allocation == nil {
		if submitted != nil {
			return r, submitted
		}
		return r, Changed()
	}
	return r, err
}

func post[T any](ctx context.Context, client *httpx.Client, path, key string, body any) (T, error) {
	var result struct{ Data T }
	err := client.Do(ctx, httpx.Request{Method: http.MethodPost, Path: path, IdempotencyKey: key, Body: body}, &result)
	if err != nil {
		return result.Data, httpx.ToAppError(err)
	}
	return result.Data, nil
}
