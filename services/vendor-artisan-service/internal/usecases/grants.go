package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func ensureGrant(ctx context.Context, tx pgx.Tx, workspace ids.ID, role string) error {
	_, err := tx.Exec(ctx, `INSERT INTO provider_role_grants(id,workspace_id,role) VALUES($1,$2,$3) ON CONFLICT(workspace_id,role) DO NOTHING`, ids.New(), workspace, role)
	return err
}

func (s *svc) reconcileGrant(ctx context.Context, tx pgx.Tx, caseID ids.ID, d eligibilityDecision) ([]events.Envelope, error) {
	scope := d.Scope
	var closed bool
	if e := tx.QueryRow(ctx, "SELECT closed_at IS NOT NULL FROM provider_workspaces WHERE id=$1 FOR SHARE", scope.Workspace).Scan(&closed); e != nil || closed {
		return nil, e
	}
	if err := ensureGrant(ctx, tx, scope.Workspace, scope.Role); err != nil {
		return nil, err
	}
	var id ids.ID
	var before string
	err := tx.QueryRow(ctx, `SELECT id,state FROM provider_role_grants WHERE workspace_id=$1 AND role=$2 FOR UPDATE`, scope.Workspace, scope.Role).Scan(&id, &before)
	if err != nil {
		return nil, err
	}
	state := d.Outcome
	if state == "APPROVED" {
		state = "ACTIVE"
	}
	var version int64
	err = tx.QueryRow(ctx, `INSERT INTO provider_category_grants AS g(role_id,workspace_id,role,category_key,state,category_case_id)
 SELECT $1,$2,$3,$4,$5,c.id FROM provider_category_verification_cases c WHERE c.id=$6 AND c.superseded_by IS NULL AND c.workspace_id=$2 AND c.provider_role=$3 AND c.category_key=$4
 ON CONFLICT(role_id,category_key) DO UPDATE SET state=excluded.state,version=g.version+1,category_case_id=excluded.category_case_id
 WHERE (g.category_case_id=excluded.category_case_id AND g.state<>excluded.state AND g.state IN ('UNDER_REVIEW','EVIDENCE_REQUIRED','EXPIRED'))
 OR (g.state='REJECTED' AND EXISTS(SELECT FROM provider_proof_appeals a JOIN provider_category_verification_cases prior ON prior.id=a.category_case_id
 JOIN provider_eligibility_reviews old ON old.category_case_id=prior.id AND old.admin_case_id=a.parent_case
 WHERE a.category_case_id=g.category_case_id AND a.outcome='OVERTURNED' AND prior.superseded_by=excluded.category_case_id))
 OR (g.state='EXPIRED' AND EXISTS(SELECT FROM provider_category_verification_cases previous WHERE previous.id=g.category_case_id AND previous.superseded_by IS NOT NULL))
 RETURNING version`, id, scope.Workspace, scope.Role, scope.Category, state, caseID).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	event, err := s.rt.Event(ctx, "artisan.category.eligibility_changed.v1", "category_case", caseID, map[string]any{"workspace_id": scope.Workspace, "role": scope.Role, "category_key": scope.Category, "state": state, "version": version, "reason": "ADMIN_REVIEW"})
	if err != nil {
		return nil, err
	}
	out := []events.Envelope{event}
	if before == "PAUSED" || before == "SUSPENDED" || before == "WITHDRAWING" || before == "WITHDRAWN" {
		return out, nil
	}
	var next string
	err = tx.QueryRow(ctx, `SELECT CASE WHEN bool_or(g.state='ACTIVE' AND r.expires_at>now()) THEN 'ACTIVE'
 WHEN bool_or(g.state='UNDER_REVIEW') THEN 'UNDER_REVIEW'
 WHEN count(*)<jsonb_array_length(a.details->'categories') THEN 'EVIDENCE_REQUIRED' ELSE 'REJECTED' END
 FROM provider_category_grants g JOIN provider_eligibility_reviews r ON r.category_case_id=g.category_case_id
 JOIN provider_onboarding_flows f ON f.workspace_id=g.workspace_id JOIN provider_role_applications a ON a.flow_id=f.id AND a.role=g.role
 WHERE g.role_id=$1 GROUP BY a.details`, id).Scan(&next)
	if err != nil || before == next {
		return out, err
	}
	change, err := s.recordRole(ctx, tx, id, scope.Workspace, scope.Role, next, "ADMIN_REVIEW")
	return append(out, change.Events...), err
}

func (s *svc) recordRole(ctx context.Context, tx pgx.Tx, id, workspace ids.ID, role, state, reason string) (domainkit.Change, error) {
	var version int64
	err := tx.QueryRow(ctx, `UPDATE provider_role_grants SET state=$2,version=version+1 WHERE id=$1 RETURNING version`, id, state).Scan(&version)
	if err != nil {
		return domainkit.Change{}, err
	}
	var actor any
	if reason != "PROOF_EXPIRED" {
		actor = domainkit.ActorID(ctx)
	}
	_, err = tx.Exec(ctx, `INSERT INTO provider_role_actions(role_id,version,actor_id,action) VALUES($1,$2,$3,$4)`, id, version, actor, reason)
	if err != nil {
		return domainkit.Change{}, err
	}
	body := map[string]any{"role_id": id, "workspace_id": workspace, "role": role, "state": state, "version": version, "reason": reason}
	e, err := s.rt.Event(ctx, "artisan.role.state_changed.v1", "role_grant", id, body)
	return domainkit.Change{Body: body, Events: []events.Envelope{e}, Audit: &audit.Event{Action: "provider.role.changed", TargetType: "role_grant", TargetID: id, Changes: body}}, err
}

