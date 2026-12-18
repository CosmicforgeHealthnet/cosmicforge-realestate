package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func coverKinds(role string) []string {
	kinds := []string{"PUBLIC_LIABILITY", "VEHICLE", "EQUIPMENT"}
	if role == Role {
		return append(kinds, "EMPLOYEE", "JOB", "WORKMANSHIP")
	}
	return append(kinds, "GOODS_IN_TRANSIT", "PRODUCT")
}

type coverTerms struct {
	Workspace  ids.ID    `json:"workspace_id"`
	Role       string    `json:"role"`
	Category   string    `json:"category_key"`
	Member     *ids.ID   `json:"membership_id,omitempty"`
	Kind       string    `json:"cover_kind"`
	Issuer     string    `json:"issuer"`
	Policy     string    `json:"policy_number"`
	Limit      int64     `json:"limit_minor"`
	Currency   string    `json:"currency"`
	Exclusions string    `json:"exclusions"`
	Start      time.Time `json:"starts_at"`
	End        time.Time `json:"ends_at"`
	Evidence   ids.ID    `json:"media_id"`
}

type coverProof struct {
	ID, Check, Subject ids.ID
	SubjectType, Ref   string
	End                time.Time
}

func coverRequired() error {
	return apperrors.Conflict("COVERAGE_REQUIRED", "This activity requires current verified insurance for the named subject, role and category.")
}

func (s *svc) readCover(ctx context.Context, p coverProof) (string, *time.Time, error) {
	return s.readCoverAt(ctx, p, s.rt.Now())
}

func (s *svc) readCoverAt(ctx context.Context, p coverProof, at time.Time) (string, *time.Time, error) {
	if !at.Before(p.End) {
		return "EXPIRED", nil, nil
	}
	if s.verify == nil {
		return "", nil, apperrors.Unavailable("Verification is unavailable.")
	}
	var env struct{ Data verificationView }
	if err := s.verify.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/verifications/" + p.Check.String()}, &env); err != nil {
		return "", nil, httpx.ToAppError(err)
	}
	v := env.Data
	if !p.matches(v) || p.Check != v.ID {
		return "", nil, coverRequired()
	}
	if v.Status != "VERIFIED" {
		return v.Status, nil, nil
	}
	if v.ExpiresAt == nil {
		return "", nil, coverRequired()
	}
	if p.End.Before(*v.ExpiresAt) {
		v.ExpiresAt = &p.End
	}
	if !at.Before(*v.ExpiresAt) {
		return "EXPIRED", v.ExpiresAt, nil
	}
	return v.Status, v.ExpiresAt, nil
}

func (p coverProof) matches(v verificationView) bool {
	return v.ID.ValidateV7() == nil && v.Subject.Domain == "artisan" && v.Subject.Type == p.SubjectType && v.Subject.ID == p.Subject && v.Reference == p.Ref && v.Type == "INSURANCE_COVER"
}

