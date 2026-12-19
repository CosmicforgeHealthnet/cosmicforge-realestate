package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const vendorRole = "VENDOR"

type onboardingFlow struct {
	ID           ids.ID                     `json:"id"`
	WorkspaceID  ids.ID                     `json:"workspace_id"`
	LegalType    string                     `json:"legal_type"`
	LegalName    string                     `json:"legal_name,omitempty"`
	State        string                     `json:"state"`
	Roles        []string                   `json:"roles"`
	Applications map[string]json.RawMessage `json:"applications"`
}

const onboardingQuery = `SELECT f.id,f.workspace_id,w.legal_type,COALESCE(w.legal_name,''),f.state,
	ARRAY(SELECT a.role FROM provider_role_applications a WHERE a.flow_id=f.id ORDER BY a.role DESC),
	COALESCE((SELECT jsonb_object_agg(a.role,jsonb_build_object('state',a.state,'details',a.details,'version',a.version))
		FROM provider_role_applications a WHERE a.flow_id=f.id),'{}'::jsonb)
	FROM provider_onboarding_flows f JOIN provider_workspaces w ON w.id=f.workspace_id WHERE f.account_id=$1`

func scanOnboarding(row pgx.Row) (onboardingFlow, error) {
	var f onboardingFlow
	err := row.Scan(&f.ID, &f.WorkspaceID, &f.LegalType, &f.LegalName, &f.State, &f.Roles, &f.Applications)
	return f, err
}

func (s *svc) getOnboardingOptions(w http.ResponseWriter, r *http.Request) {
	seed, err := catalogue.Open()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	options, err := onboardingCategories()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	categories := make([]*onboardingCategory, 0, 122)
	for _, node := range seed.Nodes {
		if node.Level == "CATEGORY" {
			categories = append(categories, options[node.Key])
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{
		"categories": categories, "catalogue_version": seed.Version, "availability_choices": availabilityChoices,
		"merchant_models": merchantModels,
		"paths":           registrationPaths(),
		"role_fields":     map[string][]string{vendorRole: {"categories", "merchant_models", "listing_modes"}, Role: {"categories", "regions", "skills", "crew_capacity", "listing_modes", "availability"}},
		"roles": []map[string]string{
			{"key": vendorRole, "label": "Vendor", "description": "Sell or rent goods and equipment."},
			{"key": Role, "label": "Artisan", "description": "Offer trade work, installation, repairs and property services."},
		},
		"legal_types": []map[string]string{
			{"key": "INDIVIDUAL", "label": "Individual", "description": "Operate and verify your identity in your own name."},
			{"key": "BUSINESS", "label": "Business", "description": "Operate through a business and verify registration and authority."},
		},
	})
}

type draftRoleDetails struct {
	Modes          []string `json:"listing_modes,omitempty"`
	Availability   []string `json:"availability,omitempty"`
	Categories     []string `json:"categories"`
	MerchantModels []string `json:"merchant_models,omitempty"`
	Regions        []string `json:"regions,omitempty"`
	Skills         []string `json:"skills,omitempty"`
	CrewCapacity   *int     `json:"crew_capacity,omitempty"`
}

var merchantModels = []string{"RETAIL", "WHOLESALE", "DISTRIBUTOR", "MANUFACTURER", "IMPORTER", "SUPPLIER", "RENTAL"}

func (s *svc) saveOnboardingRole(w http.ResponseWriter, r *http.Request) {
	flow, err := pathID(r)
	role := chi.URLParam(r, "role")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if role != vendorRole && role != Role {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose Vendor or Artisan role details."))
		return
	}
	var in struct {
		ExpectedVersion int64            `json:"expected_version"`
		Details         draftRoleDetails `json:"details"`
	}
	s.rt.Command(w, r, "provider.onboarding.role_details", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.ExpectedVersion < 1 {
			return domainkit.Change{}, apperrors.InvalidRequest("A current role application version is required.")
		}
		if err := in.Details.validate(role); err != nil {
			return domainkit.Change{}, err
		}
		account := domainkit.ActorID(ctx)
		var version int64
		var state string
		err := tx.QueryRow(ctx, `SELECT a.version,a.state FROM provider_role_applications a
			JOIN provider_onboarding_flows f ON f.id=a.flow_id WHERE a.flow_id=$1 AND a.role=$2 AND f.account_id=$3 FOR UPDATE OF a`, flow, role, account).Scan(&version, &state)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("ROLE_APPLICATION_NOT_FOUND", "The role application was not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if version != in.ExpectedVersion || state != "DRAFT" {
			return domainkit.Change{}, apperrors.Conflict("ROLE_APPLICATION_CHANGED", "Reload the role application before saving changes.")
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_role_applications SET details=$3,version=version+1 WHERE flow_id=$1 AND role=$2`, flow, role, in.Details); err != nil {
			return domainkit.Change{}, err
		}
		f, err := scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.id=$2`, account, flow))
		return domainkit.Change{Body: f, Audit: &audit.Event{Action: "provider.onboarding.role_saved", TargetType: "onboarding_flow", TargetID: flow,
			Changes: map[string]any{"role": role, "version": version + 1}}}, err
	})
}

