package customer

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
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

type registerTerms struct {
	domainkit.BookingConsent
	Sale       domainkit.POSOffer    `json:"sale"`
	Policy     goodsPolicy           `json:"policy"`
	Expires    time.Time             `json:"expires_at"`
	Components []commercePaymentLine `json:"components"`
}

func registerPath(id ids.ID) string { return "/internal/v1/vendor-artisan/pos-charges/" + id.String() }
func (s *svc) registerCharge(ctx context.Context, id ids.ID) (domainkit.POSCharge, error) {
	var response struct{ Data domainkit.POSCharge }
	if s.deps.Payment == nil || s.deps.Artisans == nil {
		return response.Data, apperrors.Unavailable("Register payments are unavailable.")
	}
	if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: registerPath(id)}, &response); e != nil {
		return response.Data, httpx.ToAppError(e)
	}
	d := response.Data
	if d.Payment != id || d.Seller.ValidateV7() != nil || d.Goods <= 0 || len(d.Agreement) != 64 || len(d.Lines) == 0 || len(d.Lines) > 50 {
		return d, checkoutChanged()
	}
	remainder := d.Goods
	for _, l := range d.Lines {
		if l.Amount <= 0 || l.Amount > remainder {
			return d, checkoutChanged()
		}
		remainder -= l.Amount
	}
	if remainder != 0 {
		return d, checkoutChanged()
	}
	return d, nil
}

func (s *svc) registerTerms(ctx context.Context, d domainkit.POSCharge) (registerTerms, error) {
	t := registerTerms{Sale: d.POSOffer, Expires: d.Expires}
	t.Payment = d.Payment
	now := s.rt.Now().UTC()
	if d.State != "READY" && d.State != "PENDING" || !d.Expires.After(now) {
		return t, checkoutChanged()
	}
	e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": "COMMERCE_POS", "currency": "NGN", "jurisdiction": "NG", "contract_type": "RETAIL", "product": "POS", "effective_at": now}}, &t.Policy)
	p := t.Policy
	if e != nil || p.ID.ValidateV7() != nil || p.Version == "" || p.Key != "COMMERCE_POS" || p.Product != "POS" || p.Contract != "RETAIL" || p.Currency != "NGN" || p.Jurisdiction != "NG" || !p.Active || p.From.IsZero() || p.From.After(now) || !slices.Contains(p.Schedules, "ONE_TIME") {
		return t, apperrors.Unavailable("An active register payment policy is required.")
	}
	if p.Until != nil && p.Until.Before(t.Expires) {
		t.Expires = p.Until.UTC()
	}
	tax, fee, e := componentCosts(p, "GOODS", d.Goods)
	if e != nil || math.MaxInt64-d.Goods < tax || !t.Expires.After(now) {
		return t, checkoutChanged()
	}
	t.Amount = d.Goods + tax
	payer := "marketplace:" + domainkit.ActorID(ctx).String()
	t.Components = []commercePaymentLine{{Ref: "GOODS", Kind: "GOODS", Amount: d.Goods, Fee: fee, Authority: &d.Payment, Payer: payer, Recurrence: "ONE_TIME"}}
	if tax > 0 {
		t.Components = append(t.Components, commercePaymentLine{Ref: "tax-GOODS", Kind: "TAX", Amount: tax, TaxBase: "GOODS", Payer: payer, Recurrence: "TAX"})
	}
	raw, e := json.Marshal(t)
	if e != nil {
		return t, e
	}
	t.Terms = security.SHA256Hex(raw)
	if d.State == "PENDING" && t.Terms != d.Terms {
		return t, checkoutChanged()
	}
	return t, nil
}

