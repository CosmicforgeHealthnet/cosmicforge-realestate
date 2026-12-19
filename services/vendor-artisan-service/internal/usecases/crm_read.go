package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

const crmWalkIns = `SELECT c.id,jsonb_build_object('id',c.id,'source','WALK_IN','purpose',c.purpose,
 'version',c.version,'state',c.state,'retain_until',c.retain_until)||
 CASE WHEN state='ACTIVE' THEN jsonb_build_object('label',label,'organization',organization,'group',group_name,'channel',channel)
 ELSE '{}'::jsonb END
 FROM provider_crm_contacts c WHERE workspace_id=$1 AND ($2::uuid IS NULL OR c.id<$2)
 AND state<>'ERASED' AND retain_until>clock_timestamp() AND role=$3 ORDER BY c.id DESC LIMIT 51`

// Transactional support records are scoped to a verified transaction. Never
// expose upstream account IDs or infer that two purchases are the same person.
const crmProducts = `SELECT o.id,jsonb_build_object('source','PLATFORM','order_id',o.id,'state',o.state,'created_at',o.created_at,
 'products',(SELECT jsonb_agg(l.sku_id ORDER BY l.id) FROM vendor_order_lines l WHERE l.order_id=o.id),
 'warranties',coalesce((SELECT jsonb_agg(jsonb_build_object('id',g.id,'state',g.state,'ends_at',g.ends_at) ORDER BY g.id)
 FROM vendor_shipments sh JOIN vendor_product_warranties g ON g.shipment_id=sh.id WHERE sh.order_id=o.id),'[]'::jsonb))
 || CASE WHEN p.state='ACTIVE' AND p.expires_at>clock_timestamp() THEN jsonb_build_object('aftercare',jsonb_build_object(
 'relationship_ref',p.relationship_ref,'channel',p.channel,'expires_at',p.expires_at)) ELSE '{}'::jsonb END
 FROM vendor_seller_orders o LEFT JOIN vendor_order_preferences p ON p.order_id=o.id
 WHERE o.workspace_id=$1 AND ($2::uuid IS NULL OR o.id<$2)
 AND o.state IN ('PAID','PARTIAL','COLLECTED','EXCEPTION') ORDER BY o.id DESC LIMIT 51`
const crmServices = `SELECT b.id,jsonb_build_object('source','PLATFORM','booking_id',b.id,'service_id',s.id,'state',b.state,
 'visit_state',b.visit_state,'accepted_at',b.accepted_at,'contract_id',b.contract_id,
 'quotes',coalesce((SELECT jsonb_agg(q.id ORDER BY q.revision) FROM artisan_job_requests j JOIN artisan_job_quotes q ON q.request_id=j.id WHERE j.booking_id=b.id),'[]'::jsonb),
 'warranty',(SELECT jsonb_build_object('id',g.id,'state',g.state,'ends_at',g.ends_at) FROM artisan_workmanship_warranties g WHERE g.booking_id=b.id))
 FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services s ON s.id=t.service_id
 WHERE s.workspace_id=$1 AND ($2::uuid IS NULL OR b.id<$2) AND b.accepted_at IS NOT NULL ORDER BY b.id DESC LIMIT 51`

// Follow issued receivables by their own transaction refs. An unallocated
// payment does not close an invoice. Disputed ledgers stay in Finance review.
const crmReceivables = `SELECT b.id,jsonb_build_object('source','INVOICE','invoice_id',b.id,
 'transaction_type',b.source,'transaction_id',b.source_id,'currency',b.currency,'outstanding_minor',b.outstanding_minor,
 'due_at',b.due_at,'state',CASE WHEN b.due_at<clock_timestamp() THEN 'OVERDUE' ELSE 'OPEN' END)
 FROM provider_invoice_balances b
 WHERE b.workspace_id=$1 AND ($2::uuid IS NULL OR b.id<$2) AND b.role=$3 AND b.direction='RECEIVABLE'
 AND b.issued_at IS NOT NULL AND b.outstanding_minor>0 AND NOT b.exception
 ORDER BY b.id DESC LIMIT 51`

