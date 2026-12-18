package domainkit

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A handover permits a replacement manager to observe an existing obligation.
// Its terms live solely in the source projection, never in the supplier grant.
type SupplyHandover struct {
	Assignment        ids.ID    `json:"assignment_id"`
	Manager           ids.ID    `json:"manager_id"`
	PermissionVersion int64     `json:"permission_version"`
	Expires           time.Time `json:"expires_at"`
}
type SupplyHandoverInput struct {
	Version int64          `json:"version"`
	Digest  string         `json:"digest"`
	Action  string         `json:"action"`
	Target  SupplyHandover `json:"target"`
}
type SupplyHandoverStatus struct {
	ID       ids.ID     `json:"id"`
	Property ids.ID     `json:"property_id"`
	Listing  ids.ID     `json:"listing_id"`
	Version  int64      `json:"version"`
	Action   string     `json:"action"`
	State    string     `json:"state"`
	Observed *time.Time `json:"observed_at,omitempty"`
	Checked  *time.Time `json:"last_checked_at,omitempty"`
	Expires  time.Time  `json:"expires_at"`
}

func (s *SupplyRecord) Handover(in SupplyHandoverInput, now time.Time) error {
	o, target := &s.Order, in.Target
	if o.Direct || o.Action == ManagedReturn || in.Version != o.Version || in.Digest != o.Digest || target.Assignment.ValidateV7() != nil || target.Manager.ValidateV7() != nil || target.PermissionVersion < 1 || target.Expires.IsZero() {
		return SupplyConflict()
	}
	switch in.Action {
	case "GRANT":
		if target.Assignment == s.Grant.Assignment || target.Manager == s.Grant.Manager || !now.Before(target.Expires) || target.Expires.After(now.Add(90*24*time.Hour)) || o.Handover != nil && now.Before(o.Handover.Expires) {
			return SupplyConflict()
		}
		o.Handover = &target
	case "REVOKE":
		x := o.Handover
		if x == nil || x.Manager != target.Manager || x.Assignment != target.Assignment || x.PermissionVersion != target.PermissionVersion || !x.Expires.Equal(target.Expires) {
			return SupplyConflict()
		}
		o.Handover = nil
	default:
		return SupplyConflict()
	}
	o.Version++
	return nil
}

// Issuers must re-authorize the exact manager, property and permission version
// in the same transaction. No customer details, prices, evidence or authority
// to take over the original approval are delegated to the new manager.
func SupplyHandovers(ctx context.Context, tx pgx.Tx, principal, property, assignment, manager ids.ID, permission int64, now time.Time) ([]SupplyHandoverStatus, error) {
	rows, e := tx.Query(ctx, `SELECT projection,last_checked_at FROM property_supply_orders
 WHERE principal_id=$1 AND property_id=$2 AND projection ? 'handover'
 AND projection->'handover'->>'assignment_id'=$3 AND projection->'handover'->>'manager_id'=$4
 AND (projection->'handover'->>'permission_version')::bigint=$5 AND (projection->'handover'->>'expires_at')::timestamptz>$6
 ORDER BY id DESC LIMIT 100`, principal, property, assignment.String(), manager.String(), permission, now)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (SupplyHandoverStatus, error) {
		var o SupplyOrder
		var v SupplyHandoverStatus
		if e := row.Scan(&o, &v.Checked); e != nil {
			return v, e
		}
		if o.Handover == nil || o.Direct || o.Property != property {
			return v, SupplyConflict()
		}
		v.ID, v.Property, v.Listing, v.Version = o.ID, o.Property, o.Terms.Listing, o.Version
		v.Action, v.State, v.Observed, v.Expires = o.Action, o.State, o.Observed, o.Handover.Expires
		return v, nil
	})
}
