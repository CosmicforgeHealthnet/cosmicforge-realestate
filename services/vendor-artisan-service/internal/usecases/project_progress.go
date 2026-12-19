package usecases

import (
	"net/http"
	"reflect"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A progress refresh never returns bids, counterparties, trade names,
// media, prices or financial references. Recheck source approval even for
// the Professional worker, including when a schedule has no requests yet.
func (s *svc) projectProgress(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	plan, e := s.approvedSchedule(ctx, id, r.URL.Query().Get("digest"))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	g := plan.Grant
	rows, e := s.rt.Pool.Query(ctx, `SELECT p.line_id,p.item,
 CASE
 WHEN p.source_domain<>$2 OR p.grant_id<>$3 OR p.contractor<>$4 OR p.inspector<>$5 OR p.digest<>$6 OR p.boq_version<>$7 THEN 'MISMATCH'
 WHEN p.kind='MATERIAL' AND (a.total<>p.committed OR a.units<>p.allocated) THEN 'DISCREPANCY'
 WHEN p.deadline<=clock_timestamp() AND (p.committed=0 OR p.kind='MATERIAL' AND p.allocated<p.qty) THEN 'DISCREPANCY'
 WHEN p.committed=0 THEN 'AWAITING_AWARD'
 WHEN done.id IS NOT NULL AND COALESCE((p.item->>'invoice_required')::boolean,false) AND a.matched<a.orders THEN 'INVOICE_PENDING'
 WHEN done.id IS NOT NULL THEN 'DOCUMENTED'
 WHEN p.kind='TRADE' THEN 'TRADE_ACTIVE'
 WHEN p.allocated=p.qty AND a.received=a.orders AND a.used=p.qty THEN 'DISCREPANCY'
 WHEN p.allocated=p.qty AND a.received=a.orders THEN 'USAGE_PENDING'
 WHEN a.has_receipt THEN 'PARTIAL_RECEIPT'
 ELSE 'AWAITING_DELIVERY' END,
 a.orders,a.received,a.matched
 FROM project_supply_requests p
 LEFT JOIN provider_project_outcomes done ON done.id=p.id
 CROSS JOIN LATERAL (
  SELECT count(*) orders,count(*) FILTER (WHERE o.received=b.qty) received,
  count(m.invoice_id) matched,coalesce(sum(b.amount),0) total,coalesce(sum(b.qty),0) units,
  coalesce(sum(o.used),0) used,bool_or(o.received>0) has_receipt
  FROM project_supply_offers b JOIN project_supply_orders o ON o.offer_id=b.id
  LEFT JOIN project_supplier_invoices i ON i.order_id=o.id
  LEFT JOIN project_invoice_matches m ON m.invoice_id=i.id
  WHERE b.request_id=p.id AND o.expired_at IS NULL
 ) a WHERE p.contract_id=$1
 UNION ALL
 SELECT h.line_id,h.item,
 CASE WHEN h.source_domain<>$2 OR h.grant_id<>$3 OR h.contractor<>$4 OR h.inspector<>$5 OR h.digest<>$6 OR h.boq_version<>$7 THEN 'MISMATCH'
 WHEN o.request_id IS NOT NULL THEN 'DOCUMENTED'
 WHEN b.state IN ('CANCELLED','EXPIRED','DISPUTED','REVIEW','CLOSED','OVERDUE','BREAKDOWN') THEN 'DISCREPANCY'
 ELSE 'EQUIPMENT_ACTIVE' END, 0,0,0
 FROM project_equipment_hires h JOIN vendor_rentals b ON b.id=h.request_id
 LEFT JOIN project_equipment_outcomes o ON o.request_id=h.request_id
 WHERE h.contract_id=$1 LIMIT 101`, id, g.Source, g.ID, g.Contractor, g.Inspector, plan.Digest, plan.Version)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	defer rows.Close()
	type observed struct {
		item   domainkit.ProjectLine
		status domainkit.ProjectLineProgress
	}
	entries, e := pgx.CollectRows(rows, func(row pgx.CollectableRow) (observed, error) {
		var o observed
		x := &o.status
		err := row.Scan(&x.Line, &o.item, &x.State, &x.Orders, &x.Received, &x.Matched)
		return o, err
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	byLine := map[ids.ID]observed{}
	for _, o := range entries {
		byLine[o.status.Line] = o
	}
	v := domainkit.ProjectProgress{Contract: g.Contract, Digest: plan.Digest, Revision: plan.Version}
	for _, line := range plan.Lines {
		status := domainkit.ProjectLineProgress{Line: line.ID, State: "UNREQUESTED"}
		if entry, ok := byLine[line.ID]; ok {
			if !reflect.DeepEqual(entry.item, line) {
				domainkit.Fail(w, r, staleProject())
				return
			}
			status = entry.status
			delete(byLine, line.ID)
		}
		v.Lines = append(v.Lines, status)
	}
	if _, ok := v.Check(plan); !ok || len(byLine) != 0 {
		domainkit.Fail(w, r, staleProject())
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, v)
}
