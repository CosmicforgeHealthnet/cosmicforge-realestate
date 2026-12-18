package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func proofChanged() error {
	return apperrors.Conflict("PROOF_CHANGED", "Choose a current rejected case without an existing appeal.")
}

func (s *svc) proofAppeal(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if r.Method == "GET" {
		var item json.RawMessage
		err = s.rt.Pool.QueryRow(r.Context(), `SELECT jsonb_build_object('id',id,'case_id',$1::uuid,'state',coalesce(outcome,'PENDING'),'created_at',created_at,'decided_at',decided_at)
   FROM provider_proof_appeals WHERE coalesce(category_case_id,legal_case_id)=$1 AND actor_id=$2`, id, domainkit.ActorID(r.Context())).Scan(&item)
		if errors.Is(err, pgx.ErrNoRows) {
			err = apperrors.NotFound("APPEAL_NOT_FOUND", "No appeal found.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, item)
		return
	}
	var in struct {
		Proof   ids.ID `json:"verification_id"`
		Grounds string `json:"grounds"`
	}
	var original workspaceVerification
	pre := func(ctx context.Context) error {
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		if n := len(strings.TrimSpace(in.Grounds)); n < 10 || n > 2000 {
			return apperrors.InvalidRequest("Describe the grounds in 10 to 2000 characters without document numbers.")
		}
		var e error
		original, e = s.ownedWorkspaceVerification(ctx, id)
		if e != nil {
			return e
		}
		if original.VerificationID == nil || *original.VerificationID != in.Proof {
			return proofChanged()
		}
		return s.readWorkspaceVerification(ctx, &original)
	}
	s.rt.CommandWithPre(w, r, "provider.verification.appeal", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		var legal, category, parent *ids.ID
		var active bool
		actor := domainkit.ActorID(ctx)
		e := tx.QueryRow(ctx, `SELECT closed_at IS NULL AND created_by=$2 FROM provider_workspaces WHERE id=$1 FOR UPDATE`, original.WorkspaceID, actor).Scan(&active)
		if e != nil {
			return domainkit.Change{}, e
		}
		if !active {
			return domainkit.Change{}, proofChanged()
		}
		e = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM "+workspaceVerificationCases+" c WHERE id=$1 AND workspace_id=$2 AND verification_id=$3)", id, original.WorkspaceID, in.Proof).Scan(&active)
		if e != nil {
			return domainkit.Change{}, e
		}
		if !active {
			return domainkit.Change{}, proofChanged()
		}
		if original.Requirement == categoryEligibility {
			category = &id
			e = tx.QueryRow(ctx, "SELECT admin_case_id FROM provider_eligibility_reviews WHERE category_case_id=$1 AND category_verification_id=$2 AND state='REJECTED' FOR SHARE", id, in.Proof).Scan(&parent)
			if e != nil && !errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, e
			}
		} else {
			legal = &id
		}
		if parent == nil && original.Status != "REJECTED" {
			return domainkit.Change{}, proofChanged()
		}
		appeal := ids.New()
		grounds := strings.TrimSpace(in.Grounds)
		raw, _ := json.Marshal([]any{appeal, id, in.Proof, parent, grounds})
		tag, e := tx.Exec(ctx, `INSERT INTO provider_proof_appeals (id,workspace_id,actor_id,legal_case_id,category_case_id,proof_id,parent_case,grounds,digest)
   VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT DO NOTHING`, appeal, original.WorkspaceID, actor, legal, category, in.Proof, parent, grounds, security.SHA256Hex(raw))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, proofChanged()
		}
		return domainkit.Change{Status: 202, Body: map[string]any{"id": appeal, "case_id": id, "state": "PENDING"}, Audit: &audit.Event{Action: "provider.proof.appealed", TargetType: "proof_appeal", TargetID: appeal}}, nil
	})
}

type proofAppealTask struct {
	ID, Case, Proof ids.ID
	Parent, Admin   *ids.ID
	Digest, Grounds string
}

