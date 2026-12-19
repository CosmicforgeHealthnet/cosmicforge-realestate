package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func bookingPaymentChanged() error {
	return apperrors.Conflict("BOOKING_PAYMENT_CHANGED", "Review the accepted visit and current payment terms.")
}

// Only the final accepted report creates a billable obligation. Project,
// managed and package jobs already have separate financial authority.
func payableBooking(ctx context.Context, db querier, id ids.ID, version int64, lock bool) (domainkit.BookingCharge, ids.ID, error) {
	var c domainkit.BookingCharge
	var buyer ids.ID
	var amount int64
	var items []domainkit.QuoteItem
	var quoteDigest string
	sql := `SELECT b.buyer_ref,b.report_digest,v.amount_minor,
 CASE WHEN b.contract_id IS NOT NULL THEN 'SERVICE_PERIOD'
 WHEN offer.payload->'attributes' ? 'headcount' THEN 'STAFFED_SHIFT'
 WHEN b.snapshot->'quote' ? 'milestone' THEN 'TRADE_MILESTONE'
 ELSE '' END,coalesce(b.snapshot->'quote'->'lines','[]'::jsonb),coalesce(b.snapshot#>>'{quote,milestone}',''),coalesce(b.snapshot#>>'{quote,digest}','')
 FROM artisan_service_bookings b JOIN artisan_service_slots slot ON slot.id=b.slot_id
 JOIN artisan_service_versions offer ON offer.service_id=slot.service_id AND offer.version=slot.service_version
 JOIN provider_commercial_sources v ON v.source_id=b.id AND v.source='SERVICE' AND v.eligible
 JOIN artisan_visit_history h ON h.booking_id=b.id AND h.version=b.version AND h.state='COMPLETED' AND h.action='accept' AND h.actor_ref=b.buyer_ref AND h.actor_domain='marketplace' AND h.digest=b.report_digest
 WHERE b.id=$1 AND b.version=$2 AND v.amount_minor>0
 AND (b.contract_id IS NULL AND NOT coalesce(b.snapshot->'quote' ? 'milestone',false) OR EXISTS(SELECT FROM provider_invoice_periods p WHERE p.source='SERVICE' AND p.source_id=b.id AND p.schedule IS NOT NULL))
 AND (NOT coalesce(offer.payload->'attributes' ? 'headcount',false) OR
 (offer.payload->'attributes'->>'headcount')::int BETWEEN 1 AND 20
 AND (offer.payload->'attributes'->>'headcount')::int=(SELECT count(DISTINCT member.account_id) FROM artisan_crew_assignments ca
 JOIN artisan_worker_shifts shifts ON shifts.id=ca.shift_id
 JOIN artisan_worker_checks worker ON worker.id=shifts.qualification_id
 JOIN provider_staff member ON member.id=worker.membership_id AND member.workspace_id=v.workspace_id
 WHERE ca.booking_id=b.id AND ca.slot_id=slot.id AND ca.released_at IS NULL
 AND shifts.starts_at<=slot.starts_at AND shifts.ends_at>=slot.ends_at
 AND ca.arrived_at<ca.departed_at AND ca.departed_at<=clock_timestamp())) AND length(b.report_digest)=64
 AND NOT EXISTS(SELECT FROM provider_mixed_checkouts WHERE booking_id=b.id)
 AND NOT EXISTS(SELECT FROM provider_service_payment_refs WHERE booking_id=b.id)
 AND NOT EXISTS(SELECT FROM artisan_job_requests j WHERE j.booking_id=b.id AND (EXISTS(SELECT FROM managed_supply_requests WHERE job_id=j.id) OR EXISTS(SELECT FROM project_supply_requests WHERE job_id=j.id)))
 AND NOT EXISTS(SELECT FROM artisan_booking_payments WHERE booking_id=b.id AND state NOT IN ('FAILED','EXPIRED'))`
	if lock {
		sql += " FOR UPDATE OF b"
	}
	e := db.QueryRow(ctx, sql, id, version).Scan(&buyer, &c.Report, &amount, &c.Model, &items, &c.Milestone, &quoteDigest)
	if errors.Is(e, pgx.ErrNoRows) {
		return c, buyer, bookingPaymentChanged()
	}
	if e != nil {
		return c, buyer, e
	}
	c.Booking = id
	// Approved additional work increases labour. Never guess which tax
	// component a travel allowance, equipment item or discount belongs to.
	for _, line := range items {
		if line.Quantity <= 0 || line.Rate <= 0 || line.Rate > amount/line.Quantity {
			return c, buyer, bookingPaymentChanged()
		}
		value := line.Quantity * line.Rate
		switch line.Kind {
		case "LABOUR":
		case "MATERIAL":
			c.Materials += value
		case "CALL_OUT":
			c.Callout += value
		default:
			return c, buyer, bookingPaymentChanged()
		}
	}
	c.Labour = amount - c.Materials - c.Callout
	if c.Labour <= 0 || c.Model != "" && c.Callout > 0 || c.Model == domainkit.StaffedShift && c.Materials > 0 {
		return c, buyer, bookingPaymentChanged()
	}
	raw, e := json.Marshal(c)
	if e != nil {
		return c, buyer, e
	}
	if c.Model == domainkit.TradeMilestone {
		if !jobText(c.Milestone) || len(c.Milestone) > 160 || len(quoteDigest) != 64 {
			return c, buyer, bookingPaymentChanged()
		}
		raw = append(raw, quoteDigest...)
	} else if c.Milestone != "" {
		return c, buyer, bookingPaymentChanged()
	}
	c.Agreement = security.SHA256Hex(raw)
	return c, buyer, nil
}