func (d draftRoleDetails) validate(role string) error {
	seed, err := catalogue.Open()
	if err != nil {
		return err
	}
	if len(d.Categories) > 25 {
		return apperrors.InvalidRequest("Select up to 25 categories for this role.")
	}
	for i, key := range d.Categories {
		if !seed.HasCategory(role, key) || slices.Contains(d.Categories[:i], key) {
			return apperrors.InvalidRequest("Choose distinct categories belonging to the requested role.")
		}
	}
	if err := d.validatePreferences(role); err != nil {
		return err
	}
	if role == vendorRole {
		if len(d.Regions) != 0 || len(d.Skills) != 0 || d.CrewCapacity != nil || len(d.MerchantModels) > len(merchantModels) {
			return apperrors.InvalidRequest("Vendor details accept categories and merchant models.")
		}
		for i, model := range d.MerchantModels {
			if !slices.Contains(merchantModels, model) || slices.Contains(d.MerchantModels[:i], model) {
				return apperrors.InvalidRequest("Invalid merchant model.")
			}
		}
		return nil
	}
	if len(d.MerchantModels) != 0 || len(d.Regions) > 30 || len(d.Skills) > 30 || d.CrewCapacity != nil && (*d.CrewCapacity < 1 || *d.CrewCapacity > 10000) {
		return apperrors.InvalidRequest("Artisan details accept categories, regions, skills and crew capacity.")
	}
	for _, region := range d.Regions {
		if !regionRE.MatchString(region) {
			return apperrors.InvalidRequest("Each region must be an ISO region code.")
		}
	}
	for _, skill := range d.Skills {
		if !skillRE.MatchString(skill) {
			return apperrors.InvalidRequest("Each skill must be a short lowercase label.")
		}
	}
	return nil
}

func (s *svc) listOnboarding(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), onboardingQuery+` ORDER BY f.created_at DESC,f.id DESC LIMIT 50`, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	flows, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (onboardingFlow, error) { return scanOnboarding(row) })
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if flows == nil {
		flows = []onboardingFlow{}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": flows})
}

func (s *svc) getOnboarding(w http.ResponseWriter, r *http.Request) {
	s.getOwnedOnboarding(w, r, false)
}

func (s *svc) getWorkspaceOnboarding(w http.ResponseWriter, r *http.Request) {
	s.getOwnedOnboarding(w, r, true)
}

func (s *svc) getOwnedOnboarding(w http.ResponseWriter, r *http.Request, workspace bool) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	query := onboardingQuery + ` AND f.id=$2`
	if workspace {
		query = onboardingQuery + ` AND f.workspace_id=$2`
	}
	f, err := scanOnboarding(s.rt.Pool.QueryRow(r.Context(), query, domainkit.ActorID(r.Context()), id))
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("ONBOARDING_NOT_FOUND", "The onboarding flow was not found.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, f)
}

func (s *svc) startOnboarding(w http.ResponseWriter, r *http.Request) {
	s.saveOnboarding(w, r, false)
}

func (s *svc) createBusinessWorkspace(w http.ResponseWriter, r *http.Request) {
	s.saveOnboarding(w, r, true)
}

