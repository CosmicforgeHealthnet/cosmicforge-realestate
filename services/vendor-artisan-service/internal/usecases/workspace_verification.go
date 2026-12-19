package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type workspaceVerification struct {
	ID                              ids.ID     `json:"id"`
	WorkspaceID                     ids.ID     `json:"workspace_id"`
	Requirement                     string     `json:"requirement_key"`
	Role                            string     `json:"role,omitempty"`
	Category                        string     `json:"category_key,omitempty"`
	VerificationID                  *ids.ID    `json:"verification_id,omitempty"`
	Status                          string     `json:"status"`
	RegistryStatus                  string     `json:"registry_status,omitempty"`
	ExpiresAt                       *time.Time `json:"expires_at,omitempty"`
	subjectID                       ids.ID
	legalType                       string
	businessForm, country, registry string
	openedBy                        ids.ID
	evidence                        []ids.ID
	proofTypes                      []string
}

const categoryEligibility = "CATEGORY_ELIGIBILITY"

const workspaceVerificationCases = `(
	SELECT id,workspace_id,requirement_key,'' AS provider_role,'' AS category_key,subject_id,opened_by,
		verification_id,evidence_media_ids,created_at,evidence_types FROM provider_workspace_verification_cases WHERE superseded_by IS NULL
	UNION ALL
	SELECT id,workspace_id,'CATEGORY_ELIGIBILITY',provider_role,category_key,id AS subject_id,opened_by,
		verification_id,evidence_media_ids,created_at,evidence_types FROM provider_category_verification_cases WHERE superseded_by IS NULL
)`

type verificationView struct {
	ID        ids.ID     `json:"verification_id"`
	Type      string     `json:"verification_type"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at"`
	Reference string     `json:"caller_reference"`
	Subject   struct {
		ID     ids.ID `json:"subject_id"`
		Domain string `json:"subject_domain"`
		Type   string `json:"subject_type"`
	} `json:"subject"`
	ProviderCategory *struct {
		WorkspaceID ids.ID `json:"workspace_id"`
		Role        string `json:"role"`
		CategoryKey string `json:"category_key"`
	} `json:"provider_category,omitempty"`
}

func (c workspaceVerification) subject() (verificationType, subjectType string) {
	if c.Requirement == categoryEligibility {
		return "PROVIDER_CATEGORY", "PROVIDER_CATEGORY"
	}
	if c.Requirement == "BUSINESS_REGISTRATION" {
		return "BUSINESS", "BUSINESS"
	}
	return "IDENTITY", "USER"
}

func (c workspaceVerification) reference() string {
	if c.Requirement == categoryEligibility {
		return "provider-category:" + c.ID.String()
	}
	return "provider-legal:" + c.ID.String()
}

func (c workspaceVerification) evidenceOwner() (string, ids.ID) {
	if c.legalType == "BUSINESS" {
		return "BUSINESS", c.WorkspaceID
	}
	return "USER", c.openedBy
}

func (s *svc) ownedWorkspaceLegalType(ctx context.Context, workspace ids.ID) (string, error) {
	var legalType string
	err := s.rt.Pool.QueryRow(ctx, `SELECT w.legal_type FROM provider_workspaces w JOIN provider_workspace_memberships m ON m.workspace_id=w.id
		WHERE w.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`, workspace, domainkit.ActorID(ctx)).Scan(&legalType)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("WORKSPACE_NOT_FOUND", "The workspace was not found.")
	}
	return legalType, err
}

