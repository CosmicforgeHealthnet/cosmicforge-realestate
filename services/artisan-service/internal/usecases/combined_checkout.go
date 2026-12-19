package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"reflect"
	"time"
)

func (s *svc) verifyInstallation(ctx context.Context, q domainkit.CommerceQuote, goods []saleScope) error {
	v := q.Visit
	svc := v.Terms.Service
	scope, e := getBookingScope(ctx, s.rt.Pool, svc.ID, svc.Version, false)
	if e != nil {
		return e
	}
	if len(goods) != 1 || (v.Partnership == nil && (scope.Workspace != goods[0].Workspace || scope.LegalProof != goods[0].LegalProof)) ||
		v.Partnership != nil && (scope.Workspace == goods[0].Workspace || scope.LegalProof == goods[0].LegalProof) {
		return mixedChanged()
	}
	checks, e := s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, s.rt.Now().AddDate(1, 0, 0)}, Role)
	if e != nil {
		return e
	}
	if !checks.validUntil.After(v.Terms.Slot.End) {
		return mixedChanged()
	}
	if svc.Crew > 1 {
		digest, e := s.reviewInstallationCrew(ctx, v.Terms.Slot.ID, svc)
		if e != nil {
			return e
		}
		return compareInstallationCrew(ctx, s.rt.Pool, q, digest)
	}
	return nil
}

// Lock the same role grants, approved legal identity, service, worker and
// category as the original quote before accepting new obligations.
func lockInstallation(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote, goods []saleScope) error {
	v := q.Visit
	svc := v.Terms.Service
	scope, e := getBookingScope(ctx, tx, svc.ID, svc.Version, true)
	if e != nil {
		return e
	}
	if len(goods) != 1 || len(q.Categories) > 0 && scope.Key != svc.Category {
		return mixedChanged()
	}
	if v.Partnership != nil {
		if e := checkPartnership(ctx, tx, v.Package, v.Partnership.Digest, scope, &goods[0], true); e != nil {
			return e
		}
	} else if goods[0].Workspace != scope.Workspace || goods[0].LegalProof != scope.LegalProof {
		return mixedChanged()
	}
	var ok bool
	e = tx.QueryRow(ctx, `SELECT true FROM provider_mixed_checkouts x JOIN provider_mixed_packages p ON p.id=x.package_id
 WHERE x.quote_id=$1 AND x.service_scope=$2::jsonb AND x.package_id=$3 AND p.version=$4 AND p.workspace_id=$5 AND `+activeMixed+" FOR SHARE OF p",
		q.ID, scope, v.Package, v.Version, goods[0].Workspace).Scan(&ok)
	if e == nil && svc.Crew > 1 {
		_, e = lockInstallationCrew(ctx, tx, q)
	}
	return mixedError(e)
}

