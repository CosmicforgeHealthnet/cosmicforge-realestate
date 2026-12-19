package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func custodyChanged() error {
	return apperrors.Conflict("CUSTODY_CHANGED", "Check the membership, asset, location and outstanding responsibilities.")
}

const activeCustodian = ` FROM provider_staff st JOIN vendor_warehouses w ON w.id=st.warehouse_id AND w.workspace_id=st.workspace_id
 JOIN provider_workspaces b ON b.id=w.workspace_id AND b.legal_type='BUSINESS' AND b.closed_at IS NULL
 JOIN domain_accounts a ON a.id=st.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN domain_accounts o ON o.id=b.created_by AND o.status='ACTIVE' AND o.email_verified_at IS NOT NULL
 WHERE st.state='ACTIVE' AND w.closed_at IS NULL AND 'VENDOR_WAREHOUSE'=ANY(st.permissions) `

// A pending issue is an invitation to accept physical responsibility. It
// never creates warehouse access, moves units or changes title to stock.
func (s *svc) issueCustody(w http.ResponseWriter, r *http.Request) {
	member, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Asset   ids.ID `json:"asset_id"`
		Kind    string `json:"asset_kind"`
		Version int64  `json:"membership_version"`
	}
	s.rt.Command(w, r, "staff.custody.issue", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Asset.ValidateV7() != nil || in.Kind != "STOCK_LOT" && in.Kind != "WAREHOUSE_KEY" {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a stock lot or opaque warehouse key tag.")
		}
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		owner := domainkit.ActorID(ctx)
		var workspace, warehouse ids.ID
		err := tx.QueryRow(ctx, `SELECT b.id,w.id`+activeCustodian+` AND st.id=$1 AND st.version=$2 AND o.id=$3 FOR SHARE OF st,b,w,a,o`, member, in.Version, owner).Scan(&workspace, &warehouse)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, missingStaff()
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = staffRole(ctx, tx, workspace, "VENDOR"); err != nil {
			return domainkit.Change{}, err
		}
		if in.Kind == "STOCK_LOT" {
			var ok bool
			err = tx.QueryRow(ctx, `SELECT true FROM vendor_stock_lots WHERE id=$1 AND warehouse_id=$2 AND workspace_id=$3 AND owner_ref='VENDOR' AND on_hand>0 FOR SHARE`, in.Asset, warehouse, workspace).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, custodyChanged()
			}
			if err != nil {
				return domainkit.Change{}, err
			}
		}
		id := ids.New()
		result, err := tx.Exec(ctx, `INSERT INTO provider_staff_custody(id,workspace_id,warehouse_id,member_id,asset_kind,asset_id,issued_by)
 VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`, id, workspace, warehouse, member, in.Kind, in.Asset, owner)
		if err != nil {
			return domainkit.Change{}, err
		}
		if result.RowsAffected() != 1 {
			return domainkit.Change{}, custodyChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "state": "AWAITING_RECEIPT"}, Audit: &audit.Event{Action: "staff.custody.issued", TargetType: "staff_custody", TargetID: id}}, nil
	})
}

