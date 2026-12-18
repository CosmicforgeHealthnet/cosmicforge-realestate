package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A place is reserved for a checkout at each origin, regardless of lot count.
// Cancellation and expiry immediately restore capacity, including before a sweep.
const pickupUsage = `(SELECT count(*) FROM vendor_pickup_reservations r
 JOIN vendor_checkout_holds h ON h.id=r.hold_id
 JOIN vendor_commerce_quotes q ON q.id=h.quote_id
 WHERE r.window_id=w.id AND ((h.state='HELD' AND q.expires_at>clock_timestamp()) OR h.state='PAYMENT_PENDING'
 OR h.state='PAID' AND EXISTS(SELECT FROM vendor_stock_reservations res JOIN vendor_stock_lots t ON t.id=res.lot_id
 WHERE res.commerce_hold=h.id AND t.warehouse_id=r.warehouse_id AND res.state IN ('HELD','COLLECTED'))))`

func (s *svc) pickupWindows(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',w.id,'warehouse_id',w.warehouse_id,'public_point',w.public_point,
 'starts_at',w.starts_at,'ends_at',w.ends_at,'capacity',w.capacity,'reserved',`+pickupUsage+`)
 FROM vendor_pickup_windows w JOIN vendor_warehouses d ON w.warehouse_id=d.id
 JOIN provider_workspace_memberships m ON m.workspace_id=d.workspace_id
 WHERE m.account_id=$1 AND d.workspace_id=$2 AND m.membership='OWNER' AND w.closed_at IS NULL AND w.ends_at>now() ORDER BY w.starts_at,w.id`, domainkit.ActorID(ctx), workspace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[map[string]any])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": list})
}

func (s *svc) createPickupWindow(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Warehouse ids.ID    `json:"warehouse_id"`
		Point     string    `json:"public_point"`
		Start     time.Time `json:"starts_at"`
		End       time.Time `json:"ends_at"`
		Capacity  int       `json:"capacity"`
	}
	s.rt.Command(w, r, "pickup.create", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		point := strings.TrimSpace(in.Point)
		start, end := in.Start.UTC().Truncate(time.Microsecond), in.End.UTC().Truncate(time.Microsecond)
		if len([]rune(point)) < 3 || len([]rune(point)) > 300 || !start.After(s.rt.Now()) || !end.After(start) || in.Capacity < 1 || in.Capacity > 2147483647 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a public collection point, future window and positive capacity.")
		}
		var depot ids.ID
		err := tx.QueryRow(ctx, `SELECT d.id FROM vendor_warehouses d JOIN provider_workspace_memberships m USING(workspace_id)
 WHERE d.id=$1 AND d.closed_at IS NULL AND m.account_id=$2 AND m.membership='OWNER' FOR UPDATE OF d`, in.Warehouse, actor).Scan(&depot)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("WAREHOUSE_NOT_FOUND", "Choose your warehouse.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO vendor_pickup_windows(id,warehouse_id,public_point,starts_at,ends_at,capacity,created_by)
 SELECT $1,$2,$3,$4,$5,$6,$7 WHERE NOT EXISTS(SELECT FROM vendor_pickup_windows
 WHERE warehouse_id=$2 AND closed_at IS NULL AND starts_at<$5 AND ends_at>$4)`, id, depot, point, start, end, in.Capacity, actor)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("PICKUP_OVERLAP", "There is already a collection window at that time.")
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id}, Audit: &audit.Event{Action: "pickup.created", TargetType: "pickup_window", TargetID: id}}, nil
	})
}

func (s *svc) closePickupWindow(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct{}
	s.rt.Command(w, r, "pickup.close", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var found ids.ID
		err := tx.QueryRow(ctx, `SELECT w.id FROM vendor_pickup_windows w JOIN vendor_warehouses d ON d.id=w.warehouse_id
 JOIN provider_workspace_memberships m ON m.workspace_id=d.workspace_id
 WHERE w.id=$1 AND m.account_id=$2 AND m.membership='OWNER' FOR UPDATE OF w`, id, domainkit.ActorID(ctx)).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("WINDOW_NOT_FOUND", "Collection window not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		tag, err := tx.Exec(ctx, `UPDATE vendor_pickup_windows w SET closed_at=coalesce(closed_at,now()) WHERE w.id=$1 AND `+pickupUsage+`=0`, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, apperrors.Conflict("PICKUP_RESERVED", "A buyer has reserved this window.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "closed": true}, Audit: &audit.Event{Action: "pickup.closed", TargetType: "pickup_window", TargetID: id}}, nil
	})
}
