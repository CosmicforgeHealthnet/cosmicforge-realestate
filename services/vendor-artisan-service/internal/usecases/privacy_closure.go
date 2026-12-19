package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func (s *svc) confirmPrivacyApproval(ctx context.Context, id, actor ids.ID, version int64, state string) error {
	// Confirm this exact approval is still current before the owner can
	// close the scope. A later Admin reversal always fails closed.
	var p privacyTask
	var maker, checker ids.ID
	var approved int64
	err := s.rt.Pool.QueryRow(ctx, `SELECT `+privacyCols+`,p.maker,p.checker,p.admin_version FROM provider_privacy_requests p
        WHERE p.id=$1 AND p.state=$4 AND p.version=$2 AND p.owner_id=$3`, id, version, actor, state).Scan(
		&p.ID, &p.Owner, &p.Workspace, &p.RoleID, &p.Role, &p.Action, &p.Digest, &p.State, &p.Version, &p.Case, &maker, &checker, &approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return privacyChanged()
	}
	if err != nil {
		return err
	}
	if s.admin == nil {
		return apperrors.Unavailable("Admin approval unavailable.")
	}
	approval, err := s.privacyCase(ctx, p)
	if err != nil {
		return err
	}
	if approval.State != "DECIDED" || approval.Outcome != "APPROVED" || approval.Version != approved || *approval.Maker != maker || *approval.Checker != checker {
		return privacyChanged()
	}
	held, err := s.privacyHeld(ctx, actor)
	if err != nil {
		return err
	}
	if held {
		return privacyChanged()
	}
	return nil
}

func (s *svc) completeClosure(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	var checked closureServicing
	var workspace ids.ID
	var role string
	actor := domainkit.ActorID(r.Context())
	pre := func(ctx context.Context) error {
		if err := requireStaffStepUp(ctx, s.rt.Pool); err != nil {
			return err
		}
		var business bool
		err := s.rt.Pool.QueryRow(ctx, `SELECT p.workspace_id,p.role,w.legal_type='BUSINESS' FROM provider_privacy_requests p JOIN provider_workspaces w ON w.id=p.workspace_id
  WHERE p.id=$1 AND p.owner_id=$2 AND p.version=$3 AND p.state='READY' AND p.outcome='APPROVED' AND w.closed_at IS NULL`, id, actor, input.Version).Scan(&workspace, &role, &business)
		if errors.Is(err, pgx.ErrNoRows) {
			return privacyChanged()
		}
		if err != nil {
			return err
		}
		if err = s.confirmPrivacyApproval(ctx, id, actor, input.Version, "READY"); err != nil {
			return err
		}
		checked, err = s.checkClosureServicing(ctx, workspace, role)
		if err != nil {
			return err
		}
		if s.payment == nil {
			return apperrors.Unavailable("Payment clearance unavailable.")
		}
		org, account := ids.Nil, actor
		if business {
			org, account = workspace, workspace
		}
		var env struct {
			Data struct {
				Account ids.ID `json:"account_id"`
				Vendor  *bool  `json:"vendor_blocked"`
				Artisan *bool  `json:"artisan_blocked"`
			}
		}
		err = s.payment.Do(requestcontext.WithOrganization(ctx, org), httpx.Request{Method: "GET", Path: "/internal/v1/provider-clearance/" + account.String()}, &env)
		if err != nil {
			return httpx.ToAppError(err)
		}
		d := env.Data
		if d.Account != account || d.Vendor == nil || d.Artisan == nil {
			return apperrors.Unavailable("Payment clearance mismatch.")
		}
		if role != "ARTISAN" && *d.Vendor || role != "VENDOR" && *d.Artisan {
			return apperrors.Conflict("PAYMENT_OUTSTANDING", "Resolve the outstanding financial obligations before closure.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "privacy.finalize", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var current ids.ID
		e := tx.QueryRow(ctx, `SELECT p.id FROM provider_privacy_requests p JOIN provider_workspaces w ON w.id=p.workspace_id AND w.closed_at IS NULL
  WHERE p.id=$1 AND p.owner_id=$2 AND p.version=$3 AND p.state='READY' AND p.outcome='APPROVED' FOR UPDATE OF p,w`, id, actor, input.Version).Scan(&current)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, privacyChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		rows, e := tx.Query(ctx, `SELECT id,role,state FROM provider_role_grants WHERE workspace_id=$1 AND ($2='' OR role=$2) ORDER BY id FOR UPDATE`, workspace, role)
		if e != nil {
			return domainkit.Change{}, e
		}
		type target struct {
			ID          ids.ID
			Role, State string
		}
		grants, e := pgx.CollectRows(rows, pgx.RowToStructByPos[target])
		if e != nil {
			return domainkit.Change{}, e
		}
		open, e := hasCommitments(ctx, tx, workspace, role)
		if e != nil {
			return domainkit.Change{}, e
		}
		if open {
			return domainkit.Change{}, privacyChanged()
		}
		if e = s.lockClosureServicing(ctx, tx, workspace, role, checked); e != nil {
			return domainkit.Change{}, e
		}
		for _, g := range grants {
			if g.State == "WITHDRAWN" {
				continue
			}
			if g.State == "SUSPENDED" {
				return domainkit.Change{}, privacyChanged()
			}
			if _, e = tx.Exec(ctx, "UPDATE provider_category_grants SET state='WITHDRAWN',version=version+1 WHERE role_id=$1", g.ID); e != nil {
				return domainkit.Change{}, e
			}
			ch, e := s.recordRole(ctx, tx, g.ID, workspace, g.Role, "WITHDRAWN", "ADMIN_CLOSURE")
			if e != nil {
				return domainkit.Change{}, e
			}
			if e = s.rt.Commit(ctx, tx, ch); e != nil {
				return domainkit.Change{}, e
			}
		}
		if role != "ARTISAN" {
			if e = retainRentalCustody(ctx, tx, id, workspace); e != nil {
				return domainkit.Change{}, e
			}
		}
		if e = s.closeListings(ctx, tx, workspace, role); e != nil {
			return domainkit.Change{}, e
		}
		if e = s.endStaff(ctx, tx, workspace, role); e != nil {
			return domainkit.Change{}, e
		}
		if role == "" {
			if _, e = tx.Exec(ctx, "UPDATE provider_workspaces SET closed_at=now(),version=version+1 WHERE id=$1", workspace); e != nil {
				return domainkit.Change{}, e
			}
		}
		if _, e = tx.Exec(ctx, "UPDATE auth_sessions SET revoked_at=now(),revoke_reason='PROVIDER_CLOSURE' WHERE account_id=$1 AND revoked_at IS NULL", actor); e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, `UPDATE provider_privacy_requests SET state='COMPLETED',reason='WITHDRAWN',version=version+1,next_check=NULL,resolved_at=now(),scrub_at=now()+interval '30 days' WHERE id=$1`, id); e != nil {
			return domainkit.Change{}, e
		}
		return s.privacyChange(ctx, tx, id, "COMPLETED", input.Version+1, 200)
	})
}