func (s *svc) bookingEarnings(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	var c domainkit.BookingCharge
	var buyer ids.ID
	var scope saleScope
	var wallet earningWallet
	var proof financialAttestation
	var until time.Time
	payment := ids.New()
	pre := func(ctx context.Context) error {
		if s.payment == nil || s.verify == nil {
			return apperrors.Unavailable("Payment or verification is unavailable.")
		}
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		var err error
		scope, err = visitProof(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		if err = financeOwner(ctx, s.rt.Pool, scope.Workspace); err != nil {
			return err
		}
		c, buyer, err = payableBooking(ctx, s.rt.Pool, id, input.Version, false)
		if err != nil {
			return err
		}
		checks, err := s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, s.rt.Now().Add(24 * time.Hour)}, Role)
		if err != nil {
			return err
		}
		until = checks.validUntil.UTC().Truncate(time.Microsecond)
		if !until.After(s.rt.Now()) {
			return bookingPaymentChanged()
		}
		var additional []string
		if c.Materials > 0 {
			additional = append(additional, "MATERIALS")
		}
		if c.Callout > 0 {
			additional = append(additional, "CALL_OUT")
		}
		policy, ok := domainkit.BookingPolicyFor(c.Model)
		if !ok {
			return bookingPaymentChanged()
		}
		return s.registerVendorEarnings(ctx, scope, scope.Workspace, payment, until, c.Labour+c.Materials+c.Callout, "booking:"+id.String(), policy.Component, c.Agreement, &wallet, &proof, additional...)
	}
	s.rt.CommandWithPre(w, r, "booking.earnings", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := financeOwner(ctx, tx, scope.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		current, e := visitProof(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		locked, who, e := payableBooking(ctx, tx, id, input.Version, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if current != scope || locked != c || who != buyer || !until.After(s.rt.Now()) {
			return domainkit.Change{}, bookingPaymentChanged()
		}
		tag, e := tx.Exec(ctx, `INSERT INTO artisan_booking_payments(id,booking_id,workspace_id,owner_id,buyer_ref,wallet_ref,proof_ref,version,expires_at,agreement_digest,report_digest,labour_minor,materials_minor,callout_minor,next_check,model,milestone)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$9,$15,$16) ON CONFLICT DO NOTHING`, payment, id, scope.Workspace, domainkit.ActorID(ctx), buyer, wallet.ID, proof.ID, input.Version, until, c.Agreement, c.Report, c.Labour, c.Materials, c.Callout, c.Model, c.Milestone)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, bookingPaymentChanged()
		}
		c.Payment, c.Expires = payment, until
		return domainkit.Change{Body: domainkit.BookingPayment{BookingCharge: c, State: "READY"}, Audit: &audit.Event{Action: "booking.earnings", TargetType: "booking", TargetID: id}}, nil
	})
}

const bookingPaymentSelect = `SELECT booking_id,id,agreement_digest,report_digest,labour_minor,materials_minor,callout_minor,expires_at,state,coalesce(terms_digest,''),refunded_minor,model,milestone FROM artisan_booking_payments `

func scanBookingPayment(row pgx.Row) (domainkit.BookingPayment, error) {
	var p domainkit.BookingPayment
	e := row.Scan(&p.Booking, &p.Payment, &p.Agreement, &p.Report, &p.Labour, &p.Materials, &p.Callout, &p.Expires, &p.State, &p.Terms, &p.Refunded, &p.Model, &p.Milestone)
	if errors.Is(e, pgx.ErrNoRows) {
		return p, missingBooking()
	}
	p.Expires = p.Expires.UTC()
	return p, e
}

func (s *svc) bookingPayment(owner bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		match := "buyer_ref=$2"
		if owner {
			match = "owner_id=$2 AND EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=artisan_booking_payments.workspace_id AND m.account_id=$2 AND m.membership='OWNER')"
		} else if !signedBuyer(ctx, domainkit.ActorID(ctx)) {
			domainkit.Fail(w, r, missingBooking())
			return
		}
		p, e := scanBookingPayment(s.rt.Pool.QueryRow(ctx, bookingPaymentSelect+" WHERE booking_id=$1 AND "+match+" ORDER BY created_at DESC LIMIT 1", id, domainkit.ActorID(ctx)))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, p)
	}
}