func (s *svc) saveOnboarding(w http.ResponseWriter, r *http.Request, separateBusiness bool) {
	var in struct {
		LegalType string   `json:"legal_type"`
		Roles     []string `json:"roles"`
	}
	action := "provider.onboarding.start"
	if separateBusiness {
		action = "provider.workspace.create_business"
	}
	s.rt.Command(w, r, action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.LegalType != "INDIVIDUAL" && in.LegalType != "BUSINESS" {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose Individual or Business.")
		}
		if separateBusiness && in.LegalType != "BUSINESS" {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose Business to create a separate company workspace.")
		}
		if len(in.Roles) == 0 || len(in.Roles) > 2 || len(in.Roles) == 2 && in.Roles[0] == in.Roles[1] {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose Vendor, Artisan, or both roles.")
		}
		for _, role := range in.Roles {
			if role != vendorRole && role != Role {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose Vendor, Artisan, or both roles.")
			}
		}
		account := domainkit.ActorID(ctx)
		var verified bool
		if err := tx.QueryRow(ctx, `SELECT status='ACTIVE' AND email_verified_at IS NOT NULL FROM domain_accounts WHERE id=$1 FOR UPDATE`, account).Scan(&verified); err != nil {
			return domainkit.Change{}, err
		}
		if !verified {
			return domainkit.Change{}, apperrors.PermissionDenied("Verify your email before starting onboarding.")
		}
		var f onboardingFlow
		var err error
		created := separateBusiness
		if !separateBusiness {
			f, err = scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND w.legal_type=$2 ORDER BY f.created_at DESC,f.id DESC LIMIT 1 FOR UPDATE OF f`, account, in.LegalType))
			created = errors.Is(err, pgx.ErrNoRows)
			if !created && err != nil {
				return domainkit.Change{}, err
			}
		}
		if f.State == "SUBMITTED" {
			for _, role := range in.Roles {
				if !slices.Contains(f.Roles, role) {
					return domainkit.Change{}, apperrors.Conflict("ONBOARDING_SUBMITTED", "This workspace already has a submitted role application.")
				}
			}
			return domainkit.Change{Body: f}, nil
		}
		if created {
			f.ID, f.WorkspaceID = ids.New(), ids.New()
			if err := s.createOnboardingDraft(ctx, tx, f, account, in.LegalType); err != nil {
				return domainkit.Change{}, err
			}
		}
		added, err := tx.Exec(ctx, `INSERT INTO provider_role_applications (flow_id,role)
			SELECT $1, role FROM unnest($2::text[]) AS role ON CONFLICT (flow_id,role) DO NOTHING`, f.ID, in.Roles)
		if err != nil {
			return domainkit.Change{}, err
		}
		f, err = scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.id=$2`, account, f.ID))
		if err != nil {
			return domainkit.Change{}, err
		}
		result := domainkit.Change{Status: http.StatusOK, Body: f}
		if added.RowsAffected() > 0 {
			result.Audit = &audit.Event{Action: "provider.onboarding.roles_requested", TargetType: "onboarding_flow", TargetID: f.ID,
				Changes: map[string]any{"workspace_id": f.WorkspaceID, "roles": f.Roles}}
		}
		if created {
			result.Status = http.StatusCreated
			event, err := s.rt.Event(ctx, "artisan.onboarding.started.v1", "onboarding_flow", f.ID,
				map[string]any{"flow_id": f.ID, "workspace_id": f.WorkspaceID, "roles": f.Roles})
			if err != nil {
				return domainkit.Change{}, err
			}
			result.Events = []events.Envelope{event}
		}
		return result, nil
	})
}

func (s *svc) submitOnboarding(w http.ResponseWriter, r *http.Request) {
	flow, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Command(w, r, "provider.onboarding.submit", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		account := domainkit.ActorID(ctx)
		f, err := scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.id=$2 FOR UPDATE OF f`, account, flow))
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("ONBOARDING_NOT_FOUND", "The onboarding flow was not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		rows, err := tx.Query(ctx, `SELECT role,details FROM provider_role_applications WHERE flow_id=$1 AND state='DRAFT' ORDER BY role FOR UPDATE`, flow)
		if err != nil {
			return domainkit.Change{}, err
		}
		applications, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (draftRoleApplication, error) {
			var a draftRoleApplication
			err := row.Scan(&a.role, &a.details)
			return a, err
		})
		if err != nil {
			return domainkit.Change{}, err
		}
		if len(applications) == 0 {
			return domainkit.Change{Status: http.StatusAccepted, Body: f}, nil
		}
		roles := make([]string, 0, len(applications))
		for _, application := range applications {
			if !application.ready() {
				return domainkit.Change{}, apperrors.Unprocessable("ROLE_DETAILS_REQUIRED", "Complete the categories and required details for every requested role.")
			}
			roles = append(roles, application.role)
			if err := ensureGrant(ctx, tx, f.WorkspaceID, application.role); err != nil {
				return domainkit.Change{}, err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_role_applications SET state='EVIDENCE_REQUIRED',version=version+1 WHERE flow_id=$1 AND state='DRAFT'`, flow); err != nil {
			return domainkit.Change{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE provider_onboarding_flows SET state='SUBMITTED' WHERE id=$1`, flow); err != nil {
			return domainkit.Change{}, err
		}
		f, err = scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.id=$2`, account, flow))
		if err != nil {
			return domainkit.Change{}, err
		}
		event, err := s.rt.Event(ctx, "artisan.onboarding.submitted.v1", "onboarding_flow", f.ID,
			map[string]any{"flow_id": f.ID, "workspace_id": f.WorkspaceID, "roles": roles})
		if err != nil {
			return domainkit.Change{}, err
		}
		emitted := []events.Envelope{event}
		for _, role := range roles {
			submitted, e := s.rt.Event(ctx, "artisan.role.application_submitted.v1", "onboarding_flow", f.ID, map[string]any{"flow_id": f.ID, "workspace_id": f.WorkspaceID, "role": role})
			if e != nil {
				return domainkit.Change{}, e
			}
			emitted = append(emitted, submitted)
		}
		return domainkit.Change{Status: http.StatusAccepted, Body: f, Events: emitted,
			Audit: &audit.Event{Action: "provider.onboarding.submitted", TargetType: "onboarding_flow", TargetID: f.ID}}, nil
	})
}