func verifyInstallationHold(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote, hold ids.ID) error {
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM provider_mixed_checkouts x JOIN artisan_service_bookings b ON b.id=x.booking_id
 JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE x.quote_id=$1 AND x.hold_id=$2 AND b.id=$3 AND b.state='HELD' AND b.expires_at>clock_timestamp() AND t.closed_at IS NULL
 AND NOT EXISTS(SELECT FROM vendor_pickup_reservations r JOIN vendor_pickup_windows w ON w.id=r.window_id WHERE r.hold_id=$2 AND w.ends_at>t.starts_at)
 FOR SHARE OF b,t`, q.ID, hold, q.Visit.Booking).Scan(&ok)
	return mixedError(e)
}

func (s *svc) holdInstallation(ctx context.Context, tx pgx.Tx, q domainkit.CommerceQuote, h domainkit.CommerceHold, buyer ids.ID) error {
	v := q.Visit
	t := v.Terms
	in := domainkit.BuyerBooking{Buyer: buyer, BookingInput: domainkit.BookingInput{Service: t.Service.ID, Revision: t.Service.Version, Property: t.Property, Slot: t.Slot.ID}}
	b, e := s.holdBooking(ctx, tx, v.Booking, in, t.Slot.End.Add(time.Microsecond), nil)
	if e != nil {
		return mixedError(e)
	}
	if !reflect.DeepEqual(b.Terms, t) || b.Expires.Before(h.Expires) {
		return mixedChanged()
	}
	if _, e = tx.Exec(ctx, "UPDATE artisan_service_bookings SET expires_at=$2 WHERE id=$1", b.ID, h.Expires); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, "UPDATE provider_mixed_checkouts SET booking_id=$2,hold_id=$3 WHERE quote_id=$1 AND booking_id IS NULL", q.ID, b.ID, h.ID)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return mixedChanged()
	}
	if t.Service.Crew > 1 {
		team, err := lockInstallationCrew(ctx, tx, q)
		if err != nil {
			return err
		}
		if err = insertCrew(ctx, tx, b.ID, team.Owner, team.Job, team.Shifts); err != nil {
			return err
		}
	}
	return s.bookingEvent(ctx, tx, b)
}

func (s *svc) installationState(ctx context.Context, tx pgx.Tx, checkout ids.ID, h domainkit.CommerceHold) error {
	var booking *ids.ID
	e := tx.QueryRow(ctx, "SELECT booking_id FROM provider_mixed_checkouts WHERE quote_id=$1", h.Quote).Scan(&booking)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	}
	if e != nil {
		return e
	}
	if booking != nil && h.State != "HELD" {
		if h.State == "PAYMENT_PENDING" {
			// A pending payment can outlive the normal checkout TTL. A finite,
			// encodable timestamp keeps the slot reserved until authoritative readback.
			tag, e := tx.Exec(ctx, `UPDATE artisan_service_bookings SET expires_at='9999-12-31T00:00:00Z' WHERE id=$1 AND state='HELD' AND expires_at>clock_timestamp()`, *booking)
			if e != nil {
				return e
			}
			if tag.RowsAffected() != 1 {
				return mixedChanged()
			}
		} else {
			next := h.State
			if next == "PAID" {
				next = "CONFIRMED"
				tag, e := tx.Exec(ctx, `INSERT INTO provider_service_payment_refs(booking_id,quote_ref,intent_ref,allocation_ref,amount_minor,fee_minor,tax_minor,currency)
 SELECT x.booking_id,a.quote_ref,a.intent_ref,a.allocation_ref,x.labour_minor,x.labour_fee_minor,x.labour_tax_minor,'NGN'
 FROM provider_mixed_checkouts x JOIN vendor_payment_operations a USING(hold_id)
 WHERE x.hold_id=$1 AND a.payment_state='VERIFIED_SUCCESS' AND a.allocation_ref IS NOT NULL`, h.ID)
				if e != nil {
					return e
				}
				if tag.RowsAffected() != 1 {
					return mixedChanged()
				}
			}
			var b domainkit.Booking
			e = tx.QueryRow(ctx, `UPDATE artisan_service_bookings b SET state=$2,version=version+1,expires_at=$3,
 accepted_at=CASE WHEN $2='CONFIRMED' THEN clock_timestamp() ELSE accepted_at END
 WHERE b.id=$1 AND state='HELD' RETURNING `+bookingColumns, *booking, next, h.Expires).Scan(&b.ID, &b.Version, &b.Terms, &b.Digest, &b.State, &b.Expires, &b.Accepted)
			if errors.Is(e, pgx.ErrNoRows) && next != "CONFIRMED" {
				e = nil
			}
			if e != nil {
				return e
			}
			if !b.ID.IsZero() {
				if e = s.bookingEvent(ctx, tx, b); e != nil {
					return e
				}
				if e = s.emit(ctx, tx, "artisan.component.changed.v1", "service_booking", b.ID, map[string]any{"id": b.ID, "checkout_ref": checkout, "state": next}); e != nil {
					return e
				}
			}
		}
	}
	return s.emit(ctx, tx, "artisan.combined_checkout.changed.v1", "commerce_hold", h.ID, map[string]any{"checkout_ref": checkout, "state": h.State})
}

func (s *svc) mixedTransaction(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var raw json.RawMessage
		actor := domainkit.ActorID(r.Context())
		if buyer && !signedBuyer(r.Context(), actor) {
			domainkit.Fail(w, r, commitmentMissing())
			return
		}
		e = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('id',q.checkout_ref,'package_id',p.id,'version',p.version,
 'installation_review',(SELECT jsonb_build_object('return_id',r.return_id,'state',r.state,'refunded_minor',r.refunded_minor,
 'amount_minor',(r.request->>'amount_minor')::bigint) FROM provider_installation_remedies r WHERE r.booking_id=b.id),
 'maintenance_contract_id',CASE WHEN $3 THEN (SELECT contract_id FROM provider_package_maintenance WHERE quote_id=q.id AND accepted_by=$2) END,
 'hold_state',h.state,'order_id',o.id,'order_state',o.state,'booking_id',b.id,'booking_state',b.state,'visit_state',b.visit_state,
 'accepted_report_digest',CASE WHEN b.state='CONFIRMED' AND b.visit_state='COMPLETED' AND EXISTS(
 SELECT FROM artisan_visit_history h WHERE h.booking_id=b.id AND h.version=b.version AND h.state='COMPLETED' AND h.action='accept'
 AND h.actor_ref=q.buyer_ref AND h.actor_domain='marketplace' AND h.digest=b.report_digest)
 AND NOT EXISTS(SELECT FROM vendor_warranty_claims c JOIN artisan_warranty_jobs j ON j.workmanship_id=c.workmanship_id OR j.service_warranty_id=c.service_warranty_id
 WHERE j.booking_id=b.id AND c.state<>'ACCEPTED') THEN b.report_digest END,
 'labour_minor',x.labour_minor,'labour_fee_minor',x.labour_fee_minor,'labour_tax_minor',x.labour_tax_minor,'allocation_id',a.allocation_ref,
 'payment_state',a.payment_state,'currency','NGN','expires_at',q.expires_at)
 FROM provider_mixed_checkouts x JOIN provider_mixed_packages p ON p.id=x.package_id
 JOIN vendor_commerce_quotes q ON q.id=x.quote_id LEFT JOIN vendor_checkout_holds h ON h.quote_id=q.id
 LEFT JOIN vendor_seller_orders o ON o.id=x.order_id LEFT JOIN artisan_service_bookings b ON b.id=x.booking_id
 LEFT JOIN vendor_payment_operations a ON a.hold_id=h.id WHERE q.checkout_ref=$1 AND CASE WHEN $3 THEN q.buyer_ref=$2 ELSE p.created_by=$2 OR EXISTS(
 SELECT FROM provider_package_partners partner JOIN provider_workspaces w ON w.id=partner.installer AND w.created_by=partner.installer_owner
 WHERE partner.package_id=p.id AND partner.installer_owner=$2) END`, id, actor, buyer).Scan(&raw)
		if errors.Is(e, pgx.ErrNoRows) {
			e = commitmentMissing()
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, raw)
	}
}
