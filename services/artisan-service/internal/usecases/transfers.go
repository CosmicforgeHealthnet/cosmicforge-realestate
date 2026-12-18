package usecases

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
	"time"
)

type transfer struct {
	ID          ids.ID     `json:"id"`
	Workspace   ids.ID     `json:"workspace_id"`
	Source      ids.ID     `json:"lot_id"`
	Destination ids.ID     `json:"destination_id"`
	Qty         string     `json:"qty"`
	Unit        string     `json:"unit"`
	State       string     `json:"state"`
	Version     int64      `json:"version"`
	Received    *string    `json:"received,omitempty"`
	Reason      *string    `json:"reason,omitempty"`
	Due         *time.Time `json:"due_at,omitempty"`
	Overdue     *time.Time `json:"overdue_at,omitempty"`
	Review      *string    `json:"loss_review,omitempty"`
	Reviewed    *time.Time `json:"reviewed_at,omitempty"`
}

const transferQuery = `SELECT t.id,t.workspace_id,t.source_lot,t.destination_id,trim_scale(t.quantity)::text,l.unit,t.state,t.version,trim_scale(t.received)::text,t.reason,t.due_at,t.overdue_at,t.loss_review,t.reviewed_at
 FROM vendor_transfers t JOIN vendor_stock_lots l ON l.id=t.source_lot
 JOIN provider_workspace_memberships m ON m.workspace_id=t.workspace_id WHERE m.account_id=$1 AND m.membership='OWNER'`

func (s *svc) listTransfers(w http.ResponseWriter, r *http.Request) {
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	ctx := r.Context()
	rows, err := s.rt.Pool.Query(ctx, transferQuery+" AND t.workspace_id=$2 ORDER BY (t.state IN ('IN_TRANSIT','REQUESTED')) DESC,t.id DESC LIMIT 200", domainkit.ActorID(ctx), workspace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[transfer])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}
