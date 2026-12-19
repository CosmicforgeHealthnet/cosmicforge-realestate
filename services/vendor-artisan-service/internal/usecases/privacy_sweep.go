package usecases

import (
	"context"
	"errors"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type privacyTask struct {
	ID, Owner                   ids.ID
	Workspace, RoleID           *ids.ID
	Role, Action, Digest, State string
	Version                     int64
	Case                        *ids.ID
}

const privacyCols = ` p.id,p.owner_id,p.workspace_id,p.role_id,p.role,p.action,p.digest,p.state,p.version,p.admin_case `

type privacyDecision struct {
	ID         ids.ID  `json:"id"`
	Source     string  `json:"source_service"`
	Ref        string  `json:"source_reference"`
	Kind       string  `json:"kind"`
	State      string  `json:"state"`
	Outcome    string  `json:"outcome"`
	Maker      *ids.ID `json:"proposed_by"`
	Checker    *ids.ID `json:"decided_by"`
	Version    int64   `json:"version"`
	Attributes struct {
		Digest  string `json:"digest"`
		Subject string `json:"subject_ref"`
		Action  string `json:"action"`
		Policy  string `json:"policy"`
		Role    string `json:"role"`
	} `json:"attributes"`
}

func (s *svc) privacyHeld(ctx context.Context, owner ids.ID) (bool, error) {
	if s.admin == nil {
		return true, apperrors.Unavailable("Admin hold readback unavailable.")
	}
	ref := subjectRef(owner)
	var env struct {
		Data struct {
			Subject string `json:"subject_ref"`
			Held    *bool  `json:"held"`
		}
	}
	err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/holds", Query: url.Values{"subject_ref": {ref}}}, &env)
	if err != nil {
		return true, httpx.ToAppError(err)
	}
	if env.Data.Subject != ref || env.Data.Held == nil {
		return true, privacyChanged()
	}
	return *env.Data.Held, nil
}
func (s *svc) privacyCase(ctx context.Context, p privacyTask) (privacyDecision, error) {
	var env struct{ Data privacyDecision }
	ref := "provider-privacy:" + p.ID.String()
	if p.Case == nil {
		body := map[string]any{"kind": "PRIVACY_REQUEST", "source_reference": ref, "title": "Provider " + p.Action, "summary": "Review the scoped request under the Provider retention policy. Outstanding obligations and holds remain binding.", "attributes": map[string]any{"digest": p.Digest, "subject_ref": subjectRef(p.Owner), "action": p.Action, "policy": privacyPolicy, "role": p.Role}}
		if err := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/cases", Body: body, IdempotencyKey: ref}, nil); err != nil {
			return env.Data, httpx.ToAppError(err)
		}
	}
	if err := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"PRIVACY_REQUEST"}, "reference": {ref}}}, &env); err != nil {
		return env.Data, httpx.ToAppError(err)
	}
	d := env.Data
	if d.ID.ValidateV7() != nil || d.Source != string(platform.ArtisanService) || d.Kind != "PRIVACY_REQUEST" || d.Ref != ref || p.Case != nil && *p.Case != d.ID || d.Version < 1 ||
		d.Attributes.Digest != p.Digest || d.Attributes.Subject != subjectRef(p.Owner) || d.Attributes.Action != p.Action || d.Attributes.Role != p.Role || d.Attributes.Policy != privacyPolicy {
		return d, privacyChanged()
	}
	if d.State == "DECIDED" && (d.Maker == nil || d.Checker == nil || *d.Maker == *d.Checker || d.Maker.ValidateV7() != nil || d.Checker.ValidateV7() != nil || d.Outcome != "APPROVED" && d.Outcome != "REJECTED") {
		return d, privacyChanged()
	}
	return d, nil
}