func (s *svc) changeRole(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var input struct {
			Version int64  `json:"version"`
			Case    ids.ID `json:"category_case_id"`
		}
		var proof, legal workspaceVerification
		pre := func(ctx context.Context) error {
			if action != "renew" {
				return nil
			}
			var e error
			proof, legal, e = s.eligibilityProofs(ctx, input.Case)
			return e
		}
		s.rt.CommandWithPre(w, r, "provider.role."+action, &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var workspace ids.ID
			var role, state string
			var version int64
			err := tx.QueryRow(ctx, `SELECT g.workspace_id,g.role,g.state,g.version FROM provider_role_grants g JOIN provider_workspace_memberships m ON m.workspace_id=g.workspace_id
 WHERE g.id=$1 AND m.account_id=$2 AND m.membership='OWNER' FOR UPDATE OF g,m`, id, domainkit.ActorID(ctx)).Scan(&workspace, &role, &state, &version)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, apperrors.NotFound("ROLE_NOT_FOUND", "Role not found.")
			}
			if err != nil {
				return domainkit.Change{}, err
			}
			if version != input.Version {
				return domainkit.Change{}, apperrors.Conflict("ROLE_CHANGED", "Reload the current role version.")
			}
			switch {
			case action == "pause" && state == "ACTIVE":
				state = "PAUSED"
			case action == "renew" && state == "PAUSED":
				if err := requireIntake(ctx, tx, role, workspace); err != nil {
					return domainkit.Change{}, err
				}
				var valid bool
				err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider_category_grants g JOIN provider_eligibility_reviews r ON r.category_case_id=g.category_case_id
 WHERE g.role_id=$1 AND g.category_case_id=$2 AND g.state='ACTIVE' AND r.state='APPROVED' AND r.expires_at>now() AND r.category_verification_id=$3 AND r.legal_verification_id=$4)`, id, input.Case, proof.VerificationID, legal.VerificationID).Scan(&valid)
				if err != nil {
					return domainkit.Change{}, err
				}
				if !valid {
					return domainkit.Change{}, apperrors.PermissionDenied("An approved category for this role is required.")
				}
				state = "ACTIVE"
			default:
				return domainkit.Change{}, apperrors.Conflict("ROLE_TRANSITION_DENIED", "The current role does not allow this action.")
			}
			return s.recordRole(ctx, tx, id, workspace, role, state, action)
		})
	}
}

func (s *svc) capabilities(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, err := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace."))
		return
	}
	if _, err = s.ownedWorkspaceLegalType(ctx, workspace); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := s.workspaceGrants(ctx, workspace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"workspace_id": workspace, "items": items})
}

// Read the selected workspace on each request. Never promote token role
// claims to catalogue or booking authority.
func (s *svc) workspaceGrants(ctx context.Context, workspace ids.ID) ([]map[string]any, error) {
	rows, err := s.rt.Pool.Query(ctx, `SELECT g.id,g.role,
 CASE WHEN g.state IN ('ACTIVE','PAUSED') AND ip.role IS NOT NULL THEN 'WITHDRAWING' ELSE g.state END,
 g.version,k.key,c.category_case_id,
 CASE WHEN c.state IN ('WITHDRAWN','SUSPENDED','REJECTED') THEN c.state
 WHEN review.expires_at<=now() THEN 'EXPIRED'
 WHEN c.state IN ('ACTIVE','PAUSED') AND ip.role IS NOT NULL THEN 'WITHDRAWING'
 ELSE coalesce(c.state,'EVIDENCE_REQUIRED') END
 FROM provider_role_grants g JOIN provider_onboarding_flows f ON f.workspace_id=g.workspace_id
 JOIN provider_role_applications a ON a.flow_id=f.id AND a.role=g.role
 CROSS JOIN LATERAL jsonb_array_elements_text(a.details->'categories') k(key)
 LEFT JOIN provider_intake_paused ip ON ip.workspace_id=g.workspace_id AND ip.role=g.role
 LEFT JOIN provider_category_grants c ON c.role_id=g.id AND c.category_key=k.key
 LEFT JOIN provider_eligibility_reviews review ON review.category_case_id=c.category_case_id
 WHERE g.workspace_id=$1 AND f.account_id=$2 ORDER BY g.role,k.key`, workspace, domainkit.ActorID(ctx))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (map[string]any, error) {
		var id ids.ID
		var caseID *ids.ID
		var role, state, key, category string
		var version int64
		if err := row.Scan(&id, &role, &state, &version, &key, &caseID, &category); err != nil {
			return nil, err
		}
		return map[string]any{"role_id": id, "role": role, "role_state": state, "version": version, "category_key": key, "category_state": category, "category_case_id": caseID}, nil
	})
}