func (s *svc) ownedWorkspaceVerification(ctx context.Context, id ids.ID) (workspaceVerification, error) {
	var c workspaceVerification
	c.Status = "DRAFT"
	err := s.rt.Pool.QueryRow(ctx, `SELECT c.id,c.workspace_id,c.requirement_key,c.provider_role,c.category_key,
		c.subject_id,c.opened_by,c.verification_id,c.evidence_media_ids,w.legal_type,c.evidence_types,coalesce(w.business_form,''),coalesce(w.registration_country,''),coalesce(w.registration_registry,'') FROM `+workspaceVerificationCases+` c
		JOIN provider_workspaces w ON w.id=c.workspace_id JOIN provider_workspace_memberships m ON m.workspace_id=c.workspace_id
		WHERE c.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`, id, domainkit.ActorID(ctx)).
		Scan(&c.ID, &c.WorkspaceID, &c.Requirement, &c.Role, &c.Category, &c.subjectID, &c.openedBy, &c.VerificationID, &c.evidence, &c.legalType, &c.proofTypes, &c.businessForm, &c.country, &c.registry)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("WORKSPACE_VERIFICATION_NOT_FOUND", "The workspace verification case was not found.")
	}
	return c, err
}

func (s *svc) openWorkspaceVerification(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Requirement string   `json:"requirement_key"`
		Role        string   `json:"role"`
		Category    string   `json:"category_key"`
		MediaIDs    []ids.ID `json:"media_ids"`
		ProofTypes  []string `json:"evidence_types"`
	}
	account := domainkit.ActorID(r.Context())
	c := workspaceVerification{ID: ids.New(), WorkspaceID: workspace, Status: "DRAFT", openedBy: account}
	var legalVersion int64
	pre := func(ctx context.Context) error {
		c.proofTypes = in.ProofTypes
		c.Requirement, c.Role, c.Category, c.evidence = in.Requirement, in.Role, in.Category, in.MediaIDs
		legal, err := readWorkspaceLegalDetails(s.rt.Pool.QueryRow(ctx, ownedWorkspaceLegalDetails, workspace, account))
		if err != nil {
			return err
		}
		if legal.LegalName == "" {
			return apperrors.Unprocessable("LEGAL_DETAILS_REQUIRED", "Save the current legal name and registration details before opening the case.")
		}
		legalVersion = legal.Version
		c.legalType = legal.LegalType
		c.businessForm, c.country, c.registry = legal.BusinessForm, legal.RegistrationCountry, legal.RegistrationRegistry
		switch {
		case in.Requirement == categoryEligibility:
			if _, err := categoryEvidenceApplication(ctx, s.rt.Pool, workspace, c.Role, c.Category); err != nil {
				return err
			}
			c.subjectID = c.ID
		case in.Role != "" || in.Category != "":
			return apperrors.InvalidRequest("Role and category only apply to category evidence.")
		case legal.LegalType == "INDIVIDUAL" && in.Requirement == "IDENTITY":
			c.subjectID = account
		case legal.LegalType == "BUSINESS" && in.Requirement == "BUSINESS_REGISTRATION":
			c.subjectID = workspace
		default:
			return apperrors.InvalidRequest("The verification requirement must match the workspace legal type.")
		}
		return s.verifyWorkspaceEvidence(ctx, c)
	}
	s.rt.CommandWithPre(w, r, "provider.verification.open", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		legal, err := readWorkspaceLegalDetails(tx.QueryRow(ctx, ownedWorkspaceLegalDetails+` FOR UPDATE OF w`, workspace, account))
		if err != nil {
			return domainkit.Change{}, err
		}
		if legal.Version != legalVersion {
			return domainkit.Change{}, apperrors.Conflict("WORKSPACE_VERSION_CHANGED", "The legal details changed before the case was opened.")
		}
		if c.Requirement == categoryEligibility {
			return s.openCategoryVerification(ctx, tx, c)
		}
		tag, err := tx.Exec(ctx, `INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,evidence_media_ids,evidence_types)
			VALUES($1,$2,$3,$4,$5,$6,coalesce($7::text[],ARRAY[]::text[])) ON CONFLICT (workspace_id,requirement_key) WHERE superseded_by IS NULL DO NOTHING`, c.ID, c.WorkspaceID, c.Requirement, c.subjectID, account, c.evidence, c.proofTypes)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.Conflict("WORKSPACE_VERIFICATION_EXISTS", "This workspace already has a case for the requirement.")
		}
		return domainkit.Change{Status: http.StatusCreated, Body: c, Audit: &audit.Event{Action: "provider.verification.opened", TargetType: "verification_case", TargetID: c.ID}}, nil
	})
}

