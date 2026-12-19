package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func warehouseChanged() error {
	return apperrors.Conflict("WAREHOUSE_CHANGED", "Refresh the location, check its capacity and confirm it is open.")
}

// Serialize changes to the layout, admissions and closure. Check dependencies
// in a separate statement after taking the lock to observe concurrent commits.
func lockWarehouse(ctx context.Context, tx pgx.Tx, id ids.ID) (int64, error) {
	var version int64
	err := tx.QueryRow(ctx, `SELECT w.version FROM vendor_warehouses w
 JOIN provider_workspace_memberships m ON m.workspace_id=w.workspace_id AND m.membership='OWNER'
 WHERE w.id=$1 AND w.closed_at IS NULL AND m.account_id=$2 FOR UPDATE OF w`, id, domainkit.ActorID(ctx)).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, apperrors.NotFound("WAREHOUSE_NOT_FOUND", "Choose an open location you own.")
	}
	return version, err
}

const locationBusy = `SELECT EXISTS(
 SELECT FROM vendor_stock_lots WHERE warehouse_id=$1 AND on_hand>0
 UNION ALL SELECT FROM vendor_transfers t JOIN vendor_stock_lots l ON l.id=t.source_lot
 WHERE (t.state IN ('REQUESTED','IN_TRANSIT') OR t.state='DISCREPANCY' AND t.reviewed_at IS NULL) AND (t.destination_id=$1 OR l.warehouse_id=$1)
 UNION ALL SELECT FROM provider_staff_custody WHERE warehouse_id=$1 AND recovered_at IS NULL
 UNION ALL SELECT FROM provider_staff WHERE warehouse_id=$1 AND state IN ('INVITED','ACTIVE')
 UNION ALL SELECT FROM provider_staff_templates WHERE warehouse_id=$1 AND retired_at IS NULL
 UNION ALL SELECT FROM vendor_pickup_windows WHERE warehouse_id=$1 AND closed_at IS NULL AND ends_at>clock_timestamp()
 UNION ALL SELECT FROM vendor_pickup_reservations r JOIN vendor_seller_orders o ON o.hold_id=r.hold_id
 JOIN vendor_warehouses w ON w.id=r.warehouse_id AND w.workspace_id=o.workspace_id
 WHERE r.warehouse_id=$1 AND o.state NOT IN ('CANCELLED','EXPIRED','COLLECTED')
 UNION ALL SELECT FROM vendor_equipment WHERE warehouse_id=$1
 UNION ALL SELECT FROM vendor_production_orders p JOIN vendor_custom_orders o ON o.id=p.order_id
 WHERE p.warehouse_id=$1 AND o.state NOT IN ('CANCELLED','EXPIRED','DELIVERED')
 UNION ALL SELECT FROM vendor_rfqs WHERE warehouse_id=$1 AND state IN ('OPEN','PARTIALLY_AWARDED')
 UNION ALL SELECT FROM vendor_rfqs r JOIN vendor_supplier_bids b ON b.rfq_id=r.id
 JOIN vendor_purchase_orders o ON o.bid_id=b.id WHERE r.warehouse_id=$1 AND o.state NOT IN ('MATCHED','CANCELLED')
 UNION ALL SELECT FROM vendor_pos_registers p JOIN vendor_pos_shifts s ON s.register_id=p.id
 LEFT JOIN vendor_pos_charges c ON c.shift_id=s.id WHERE p.warehouse_id=$1 AND
 (s.state<>'CLOSED' OR c.state IN ('AWAITING_APPROVAL','READY','PENDING','REFUND_PENDING','REVIEW'))
 UNION ALL SELECT FROM vendor_pos_registers p JOIN vendor_pos_receipts r ON r.register_id=p.id
 LEFT JOIN vendor_pos_adjustments a ON a.receipt_id=r.id
 WHERE p.warehouse_id=$1 AND a.receipt_id IS NULL AND (r.conflict IS NOT NULL OR EXISTS(
 SELECT FROM jsonb_array_elements(r.lines) line WHERE r.occurred_at+coalesce((line->>'return_window_days')::int,0)*interval '1 day'>=clock_timestamp()))
 UNION ALL SELECT FROM vendor_returns r JOIN vendor_stock_reservations h ON h.id=r.reservation_id
 JOIN vendor_stock_lots l ON l.id=h.lot_id WHERE l.warehouse_id=$1 AND r.state IN ('REQUESTED','AUTHORIZED','RECEIVED')
)`