func (s *svc) staffAssets(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT c.id,jsonb_build_object('id',c.id,'membership_id',c.member_id,'warehouse_id',c.warehouse_id,
 'asset_kind',c.asset_kind,'asset_id',c.asset_id,'issued_at',c.issued_at,'received_at',c.received_at,
 'state',CASE WHEN st.state<>'ACTIVE' THEN 'RECOVER' WHEN c.received_at IS NULL THEN 'AWAITING_RECEIPT' ELSE 'HELD' END)
 FROM provider_staff_custody c JOIN provider_staff st ON st.id=c.member_id
 JOIN provider_workspaces b ON b.id=c.workspace_id AND b.closed_at IS NULL
 WHERE (b.created_by=$1 OR st.account_id=$1 AND st.state='ACTIVE' AND st.warehouse_id=c.warehouse_id AND 'VENDOR_WAREHOUSE'=ANY(st.permissions))
 AND c.recovered_at IS NULL AND ($2::uuid IS NULL OR c.id<$2) ORDER BY c.id DESC LIMIT 51`)
}

func (s *svc) resolveCustody(receive bool) http.HandlerFunc {
	action, state := "recover", "RECOVERED"
	if receive {
		action, state = "receive", "HELD"
	}
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Reason string `json:"reason,omitempty"`
		}
		var request any
		if !receive {
			request = &in
		}
		s.rt.Command(w, r, "staff.custody."+action, request, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if err := requireStaffStepUp(ctx, tx); err != nil {
				return domainkit.Change{}, err
			}
			actor := domainkit.ActorID(ctx)
			if receive {
				var workspace ids.ID
				err := tx.QueryRow(ctx, `SELECT b.id`+activeCustodian+` AND st.account_id=$1 AND EXISTS(
 SELECT FROM provider_staff_custody c WHERE c.id=$2 AND c.member_id=st.id AND c.warehouse_id=w.id AND c.issued_by<>$1
 AND c.received_at IS NULL AND c.recovered_at IS NULL) FOR SHARE OF st,w,b,a,o`, actor, id).Scan(&workspace)
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, missingStaff()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
				if err = staffRole(ctx, tx, workspace, "VENDOR"); err != nil {
					return domainkit.Change{}, err
				}
				result, err := tx.Exec(ctx, `UPDATE provider_staff_custody c SET received_at=clock_timestamp()
 WHERE c.id=$1 AND c.received_at IS NULL AND c.recovered_at IS NULL AND (c.asset_kind='WAREHOUSE_KEY' OR EXISTS(
 SELECT FROM vendor_stock_lots l WHERE l.id=c.asset_id AND l.warehouse_id=c.warehouse_id AND l.owner_ref='VENDOR' AND l.on_hand>0 FOR SHARE))`, id)
				if err != nil {
					return domainkit.Change{}, err
				}
				if result.RowsAffected() != 1 {
					return domainkit.Change{}, custodyChanged()
				}
			} else {
				reason := strings.TrimSpace(in.Reason)
				if len(reason) < 3 || len(reason) > 500 {
					return domainkit.Change{}, apperrors.InvalidRequest("Record the return, rotation or cancellation.")
				}
				result, err := tx.Exec(ctx, `UPDATE provider_staff_custody c SET recovered_at=clock_timestamp(),recovered_by=$2,recovery_reason=$3
 FROM provider_workspaces b WHERE c.id=$1 AND c.recovered_at IS NULL AND b.id=c.workspace_id AND b.created_by=$2`, id, actor, reason)
				if err != nil {
					return domainkit.Change{}, err
				}
				if result.RowsAffected() != 1 {
					return domainkit.Change{}, missingStaff()
				}
			}
			return domainkit.Change{Body: map[string]any{"id": id, "state": state}, Audit: &audit.Event{Action: "staff.custody." + action, TargetType: "staff_custody", TargetID: id}}, nil
		})
	}
}

// A manager sees the responsibilities, not the former worker's credentials.
// A successor still needs their own verified shift and permission checks.
const exitPending = ` FROM provider_staff_exit_cases e JOIN provider_workspaces b ON b.id=e.workspace_id
 CROSS JOIN LATERAL (SELECT
 (SELECT count(*) FROM provider_staff_custody c WHERE c.member_id=e.member_id AND c.recovered_at IS NULL) assets,
 (SELECT count(*) FROM provider_stock_approval_rules r WHERE r.membership_id=e.member_id AND NOT EXISTS(
 SELECT FROM provider_stock_approval_rules newer WHERE newer.warehouse_id=r.warehouse_id AND newer.version>r.version)) rules,
 ARRAY(SELECT j.id FROM artisan_service_bookings j WHERE j.id=ANY(e.affected_bookings) AND j.state='CONFIRMED' AND j.visit_state<>'COMPLETED'
 AND NOT EXISTS(SELECT FROM artisan_crew_assignments ca JOIN artisan_worker_shifts sh ON sh.id=ca.shift_id
 JOIN artisan_worker_checks q ON q.id=sh.qualification_id JOIN provider_staff st ON st.id=q.membership_id
 WHERE ca.booking_id=j.id AND ca.slot_id=j.slot_id AND ca.released_at IS NULL AND ca.lead_worker AND sh.withdrawn_at IS NULL
 AND st.state='ACTIVE' AND st.id<>e.member_id) ORDER BY j.id) jobs) todo
 WHERE b.created_by=$1 AND e.closed_at IS NULL `

func (s *svc) staffExits(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT e.member_id,jsonb_build_object('membership_id',e.member_id,'workspace_id',e.workspace_id,'membership_version',e.membership_version,
 'opened_at',e.opened_at,'released_shift_count',cardinality(e.released_shifts),'open_bookings',todo.jobs,'open_assets',todo.assets,'open_rules',todo.rules)`+exitPending+` AND ($2::uuid IS NULL OR e.member_id<$2) ORDER BY e.member_id DESC LIMIT 51`)
}

func (s *svc) finishHandover(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Version int64  `json:"membership_version"`
		Reason  string `json:"reason"`
	}
	s.rt.Command(w, r, "staff.handover.complete", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if err := requireStaffStepUp(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		reason := strings.TrimSpace(in.Reason)
		if len(reason) < 3 || len(reason) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Record the handover outcome.")
		}
		result, err := tx.Exec(ctx, `UPDATE provider_staff_exit_cases SET closed_at=clock_timestamp(),closed_by=$1,resolution=$4 WHERE member_id=$2
 AND closed_at IS NULL AND membership_version=$3 AND EXISTS(SELECT 1`+exitPending+` AND e.member_id=$2 AND todo.assets=0 AND todo.rules=0 AND cardinality(todo.jobs)=0)`, actor, id, in.Version, reason)
		if err != nil {
			return domainkit.Change{}, err
		}
		if result.RowsAffected() != 1 {
			return domainkit.Change{}, custodyChanged()
		}
		return domainkit.Change{Body: map[string]any{"membership_id": id, "state": "COMPLETED"}, Audit: &audit.Event{Action: "staff.handover.completed", TargetType: "staff_exit", TargetID: id}}, nil
	})
}