func (s *svc) openCategoryVerification(ctx context.Context, tx pgx.Tx, c workspaceVerification) (domainkit.Change, error) {
	flow, err := categoryEvidenceApplication(ctx, tx, c.WorkspaceID, c.Role, c.Category)
	if err != nil {
		return domainkit.Change{}, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO provider_category_verification_cases
		(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,evidence_media_ids,evidence_types)
		VALUES($1,$2,$3,$4,$5,$6,$7,coalesce($8::text[],ARRAY[]::text[])) ON CONFLICT (workspace_id,provider_role,category_key) WHERE superseded_by IS NULL DO NOTHING`,
		c.ID, c.WorkspaceID, flow, c.Role, c.Category, c.openedBy, c.evidence, c.proofTypes)
	if err != nil {
		return domainkit.Change{}, err
	}
	if tag.RowsAffected() == 0 {
		return domainkit.Change{}, apperrors.Conflict("CATEGORY_VERIFICATION_EXISTS", "This workspace already has a case for the category.")
	}
	return domainkit.Change{Status: http.StatusCreated, Body: c, Audit: &audit.Event{Action: "provider.verification.category_opened",
		TargetType: "verification_case", TargetID: c.ID, Changes: map[string]any{"workspace_id": c.WorkspaceID, "role": c.Role, "category_key": c.Category}}}, nil
}

func categoryEvidenceApplication(ctx context.Context, db querier, workspace ids.ID, role, category string) (ids.ID, error) {
	seed, err := catalogue.Open()
	if err != nil {
		return ids.Nil, err
	}
	if !seed.HasCategory(role, category) {
		return ids.Nil, apperrors.InvalidRequest("Choose a category belonging to the requested role.")
	}
	var flow ids.ID
	var details draftRoleDetails
	err = db.QueryRow(ctx, `SELECT a.flow_id,a.details FROM provider_role_applications a
		JOIN provider_onboarding_flows f ON f.id=a.flow_id WHERE f.workspace_id=$1 AND a.role=$2 AND a.state='EVIDENCE_REQUIRED'`,
		workspace, role).Scan(&flow, &details)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !slices.Contains(details.Categories, category) {
		return ids.Nil, apperrors.Unprocessable("CATEGORY_APPLICATION_REQUIRED", "Submit an application for this role and category before providing evidence.")
	}
	return flow, err
}

func (s *svc) verifyWorkspaceEvidence(ctx context.Context, c workspaceVerification) error {
	if len(c.evidence) == 0 || len(c.evidence) > 10 {
		return apperrors.InvalidRequest("Supply between one and ten verification documents.")
	}
	if err := c.validateProofTypes(); err != nil {
		return err
	}
	if c.Requirement != categoryEligibility {
		var scoped bool
		if err := s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_category_verification_uploads WHERE media_id=ANY($1::uuid[]))`, c.evidence).Scan(&scoped); err != nil {
			return err
		}
		if scoped {
			return apperrors.Unprocessable("LEGAL_DOCUMENT_MISMATCH", "Provide common legal evidence separately from category proof.")
		}
	}
	ownerType, ownerID := c.evidenceOwner()
	seen := make(map[ids.ID]bool, len(c.evidence))
	for _, id := range c.evidence {
		if id.ValidateV7() != nil || seen[id] {
			return apperrors.InvalidRequest("Each verification document must have a distinct Media ID.")
		}
		seen[id] = true
		if c.Requirement == categoryEligibility {
			var matches bool
			if err := s.rt.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provider_category_verification_uploads
				WHERE media_id=$1 AND workspace_id=$2 AND provider_role=$3 AND category_key=$4)`,
				id, c.WorkspaceID, c.Role, c.Category).Scan(&matches); err != nil {
				return err
			}
			if !matches {
				return apperrors.Unprocessable("CATEGORY_DOCUMENT_MISMATCH", "Each document must have been uploaded for this workspace, role and category.")
			}
		}
		asset, err := s.rt.MediaMetadata(ctx, id)
		if err != nil {
			return err
		}
		if asset.OwnerDomain != string(platform.DomainArtisan) || asset.OwnerType != ownerType || asset.OwnerID != ownerID ||
			asset.Class != "VERIFICATION_DOCUMENT" || asset.Classification != "DOMAIN_RESTRICTED" && asset.Classification != "ADMIN_RESTRICTED" {
			return apperrors.Unprocessable("WORKSPACE_EVIDENCE_MISMATCH", "Each document must be private verification evidence owned by this legal subject.")
		}
		if asset.Status != "READY" {
			return apperrors.Conflict("EVIDENCE_NOT_READY", "Wait for the document to pass scanning before proceeding.")
		}
	}
	return nil
}

func (s *svc) listWorkspaceVerifications(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	if _, err := s.ownedWorkspaceLegalType(ctx, workspace); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	role := r.URL.Query().Get("role")
	if role != "" && role != vendorRole && role != Role {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose Vendor or Artisan."))
		return
	}
	rows, err := s.rt.Pool.Query(ctx, `SELECT id,workspace_id,requirement_key,provider_role,category_key,subject_id,verification_id
		FROM `+workspaceVerificationCases+` c WHERE workspace_id=$1 AND provider_role=$2 ORDER BY created_at DESC,id DESC LIMIT 25`, workspace, role)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (workspaceVerification, error) {
		c := workspaceVerification{Status: "DRAFT"}
		err := row.Scan(&c.ID, &c.WorkspaceID, &c.Requirement, &c.Role, &c.Category, &c.subjectID, &c.VerificationID)
		return c, err
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for i := range items {
		if items[i].VerificationID != nil && role == "" {
			if err := s.readWorkspaceVerification(ctx, &items[i]); err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		if items[i].VerificationID != nil && role != "" {
			items[i].Status = "READBACK_REQUIRED"
		}
	}
	if items == nil {
		items = []workspaceVerification{}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func (s *svc) getWorkspaceVerification(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	c, err := s.ownedWorkspaceVerification(r.Context(), id)
	if err == nil && c.VerificationID != nil {
		err = s.readWorkspaceVerification(r.Context(), &c)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, c)
}

func (s *svc) refreshWorkspaceVerification(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var c workspaceVerification
	pre := func(ctx context.Context) error {
		var err error
		c, err = s.ownedWorkspaceVerification(ctx, id)
		if err != nil || c.VerificationID == nil {
			return err
		}
		return s.readWorkspaceVerification(ctx, &c)
	}
	s.rt.CommandWithPre(w, r, "provider.verification.refresh", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if c.Requirement != "BUSINESS_REGISTRATION" || c.Status != "VERIFIED" || c.RegistryStatus == "REGISTERED" {
			return domainkit.Change{Body: c}, nil
		}
		// Serialize with supervised corrections and evidence renewal. A stale
		// reply from Verification must never claim a replacement number.
		if _, e := readWorkspaceLegalDetails(tx.QueryRow(ctx, ownedWorkspaceLegalDetails+" FOR UPDATE OF w", c.WorkspaceID, domainkit.ActorID(ctx))); e != nil {
			return domainkit.Change{}, e
		}
		var active bool
		if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM provider_workspace_verification_cases WHERE id=$1 AND workspace_id=$2 AND verification_id=$3 AND superseded_by IS NULL)", c.ID, c.WorkspaceID, c.VerificationID).Scan(&active); e != nil {
			return domainkit.Change{}, e
		}
		if !active {
			return domainkit.Change{}, apperrors.Conflict("PROOF_CHANGED", "Refresh the active business registration case.")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id)
			SELECT registration_country,registration_registry,registration_number,id,$2 FROM provider_workspaces WHERE id=$1 ON CONFLICT DO NOTHING`, c.WorkspaceID, c.VerificationID)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			if err := s.readRegistryStatus(ctx, tx, &c); err != nil {
				return domainkit.Change{}, err
			}
			return domainkit.Change{Body: c}, nil
		}
		c.RegistryStatus = "REGISTERED"
		return domainkit.Change{Body: c, Audit: &audit.Event{Action: "provider.verification.registration_recorded", TargetType: "verification_case", TargetID: c.ID}}, nil
	})
}

