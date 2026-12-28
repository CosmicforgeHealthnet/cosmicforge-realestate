package usecases

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalclient"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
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

// FinishProfessionalPayments completes payments whose owner closed the app.
func (s *Service) FinishProfessionalPayments(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return s.Professionals().Finish(ctx)
}
