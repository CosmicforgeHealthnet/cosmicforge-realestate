package usecases

import (
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// An owner can still fulfil an existing sale after role withdrawal. The
// underlying order proves the Vendor obligation. No active grant is inferred
// from this read and each mutation independently checks its original scope.
const fulfilmentScope = `
 JOIN vendor_pickup_windows w ON w.id=s.window_id
 JOIN vendor_seller_orders o ON o.id=s.order_id
 JOIN provider_workspace_memberships m ON m.workspace_id=o.workspace_id AND m.account_id=$1 AND m.membership='OWNER'
 JOIN provider_role_grants g ON g.workspace_id=o.workspace_id AND g.role='VENDOR'
 WHERE o.workspace_id=$3 AND ($4::uuid IS NULL OR w.warehouse_id=$4)
 AND ($5::uuid IS NULL OR o.id=$5)`

const shipmentQueue = `SELECT s.id,jsonb_build_object('id',s.id,'order_id',s.order_id,'line_id',s.line_id,
 'quantity',trim_scale(s.qty)::text,'state',s.state,'order_version',o.version,'created_at',s.created_at,
 'warehouse_id',w.warehouse_id,'window_id',w.id,'starts_at',w.starts_at,'ends_at',w.ends_at,
 'inspected_at',s.inspected_at,'transport_state',j.state,'delivery_mode',d.mode)
 FROM vendor_shipments s
 LEFT JOIN vendor_delivery_requests d ON d.shipment_id=s.id
 LEFT JOIN vendor_transport_jobs j ON j.shipment_id=s.id` + fulfilmentScope + `
 AND ($2::uuid IS NULL OR s.id<$2) AND ($6='' OR s.state=$6)
 ORDER BY s.id DESC LIMIT 51`

const returnQueue = `SELECT r.id,jsonb_build_object('id',r.id,'order_id',s.order_id,'line_id',s.line_id,
 'shipment_id',s.id,'warehouse_id',w.warehouse_id,'quantity',trim_scale(r.qty)::text,'reason',r.reason,
 'state',r.state,'version',r.version,'created_at',r.created_at,'disposition',r.disposition,
 'followup_due_at',f.due_at,'escalated_at',f.escalated_at)
 FROM vendor_returns r JOIN vendor_shipments s ON s.id=r.shipment_id
 LEFT JOIN vendor_return_followups f ON f.return_id=r.id AND f.version=r.version` + fulfilmentScope + `
 AND ($2::uuid IS NULL OR r.id<$2) AND ($6='' OR r.state=$6)
 ORDER BY r.id DESC LIMIT 51`

func (s *svc) fulfilmentQueue(returns bool) http.HandlerFunc {
	query := shipmentQueue
	states := []string{"PICKED", "PACKED", "READY", "ACCEPTED", "DAMAGED", "SHORTAGE", "CANCELLED"}
	if returns {
		query = returnQueue
		states = []string{"REQUESTED", "AUTHORIZED", "RECEIVED", "INSPECTED", "DECLINED", "PENDING_PAYMENT", "REFUNDED", "FAILED", "REPLACED"}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		workspace, e := ids.ParseV7(q.Get("workspace_id"))
		state := q.Get("state")
		if e != nil || state != "" && !slices.Contains(states, state) {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace and a valid state."))
			return
		}
		var warehouse, order *ids.ID
		for key, target := range map[string]**ids.ID{"warehouse_id": &warehouse, "order_id": &order} {
			if !q.Has(key) {
				continue
			}
			v, err := ids.ParseV7(q.Get(key))
			if err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid warehouse and order."))
				return
			}
			*target = &v
		}
		s.privatePage(w, r, query, workspace, warehouse, order, state)
	}
}
