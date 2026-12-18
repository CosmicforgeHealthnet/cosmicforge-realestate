package customer

import (
	"context"
	"encoding/json"
	"math"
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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type advanceTerms struct {
	domainkit.ManufacturingConsent
	Payment ids.ID      `json:"payment_id"`
	Order   ids.ID      `json:"order_id"`
	Tax     int64       `json:"tax_minor"`
	Fee     int64       `json:"fee_minor"`
	Policy  goodsPolicy `json:"policy"`
	Until   time.Time   `json:"expires_at"`
}

func (s *svc) advanceTerms(ctx context.Context, id ids.ID, balance bool) (advanceTerms, error) {
	var result struct {
		Data struct {
			Payment ids.ID `json:"payment_id"`
			ID      ids.ID `json:"id"`
			Version int64  `json:"version"`
			State   string `json:"state"`
			Advance struct {
				Deposit   int64     `json:"deposit_minor"`
				Agreement string    `json:"agreement_digest"`
				Until     time.Time `json:"valid_until"`
				Terms     string    `json:"terms_digest"`
			} `json:"advance"`
		}
	}
	var t advanceTerms
	unavailable := apperrors.Unavailable("Approved manufacturing terms are unavailable.")
	if s.deps.Payment == nil || s.deps.Artisans == nil {
		return t, unavailable
	}
	if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/custom-orders/" + id.String()}, &result); e != nil {
		return t, httpx.ToAppError(e)
	}
	d := result.Data
	ready, pending := "DEPOSIT_READY", "PAYMENT_PENDING"
	if balance {
		ready, pending = "BALANCE_READY", "BALANCE_PENDING"
	}
	if d.ID != id || d.Payment.ValidateV7() != nil || (id != d.Payment) != balance || d.State != ready && d.State != pending || d.Advance.Deposit <= 0 || len(d.Advance.Agreement) != 64 {
		return t, checkoutChanged()
	}
	t.Payment = d.Payment
	t.Order, t.Version, t.Deposit, t.Agreement, t.Until = id, d.Version, d.Advance.Deposit, d.Advance.Agreement, d.Advance.Until.UTC()
	if d.State == pending {
		t.Version--
	}
	now := s.rt.Now().UTC()
	e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": "VENDOR_MANUFACTURING", "currency": "NGN", "jurisdiction": "NG", "contract_type": "MADE_TO_ORDER", "product": "MANUFACTURING", "effective_at": now}}, &t.Policy)
	p := t.Policy
	if e != nil || p.ID.ValidateV7() != nil || p.Key != "VENDOR_MANUFACTURING" || p.Product != "MANUFACTURING" || p.Contract != "MADE_TO_ORDER" || !p.Active || p.Currency != "NGN" || p.Jurisdiction != "NG" || p.Version == "" || p.From.IsZero() || p.From.After(now) || !slices.Contains(p.Schedules, "ONE_TIME") {
		return t, unavailable
	}
	if p.Until != nil && p.Until.Before(t.Until) {
		t.Until = p.Until.UTC()
	}
	if !t.Until.After(now) {
		return t, checkoutChanged()
	}
	found := false
	for _, tax := range p.Taxes {
		if tax.Component != "MANUFACTURING" {
			continue
		}
		if found || tax.Bearer != "PAYER" || tax.Base != "COMPONENT_GROSS" {
			return t, unavailable
		}
		t.Tax, e = tax.Rate.Apply(t.Deposit)
		if e != nil || t.Tax < 0 || t.Tax > math.MaxInt64-t.Deposit {
			return t, unavailable
		}
		found = true
	}
	if !found {
		return t, unavailable
	}
	found = false
	for _, fee := range p.Fees {
		if fee.Component != "MANUFACTURING" {
			continue
		}
		if found || fee.Bearer != "BENEFICIARY" || fee.Base != "COMPONENT_GROSS" {
			return t, unavailable
		}
		t.Fee, e = fee.Rate.Apply(t.Deposit)
		if e != nil || t.Fee < 0 || t.Fee >= t.Deposit {
			return t, unavailable
		}
		found = true
	}
	t.Amount = t.Deposit + t.Tax
	raw, e := json.Marshal(t)
	if e != nil {
		return t, e
	}
	t.Terms = security.SHA256Hex(raw)
	if d.State == pending && t.Terms != d.Advance.Terms {
		return t, checkoutChanged()
	}
	return t, nil
}