func (s *svc) closeListings(ctx context.Context, tx pgx.Tx, workspace ids.ID, role string) error {
	if role != "ARTISAN" {
		if _, e := tx.Exec(ctx, "UPDATE vendor_products SET state='PAUSED',updated_at=now() WHERE workspace_id=$1 AND state IN ('UNDER_REVIEW','PUBLISHED')", workspace); e != nil {
			return e
		}
	}
	if role == "VENDOR" {
		return nil
	}
	rows, e := tx.Query(ctx, "UPDATE artisan_services SET state='PAUSED',updated_at=now() WHERE workspace_id=$1 AND state IN ('UNDER_REVIEW','PUBLISHED') RETURNING id,version,service_type_id", workspace)
	if e != nil {
		return e
	}
	type listing struct {
		ID      ids.ID
		Version int64
		Type    ids.ID
	}
	items, e := pgx.CollectRows(rows, pgx.RowToStructByPos[listing])
	if e != nil {
		return e
	}
	for _, item := range items {
		if e = s.emit(ctx, tx, "artisan.service.withdrawn.v1", "service_offering", item.ID, map[string]any{"id": item.ID, "version": item.Version, "service_type_id": item.Type}); e != nil {
			return e
		}
	}
	_, e = tx.Exec(ctx, `UPDATE artisan_profiles SET listed=false,availability='UNAVAILABLE',version=version+1,updated_at=now() WHERE account_id IN
 (SELECT created_by FROM provider_workspaces WHERE id=$1 AND legal_type='INDIVIDUAL')`, workspace)
	return e
}

// Preserve the unaffected role in a mixed company. Remove combined access
// and warehouse scope if the corresponding Vendor role is withdrawn.
func (s *svc) endStaff(ctx context.Context, tx pgx.Tx, workspace ids.ID, role string) error {
	rows, e := tx.Query(ctx, `WITH affected AS (
 SELECT id,ARRAY(SELECT p FROM unnest(permissions) p WHERE $2<>'' AND p<>'COMBINED_REPORTS' AND split_part(p,'_',1)<>$2) remaining
 FROM provider_staff WHERE workspace_id=$1 AND state IN ('ACTIVE','INVITED') AND ($2='' OR EXISTS(SELECT FROM unnest(permissions) p WHERE split_part(p,'_',1)=$2))
 ORDER BY id FOR UPDATE)
 UPDATE provider_staff g SET state=CASE WHEN cardinality(remaining)=0 THEN 'REVOKED' ELSE state END,
 permissions=CASE WHEN cardinality(remaining)=0 THEN permissions ELSE remaining END,warehouse_id=CASE WHEN $2='VENDOR' AND cardinality(remaining)>0 THEN NULL ELSE warehouse_id END,
 ended_at=CASE WHEN cardinality(remaining)=0 THEN now() END,reason='Approved provider closure',version=version+1 FROM affected a WHERE g.id=a.id RETURNING g.id,g.state,g.version,g.account_id`, workspace, role)
	if e != nil {
		return e
	}
	type member struct {
		ID      ids.ID
		State   string
		Version int64
		Account *ids.ID
	}
	members, e := pgx.CollectRows(rows, pgx.RowToStructByPos[member])
	if e != nil {
		return e
	}
	for _, m := range members {
		if role != "VENDOR" {
			if e = s.handoverWorker(ctx, tx, m.ID); e != nil {
				return e
			}
		}
		if m.Account != nil {
			if _, e = tx.Exec(ctx, "UPDATE auth_sessions SET revoked_at=now(),revoke_reason='STAFF_CLOSURE' WHERE account_id=$1 AND revoked_at IS NULL", *m.Account); e != nil {
				return e
			}
		}
		if e = s.staffEvent(ctx, tx, staffGrant{ID: m.ID, Workspace: workspace, State: m.State, Version: m.Version}); e != nil {
			return e
		}
	}
	return nil
}
