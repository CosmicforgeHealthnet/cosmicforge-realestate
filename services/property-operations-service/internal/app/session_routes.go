package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/sessions"
)

func Configure(rt *domainkit.Runtime) (domainkit.App, error) {
	var source *auth.Verifier
	if rt.Cfg.Loader != nil && rt.Cfg.TokenKey.Valid() {
		raw := rt.Cfg.Loader.Secret("PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS", false).Reveal()
		if err := rt.Cfg.Loader.Err(); err != nil {
			return domainkit.App{}, err
		}
		if raw != "" {
			var specs []auth.TrustedIssuerSpec
			if json.Unmarshal([]byte(raw), &specs) != nil || len(specs) == 0 {
				return domainkit.App{}, fmt.Errorf("invalid Property Operations origin issuer configuration")
			}
			for _, spec := range specs {
				if (spec.Domain != platform.DomainIndividualOwner && spec.Domain != platform.DomainBusinessOperations) ||
					spec.JWKSURL != "" || len(spec.Keys) == 0 {
					return domainkit.App{}, fmt.Errorf("origin exchange requires pinned Owner or Business issuer keys")
				}
			}
			trusted, err := auth.ParseTrustedIssuers([]byte(raw), nil)
			if err != nil {
				return domainkit.App{}, err
			}
			source, err = auth.NewVerifier(auth.VerifierConfig{Issuers: trusted, Now: rt.Now})
			if err != nil {
				return domainkit.App{}, err
			}
		}
	}
	api := newAPI(rt, source)
	a := api.app(rt)
	if a.Raw != nil {
		client, err := professionals(rt)
		if err != nil {
			return domainkit.App{}, err
		}
		canonical := a.Raw
		a.Raw = func(r chi.Router) {
			canonical(r)
			mountPassports(r, rt, client)
		}
	}
	return bindOrigins(rt, a, false, api)
}

type originProofRequest struct {
	Origin        authority.Origin `json:"origin"`
	AccessToken   string           `json:"access_token"`
	CreateAccount bool             `json:"create_account,omitempty"`
	Consent       bool             `json:"consent,omitempty"`
}

func (s API) proof(r *http.Request, in originProofRequest) (authority.OriginProof, error) {
	if s.originTokens == nil {
		return authority.OriginProof{}, apperrors.Unavailable("Origin exchange is unavailable.")
	}
	expected := platform.DomainIndividualOwner
	switch in.Origin {
	case authority.Business:
		expected = platform.DomainBusinessOperations
	case authority.Owner:
	default:
		return authority.OriginProof{}, apperrors.InvalidToken()
	}
	p, err := s.originTokens.Verify(r.Context(), in.AccessToken)
	if err != nil || p.Domain != expected || p.SessionID.IsZero() {
		return authority.OriginProof{}, apperrors.InvalidToken()
	}
	jti, err := ids.ParseV7(p.TokenID)
	if err != nil {
		return authority.OriginProof{}, apperrors.InvalidToken()
	}
	return authority.OriginProof{Origin: in.Origin, AccountID: p.ActorID, SessionID: p.SessionID,
		WorkspaceID: p.OrganizationID, TokenID: jti, ExpiresAt: p.ExpiresAt}, nil
}

func (s API) exchange(w http.ResponseWriter, r *http.Request) {
	var in originProofRequest
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	proof, err := s.proof(r, in)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	issued, err := s.store.Exchange(r.Context(), proof, s.sessionLifetime, in.CreateAccount)
	s.sessionResponse(w, r, issued, err)
}

func (s API) linkOrigin(w http.ResponseWriter, r *http.Request) {
	session, _, ok := s.actor(w, r)
	if !ok {
		return
	}
	var in originProofRequest
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if !in.Consent || in.CreateAccount {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Account linking requires explicit consent."))
		return
	}
	proof, err := s.proof(r, in)
	if err == nil {
		err = s.store.Link(r.Context(), session, proof)
	}
	if errors.Is(err, authority.ErrUnavailable) {
		err = apperrors.PermissionDenied("Origin account could not be linked.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (s API) refresh(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 16<<10); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	issued, err := s.sessions.Refresh(r.Context(), in.RefreshToken)
	s.sessionResponse(w, r, issued, err)
}

func (s API) logout(w http.ResponseWriter, r *http.Request) {
	session, _, ok := s.actor(w, r)
	if !ok {
		return
	}
	if err := s.sessions.Revoke(r.Context(), session.SessionID, sessions.ReasonLogout); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s API) sessionResponse(w http.ResponseWriter, r *http.Request, issued sessions.Issued, err error) {
	if err != nil {
		for _, denied := range []error{authority.ErrUnavailable, sessions.ErrInvalidToken, sessions.ErrSessionExpired, sessions.ErrSessionRevoked, sessions.ErrTokenReuse} {
			if errors.Is(err, denied) {
				err = apperrors.InvalidToken()
				break
			}
		}
		domainkit.Fail(w, r, err)
		return
	}
	view, err := s.tokens(issued)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, view)
}

func (s API) tokens(issued sessions.Issued) (domainkit.Tokens, error) {
	access, claims, err := s.issuer.Issue(auth.IssueRequest{Subject: issued.Session.Subject, SessionID: issued.Session.ID})
	if err != nil {
		return domainkit.Tokens{}, err
	}
	return domainkit.Tokens{
		AccountID: issued.Session.Subject, SessionID: issued.Session.ID, AccessToken: access,
		AccessExpiresAt: claims.ExpiresAt.Time(), RefreshToken: issued.RawToken, RefreshExpiresAt: issued.TokenExpiresAt,
		TokenType: "Bearer",
	}, nil
}

func originSessionLifetime(configured time.Duration) time.Duration {
	const maximum = 8 * time.Hour
	if configured <= 0 || configured > maximum {
		return maximum
	}
	return configured
}
