package usecases

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/shared/onboarding"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/shared/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func registrationPaths() []map[string]any {
	result := make([]map[string]any, 0, 6)
	for _, legal := range []string{"INDIVIDUAL", "BUSINESS"} {
		common := "IDENTITY"
		fields := []string{"legal_name"}
		if legal == "BUSINESS" {
			common = "BUSINESS_REGISTRATION"
			fields = append(fields, "registration_country", "registration_registry", "registration_number")
		}
		required, optional := (verification.Entity{LegalType: legal}).ProofTypes()
		for i, roles := range [][]string{{vendorRole}, {Role}, {vendorRole, Role}} {
			entry := map[string]any{
				"label": []string{"Vendor", "Artisan", "Both"}[i], "roles": roles, "legal_type": legal,
				"legal_fields": fields, "common_proof": common, "legal_evidence_types": required, "additional_evidence_types": optional, "category_proof": categoryEligibility,
			}
			byRole := make(map[string]map[string][]string, len(roles))
			for _, role := range roles {
				base, extra := categoryProofTypes(role)
				byRole[role] = map[string][]string{"required": base, "additional": extra}
			}
			entry["category_evidence_types"] = byRole
			if legal == "BUSINESS" {
				entry["business_forms"] = onboarding.BusinessForms()
			}
			result = append(result, entry)
		}
	}
	return result
}

// This checklist reports current evidence, separately from any grant.
// Opening a draft or verifying a common document confers no authority.
func (s *svc) onboardingRequirements(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	ctx := r.Context()
	f, err := scanOnboarding(s.rt.Pool.QueryRow(ctx, onboardingQuery+" AND f.id=$2", domainkit.ActorID(ctx), id))
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("ONBOARDING_NOT_FOUND", "No matching application.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type item struct {
		Required    []string `json:"required_evidence_types,omitempty"`
		Additional  []string `json:"additional_evidence_types,omitempty"`
		Requirement string   `json:"requirement_key"`
		Role        string   `json:"role,omitempty"`
		Category    string   `json:"category_key,omitempty"`
		Case        *ids.ID  `json:"case_id,omitempty"`
		State       string   `json:"state"`
		Registry    string   `json:"registration_status,omitempty"`
		Action      string   `json:"next_action,omitempty"`
		Schemas     []int    `json:"schema_versions,omitempty"`
	}
	common := "IDENTITY"
	if f.LegalType == "BUSINESS" {
		common = "BUSINESS_REGISTRATION"
	}
	rows, err := s.rt.Pool.Query(ctx, `WITH requested AS (
 SELECT $3::text requirement,''::text role,''::text category
 UNION ALL SELECT 'CATEGORY_ELIGIBILITY',a.role,x.category FROM provider_role_applications a
 CROSS JOIN LATERAL jsonb_array_elements_text(coalesce(nullif(a.details->'categories','null'::jsonb),'[]'::jsonb)) x(category)
 WHERE a.flow_id=$1)
 SELECT req.requirement,req.role,req.category,c.id
 FROM requested req LEFT JOIN `+workspaceVerificationCases+` c ON c.workspace_id=$2 AND c.requirement_key=req.requirement
 AND c.provider_role=req.role AND c.category_key=req.category ORDER BY req.role,req.category`, id, f.WorkspaceID, common)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (item, error) {
		var it item
		it.State = "MISSING"
		e := row.Scan(&it.Requirement, &it.Role, &it.Category, &it.Case)
		return it, e
	})
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	options, err := onboardingCategories()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	for i, it := range items {
		if option := options[it.Category]; option != nil {
			items[i].Schemas = option.Schemas
			items[i].Required, items[i].Additional = categoryProofTypes(it.Role)
		}
		if it.Case == nil {
			continue
		}
		c, e := s.ownedWorkspaceVerification(ctx, *it.Case)
		if e == nil && c.VerificationID != nil {
			e = s.readWorkspaceVerification(ctx, &c)
		}
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		items[i].State = c.Status
		items[i].Registry = c.RegistryStatus
	}
	actions := []string{}
	offer := func(action string) {
		if action != "" && !slices.Contains(actions, action) {
			actions = append(actions, action)
		}
	}
	if f.LegalName == "" {
		offer("SAVE_LEGAL_DETAILS")
	}
	pending := map[string]bool{}
	for _, role := range f.Roles {
		var a struct {
			State   string
			Details draftRoleDetails
		}
		if err = json.Unmarshal(f.Applications[role], &a); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		if a.State == "DRAFT" {
			pending[role] = true
			if !(draftRoleApplication{role: role, details: a.Details}).ready() {
				offer("SAVE_ROLE_DETAILS")
			}
		}
	}
	if len(pending) > 0 && !slices.Contains(actions, "SAVE_ROLE_DETAILS") {
		offer("SUBMIT_APPLICATION")
	}
	for i, it := range items {
		switch {
		case f.LegalName == "" || pending[it.Role]:
			continue
		case it.Registry == "REGISTRATION_CONFLICT":
			items[i].Action = "CONTACT_SUPPORT"
		case it.Registry == "AWAITING_REGISTRATION":
			items[i].Action = "REFRESH_REGISTRATION"
		case it.State == "MISSING":
			items[i].Action = "PROVIDE_EVIDENCE"
		case it.State == "DRAFT":
			items[i].Action = "SUBMIT_EVIDENCE"
		case it.State == "REJECTED" || it.State == "EXPIRED":
			items[i].Action = "REAPPLY"
		case it.State == "VERIFIED" && it.Role != "" && items[0].State == "VERIFIED" && (items[0].Registry == "" || items[0].Registry == "REGISTERED"):
			items[i].Action = "CHECK_ELIGIBILITY_REVIEW"
		case it.State != "VERIFIED":
			items[i].Action = "AWAIT_VERIFICATION"
		}
		offer(items[i].Action)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"workspace_id": f.WorkspaceID, "legal_type": f.LegalType, "legal_details_required": f.LegalName == "", "items": items, "next_actions": actions})
}
