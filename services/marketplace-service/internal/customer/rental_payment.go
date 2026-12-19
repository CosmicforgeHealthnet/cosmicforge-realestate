package customer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type rentalReview struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
	Policy  ids.ID `json:"policy_id"`
	Amount  int64  `json:"amount_minor"`
}
type rentalPaymentPlan struct {
	rentalReview
	Rent     int64     `json:"rent_minor"`
	Deposit  int64     `json:"deposit_minor"`
	Tax      int64     `json:"tax_minor"`
	Fee      int64     `json:"vendor_fee_minor"`
	Currency string    `json:"currency"`
	Expires  time.Time `json:"expires_at"`
}

func (s *svc) ownRental(ctx context.Context, id ids.ID) (domainkit.Rental, error) {
	var response struct{ Data domainkit.Rental }
	if s.deps.Payment == nil || s.deps.Artisans == nil {
		return response.Data, apperrors.Unavailable("Rental checkout unavailable.")
	}
	if err := s.sourceRead(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/rentals/" + id.String()}, &response, "rentals"); err != nil {
		return response.Data, httpx.ToAppError(err)
	}
	b := response.Data
	if b.ID != id || b.Terms.ID != id || b.Terms.Digest() != b.Digest || b.Terms.Currency != "NGN" || b.Terms.Rent <= 0 || b.Terms.Rent > 9000000000000000 || b.Terms.Deposit < 0 || b.Terms.Deposit > 9000000000000000 || !b.EarningsReady || b.Extension != nil {
		return b, checkoutChanged()
	}
	return b, nil
}
func (s *svc) rentalPlan(ctx context.Context, b domainkit.Rental) (rentalPaymentPlan, goodsPolicy, error) {
	var plan rentalPaymentPlan
	var p goodsPolicy
	unavailable := apperrors.Unavailable("Approved rental tax and fee terms are unavailable.")
	if b.State != "HELD" && b.State != "PAYMENT_PENDING" || !b.Expires.After(s.rt.Now()) {
		return plan, p, checkoutChanged()
	}
	e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": "VENDOR_RENTAL", "currency": "NGN", "jurisdiction": "NG", "contract_type": "EQUIPMENT", "product": "RENTAL", "effective_at": s.rt.Now().UTC()}}, &p)
	if e != nil || p.ID.ValidateV7() != nil || !p.Active || p.Key != "VENDOR_RENTAL" || p.Currency != "NGN" || p.Jurisdiction != "NG" || p.Contract != "EQUIPMENT" || p.Product != "RENTAL" || p.Version == "" || !slices.Contains(p.Schedules, "ONE_TIME") || p.From.IsZero() || p.From.After(s.rt.Now()) || len(p.Taxes) != 1 || len(p.Fees) > 1 {
		return plan, p, unavailable
	}
	plan.Version = b.Version
	if b.State == "PAYMENT_PENDING" {
		plan.Version--
	}
	plan.Digest = b.Digest
	plan.Policy = p.ID
	plan.Rent = b.Terms.Rent
	plan.Deposit = b.Terms.Deposit
	plan.Currency = "NGN"
	plan.Expires = b.Expires.UTC()
	if p.Until != nil && p.Until.Before(plan.Expires) {
		plan.Expires = p.Until.UTC()
	}
	tax := p.Taxes[0]
	if tax.Component != "RENTAL" || tax.Bearer != "PAYER" || tax.Base != "COMPONENT_GROSS" || !plan.Expires.After(s.rt.Now()) {
		return plan, p, unavailable
	}
	plan.Tax, e = tax.Rate.Apply(plan.Rent)
	if e != nil || plan.Tax < 0 || plan.Tax > 9000000000000000 {
		return plan, p, unavailable
	}
	if len(p.Fees) == 1 {
		fee := p.Fees[0]
		if fee.Component != "RENTAL" || fee.Bearer != "BENEFICIARY" || fee.Base != "COMPONENT_GROSS" {
			return plan, p, unavailable
		}
		plan.Fee, e = fee.Rate.Apply(plan.Rent)
		if e != nil || plan.Fee < 0 || plan.Fee >= plan.Rent {
			return plan, p, unavailable
		}
	}
	plan.Amount = plan.Rent + plan.Tax + plan.Deposit
	return plan, p, nil
}

func (s *svc) rentalPrice(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	b, err := s.ownRental(r.Context(), id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	plan, _, err := s.rentalPlan(r.Context(), b)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, plan)
}