func (s *svc) registerCover(w http.ResponseWriter, r *http.Request) {
	var in coverTerms
	var category ids.ID
	var status string
	var until *time.Time
	actor := domainkit.ActorID(r.Context())
	proof := coverProof{ID: ids.New()}
	subject := func(ctx context.Context, db querier) (ids.ID, string, ids.ID, error) {
		var c, who ids.ID
		var kind string
		sql := `SELECT c.category_case_id,CASE WHEN w.legal_type='BUSINESS' THEN 'BUSINESS' ELSE 'USER' END,CASE WHEN w.legal_type='BUSINESS' THEN w.id ELSE w.created_by END
  FROM provider_category_grants c JOIN provider_role_grants g ON g.id=c.role_id AND g.state='ACTIVE'
  JOIN provider_workspaces w ON w.id=g.workspace_id AND w.created_by=$1
  WHERE c.state='ACTIVE' AND g.workspace_id=$2 AND g.role=$3 AND c.category_key=$4 FOR SHARE OF c,g,w`
		params := []any{actor, in.Workspace, in.Role, in.Category}
		if in.Member != nil {
			sql = `SELECT c.category_case_id,'USER',g.account_id ` + workerFrom + ` WHERE g.account_id=$1 AND g.workspace_id=$2 AND r.role=$3 AND q.category_key=$4 AND g.id=$5 FOR SHARE OF g,c,r`
			params = append(params, *in.Member)
		}
		err := db.QueryRow(ctx, sql, params...).Scan(&c, &kind, &who)
		if errors.Is(err, pgx.ErrNoRows) {
			err = feedbackMissing()
		}
		return c, kind, who, err
	}
	pre := func(ctx context.Context) error {
		if !slices.Contains(coverKinds(in.Role), in.Kind) || (in.Member != nil) != (in.Kind == "EMPLOYEE") || !jobText(in.Issuer) || len(in.Issuer) > 160 || !jobText(in.Policy) || len(in.Policy) > 120 || !jobText(in.Exclusions) || in.Limit <= 0 || in.Currency != "NGN" || in.Start.IsZero() || !in.Start.Before(in.End) || !s.rt.Now().Before(in.End) || in.Evidence.ValidateV7() != nil {
			return apperrors.InvalidRequest("Choose a supported policy, legal subject, limit, terms, evidence and coverage dates.")
		}
		var err error
		category, proof.SubjectType, proof.Subject, err = subject(ctx, s.rt.Pool)
		if err != nil {
			return err
		}
		asset, err := s.rt.MediaMetadata(ctx, in.Evidence)
		if err != nil {
			return err
		}
		if asset.ID != in.Evidence || asset.OwnerDomain != "artisan" || asset.OwnerType != proof.SubjectType || asset.OwnerID != proof.Subject || asset.Class != "VERIFICATION_DOCUMENT" || asset.Status != "READY" || asset.ScanStatus != "CLEAN" || asset.Classification != "DOMAIN_RESTRICTED" {
			return apperrors.PermissionDenied("Use private, scanned verification evidence belonging to the named policyholder.")
		}
		if s.verify == nil {
			return apperrors.Unavailable("Verification is unavailable.")
		}
		proof.End = in.End
		raw, _ := json.Marshal([]any{category, proof.SubjectType, proof.Subject, in})
		proof.Ref = "insurance:" + in.Kind + "_" + strings.ToUpper(security.SHA256Hex(raw)[:40])
		meta := map[string]string{"workspace_id": in.Workspace.String(), "provider_role": in.Role, "category_key": in.Category, "cover_kind": in.Kind, "policy_digest": security.SHA256Hex(raw),
			"issuer": in.Issuer, "policy_number": in.Policy, "limit_minor": strconv.FormatInt(in.Limit, 10), "currency": in.Currency,
			"starts_at": in.Start.UTC().Format(time.RFC3339Nano), "ends_at": in.End.UTC().Format(time.RFC3339Nano),
			"exclusions_digest": security.SHA256Hex([]byte(in.Exclusions))}
		if in.Member != nil {
			meta["membership_id"] = in.Member.String()
		}
		body := map[string]any{"verification_type": "INSURANCE_COVER", "caller_reference": proof.Ref, "subject": map[string]any{"subject_type": proof.SubjectType, "subject_domain": "artisan", "subject_id": proof.Subject}, "provider_metadata": meta}
		var env struct{ Data verificationView }
		if err = s.verify.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/verifications", Body: body, IdempotencyKey: proof.Ref}, &env); err != nil {
			return httpx.ToAppError(err)
		}
		if !proof.matches(env.Data) {
			return coverRequired()
		}
		proof.Check = env.Data.ID
		for _, step := range []struct {
			name string
			body any
		}{{"evidence", map[string]any{"media_id": in.Evidence, "evidence_type": "INSURANCE_POLICY"}}, {"submit", nil}, {"process", nil}} {
			if err = s.verify.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/verifications/" + proof.Check.String() + "/" + step.name, Body: step.body, IdempotencyKey: proof.Ref + ":" + step.name}, nil); err != nil {
				return httpx.ToAppError(err)
			}
		}
		status, until, err = s.readCover(ctx, proof)
		return err
	}
	s.rt.CommandWithPre(w, r, "insurance.register", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		c, kind, who, err := subject(ctx, tx)
		if err != nil {
			return domainkit.Change{}, err
		}
		if c != category || kind != proof.SubjectType || who != proof.Subject {
			return domainkit.Change{}, coverRequired()
		}
		tag, err := tx.Exec(ctx, `INSERT INTO provider_cover_versions(id,workspace_id,role,category_case_id,membership_id,subject_type,subject_id,created_by,kind,starts_at,ends_at,terms,evidence,reference,verification_id)
  VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) ON CONFLICT DO NOTHING`, proof.ID, in.Workspace, in.Role, c, in.Member, kind, who, actor, in.Kind, in.Start, in.End, in, in.Evidence, proof.Ref, proof.Check)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, coverRequired()
		}
		_, err = tx.Exec(ctx, "INSERT INTO provider_cover_checks(policy_id,status,valid_until) VALUES($1,$2,$3)", proof.ID, status, until)
		if err != nil {
			return domainkit.Change{}, err
		}
		if err = s.coverEvent(ctx, tx, proof.ID, status); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: 202, Body: map[string]any{"id": proof.ID, "status": status, "valid_until": until}, Audit: &audit.Event{Action: "insurance.submitted", TargetType: "policy", TargetID: proof.ID}}, nil
	})
}

func (s *svc) coverEvent(ctx context.Context, tx pgx.Tx, id ids.ID, status string) error {
	return s.emit(ctx, tx, "artisan.insurance.changed.v1", "policy", id, map[string]any{"id": id, "status": status})
}

func (s *svc) ownCover(w http.ResponseWriter, r *http.Request) {
	s.privatePage(w, r, `SELECT p.id,jsonb_build_object('id',p.id,'terms',p.terms,'checked_at',c.checked_at,'valid_until',c.valid_until,'version',c.version,
 'status',CASE WHEN p.ends_at<=now() OR c.valid_until<=now() THEN 'EXPIRED' WHEN c.status='VERIFIED' AND p.starts_at>now() THEN 'FUTURE' ELSE c.status END)
 FROM provider_cover_versions p JOIN provider_cover_checks c ON c.policy_id=p.id
 WHERE p.created_by=$1 AND ($2::uuid IS NULL OR p.id<$2) ORDER BY p.id DESC LIMIT 51`)
}
