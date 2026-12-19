package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

func (s *svc) recordContract(ctx context.Context, tx pgx.Tx, c domainkit.ContractStatus, actor ids.ID, action, detail string) error {
	_, e := tx.Exec(ctx, `INSERT INTO artisan_contract_history(contract_id,version,action,actor_ref,detail) VALUES($1,$2,$3,$4,$5)`, c.ID, c.Version, action, actor, detail)
	if e != nil {
		return e
	}
	return s.emit(ctx, tx, "artisan.contract.changed.v1", "service_contract", c.ID, map[string]any{"id": c.ID, "state": c.State, "version": c.Version})
}

func (s *svc) seriesDecision(ctx context.Context, tx pgx.Tx, root, buyer ids.ID, confirmed bool) error {
	c := domainkit.ContractStatus{ID: root, State: "ACTIVE", Version: 1}
	if confirmed {
		if _, e := tx.Exec(ctx, "INSERT INTO artisan_service_contracts(id,state) VALUES($1,'ACTIVE')", root); e != nil {
			return e
		}
		return s.recordContract(ctx, tx, c, buyer, "ACCEPT", "Accepted the complete dated schedule")
	}
	c.State = "TERMINATED"
	e := tx.QueryRow(ctx, `UPDATE artisan_service_contracts SET state='TERMINATED',version=version+1,updated_at=now() WHERE id=$1 AND state<>'TERMINATED' RETURNING version`, root).Scan(&c.Version)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil
	} // An unaccepted hold has no agreement.
	if e != nil {
		return e
	}
	return s.recordContract(ctx, tx, c, buyer, "TERMINATE", "Cancelled future appointments")
}

const contractQuery = `SELECT jsonb_build_object('id',c.id,'version',c.version,'state',c.state,'digest',root.digest,
 'accepted_quote',(SELECT jsonb_build_object('terms',q.terms,'digest',q.digest) FROM artisan_contract_approvals a JOIN artisan_contract_quotes q USING(contract_id,digest)
 WHERE a.contract_id=c.id AND a.accepted_by=root.buyer_ref),
 'previous_id',c.previous_id,'next_id',(SELECT n.id FROM artisan_service_contracts n WHERE n.previous_id=c.id),
 'time_zone',root.snapshot->'slot'->>'time_zone','schedule',root.snapshot->'slot'->'schedule','occurrences',(SELECT jsonb_agg(jsonb_build_object('id',b.id,
 'version',b.version,'state',b.state,'visit_state',b.visit_state,'starts_at',t.starts_at,'ends_at',t.ends_at,
 'digest',b.digest,'report_digest',b.report_digest,
 'missed_count',(SELECT count(*) FROM artisan_occurrence_alerts a WHERE a.booking_id=b.id AND a.kind='MISSED'),
 'replacement_digest',(SELECT r.digest FROM artisan_return_visits r WHERE r.booking_id=b.id AND r.state='PENDING' AND r.version=b.version AND r.prior_slot=b.slot_id),
 'replacement_starts_at',(SELECT r.starts_at FROM artisan_return_visits r WHERE r.booking_id=b.id AND r.state='PENDING' AND r.version=b.version AND r.prior_slot=b.slot_id),
 'invoice',(SELECT jsonb_build_object('id',i.id,'amount_minor',i.amount_minor,'currency',i.currency,'issued_at',i.issued_at,'due_at',i.due_at)
  FROM provider_commercial_invoices i WHERE i.workspace_id=svc.workspace_id AND i.source='SERVICE' AND i.source_id=b.id AND i.issued_at IS NOT NULL),
 'alert',(SELECT a.kind FROM artisan_occurrence_alerts a WHERE a.booking_id=b.id AND a.slot_id=t.id ORDER BY a.created_at DESC LIMIT 1),
 'payment_state',coalesce(payment.state,'NONE'),'authorized_minor',coalesce(payment.amount_minor,0),'refunded_minor',coalesce(payment.refunded_minor,0))
 ORDER BY t.starts_at,b.id) FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 LEFT JOIN LATERAL (SELECT p.state,p.amount_minor,p.refunded_minor FROM artisan_booking_payments p
 WHERE p.booking_id=b.id AND p.buyer_ref=b.buyer_ref ORDER BY p.created_at DESC,p.id DESC LIMIT 1) payment ON true
 WHERE b.contract_id=c.id))
 FROM artisan_service_contracts c JOIN artisan_service_bookings root ON root.id=c.id
 JOIN artisan_service_slots firstslot ON firstslot.id=root.slot_id JOIN artisan_services svc ON svc.id=firstslot.service_id
 WHERE ($1::uuid IS NULL OR c.id=$1) AND `

