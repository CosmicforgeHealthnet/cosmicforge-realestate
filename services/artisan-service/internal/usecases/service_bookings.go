package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const bookingColumns = `b.id,b.version,b.snapshot,b.digest,b.state,b.expires_at,b.accepted_at`
const bookingScope = `SELECT s.id,s.workspace_id,c.id,l.id,c.verification_id,l.verification_id,l.subject_id,p.id,l.requirement_key,c.category_key ` + publishedServiceAccess + " AND s.id=$1 AND s.version=$2"

func getBookingScope(ctx context.Context, db querier, id ids.ID, revision int64, lock bool) (saleScope, error) {
	var v saleScope
	sql := bookingScope
	if lock {
		sql += " FOR SHARE OF s,g,cg,c,l,r,w,a,draft,rev"
	}
	err := db.QueryRow(ctx, sql, id, revision).Scan(&v.Product, &v.Workspace, &v.Category, &v.Legal, &v.CategoryProof, &v.LegalProof, &v.Subject, &v.Policy, &v.Requirement, &v.Key)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, slotChanged()
	}
	if lock && err == nil {
		err = requireIntake(ctx, db, Role, v.Workspace)
	}
	return v, err
}

func (s *svc) bookingEvent(ctx context.Context, tx pgx.Tx, b domainkit.Booking) error {
	if b.State == "CANCELLED" {
		if err := checkOperatorAvailability(ctx, tx, b.ID, nil, nil); err != nil {
			return err
		}
		if b.Terms.Contract != nil {
			// A privately agreed replacement must not become a public slot.
			if _, err := tx.Exec(ctx, `UPDATE artisan_service_slots t SET closed_at=clock_timestamp()
 FROM artisan_return_visits r WHERE r.booking_id=$1 AND r.reschedule AND r.replacement_slot=t.id AND t.closed_at IS NULL`, b.ID); err != nil {
				return err
			}
		}
	}
	if b.State == "CANCELLED" || b.State == "EXPIRED" && b.Terms.Service.Crew > 1 {
		if err := releaseCrew(ctx, tx, b.ID, b.State); err != nil {
			return err
		}
	}
	// Confirmation locks the exact agreement. Only a scoped booking
	// readback can reveal the terms, payer, quote or amount.
	if b.State == "CONFIRMED" {
		if err := s.emit(ctx, tx, "artisan.service_quote.locked.v1", "service_booking", b.ID, map[string]any{"id": b.ID, "version": b.Version, "state": "LOCKED"}); err != nil {
			return err
		}
	}
	return s.emit(ctx, tx, "artisan.booking.changed.v1", "service_booking", b.ID, map[string]any{"id": b.ID, "version": b.Version, "state": b.State, "service_id": b.Terms.Service.ID})
}
func (s *svc) expireBookings(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH due AS (SELECT id FROM artisan_service_bookings WHERE state='HELD' AND expires_at<=now() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_service_bookings b SET state='EXPIRED',version=version+1 FROM due WHERE b.id=due.id RETURNING `+bookingColumns)
		if e != nil {
			return e
		}
		list, e := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.Booking])
		if e != nil {
			return e
		}
		for _, b := range list {
			if e = s.bookingEvent(ctx, tx, b); e != nil {
				return e
			}
		}
		return nil
	})
}

func (s *svc) buyerBooking(action string) http.HandlerFunc {
	contractApproval := action == "contract-accept"
	if contractApproval {
		action = "accept"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		id := ids.New()
		if action != "hold" {
			var err error
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		var in domainkit.BuyerBooking
		var rosters []scheduledRoster
		var evidence saleChecks
		var service ids.ID
		var revision int64
		pre := func(ctx context.Context) error {
			if !signedBuyer(ctx, in.Buyer) {
				return missingBooking()
			}
			if in.Maintenance != nil && (!contractApproval || in.Maintenance.ValidateV7() != nil) || (contractApproval && len(in.ContractQuote) != 64) || (in.ContractQuote != "" && action != "accept") {
				return slotChanged()
			}
			service, revision = in.Service, in.Revision
			if action != "hold" {
				var state, digest string
				var version int64
				e := s.rt.Pool.QueryRow(ctx, `SELECT t.service_id,t.service_version,b.state,b.digest,b.version FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE b.id=$1 AND b.buyer_ref=$2`+marketplaceBooking, id, in.Buyer).Scan(&service, &revision, &state, &digest, &version)
				if errors.Is(e, pgx.ErrNoRows) {
					return missingBooking()
				}
				if e != nil {
					return e
				}
				if version != in.Version || digest != in.Digest {
					return slotChanged()
				}
				if action == "cancel" {
					return nil
				}
				if state != "HELD" {
					return slotChanged()
				}
			}
			scope, e := getBookingScope(ctx, s.rt.Pool, service, revision, false)
			if e != nil {
				return e
			}
			evidence, e = s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, time.Now().AddDate(10, 0, 0)}, Role)
			if e == nil && action == "accept" {
				rosters, e = s.reviewSlotRosters(ctx, id, in.Buyer)
			}
			return e
		}
		s.rt.CommandWithPre(w, r, "booking."+action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if action != "cancel" {
				scope, e := getBookingScope(ctx, tx, service, revision, true)
				if e != nil {
					return domainkit.Change{}, e
				}
				if evidence.scopes[0] != scope {
					return domainkit.Change{}, slotChanged()
				}
			}
			var b domainkit.Booking
			var err error
			if action == "hold" {
				b, err = s.holdBooking(ctx, tx, id, in, evidence.validUntil, nil)
			} else {
				next := "CONFIRMED"
				guard := "b.state='HELD' AND b.expires_at>clock_timestamp() AND t.closed_at IS NULL AND t.ends_at<$5::timestamptz"
				if action == "cancel" {
					next = "CANCELLED"
					guard = "(b.state='CONFIRMED' OR (b.state='HELD' AND b.expires_at>clock_timestamp()))"
				}
				args := []any{id, in.Buyer, in.Version, next}
				if action == "accept" {
					args = append(args, evidence.validUntil)
				}
				err = tx.QueryRow(ctx, `UPDATE artisan_service_bookings b SET state=$4,version=version+1,
 accepted_at=CASE WHEN $4='CONFIRMED' THEN clock_timestamp() ELSE accepted_at END FROM artisan_service_slots t
 WHERE b.id=$1 AND b.slot_id=t.id AND b.buyer_ref=$2`+marketplaceBooking+`AND b.version=$3 AND NOT EXISTS(SELECT FROM provider_mixed_checkouts WHERE booking_id=b.id) AND t.starts_at>clock_timestamp() AND NOT EXISTS(SELECT FROM artisan_return_visits rv WHERE rv.replacement_slot=t.id AND NOT rv.reschedule) AND `+guard+" RETURNING "+bookingColumns,
					args...).Scan(&b.ID, &b.Version, &b.Terms, &b.Digest, &b.State, &b.Expires, &b.Accepted)
			}
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, slotChanged()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if b.Terms.Contract != nil && action != "hold" {
				if err = s.decideSeries(ctx, tx, b, in.Buyer, evidence.validUntil); err != nil {
					return domainkit.Change{}, err
				}
			}
			if action == "accept" {
				if b.Terms.Contract != nil {
					if err = approveContractQuote(ctx, tx, b, in); err != nil {
						return domainkit.Change{}, err
					}
				} else if in.ContractQuote != "" {
					return domainkit.Change{}, slotChanged()
				}
				if err = recordMaintenanceSeries(ctx, tx, b, in); err != nil {
					return domainkit.Change{}, err
				}
				b.Maintenance = in.Maintenance
				if err = assignSlotRosters(ctx, tx, b, rosters); err != nil {
					return domainkit.Change{}, err
				}
			}
			if b.State == "CANCELLED" && b.Terms.Quote != nil {
				if _, err = tx.Exec(ctx, "UPDATE artisan_service_slots SET closed_at=now() WHERE id=$1", b.Terms.Slot.ID); err != nil {
					return domainkit.Change{}, err
				}
			}
			if err = s.bookingEvent(ctx, tx, b); err != nil {
				return domainkit.Change{}, err
			}
			return domainkit.Change{Body: b, Audit: &audit.Event{Action: "service_booking." + action, TargetType: "service_booking", TargetID: id}}, nil
		})
	}
}

func (s *svc) holdBooking(ctx context.Context, tx pgx.Tx, id ids.ID, in domainkit.BuyerBooking, validUntil time.Time, contract *ids.ID) (domainkit.Booking, error) {
	b := domainkit.Booking{ID: id, Version: 1, State: "HELD"}
	slot := &b.Terms.Slot
	err := tx.QueryRow(ctx, `SELECT t.schedule,t.id,t.starts_at,t.ends_at,t.region,t.zone`+availableSlots+`
 AND (t.series_id IS NULL OR t.occurrence=1 OR $5) AND t.id=$1 AND t.service_id=$2 AND t.service_version=$3 AND t.ends_at<$4 FOR UPDATE OF t FOR SHARE OF m,a`, in.Slot, in.Service, in.Revision, validUntil, contract != nil).Scan(&slot.Schedule, &slot.ID, &slot.Start, &slot.End, &slot.Region, &slot.Zone)
	if err != nil {
		return b, err
	}
	rows, err := tx.Query(ctx, publicOfferings+" AND s.id=$1 AND s.version=$2", in.Service, in.Revision)
	if err != nil {
		return b, err
	}
	offer, err := pgx.CollectExactlyOneRow(rows, scanPublicService)
	if err != nil {
		return b, err
	}
	if !fixedVisit(offer, slot.Schedule != nil) || !slices.Contains(offer.PropertyTypes, in.Property) {
		return b, slotChanged()
	}
	b.Terms.Service, b.Terms.Property = offer, in.Property
	slot.Start, slot.End = slot.Start.UTC(), slot.End.UTC()
	first := slot.Schedule != nil && contract == nil
	if first {
		contract = &id
	}
	b.Terms.Contract = contract
	raw, err := json.Marshal(b.Terms)
	if err != nil {
		return b, err
	}
	b.Digest = security.SHA256Hex(raw)
	rows, err = tx.Query(ctx, `UPDATE artisan_service_bookings b SET state='EXPIRED',version=version+1
 WHERE slot_id=$1 AND state='HELD' AND expires_at<=clock_timestamp() RETURNING `+bookingColumns, in.Slot)
	if err != nil {
		return b, err
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.Booking])
	if err != nil {
		return b, err
	}
	for _, old := range due {
		if err = s.bookingEvent(ctx, tx, old); err != nil {
			return b, err
		}
	}
	err = tx.QueryRow(ctx, `INSERT INTO artisan_service_bookings(id,slot_id,buyer_ref,snapshot,digest,state,expires_at,contract_id)
 SELECT $1,$2,$3,$4,$5,'HELD',least($6::timestamptz,clock_timestamp()+interval '10 minutes'),$7 WHERE $6>clock_timestamp()
 ON CONFLICT DO NOTHING RETURNING expires_at`, id, in.Slot, in.Buyer, raw, b.Digest, slot.Start, contract).Scan(&b.Expires)
	if err == nil && first {
		rows, e := tx.Query(ctx, "SELECT id FROM artisan_service_slots WHERE series_id=$1 AND occurrence>1 ORDER BY occurrence", slot.ID)
		if e != nil {
			return b, e
		}
		rest, e := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if e != nil {
			return b, e
		}
		if len(rest) != slot.Schedule.Count-1 {
			return b, slotChanged()
		}
		for _, key := range rest {
			in.Slot = key
			visit, e := s.holdBooking(ctx, tx, ids.New(), in, validUntil, contract)
			if e != nil {
				return b, e
			}
			if e = s.bookingEvent(ctx, tx, visit); e != nil {
				return b, e
			}
		}
		_, err = tx.Exec(ctx, "UPDATE artisan_service_bookings SET expires_at=$2 WHERE contract_id=$1", id, b.Expires)
	}
	return b, err
}

const appointmentColumns = bookingColumns + `,jsonb_build_object('worker',coalesce(
 (SELECT string_agg(q.worker_name,', ' ORDER BY ca.lead_worker DESC,ca.id) FROM artisan_crew_assignments ca
 JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id JOIN artisan_worker_checks q ON q.id=sh.qualification_id
 WHERE ca.booking_id=b.id AND ca.slot_id=t.id AND ca.released_at IS NULL AND b.state='CONFIRMED'),
 (SELECT display_name FROM domain_accounts WHERE id=t.worker_id AND coalesce((b.snapshot->'service'->>'crew_size')::int,0)<=1)),
 'delay',` + delayProjection + `,
 'arrival',(SELECT jsonb_build_object('observed_at',ar.observed_at,'received_at',ar.received_at,'status',CASE WHEN ar.report_id IS NULL THEN 'UNVERIFIED' ELSE coalesce(ad.status,'PENDING') END,'decided_at',ad.decided_at) FROM artisan_arrival_reports ar LEFT JOIN artisan_arrival_decisions ad ON ad.report_id=ar.report_id WHERE ar.booking_id=b.id AND ar.slot_id=t.id AND ar.worker_id=` + currentLead + `),
 'current_slot',CASE WHEN b.snapshot->'slot'->>'id'<>t.id::text THEN jsonb_build_object('id',t.id,'starts_at',t.starts_at,'ends_at',t.ends_at,'region',t.region,'time_zone',t.zone) END,
 'return_time',(SELECT jsonb_build_object('starts_at',rv.starts_at,'ends_at',rv.ends_at,'digest',rv.digest) FROM artisan_return_visits rv WHERE rv.booking_id=b.id AND rv.state='PENDING' AND rv.version=b.version),
 'state',b.visit_state,'report_digest',b.report_digest,
 'emergency_caps',(SELECT jsonb_agg(jsonb_build_object('version',c.version,'previous_cap_minor',c.previous_minor,'cap_minor',c.cap_minor,'reason',c.reason,'authorized_at',c.authorized_at) ORDER BY c.version) FROM artisan_emergency_caps c WHERE c.booking_id=b.id),
 'changes',(SELECT jsonb_agg(jsonb_build_object('version',c.version,'description',c.description,'addition_minor',c.addition_minor,
 'revised_minor',c.revised_minor,'digest',c.digest,'state',c.state,'decision_note',c.decision_note) ORDER BY c.version)
 FROM artisan_job_changes c WHERE c.booking_id=b.id),
 'code_until',(SELECT expires_at FROM artisan_visit_codes WHERE booking_id=b.id AND revoked_at IS NULL AND used_at IS NULL AND expires_at>clock_timestamp()),
 'certificate',(SELECT to_jsonb(c)||jsonb_build_object('kind','ARTISAN_WORK_RECORD') FROM artisan_job_certificates c WHERE c.booking_id=b.id),
 'history',(SELECT jsonb_agg(jsonb_build_object('work',(SELECT w.report FROM artisan_visit_work w WHERE w.booking_id=h.booking_id AND w.version=h.version),'version',h.version,'state',h.state,'action',h.action,'detail',h.detail,'at',h.created_at,
 'evidence_count',(SELECT count(*) FROM artisan_visit_evidence e WHERE e.booking_id=b.id AND e.version=h.version)) ORDER BY h.version)
 FROM artisan_visit_history h WHERE h.booking_id=b.id))`

func (s *svc) listBookings(provider bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		actor := domainkit.ActorID(ctx)
		query := "SELECT " + appointmentColumns + "," + workmanshipProjection + " FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.buyer_ref=$1" + marketplaceBooking
		args := []any{actor}
		if provider {
			workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
			if e != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
				return
			}
			query = "SELECT " + appointmentColumns + "," + workmanshipProjection + ` FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id WHERE m.account_id=$1 AND m.membership='OWNER' AND m.workspace_id=$2 AND t.worker_id=$1`
			args = append(args, workspace)
		} else if !signedBuyer(ctx, actor) {
			domainkit.Fail(w, r, missingBooking())
			return
		}
		rows, e := s.rt.Pool.Query(ctx, query+" AND (b.state<>'HELD' OR b.contract_id IS NULL OR b.contract_id=b.id) ORDER BY b.id DESC LIMIT 100", args...)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		list, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domainkit.Appointment, error) {
			var b domainkit.Appointment
			e := row.Scan(&b.ID, &b.Version, &b.Terms, &b.Digest, &b.State, &b.Expires, &b.Accepted, &b.Visit, &b.Warranty)
			if provider && b.Terms.Quote != nil {
				b.Terms.Quote.Demand.Access = ""
			}
			return b, e
		})
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, 200, map[string]any{"items": list})
	}
}

// The initial acceptance covers every held date. Cancellation leaves historical
// and in-progress work untouched, including any associated claim rights.
func (s *svc) decideSeries(ctx context.Context, tx pgx.Tx, b domainkit.Booking, buyer ids.ID, until time.Time) error {
	contract := *b.Terms.Contract
	plan := b.Terms.Slot.Schedule
	if plan == nil || (contract != b.ID && (b.State == "CONFIRMED" || b.Accepted == nil)) {
		return slotChanged()
	}
	guard := "(b.state='CONFIRMED' OR b.state='HELD') AND b.visit_state='SCHEDULED'"
	args := []any{contract, b.ID, buyer, b.State}
	if b.State == "CONFIRMED" {
		guard = "b.state='HELD' AND b.expires_at>clock_timestamp() AND t.closed_at IS NULL AND t.ends_at<$5"
		args = append(args, until)
	}
	rows, err := tx.Query(ctx, `UPDATE artisan_service_bookings b SET state=$4,version=b.version+1,
 accepted_at=CASE WHEN $4='CONFIRMED' THEN clock_timestamp() ELSE accepted_at END FROM artisan_service_slots t
 WHERE b.contract_id=$1 AND b.id<>$2 AND b.buyer_ref=$3 AND b.slot_id=t.id AND t.starts_at>clock_timestamp() AND NOT EXISTS(SELECT FROM artisan_return_visits rv WHERE rv.replacement_slot=t.id AND NOT rv.reschedule) AND `+guard+" RETURNING "+bookingColumns, args...)
	if err != nil {
		return err
	}
	visits, err := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.Booking])
	if err != nil {
		return err
	}
	if b.State == "CONFIRMED" && len(visits) != plan.Count-1 {
		return slotChanged()
	}
	for _, visit := range visits {
		if err = s.bookingEvent(ctx, tx, visit); err != nil {
			return err
		}
	}
	return s.seriesDecision(ctx, tx, contract, buyer, b.State == "CONFIRMED")
}
