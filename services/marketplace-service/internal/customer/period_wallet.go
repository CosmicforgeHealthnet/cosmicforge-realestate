package customer

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

const periodPath = "/internal/v1/period-wallet-approvals"

func validPeriodReceipt(out domainkit.PeriodReceipt, payment ids.ID) bool {
	valid := out.State == "SCHEDULED" || out.State == "DEBITED" || out.State == "EXPIRED" || out.State == "CANCELLED" || out.State == "DECLINED"
	return valid && out.Payment == payment && out.Booking.ValidateV7() == nil && out.Amount > 0 && out.Currency == "NGN" && out.Pool.ValidateV7() == nil && len(out.Terms) == 64 && out.Expires.After(out.Due) && (out.State == "DEBITED") == (out.Allocation != nil) && (out.Allocation == nil || out.Allocation.ValidateV7() == nil)
}

func (s *svc) approvePeriod(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.PeriodInstruction
	var out domainkit.PeriodReceipt
	pre := func(ctx context.Context) error {
		d, e := s.visitCharge(ctx, id)
		if e != nil {
			return e
		}
		if d.Model != domainkit.ServicePeriod || !input.Pool.IsZero() && input.Pool.ValidateV7() != nil || input.Currency != "NGN" || !input.Expires.After(input.Due) || !input.Due.After(s.rt.Now()) {
			return checkoutChanged()
		}
		t, e := s.visitTerms(ctx, d)
		if e != nil {
			return e
		}
		t.Authorize = true
		if t.BookingConsent != input.BookingConsent || input.Expires.After(t.Expires) || t.Policy.Custody {
			return checkoutChanged()
		}
		// Payment spends a wallet only for somebody whose identity was checked.
		buyer := domainkit.ActorID(ctx)
		purse, e := s.Purse(ctx, buyer, input.Currency)
		if e != nil {
			return e
		}
		if e = s.places.Vouch(ctx, buyer, purse); e != nil {
			return e
		}
		wallet, _, e := s.lockBookingPayment(ctx, t)
		if e != nil {
			return e
		}
		in := domainkit.PeriodApproval{PeriodInstruction: input, Booking: id, Wallet: wallet}
		e = s.payment(ctx, httpx.Request{Method: "POST", Path: periodPath, IdempotencyKey: "period-" + input.Payment.String(), Body: in}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if !validPeriodReceipt(out, input.Payment) || out.Booking != id || out.Amount != input.Amount || out.Terms != input.Terms || out.Pool.IsZero() || !input.Pool.IsZero() && out.Pool != input.Pool || !out.Due.Equal(input.Due.Truncate(time.Microsecond)) || !out.Expires.Equal(input.Expires.Truncate(time.Microsecond)) {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "booking.schedule_period", &input, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "booking.schedule_period", TargetType: "booking", TargetID: id}}, nil
	})
}

func (s *svc) readPeriod(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if s.deps.Payment == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Payment unavailable."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	var out domainkit.PeriodReceipt
	path := periodPath + "/" + id.String()
	if r.Method == http.MethodGet {
		if e = s.payment(r.Context(), httpx.Request{Method: "GET", Path: path}, &out); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		if !validPeriodReceipt(out, id) {
			domainkit.Fail(w, r, checkoutChanged())
			return
		}
		domainkit.Data(w, 200, out)
		return
	}
	var in domainkit.PeriodCancel
	pre := func(ctx context.Context) error {
		if in.Booking.ValidateV7() != nil {
			return checkoutChanged()
		}
		if e := s.payment(ctx, httpx.Request{Method: "POST", Path: path + "/cancel", Body: in, IdempotencyKey: "period-cancel-" + id.String()}, &out); e != nil {
			return httpx.ToAppError(e)
		}
		if !validPeriodReceipt(out, id) || out.Booking != in.Booking || out.State != "CANCELLED" && out.State != "EXPIRED" {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "booking.cancel_period", &in, pre, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out, Audit: &audit.Event{Action: "booking.cancel_period", TargetType: "booking", TargetID: in.Booking}}, nil
	})
}
