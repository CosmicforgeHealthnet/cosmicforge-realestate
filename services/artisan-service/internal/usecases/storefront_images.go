package usecases

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// These references are private to the editor and moderation case.
// Directory clients can request only an approved revision and position.
type profileDetails struct {
	domainkit.StorefrontDetails
	Logo    *ids.ID  `json:"logo_media_id,omitempty"`
	Gallery []ids.ID `json:"gallery_media_ids,omitempty"`
}

func (d profileDetails) images() []ids.ID {
	if d.Logo == nil {
		return d.Gallery
	}
	return append([]ids.ID{*d.Logo}, d.Gallery...)
}

func (d profileDetails) check(ctx context.Context, db querier, workspace ids.ID, role string, actor ids.ID) error {
	if len(d.Gallery) > 12 {
		return apperrors.InvalidRequest("Choose at most twelve gallery photographs.")
	}
	purpose := "PROFILE_IMAGE"
	if role == Role {
		purpose = "SERVICE_PROFILE_IMAGE"
	}
	seen := map[ids.ID]bool{}
	for _, id := range d.images() {
		if id.ValidateV7() != nil || seen[id] {
			return apperrors.InvalidRequest("Use separate profile uploads for the logo and each gallery position.")
		}
		seen[id] = true
		var ok bool
		err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_product_uploads u WHERE u.media_id=$1 AND u.workspace_id=$2 AND u.purpose=$3 AND u.created_by=$4 AND u.booking_id IS NULL
  AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.source_id=u.media_id AND sig.precedence>=3))`, id, workspace, purpose, actor).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return profileConflict()
		}
	}
	return nil
}

func (s *svc) checkProfileMedia(ctx context.Context, workspace ids.ID, role string, d profileDetails) error {
	if len(d.images()) == 0 {
		return nil
	}
	actor := domainkit.ActorID(ctx)
	if err := d.check(ctx, s.rt.Pool, workspace, role, actor); err != nil {
		return err
	}
	legal, e := s.ownedWorkspaceLegalType(ctx, workspace)
	if e != nil {
		return e
	}
	owner, kind := actor, "USER"
	if legal == "BUSINESS" {
		owner, kind = workspace, "BUSINESS"
	}
	for _, id := range d.images() {
		ref, e := s.rt.MediaMetadata(ctx, id)
		if e != nil {
			return e
		}
		if ref.ID != id || ref.Class != "IMAGE" || ref.OwnerID != owner || ref.OwnerType != kind || ref.OwnerDomain != string(platform.DomainArtisan) || ref.Status != "READY" || ref.Classification != "DOMAIN_RESTRICTED" {
			return profileConflict()
		}
	}
	return nil
}

func (s *svc) profileImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	version, e1 := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	position, e2 := strconv.Atoi(r.URL.Query().Get("position"))
	if e1 != nil || e2 != nil || version < 1 || position < 0 || position > 12 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a profile version and image position."))
		return
	}
	var media ids.ID
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT upload.media_id`+profileListing+`
 JOIN vendor_product_uploads upload ON upload.workspace_id=f.workspace_id AND upload.created_by=w.created_by
 AND upload.purpose=CASE WHEN f.role='VENDOR' THEN 'PROFILE_IMAGE' ELSE 'SERVICE_PROFILE_IMAGE' END
 AND upload.media_id::text=CASE WHEN $3::integer=0 THEN v.attributes->>'logo_media_id' ELSE v.attributes->'gallery_media_ids'->>($3-1) END
 WHERE f.id=$1 AND f.version=$2 AND `+publishedProfile, id, version, position).Scan(&media)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PROFILE_IMAGE_NOT_FOUND", "No published image in this position.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	link, err := s.visitLink(r.Context(), media, "Approved storefront image "+id.String())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, link)
}

// A listing authorizes only the photograph at this position in the exact
// currently published revision. Product documents cannot be selected.
func (s *svc) productImage(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	version, e1 := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	position, e2 := strconv.Atoi(r.URL.Query().Get("position"))
	if e1 != nil || e2 != nil || version < 1 || position < 1 || position > 20 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a published product version and a photo position from 1 to 20."))
		return
	}
	var media ids.ID
	err = s.rt.Pool.QueryRow(r.Context(), `SELECT (v.payload->'media_ids'->>($3::integer-1))::uuid`+publicProductSource+`
 AND p.id=$1 AND p.version=$2 AND w.closed_at IS NULL
 AND EXISTS(SELECT FROM vendor_product_uploads upload WHERE upload.workspace_id=p.workspace_id
 AND upload.purpose='IMAGE' AND upload.media_id::text=v.payload->'media_ids'->>($3::integer-1))`, id, version, position).Scan(&media)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PHOTO_NOT_FOUND", "No published product photo at this position.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	link, err := s.visitLink(r.Context(), media, "Approved product image "+id.String())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, link)
}