func (s *svc) contactList(role string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		q := r.URL.Query()
		workspace, e := ids.ParseV7(q.Get("workspace_id"))
		if e != nil {
			domainkit.Fail(w, r, crmInvalid())
			return
		}
		var before *ids.ID
		if cursor := q.Get("before"); cursor != "" {
			v, e := ids.ParseV7(cursor)
			if e != nil {
				domainkit.Fail(w, r, crmInvalid())
				return
			}
			before = &v
		}
		args := []any{workspace, before}
		query := crmWalkIns
		switch q.Get("source") {
		case "", "WALK_IN":
			args = append(args, role)
		case "INVOICE":
			query = crmReceivables
			args = append(args, role)
		case "PLATFORM":
			if role == Role {
				query = crmServices
			} else {
				query = crmProducts
			}
		default:
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose WALK_IN, PLATFORM or INVOICE."))
			return
		}
		items := []json.RawMessage{}
		var next *ids.ID
		e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			if err := crmOwner(ctx, tx, workspace, role, false); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, query, args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			var last ids.ID
			for rows.Next() {
				if len(items) == 50 {
					next = &last
					break
				}
				var raw json.RawMessage
				if err = rows.Scan(&last, &raw); err != nil {
					return err
				}
				items = append(items, raw)
			}
			rows.Close()
			if err = rows.Err(); err != nil {
				return err
			}
			_, err = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "crm.list", TargetType: "workspace", TargetID: workspace, Metadata: map[string]any{"role": role, "platform": q.Get("source") == "PLATFORM", "invoices": q.Get("source") == "INVOICE"}})
			return err
		})
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, 200, map[string]any{"items": items, "next_before": next})
	}
}

const crmCustomerRead = `SELECT jsonb_build_object('id',c.id,'source','WALK_IN','purpose',c.purpose,'role',c.role,'version',c.version,
 'state',c.state,'retain_until',c.retain_until,'details',jsonb_build_object('label',c.label,'organization',c.organization,
 'email',c.email,'phone',c.phone,'group',c.group_name,'channel',c.channel),
 'consent',coalesce((SELECT jsonb_agg(jsonb_build_object('decision',x.decision,'recorded_at',x.recorded_at) ORDER BY x.version) FROM
 (SELECT decision,recorded_at,version FROM provider_crm_consent WHERE contact_id=c.id ORDER BY version DESC LIMIT 100) x),'[]'::jsonb),
 'notes',coalesce((SELECT jsonb_agg(jsonb_build_object('id',n.id,'detail',n.detail,'created_at',n.created_at) ORDER BY n.id)
 FROM provider_crm_notes n WHERE n.contact_id=c.id),'[]'::jsonb),
 'receipts',coalesce((SELECT jsonb_agg(jsonb_build_object('id',p.id,'amount_minor',p.amount_minor,'currency',p.currency,'occurred_at',p.occurred_at,
 'adjustment',a.action) ORDER BY p.id) FROM vendor_crm_receipts cr JOIN vendor_pos_receipts p ON p.id=cr.receipt_id
 LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=p.id WHERE cr.contact_id=c.id),'[]'::jsonb))
 FROM provider_crm_contacts c WHERE c.id=$1 AND c.role=$2 AND c.state='ACTIVE' AND c.retain_until>clock_timestamp()`

func (s *svc) readContact(role string, export bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var raw json.RawMessage
		e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			actor := domainkit.ActorID(ctx)
			contact := id
			var workspace ids.ID
			var err error
			action := "crm.read"
			if export {
				action = "crm.export_read"
				principal, _ := serviceauth.PrincipalFrom(ctx)
				err = tx.QueryRow(ctx, `SELECT c.id,c.workspace_id FROM provider_crm_contacts c JOIN provider_crm_exports e ON c.id=e.contact_id
 WHERE e.id=$1 AND c.role=$2 AND e.requested_by=$3 AND e.session_id=$4 AND e.version=c.version AND e.valid_until>clock_timestamp()
 FOR SHARE OF c,e`, id, role, actor, principal.Delegation.ActorSessionID).Scan(&contact, &workspace)
			} else {
				err = tx.QueryRow(ctx, "SELECT workspace_id FROM provider_crm_contacts WHERE id=$1 AND role=$2 FOR SHARE", id, role).Scan(&workspace)
			}
			if errors.Is(err, pgx.ErrNoRows) {
				return crmMissing()
			}
			if err != nil {
				return err
			}
			if err = crmOwner(ctx, tx, workspace, role, false); err != nil {
				return err
			}
			err = tx.QueryRow(ctx, crmCustomerRead, contact, role).Scan(&raw)
			if errors.Is(err, pgx.ErrNoRows) {
				return crmMissing()
			}
			if err != nil {
				return err
			}
			_, err = s.rt.Audit.Record(ctx, tx, audit.Event{Action: action, TargetType: "provider_contact", TargetID: contact})
			return err
		})
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if export {
			w.Header().Set("Content-Disposition", "attachment; filename=contact.json")
		}
		domainkit.Data(w, 200, raw)
	}
}