func (s *svc) warehouseTransfer(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := ids.New()
		if action != "request" {
			var err error
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		var in struct {
			Lot         ids.ID     `json:"lot_id"`
			Destination ids.ID     `json:"destination_id"`
			Qty         string     `json:"qty"`
			Unit        string     `json:"unit"`
			Version     int64      `json:"version"`
			Reason      string     `json:"reason"`
			Due         *time.Time `json:"due_at"`
		}
		s.rt.Command(w, r, "vendor.transfer."+action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			status := 200
			if action == "request" {
				status = 201
				if !validStockQuantity(in.Qty, in.Unit) || in.Due != nil && !in.Due.After(s.rt.Now()) {
					return domainkit.Change{}, apperrors.InvalidRequest("Choose a valid transfer quantity.")
				}
				tag, err := tx.Exec(ctx, `INSERT INTO vendor_transfers(id,workspace_id,source_lot,destination_id,quantity,state,due_at)
 SELECT $1,l.workspace_id,l.id,w.id,$5::text::numeric,'REQUESTED',$7 FROM vendor_stock_lots l
 JOIN provider_workspace_memberships m ON m.workspace_id=l.workspace_id AND m.account_id=$2 AND m.membership='OWNER'
 JOIN vendor_warehouses w ON w.workspace_id=l.workspace_id AND w.id=$4 AND w.id<>l.warehouse_id AND w.closed_at IS NULL JOIN vendor_warehouses src ON src.id=l.warehouse_id AND src.closed_at IS NULL
 WHERE l.id=$3 AND l.owner_ref='VENDOR' AND l.unit=$6 AND (l.expires_at IS NULL OR l.expires_at>now()) FOR SHARE OF w,src`, id, actor, in.Lot, in.Destination, in.Qty, in.Unit, in.Due)
				if err != nil {
					return domainkit.Change{}, err
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, apperrors.Unprocessable("INVALID_TRANSFER", "Choose a Vendor batch and a different warehouse in this workspace.")
				}
			} else {
				rows, err := tx.Query(ctx, transferQuery+" AND t.id=$2 FOR UPDATE OF t,l", actor, id)
				if err != nil {
					return domainkit.Change{}, err
				}
				t, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[transfer])
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, apperrors.NotFound("TRANSFER_NOT_FOUND", "Transfer not found.")
				}
				if err != nil {
					return domainkit.Change{}, err
				}
				changed := apperrors.Conflict("TRANSFER_CHANGED", "Refresh the transfer and check its state.")
				if in.Version != t.Version {
					return domainkit.Change{}, changed
				}
				switch {
				case action == "dispatch" && t.State == "REQUESTED":
					tag, e := tx.Exec(ctx, `UPDATE vendor_stock_lots l SET on_hand=on_hand-$2::text::numeric,version=version+1 WHERE id=$1
 AND (expires_at IS NULL OR expires_at>clock_timestamp()) AND on_hand>=$2::text::numeric+
 (SELECT coalesce(sum(qty),0) FROM vendor_stock_reservations WHERE lot_id=l.id AND state='HELD' AND expires_at>clock_timestamp())`, t.Source, t.Qty)
					if e != nil {
						return domainkit.Change{}, e
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, apperrors.Conflict("INSUFFICIENT_STOCK", "Only unreserved current stock can be dispatched.")
					}
					_, err = tx.Exec(ctx, `WITH moved AS (UPDATE vendor_transfers SET state='IN_TRANSIT',version=version+1,dispatched_at=now() WHERE id=$1 RETURNING *)
 INSERT INTO vendor_transfer_movements SELECT id,'DISPATCH',source_lot,quantity,$2,now() FROM moved`, id, actor)
				case action == "resolve" && t.State == "DISCREPANCY" && t.Reviewed == nil:
					if e := requireStaffStepUp(ctx, tx); e != nil {
						return domainkit.Change{}, e
					}
					review := strings.TrimSpace(in.Reason)
					if len(review) < 3 || len(review) > 500 {
						return domainkit.Change{}, apperrors.InvalidRequest("Explain the verified loss before closing the discrepancy.")
					}
					_, err = tx.Exec(ctx, `UPDATE vendor_transfers SET reviewed_at=clock_timestamp(),loss_review=$2,reviewed_by=$3,version=version+1 WHERE id=$1`, id, review, actor)
				case action == "cancel" && t.State == "REQUESTED":
					_, err = tx.Exec(ctx, `UPDATE vendor_transfers SET state='CANCELLED',version=version+1 WHERE id=$1`, id)
				case action == "receive" && t.State == "IN_TRANSIT":
					if (in.Qty != "0" && !validStockQuantity(in.Qty, t.Unit)) || len(in.Reason) > 1000 || in.Destination != t.Destination {
						return domainkit.Change{}, apperrors.InvalidRequest("Check the destination, quantity and reason.")
					}
					var dst *ids.ID
					if in.Qty != "0" {
						var lot ids.ID
						e := tx.QueryRow(ctx, `INSERT INTO vendor_stock_lots AS l(id,workspace_id,warehouse_id,sku_id,batch,unit,owner_ref,expires_at,on_hand,serial,custody_ref,unit_cost_minor,cost_currency)
 SELECT $1,workspace_id,$2,sku_id,batch,unit,owner_ref,expires_at,$3::text::numeric,serial,custody_ref,unit_cost_minor,cost_currency FROM vendor_stock_lots WHERE id=$4
 ON CONFLICT(warehouse_id,sku_id,batch,owner_ref) DO UPDATE SET on_hand=l.on_hand+excluded.on_hand,version=l.version+1
 WHERE l.expires_at IS NOT DISTINCT FROM excluded.expires_at AND l.unit=excluded.unit
 AND l.serial IS NOT DISTINCT FROM excluded.serial AND l.unit_cost_minor IS NOT DISTINCT FROM excluded.unit_cost_minor
 AND l.cost_currency IS NOT DISTINCT FROM excluded.cost_currency RETURNING id`, ids.New(), t.Destination, in.Qty, t.Source).Scan(&lot)
						if errors.Is(e, pgx.ErrNoRows) {
							return domainkit.Change{}, apperrors.Conflict("BATCH_MISMATCH", "Receiving batch expiry or unit differs.")
						}
						if e != nil {
							return domainkit.Change{}, e
						}
						dst = &lot
					}
					tag, e := tx.Exec(ctx, `UPDATE vendor_transfers SET state=CASE WHEN quantity=$2::text::numeric THEN 'RECEIVED' ELSE 'DISCREPANCY' END,
 received=$2::text::numeric,reason=nullif($3,''),destination_lot=$4,version=version+1,received_at=now()
 WHERE id=$1 AND quantity>=$2::text::numeric AND (quantity=$2::text::numeric OR length($3)>=3)`, id, in.Qty, strings.TrimSpace(in.Reason), dst)
					if e != nil {
						return domainkit.Change{}, e
					}
					if tag.RowsAffected() != 1 {
						return domainkit.Change{}, apperrors.InvalidRequest("Report the amount received and explain any shortage.")
					}
					if dst != nil {
						_, err = tx.Exec(ctx, `INSERT INTO vendor_transfer_movements(transfer_id,action,lot_id,qty,actor_id) VALUES($1,'RECEIVE',$2,$3::text::numeric,$4)`, id, *dst, in.Qty, actor)
					}
				default:
					return domainkit.Change{}, changed
				}
				if err != nil {
					return domainkit.Change{}, err
				}
			}
			rows, err := tx.Query(ctx, transferQuery+" AND t.id=$2", actor, id)
			if err != nil {
				return domainkit.Change{}, err
			}
			result, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[transfer])
			if err != nil {
				return domainkit.Change{}, err
			}
			changes := map[string]any{"workspace_id": result.Workspace, "transfer_id": id, "version": result.Version, "state": result.State}
			if result.Reviewed != nil {
				changes["loss_reviewed"] = true
			}
			event, err := s.rt.Event(ctx, "artisan.warehouse.transfer_changed.v1", "warehouse_transfer", id, changes)
			return domainkit.Change{Status: status, Body: result, Events: []events.Envelope{event}, Audit: &audit.Event{Action: "vendor.transfer." + action, TargetType: "warehouse_transfer", TargetID: id, Changes: changes}}, err
		})
	}
}
