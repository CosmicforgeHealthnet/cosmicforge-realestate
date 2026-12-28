package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/go-chi/chi/v5"
)

type verifiedCase struct {
	ID      ids.ID     `json:"verification_id"`
	Type    string     `json:"verification_type"`
	Status  string     `json:"status"`
	Expires *time.Time `json:"expires_at"`
	Subject struct {
		Type   string `json:"subject_type"`
		Domain string `json:"subject_domain"`
		ID     ids.ID `json:"subject_id"`
	} `json:"subject"`
}

type caseReader func(ctx context.Context, caseID, sourceAccount, organization ids.ID) (verifiedCase, error)

func loadCaseReader(l *config.Loader, origin platform.Service) (caseReader, error) {
	domain, known := platform.DomainForService(origin)
	if !known || domain != platform.DomainIndividualOwner && domain != platform.DomainBusinessOperations {
		return nil, errors.New("verification reader requires a Property Operations source")
	}
	endpoint := l.String("VERIFICATION_SERVICE_URL", "")
	if endpoint == "" {
		return nil, nil
	}
	id, err := serviceauth.LoadIdentity(l, origin)
	if err != nil {
		return nil, err
	}
	client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Audience: string(platform.VerificationService), Tokens: id.Signer, Timeout: 5 * time.Second})
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, id, sourceAccount, organization ids.ID) (verifiedCase, error) {
		if id.ValidateV7() != nil || sourceAccount.ValidateV7() != nil ||
			domain == platform.DomainIndividualOwner && !organization.IsZero() ||
			domain == platform.DomainBusinessOperations && organization.ValidateV7() != nil {
			return verifiedCase{}, authority.ErrUnavailable
		}
		// The candidate was resolved from a live origin binding. Verification
		// requires that original actor, with the original organisation scope.
		ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(domain), ID: sourceAccount})
		ctx = requestcontext.WithOrganization(ctx, organization)

		var out struct {
			Data verifiedCase `json:"data"`
		}
		err := client.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/verifications/" + id.String()}, &out)
		return out.Data, err
	}, nil
}

func (c verifiedCase) matches(subject authority.WorkspaceCandidate) bool {
	if c.ID != subject.Verification || c.Status != "VERIFIED" {
		return false
	}
	switch subject.Origin {
	case authority.Owner:
		return c.Subject.ID == subject.SourceAccount && c.Type == "IDENTITY" && c.Subject.Type == "USER" &&
			c.Subject.Domain == string(platform.DomainIndividualOwner)
	case authority.Business:
		return c.Subject.ID == subject.Organization && c.Type == "BUSINESS" && c.Subject.Type == "BUSINESS" &&
			c.Subject.Domain == string(platform.DomainBusinessOperations)
	}
	return false
}

func mountWorkspaceImport(r chi.Router, rt *domainkit.Runtime, personal, enterprise caseReader) {
	s := API{store: authority.New(rt.Pool)}
	run := func(w http.ResponseWriter, r *http.Request) {
		session, _, ok := s.actor(w, r)
		if !ok {
			return
		}
		var in struct {
			Origin       authority.Origin `json:"origin"`
			Organization ids.ID           `json:"organisation_id,omitempty"`
		}
		if err := httpx.DecodeJSON(w, r, &in, 4<<10); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		read := personal
		switch in.Origin {
		case authority.Owner:
		case authority.Business:
			read = enterprise
		default:
			domainkit.Fail(w, r, apperrors.InvalidRequest("Select an origin."))
			return
		}
		if read == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Verification is unavailable."))
			return
		}
		workspace, err := s.importWorkspace(r.Context(), session, in.Origin, in.Organization, read)
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.PermissionDenied("Current verified workspace authority is required.")
		}
		if errors.Is(err, authority.ErrChooseCompany) {
			err = apperrors.Conflict("COMPANY_REQUIRED", "You belong to several companies. Name one with organisation_id.")
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		domainkit.Data(w, http.StatusOK, workspace)
	}
	r.With(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway)).
		Post(Prefix+"/workspaces/import-origin", run)
	r.With(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway)).
		Post(Prefix+"/workspaces/{id}/properties/import-origin", propertyImporter(s, personal, enterprise))
	r.With(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway)).
		Get(Prefix+"/workspaces/origins", s.workspaceSources)
	r.With(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway)).
		Get(Prefix+"/workspaces/{id}/properties/origins", s.propertySources)
}

func (s API) importWorkspace(ctx context.Context, session authority.Session, origin authority.Origin, organization ids.ID, read caseReader) (authority.Workspace, error) {
	c, err := s.store.WorkspaceCandidate(ctx, session, origin, organization)
	if err != nil {
		return authority.Workspace{}, err
	}
	verified, err := read(ctx, c.Verification, c.SourceAccount, c.Organization)
	if err != nil {
		return authority.Workspace{}, apperrors.Unavailable("Authoritative verification is unavailable.")
	}
	if !verified.matches(c) {
		return authority.Workspace{}, authority.ErrUnavailable
	}
	return s.store.ImportWorkspace(ctx, session, c, verified.Expires)
}

func propertyImporter(s API, personal, enterprise caseReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, workspace, ok := s.actor(w, r)
		if !ok {
			return
		}
		selected, err := ids.ParseV7(chi.URLParam(r, "id"))
		if err != nil || selected != workspace {
			domainkit.Fail(w, r, apperrors.PermissionDenied("Select this workspace before importing a property."))
			return
		}
		var in struct {
			Origin     authority.Origin `json:"origin"`
			PropertyID ids.ID           `json:"source_property_id"`
		}
		if err = httpx.DecodeJSON(w, r, &in, 4<<10); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		read := personal
		domain := platform.DomainIndividualOwner
		switch in.Origin {
		case authority.Owner:
		case authority.Business:
			read, domain = enterprise, platform.DomainBusinessOperations
		default:
			domainkit.Fail(w, r, apperrors.InvalidRequest("Select an origin."))
			return
		}
		if read == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Verification is unavailable."))
			return
		}
		c, err := s.store.PropertyCandidate(r.Context(), session, workspace, in.PropertyID, in.Origin)
		if err == nil {
			verified, readErr := read(r.Context(), c.Verification, c.SourceAccount, c.Organization)
			if readErr != nil {
				err = apperrors.Unavailable("Authoritative verification is unavailable.")
			} else if verified.ID != c.Verification || verified.Status != "VERIFIED" || verified.Type != "PROPERTY_AUTHORITY" ||
				verified.Subject.Type != "PROPERTY" || verified.Subject.Domain != string(domain) || verified.Subject.ID != c.SourceProperty {
				err = authority.ErrUnavailable
			} else {
				property, importErr := s.store.ImportProperty(r.Context(), session, workspace, c, verified.Expires)
				if importErr == nil {
					w.Header().Set("Cache-Control", "no-store")
					domainkit.Data(w, http.StatusOK, property)
					return
				}
				err = importErr
			}
		}
		if errors.Is(err, authority.ErrUnavailable) {
			err = apperrors.PermissionDenied("Current verified property authority is required.")
		}
		domainkit.Fail(w, r, err)
	}
}