func (s *svc) sweepProofAppeals(ctx context.Context) error {
	if s.admin == nil {
		return nil
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS (SELECT id FROM provider_proof_appeals WHERE outcome IS NULL AND next_attempt<=now() ORDER BY next_attempt,id LIMIT 20 FOR UPDATE SKIP LOCKED)
 UPDATE provider_proof_appeals a SET next_attempt=now()+interval '1 minute' FROM due WHERE a.id=due.id
 RETURNING a.id,coalesce(a.category_case_id,a.legal_case_id),a.proof_id,a.parent_case,a.admin_case,a.digest,a.grounds`)
	if e != nil {
		return e
	}
	tasks, e := pgx.CollectRows(rows, pgx.RowToStructByPos[proofAppealTask])
	if e != nil {
		return e
	}
	var problems error
	for _, task := range tasks {
		problems = errors.Join(problems, s.refreshProofAppeal(ctx, task))
	}
	return problems
}

func (s *svc) refreshProofAppeal(ctx context.Context, t proofAppealTask) error {
	// Verification owns rejected documents. An independent Admin review of
	// the challenge never rewrites Verification's decision.
	path, kind, ref := "/internal/v1/cases", "HIGH_RISK", "proof-review:"+t.ID.String()
	body := map[string]any{"kind": kind, "source_reference": ref, "title": "Review a challenged verification rejection", "summary": t.Grounds, "attributes": map[string]any{"digest": t.Digest, "proof_id": t.Proof, "case_id": t.Case}}
	if t.Parent != nil {
		kind, ref = "APPEAL", "appeal:"+t.Parent.String()
		path += "/" + t.Parent.String() + "/appeals"
		body = map[string]any{"appellant_reference": "provider-category:" + t.Case.String(), "grounds": t.Grounds, "digest": t.Digest}
	}
	if t.Admin == nil {
		if e := s.admin.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: body, IdempotencyKey: ref}, nil); e != nil {
			return httpx.ToAppError(e)
		}
	}
	var out struct{ Data feedbackDecision }
	if e := s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {kind}, "reference": {ref}}}, &out); e != nil {
		return httpx.ToAppError(e)
	}
	d := out.Data
	if d.ID.ValidateV7() != nil || d.Source != string(platform.ArtisanService) || d.Kind != kind || d.Reference != ref || d.Version < 1 || d.Attributes.Digest != t.Digest || t.Admin != nil && *t.Admin != d.ID || (t.Parent == nil) != (d.Parent == nil) || t.Parent != nil && *t.Parent != *d.Parent {
		return proofChanged()
	}
	if d.State == "OPEN" || d.State == "IN_REVIEW" || d.State == "PROPOSED" {
		_, e := s.rt.Pool.Exec(ctx, `UPDATE provider_proof_appeals SET admin_case=$2,admin_version=$3,next_attempt=now()+interval '10 seconds' WHERE id=$1 AND outcome IS NULL AND admin_version<=$3 AND (admin_case IS NULL OR admin_case=$2)`, t.ID, d.ID, d.Version)
		return e
	}
	if d.State != "DECIDED" || d.Maker == nil || d.Checker == nil || *d.Maker == *d.Checker || d.Maker.ValidateV7() != nil || d.Checker.ValidateV7() != nil {
		return proofChanged()
	}
	decision := d.Outcome
	if kind == "HIGH_RISK" {
		decision = map[string]string{"CLEARED": "OVERTURNED", "RESTRICT": "UPHELD"}[decision]
	}
	if decision != "UPHELD" && decision != "OVERTURNED" {
		return proofChanged()
	}
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, `UPDATE provider_proof_appeals SET admin_case=$2,admin_version=$3,outcome=$4,reviewer=$5,supervisor=$6,decided_at=now(),grounds=NULL
   WHERE id=$1 AND outcome IS NULL AND (admin_case IS NULL OR admin_case=$2) AND admin_version<$3`, t.ID, d.ID, d.Version, decision, d.Maker, d.Checker)
		if e != nil || tag.RowsAffected() == 0 {
			return e
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "provider.proof.appeal_decided", TargetType: "proof_appeal", TargetID: t.ID, Changes: map[string]any{"outcome": decision}}})
	})
}
