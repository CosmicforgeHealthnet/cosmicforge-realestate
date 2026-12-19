package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

type workerCheck struct {
	ID, Member, Worker, Workspace, IdentityMedia, TradeMedia, Identity, Trade ids.ID
	Category, Name                                                            string
}

func workerChanged() error {
	return apperrors.Conflict("WORKER_UNAVAILABLE", "Check staff access, verified credentials, category, coverage and shift availability.")
}

const workerFrom = ` FROM artisan_worker_checks q
 JOIN provider_staff g ON g.id=q.membership_id AND g.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(g.permissions)
 JOIN domain_accounts a ON a.id=g.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN provider_role_grants r ON r.workspace_id=g.workspace_id AND r.role='ARTISAN' AND r.state='ACTIVE'
 JOIN provider_category_grants c ON c.role_id=r.id AND c.category_key=q.category_key AND c.state='ACTIVE'
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id AND v.state='APPROVED' AND v.expires_at>clock_timestamp()
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.precedence>=3
 AND ((sig.source_kind='verification' AND sig.source_id IN (q.identity_case,q.trade_case))
 OR (sig.source_kind='media' AND sig.source_id IN (q.identity_media,q.trade_media)))) `
const workerCols = `q.id,g.id,g.account_id,g.workspace_id,q.identity_media,q.trade_media,q.identity_case,q.trade_case,q.category_key,q.worker_name`

func readWorker(row pgx.Row) (workerCheck, error) {
	var q workerCheck
	err := row.Scan(&q.ID, &q.Member, &q.Worker, &q.Workspace, &q.IdentityMedia, &q.TradeMedia, &q.Identity, &q.Trade, &q.Category, &q.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return q, workerChanged()
	}
	return q, err
}

// Bind each signed readback to this membership, person, category, name and document.
// Compute the reference before any remote write so retries after a crash converge.
func (q workerCheck) reference(kind string, media ids.ID) string {
	raw, _ := json.Marshal([]any{kind, q.Member, q.Worker, q.Category, q.Name, media})
	return "worker:" + security.SHA256Hex(raw)
}
func (s *svc) workerCase(ctx context.Context, q workerCheck, kind string, media, check ids.ID, create bool) (verificationView, error) {
	var env struct{ Data verificationView }
	if s.verify == nil {
		return env.Data, apperrors.Unavailable("Worker verification is unavailable.")
	}
	ref := q.reference(kind, media)
	valid := func(v verificationView) bool {
		return v.ID.ValidateV7() == nil && v.Type == kind && v.Subject.ID == q.Worker && v.Subject.Domain == "artisan" && v.Subject.Type == "USER" && v.Reference == ref
	}
	if create {
		body := map[string]any{"verification_type": kind, "caller_reference": ref, "subject": map[string]any{"subject_type": "USER", "subject_domain": "artisan", "subject_id": q.Worker}, "provider_metadata": map[string]string{"legal_name": q.Name, "category_key": q.Category, "workspace_id": q.Workspace.String()}}
		if err := s.verify.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/verifications", Body: body, IdempotencyKey: ref}, &env); err != nil {
			return env.Data, httpx.ToAppError(err)
		}
		if !valid(env.Data) {
			return env.Data, workerChanged()
		}
		check = env.Data.ID
		evidence := "IDENTITY_DOCUMENT"
		if kind == "PROFESSIONAL_CREDENTIAL" {
			evidence = "PROFESSIONAL_LICENSE"
		}
		for _, step := range []struct {
			path string
			body any
		}{{"/evidence", map[string]any{"media_id": media, "evidence_type": evidence}}, {"/submit", nil}, {"/process", nil}} {
			if err := s.verify.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/verifications/" + check.String() + step.path, Body: step.body, IdempotencyKey: ref + ":" + strings.TrimPrefix(step.path, "/")}, nil); err != nil {
				return env.Data, httpx.ToAppError(err)
			}
		}
	}
	env.Data = verificationView{}
	if err := s.verify.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/verifications/" + check.String()}, &env); err != nil {
		return env.Data, httpx.ToAppError(err)
	}
	if !valid(env.Data) || env.Data.ID != check {
		return env.Data, workerChanged()
	}
	return env.Data, nil
}

func (s *svc) verifyWorker(ctx context.Context, q workerCheck, until time.Time) (time.Time, error) {
	valid := until
	for _, c := range []struct {
		kind         string
		media, check ids.ID
	}{{"IDENTITY", q.IdentityMedia, q.Identity}, {"PROFESSIONAL_CREDENTIAL", q.TradeMedia, q.Trade}} {
		v, err := s.workerCase(ctx, q, c.kind, c.media, c.check, false)
		if err != nil {
			return time.Time{}, err
		}
		if v.Status != "VERIFIED" || v.ExpiresAt == nil || !v.ExpiresAt.After(until) || !v.ExpiresAt.After(s.rt.Now()) {
			return time.Time{}, workerChanged()
		}
		if valid.Equal(until) || v.ExpiresAt.Before(valid) {
			valid = *v.ExpiresAt
		}
	}
	return valid, nil
}