func (s *svc) submitWorkspaceVerification(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var c workspaceVerification
	pre := func(ctx context.Context) error {
		var err error
		c, err = s.ownedWorkspaceVerification(ctx, id)
		if err != nil {
			return err
		}
		if s.verify == nil {
			return apperrors.Unavailable("The Verification Service is not configured.")
		}
		if c.VerificationID == nil {
			if err := s.verifyWorkspaceEvidence(ctx, c); err != nil {
				return err
			}
			if err := s.createWorkspaceVerification(ctx, &c); err != nil {
				return err
			}
		}
		return s.advanceWorkspaceVerification(ctx, &c)
	}
	s.rt.CommandWithPre(w, r, "provider.verification.submit", nil, pre, func(_ context.Context, _ pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: http.StatusAccepted, Body: c, Audit: &audit.Event{Action: "provider.verification.submitted", TargetType: "verification_case", TargetID: c.ID}}, nil
	})
}

func (s *svc) createWorkspaceVerification(ctx context.Context, c *workspaceVerification) error {
	verificationType, subjectType := c.subject()
	legal, err := readWorkspaceLegalDetails(s.rt.Pool.QueryRow(ctx, ownedWorkspaceLegalDetails, c.WorkspaceID, domainkit.ActorID(ctx)))
	if err != nil {
		return err
	}
	metadata := map[string]string{"legal_name": legal.LegalName}
	if c.Requirement == categoryEligibility {
		metadata = map[string]string{"workspace_id": c.WorkspaceID.String(), "provider_role": c.Role, "category_key": c.Category}
	}
	if verificationType == "BUSINESS" {
		metadata["registration_country"] = legal.RegistrationCountry
		metadata["registration_registry"] = legal.RegistrationRegistry
		metadata["registration_number"] = legal.RegistrationNumber
		if legal.BusinessForm != "" {
			metadata["business_form"] = legal.BusinessForm
		}
	}
	var created struct{ Data verificationView }
	err = s.verify.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/verifications", IdempotencyKey: c.reference(), Body: map[string]any{
		"verification_type": verificationType, "caller_reference": c.reference(),
		"subject":           map[string]any{"subject_type": subjectType, "subject_domain": platform.DomainArtisan, "subject_id": c.subjectID},
		"provider_metadata": metadata,
	}}, &created)
	if err != nil {
		return httpx.ToAppError(err)
	}
	if err := c.checkVerification(created.Data); err != nil {
		return err
	}
	query := `UPDATE provider_workspace_verification_cases SET verification_id=coalesce(verification_id,$2) WHERE id=$1 RETURNING verification_id`
	if c.Requirement == categoryEligibility {
		query = `UPDATE provider_category_verification_cases SET verification_id=coalesce(verification_id,$2) WHERE id=$1 RETURNING verification_id`
	}
	var upstream ids.ID
	if err := s.rt.Pool.QueryRow(ctx, query, c.ID, created.Data.ID).Scan(&upstream); err != nil {
		return err
	}
	if upstream != created.Data.ID {
		return apperrors.Conflict("WORKSPACE_CASE_CHANGED", "The case linkage has changed. Reload the case.")
	}
	c.VerificationID = &upstream
	return nil
}

