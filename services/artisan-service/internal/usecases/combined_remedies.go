package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// A loss of eligibility allows the original buyer to seek independent review.
// A paused seller never authorizes a refund or unwinds the other obligation.
func (s *svc) installationReview(w http.ResponseWriter, r *http.Request) {
	checkout, e := pathID(r)
	actor := domainkit.ActorID(r.Context())
	if e != nil || !signedBuyer(r.Context(), actor) {
		domainkit.Fail(w, r, commitmentMissing())
		return
	}
	var input domainkit.InstallationReview
	s.rt.Command(w, r, "combined.review_installation", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var facts json.RawMessage
		req := refundRequest{Return: ids.New(), Booking: input.Booking.String()}
		e := tx.QueryRow(ctx, `SELECT pay.quote_ref,pay.allocation_ref,o.id,l.sku_id,x.labour_minor+x.labour_tax_minor,
 jsonb_build_object('component','LABOUR','terms_digest',o.terms_digest,'tax_minor',x.labour_tax_minor,
 'booking_id',b.id,'visit_state',b.visit_state,'intent_id',pay.intent_ref,'seller_role',vendor.state,
 'installer_role',installer.state,'installation_eligible',elig.state='APPROVED' AND elig.expires_at>now() AND skill.state='ACTIVE')
 `+paidLine+`
 JOIN provider_mixed_checkouts x ON x.hold_id=h.id AND x.order_id=o.id
 JOIN artisan_service_bookings b ON b.id=x.booking_id AND b.buyer_ref=q.buyer_ref
 JOIN provider_service_payment_refs ref ON ref.booking_id=b.id AND ref.quote_ref=pay.quote_ref
 AND ref.allocation_ref=pay.allocation_ref AND ref.intent_ref=pay.intent_ref AND ref.amount_minor=x.labour_minor AND ref.tax_minor=x.labour_tax_minor
 JOIN provider_role_grants vendor ON vendor.workspace_id=o.workspace_id AND vendor.role='VENDOR'
 JOIN provider_role_grants installer ON installer.workspace_id=(x.service_scope->>'Workspace')::uuid AND installer.role='ARTISAN'
 JOIN provider_category_grants skill ON skill.role_id=installer.id AND skill.category_key=x.service_scope->>'Key'
 JOIN provider_eligibility_reviews elig ON elig.category_case_id=skill.category_case_id
 WHERE q.checkout_ref=$1 AND q.buyer_ref=$2 AND b.id=$3 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED'
 AND ref.refunded_minor=0 AND coalesce(ref.released_minor,0)=0 AND ref.reversed IS DISTINCT FROM true AND NOT ref.review_required
 AND (vendor.state<>'ACTIVE' OR installer.state<>'ACTIVE' OR skill.state<>'ACTIVE' OR elig.state<>'APPROVED'
 OR elig.expires_at<=clock_timestamp() OR skill.category_case_id<>(x.service_scope->>'Category')::uuid
 OR NOT EXISTS(SELECT FROM provider_category_grants cg JOIN provider_eligibility_reviews er ON er.category_case_id=cg.category_case_id
 WHERE cg.role_id=vendor.id AND cg.state='ACTIVE' AND er.state='APPROVED' AND er.expires_at>now()
 AND cg.category_key=coalesce(q.snapshot->'component_categories'->>l.sku_id::text,cg.category_key)))
 FOR UPDATE OF b FOR SHARE OF o,pay,ref,vendor,installer,skill,elig`, checkout, actor, input.Booking).Scan(
			&req.Quote, &req.Allocation, &req.Order, &req.Variant, &req.Amount, &facts)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, mixedChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if !input.Confirm || input.Amount != req.Amount || input.Amount <= 0 {
			return domainkit.Change{}, mixedChanged()
		}
		if e = checkOperatorAvailability(ctx, tx, input.Booking, nil, nil); e != nil {
			return domainkit.Change{}, e
		}
		proof, e := json.Marshal([]any{req, actor, facts})
		if e != nil {
			return domainkit.Change{}, e
		}
		req.Digest = security.SHA256Hex(proof)
		tag, e := tx.Exec(ctx, `INSERT INTO provider_installation_remedies(return_id,booking_id,request,facts) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, req.Return, input.Booking, req, facts)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, mixedChanged()
		}
		// Withdraw any unused entry code immediately. Approval refusal
		// cannot reinstate it or waive a new check-in.
		if _, e = tx.Exec(ctx, `UPDATE artisan_visit_codes SET revoked_at=clock_timestamp()
 WHERE booking_id=$1 AND used_at IS NULL AND revoked_at IS NULL`, input.Booking); e != nil {
			return domainkit.Change{}, e
		}
		if e = s.installationReviewEvent(ctx, tx, input.Booking, checkout, "PENDING_PAYMENT"); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 202, Body: domainkit.InstallationDecision{Return: req.Return, Checkout: checkout, Booking: input.Booking, Amount: req.Amount, State: "PENDING_PAYMENT"}, Audit: &audit.Event{Action: "combined.review_installation", TargetType: "service_booking", TargetID: input.Booking}}, nil
	})
}

func (s *svc) installationReviewEvent(ctx context.Context, tx pgx.Tx, booking, checkout ids.ID, state string) error {
	return s.emit(ctx, tx, "artisan.component.changed.v1", "service_booking", booking, map[string]any{"id": booking, "checkout_ref": checkout, "state": state})
}

func (s *svc) recordInstallationReview(ctx context.Context, req refundRequest, seq int64, obs refundObservation) error {
	if !validRefundObservation(req, obs) || obs.State == "DECLINED" && (obs.Refunded != 0 || obs.Decision != "DECLINED") || obs.Refunded > 0 && obs.Decision != "APPROVED" {
		return returnConflict()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var booking, checkout ids.ID
		var state, current string
		var known bool
		var refunded int64
		e := tx.QueryRow(ctx, `SELECT r.booking_id,q.checkout_ref,r.state,b.state,r.acknowledged_at IS NOT NULL,r.refunded_minor
 FROM provider_installation_remedies r JOIN artisan_service_bookings b ON b.id=r.booking_id
 JOIN provider_mixed_checkouts x ON x.booking_id=r.booking_id JOIN vendor_commerce_quotes q ON q.id=x.quote_id
 WHERE r.return_id=$1 AND r.observation=$2 AND r.request=$3::jsonb FOR UPDATE OF r,b`, req.Return, seq, req).Scan(&booking, &checkout, &state, &current, &known, &refunded)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, `UPDATE provider_installation_remedies SET acknowledged_at=coalesce(acknowledged_at,now()),
 state=$2,refunded_minor=$3,reconcile_at=now()+CASE WHEN $2='PENDING_PAYMENT' THEN interval '1 minute' ELSE interval '1 hour' END WHERE return_id=$1`, req.Return, obs.State, obs.Refunded); e != nil {
			return e
		}
		if known && state == obs.State && refunded == obs.Refunded {
			return nil
		}
		if _, e = tx.Exec(ctx, `INSERT INTO provider_installation_remedy_history(return_id,observation,result) VALUES($1,$2,$3)`, req.Return, seq, obs); e != nil {
			return e
		}
		if obs.State == "REFUNDED" && current == "CONFIRMED" {
			var b domainkit.Booking
			e = tx.QueryRow(ctx, `UPDATE artisan_service_bookings b SET state='CANCELLED',version=version+1 WHERE id=$1
 AND visit_state='SCHEDULED' AND state='CONFIRMED' RETURNING `+bookingColumns, booking).Scan(&b.ID, &b.Version, &b.Terms, &b.Digest, &b.State, &b.Expires, &b.Accepted)
			if e != nil {
				return e
			}
			if e = s.bookingEvent(ctx, tx, b); e != nil {
				return e
			}
		}
		if refunded > 0 || obs.Refunded > 0 {
			tag, e := tx.Exec(ctx, `UPDATE provider_service_payment_refs SET refunded_minor=$2,
 review_required=$3<>'REFUNDED' OR coalesce(reversed,false) OR funding_confirmed IS FALSE,observed_at=clock_timestamp()
 WHERE booking_id=$1 AND allocation_ref=$4 AND quote_ref=$5`, booking, obs.Refunded, obs.State, req.Allocation, req.Quote)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return returnConflict()
			}
		}
		return s.installationReviewEvent(ctx, tx, booking, checkout, obs.State)
	})
}
func installationFrozen(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	var blocked bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM provider_installation_remedies WHERE booking_id=$1 AND state<>'DECLINED')", id).Scan(&blocked); err != nil {
		return err
	}
	if blocked {
		return mixedChanged()
	}
	return nil
}
