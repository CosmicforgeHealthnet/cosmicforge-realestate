package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (s *Service) SupplyVisit(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.SupplyVisit, error) {
	rec, e := s.supplyPayer(ctx, subj, id, true)
	if e != nil {
		return domainkit.SupplyVisit{}, e
	}
	return rec.Order.ReadVisit(withAccountActor(ctx, accountOf(subj)), s.Suppliers)
}

func (s *Service) SupplyVisitPhoto(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.SupplyVisitPhoto) (domainkit.VisitLink, error) {
	rec, e := s.supplyPayer(ctx, subj, id, true)
	if e != nil {
		return domainkit.VisitLink{}, e
	}
	return rec.Order.ReadVisitPhoto(withAccountActor(ctx, accountOf(subj)), s.Suppliers, in, s.now)
}

func (s *Service) DecideSupplyVisit(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.SupplyVisitCommand, key string) (domainkit.VisitReceipt, error) {
	rec, e := s.supplyPayer(ctx, subj, id, true)
	if e != nil {
		return domainkit.VisitReceipt{}, e
	}
	return rec.Order.DecideVisit(withAccountActor(ctx, accountOf(subj)), s.Suppliers, in, key)
}

func (s *Service) BindSupplyVisit(ctx context.Context, subj authz.Subject, id ids.ID, v domainkit.VisitReceipt) (domainkit.VisitReceipt, error) {
	_, e := s.withSupply(ctx, subj, id, true, func(ctx context.Context, rec *domainkit.SupplyRecord) error {
		if err := s.supplyAuthority(ctx, *rec, true); err != nil {
			return err
		}
		return rec.BindVisit(v)
	})
	return v, e
}