func (s *svc) contracts(provider bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var id *ids.ID
		if chi.URLParam(r, "id") != "" {
			v, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			id = &v
		}
		actor := domainkit.ActorID(ctx)
		condition := "root.buyer_ref=$2"
		if provider {
			condition = "EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=svc.workspace_id AND m.account_id=$2 AND m.membership='OWNER')"
		} else if !signedBuyer(ctx, actor) {
			domainkit.Fail(w, r, missingBooking())
			return
		}
		rows, e := s.rt.Pool.Query(ctx, contractQuery+condition+" ORDER BY c.id DESC LIMIT 50", id, actor)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		data, e := pgx.CollectRows(rows, pgx.RowTo[domainkit.ServiceContract])
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		for i := range data {
			if e = contractStatements(&data[i]); e != nil {
				domainkit.Fail(w, r, e)
				return
			}
		}
		if id != nil && len(data) != 1 {
			domainkit.Fail(w, r, missingBooking())
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, domainkit.ServiceContracts{Items: data})
	}
}

func (s *svc) manageContract(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var in domainkit.ContractDecision
		s.rt.Command(w, r, "contract."+action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !signedBuyer(ctx, in.Buyer) {
				return domainkit.Change{}, missingBooking()
			}
			if !jobText(in.Reason) || len(in.Reason) > 500 || (action != "renew" && (in.Next != nil || in.NextDigest != "")) {
				return domainkit.Change{}, apperrors.InvalidRequest("Specify the reason and exact agreement.")
			}
			var digest string
			var c domainkit.ContractStatus
			err := tx.QueryRow(ctx, `SELECT c.id,c.state,c.version,b.digest FROM artisan_service_contracts c JOIN artisan_service_bookings b ON b.id=c.id
    WHERE c.id=$1 AND b.buyer_ref=$2 FOR UPDATE OF c`, id, in.Buyer).Scan(&c.ID, &c.State, &c.Version, &digest)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, missingBooking()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if c.Version != in.Version || digest != in.Digest {
				return domainkit.Change{}, slotChanged()
			}
			switch action {
			case "pause", "resume":
				if action == "pause" && c.State != "ACTIVE" || action == "resume" && c.State != "PAUSED" {
					return domainkit.Change{}, slotChanged()
				}
				var future bool
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.contract_id=$1 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED' AND t.starts_at>now())`, id).Scan(&future)
				if err != nil {
					return domainkit.Change{}, err
				}
				if !future {
					return domainkit.Change{}, slotChanged()
				}
				c.State = "ACTIVE"
				if action == "pause" {
					c.State = "PAUSED"
					_, err = tx.Exec(ctx, `UPDATE artisan_visit_codes v SET revoked_at=clock_timestamp() FROM artisan_service_bookings b WHERE b.id=v.booking_id AND b.contract_id=$1 AND b.visit_state='SCHEDULED' AND v.used_at IS NULL AND v.revoked_at IS NULL`, id)
					if err != nil {
						return domainkit.Change{}, err
					}
				}
			case "terminate":
				if c.State == "TERMINATED" {
					return domainkit.Change{}, slotChanged()
				}
				// Stop only scheduled future visits. Service recovery, claim and
				// invoice records for earlier work continue under the old terms.
				rows, e := tx.Query(ctx, `UPDATE artisan_service_bookings b SET state='CANCELLED',version=b.version+1 FROM artisan_service_slots t
 WHERE b.contract_id=$1 AND b.buyer_ref=$2 AND b.state='CONFIRMED' AND b.visit_state='SCHEDULED'
 AND b.slot_id=t.id AND t.starts_at>clock_timestamp() AND NOT EXISTS(SELECT FROM artisan_return_visits rv WHERE rv.replacement_slot=t.id AND NOT rv.reschedule)
 RETURNING `+bookingColumns, id, in.Buyer)
				if e != nil {
					return domainkit.Change{}, e
				}
				visits, e := pgx.CollectRows(rows, pgx.RowToStructByPos[domainkit.Booking])
				if e != nil {
					return domainkit.Change{}, e
				}
				for _, v := range visits {
					if e = s.bookingEvent(ctx, tx, v); e != nil {
						return domainkit.Change{}, e
					}
				}
				if _, e = tx.Exec(ctx, `UPDATE artisan_visit_codes v SET revoked_at=clock_timestamp() FROM artisan_service_bookings b WHERE b.id=v.booking_id AND b.contract_id=$1 AND b.state='CANCELLED' AND v.used_at IS NULL AND v.revoked_at IS NULL`, id); e != nil {
					return domainkit.Change{}, e
				}
				c.State = "TERMINATED"
			case "renew":
				// Both calendars must already have been independently confirmed by the
				// same buyer. Linking them cannot add dates or authorize another charge.
				if in.Next == nil || *in.Next == id || c.State != "ACTIVE" || len(in.NextDigest) != 64 {
					return domainkit.Change{}, slotChanged()
				}
				var renewal domainkit.ContractStatus
				err = tx.QueryRow(ctx, `UPDATE artisan_service_contracts n SET previous_id=$1,version=n.version+1,updated_at=now()
    FROM artisan_service_bookings a JOIN artisan_service_slots t ON t.id=a.slot_id,artisan_service_bookings b JOIN artisan_service_slots u ON u.id=b.slot_id
    WHERE a.id=$1 AND n.id=$2 AND n.id=b.id AND b.buyer_ref=$3 AND b.digest=$4 AND n.state='ACTIVE' AND n.previous_id IS NULL
    AND t.service_id=u.service_id AND b.snapshot->>'property_type'=a.snapshot->>'property_type' AND u.starts_at>now()
    AND NOT EXISTS(SELECT FROM artisan_service_contracts link WHERE link.previous_id=$1)
    AND NOT EXISTS(SELECT FROM artisan_service_bookings x JOIN artisan_service_slots xt ON xt.id=x.slot_id WHERE x.contract_id=$1 AND xt.ends_at>u.starts_at)
    RETURNING n.id,n.state,n.version`, id, *in.Next, in.Buyer, in.NextDigest).Scan(&renewal.ID, &renewal.State, &renewal.Version)
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, slotChanged()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
				if err = s.recordContract(ctx, tx, renewal, in.Buyer, "RENEW", in.Reason); err != nil {
					return domainkit.Change{}, err
				}
			default:
				return domainkit.Change{}, slotChanged()
			}
			c.Version++
			if _, err = tx.Exec(ctx, "UPDATE artisan_service_contracts SET version=$2,state=$3,updated_at=now() WHERE id=$1", id, c.Version, c.State); err != nil {
				return domainkit.Change{}, err
			}
			if err = s.recordContract(ctx, tx, c, in.Buyer, strings.ToUpper(action), in.Reason); err != nil {
				return domainkit.Change{}, err
			}
			return domainkit.Change{Body: c, Audit: &audit.Event{Action: "service_contract." + action, TargetType: "service_contract", TargetID: id}}, nil
		})
	}
}