func (s *svc) manufacturingDeposit(action string, balance bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if action == "terms" {
			t, e := s.advanceTerms(r.Context(), id, balance)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			domainkit.Data(w, 200, t)
			return
		}
		var in domainkit.ManufacturingConsent
		var body any
		if action == "pay" {
			body = &in
		}
		var result collectionView
		pre := func(ctx context.Context) error {
			if s.deps.Payment == nil || s.deps.Artisans == nil {
				return apperrors.Unavailable("Manufacturing payments unavailable.")
			}
			payment := id
			if action == "status" && balance {
				var d struct {
					Data struct {
						ID      ids.ID `json:"id"`
						Payment ids.ID `json:"payment_id"`
					}
				}
				if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/custom-orders/" + id.String()}, &d); e != nil {
					return httpx.ToAppError(e)
				}
				if d.Data.ID != id || d.Data.Payment.ValidateV7() != nil || d.Data.Payment == id {
					return checkoutChanged()
				}
				payment = d.Data.Payment
			}
			if action == "pay" {
				if !in.Authorize {
					return apperrors.InvalidRequest("Confirm payment after reviewing the advance.")
				}
				t, e := s.advanceTerms(ctx, id, balance)
				if e != nil {
					return e
				}
				payment = t.Payment
				t.Authorize = true
				if t.ManufacturingConsent != in {
					return checkoutChanged()
				}
				if e = s.startFactoryAdvance(ctx, t); e != nil {
					return e
				}
			}
			var err error
			result, err = s.factoryCollection(ctx, id, payment)
			return err
		}
		name := "manufacturing.deposit." + action
		if balance {
			name = "manufacturing.balance." + action
		}
		s.rt.CommandWithPre(w, r, name, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: result, Audit: &audit.Event{Action: name, TargetType: "custom_order", TargetID: id}}, nil
		})
	}
}

func (s *svc) startFactoryAdvance(ctx context.Context, t advanceTerms) error {
	buyer, id := domainkit.ActorID(ctx), t.Payment
	ref, path, pending := "advance", "authorize-deposit", "PAYMENT_PENDING"
	if id != t.Order {
		ref, path, pending = "balance", "authorize-balance", "BALANCE_PENDING"
	}
	wallet, email, e := s.checkoutWallet(ctx, buyer)
	if e != nil {
		return e
	}
	key := "manufacturing-" + id.String()
	q := commercePaymentQuote{ID: id, Expires: t.Until, Domain: "marketplace", Business: "manufacturing:" + t.Order.String(), Wallet: wallet, Type: "CUSTOMER", Consent: ref + ":" + t.Terms, Party: "marketplace:" + buyer.String(), Digest: t.Terms, Agreement: t.Order.String(), AgreementVersion: t.Agreement, Policy: t.Policy.ID, Currency: "NGN", Country: "NG", Schedule: "ONE_TIME", Amount: t.Amount}
	q.Lines = []commercePaymentLine{{Ref: ref, Kind: "MANUFACTURING", Amount: t.Deposit, Fee: t.Fee, Authority: &id, Payer: q.Party, Recurrence: "ONE_TIME"}}
	if t.Tax > 0 {
		q.Lines = append(q.Lines, commercePaymentLine{Ref: "tax-" + ref, Kind: "TAX", Amount: t.Tax, TaxBase: ref, Payer: q.Party, Recurrence: "TAX"})
	}
	var locked commercePaymentQuote
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/locked-quotes", Body: q, IdempotencyKey: key}, &locked); e != nil {
		return httpx.ToAppError(e)
	}
	if !reflect.DeepEqual(q, locked) {
		return checkoutChanged()
	}
	var ack struct {
		Data domainkit.ManufacturingReceipt
	}
	if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/custom-orders/" + t.Order.String() + "/" + path, IdempotencyKey: key, Body: t.ManufacturingConsent}, &ack); e != nil {
		return httpx.ToAppError(e)
	}
	if ack.Data.ID != t.Order || ack.Data.Version != t.Version+1 || ack.Data.State != pending {
		return checkoutChanged()
	}
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: key, Body: map[string]any{
		"locked_quote_id": id, "wallet_id": q.Wallet, "amount_minor": q.Amount, "currency": "NGN", "country": "NG", "category": "VENDOR_MANUFACTURING",
		"evidence_ref": q.Digest, "policy_version": t.Policy.Version, "email": email, "requires_custody": t.Policy.Custody,
	}}, nil); e != nil {
		return httpx.ToAppError(e)
	}
	return nil
}

