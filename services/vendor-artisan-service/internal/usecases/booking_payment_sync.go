package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Only report an observed release when every beneficiary line is
// identifiable and the lines together equal this authority's exact net.
// An unknown release is distinct from a confirmed zero release.
func beneficiaryRelease(lines []domainkit.BookingLine, net int64, recognized bool) *int64 {
	if !recognized || net <= 0 || len(lines) == 0 {
		return nil
	}
	seen := make(map[ids.ID]bool, len(lines))
	var total int64
	for _, line := range lines {
		if line.ID.ValidateV7() != nil || seen[line.ID] || line.Amount <= 0 || line.Amount > net || line.Released < 0 || line.Released > line.Amount {
			return nil
		}
		seen[line.ID] = true
		net -= line.Amount
		total += line.Released
	}
	if net != 0 {
		return nil
	}
	return &total
}

func (s *svc) readBookingBacking(ctx context.Context, p domainkit.BookingPayment, buyer ids.ID, amount int64) (domainkit.BookingBacking, error) {
	var response struct{ Data domainkit.BookingBacking }
	if s.payment == nil {
		return response.Data, apperrors.Unavailable("Payment confirmation is unavailable.")
	}
	if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/booking-backing/" + p.Payment.String()}, &response); e != nil {
		return response.Data, httpx.ToAppError(e)
	}
	d := response.Data
	if d.Model != p.Model || d.Booking != p.Booking || d.Buyer != buyer || d.Quote != p.Payment || d.Agreement != p.Agreement || d.Terms != p.Terms || d.Amount != amount || d.Currency != "NGN" || d.Labour != p.Labour || d.Materials != p.Materials || d.Callout != p.Callout || d.Tax < 0 || d.Tax != amount-d.Labour-d.Materials-d.Callout || d.Fee < 0 || d.Fee >= amount-d.Tax || d.Refunded < 0 || d.Refunded > amount || d.Intent != nil && d.Intent.ValidateV7() != nil || d.Allocation != nil && (d.Allocation.ValidateV7() != nil || d.Intent == nil) {
		return d, bookingPaymentChanged()
	}
	return d, nil
}

func (s *svc) authorizeBookingPayment(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.BookingConsent
	var p domainkit.BookingPayment
	var scope saleScope
	pre := func(ctx context.Context) error {
		buyer := domainkit.ActorID(ctx)
		if !signedBuyer(ctx, buyer) {
			return missingBooking()
		}
		if !input.Authorize || input.Payment.ValidateV7() != nil || len(input.Terms) != 64 || input.Amount <= 0 {
			return bookingPaymentChanged()
		}
		var err error
		p, err = scanBookingPayment(s.rt.Pool.QueryRow(ctx, bookingPaymentSelect+" WHERE booking_id=$1 AND id=$2 AND buyer_ref=$3", id, input.Payment, buyer))
		if err != nil {
			return err
		}
		if p.State != "READY" || !p.Expires.After(s.rt.Now()) {
			return bookingPaymentChanged()
		}
		scope, err = visitProof(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		checks, err := s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, p.Expires}, Role)
		if err != nil {
			return err
		}
		if checks.validUntil.Before(p.Expires) {
			return bookingPaymentChanged()
		}
		p.Terms = input.Terms
		d, err := s.readBookingBacking(ctx, p, buyer, input.Amount)
		if err != nil {
			return err
		}
		if d.State != "READY" || d.Intent != nil || d.Reversed || d.Refunded != 0 {
			return bookingPaymentChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "booking.payment", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		current, err := visitProof(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if current != scope {
			return domainkit.Change{}, bookingPaymentChanged()
		}
		tag, err := tx.Exec(ctx, `UPDATE artisan_booking_payments a SET state='PENDING',terms_digest=$3,amount_minor=$4,next_check=now()
 FROM artisan_service_bookings b WHERE a.id=$1 AND a.booking_id=$2 AND b.id=a.booking_id AND b.state='CONFIRMED' AND b.visit_state='COMPLETED'
 AND (NOT coalesce(b.snapshot->'quote'->'demand' ? 'urgent',false) OR $4<=`+emergencyLimit+`)
 AND b.version=a.version AND b.report_digest=a.report_digest AND a.state='READY' AND a.expires_at>clock_timestamp() AND a.workspace_id=$5`, input.Payment, id, p.Terms, input.Amount, scope.Workspace)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, bookingPaymentChanged()
		}
		p.State = "PENDING"
		return domainkit.Change{Body: p, Audit: &audit.Event{Action: "booking.payment", TargetType: "booking", TargetID: id}}, nil
	})
}

type bookingCheck struct {
	ID, Booking, Buyer                 ids.ID
	Labour, Materials, Callout, Amount int64
	Terms, Agreement                   string
	Intent, Allocation                 *ids.ID
	Attempt                            int
	Recognized                         bool
	Model                              string
}

