package customer

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Only purpose-bound uploads can be shared with Provider. In particular a
// generic account attachment or a pickup receipt can never be repurposed.
func (s *svc) startTriageUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var in struct {
		Filename string `json:"filename"`
		MIME     string `json:"mime_type"`
		Size     int64  `json:"size_bytes"`
		Checksum string `json:"checksum_sha256"`
	}
	if e := httpx.DecodeJSON(w, r, &in, 4096); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	kind := "IMAGE"
	if in.MIME == "video/mp4" {
		kind = "VIDEO"
	}
	if key == "" || len(key) > 128 || kind == "IMAGE" && !strings.HasPrefix(in.MIME, "image/") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Use an idempotency key and a photograph or MP4 video."))
		return
	}
	if s.rt.Media == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Media unavailable."))
		return
	}
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	var env struct{ Data json.RawMessage }
	e := s.rt.Media.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/media/uploads", IdempotencyKey: "triage:" + security.SHA256Hex([]byte(actor.String()+":"+key)), Body: map[string]any{
		"owner":       map[string]any{"owner_domain": platform.DomainMarketplace, "owner_type": domainkit.TriageOwner, "owner_id": actor},
		"media_class": kind, "access_classification": "DOMAIN_RESTRICTED", "filename": in.Filename, "mime_type": in.MIME, "size_bytes": in.Size, "checksum_sha256": in.Checksum,
	}}, &env)
	if e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	var out struct {
		Media domainkit.MediaRef `json:"media"`
	}
	if json.Unmarshal(env.Data, &out) != nil || out.Media.ID.ValidateV7() != nil || out.Media.Class != kind || !domainkit.IsTriageFile(out.Media, out.Media.ID, actor) {
		domainkit.Fail(w, r, apperrors.Unavailable("Invalid request upload reference."))
		return
	}
	domainkit.Data(w, http.StatusCreated, env.Data)
}

func (s *svc) triageUpload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	actor := domainkit.ActorID(ctx)
	m, e := s.rt.MediaMetadata(ctx, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if !domainkit.IsTriageFile(m, id, actor) {
		domainkit.Fail(w, r, apperrors.NotFound("FILE_NOT_FOUND", "Request attachment not found."))
		return
	}
	if r.Method == "POST" {
		var out struct{ Data domainkit.MediaRef }
		e = s.rt.Media.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/media/" + id.String() + "/complete", IdempotencyKey: "triage-complete:" + id.String()}, &out)
		if e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		if !domainkit.IsTriageFile(out.Data, id, actor) {
			domainkit.Fail(w, r, apperrors.Unavailable("Unexpected attachment reference."))
			return
		}
		m = out.Data
	}
	domainkit.Data(w, 200, map[string]any{"media_id": id, "status": m.Status, "scan_status": m.ScanStatus})
}

func (s *svc) shareJobTriage(ctx context.Context, buyer ids.ID, t *domainkit.JobTriage) error {
	if t == nil {
		return nil
	}
	for _, id := range t.Files {
		m, e := s.rt.MediaMetadata(ctx, id)
		if e != nil {
			return e
		}
		if !domainkit.IsTriageFile(m, id, buyer) || m.Status != "READY" || m.ScanStatus != "CLEAN" {
			return apperrors.Unprocessable("INVALID_TRIAGE_MEDIA", "Choose a scanned private request attachment.")
		}
	}
	for _, id := range t.Files {
		if err := s.rt.ShareMediaWith(ctx, id, platform.ArtisanService); err != nil {
			return err
		}
	}
	return nil
}