func (s *svc) changeWarehouse(closeLocation bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Version  int64    `json:"version"`
			Kind     string   `json:"kind"`
			Hours    string   `json:"opening_hours"`
			Coverage []string `json:"coverage"`
			Capacity int      `json:"bin_capacity"`
			Reason   string   `json:"reason"`
		}
		action := "vendor.warehouse.configure"
		if closeLocation {
			action = "vendor.warehouse.close"
		}
		s.rt.Command(w, r, action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if err := requireStaffStepUp(ctx, tx); err != nil {
				return domainkit.Change{}, err
			}
			version, err := lockWarehouse(ctx, tx, id)
			if err != nil {
				return domainkit.Change{}, err
			}
			if version != in.Version {
				return domainkit.Change{}, warehouseChanged()
			}
			state := "OPEN"
			if closeLocation {
				reason := strings.TrimSpace(in.Reason)
				if len(reason) < 3 || len(reason) > 500 {
					return domainkit.Change{}, apperrors.InvalidRequest("Supply the reason for closure.")
				}
				var busy bool
				if err = tx.QueryRow(ctx, locationBusy, id).Scan(&busy); err != nil {
					return domainkit.Change{}, err
				}
				if busy {
					return domainkit.Change{}, apperrors.Conflict("WAREHOUSE_IN_USE", "Hand over stock, staff, equipment and outstanding work before closing this location.")
				}
				_, err = tx.Exec(ctx, `UPDATE vendor_warehouses SET closed_at=clock_timestamp(),closed_by=$2,closure_reason=$3,version=version+1 WHERE id=$1`, id, domainkit.ActorID(ctx), reason)
				state = "CLOSED"
			} else {
				in.Hours = strings.TrimSpace(in.Hours)
				if len(in.Hours) < 3 || len(in.Hours) > 300 || len(in.Coverage) < 1 || len(in.Coverage) > 100 || in.Capacity < 1 || in.Capacity > 10000 {
					return domainkit.Change{}, apperrors.InvalidRequest("Set hours, regions and capacity between 1 and 10000 bins.")
				}
				switch in.Kind {
				case "BRANCH", "WAREHOUSE", "SHOWROOM", "FACTORY", "DISTRIBUTION_CENTRE", "PICKUP_POINT":
				default:
					return domainkit.Change{}, apperrors.InvalidRequest("Choose a supported location type.")
				}
				seen := map[string]bool{}
				for _, v := range in.Coverage {
					if !regionRE.MatchString(v) || seen[v] {
						return domainkit.Change{}, apperrors.InvalidRequest("Use distinct region codes.")
					}
					seen[v] = true
				}
				tag, e := tx.Exec(ctx, `UPDATE vendor_warehouses SET version=version+1,kind=$2,opening_hours=$3,coverage=$4,bin_capacity=$5 WHERE id=$1
    AND $5::integer>=(SELECT count(*) FROM vendor_bins WHERE warehouse_id=$1 AND retired_at IS NULL)`, id, in.Kind, in.Hours, in.Coverage, in.Capacity)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, warehouseChanged()
				}
			}
			return domainkit.Change{Status: 200, Body: map[string]any{"id": id, "version": version + 1, "state": state}, Audit: &audit.Event{Action: action, TargetType: "warehouse", TargetID: id}}, err
		})
	}
}
