package usecases

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func (s *svc) verificationUploadOwner(r *http.Request) (string, ids.ID, error) {
	workspace, err := pathID(r)
	if err != nil {
		return "", ids.Nil, err
	}
	legalType, err := s.ownedWorkspaceLegalType(r.Context(), workspace)
	if err != nil {
		return "", ids.Nil, err
	}
	if legalType == "BUSINESS" {
		return "BUSINESS", workspace, nil
	}
	return "USER", domainkit.ActorID(r.Context()), nil
}

func (s *svc) initiateWorkspaceVerificationUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filename  string `json:"filename"`
		MimeType  string `json:"mime_type"`
		SizeBytes int64  `json:"size_bytes"`
		SHA256    string `json:"checksum_sha256"`
		Purpose   string `json:"purpose"`
		Role      string `json:"role"`
		Category  string `json:"category_key"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 4096); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ownerType, ownerID, err := s.verificationUploadOwner(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if s.rt.Media == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("The Media Service is not configured."))
		return
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 255 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("A valid Idempotency-Key is required."))
		return
	}
	docType := "IDENTITY_DOCUMENT"
	if ownerType == "BUSINESS" {
		docType = "BUSINESS_REGISTRATION_DOCUMENT"
	}
	var workspace, flow ids.ID
	switch in.Purpose {
	case "":
		if in.Role != "" || in.Category != "" {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Role and category only apply to category evidence."))
			return
		}
	case categoryEligibility:
		docType = "CATEGORY_ELIGIBILITY_DOCUMENT"
		workspace, _ = pathID(r) // verificationUploadOwner validated the same route parameter.
		flow, err = categoryEvidenceApplication(r.Context(), s.rt.Pool, workspace, in.Role, in.Category)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	default:
		domainkit.Fail(w, r, apperrors.InvalidRequest("Unknown verification document purpose."))
		return
	}
	scope := ownerID.String()
	if in.Purpose == categoryEligibility {
		scope = workspace.String() + ":" + in.Role + ":" + in.Category
	}
	var result struct{ Data json.RawMessage }
	err = s.rt.Media.Do(r.Context(), httpx.Request{Method: http.MethodPost, Path: "/internal/v1/media/uploads",
		IdempotencyKey: "provider-verification-upload:" + security.SHA256Hex([]byte(scope+":"+key)),
		Body: map[string]any{"owner": map[string]any{"owner_domain": platform.DomainArtisan, "owner_type": ownerType, "owner_id": ownerID},
			"media_class": "VERIFICATION_DOCUMENT", "access_classification": "DOMAIN_RESTRICTED", "document_type": docType,
			"filename": in.Filename, "mime_type": in.MimeType, "size_bytes": in.SizeBytes, "checksum_sha256": in.SHA256},
	}, &result)
	if err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	if in.Purpose == categoryEligibility {
		var data struct {
			Media struct {
				ID ids.ID `json:"media_id"`
			} `json:"media"`
		}
		if err := json.Unmarshal(result.Data, &data); err != nil || data.Media.ID.ValidateV7() != nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Media did not return a valid upload reference."))
			return
		}
		tag, err := s.rt.Pool.Exec(r.Context(), `INSERT INTO provider_category_verification_uploads AS u
			(media_id, workspace_id, application_flow_id, provider_role, category_key, opened_by)
			VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (media_id) DO UPDATE SET media_id=EXCLUDED.media_id
			WHERE u.workspace_id=EXCLUDED.workspace_id AND u.provider_role=EXCLUDED.provider_role
				AND u.category_key=EXCLUDED.category_key AND u.opened_by=EXCLUDED.opened_by`,
			data.Media.ID, workspace, flow, in.Role, in.Category, domainkit.ActorID(r.Context()))
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if tag.RowsAffected() == 0 {
			domainkit.Fail(w, r, apperrors.Conflict("CATEGORY_DOCUMENT_MISMATCH", "The upload is already bound to another category application."))
			return
		}
	}
	domainkit.Data(w, http.StatusCreated, result.Data)
}

func (s *svc) ownedVerificationUpload(r *http.Request) (domainkit.MediaRef, error) {
	ownerType, ownerID, err := s.verificationUploadOwner(r)
	if err != nil {
		return domainkit.MediaRef{}, err
	}
	media, err := ids.ParseV7(chi.URLParam(r, "media_id"))
	if err != nil {
		return domainkit.MediaRef{}, apperrors.InvalidRequest("A valid Media ID is required.")
	}
	ref, err := s.rt.MediaMetadata(r.Context(), media)
	if err != nil {
		return ref, err
	}
	if ref.OwnerDomain != string(platform.DomainArtisan) || ref.OwnerType != ownerType || ref.OwnerID != ownerID || ref.Class != "VERIFICATION_DOCUMENT" || ref.Classification != "DOMAIN_RESTRICTED" {
		return domainkit.MediaRef{}, apperrors.NotFound("VERIFICATION_DOCUMENT_NOT_FOUND", "The verification document was not found in this workspace.")
	}
	return ref, nil
}

func (s *svc) getWorkspaceVerificationUpload(w http.ResponseWriter, r *http.Request) {
	ref, err := s.ownedVerificationUpload(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]string{"media_id": ref.ID.String(), "status": ref.Status})
}

func (s *svc) completeWorkspaceVerificationUpload(w http.ResponseWriter, r *http.Request) {
	ref, err := s.ownedVerificationUpload(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var result struct{ Data domainkit.MediaRef }
	if err := s.rt.Media.Do(r.Context(), httpx.Request{Method: http.MethodPost,
		Path: "/internal/v1/media/" + ref.ID.String() + "/complete", IdempotencyKey: "provider-verification-complete:" + ref.ID.String()}, &result); err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]string{"media_id": ref.ID.String(), "status": result.Data.Status})
}
