package usecases

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
	"net/http"
	"strings"
)

func (s *svc) startProductUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filename string `json:"filename"`
		MIME     string `json:"mime_type"`
		Bytes    int64  `json:"size_bytes"`
		Digest   string `json:"checksum_sha256"`
		Purpose  string `json:"purpose"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	kind, owner, err := s.verificationUploadOwner(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	workspace, _ := pathID(r)
	ctx := r.Context()
	var vendor bool
	err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider_role_grants WHERE workspace_id=$1 AND role='VENDOR' AND state IN ('EVIDENCE_REQUIRED','UNDER_REVIEW','ACTIVE','PAUSED'))`, workspace).Scan(&vendor)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !vendor {
		domainkit.Fail(w, r, apperrors.PermissionDenied("Submit a Vendor application first."))
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Supply an idempotency key."))
		return
	}
	class, doc := "IMAGE", ""
	switch in.Purpose {
	case "IMAGE":
	case "CERTIFICATION", "SAFETY":
		class, doc = "DOCUMENT", "PRODUCT_"+in.Purpose
	default:
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a product photograph, certificate or safety document."))
		return
	}
	if s.rt.Media == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Media is unavailable."))
		return
	}
	var response struct{ Data json.RawMessage }
	err = s.rt.Media.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/media/uploads", IdempotencyKey: "product-file:" + security.SHA256Hex([]byte(workspace.String()+":"+key)), Body: map[string]any{
		"owner":       map[string]any{"owner_domain": platform.DomainArtisan, "owner_type": kind, "owner_id": owner},
		"media_class": class, "document_type": doc, "access_classification": "DOMAIN_RESTRICTED", "filename": in.Filename, "mime_type": in.MIME, "size_bytes": in.Bytes, "checksum_sha256": in.Digest,
	}}, &response)
	if err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	var data struct {
		Media struct {
			ID ids.ID `json:"media_id"`
		}
	}
	if json.Unmarshal(response.Data, &data) != nil || data.Media.ID.ValidateV7() != nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Invalid upload reference."))
		return
	}
	tag, err := s.rt.Pool.Exec(ctx, `INSERT INTO vendor_product_uploads AS u(media_id,workspace_id,created_by,purpose) VALUES($1,$2,$3,$4)
 ON CONFLICT(media_id) DO UPDATE SET media_id=excluded.media_id WHERE u.workspace_id=excluded.workspace_id AND u.purpose=excluded.purpose AND u.created_by=excluded.created_by`, data.Media.ID, workspace, domainkit.ActorID(ctx), in.Purpose)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() != 1 {
		domainkit.Fail(w, r, apperrors.Conflict("MEDIA_CONFLICT", "This upload is already in use."))
		return
	}
	domainkit.Data(w, http.StatusCreated, response.Data)
}

func (s *svc) productUpload(w http.ResponseWriter, r *http.Request) {
	kind, owner, err := s.verificationUploadOwner(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	workspace, _ := pathID(r)
	id, err := ids.ParseV7(chi.URLParam(r, "media_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid Media ID."))
		return
	}
	ctx := r.Context()
	var valid bool
	err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM vendor_product_uploads WHERE media_id=$1 AND workspace_id=$2 AND created_by=$3)`, id, workspace, domainkit.ActorID(ctx)).Scan(&valid)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	missing := apperrors.NotFound("PRODUCT_FILE_NOT_FOUND", "Product file not found.")
	if !valid {
		domainkit.Fail(w, r, missing)
		return
	}
	ref, err := s.rt.MediaMetadata(ctx, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if ref.ID != id || ref.OwnerID != owner || ref.OwnerType != kind || ref.OwnerDomain != string(platform.DomainArtisan) || ref.Classification != "DOMAIN_RESTRICTED" || (ref.Class != "IMAGE" && ref.Class != "DOCUMENT") {
		domainkit.Fail(w, r, missing)
		return
	}
	if r.Method == "POST" {
		var result struct{ Data domainkit.MediaRef }
		if err = s.rt.Media.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/media/" + id.String() + "/complete", IdempotencyKey: "product-complete:" + id.String()}, &result); err != nil {
			domainkit.Fail(w, r, httpx.ToAppError(err))
			return
		}
		ref.Status = result.Data.Status
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"media_id": id, "status": ref.Status})
}
