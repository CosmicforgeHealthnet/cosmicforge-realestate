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

const maxCash int64 = 9000000000000000

func posChanged() error {
	return apperrors.Conflict("REGISTER_CHANGED", "Check the register, shift, receipt and cash count.")
}
func posMissing() error {
	return apperrors.NotFound("REGISTER_NOT_FOUND", "Register or shift not found.")
}
func posError(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return posMissing()
	}
	return e
}
func posAudit(action, kind string, id ids.ID) *audit.Event {
	return &audit.Event{Action: "pos." + action, TargetType: kind, TargetID: id}
}

type posAccess struct {
	Register, Warehouse, Workspace, Owner ids.ID
	Member                                *ids.ID
}

const registerScope = ` FROM vendor_pos_registers pr
 JOIN vendor_warehouses wh ON wh.id=pr.warehouse_id AND wh.closed_at IS NULL JOIN provider_workspaces w ON w.id=wh.workspace_id
 JOIN provider_role_grants gr ON gr.workspace_id=w.id AND gr.role='VENDOR' `
const posFrom = registerScope + " AND gr.state='ACTIVE' "

// A new invitation never takes over a previous staff member's open till.
func registerAccess(ctx context.Context, db querier, id ids.ID, lock bool) (posAccess, error) {
	return scopedRegister(ctx, db, id, lock, false)
}

func scopedRegister(ctx context.Context, db querier, id ids.ID, lock, settling bool) (posAccess, error) {
	var a posAccess
	scope := posFrom
	// Settling an existing till discharges an obligation. It does not open a
	// shift, authorize an adjustment or accept money for a new sale.
	if settling {
		scope = registerScope + " AND gr.state IN ('ACTIVE','PAUSED','WITHDRAWING','EXPIRED') "
	}
	sql := "SELECT pr.id,wh.id,w.id,w.created_by" + scope + " WHERE pr.id=$1"
	if lock {
		sql += " FOR UPDATE OF pr FOR SHARE OF gr,w,wh"
	}
	e := db.QueryRow(ctx, sql, id).Scan(&a.Register, &a.Warehouse, &a.Workspace, &a.Owner)
	if e != nil {
		return a, posError(e)
	}
	actor := domainkit.ActorID(ctx)
	if a.Owner != actor {
		sql = `SELECT id FROM provider_staff WHERE account_id=$1 AND workspace_id=$2 AND warehouse_id=$3 AND state='ACTIVE' AND 'VENDOR_CASHIER'=ANY(permissions)`
		if lock {
			sql += " FOR SHARE"
		}
		e = db.QueryRow(ctx, sql, actor, a.Workspace, a.Warehouse).Scan(&a.Member)
	}
	return a, posError(e)
}

func (s *svc) newRegister(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Warehouse ids.ID `json:"warehouse_id"`
		Label     string `json:"label"`
	}
	s.rt.Command(w, r, "pos.register", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		label := strings.TrimSpace(in.Label)
		if len(label) < 2 || len(label) > 80 {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a register label of 2 to 80 bytes.")
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_pos_registers(id,warehouse_id,label,created_by)
 SELECT $1,wh.id,$3,$4 FROM vendor_warehouses wh JOIN provider_workspaces w ON w.id=wh.workspace_id
 JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='VENDOR' AND g.state='ACTIVE'
 WHERE wh.id=$2 AND wh.closed_at IS NULL AND w.created_by=$4 FOR SHARE OF w,g,wh ON CONFLICT DO NOTHING`, id, in.Warehouse, label, domainkit.ActorID(ctx))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, posChanged()
		}
		a, e := registerAccess(ctx, tx, id, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = requireIntake(ctx, tx, vendorRole, a.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "label": label}, Audit: posAudit("registered", "pos_register", id)}, nil
	})
}

func (s *svc) registers(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT pr.id,jsonb_build_object('id',pr.id,'label',pr.label,'warehouse_id',wh.id,'warehouse',wh.name,
 'workspace_id',w.id,'owner',w.created_by=$1,'shift',(SELECT jsonb_build_object('id',ps.id,'state',ps.state,'opened_at',ps.opened_at,'mine',ps.cashier=$1,'counted_minor',CASE WHEN w.created_by=$1 OR EXISTS(SELECT FROM vendor_pos_supervisors sp JOIN provider_staff st ON st.id=sp.membership_id WHERE sp.register_id=pr.id AND sp.enabled AND st.account_id=$1 AND st.state='ACTIVE') THEN ps.counted_minor END)
 FROM vendor_pos_shifts ps WHERE ps.register_id=pr.id AND ps.state<>'CLOSED'))`+posFrom+`
 WHERE (w.created_by=$1 OR EXISTS(SELECT FROM provider_staff st WHERE st.warehouse_id=wh.id AND st.account_id=$1 AND st.state='ACTIVE' AND 'VENDOR_CASHIER'=ANY(st.permissions)))
 AND ($2::uuid IS NULL OR pr.id<$2) ORDER BY pr.id DESC LIMIT 51`)
}

