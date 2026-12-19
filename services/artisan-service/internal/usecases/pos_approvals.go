package usecases

import (
	"context"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) posSupervisor(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Member  ids.ID `json:"membership_id"`
		Enabled *bool  `json:"enabled"`
	}
	s.rt.Command(w, r, "pos.supervisor", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		a, e := registerAccess(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if a.Owner != domainkit.ActorID(ctx) || input.Enabled == nil {
			return domainkit.Change{}, posMissing()
		}
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_pos_supervisors(register_id,membership_id,enabled)
 SELECT $1,id,$3 FROM provider_staff WHERE id=$2 AND state='ACTIVE' AND warehouse_id=$4 AND 'VENDOR_CASHIER'=ANY(permissions)
 FOR SHARE ON CONFLICT(register_id,membership_id) DO UPDATE SET enabled=excluded.enabled`, id, input.Member, *input.Enabled, a.Warehouse)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, posMissing()
		}
		return domainkit.Change{Body: input, Audit: posAudit("supervisor", "pos_register", id)}, nil
	})
}

// The cashier cannot enter an arbitrary tax rate or override prices. Bind
// one owner-approved concession and tax disclosure to a specific receipt.
func (s *svc) approveCart(w http.ResponseWriter, r *http.Request) {
	var c posCart
	s.rt.Command(w, r, "pos.approve_cart", &c, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := c.validate(c.Mode == "OFFLINE_CASH"); e != nil {
			return domainkit.Change{}, e
		}
		if c.Discount == 0 && c.Tax == nil {
			return domainkit.Change{}, posChanged()
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		a, e := shiftAccess(ctx, tx, c.Shift, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if a.Owner != domainkit.ActorID(ctx) {
			return domainkit.Change{}, posMissing()
		}
		if e = requireIntake(ctx, tx, vendorRole, a.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		raw, _ := json.Marshal(c)
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_pos_approvals(id,shift_id,local_id,digest,approved_by,expires_at)
 SELECT $1,id,$3,$4,$5,clock_timestamp()+interval '10 minutes' FROM vendor_pos_shifts
 WHERE id=$2 AND state='OPEN' AND device_id=$6 AND opened_at<=$7 AND $7<=clock_timestamp()
 AND NOT EXISTS(SELECT FROM vendor_pos_receipts WHERE device_id=$6 AND local_id=$3) ON CONFLICT DO NOTHING`, id, c.Shift, c.Local, security.SHA256Hex(raw), a.Owner, c.Device, c.Occurred)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, posChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "local_id": c.Local}, Audit: posAudit("approved_cart", "pos_approval", id)}, nil
	})
}
