package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func privacyChanged() error {
	return apperrors.Conflict("PRIVACY_REQUEST_CHANGED", "Check the current request, role and workspace versions.")
}
func privacyMissing() error {
	return apperrors.NotFound("PRIVACY_REQUEST_NOT_FOUND", "No matching request.")
}
func subjectRef(id ids.ID) string {
	return security.SHA256Hex([]byte("provider-privacy:" + id.String()))
}

func (s *svc) privacyPreferences(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version   int64      `json:"version"`
		Consent   bool       `json:"optional_consent"`
		Format    string     `json:"accessible_format"`
		Assistant *ids.ID    `json:"assistant_id"`
		Until     *time.Time `json:"assisted_until"`
	}
	s.rt.Command(w, r, "privacy.preferences", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		if !slices.Contains([]string{"STANDARD", "PLAIN_TEXT", "SCREEN_READER", "LARGE_PRINT"}, in.Format) ||
			(in.Assistant == nil) != (in.Until == nil) || in.Assistant != nil && (*in.Assistant == actor || in.Assistant.ValidateV7() != nil || !in.Until.After(s.rt.Now()) || in.Until.After(s.rt.Now().Add(24*time.Hour))) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose an accessible format and an optional assistant for no more than 24 hours.")
		}
		if in.Assistant != nil {
			if e := requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			var ok bool
			if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_staff WHERE invited_by=$1 AND account_id=$2 AND state='ACTIVE')`, actor, *in.Assistant).Scan(&ok); e != nil {
				return domainkit.Change{}, e
			}
			if !ok {
				return domainkit.Change{}, missingStaff()
			}
		}
		if _, e := tx.Exec(ctx, "INSERT INTO provider_privacy_preferences(account_id) VALUES($1) ON CONFLICT DO NOTHING", actor); e != nil {
			return domainkit.Change{}, e
		}
		var v int64
		e := tx.QueryRow(ctx, `UPDATE provider_privacy_preferences SET consent=$2,accessible_format=$3,assistant_id=$4,assisted_until=$5,version=version+1
  WHERE account_id=$1 AND version=$6 AND (NOT restricted OR (NOT $2 AND $4::uuid IS NULL)) RETURNING version`, actor, in.Consent, in.Format, in.Assistant, in.Until, in.Version).Scan(&v)
		if errors.Is(e, pgx.ErrNoRows) {
			e = privacyChanged()
		}
		return domainkit.Change{Body: map[string]any{"version": v, "optional_consent": in.Consent, "accessible_format": in.Format}, Audit: &audit.Event{Action: "privacy.preferences", TargetType: "account", TargetID: actor, Changes: map[string]any{"consent": in.Consent, "assisted": in.Assistant != nil}}}, e
	})
}

func (s *svc) readPreferences(w http.ResponseWriter, r *http.Request) {
	var data json.RawMessage
	e := s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('optional_consent',coalesce(p.consent,false),'restricted',coalesce(p.restricted,false),
 'accessible_format',coalesce(p.accessible_format,'STANDARD'),'version',coalesce(p.version,1),
 'assistant_id',CASE WHEN g.current_grant THEN p.assistant_id END,'assisted_until',CASE WHEN g.current_grant THEN p.assisted_until END)
 FROM domain_accounts a LEFT JOIN provider_privacy_preferences p ON p.account_id=a.id
 CROSS JOIN LATERAL (SELECT NOT p.restricted AND p.assisted_until>now() AND EXISTS(
 SELECT FROM provider_staff g WHERE g.invited_by=a.id AND g.account_id=p.assistant_id AND g.state='ACTIVE') AS current_grant) g
 WHERE a.id=$1`, domainkit.ActorID(r.Context())).Scan(&data)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, data)
}

type privacyInput struct {
	Action  string `json:"action"`
	Detail  string `json:"detail"`
	Name    string `json:"display_name"`
	Version int64  `json:"version"`
}

const privacyPolicy = "PROVIDER_MINIMIZATION_V1"