func (s *svc) beginRentalPayment(ctx context.Context, b domainkit.Rental, in rentalReview) error {
	plan, p, e := s.rentalPlan(ctx, b)
	if e != nil {
		return e
	}
	if plan.rentalReview != in {
		return checkoutChanged()
	}
	buyer := domainkit.ActorID(ctx)
	var email string
	if e = s.rt.Pool.QueryRow(ctx, "SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE'", buyer).Scan(&email); e != nil {
		return e
	}
	var wallet struct {
		ID       ids.ID `json:"wallet_id"`
		Domain   string `json:"domain"`
		Currency string `json:"currency"`
		State    string `json:"state"`
		Entity   string `json:"legal_entity"`
	}
	e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/wallets/ensure", IdempotencyKey: "customer-" + buyer.String(), Body: map[string]any{"domain": "marketplace", "account_id": buyer, "role": "CUSTOMER", "party_kind": "PERSON", "currency": "NGN", "legal_entity": s.deps.LegalEntity, "registration_ref": "marketplace-account:" + buyer.String()}}, &wallet)
	if e != nil {
		return httpx.ToAppError(e)
	}
	if wallet.ID.ValidateV7() != nil || wallet.Domain != "marketplace" || wallet.Currency != "NGN" || wallet.State != "ACTIVE" || wallet.Entity != s.deps.LegalEntity {
		return checkoutChanged()
	}
	ref := b.ID.String()
	q := commercePaymentQuote{ID: b.ID, Expires: plan.Expires, Domain: "marketplace", Business: "rental:" + ref, Wallet: wallet.ID, Type: "CUSTOMER", Consent: "rental:" + ref + ":" + b.Digest, Party: "marketplace:" + buyer.String(), Digest: b.Digest, Agreement: ref, AgreementVersion: b.Digest, Policy: p.ID, Currency: "NGN", Country: "NG", Schedule: "ONE_TIME", Amount: plan.Amount}
	q.Lines = []commercePaymentLine{{Ref: "rent", Kind: "RENTAL", Amount: plan.Rent, Fee: plan.Fee, Authority: &b.ID, Payer: q.Party, Recurrence: "ONE_TIME"}}
	if plan.Tax > 0 {
		q.Lines = append(q.Lines, commercePaymentLine{Ref: "tax-rent", TaxBase: "rent", Kind: "TAX", Amount: plan.Tax, Payer: q.Party, Recurrence: "TAX"})
	}
	if plan.Deposit > 0 {
		q.Lines = append(q.Lines, commercePaymentLine{Ref: "deposit", Kind: "DEPOSIT", Amount: plan.Deposit, Payer: q.Party, Recurrence: "REFUNDABLE_DEPOSIT"})
	}
	var locked commercePaymentQuote
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/locked-quotes", Body: q, IdempotencyKey: "rental-" + ref}, &locked); e != nil {
		return httpx.ToAppError(e)
	}
	if !reflect.DeepEqual(q, locked) {
		return checkoutChanged()
	}
	// Payment initiation is forbidden until Provider has durably fenced this
	// exact serial against expiry, reallocation, maintenance and cancellation.
	if b.State == "HELD" {
		var auth struct{ Data domainkit.Rental }
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/rentals/" + ref + "/authorize", Body: domainkit.RentalInput{Version: b.Version, Digest: b.Digest, Payment: &b.ID}, IdempotencyKey: "rental-auth-" + ref}, &auth)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if auth.Data.ID != b.ID || auth.Data.State != "PAYMENT_PENDING" || auth.Data.Version != b.Version+1 || auth.Data.Digest != b.Digest {
			return checkoutChanged()
		}
	}
	e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: "rental-" + ref, Body: map[string]any{"locked_quote_id": b.ID, "wallet_id": q.Wallet, "amount_minor": q.Amount, "currency": "NGN", "country": "NG", "category": "VENDOR_RENTAL", "evidence_ref": q.Digest, "policy_version": p.Version, "email": email, "requires_custody": p.Custody}}, nil)
	if e != nil {
		return httpx.ToAppError(e)
	}
	return nil
}

// Every readback is checked against the signed rental and delegated buyer.
// A refundable deposit cannot become a vendor allocation or a fee.
func rentalReceiptMatches(q commercePaymentQuote, b domainkit.Rental, buyer ids.ID) bool {
	ref := b.ID.String()
	if q.ID != b.ID || q.Business != "rental:"+ref || q.Digest != b.Digest || q.Currency != "NGN" || q.Domain != "marketplace" || q.Type != "CUSTOMER" || q.Wallet.ValidateV7() != nil || q.Policy.ValidateV7() != nil || q.Schedule != "ONE_TIME" || q.Agreement != ref || q.AgreementVersion != b.Digest || q.Party != "marketplace:"+buyer.String() || q.Consent != "rental:"+ref+":"+b.Digest || len(q.Lines) < 1 || len(q.Lines) > 3 {
		return false
	}
	l := q.Lines[0]
	if l.Ref != "rent" || l.Kind != "RENTAL" || l.Authority == nil || *l.Authority != b.ID || l.Amount != b.Terms.Rent || l.Fee < 0 || l.Fee >= l.Amount || l.Payer != q.Party || l.Recurrence != "ONE_TIME" || l.TaxBase != "" {
		return false
	}
	var deposit, tax int64
	for _, component := range q.Lines[1:] {
		if component.Payer != q.Party || component.Authority != nil || component.Fee != 0 || component.Amount < 1 || component.Amount > 9000000000000000 {
			return false
		}
		switch component.Kind {
		case "TAX":
			if tax != 0 || component.Ref != "tax-rent" || component.TaxBase != "rent" || component.Recurrence != "TAX" {
				return false
			}
			tax = component.Amount
		case "DEPOSIT":
			if deposit != 0 || component.Ref != "deposit" || component.TaxBase != "" || component.Recurrence != "REFUNDABLE_DEPOSIT" {
				return false
			}
			deposit = component.Amount
		default:
			return false
		}
	}
	return deposit == b.Terms.Deposit && q.Amount == l.Amount+deposit+tax
}

