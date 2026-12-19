package usecases

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/jackc/pgx/v5"
)

// Rebuild the physical and reservation balances from the two append-only
// movement histories in one snapshot. A due hold still awaiting its EXPIRE
// movement belongs to the open ledger but no longer reduces availability.
const lotReconciliation = `WITH lot AS (
 SELECT l.id,l.on_hand,l.unit,l.version FROM vendor_stock_lots l
 JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id
 WHERE l.id=$1 AND m.account_id=$2 AND m.membership='OWNER'
), adjustments AS (
 SELECT coalesce(sum(a.delta),0) adjustment FROM vendor_stock_adjustments a JOIN vendor_stock_counts c ON c.id=a.count_id
 WHERE c.lot_id IN (SELECT id FROM lot)
), custom AS (
 SELECT coalesce(sum(qty),0) delivered FROM vendor_factory_deliveries WHERE lot_id IN (SELECT id FROM lot)
), physical AS (
 SELECT coalesce(sum(qty) FILTER(WHERE action='RECEIVE'),0) received,coalesce(sum(qty) FILTER(WHERE action IN ('HANDOVER','REPLACE')),0) collected,
 coalesce(sum(qty) FILTER(WHERE action='CONSUME'),0) consumed FROM vendor_stock_movements
 WHERE lot_id IN (SELECT id FROM lot) AND action IN ('RECEIVE','HANDOVER','REPLACE','CONSUME')
), site AS (
 SELECT coalesce(sum(b.qty),0) site_sent FROM project_supply_orders o JOIN project_supply_offers b ON o.offer_id=b.id
 WHERE b.lot_id IN (SELECT id FROM lot) AND o.dispatched_at IS NOT NULL
), till AS (
 SELECT coalesce(sum(CASE WHEN action='SALE' THEN qty ELSE -qty END),0) sold FROM vendor_pos_movements
 WHERE lot_id IN (SELECT id FROM lot)
), transfers AS (
 SELECT coalesce(sum(qty) FILTER(WHERE action='DISPATCH'),0) sent,
 coalesce(sum(qty) FILTER(WHERE action='RECEIVE'),0) arrived
 FROM vendor_transfer_movements WHERE lot_id IN (SELECT id FROM lot)
), history AS (
 SELECT reservation_id, sum(CASE WHEN action='HOLD' THEN qty ELSE -qty END) balance,
 array_agg(commerce_hold) links,
 max(qty) FILTER(WHERE action='HOLD') opened,
 coalesce(sum(qty) FILTER(WHERE action IN ('HANDOVER','REPLACE','CONSUME')),0) handed, max(action) FILTER(WHERE action IN ('EXPIRE','RELEASE')) closed
 FROM vendor_stock_movements WHERE lot_id IN (SELECT id FROM lot) AND reservation_id IS NOT NULL GROUP BY reservation_id
), reservations AS (
 SELECT id,qty,state,expires_at,commerce_hold FROM vendor_stock_reservations WHERE lot_id IN (SELECT id FROM lot)
), conditions AS (
 SELECT coalesce(sum(r.qty) FILTER (WHERE c.condition='DAMAGED' AND i.reservation_id IS NULL),0) damaged,
 coalesce(sum(r.qty) FILTER (WHERE c.condition='QUARANTINE' AND i.reservation_id IS NULL),0) quarantine,
 count(*) FILTER(WHERE (i.reservation_id IS NULL AND (r.state<>'HELD' OR r.expires_at<>'infinity')) OR
 (i.reservation_id IS NOT NULL AND r.state<>'RELEASED')) inspection_mismatches
 FROM reservations r JOIN vendor_condition_holds c ON c.reservation_id=r.id
 LEFT JOIN vendor_condition_clearances i ON i.reservation_id=r.id
), reserved AS (
 SELECT coalesce(sum(balance),0) ledger,
 coalesce(sum(qty) FILTER(WHERE state='HELD'),0) open_qty,
 coalesce(sum(qty) FILTER(WHERE state='HELD' AND expires_at<=now()),0) overdue,
 count(*) FILTER(WHERE EXISTS(SELECT 1 FROM unnest(links) AS movement(link) WHERE link IS DISTINCT FROM commerce_hold)
 OR opened IS DISTINCT FROM CASE WHEN state='COLLECTED' THEN qty ELSE qty+handed END
 OR (state='COLLECTED') IS DISTINCT FROM (handed=opened) OR balance IS DISTINCT FROM CASE WHEN state='HELD' THEN qty ELSE 0 END
 OR closed IS DISTINCT FROM CASE state WHEN 'EXPIRED' THEN 'EXPIRE' WHEN 'RELEASED' THEN 'RELEASE' END) mismatches
 FROM history FULL JOIN reservations ON reservation_id=id
)
SELECT jsonb_build_object('lot_id',id,'version',version,'unit',unit,'checked_at',now(),
 'collected',collected::text,'received',received::text,'transferred_in',arrived::text,'transferred_out',sent::text,
 'count_adjustment',adjustment::text,'delivered_custom',delivered::text,'site_dispatched',site_sent::text,'pos_net_sold',sold::text,'on_hand',on_hand::text,'consumed',consumed::text,'ledger_on_hand',(received+adjustment+arrived-sent-collected-consumed-delivered-sold-site_sent)::text,
 'open_reservations',open_qty::text,'ledger_reservations',ledger::text,
 'pending_expiry',overdue::text,'reservation_mismatches',mismatches,
 'damaged',damaged::text,'quarantine',quarantine::text,'inspection_mismatches',inspection_mismatches,
 'balanced',inspection_mismatches=0 AND on_hand=received+adjustment+arrived-sent-collected-consumed-delivered-sold-site_sent AND ledger=open_qty AND mismatches=0 AND on_hand>=open_qty-overdue)
 FROM lot CROSS JOIN adjustments CROSS JOIN site CROSS JOIN custom CROSS JOIN till CROSS JOIN physical CROSS JOIN transfers CROSS JOIN conditions CROSS JOIN reserved`

func (s *svc) reconcileLot(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var result json.RawMessage
	err = s.rt.Pool.QueryRow(r.Context(), lotReconciliation, id, domainkit.ActorID(r.Context())).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("LOT_NOT_FOUND", "Stock lot not found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, result)
}