func (s *svc) qualifyWorker(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Name     string `json:"worker_name"`
		Category string `json:"category_key"`
		Identity ids.ID `json:"identity_media_id"`
		Trade    ids.ID `json:"credential_media_id"`
	}
	var q workerCheck
	var identity, trade verificationView
	member := func(ctx context.Context, db querier) error {
		err := db.QueryRow(ctx, `SELECT g.workspace_id FROM provider_staff g JOIN provider_role_grants r ON r.workspace_id=g.workspace_id AND r.role='ARTISAN' AND r.state='ACTIVE'
 JOIN provider_category_grants c ON c.role_id=r.id AND c.category_key=$3 AND c.state='ACTIVE'
 JOIN provider_eligibility_reviews v ON v.category_case_id=c.category_case_id AND v.state='APPROVED' AND v.expires_at>clock_timestamp()
 WHERE g.id=$1 AND g.account_id=$2 AND g.state='ACTIVE' AND 'ARTISAN_FIELD'=ANY(g.permissions) FOR SHARE OF g,r,c,v`, id, q.Worker, q.Category).Scan(&q.Workspace)
		if errors.Is(err, pgx.ErrNoRows) {
			return missingStaff()
		}
		return err
	}
	pre := func(ctx context.Context) error {
		q = workerCheck{ID: ids.New(), Member: id, Worker: domainkit.ActorID(ctx), Name: strings.TrimSpace(input.Name), Category: input.Category, IdentityMedia: input.Identity, TradeMedia: input.Trade}
		if len(q.Name) < 2 || len(q.Name) > 120 || strings.ContainsAny(q.Name, "\r\n\t") {
			return apperrors.InvalidRequest("Supply the worker name as shown on the identity document.")
		}
		if err := member(ctx, s.rt.Pool); err != nil {
			return err
		}
		if err := s.verifyWorkspaceEvidence(ctx, workspaceVerification{openedBy: q.Worker, evidence: []ids.ID{q.IdentityMedia, q.TradeMedia}}); err != nil {
			return err
		}
		var e error
		identity, e = s.workerCase(ctx, q, "IDENTITY", q.IdentityMedia, ids.Nil, true)
		if e != nil {
			return e
		}
		trade, e = s.workerCase(ctx, q, "PROFESSIONAL_CREDENTIAL", q.TradeMedia, ids.Nil, true)
		return e
	}
	s.rt.CommandWithPre(w, r, "worker.qualify", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := member(ctx, tx); err != nil {
			return domainkit.Change{}, err
		}
		var ref ids.ID
		err := tx.QueryRow(ctx, `INSERT INTO artisan_worker_checks(id,membership_id,category_key,worker_name,identity_media,trade_media,identity_case,trade_case)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING RETURNING id`, q.ID, id, q.Category, q.Name, q.IdentityMedia, q.TradeMedia, identity.ID, trade.ID).Scan(&ref)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, "SELECT id FROM artisan_worker_checks WHERE membership_id=$1 AND category_key=$2 AND identity_case=$3 AND trade_case=$4", id, q.Category, identity.ID, trade.ID).Scan(&ref)
			if errors.Is(err, pgx.ErrNoRows) {
				return domainkit.Change{}, workerChanged()
			}
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: 202, Body: map[string]any{"id": ref, "identity_status": identity.Status, "credential_status": trade.Status}, Audit: &audit.Event{Action: "worker.qualification_submitted", TargetType: "worker_check", TargetID: ref}}, nil
	})
}

func (s *svc) offerShift(w http.ResponseWriter, r *http.Request) {
	member, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Qualification ids.ID    `json:"qualification_id"`
		Region        string    `json:"region"`
		Start         time.Time `json:"starts_at"`
		End           time.Time `json:"ends_at"`
	}
	var q workerCheck
	var until time.Time
	const query = "SELECT " + workerCols + workerFrom + " WHERE q.id=$1 AND g.id=$2 AND a.id=$3 AND v.expires_at>$4"
	pre := func(ctx context.Context) error {
		if !regionRE.MatchString(in.Region) || !in.Start.Before(in.End) || !in.End.After(s.rt.Now()) || in.End.Sub(in.Start) > 24*time.Hour {
			return workerChanged()
		}
		var e error
		q, e = readWorker(s.rt.Pool.QueryRow(ctx, query, in.Qualification, member, domainkit.ActorID(ctx), in.End))
		if e != nil {
			return e
		}
		until, e = s.verifyWorker(ctx, q, in.End)
		return e
	}
	s.rt.CommandWithPre(w, r, "worker.shift", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if _, err := tx.Exec(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", q.Worker); err != nil {
			return domainkit.Change{}, err
		}
		locked, err := readWorker(tx.QueryRow(ctx, query+" FOR SHARE OF g,r,c,v", in.Qualification, member, q.Worker, in.End))
		if err != nil {
			return domainkit.Change{}, err
		}
		if q != locked {
			return domainkit.Change{}, workerChanged()
		}
		id := ids.New()
		tag, err := tx.Exec(ctx, `INSERT INTO artisan_worker_shifts(id,qualification_id,region,starts_at,ends_at,eligible_until)
 SELECT $1,$2,$3,$4,$5,$6 WHERE $5::timestamptz>clock_timestamp() AND NOT EXISTS(
 SELECT FROM artisan_worker_shifts sh JOIN artisan_worker_checks wc ON wc.id=sh.qualification_id JOIN provider_staff g ON g.id=wc.membership_id
 WHERE g.account_id=$7 AND g.state='ACTIVE' AND sh.withdrawn_at IS NULL AND sh.starts_at<$5 AND sh.ends_at>$4)
 AND NOT EXISTS(SELECT FROM artisan_worker_leave WHERE worker_id=$7 AND cancelled_at IS NULL AND starts_at<$5 AND ends_at>$4)
 AND NOT EXISTS(SELECT FROM artisan_service_slots WHERE worker_id=$7 AND closed_at IS NULL AND starts_at<$5 AND ends_at>$4)`, id, q.ID, in.Region, in.Start, in.End, until, q.Worker)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, slotChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "starts_at": in.Start, "ends_at": in.End}, Audit: &audit.Event{Action: "worker.shift_offered", TargetType: "worker_shift", TargetID: id}}, nil
	})
}