func (s *svc) advanceWorkspaceVerification(ctx context.Context, c *workspaceVerification) error {
	if err := s.readWorkspaceVerification(ctx, c); err != nil {
		return err
	}
	base := "/internal/v1/verifications/" + c.VerificationID.String()
	if c.Status == "DRAFT" {
		for i, media := range c.evidence {
			kind := c.Requirement + "_DOCUMENT"
			if len(c.proofTypes) > 0 {
				kind = c.proofTypes[i]
			}
			if err := s.verify.Do(ctx, httpx.Request{Method: http.MethodPost, Path: base + "/evidence", IdempotencyKey: c.reference() + ":evidence:" + media.String(),
				Body: map[string]any{"media_id": media, "evidence_type": kind}}, nil); err != nil {
				return httpx.ToAppError(err)
			}
		}
		if err := s.verify.Do(ctx, httpx.Request{Method: http.MethodPost, Path: base + "/submit", IdempotencyKey: c.reference() + ":submit"}, nil); err != nil {
			return httpx.ToAppError(err)
		}
		c.Status = "SUBMITTED"
	}
	if c.Status == "SUBMITTED" {
		if err := s.verify.Do(ctx, httpx.Request{Method: http.MethodPost, Path: base + "/process", IdempotencyKey: c.reference() + ":process"}, nil); err != nil {
			return httpx.ToAppError(err)
		}
	}
	return s.readWorkspaceVerification(ctx, c)
}

