package usecases

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

var (
	registryCountryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
	registryCodePattern    = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)
	registryNumberPattern  = regexp.MustCompile(`^[A-Z0-9][A-Z0-9/-]{1,63}$`)
)

type workspaceLegalDetails struct {
	ID                   ids.ID   `json:"id"`
	LegalType            string   `json:"legal_type"`
	LegalName            string   `json:"legal_name"`
	RegistrationCountry  string   `json:"registration_country,omitempty"`
	RegistrationRegistry string   `json:"registration_registry,omitempty"`
	RegistrationNumber   string   `json:"registration_number,omitempty"`
	BusinessForm         string   `json:"business_form,omitempty"`
	RequiredEvidence     []string `json:"required_evidence,omitempty"`
	Version              int64    `json:"version"`
}

const ownedWorkspaceLegalDetails = `SELECT w.id,w.legal_type,coalesce(w.legal_name,''),coalesce(w.registration_country,''),
	coalesce(w.registration_registry,''),coalesce(w.registration_number,''),coalesce(w.business_form,''),w.version FROM provider_workspaces w
	JOIN provider_workspace_memberships m ON m.workspace_id=w.id WHERE w.id=$1 AND m.account_id=$2 AND m.membership='OWNER'`

func readWorkspaceLegalDetails(row pgx.Row) (workspaceLegalDetails, error) {
	var details workspaceLegalDetails
	err := row.Scan(&details.ID, &details.LegalType, &details.LegalName, &details.RegistrationCountry,
		&details.RegistrationRegistry, &details.RegistrationNumber, &details.BusinessForm, &details.Version)
	if err == nil && details.BusinessForm != "" {
		details.RequiredEvidence, _ = businessProofTypes(details.BusinessForm, details.RegistrationCountry, details.RegistrationRegistry)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("WORKSPACE_NOT_FOUND", "The workspace was not found.")
	}
	return details, err
}

func (s *svc) getProviderWorkspace(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	details, err := readWorkspaceLegalDetails(s.rt.Pool.QueryRow(r.Context(), ownedWorkspaceLegalDetails, id, domainkit.ActorID(r.Context())))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, details)
}

func (s *svc) saveProviderWorkspace(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in struct {
		BusinessForm         *string `json:"business_form,omitempty"`
		ExpectedVersion      int64   `json:"expected_version"`
		LegalName            string  `json:"legal_name"`
		RegistrationCountry  string  `json:"registration_country"`
		RegistrationRegistry string  `json:"registration_registry"`
		RegistrationNumber   string  `json:"registration_number"`
	}
	s.rt.Command(w, r, "provider.workspace.legal_details", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		current, err := readWorkspaceLegalDetails(tx.QueryRow(ctx, ownedWorkspaceLegalDetails+` FOR UPDATE OF w`, id, actor))
		if err != nil {
			return domainkit.Change{}, err
		}
		if current.Version != in.ExpectedVersion {
			return domainkit.Change{}, apperrors.Conflict("WORKSPACE_VERSION_CHANGED", "Reload the workspace before updating legal details.")
		}
		form := current.BusinessForm
		if in.BusinessForm != nil {
			form = *in.BusinessForm
			if current.LegalType != "BUSINESS" || !supportedBusinessForm(form) {
				return domainkit.Change{}, apperrors.InvalidRequest("Choose a supported business form on a Business workspace.")
			}
		}
		name := strings.TrimSpace(in.LegalName)
		country := strings.ToUpper(strings.TrimSpace(in.RegistrationCountry))
		registry := strings.ToUpper(strings.TrimSpace(in.RegistrationRegistry))
		number := strings.ToUpper(strings.TrimSpace(in.RegistrationNumber))
		if len([]rune(name)) < 2 || len([]rune(name)) > 160 {
			return domainkit.Change{}, apperrors.InvalidRequest("A legal name between 2 and 160 characters is required.")
		}
		if current.LegalType == "BUSINESS" {
			if !registryCountryPattern.MatchString(country) || !registryCodePattern.MatchString(registry) || !registryNumberPattern.MatchString(number) {
				return domainkit.Change{}, apperrors.InvalidRequest("Enter a registration country, registry and registration number.")
			}
		} else if country != "" || registry != "" || number != "" {
			return domainkit.Change{}, apperrors.InvalidRequest("Business registry details are only valid for a Business workspace.")
		}
		var hasCase bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM provider_workspace_verification_cases WHERE workspace_id=$1)
			OR EXISTS (SELECT 1 FROM provider_category_verification_cases WHERE workspace_id=$1)`, id).Scan(&hasCase); err != nil {
			return domainkit.Change{}, err
		}
		if hasCase {
			return domainkit.Change{}, apperrors.Conflict("LEGAL_DETAILS_IN_REVIEW", "Legal details are bound to an existing verification case.")
		}
		_, err = tx.Exec(ctx, `UPDATE provider_workspaces SET legal_name=$2,registration_country=nullif($3,''),registration_registry=nullif($4,''),
			registration_number=nullif($5,''),business_form=nullif($6,''),version=version+1 WHERE id=$1`, id, name, country, registry, number, form)
		if err != nil {
			return domainkit.Change{}, err
		}
		details, err := readWorkspaceLegalDetails(tx.QueryRow(ctx, ownedWorkspaceLegalDetails, id, actor))
		return domainkit.Change{Body: details, Audit: &audit.Event{Action: "provider.workspace.legal_details_saved", TargetType: "workspace", TargetID: id,
			Changes: map[string]any{"version": details.Version}}}, err
	})
}

type providerAccountView struct {
	domainkit.Account
	Grants          []map[string]any `json:"role_grants"`
	ActiveWorkspace *onboardingFlow  `json:"active_workspace"`
	LegacyAccountID *ids.ID          `json:"legacy_account_id,omitempty"`
}

func (s *svc) providerAccountView(w http.ResponseWriter, r *http.Request) {
	account, _ := domainkit.AccountFrom(r.Context())
	view := providerAccountView{Account: account, Grants: []map[string]any{}}
	if account.HasRole(Role) {
		view.LegacyAccountID = &account.ID
	}
	workspace, err := scanOnboarding(s.rt.Pool.QueryRow(r.Context(), onboardingQuery+`
		AND w.closed_at IS NULL AND EXISTS (SELECT 1 FROM provider_workspace_selections selection WHERE selection.account_id=f.account_id AND selection.workspace_id=f.workspace_id)`, account.ID))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		domainkit.Fail(w, r, err)
		return
	}
	if err == nil {
		view.ActiveWorkspace = &workspace
		view.Grants, err = s.workspaceGrants(r.Context(), workspace.WorkspaceID)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, view)
}

func (s *svc) selectProviderWorkspace(w http.ResponseWriter, r *http.Request) {
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	s.rt.Command(w, r, "provider.workspace.select", nil, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		account := domainkit.ActorID(ctx)
		f, err := scanOnboarding(tx.QueryRow(ctx, onboardingQuery+` AND f.workspace_id=$2 AND w.closed_at IS NULL`, account, workspace))
		if errors.Is(err, pgx.ErrNoRows) {
			return domainkit.Change{}, apperrors.NotFound("WORKSPACE_NOT_FOUND", "The workspace was not found.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO provider_workspace_selections (account_id,workspace_id,selected_at) VALUES($1,$2,now())
			ON CONFLICT (account_id) DO UPDATE SET workspace_id=EXCLUDED.workspace_id, selected_at=EXCLUDED.selected_at`, account, workspace); err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: f, Audit: &audit.Event{Action: "provider.workspace.selected", TargetType: "workspace", TargetID: workspace}}, nil
	})
}
