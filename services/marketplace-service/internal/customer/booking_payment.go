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

type bookingTerms struct {
	domainkit.BookingConsent
	Charge     domainkit.BookingCharge `json:"visit"`
	Policy     goodsPolicy             `json:"policy"`
	Expires    time.Time               `json:"expires_at"`
	Components []commercePaymentLine   `json:"components"`
}

func visitChargePath(id ids.ID) string {
	return "/internal/v1/vendor-artisan/bookings/" + id.String() + "/payment"
}
func (s *svc) visitCharge(ctx context.Context, id ids.ID) (domainkit.BookingPayment, error) {
	var response struct{ Data domainkit.BookingPayment }
	if s.deps.Payment == nil || s.deps.Artisans == nil {
		return response.Data, apperrors.Unavailable("Booking payments are unavailable.")
	}
	if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "GET", Path: visitChargePath(id)}, &response); e != nil {
		return response.Data, httpx.ToAppError(e)
	}
	d := response.Data
	if (d.Model == domainkit.TradeMilestone && (len(d.Milestone) < 3 || len(d.Milestone) > 160)) || (d.Model != domainkit.TradeMilestone && d.Milestone != "") || d.Booking != id || d.Payment.ValidateV7() != nil || d.Payment == id || d.Labour <= 0 || d.Materials < 0 || d.Callout < 0 || len(d.Agreement) != 64 || len(d.Report) != 64 {
		return d, checkoutChanged()
	}
	return d, nil
}
func (s *svc) visitTerms(ctx context.Context, d domainkit.BookingPayment) (bookingTerms, error) {
	t := bookingTerms{Charge: d.BookingCharge, Expires: d.Expires}
	t.Payment = d.Payment
	now := s.rt.Now().UTC()
	if d.State != "READY" && d.State != "PENDING" || !d.Expires.After(now) {
		return t, checkoutChanged()
	}
	model, ok := domainkit.BookingPolicyFor(d.Model)
	if !ok || d.Model != "" && d.Callout > 0 || d.Model == domainkit.StaffedShift && d.Materials > 0 {
		return t, checkoutChanged()
	}
	e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/financial-policies/resolve", Body: map[string]any{"policy_key": model.Key, "currency": "NGN", "jurisdiction": "NG", "contract_type": model.Contract, "product": "SERVICE", "effective_at": now}}, &t.Policy)
	p := t.Policy
	if e != nil || p.ID.ValidateV7() != nil || p.Version == "" || p.Key != model.Key || p.Product != "SERVICE" || p.Contract != model.Contract || p.Currency != "NGN" || p.Jurisdiction != "NG" || !p.Active || p.From.IsZero() || p.From.After(now) || !slices.Contains(p.Schedules, "ONE_TIME") {
		return t, apperrors.Unavailable("An active visit payment policy is required.")
	}
	if p.Until != nil && p.Until.Before(t.Expires) {
		t.Expires = p.Until.UTC()
	}
	if !t.Expires.After(now) {
		return t, checkoutChanged()
	}
	payer := "marketplace:" + domainkit.ActorID(ctx).String()
	for _, item := range []struct {
		kind   string
		amount int64
	}{{model.Component, d.Labour}, {"MATERIALS", d.Materials}, {"CALL_OUT", d.Callout}} {
		if item.amount == 0 {
			continue
		}
		tax, fee, e := componentCosts(p, item.kind, item.amount)
		if e != nil || math.MaxInt64-item.amount-tax < t.Amount {
			return t, checkoutChanged()
		}
		t.Amount += item.amount + tax
		t.Components = append(t.Components, commercePaymentLine{Ref: item.kind, Kind: item.kind, Amount: item.amount, Fee: fee, Authority: &d.Payment, Payer: payer, Recurrence: "ONE_TIME"})
		if tax > 0 {
			t.Components = append(t.Components, commercePaymentLine{Ref: "tax-" + item.kind, Kind: "TAX", Amount: tax, TaxBase: item.kind, Payer: payer, Recurrence: "TAX"})
		}
	}
	raw, e := json.Marshal(t)
	if e != nil {
		return t, e
	}
	t.Terms = security.SHA256Hex(raw)
	if d.State == "PENDING" && d.Terms != t.Terms {
		return t, checkoutChanged()
	}
	return t, nil
}

