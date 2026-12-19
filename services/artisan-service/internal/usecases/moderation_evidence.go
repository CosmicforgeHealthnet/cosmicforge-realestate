package usecases

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// A reviewer selects a purpose and position within an immutable product
// revision. No caller-supplied Media ID or storage address is accepted.
func (s *svc) moderationEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.ModerationRead
	if err = httpx.DecodeJSON(w, r, &input, 1024); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := requestcontext.WithActor(r.Context(), requestcontext.Actor{})
	denied := apperrors.NotFound("REVIEW_DOCUMENT_NOT_FOUND", "No document available for this review.")
	if !input.Valid() || input.Reviewer.ValidateV7() != nil {
		domainkit.Fail(w, r, denied)
		return
	}
	var scope publicationScope
	var media, subject ids.ID
	var ownerType string
	const source = ` FROM vendor_publication_reviews pr
 JOIN vendor_products p ON p.id=pr.product_id AND p.version=pr.version
 JOIN vendor_product_versions v ON v.product_id=p.id AND v.version=p.version
 JOIN provider_workspaces w ON w.id=p.workspace_id
 JOIN vendor_product_uploads u ON u.workspace_id=w.id AND u.purpose=CASE WHEN $2='INSPECTION' THEN 'CERTIFICATION' ELSE $2 END
 AND u.media_id::text=CASE $2 WHEN 'INSPECTION' THEN v.payload->>'inspection_certificate_id'
 WHEN 'SAFETY' THEN v.payload->'attributes'->'safety_document_refs'->>($3::int)
 ELSE v.payload->'attributes'->'certification_refs'->>($3::int) END
 WHERE pr.admin_case_id=$1 AND p.state='UNDER_REVIEW' AND pr.decision='UNDER_REVIEW' AND w.closed_at IS NULL
 AND ($2<>'INSPECTION' OR v.payload->'attributes'->'certification_refs' ? u.media_id::text)
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.source_id=u.media_id AND sig.precedence>=3)`
	err = s.rt.Pool.QueryRow(ctx, `SELECT p.id,p.version,pr.policy_id,pr.category_case_id,pr.digest,u.media_id,
 CASE w.legal_type WHEN 'BUSINESS' THEN w.id ELSE w.created_by END,
 CASE w.legal_type WHEN 'BUSINESS' THEN 'BUSINESS' ELSE 'USER' END`+source, id, input.Purpose, input.Index).Scan(&scope.Product, &scope.Version, &scope.Policy, &scope.Category, &scope.Digest, &media, &subject, &ownerType)
	if errors.Is(err, pgx.ErrNoRows) {
		err = denied
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if s.admin == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Review service unavailable."))
		return
	}
	ref := "vendor-product:" + scope.Product.String() + ":" + strconv.FormatInt(scope.Version, 10) + ":" + scope.Policy.String()
	var resp struct {
		Data struct {
			moderationCase
			Assignee ids.ID `json:"assignee_id"`
			Version  int64  `json:"version"`
		}
	}
	err = s.admin.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/cases/by-source", Query: url.Values{"kind": {"MODERATION"}, "reference": {ref}}}, &resp)
	if err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	d := resp.Data
	if d.ID != id || d.Assignee != input.Reviewer || d.Version != input.Version || d.State != "IN_REVIEW" || d.Kind != "MODERATION" || d.Reference != ref || d.Source != string(platform.ArtisanService) || d.Attributes.Scope != scope {
		domainkit.Fail(w, r, denied)
		return
	}
	file, err := s.rt.MediaMetadata(ctx, media)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if file.ID != media || file.OwnerID != subject || file.OwnerType != ownerType || file.OwnerDomain != string(platform.DomainArtisan) || file.Class != "DOCUMENT" || file.Classification != "DOMAIN_RESTRICTED" || file.Status != "READY" {
		domainkit.Fail(w, r, denied)
		return
	}
	receipt := ids.New()
	link, err := s.visitLink(ctx, media, "Review "+id.String()+" receipt "+receipt.String())
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	tag, err := s.rt.Pool.Exec(ctx, `INSERT INTO vendor_moderation_downloads(id,admin_case_id,case_version,reviewer_id,media_id,purpose,product_id,revision,review_digest,expires_at)
 SELECT $4,$1,$5,$6,u.media_id,$2,p.id,p.version,pr.digest,$7`+source+` AND u.media_id=$8 AND pr.digest=$9 AND pr.version=$10`, id, input.Purpose, input.Index, receipt, input.Version, input.Reviewer, link.Expires, media, scope.Digest, scope.Version)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if tag.RowsAffected() != 1 {
		domainkit.Fail(w, r, denied)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, domainkit.ModerationLink{Case: id, Receipt: receipt, ModerationRead: input, Link: link})
}