// Continue checking after collection. A later dispute, refund or reversal
// changes the reconciliation result but never re-opens a second charge.
func (s *svc) syncBookingPayments(ctx context.Context) error {
	if _, e := s.rt.Pool.Exec(ctx, `UPDATE artisan_booking_payments SET state='EXPIRED',next_check=NULL
 WHERE id IN (SELECT id FROM artisan_booking_payments WHERE state='READY' AND expires_at<=now()
 ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
		return e
	}
	if s.payment == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM artisan_booking_payments WHERE state<>'READY' AND next_check<=now() ORDER BY next_check LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_booking_payments a SET attempts=attempts+1,next_check=now()+least(60,1+attempts)*interval '15 seconds'
 FROM due WHERE a.id=due.id RETURNING a.id,a.booking_id,a.buyer_ref,a.labour_minor,a.materials_minor,a.callout_minor,a.amount_minor,a.terms_digest,a.agreement_digest,a.intent_ref,a.allocation_ref,a.attempts,
 EXISTS(SELECT FROM provider_service_payment_refs p WHERE p.booking_id=a.booking_id AND p.quote_ref=a.id),a.model`)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[bookingCheck])
	if e != nil {
		return e
	}
	for _, a := range batch {
		p := domainkit.BookingPayment{BookingCharge: domainkit.BookingCharge{Model: a.Model, Booking: a.Booking, Payment: a.ID, Agreement: a.Agreement, Labour: a.Labour, Materials: a.Materials, Callout: a.Callout}, Terms: a.Terms}
		d, err := s.readBookingBacking(ctx, p, a.Buyer, a.Amount)
		if err != nil || a.Intent != nil && (d.Intent == nil || *a.Intent != *d.Intent) || a.Allocation != nil && (d.Allocation == nil || *a.Allocation != *d.Allocation) {
			continue
		}
		state := "PENDING"
		switch {
		case d.Reversed || a.Recognized && !d.Funded:
			state = "REVIEW"
		case d.Refunded == a.Amount:
			state = "REFUNDED"
		case d.Refunded > 0:
			state = "REVIEW"
		case d.State == "VERIFIED_SUCCESS" && d.Funded && d.Protected && d.Allocation != nil:
			state = "FUNDED"
		case d.Allocation != nil && d.Funded:
			state = "REVIEW"
		case d.Allocation == nil && (d.State == "EXPIRED" && d.Intent == nil || (d.State == "VERIFIED_FAILURE" || d.State == "CANCELLED") && d.Intent != nil):
			state = "FAILED"
		}
		e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			tag, e := tx.Exec(ctx, `UPDATE artisan_booking_payments SET state=$2,intent_ref=$3,allocation_ref=$4,refunded_minor=$5,checked_at=clock_timestamp(),
 next_check=CASE WHEN $2='FAILED' THEN NULL WHEN $2='PENDING' THEN next_check ELSE now()+interval '10 minutes' END
 WHERE id=$1 AND attempts=$6`, a.ID, state, d.Intent, d.Allocation, d.Refunded, a.Attempt)
			if e != nil || tag.RowsAffected() == 0 {
				return e
			}
			if d.Allocation == nil || !d.Funded && !a.Recognized {
				return nil
			}
			released := beneficiaryRelease(d.Lines, a.Amount-d.Tax-d.Fee, state == "FUNDED")
			tag, e = tx.Exec(ctx, `INSERT INTO provider_service_payment_refs(booking_id,quote_ref,intent_ref,allocation_ref,amount_minor,fee_minor,tax_minor,currency,refunded_minor,review_required,funding_confirmed,reversed,released_minor)
 VALUES($1,$2,$3,$4,$5,$6,$7,'NGN',$8,$9,$10,$11,$12)
 ON CONFLICT(booking_id) DO UPDATE SET refunded_minor=excluded.refunded_minor,review_required=excluded.review_required,
 funding_confirmed=excluded.funding_confirmed,reversed=excluded.reversed,released_minor=excluded.released_minor,observed_at=now()
 WHERE provider_service_payment_refs.quote_ref=excluded.quote_ref AND provider_service_payment_refs.allocation_ref=excluded.allocation_ref
 AND provider_service_payment_refs.intent_ref=excluded.intent_ref AND provider_service_payment_refs.fee_minor=excluded.fee_minor
 AND provider_service_payment_refs.amount_minor=excluded.amount_minor AND provider_service_payment_refs.tax_minor=excluded.tax_minor`, a.Booking, a.ID, d.Intent, d.Allocation, a.Amount-d.Tax, d.Fee, d.Tax, d.Refunded, state == "REVIEW" && (d.Reversed || d.Refunded == 0) || !d.Funded, d.Funded, d.Reversed, released)
			if e == nil && tag.RowsAffected() != 1 {
				return bookingPaymentChanged()
			}
			return e
		})
		if e != nil {
			return e
		}
	}
	return nil
}
