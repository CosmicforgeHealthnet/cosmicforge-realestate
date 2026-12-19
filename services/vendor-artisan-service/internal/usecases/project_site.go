package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) siteEntry(receipt bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input domainkit.ProjectAction
		var v projectScope
		op := "usage"
		if receipt {
			op = "receipts"
		}
		pre := func(ctx context.Context) error {
			var e error
			v, e = s.projectScope(ctx, id, false)
			if e != nil {
				return e
			}
			switch input.Action {
			case "RECEIVE":
				if !receipt {
					return staleProject()
				}
			case "CONSUME", "WASTE", "LOSS", "RETURN":
				if receipt {
					return staleProject()
				}
			default:
				return staleProject()
			}
			if !validStockQuantity(input.Quantity, v.Item.Unit) || input.Reference.ValidateV7() != nil || !jobText(input.Reason) {
				return staleProject()
			}
			return nil
		}
		s.rt.CommandWithPre(w, r, "project."+op, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			field, bound := "used", "o.received-o.used"
			if receipt {
				field, bound = "received", "b.qty-o.received"
			}
			tag, e := tx.Exec(ctx, "UPDATE project_supply_orders o SET "+field+"=o."+field+`+$3::text::numeric,version=o.version+1 FROM project_supply_offers b
 WHERE o.id=$1 AND o.offer_id=b.id AND b.request_id=$2 AND o.version=$4 AND o.dispatched_at IS NOT NULL AND `+bound+">=$3::text::numeric", input.Order, id, input.Quantity, input.Version)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staleProject()
			}
			entry := ids.New()
			tag, e = tx.Exec(ctx, `INSERT INTO project_site_entries(id,order_id,reference,actor_id,action,qty,reason)
 VALUES($1,$2,$3,$4,$5,$6::text::numeric,$7) ON CONFLICT DO NOTHING`, entry, input.Order, input.Reference, v.Contractor, input.Action, input.Quantity, input.Reason)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, staleProject()
			}
			action := strings.ToLower(input.Action)
			e = s.supplyEvent(ctx, tx, input.Order, action, input.Version+1)
			return domainkit.Change{Body: map[string]any{"id": entry, "version": input.Version + 1}, Audit: &audit.Event{Action: "project." + action, TargetType: "site_entry", TargetID: entry}}, e
		})
	}
}

func (s *svc) siteInvites(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT p.id,jsonb_build_object('id',p.id,'item',p.item-'ceiling_minor','deadline',p.deadline,
 'listings',jsonb_agg(jsonb_build_object('listing_id',i.listing_id,'listing_version',i.listing_version,'offer_id',b.id,
 'invoice',(SELECT r.payload FROM project_invoice_readback r WHERE r.order_id=o.id),'amount_minor',b.amount,'order_id',o.id,'version',o.version,'expired_at',o.expired_at,'dispatched_at',o.dispatched_at,'received',o.received::text)))
 FROM project_supply_requests p JOIN project_supply_invites i ON i.request_id=p.id
 JOIN provider_workspaces w ON w.id=i.workspace_id AND w.created_by=$1
 JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='VENDOR' AND g.state='ACTIVE'
 LEFT JOIN project_supply_offers b ON b.request_id=i.request_id AND b.listing_id=i.listing_id
 LEFT JOIN project_supply_orders o ON o.offer_id=b.id
 WHERE ($2::uuid IS NULL OR p.id<$2) AND (p.deadline>now() OR o.id IS NOT NULL)
 GROUP BY p.id ORDER BY p.id DESC LIMIT 51`)
}

func (s *svc) readSupply(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	v, e := s.projectScope(ctx, id, false, true)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if v.Item.Kind == "TRADE" {
		j, e := scanJob(s.rt.Pool.QueryRow(ctx, "SELECT "+jobColumns+" FROM artisan_job_requests j WHERE j.id=$1 AND j.buyer_ref=j.id", id))
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var visit json.RawMessage
		if j.Booking != nil {
			e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('id',b.id,'version',b.version,'state',b.visit_state,'report_digest',b.report_digest,
 'workmanship',(SELECT `+projectWorkmanship+` FROM project_trade_warranties pw WHERE pw.booking_id=b.id AND pw.request_id=b.buyer_ref),
 'worker_names',(SELECT jsonb_agg(q.worker_name ORDER BY ca.lead_worker DESC,ca.id) FROM artisan_crew_assignments ca
 JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id JOIN artisan_worker_checks q ON q.id=sh.qualification_id
 WHERE ca.booking_id=b.id AND ca.slot_id=b.slot_id AND ca.released_at IS NULL)) FROM artisan_service_bookings b WHERE b.id=$1 AND b.buyer_ref=$2`, *j.Booking, id).Scan(&visit)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
		}
		domainkit.Data(w, 200, map[string]any{"job": j, "visit": visit})
		return
	}
	var raw json.RawMessage
	e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('id',p.id,'version',p.version,'item',p.item,'remaining',(p.qty-p.allocated)::text,'committed_minor',p.committed,
 'deadline',p.deadline,'offers',coalesce((SELECT jsonb_agg(jsonb_build_object('id',b.id,'terms',b.terms-'lot_id',
 'invoice',(SELECT r.payload FROM project_invoice_readback r WHERE r.order_id=o.id),'order_id',o.id,'version',o.version,'dispatched_at',o.dispatched_at,'received',o.received::text,'available',(o.received-o.used)::text,
 'entries',(SELECT jsonb_agg(jsonb_build_object('id',x.id,'reference',x.reference,'action',x.action,'quantity',x.qty::text,'reason',x.reason,'at',x.created_at) ORDER BY x.id)
 FROM project_site_entries x WHERE x.order_id=o.id)) ORDER BY b.id) FROM project_supply_offers b LEFT JOIN project_supply_orders o ON o.offer_id=b.id
 WHERE b.request_id=p.id),'[]'::jsonb)) FROM project_supply_requests p WHERE p.id=$1`, id).Scan(&raw)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, 200, raw)
}

func (s *svc) checkProjectVisit(ctx context.Context, id ids.ID, action string, buyer bool) (bool, error) {
	var contract, contractor, inspector ids.ID
	var digest string
	actor := contractorActor(ctx)
	e := s.rt.Pool.QueryRow(ctx, `SELECT p.contract_id,p.contractor,p.inspector,p.digest FROM project_supply_requests p JOIN artisan_job_requests j ON j.id=p.job_id WHERE j.booking_id=$1`, id).Scan(&contract, &contractor, &inspector, &digest)
	if errors.Is(e, pgx.ErrNoRows) {
		if !actor.IsZero() {
			return false, missingBooking()
		}
		return false, nil
	}
	if e != nil {
		return false, e
	}
	if buyer {
		expected := contractor
		if action == "accept" || action == "rework" {
			expected = inspector
		}
		if actor != expected {
			return false, missingBooking()
		}
	}
	if action == "approve-change" || action == "propose-change" {
		return true, staleProject()
	}
	if action == "pause" || action == "revoke" || action == "access-denied" {
		return true, nil
	}
	p, e := s.approvedSchedule(ctx, contract, digest)
	if e != nil {
		return true, e
	}
	if p.Grant.Contractor != contractor || p.Grant.Inspector != inspector {
		return true, staleProject()
	}
	return true, nil
}