func (s *svc) factoryCollection(ctx context.Context, order, id ids.ID) (collectionView, error) {
	view := collectionView{Checkout: order}
	ref := "advance"
	if order != id {
		ref = "balance"
	}
	var status domainkit.ManufacturingBacking
	read := func() error {
		status = domainkit.ManufacturingBacking{}
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/manufacturing-backing/" + id.String()}, &status); e != nil {
			return httpx.ToAppError(e)
		}
		if status.Quote != id || status.Order != order || status.Buyer != domainkit.ActorID(ctx) || status.Deposit <= 0 || status.Currency != "NGN" || status.Amount < status.Deposit {
			return checkoutChanged()
		}
		return nil
	}
	if e := read(); e != nil {
		return view, e
	}
	if status.State == "VERIFIED_SUCCESS" && status.Intent != nil && status.Allocation == nil {
		var q commercePaymentQuote
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + id.String()}, &q); e != nil {
			return view, httpx.ToAppError(e)
		}
		if q.ID != id || q.Agreement != order.String() || q.Digest != status.Terms || q.AgreementVersion != status.Agreement || q.Amount != status.Amount || len(q.Lines) == 0 || q.Lines[0].Ref != ref || q.Lines[0].Amount != status.Deposit || q.Lines[0].Kind != "MANUFACTURING" || q.Lines[0].Authority == nil || *q.Lines[0].Authority != id {
			return view, checkoutChanged()
		}
		line := map[string]any{"authority_id": id, "component_ref": ref, "kind": "BENEFICIARY", "amount_minor": status.Deposit - q.Lines[0].Fee, "currency": "NGN"}
		if e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocations", IdempotencyKey: "allocate-" + id.String(), Body: map[string]any{"intent_id": status.Intent, "version": 1, "lines": []any{line}}}, nil); e != nil {
			return view, httpx.ToAppError(e)
		}
		if e := read(); e != nil {
			return view, e
		}
	}
	return s.collectionStatus(ctx, view, status.State, status.Intent, status.Currency, status.Amount, status.Protected && status.Allocation != nil, status.Refunded)
}

func (s *svc) checkoutWallet(ctx context.Context, buyer ids.ID) (ids.ID, string, error) {
	var email string
	if e := s.rt.Pool.QueryRow(ctx, "SELECT email FROM domain_accounts WHERE id=$1 AND status='ACTIVE' AND email<>''", buyer).Scan(&email); e != nil {
		return ids.Nil, "", apperrors.PermissionDenied("An active Marketplace account is required.")
	}
	var wallet struct {
		ID       ids.ID `json:"wallet_id"`
		Domain   string `json:"domain"`
		Currency string `json:"currency"`
		State    string `json:"state"`
		Entity   string `json:"legal_entity"`
	}
	e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/wallets/ensure", IdempotencyKey: "customer-" + buyer.String(), Body: map[string]any{
		"domain": "marketplace", "account_id": buyer, "role": "CUSTOMER", "party_kind": "PERSON", "currency": "NGN", "legal_entity": s.deps.LegalEntity, "registration_ref": "marketplace-account:" + buyer.String(),
	}}, &wallet)
	if e != nil {
		return ids.Nil, "", httpx.ToAppError(e)
	}
	if wallet.ID.ValidateV7() != nil || wallet.Domain != "marketplace" || wallet.Currency != "NGN" || wallet.State != "ACTIVE" || wallet.Entity != s.deps.LegalEntity {
		return ids.Nil, "", checkoutChanged()
	}
	return wallet.ID, email, nil
}

func (s *svc) collectionStatus(ctx context.Context, view collectionView, state string, intentID *ids.ID, currency string, amount int64, protected bool, refunded int64) (collectionView, error) {
	view.Currency, view.Amount, view.Intent, view.Payment = currency, amount, intentID, state
	view.State = "PAYMENT_PENDING"
	switch {
	case refunded == amount:
		view.State = "REFUNDED"
	case protected && state == "VERIFIED_SUCCESS":
		view.State = "FUNDED"
	case state == "VERIFIED_FAILURE" || state == "CANCELLED" || state == "EXPIRED":
		view.State = state
	case intentID != nil && (state == "INITIALIZED" || state == "PENDING"):
		var intent struct {
			ID       ids.ID `json:"intent_id"`
			State    string `json:"state"`
			Amount   int64  `json:"amount_minor"`
			Currency string `json:"currency"`
			URL      string `json:"checkout_url"`
		}
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/payment-intents/" + intentID.String()}, &intent); e != nil {
			return view, httpx.ToAppError(e)
		}
		if intent.ID != *intentID || intent.Amount != amount || intent.Currency != "NGN" {
			return view, checkoutChanged()
		}
		if u, e := url.Parse(intent.URL); e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (intent.State == "INITIALIZED" || intent.State == "PENDING") {
			view.URL = intent.URL
		}
	}
	return view, nil
}