func (s *svc) openTill(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Register ids.ID `json:"register_id"`
		Device   ids.ID `json:"device_id"`
		Opening  *int64 `json:"opening_minor"`
	}
	s.rt.Command(w, r, "pos.open", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Opening == nil || *in.Opening < 0 || *in.Opening > maxCash || in.Device.ValidateV7() != nil {
			return domainkit.Change{}, apperrors.InvalidRequest("Specify a device ID and opening cash amount.")
		}
		a, e := registerAccess(ctx, tx, in.Register, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = requireIntake(ctx, tx, vendorRole, a.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_pos_shifts(id,register_id,cashier,membership_id,device_id,opening_minor) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, id, in.Register, domainkit.ActorID(ctx), a.Member, in.Device, *in.Opening)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, posChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "state": "OPEN"}, Audit: posAudit("opened", "pos_shift", id)}, nil
	})
}
func shiftAccess(ctx context.Context, db querier, id ids.ID, lock bool) (posAccess, error) {
	var register ids.ID
	e := db.QueryRow(ctx, "SELECT register_id FROM vendor_pos_shifts WHERE id=$1", id).Scan(&register)
	if e != nil {
		return posAccess{}, posError(e)
	}
	return registerAccess(ctx, db, register, lock)
}

func (s *svc) settleTill(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, e := pathID(r)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		var input struct {
			Count  *int64 `json:"counted_minor"`
			Reason string `json:"reason"`
		}
		action := "close"
		if approve {
			action = "approve_variance"
		}
		s.rt.Command(w, r, "pos."+action, &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if input.Count == nil || *input.Count < 0 || *input.Count > maxCash {
				return domainkit.Change{}, posChanged()
			}
			var register ids.ID
			if e := tx.QueryRow(ctx, "SELECT register_id FROM vendor_pos_shifts WHERE id=$1", id).Scan(&register); e != nil {
				return domainkit.Change{}, posError(e)
			}
			a, e := scopedRegister(ctx, tx, register, true, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			actor := domainkit.ActorID(ctx)
			var state string
			var expected int64
			if approve {
				if actor != a.Owner {
					var allowed bool
					e = tx.QueryRow(ctx, "SELECT enabled FROM vendor_pos_supervisors WHERE register_id=$1 AND membership_id=$2 FOR SHARE", a.Register, a.Member).Scan(&allowed)
					if errors.Is(e, pgx.ErrNoRows) || e == nil && !allowed {
						return domainkit.Change{}, posMissing()
					}
					if e != nil {
						return domainkit.Change{}, e
					}
				}
				if !jobText(input.Reason) {
					return domainkit.Change{}, posMissing()
				}
				if e = requireStaffStepUp(ctx, tx); e != nil {
					return domainkit.Change{}, e
				}
				e = tx.QueryRow(ctx, `UPDATE vendor_pos_shifts SET state='CLOSED',reviewed_at=clock_timestamp(),reviewed_by=$2,reason=$4
 WHERE id=$1 AND state='VARIANCE' AND counted_by<>$2 AND counted_minor=$3 RETURNING state,expected_minor`, id, actor, *input.Count, input.Reason).Scan(&state, &expected)
			} else {
				e = tx.QueryRow(ctx, `WITH totals AS (
 SELECT coalesce(sum(r.amount_minor) FILTER(WHERE r.number IS NOT NULL AND r.shift_id=$1),0)
 -coalesce(sum(r.amount_minor) FILTER(WHERE adj.shift_id=$1 AND adj.action IN ('VOID','RETURN')),0) sales,
 count(*) FILTER(WHERE r.conflict IS NOT NULL AND adj.receipt_id IS NULL) unresolved
 FROM vendor_pos_receipts r LEFT JOIN vendor_pos_adjustments adj ON adj.receipt_id=r.id WHERE r.mode<>'ELECTRONIC' AND (r.shift_id=$1 OR adj.shift_id=$1))
 UPDATE vendor_pos_shifts SET state=CASE WHEN opening_minor+sales=$3 THEN 'CLOSED' ELSE 'VARIANCE' END,
 counted_minor=$3,expected_minor=opening_minor+sales,counted_by=$2,counted_at=clock_timestamp() FROM totals
 WHERE id=$1 AND state='OPEN' AND unresolved=0
 AND NOT EXISTS(SELECT FROM vendor_pos_charges WHERE shift_id=$1 AND state IN ('AWAITING_APPROVAL','READY','PENDING','REVIEW'))
 AND (cashier=$2 AND membership_id IS NOT DISTINCT FROM $4::uuid OR $5)
 RETURNING state,expected_minor`, id, actor, *input.Count, a.Member, actor == a.Owner).Scan(&state, &expected)
			}
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, posChanged()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			event := map[string]any{"id": id, "state": state}
			if e = s.emit(ctx, tx, "artisan.pos.shift_reconciled.v1", "pos_shift", id, event); e != nil {
				return domainkit.Change{}, e
			}
			return domainkit.Change{Body: map[string]any{"id": id, "state": state, "counted_minor": *input.Count, "expected_minor": expected, "variance_minor": *input.Count - expected}, Audit: posAudit(action, "pos_shift", id)}, nil
		})
	}
}
