package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func validStockQuantity(qty, unit string) bool { return domainkit.ValidStockQuantity(qty, unit) }

func (s *svc) createWarehouse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID `json:"workspace_id"`
		Name      string `json:"name"`
		Region    string `json:"region"`
		Address   string `json:"address"`
	}
	s.rt.Command(w, r, "vendor.warehouse.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		name, address := strings.TrimSpace(in.Name), strings.TrimSpace(in.Address)
		if !regionRE.MatchString(in.Region) || len([]rune(name)) < 2 || len([]rune(name)) > 120 || len([]rune(address)) < 3 || len([]rune(address)) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply a warehouse name, region and address.")
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO vendor_warehouses(id,workspace_id,name,region,address)
			SELECT $1,f.workspace_id,$3,$4,$5 FROM provider_onboarding_flows f JOIN provider_role_applications a ON a.flow_id=f.id
			WHERE f.workspace_id=$2 AND f.account_id=$6 AND a.role='VENDOR' AND a.state='EVIDENCE_REQUIRED'`, id, in.Workspace, name, in.Region, address, domainkit.ActorID(ctx))
		if database.IsUniqueViolation(err, "vendor_warehouses_workspace_id_name_key") {
			return domainkit.Change{}, apperrors.Conflict("WAREHOUSE_EXISTS", "Choose a unique warehouse name.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.PermissionDenied("A submitted Vendor application is required.")
		}
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id, "name": name}, Audit: &audit.Event{Action: "vendor.warehouse.created", TargetType: "warehouse", TargetID: id}}, nil
	})
}

func (s *svc) vendorStockList(w http.ResponseWriter, r *http.Request) {
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	query := `SELECT to_jsonb(w) FROM vendor_warehouses w JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id
		WHERE w.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' ORDER BY w.name`
	if strings.HasSuffix(r.URL.Path, "/inventory") {
		query = `SELECT jsonb_build_object('lot_id',l.id,'warehouse_id',l.warehouse_id,'sku_id',l.sku_id,'batch',l.batch,
			'bin_id',l.bin_id,'serial',l.serial,'custody_ref',l.custody_ref,'unit_cost_minor',l.unit_cost_minor,'cost_currency',l.cost_currency,
   'value_minor',CASE WHEN l.unit_cost_minor IS NOT NULL THEN round(l.on_hand*l.unit_cost_minor)::text END,'valued_at',now(),'owner_ref',l.owner_ref,'unit',l.unit,'on_hand',l.on_hand::text,'reserved',h.held::text,'quarantine',h.quarantine::text,'damaged',h.damaged::text,
 'committed',h.committed::text,'in_transit',(SELECT coalesce(sum(t.quantity),0)::text FROM vendor_transfers t WHERE t.source_lot=l.id AND t.state='IN_TRANSIT'),
 'return_pending',ret.pending::text,'return_quarantine',ret.isolated::text,'checkout_reserved',h.checkout_qty::text,'next_checkout_expiry',h.next_expiry,'expires_at',l.expires_at,
			'available',CASE WHEN p.recall_state='' AND p.state<>'ARCHIVED' AND l.owner_ref='VENDOR' AND (l.expires_at IS NULL OR l.expires_at>now())
				THEN (l.on_hand-h.held)::text ELSE '0' END,'version',l.version)
			FROM vendor_stock_lots l JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id
			JOIN vendor_product_skus sk ON sk.variant_id=l.sku_id AND sk.workspace_id=l.workspace_id
            JOIN vendor_products p ON p.id=sk.product_id
            CROSS JOIN LATERAL (SELECT coalesce(sum(t.qty) FILTER(WHERE t.state='RECEIVED'),0) pending,
 coalesce(sum(t.qty) FILTER(WHERE t.disposition='QUARANTINE'),0) isolated
 FROM vendor_returns t JOIN vendor_stock_reservations origin ON t.reservation_id=origin.id
 WHERE origin.lot_id=l.id AND (t.state='RECEIVED' OR t.disposition='QUARANTINE')) ret
 CROSS JOIN LATERAL (SELECT coalesce(sum(qty),0) held,
 coalesce(sum(qty) FILTER(WHERE c.condition='QUARANTINE'),0) quarantine,
 coalesce(sum(qty) FILTER(WHERE c.condition='DAMAGED'),0) damaged,
 coalesce(sum(qty) FILTER(WHERE c.reservation_id IS NULL AND NOT isfinite(expires_at)),0) committed,
                coalesce(sum(qty) FILTER(WHERE commerce_hold IS NOT NULL),0) checkout_qty,
                min(expires_at) FILTER(WHERE commerce_hold IS NOT NULL AND isfinite(expires_at)) next_expiry FROM vendor_stock_reservations r LEFT JOIN vendor_condition_holds c ON c.reservation_id=r.id
				WHERE lot_id=l.id AND state='HELD' AND expires_at>now()) h
			WHERE l.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' ORDER BY l.id LIMIT 500`
	}
	ctx := r.Context()
	rows, err := s.rt.Pool.Query(ctx, query, workspace, domainkit.ActorID(ctx))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func (s *svc) receiveStock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Warehouse ids.ID     `json:"warehouse_id"`
		SKU       ids.ID     `json:"sku_id"`
		Batch     string     `json:"batch"`
		Qty       string     `json:"qty"`
		Unit      string     `json:"unit"`
		Owner     string     `json:"owner_ref"`
		Serial    string     `json:"serial"`
		Custody   *ids.ID    `json:"custody_ref"`
		Cost      *int64     `json:"unit_cost_minor"`
		Currency  string     `json:"cost_currency"`
		Expiry    *time.Time `json:"expires_at"`
	}
	s.rt.Command(w, r, "vendor.inventory.receive", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		batch := strings.TrimSpace(in.Batch)
		if batch == "" || len(batch) > 100 || !validStockQuantity(in.Qty, in.Unit) || (in.Owner != "VENDOR" && in.Owner != "CUSTOMER" && in.Owner != "CONSIGNMENT" && in.Owner != "PROJECT") || in.Expiry != nil && !in.Expiry.After(s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("Check the batch, quantity, ownership and expiry.")
		}
		actor := domainkit.ActorID(ctx)
		var lot ids.ID
		if in.Serial != "" && (len(in.Serial) < 2 || len(in.Serial) > 100 || in.Serial != strings.TrimSpace(in.Serial) || in.Qty != "1" || validStockQuantity("0.5", in.Unit)) {
			return domainkit.Change{}, apperrors.InvalidRequest("Receive a serialized item as a single indivisible unit in a distinct batch.")
		}
		if in.Custody != nil && (in.Custody.ValidateV7() != nil || in.Owner == "VENDOR") || in.Custody == nil && (in.Owner == "CONSIGNMENT" || in.Owner == "PROJECT") {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply the custody reference for externally owned material.")
		}
		if (in.Cost == nil) != (in.Currency == "") || in.Cost != nil && (*in.Cost < 0 || *in.Cost > maxCash || in.Owner != "VENDOR") {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply a vendor unit cost with its product currency.")
		}
		err := tx.QueryRow(ctx, `INSERT INTO vendor_stock_lots AS l(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,expires_at,on_hand,serial,serial_origin,custody_ref,unit_cost_minor,cost_currency)
			SELECT $1,w.workspace_id,w.id,k.variant_id,$4,$5,$6,$7,$8::text::numeric,nullif($10::text,''),$10<>'',$11,$12,nullif($13::text,'') FROM vendor_warehouses w
			JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id AND m.account_id=$9 AND m.membership='OWNER'
			JOIN vendor_product_skus k ON k.workspace_id=w.workspace_id AND k.variant_id=$3
			JOIN vendor_products p ON p.id=k.product_id JOIN vendor_product_versions v ON v.product_id=p.id AND p.version=v.version
			WHERE w.id=$2 AND w.closed_at IS NULL AND ($13='' OR v.payload->>'currency'=$13) AND p.recall_state='' AND p.state<>'ARCHIVED' AND v.payload->'attributes'->>'unit_of_sale'=$5
			AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',k.variant_id))
			FOR SHARE OF w,p ON CONFLICT (warehouse_id,sku_id,batch,owner_ref) DO UPDATE SET on_hand=l.on_hand+excluded.on_hand,version=l.version+1
			WHERE l.unit=excluded.unit AND l.expires_at IS NOT DISTINCT FROM excluded.expires_at AND l.serial IS NULL AND excluded.serial IS NULL
   AND l.custody_ref IS NOT DISTINCT FROM excluded.custody_ref AND l.unit_cost_minor IS NOT DISTINCT FROM excluded.unit_cost_minor
   AND l.cost_currency IS NOT DISTINCT FROM excluded.cost_currency RETURNING id`,
			ids.New(), in.Warehouse, in.SKU, batch, in.Unit, in.Owner, in.Expiry, in.Qty, actor, in.Serial, in.Custody, in.Cost, in.Currency).Scan(&lot)
		if database.IsUniqueViolation(err, "vendor_serial_root") || database.IsUniqueViolation(err, "vendor_serial_present") {
			return domainkit.Change{}, apperrors.Conflict("SERIAL_ALREADY_RECEIVED", "Check the serial and existing receipt.")
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.Unprocessable("INVALID_STOCK_RECEIPT", "Check warehouse, SKU, batch expiry and unit of sale.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		movement := ids.New()
		_, err = tx.Exec(ctx, `INSERT INTO vendor_stock_movements(id,lot_id,action,qty,actor_id) VALUES($1,$2,'RECEIVE',$3::text::numeric,$4)`, movement, lot, in.Qty, actor)
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"lot_id": lot, "movement_id": movement},
			Audit: &audit.Event{Action: "vendor.inventory.received", TargetType: "stock_lot", TargetID: lot}}, err
	})
}