func (s *svc) lockBookingPayment(ctx context.Context, t bookingTerms) (ids.ID, string, error) {
	buyer := domainkit.ActorID(ctx)
	wallet, email, e := s.checkoutWallet(ctx, buyer)
	if e != nil {
		return ids.Nil, "", e
	}
	id := t.Charge.Booking
	key := "visit-" + t.Payment.String()
	q := commercePaymentQuote{ID: t.Payment, Expires: t.Expires, Domain: "marketplace", Business: "booking:" + id.String(), Wallet: wallet, Type: "CUSTOMER", Consent: "visit:" + t.Terms, Party: "marketplace:" + buyer.String(), Digest: t.Terms, Agreement: id.String(), AgreementVersion: t.Charge.Agreement, Policy: t.Policy.ID, Currency: "NGN", Country: "NG", Schedule: "ONE_TIME", Amount: t.Amount, Lines: t.Components}
	var locked commercePaymentQuote
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/locked-quotes", Body: q, IdempotencyKey: key}, &locked); e != nil {
		return ids.Nil, "", httpx.ToAppError(e)
	}
	if !reflect.DeepEqual(q, locked) {
		return ids.Nil, "", checkoutChanged()
	}
	var ack struct{ Data domainkit.BookingPayment }
	if e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: visitChargePath(id), Body: t.BookingConsent, IdempotencyKey: key}, &ack); e != nil {
		return ids.Nil, "", httpx.ToAppError(e)
	}
	if ack.Data.BookingCharge != t.Charge || ack.Data.State != "PENDING" || ack.Data.Terms != t.Terms {
		return ids.Nil, "", checkoutChanged()
	}
	return wallet, email, nil
}

func (s *svc) startBookingPayment(ctx context.Context, t bookingTerms) error {
	wallet, email, e := s.lockBookingPayment(ctx, t)
	if e != nil {
		return e
	}
	key := "visit-" + t.Payment.String()
	if e = s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/payment-intents", IdempotencyKey: key, Body: map[string]any{
		"locked_quote_id": t.Payment, "wallet_id": wallet, "amount_minor": t.Amount, "currency": "NGN", "country": "NG", "category": t.Policy.Key, "evidence_ref": t.Terms, "policy_version": t.Policy.Version, "email": email, "requires_custody": t.Policy.Custody,
	}}, nil); e != nil {
		return httpx.ToAppError(e)
	}
	return nil
}

func (s *svc) bookingCollection(ctx context.Context, d domainkit.BookingPayment, releaseAmount int64) (collectionView, error) {
	read := func() (directFunding, error) {
		var b domainkit.BookingBacking
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/booking-backing/" + d.Payment.String()}, &b); e != nil {
			return directFunding{}, httpx.ToAppError(e)
		}
		if b.Model != d.Model || b.Quote != d.Payment || b.Booking != d.Booking || b.Buyer != domainkit.ActorID(ctx) || b.Terms != d.Terms || b.Agreement != d.Agreement || b.Currency != "NGN" || b.Labour != d.Labour || b.Materials != d.Materials || b.Callout != d.Callout || b.Amount <= 0 || b.Tax < 0 || b.Amount != d.Labour+d.Materials+d.Callout+b.Tax || b.Fee < 0 || b.Fee >= b.Amount-b.Tax {
			return directFunding{}, checkoutChanged()
		}
		return directFunding{b.Intent, b.Allocation, b.State, b.Policy, b.Currency, b.Amount, b.Refunded, b.Fee, b.Tax, b.Funded, b.Protected, b.Reversed, b.Conditions, b.Lines}, nil
	}
	model, ok := domainkit.BookingPolicyFor(d.Model)
	if !ok {
		return collectionView{}, checkoutChanged()
	}
	return s.directCollection(ctx, d.Payment, d.Booking, d.Terms, d.Agreement, d.Report, model.Evidence, "visit-release-", releaseAmount, read)
}

type directFunding struct {
	Intent, Allocation          *ids.ID
	State, Policy, Currency     string
	Amount, Refunded, Fee, Tax  int64
	Funded, Protected, Reversed bool
	Conditions                  []string
	Lines                       []domainkit.BookingLine
}