// Reminder/escalation records are immutable per actual slot. A replacement
// slot gets its own deadline without changing the prior service history.
func (s *svc) contractAlerts(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `WITH candidates AS (
 SELECT b.id,b.slot_id,CASE WHEN t.ends_at<=now() THEN CASE WHEN c.state='PAUSED' THEN 'SUSPENDED' ELSE 'MISSED' END ELSE 'DUE' END kind
 FROM artisan_service_bookings b JOIN artisan_service_contracts c ON c.id=b.contract_id JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE b.state='CONFIRMED' AND b.visit_state='SCHEDULED' AND t.closed_at IS NULL
 AND (t.ends_at<=now() OR (c.state='ACTIVE' AND t.starts_at BETWEEN now() AND now()+interval '24 hours'))
 AND NOT EXISTS(SELECT FROM artisan_occurrence_alerts a WHERE a.booking_id=b.id AND a.slot_id=t.id AND
 ((t.ends_at>now() AND a.kind='DUE') OR (t.ends_at<=now() AND a.kind IN ('SUSPENDED','MISSED'))))
 ORDER BY t.starts_at,b.id LIMIT 50 FOR UPDATE OF b SKIP LOCKED)
 INSERT INTO artisan_occurrence_alerts(booking_id,slot_id,kind) SELECT id,slot_id,kind FROM candidates ON CONFLICT DO NOTHING
 RETURNING booking_id,slot_id,kind`)
		if e != nil {
			return e
		}
		type notice struct {
			Booking, Slot ids.ID
			Kind          string
		}
		notices, e := pgx.CollectRows(rows, pgx.RowToStructByPos[notice])
		if e != nil {
			return e
		}
		for _, n := range notices {
			if e = s.notifyOccurrence(ctx, tx, n.Booking, n.Slot, n.Kind); e != nil {
				return e
			}
		}
		return nil
	})
}