func (s *svc) expandRole(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		Version    int64    `json:"version"`
		Categories []string `json:"categories"`
	}
	s.rt.Command(w, r, "provider.role.expand", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(in.Categories) == 0 {
			return domainkit.Change{}, apperrors.InvalidRequest("Select a new category.")
		}
		actor := domainkit.ActorID(ctx)
		var flow ids.ID
		var role, state string
		var version int64
		var details draftRoleDetails
		err := tx.QueryRow(ctx, `SELECT f.id,g.role,g.state,g.version,a.details FROM provider_role_grants g
 JOIN provider_onboarding_flows f ON f.workspace_id=g.workspace_id
 JOIN provider_role_applications a ON a.flow_id=f.id AND a.role=g.role
 WHERE g.id=$1 AND f.account_id=$2 AND a.state='EVIDENCE_REQUIRED' FOR UPDATE OF g,a`, id, actor).Scan(&flow, &role, &state, &version, &details)
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("ROLE_NOT_FOUND", "Role not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if in.Version != version || !slices.Contains([]string{"ACTIVE", "UNDER_REVIEW", "EVIDENCE_REQUIRED"}, state) {
			return domainkit.Change{}, apperrors.Conflict("ROLE_CHANGED", "Reload the current role before requesting more categories.")
		}
		details.Categories = append(details.Categories, in.Categories...)
		if err = details.validate(role); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE provider_role_applications SET details=$3,version=version+1 WHERE flow_id=$1 AND role=$2`, flow, role, details); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE provider_role_grants SET version=version+1 WHERE id=$1`, id); err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO provider_role_actions(role_id,version,actor_id,action) VALUES($1,$2,$3,'ADD_CATEGORIES')`, id, version+1, actor); err != nil {
			return domainkit.Change{}, err
		}
		f, err := scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.id=$2`, actor, flow))
		return domainkit.Change{Body: f, Audit: &audit.Event{Action: "provider.role.categories_requested", TargetType: "role_grant", TargetID: id, Changes: map[string]any{"categories": in.Categories, "version": version + 1}}}, err
	})
}

func (s *svc) startAdditionalRole(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkspaceID ids.ID   `json:"workspace_id"`
		Role        string   `json:"role"`
		Categories  []string `json:"categories"`
	}
	s.rt.Command(w, r, "provider.roles.apply", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Role != vendorRole && in.Role != Role {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose Vendor or Artisan.")
		}
		details := draftRoleDetails{Categories: in.Categories}
		if err := details.validate(in.Role); err != nil {
			return domainkit.Change{}, err
		}
		account := domainkit.ActorID(ctx)
		f, err := scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.workspace_id=$2 FOR UPDATE OF f`, account, in.WorkspaceID))
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("WORKSPACE_NOT_FOUND", "The workspace was not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if f.State != "SUBMITTED" {
			return domainkit.Change{}, apperrors.Conflict("ONBOARDING_NOT_SUBMITTED", "Complete the existing workspace application first.")
		}
		result, err := tx.Exec(ctx, `INSERT INTO provider_role_applications (flow_id,role,details) VALUES($1,$2,$3)
			ON CONFLICT (flow_id,role) DO NOTHING`, f.ID, in.Role, details)
		if err != nil {
			return domainkit.Change{}, err
		}
		f, err = scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.id=$2`, account, f.ID))
		if err != nil || result.RowsAffected() == 0 {
			return domainkit.Change{Body: f}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: f,
			Audit: &audit.Event{Action: "provider.onboarding.roles_requested", TargetType: "onboarding_flow", TargetID: f.ID,
				Changes: map[string]any{"workspace_id": in.WorkspaceID, "role": in.Role}}}, nil
	})
}

type draftRoleApplication struct {
	role    string
	details draftRoleDetails
}

func (a draftRoleApplication) ready() bool {
	if len(a.details.Categories) == 0 {
		return false
	}
	if a.role == vendorRole {
		return len(a.details.MerchantModels) > 0
	}
	return len(a.details.Regions) > 0
}

func (s *svc) createOnboardingDraft(ctx context.Context, tx pgx.Tx, f onboardingFlow, account ids.ID, legalType string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO provider_workspaces (id,legal_type,created_by) VALUES($1,$2,$3)`, f.WorkspaceID, legalType, account); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO provider_workspace_memberships (workspace_id,account_id,membership) VALUES($1,$2,'OWNER')`, f.WorkspaceID, account); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO provider_onboarding_flows (id,workspace_id,account_id) VALUES($1,$2,$3)`, f.ID, f.WorkspaceID, account)
	return err
}
