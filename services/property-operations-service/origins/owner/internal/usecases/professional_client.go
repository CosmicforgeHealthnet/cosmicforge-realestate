package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// Professionals serves the owner's own work with Professional Services.
// Both that service and Payment are called as this origin.
func (s *Service) Professionals() professionalclient.Gateway {
	g := professionalclient.Gateway{Payment: s.SupplyPayments, Now: s.now, Wallet: func(p professionalclient.Party) (professionalclient.Wallet, error) {
		return professionalclient.Wallet{Role: "OWNER", PayerType: "OWNER", Kind: "PERSON", LegalEntity: s.SupplyEntity, Reference: "owner-registration:" + p.Account.String(), Holder: p.Account}, nil
	}}
	if s.Projects != nil {
		g.Professionals = s.Projects
	}
	return g
}

// ProfessionalParty names the signed-in owner. Binding the owner or paying
// needs a recent second factor; everything but reading an active account.
func (s *Service) ProfessionalParty(ctx context.Context, subj authz.Subject, k professionalclient.Kind) (professionalclient.Party, error) {
	p := professionalclient.Party{Domain: platform.DomainIndividualOwner}
	actor, ok := requestcontext.ActorFrom(ctx)
	if subj.Kind != authz.KindOwnerSession || !ok {
		return p, apperrors.AuthenticationRequired()
	}
	p.Account = actor.ID
	if k == professionalclient.Read {
		return p, nil
	}
	err := s.Pool.QueryRow(ctx, "SELECT email FROM owner_accounts WHERE account_id=$1 AND status='ACTIVE'", p.Account).Scan(&p.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperrors.PermissionDenied("An active owner account is required.")
	}
	if err == nil && (k == professionalclient.Commit || k == professionalclient.Pay) && !s.stepUpFresh(subj) {
		err = apperrors.New(http.StatusForbidden, "STEP_UP_REQUIRED", "Recent re-authentication is required for this operation.")
	}
	return p, err
}

// ProveProfessionalClaims refuses work about a property, project or sale that
// the owner may not commission. It answers as if the record did not exist.
func (s *Service) ProveProfessionalClaims(ctx context.Context, subj authz.Subject, c professionalclient.Claims) error {
	about := []*ids.ID{c.Property}
	for _, x := range []struct {
		id    *ids.ID
		query string
	}{{c.Project, "SELECT property_id FROM owner_project_authorizations WHERE project_id=$1 AND state<>'REVOKED'"}, {c.Sale, "SELECT property_id FROM sale_transactions WHERE id=$1"}} {
		if x.id == nil {
			continue
		}
		var property ids.ID
		err := s.Pool.QueryRow(ctx, x.query, *x.id).Scan(&property)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !professionalclient.About(&property, c.Property) {
			return apperrors.NotFound("PROPERTY_NOT_FOUND", "The project or sale was not found for this property.")
		}
		if err != nil {
			return err
		}
		about = append(about, &property)
	}
	for _, property := range about {
		if property == nil {
			continue
		}
		if _, err := s.authorize(ctx, subj, authz.Do(authz.CapProfessionals), *property); err != nil {
			return err
		}
	}
	return nil
}

// ManagedProfessionalProperty binds an owner enquiry to an active, delegated
// assignment. Normal account and step-up checks still apply to acceptance.
func (s *Service) ManagedProfessionalProperty(ctx context.Context, subj authz.Subject, owner, assignment ids.ID) (ids.ID, error) {
	hidden := apperrors.NotFound("ASSIGNMENT_NOT_FOUND", "Manager assignment not found.")
	if subj.Kind != authz.KindOwnerSession || owner.IsZero() || accountOf(subj) != owner {
		return ids.Nil, hidden
	}
	var property, manager ids.ID
	err := s.Pool.QueryRow(ctx, `SELECT a.property_id,a.manager_ref_id FROM manager_assignments a
	JOIN properties p ON p.id=a.property_id AND p.status='ACTIVE' AND p.owner_account_id=$2
	JOIN owner_accounts u ON u.account_id=p.owner_account_id AND u.status='ACTIVE'
	WHERE a.id=$1 AND a.manager_domain='property-manager' AND a.created_by_account=$2`, assignment, owner).Scan(&property, &manager)
	if errors.Is(err, pgx.ErrNoRows) {
		return ids.Nil, hidden
	}
	if err != nil {
		return ids.Nil, err
	}
	_, permission, err := s.liveManagerAssignment(ctx, s.Pool, manager, assignment, property)
	if err != nil {
		return ids.Nil, err
	}
	if !slices.Contains(permission.Capabilities, string(authz.CapProfessionals)) {
		return ids.Nil, hidden
	}
	if _, err = s.authorize(ctx, subj, authz.Do(authz.CapProfessionals), property); err != nil {
		return ids.Nil, err
	}
	return property, nil
}

// FinishProfessionalPayments completes payments whose owner closed the app.
func (s *Service) FinishProfessionalPayments(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return s.Professionals().Finish(ctx)
}
