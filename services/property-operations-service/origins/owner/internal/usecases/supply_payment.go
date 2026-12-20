package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func (s *Service) supplyPayer(ctx context.Context, subj authz.Subject, id ids.ID, write bool) (domainkit.SupplyRecord, error) {
	var rec domainkit.SupplyRecord
	e := s.InTx(ctx, func(ctx context.Context) error {
		var e error
		rec, e = domainkit.LoadSupply(ctx, mustTx(ctx), accountOf(subj), id, false)
		if e != nil {
			return e
		}
		if _, e = s.authorize(ctx, subj, authz.Do(authz.CapOwnershipManage), rec.Order.Property); e != nil {
			return e
		}
		if write {
			if !s.stepUpFresh(subj) {
				return supplyDenied()
			}
			return s.supplyAuthority(ctx, rec, true)
		}
		return nil
	})
	return rec, e
}
func (s *Service) SupplyCheckout(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.SupplyCheckout) (domainkit.SupplyCheckoutResult, error) {
	rec, e := s.supplyPayer(ctx, subj, id, true)
	if e != nil {
		return domainkit.SupplyCheckoutResult{}, e
	}
	return rec.CheckoutSupply(withAccountActor(ctx, accountOf(subj)), s.SupplyPayments, platform.DomainIndividualOwner, s.SupplyEntity, in, s.now())
}
func (s *Service) BindSupplyCheckout(ctx context.Context, subj authz.Subject, id ids.ID, in domainkit.SupplyCheckout, p domainkit.SupplyCheckoutResult) (domainkit.SupplyCheckoutResult, error) {
	_, e := s.withSupply(ctx, subj, id, true, func(ctx context.Context, rec *domainkit.SupplyRecord) error {
		return rec.ApplySupplyPayment(in.Version, p.SupplyPayment)
	})
	return p, e
}
func (s *Service) SupplyPayment(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.SupplyPayment, error) {
	rec, e := s.supplyPayer(ctx, subj, id, false)
	if e != nil {
		return domainkit.SupplyPayment{}, e
	}
	return rec.ReadSupplyPayment(withAccountActor(ctx, accountOf(subj)), s.SupplyPayments, platform.DomainIndividualOwner, s.SupplyEntity)
}
