package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) privacyExport(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out json.RawMessage
	e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return e
		}
		actor := domainkit.ActorID(ctx)
		e := tx.QueryRow(ctx, `SELECT jsonb_build_object('display_name',a.display_name,'email',a.email,'created_at',a.created_at,
   'optional_consent',coalesce(x.consent,false),'restricted',coalesce(x.restricted,false),'accessible_format',coalesce(x.accessible_format,'STANDARD'),
   'workspaces',(SELECT coalesce(jsonb_agg(z.record),'[]'::jsonb) FROM (SELECT jsonb_build_object('workspace_id',w.id,'legal_type',w.legal_type,'closed_at',w.closed_at) record
     FROM provider_workspaces w WHERE w.created_by=a.id ORDER BY w.id DESC LIMIT 50)z),
   'policies',(SELECT coalesce(jsonb_agg(z.record),'[]'::jsonb) FROM (SELECT jsonb_build_object('id',p.id,'kind',p.kind,'starts_at',p.starts_at,'ends_at',p.ends_at)
     record FROM provider_cover_versions p WHERE p.subject_type='USER' AND p.subject_id=a.id ORDER BY p.id DESC LIMIT 50)z))
   FROM provider_privacy_requests r JOIN domain_accounts a ON a.id=r.owner_id LEFT JOIN provider_privacy_preferences x ON x.account_id=a.id
   WHERE r.id=$1 AND r.owner_id=$2 AND r.action IN ('ACCESS','EXPORT') AND r.state='COMPLETED' AND r.outcome='APPROVED' AND r.valid_until>clock_timestamp() FOR SHARE OF r`, id, actor).Scan(&out)
		if errors.Is(e, pgx.ErrNoRows) {
			return privacyMissing()
		}
		if e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "privacy.export_read", TargetType: "privacy_request", TargetID: id}})
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, out)
}

// Never persist signed URLs in an idempotency record, export or audit event.
func (s *svc) privacyDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	policy, err := ids.ParseV7(r.URL.Query().Get("policy_id"))
	if err != nil {
		domainkit.Fail(w, r, privacyMissing())
		return
	}
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	var media ids.ID
	var until time.Time
	err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return e
		}
		e := tx.QueryRow(ctx, `SELECT p.evidence,r.valid_until FROM provider_privacy_requests r JOIN provider_cover_versions p ON p.subject_id=r.owner_id AND p.subject_type='USER'
  WHERE r.id=$1 AND r.owner_id=$2 AND r.action='EXPORT' AND r.state='COMPLETED' AND r.outcome='APPROVED' AND r.valid_until>clock_timestamp() AND p.id=$3`, id, actor, policy).Scan(&media, &until)
		if errors.Is(e, pgx.ErrNoRows) {
			return privacyMissing()
		}
		if e != nil {
			return e
		}
		return s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "privacy.document_requested", TargetType: "privacy_request", TargetID: id}})
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	f, err := s.rt.MediaMetadata(ctx, media)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if f.ID != media || f.OwnerID != actor || f.OwnerType != "USER" || f.OwnerDomain != "artisan" || f.Class != "VERIFICATION_DOCUMENT" || f.Classification != "DOMAIN_RESTRICTED" || f.Status != "READY" || f.ScanStatus != "CLEAN" {
		domainkit.Fail(w, r, privacyMissing())
		return
	}
	var env struct {
		Data struct {
			ID     ids.ID    `json:"media_id"`
			URL    string    `json:"url"`
			Method string    `json:"method"`
			End    time.Time `json:"expires_at"`
		}
	}
	err = s.rt.Media.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/media/" + media.String() + "/download-url", Body: map[string]string{"purpose": "Provider personal data export"}}, &env)
	if err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	link, e := url.Parse(env.Data.URL)
	if e != nil || link.Scheme != "https" || link.Host == "" || link.User != nil || env.Data.End.After(until) || env.Data.Method != "GET" || env.Data.ID != media || !env.Data.End.After(s.rt.Now()) || env.Data.End.After(s.rt.Now().Add(15*time.Minute)) {
		domainkit.Fail(w, r, apperrors.Unavailable("Media download is unavailable."))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	var active bool
	if err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_privacy_requests WHERE id=$1 AND owner_id=$2 AND action='EXPORT'
 AND state='COMPLETED' AND outcome='APPROVED' AND valid_until>= $3 AND valid_until>clock_timestamp())`, id, actor, env.Data.End).Scan(&active); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !active {
		domainkit.Fail(w, r, privacyMissing())
		return
	}
	domainkit.Data(w, 200, env.Data)
}
