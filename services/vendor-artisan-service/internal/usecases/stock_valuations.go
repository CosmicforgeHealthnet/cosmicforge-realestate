package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// Both the statement snapshot and cutoff are fixed by PostgreSQL. A held
// item remains on hand until its physical movement. Costs are never inferred
// from selling prices, and a missing cost is counted separately from zero.
const captureStockValuation = `WITH lots AS MATERIALIZED (
 SELECT l.id,l.version,l.warehouse_id,l.sku_id,l.unit,l.owner_ref,l.on_hand,
 coalesce((SELECT sum(h.qty) FROM vendor_stock_reservations h WHERE h.lot_id=l.id
 AND h.state='HELD' AND h.expires_at>statement_timestamp()),0) held,
 coalesce(l.expires_at<=statement_timestamp(),false) expired,
 CASE WHEN l.owner_ref='VENDOR' THEN l.unit_cost_minor END cost,
 CASE WHEN l.owner_ref='VENDOR' THEN l.cost_currency END currency
 FROM vendor_stock_lots l WHERE l.workspace_id=$1 AND l.on_hand>0
), values_by_currency AS (
 SELECT currency,sum(round(on_hand*cost)) amount FROM lots WHERE cost IS NOT NULL GROUP BY currency
), saved AS (
 INSERT INTO vendor_valuation_snapshots(id,workspace_id,captured_by,captured_at,period,totals,uncosted_lots,external_lots,lot_count)
 SELECT $2,$1,$3,statement_timestamp(),to_char(statement_timestamp() AT TIME ZONE 'UTC','YYYY-MM'),
 coalesce((SELECT jsonb_object_agg(currency,amount::text) FROM values_by_currency),'{}'::jsonb),
 count(*) FILTER(WHERE owner_ref='VENDOR' AND cost IS NULL),count(*) FILTER(WHERE owner_ref<>'VENDOR'),count(*)
 FROM lots RETURNING *
), details AS (
 INSERT INTO vendor_valuation_lines(snapshot_id,lot_id,version,warehouse_id,sku_id,unit,owner_ref,on_hand,held,expired,unit_cost_minor,currency,value_minor)
 SELECT saved.id,l.id,l.version,l.warehouse_id,l.sku_id,l.unit,l.owner_ref,l.on_hand,l.held,l.expired,l.cost,l.currency,round(l.on_hand*l.cost)
 FROM lots l CROSS JOIN saved RETURNING lot_id
)
SELECT (to_jsonb(saved)-'captured_by')||jsonb_build_object('method','SPECIFIC_LOT_COST') FROM saved
 WHERE saved.lot_count=(SELECT count(*) FROM details)`

func (s *svc) stockValuations(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if r.Method == "GET" {
		s.privatePage(w, r, `SELECT s.id,(to_jsonb(s)-'captured_by')||jsonb_build_object('method','SPECIFIC_LOT_COST')
 FROM vendor_valuation_snapshots s JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE m.account_id=$1 AND m.membership='OWNER' AND s.workspace_id=$3 AND ($2::uuid IS NULL OR s.id<$2)
 ORDER BY s.id DESC LIMIT 51`, workspace)
		return
	}
	s.rt.Command(w, r, "vendor.inventory.valuation", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var ok bool
		e := tx.QueryRow(ctx, `SELECT true FROM provider_workspace_memberships m JOIN provider_workspaces w ON w.id=m.workspace_id
 WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND w.closed_at IS NULL
 AND EXISTS(SELECT FROM provider_role_grants g WHERE g.workspace_id=m.workspace_id AND g.role='VENDOR')
 FOR SHARE OF m,w`, workspace, actor).Scan(&ok)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("INVENTORY_NOT_FOUND", "No matching vendor inventory.")
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		id := ids.New()
		var body json.RawMessage
		if e = tx.QueryRow(ctx, captureStockValuation, workspace, id, actor).Scan(&body); e != nil {
			return domainkit.Change{}, e
		}
		if e = s.emit(ctx, tx, "artisan.inventory.valued.v1", "stock_valuation", id, map[string]any{"id": id, "workspace_id": workspace}); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 201, Body: body, Audit: &audit.Event{Action: "inventory.valued", TargetType: "stock_valuation", TargetID: id}}, nil
	})
}

func (s *svc) stockValuationLines(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.privatePage(w, r, `SELECT l.lot_id,to_jsonb(l)||jsonb_build_object('on_hand',l.on_hand::text,'held',l.held::text,'value_minor',l.value_minor::text)
 FROM vendor_valuation_lines l JOIN vendor_valuation_snapshots s ON s.id=l.snapshot_id
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE m.account_id=$1 AND m.membership='OWNER' AND l.snapshot_id=$3 AND ($2::uuid IS NULL OR l.lot_id<$2)
 ORDER BY l.lot_id DESC LIMIT 51`, id)
}