func (s *svc) rentalPayment(start bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input rentalReview
		action := "rental.sync_payment"
		var body any
		if start {
			action = "rental.pay"
			body = &input
		}
		var out map[string]any
		pre := func(ctx context.Context) error {
			b, e := s.ownRental(ctx, id)
			if e != nil {
				return e
			}
			if start {
				if e = s.beginRentalPayment(ctx, b, input); e != nil {
					return e
				}
				// Authorization changed HELD to PAYMENT_PENDING. Read the
				// resulting mandate again, including a concurrent termination.
				b, e = s.ownRental(ctx, id)
				if e != nil {
					return e
				}
				if b.Digest != input.Digest {
					return checkoutChanged()
				}
			}
			if !slices.Contains([]string{"PAYMENT_PENDING", "CONFIRMED", "OUT", "OVERDUE", "BREAKDOWN", "RETURNED", "REVIEW", "DISPUTED", "REFUND_DUE", "CLOSED"}, b.State) {
				return checkoutChanged()
			}
			var receipt struct {
				Quote         commercePaymentQuote `json:"quote"`
				Intent        ids.ID               `json:"intent_id"`
				State         string               `json:"collection_state"`
				Funded        bool                 `json:"funding_confirmed"`
				Refunded      int64                `json:"refunded_minor"`
				PendingRefund int64                `json:"refund_pending_minor"`
				Reversed      int64                `json:"reversed_minor"`
				Review        bool                 `json:"remedy_review_required"`
				Allocations   []json.RawMessage    `json:"allocations"`
				Payer         struct {
					Wallet  ids.ID `json:"wallet_id"`
					Account ids.ID `json:"source_account_id"`
					Domain  string `json:"source_domain"`
				} `json:"payer_context"`
			}
			if e = s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + id.String() + "/receipt"}, &receipt); e != nil {
				return httpx.ToAppError(e)
			}
			q := receipt.Quote
			if receipt.Payer.Wallet != q.Wallet || receipt.Payer.Account != domainkit.ActorID(ctx) || receipt.Payer.Domain != "marketplace" || receipt.Intent.ValidateV7() != nil || !rentalReceiptMatches(q, b, receipt.Payer.Account) {
				return checkoutChanged()
			}
			rental := q.Lines[0]
			out = map[string]any{"id": id, "payment_quote_id": q.ID, "intent_id": receipt.Intent, "state": receipt.State, "amount_minor": q.Amount, "currency": q.Currency, "funding_confirmed": receipt.Funded, "refunded_minor": receipt.Refunded, "reversed_minor": receipt.Reversed}
			if receipt.State == "VERIFIED_SUCCESS" && len(receipt.Allocations) == 0 && !receipt.Review && receipt.Reversed == 0 && receipt.Refunded == 0 && receipt.PendingRefund == 0 && b.State == "PAYMENT_PENDING" {
				lines := []map[string]any{{"authority_id": id, "component_ref": rental.Ref, "kind": "BENEFICIARY", "amount_minor": rental.Amount - rental.Fee, "currency": q.Currency}}
				e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocations", IdempotencyKey: "rental-allocate-" + id.String(), Body: map[string]any{"intent_id": receipt.Intent, "version": 1, "lines": lines}}, nil)
				if e != nil {
					return httpx.ToAppError(e)
				}
			}
			if receipt.State == "INITIALIZED" || receipt.State == "PENDING" {
				if b.State != "PAYMENT_PENDING" || !b.Expires.After(s.rt.Now()) || !q.Expires.After(s.rt.Now()) || receipt.Review || receipt.Reversed != 0 || receipt.Refunded != 0 || receipt.PendingRefund != 0 {
					return checkoutChanged()
				}
				var intent struct {
					ID       ids.ID `json:"intent_id"`
					Wallet   ids.ID `json:"wallet_id"`
					Currency string `json:"currency"`
					Amount   int64  `json:"amount_minor"`
					URL      string `json:"checkout_url"`
					State    string `json:"state"`
				}
				if e = s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/payment-intents/" + receipt.Intent.String()}, &intent); e != nil {
					return httpx.ToAppError(e)
				}
				if intent.ID != receipt.Intent || intent.Wallet != q.Wallet || intent.Currency != q.Currency || intent.Amount != q.Amount {
					return checkoutChanged()
				}
				if u, e := url.Parse(intent.URL); e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (intent.State == "INITIALIZED" || intent.State == "PENDING") {
					out["checkout_url"] = intent.URL
				}
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, action, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: out, Audit: &audit.Event{Action: action, TargetType: "rental", TargetID: id}}, nil
		})
	}
}