func (s *svc) requestPrivacy(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in privacyInput
		var target ids.ID
		if action != "" {
			id, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			target = id
		}
		s.rt.Command(w, r, "privacy.request"+strings.ToLower(action), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if e := requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			actor, id := domainkit.ActorID(ctx), ids.New()
			var workspace, roleID *ids.ID
			var role string
			if action != "" {
				if in.Action != "" || in.Name != "" {
					return domainkit.Change{}, privacyChanged()
				}
				in.Action = action
				if in.Detail == "" && action == "WITHDRAW" {
					in.Detail = "Owner requests role withdrawal."
				}
				sql := "SELECT id FROM provider_workspaces WHERE id=$1 AND created_by=$2 AND closed_at IS NULL FOR UPDATE"
				if action == "WITHDRAW" {
					sql = "SELECT w.id FROM provider_workspaces w JOIN provider_role_grants g ON g.workspace_id=w.id WHERE g.id=$1 AND w.created_by=$2 AND w.closed_at IS NULL FOR UPDATE OF w"
				}
				var key ids.ID
				err := tx.QueryRow(ctx, sql, target, actor).Scan(&key)
				if errors.Is(err, pgx.ErrNoRows) {
					return domainkit.Change{}, privacyMissing()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
				workspace = &key
				var version int64
				if action == "WITHDRAW" {
					roleID = &target
					err = tx.QueryRow(ctx, "SELECT role,version FROM provider_role_grants WHERE id=$1 AND state NOT IN ('SUSPENDED','WITHDRAWN') FOR UPDATE", target).Scan(&role, &version)
				} else {
					err = tx.QueryRow(ctx, "SELECT version FROM provider_workspaces WHERE id=$1", key).Scan(&version)
				}
				if errors.Is(err, pgx.ErrNoRows) || err == nil && version != in.Version {
					return domainkit.Change{}, privacyChanged()
				}
				if err != nil {
					return domainkit.Change{}, err
				}
				var overlap bool
				if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_privacy_requests WHERE workspace_id=$1 AND resolved_at IS NULL AND (role=$2 OR role='' OR $2=''))`, key, role).Scan(&overlap); err != nil {
					return domainkit.Change{}, err
				}
				if overlap {
					return domainkit.Change{}, privacyChanged()
				}
			} else if !slices.Contains([]string{"ACCESS", "EXPORT", "CORRECT", "RESTRICT", "ERASE"}, in.Action) {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose a supported privacy request.")
			}
			if in.Action == "CORRECT" || in.Action == "ERASE" {
				if _, e := tx.Exec(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", actor); e != nil {
					return domainkit.Change{}, e
				}
				var pending bool
				if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_privacy_requests WHERE owner_id=$1 AND action IN ('CORRECT','ERASE') AND resolved_at IS NULL)`, actor).Scan(&pending); e != nil {
					return domainkit.Change{}, e
				}
				if pending {
					return domainkit.Change{}, privacyChanged()
				}
			}
			in.Name = strings.TrimSpace(in.Name)
			if !jobText(in.Detail) || (in.Action == "CORRECT") != (in.Name != "") || in.Name != "" && (len(in.Name) < 2 || len(in.Name) > 120 || strings.ContainsAny(in.Name, "\r\n\t")) {
				return domainkit.Change{}, apperrors.InvalidRequest("Provide the reason and a display name only for a correction.")
			}
			raw, _ := json.Marshal([]any{actor, id, workspace, roleID, in, privacyPolicy})
			digest := security.SHA256Hex(raw)
			tag, e := tx.Exec(ctx, `INSERT INTO provider_privacy_requests(id,owner_id,workspace_id,role_id,role,action,detail,proposed_name,digest,policy)
    VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,''),$9,$10) ON CONFLICT DO NOTHING`, id, actor, workspace, roleID, role, in.Action, in.Detail, in.Name, digest, privacyPolicy)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, privacyChanged()
			}
			return s.privacyChange(ctx, tx, id, "PENDING_ADMIN", 1, 202)
		})
	}
}
func (s *svc) privacyChange(ctx context.Context, tx pgx.Tx, id ids.ID, state string, version int64, status int) (domainkit.Change, error) {
	body := map[string]any{"id": id, "version": version, "state": state}
	err := s.emit(ctx, tx, "artisan.privacy.changed.v1", "privacy_request", id, body)
	return domainkit.Change{Status: status, Body: body, Audit: &audit.Event{Action: "privacy.changed", TargetType: "privacy_request", TargetID: id, Changes: body}}, err
}

// An invited assistant may see progress only during the specific grant.
// Never return the reason, display name, attachments, policy or export.
func (s *svc) readPrivacy(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out json.RawMessage
	e = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('id',p.id,'action',p.action,'state',p.state,'version',p.version,'created_at',p.created_at,'resolved_at',p.resolved_at)
 ||CASE WHEN p.owner_id=$2 THEN jsonb_build_object('role',p.role,'workspace_id',p.workspace_id,'admin_case_id',p.admin_case,'policy',p.policy,
 'reason',p.reason,'valid_until',p.valid_until,
 'outcome_receipt',(SELECT jsonb_build_object('action',o.action,'applied_at',o.applied_at,'account_version',o.account_version,
 'profile_version',o.profile_version,'optional_contact_blocked',o.optional_contact_blocked,'assistance_revoked',o.assistance_revoked,
 'directory_hidden',o.unlisted,'display_name_erased',o.display_name_erased,'retired_exports',o.retired_exports,
 'retained',jsonb_build_array('ACCOUNT','AUDIT','CONTRACTS','FINANCIAL_HISTORY')) FROM provider_privacy_outcomes o WHERE o.request_id=p.id),
 'commitments',coalesce((SELECT jsonb_agg(z.record) FROM (
 SELECT jsonb_build_object('role',c.role,'kind',c.kind,'resource_id',c.resource_id,'handover_state',h.state) record
 FROM provider_open_commitments c LEFT JOIN provider_handover_refs h ON h.request_id=p.id AND h.resource_kind=c.kind AND h.resource_id=c.resource_id AND h.state<>'DECLINED'
 WHERE c.workspace_id=p.workspace_id AND (p.role='' OR c.role=p.role) ORDER BY c.kind,c.resource_id LIMIT 100)z),'[]'::jsonb)) ELSE '{}'::jsonb END
 FROM provider_privacy_requests p WHERE p.id=$1 AND (p.owner_id=$2 OR EXISTS(
 SELECT FROM provider_privacy_preferences x JOIN provider_staff g ON g.account_id=x.assistant_id AND g.invited_by=x.account_id AND g.state='ACTIVE'
 WHERE x.account_id=p.owner_id AND x.assistant_id=$2 AND NOT x.restricted AND x.assisted_until>now() AND g.workspace_id=p.workspace_id))`, id, domainkit.ActorID(r.Context())).Scan(&out)
	if errors.Is(e, pgx.ErrNoRows) {
		e = privacyMissing()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, out)
}