func (s *svc) reserveStock(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lot    ids.ID    `json:"lot_id"`
		Unit   string    `json:"unit"`
		Qty    string    `json:"qty"`
		Expiry time.Time `json:"expires_at"`
	}
	s.rt.Command(w, r, "vendor.inventory.reserve", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !validStockQuantity(in.Qty, in.Unit) || !in.Expiry.After(s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("Supply a positive quantity and future expiry.")
		}
		actor := domainkit.ActorID(ctx)
		// Read held quantities in a new statement after acquiring the lot lock,
		// so concurrent receipts and holds are visible at READ COMMITTED.
		var lot ids.ID
		err := tx.QueryRow(ctx, `SELECT l.id FROM vendor_stock_lots l JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id
			JOIN vendor_product_skus sk ON sk.variant_id=l.sku_id AND sk.workspace_id=l.workspace_id
            JOIN vendor_products p ON p.id=sk.product_id
            WHERE l.id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND l.owner_ref='VENDOR' AND l.unit=$3
            AND p.recall_state='' AND p.state<>'ARCHIVED'
			AND (l.expires_at IS NULL OR l.expires_at>=$4) FOR SHARE OF p FOR UPDATE OF l`, in.Lot, actor, in.Unit, in.Expiry).Scan(&lot)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.Unprocessable("LOT_UNAVAILABLE", "This lot is unavailable for the requested hold.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO vendor_stock_reservations(id,lot_id,qty,expires_at,state,created_by)
			SELECT $1,id,$3::text::numeric,$4,'HELD',$5 FROM vendor_stock_lots l WHERE id=$2 AND $4::timestamptz>clock_timestamp()
			AND on_hand >= $3::text::numeric + (SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations
				WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())`, id, lot, in.Qty, in.Expiry, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("INSUFFICIENT_STOCK", "The requested stock is unavailable.")
		}
		_, err = tx.Exec(ctx, `INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
			VALUES($1,$2,$3,'HOLD',$4::text::numeric,$5)`, ids.New(), lot, id, in.Qty, actor)
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id, "state": "HELD", "expires_at": in.Expiry},
			Audit: &audit.Event{Action: "vendor.inventory.reserved", TargetType: "stock_reservation", TargetID: id}}, err
	})
}

func (s *svc) releaseStock(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Command(w, r, "vendor.inventory.release", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var state string
		err := tx.QueryRow(ctx, `SELECT h.state FROM vendor_stock_reservations h JOIN vendor_stock_lots l ON h.lot_id=l.id
			JOIN provider_workspace_memberships m ON l.workspace_id=m.workspace_id
			WHERE h.id=$1 AND h.commerce_hold IS NULL AND NOT EXISTS(SELECT FROM vendor_condition_holds c WHERE c.reservation_id=h.id) AND m.account_id=$2 AND m.membership='OWNER'
			AND NOT EXISTS(SELECT FROM vendor_purchase_dispatches pd WHERE pd.id=h.id) AND NOT EXISTS(SELECT FROM vendor_pos_charge_holds pc WHERE pc.reservation_id=h.id) AND NOT EXISTS(SELECT FROM managed_supply_requests ms WHERE ms.reservation_id=h.id) AND NOT EXISTS(SELECT FROM project_supply_orders po WHERE po.reservation_id=h.id) AND NOT EXISTS(SELECT FROM vendor_production_materials pm WHERE pm.reservation_id=h.id) FOR UPDATE OF h`, id, actor).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("HOLD_NOT_FOUND", "Reservation not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		var change domainkit.Change
		if state == "HELD" {
			err = tx.QueryRow(ctx, `WITH closed AS (UPDATE vendor_stock_reservations
				SET state=CASE WHEN expires_at<=clock_timestamp() THEN 'EXPIRED' ELSE 'RELEASED' END WHERE id=$1 RETURNING *)
				INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty,actor_id)
				SELECT $2,lot_id,id,CASE WHEN state='EXPIRED' THEN 'EXPIRE' ELSE 'RELEASE' END,qty,
					CASE WHEN state='RELEASED' THEN $3::uuid END FROM closed RETURNING CASE WHEN action='EXPIRE' THEN 'EXPIRED' ELSE 'RELEASED' END`,
				id, ids.New(), actor).Scan(&state)
			if err != nil {
				return change, err
			}
			change.Audit = &audit.Event{Action: "vendor.inventory.hold_closed", TargetType: "stock_reservation", TargetID: id}
		}
		change.Body = map[string]any{"id": id, "state": state}
		return change, nil
	})
}

func (s *svc) expireStock(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id FROM vendor_stock_reservations WHERE commerce_hold IS NULL AND state='HELD' AND expires_at<=now()
			ORDER BY expires_at LIMIT 200 FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		due, err := pgx.CollectRows(rows, pgx.RowTo[ids.ID])
		if err != nil || len(due) == 0 {
			return err
		}
		movements := make([]ids.ID, len(due))
		for i := range movements {
			movements[i] = ids.New()
		}
		_, err = tx.Exec(ctx, `WITH closed AS (UPDATE vendor_stock_reservations h SET state='EXPIRED'
			FROM unnest($1::uuid[],$2::uuid[]) AS due(hold_id,movement_id) WHERE h.id=due.hold_id RETURNING h.*,due.movement_id)
			INSERT INTO vendor_stock_movements(id,lot_id,reservation_id,action,qty)
			SELECT movement_id,lot_id,id,'EXPIRE',qty FROM closed`, due, movements)
		if err != nil {
			return err
		}
		for _, reservation := range due {
			if e := s.emit(ctx, tx, "artisan.reservation.expired.v1", "stock_reservation", reservation, map[string]any{"id": reservation}); e != nil {
				return e
			}
		}
		return s.expireSiteOrders(ctx, tx, due)
	})
}
