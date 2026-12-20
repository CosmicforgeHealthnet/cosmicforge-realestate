package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (s *Service) SupplyFeedback(ctx context.Context, subj authz.Subject, id ids.ID, in *domainkit.SupplyFeedbackInput, key string) (domainkit.SupplyFeedbackReceipt, error) {
	rec, err := s.supplyPayer(ctx, subj, id, true)
	if err != nil {
		return domainkit.SupplyFeedbackReceipt{}, err
	}
	var email string
	if in != nil {
		account, err := s.GetAccount(ctx, subj)
		if err != nil {
			return domainkit.SupplyFeedbackReceipt{}, err
		}
		email = account.Email
	}
	return rec.Order.VisitFeedback(withAccountActor(ctx, accountOf(subj)), s.Suppliers, in, email, key)
}

func (s *Service) BindSupplyFeedback(ctx context.Context, subj authz.Subject, id ids.ID, out domainkit.SupplyFeedbackReceipt) (domainkit.SupplyFeedbackReceipt, error) {
	rec, err := s.supplyPayer(ctx, subj, id, true)
	if err != nil {
		return domainkit.SupplyFeedbackReceipt{}, err
	}
	p := rec.Order.Provider
	if p == nil || p.Booking == nil || out.Booking != *p.Booking || out.Request != p.ID || out.Command != rec.Order.ID || out.Digest != rec.Order.Digest || len(out.Items) != 1 {
		return domainkit.SupplyFeedbackReceipt{}, domainkit.SupplyConflict()
	}
	return out, nil
}