func (s *svc) sweepPrivacy(ctx context.Context) error {
	_, err := s.rt.Pool.Exec(ctx, `UPDATE provider_privacy_preferences SET assistant_id=NULL,assisted_until=NULL,version=version+1 WHERE account_id IN
 (SELECT account_id FROM provider_privacy_preferences x WHERE x.assistant_id IS NOT NULL AND
 (x.assisted_until<=now() OR x.restricted OR NOT EXISTS(SELECT FROM provider_staff g WHERE g.account_id=x.assistant_id AND g.invited_by=x.account_id AND g.state='ACTIVE'))
 ORDER BY assisted_until LIMIT 100 FOR UPDATE SKIP LOCKED)`)
	if err != nil || s.admin == nil {
		return err
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS(SELECT id FROM provider_privacy_requests WHERE next_check<=now() OR scrub_at<=now() ORDER BY least(next_check,scrub_at),id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_privacy_requests p SET next_check=CASE WHEN resolved_at IS NULL THEN now()+interval '1 minute' END,
 scrub_at=CASE WHEN resolved_at IS NOT NULL THEN now()+interval '1 hour' END FROM due WHERE p.id=due.id RETURNING `+privacyCols)
	if e != nil {
		return e
	}
	batch, e := pgx.CollectRows(rows, pgx.RowToStructByPos[privacyTask])
	if e != nil {
		return e
	}
	var problems error
	for _, p := range batch {
		problems = errors.Join(problems, s.refreshPrivacy(ctx, p))
	}
	return problems
}

func (s *svc) refreshPrivacy(ctx context.Context, p privacyTask) error {
	if p.State == "COMPLETED" || p.State == "REJECTED" {
		held, e := s.privacyHeld(ctx, p.Owner)
		if e != nil || held {
			return e
		}
		_, e = s.rt.Pool.Exec(ctx, "UPDATE provider_privacy_requests SET detail=NULL,proposed_name=NULL,scrub_at=NULL WHERE id=$1 AND resolved_at IS NOT NULL", p.ID)
		return e
	}
	d, err := s.privacyCase(ctx, p)
	if err != nil {
		return err
	}
	if d.State != "DECIDED" {
		_, err = s.rt.Pool.Exec(ctx, `UPDATE provider_privacy_requests SET admin_case=$2,admin_version=$3 WHERE id=$1 AND version=$4 AND outcome IS NULL AND (admin_version IS NULL OR admin_version<=$3)`, p.ID, d.ID, d.Version, p.Version)
		return err
	}
	held := false
	if d.Outcome == "APPROVED" && (p.Workspace != nil || p.Action == "ERASE" || p.Action == "CORRECT") {
		held, err = s.privacyHeld(ctx, p.Owner)
		if err != nil {
			return err
		}
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var current string
		err := tx.QueryRow(ctx, `SELECT reason FROM provider_privacy_requests WHERE id=$1 AND version=$2 AND resolved_at IS NULL AND (admin_version IS NULL OR admin_version<=$3)
  AND (outcome IS NULL OR outcome=$4 AND maker=$5 AND checker=$6) FOR UPDATE`, p.ID, p.Version, d.Version, d.Outcome, d.Maker, d.Checker).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		next, reason := "COMPLETED", ""
		switch {
		case d.Outcome == "REJECTED":
			next, reason = "REJECTED", "ADMIN_DECISION"
		case held:
			next, reason = "BLOCKED", "LEGAL_HOLD"
		case p.Workspace != nil:
			open, e := hasCommitments(ctx, tx, *p.Workspace, p.Role)
			if e != nil {
				return e
			}
			next, reason = "READY", "FINAL_CONFIRMATION"
			if open {
				next, reason = "BLOCKED", "OPEN_COMMITMENTS"
			}
		case p.Action == "ERASE":
			var retained bool
			if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_workspaces w WHERE w.created_by=$1 AND (w.closed_at IS NULL OR EXISTS(
   SELECT FROM provider_open_commitments c WHERE c.workspace_id=w.id))) OR EXISTS(SELECT FROM provider_staff WHERE account_id=$1 AND state='ACTIVE')`, p.Owner).Scan(&retained); e != nil {
				return e
			}
			if retained {
				next, reason = "BLOCKED", "ACTIVE_RELATIONSHIP"
			} else {
				err = restrictPersonal(ctx, tx, p.Owner, true)
				reason = "PROFILE_ERASED_ACCOUNT_AND_AUDIT_RETAINED"
			}
		case p.Action == "RESTRICT":
			err = restrictPersonal(ctx, tx, p.Owner, false)
		case p.Action == "CORRECT":
			_, err = tx.Exec(ctx, `UPDATE domain_accounts SET display_name=(SELECT proposed_name FROM provider_privacy_requests WHERE id=$2),version=version+1,updated_at=now() WHERE id=$1`, p.Owner, p.ID)
		}
		if err != nil {
			return err
		}
		if next == "COMPLETED" && (p.Action == "CORRECT" || p.Action == "RESTRICT" || p.Action == "ERASE") {
			if err = recordPrivacyOutcome(ctx, tx, p); err != nil {
				return err
			}
		}
		if p.State == next && current == reason {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE provider_privacy_requests SET admin_case=$2,admin_version=$3,outcome=$4,maker=$5,checker=$6,state=$7,reason=$8,version=version+1,
  resolved_at=CASE WHEN $7 IN ('REJECTED','COMPLETED') THEN now() END,
  scrub_at=CASE WHEN $7 IN ('REJECTED','COMPLETED') THEN now()+interval '30 days' END,
  valid_until=CASE WHEN $7='COMPLETED' AND action IN ('ACCESS','EXPORT') THEN now()+interval '15 minutes' END,
  next_check=CASE WHEN $8='LEGAL_HOLD' THEN now()+interval '1 minute' WHEN $7 IN ('BLOCKED','READY') THEN now()+interval '5 minutes' END WHERE id=$1`, p.ID, d.ID, d.Version, d.Outcome, d.Maker, d.Checker, next, reason)
		if err != nil {
			return err
		}
		ch, err := s.privacyChange(ctx, tx, p.ID, next, p.Version+1, 200)
		if err != nil {
			return err
		}
		return s.rt.Commit(ctx, tx, ch)
	})
}

func restrictPersonal(ctx context.Context, tx pgx.Tx, id ids.ID, erase bool) error {
	var lock ids.ID
	if e := tx.QueryRow(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", id).Scan(&lock); e != nil {
		return e
	}
	_, e := tx.Exec(ctx, `INSERT INTO provider_privacy_preferences(account_id,restricted) VALUES($1,true)
 ON CONFLICT(account_id) DO UPDATE SET consent=false,restricted=true,assistant_id=NULL,assisted_until=NULL,version=provider_privacy_preferences.version+1`, id)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `UPDATE artisan_profiles SET listed=false,availability='UNAVAILABLE',display_name=CASE WHEN $2 THEN 'Former provider' ELSE display_name END,
 regions=CASE WHEN $2 THEN '{}' ELSE regions END,skills=CASE WHEN $2 THEN '{}' ELSE skills END,version=version+1,updated_at=now() WHERE account_id=$1`, id, erase)
	if e != nil || !erase {
		return e
	}
	_, e = tx.Exec(ctx, "UPDATE domain_accounts SET display_name='Former provider',version=version+1,updated_at=now() WHERE id=$1", id)
	return e
}
func hasCommitments(ctx context.Context, tx pgx.Tx, id ids.ID, role string) (bool, error) {
	var open bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_open_commitments WHERE workspace_id=$1 AND ($2='' OR role=$2))`, id, role).Scan(&open)
	return open, err
}