// Both a completed visit and an electronic register sale use a single
// beneficiary. Each typed reader verifies its own category and components.
func (s *svc) directCollection(ctx context.Context, payment, agreementID ids.ID, terms, agreement, proofRef, conditionName, releasePrefix string, releaseAmount int64, read func() (directFunding, error)) (collectionView, error) {
	view := collectionView{Checkout: agreementID}
	b, e := read()
	if e != nil {
		return view, e
	}
	if b.State == "VERIFIED_SUCCESS" && b.Intent != nil && b.Allocation == nil && !b.Reversed && b.Refunded == 0 {
		var q commercePaymentQuote
		if e := s.payment(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/locked-quotes/" + payment.String()}, &q); e != nil {
			return view, httpx.ToAppError(e)
		}
		if q.ID != payment || q.Agreement != agreementID.String() || q.Digest != terms || q.AgreementVersion != agreement || q.Amount != b.Amount {
			return view, checkoutChanged()
		}
		var lines []any
		var total int64
		for _, c := range q.Lines {
			if c.Kind == "TAX" {
				continue
			}
			if c.Authority == nil || *c.Authority != payment || c.Fee < 0 || c.Amount <= c.Fee {
				return view, checkoutChanged()
			}
			total += c.Amount - c.Fee
			lines = append(lines, map[string]any{"authority_id": payment, "component_ref": c.Ref, "kind": "BENEFICIARY", "amount_minor": c.Amount - c.Fee, "currency": "NGN"})
		}
		if total != b.Amount-b.Tax-b.Fee {
			return view, checkoutChanged()
		}
		if e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocations", IdempotencyKey: "allocate-" + payment.String(), Body: map[string]any{"intent_id": b.Intent, "version": 1, "lines": lines}}, nil); e != nil {
			return view, httpx.ToAppError(e)
		}
		if b, e = read(); e != nil {
			return view, e
		}
	}
	if releaseAmount > 0 {
		if b.Amount != releaseAmount {
			return view, checkoutChanged()
		}
		if b.State != "VERIFIED_SUCCESS" || !b.Funded || !b.Protected || b.Reversed || b.Refunded != 0 || b.Allocation == nil || len(b.Lines) == 0 || len(b.Conditions) == 0 {
			return view, checkoutChanged()
		}
		for _, line := range b.Lines {
			if line.Released == line.Amount {
				continue
			}
			if line.Released != 0 || line.Amount <= 0 {
				return view, checkoutChanged()
			}
			var evidence []ids.ID
			for _, condition := range b.Conditions {
				if condition != "ACCEPTANCE" && condition != conditionName {
					return view, checkoutChanged()
				}
				proof := ids.New()
				body := map[string]any{"evidence_id": proof, "line_id": line.ID, "condition": condition, "evidence_ref": proofRef, "evidence_version": agreement, "policy_version": b.Policy, "expires_at": s.rt.Now().UTC().Add(10 * time.Minute)}
				if e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/release-evidence", IdempotencyKey: "accept-" + proof.String(), Body: body}, nil); e != nil {
					return view, httpx.ToAppError(e)
				}
				evidence = append(evidence, proof)
			}
			if e := s.payment(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/allocation-releases", IdempotencyKey: releasePrefix + line.ID.String(), Body: map[string]any{"line_id": line.ID, "amount_minor": line.Amount, "policy_version": b.Policy, "evidence_ids": evidence}}, nil); e != nil {
				return view, httpx.ToAppError(e)
			}
		}
		if b, e = read(); e != nil {
			return view, e
		}
	}
	view, e = s.collectionStatus(ctx, view, b.State, b.Intent, b.Currency, b.Amount, b.Funded && b.Protected && b.Allocation != nil, b.Refunded)
	if b.Reversed || b.Refunded > 0 && b.Refunded < b.Amount || b.Funded && !b.Protected && b.Refunded == 0 {
		view.State = "REVIEW"
	}
	if view.State == "FUNDED" && len(b.Lines) > 0 {
		released := int64(0)
		for _, line := range b.Lines {
			released += line.Released
		}
		if released == b.Amount-b.Tax-b.Fee {
			view.State = "RELEASED"
		}
	}
	return view, e
}
func (s *svc) bookingPayment(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if action == "terms" {
			d, e := s.visitCharge(r.Context(), id)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			t, e := s.visitTerms(r.Context(), d)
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
		var result collectionView
		pre := func(ctx context.Context) error {
			d, e := s.visitCharge(ctx, id)
			if e != nil {
				return e
			}
			if action == "pay" {
				t, e := s.visitTerms(ctx, d)
				if e != nil {
					return e
				}
				t.Authorize = true
				if t.BookingConsent != input {
					return checkoutChanged()
				}
				if e = s.startBookingPayment(ctx, t); e != nil {
					return e
				}
				d.Terms = t.Terms
			}
			if len(d.Terms) != 64 || action == "release" && (!input.Authorize || input.Terms != d.Terms || input.Payment != d.Payment || input.Amount <= 0) {
				return checkoutChanged()
			}
			releaseAmount := int64(0)
			if action == "release" {
				releaseAmount = input.Amount
			}
			result, e = s.bookingCollection(ctx, d, releaseAmount)
			return e
		}
		name := "booking.payment." + action
		s.rt.CommandWithPre(w, r, name, body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: result, Audit: &audit.Event{Action: name, TargetType: "booking", TargetID: id}}, nil
		})
	}
}