func (s *svc) startRegisterPayment(ctx context.Context, t registerTerms) error {
	buyer := domainkit.ActorID(ctx)
	wallet, email, e := s.checkoutWallet(ctx, buyer)
	if e != nil {
		return e
	}
	id := t.Payment
	key := "pos-" + id.String()
	q := commercePaymentQuote{ID: id, Expires: t.Expires, Domain: "marketplace", Business: "pos:" + id.String(), Wallet: wallet, Type: "CUSTOMER", Consent: "pos:" + t.Terms, Party: "marketplace:" + buyer.String(), Digest: t.Terms, Agreement: id.String(), AgreementVersion: t.Sale.Agreement, Policy: t.Policy.ID, Currency: "NGN", Country: "NG", Schedule: "ONE_TIME", Amount: t.Amount, Lines: t.Components}
	var locked commercePaymentQuote
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/locked-quotes", Body: q, IdempotencyKey: key}, &locked); e != nil {
		return httpx.ToAppError(e)
	}
	if !reflect.DeepEqual(q, locked) {
		return checkoutChanged()
	}
	var ack struct{ Data domainkit.POSCharge }
	if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: registerPath(id), Body: t.BookingConsent, IdempotencyKey: key}, &ack); e != nil {
		return httpx.ToAppError(e)
	}
	if !reflect.DeepEqual(ack.Data.POSOffer, t.Sale) || ack.Data.State != "PENDING" || ack.Data.Terms != t.Terms {
		return checkoutChanged()
	}
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: key, Body: map[string]any{
		"locked_quote_id": id, "wallet_id": wallet, "amount_minor": t.Amount, "currency": "NGN", "country": "NG", "category": "COMMERCE_POS", "evidence_ref": q.Digest, "policy_version": t.Policy.Version, "email": email, "requires_custody": t.Policy.Custody,
	}}, nil); e != nil {
		return httpx.ToAppError(e)
	}
	return nil
}

func (s *svc) registerPayment(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if action == "terms" {
			d, e := s.registerCharge(r.Context(), id)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			t, e := s.registerTerms(r.Context(), d)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			domainkit.Data(w, 200, t)
			return
		}
		var input domainkit.BookingConsent
		var body any
		if action != "status" {
			body = &input
		}
		var result struct {
			collectionView
			Receipt *int64 `json:"receipt_number,omitempty"`
		}
		pre := func(ctx context.Context) error {
			d, e := s.registerCharge(ctx, id)
			if e != nil {
				return e
			}
			if action == "pay" {
				t, e := s.registerTerms(ctx, d)
				if e != nil {
					return e
				}
				t.Authorize = true
				if t.BookingConsent != input {
					return checkoutChanged()
				}
				if e = s.startRegisterPayment(ctx, t); e != nil {
					return e
				}
				d.Terms = t.Terms
			}
			if len(d.Terms) != 64 {
				return checkoutChanged()
			}
			release := int64(0)
			if action == "release" {
				if d.State != "SETTLED" || d.Receipt == nil || *d.Receipt < 1 || !input.Authorize || input.Terms != d.Terms || input.Payment != id || input.Amount <= 0 {
					return checkoutChanged()
				}
				release = input.Amount
			}
			read := func() (directFunding, error) {
				var b domainkit.POSBacking
				if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/pos-backing/" + id.String()}, &b); e != nil {
					return directFunding{}, httpx.ToAppError(e)
				}
				if b.Quote != id || b.Buyer != domainkit.ActorID(ctx) || b.Terms != d.Terms || b.Agreement != d.Agreement || b.Currency != "NGN" || b.Goods != d.Goods || b.Amount <= 0 || b.Tax < 0 || b.Amount != d.Goods+b.Tax || b.Fee < 0 || b.Fee >= b.Goods {
					return directFunding{}, checkoutChanged()
				}
				return directFunding{b.Intent, b.Allocation, b.State, b.Policy, b.Currency, b.Amount, b.Refunded, b.Fee, b.Tax, b.Funded, b.Protected, b.Reversed, b.Conditions, b.Lines}, nil
			}
			result.Receipt = d.Receipt
			result.collectionView, e = s.directCollection(ctx, id, id, d.Terms, d.Agreement, d.Terms, "HANDOVER", "pos-release-", release, read)
			return e
		}
		name := "pos.payment." + action
		s.rt.CommandWithPre(w, r, name, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: result, Audit: &audit.Event{Action: name, TargetType: "pos_charge", TargetID: id}}, nil
		})
	}
}