func (s *svc) readWorkspaceVerification(ctx context.Context, c *workspaceVerification) error {
	if s.verify == nil {
		return apperrors.Unavailable("The Verification Service is not configured.")
	}
	var result struct{ Data verificationView }
	if err := s.verify.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/verifications/" + c.VerificationID.String()}, &result); err != nil {
		return httpx.ToAppError(err)
	}
	if err := c.checkVerification(result.Data); err != nil {
		return err
	}
	c.Status, c.ExpiresAt = result.Data.Status, result.Data.ExpiresAt
	if c.Status == "VERIFIED" && c.ExpiresAt != nil && !s.rt.Now().Before(*c.ExpiresAt) {
		c.Status = "EXPIRED"
	}
	if c.Requirement == "BUSINESS_REGISTRATION" && c.Status == "VERIFIED" {
		return s.readRegistryStatus(ctx, s.rt.Pool, c)
	}
	return nil
}

func (s *svc) readRegistryStatus(ctx context.Context, db querier, c *workspaceVerification) error {
	var registered ids.ID
	err := db.QueryRow(ctx, `SELECT r.workspace_id FROM provider_verified_business_registrations r
		JOIN provider_workspaces w ON w.registration_country=r.country AND w.registration_registry=r.registry
		AND w.registration_number=r.registration_no WHERE w.id=$1`, c.WorkspaceID).Scan(&registered)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		c.RegistryStatus = "AWAITING_REGISTRATION"
	case err != nil:
		return err
	case registered != c.WorkspaceID:
		c.RegistryStatus = "REGISTRATION_CONFLICT"
	default:
		c.RegistryStatus = "REGISTERED"
	}
	return nil
}

func (c workspaceVerification) checkVerification(v verificationView) error {
	verificationType, subjectType := c.subject()
	if v.ID.ValidateV7() != nil || c.VerificationID != nil && *c.VerificationID != v.ID || v.Reference != c.reference() ||
		v.Subject.Domain != string(platform.DomainArtisan) || v.Subject.ID != c.subjectID || v.Subject.Type != subjectType || v.Type != verificationType {
		return apperrors.PermissionDenied("The Verification result does not match this legal subject and requirement.")
	}
	if c.Requirement == categoryEligibility && (v.ProviderCategory == nil || v.ProviderCategory.WorkspaceID != c.WorkspaceID ||
		v.ProviderCategory.Role != c.Role || v.ProviderCategory.CategoryKey != c.Category) {
		return apperrors.PermissionDenied("The Verification result does not match this workspace, role and category.")
	}
	return nil
}
