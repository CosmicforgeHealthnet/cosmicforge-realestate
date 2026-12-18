package usecases

import (
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strings"
)

func (s *svc) startProductUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filename string  `json:"filename"`
		MIME     string  `json:"mime_type"`
		Bytes    int64   `json:"size_bytes"`
		Digest   string  `json:"checksum_sha256"`
		Purpose  string  `json:"purpose"`
		Booking  *ids.ID `json:"booking_id,omitempty"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var kind string
	var owner, creator ids.ID
	var fieldActor *ids.ID
	ctx := r.Context()
	role := vendorRole
	if strings.Contains(chi.RouteContext(ctx).RoutePattern(), "/service-uploads") {
		role = Role
	}
	var eligible bool
	err = s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM provider_role_grants WHERE workspace_id=$1 AND role=$2 AND state IN ('EVIDENCE_REQUIRED','UNDER_REVIEW','ACTIVE','PAUSED'))`, workspace, role).Scan(&eligible)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !eligible {
		domainkit.Fail(w, r, apperrors.PermissionDenied("Submit the corresponding role application first."))
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Supply an idempotency key."))
		return
	}
	class, doc := "IMAGE", ""
	if (role == Role) != strings.HasPrefix(in.Purpose, "SERVICE_") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a file for the selected role."))
		return
	}
	visit := in.Purpose == "SERVICE_DURING" || in.Purpose == "SERVICE_BEFORE" || in.Purpose == "SERVICE_AFTER" || in.Purpose == "SERVICE_CHANGE"
	if visit != (in.Booking != nil) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a booking for visit evidence only."))
		return
	}
	creator = domainkit.ActorID(ctx)
	if !visit {
		kind, owner, err = s.verificationUploadOwner(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	switch in.Purpose {
	case "SERVICE_BEFORE", "SERVICE_AFTER", "SERVICE_CHANGE", "SERVICE_DURING":
		err = s.rt.Pool.QueryRow(ctx, "SELECT t.worker_id,w.legal_type"+strings.Replace(visitScope, " WHERE b.id=", " JOIN provider_workspaces w ON w.id=s.workspace_id WHERE b.id=", 1)+currentLead+`=$2 AND s.workspace_id=$3 AND
 (($4='SERVICE_BEFORE' AND b.visit_state IN ('CHECKED_IN','REWORK')) OR ($4 IN ('SERVICE_AFTER','SERVICE_DURING') AND b.visit_state='WORKING') OR ($4='SERVICE_CHANGE' AND b.visit_state='PAUSED'))`, *in.Booking, domainkit.ActorID(ctx), workspace, in.Purpose).Scan(&creator, &kind)
		if errors.Is(err, pgx.ErrNoRows) {
			domainkit.Fail(w, r, missingBooking())
			return
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		owner = workspace
		if kind == "INDIVIDUAL" {
			kind = "USER"
			owner = creator
		}
		if actor := domainkit.ActorID(ctx); creator != actor {
			fieldActor = &actor
		}
	case "SERVICE_QUALIFICATION", "SERVICE_INSURANCE", "SERVICE_SAFETY":
		class, doc = "DOCUMENT", in.Purpose
	case "IMAGE", "PROFILE_IMAGE", "SERVICE_PROFILE_IMAGE":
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
	tag, err := s.rt.Pool.Exec(ctx, `INSERT INTO vendor_product_uploads AS u(media_id,workspace_id,created_by,purpose,booking_id,field_actor) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(media_id) DO UPDATE SET media_id=excluded.media_id WHERE u.workspace_id=excluded.workspace_id AND u.purpose=excluded.purpose AND u.created_by=excluded.created_by AND u.booking_id IS NOT DISTINCT FROM excluded.booking_id AND u.field_actor IS NOT DISTINCT FROM excluded.field_actor`, data.Media.ID, workspace, creator, in.Purpose, in.Booking, fieldActor)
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
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var kind string
	var owner ids.ID
	id, err := ids.ParseV7(chi.URLParam(r, "media_id"))
	if err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a valid Media ID."))
		return
	}
	ctx := r.Context()
	missing := apperrors.NotFound("PRODUCT_FILE_NOT_FOUND", "Product file not found.")
	err = s.rt.Pool.QueryRow(ctx, `SELECT w.legal_type,w.created_by FROM vendor_product_uploads u JOIN provider_workspaces w ON w.id=u.workspace_id
 WHERE u.media_id=$1 AND u.workspace_id=$2 AND coalesce(u.field_actor,u.created_by)=$3 AND starts_with(u.purpose,'SERVICE_')=$4
 AND (u.booking_id IS NULL OR EXISTS(SELECT FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE b.id=u.booking_id AND b.state='CONFIRMED' AND `+currentLead+`=$3))`, id, workspace, domainkit.ActorID(ctx), strings.Contains(chi.RouteContext(ctx).RoutePattern(), "/service-uploads")).Scan(&kind, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		domainkit.Fail(w, r, missing)
		return
	}
	if kind == "BUSINESS" {
		owner = workspace
	} else {
		kind = "USER"
	}
	if err != nil {
		domainkit.Fail(w, r, err)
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
