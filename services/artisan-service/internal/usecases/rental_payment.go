package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (s *svc) rentalBacking(ctx context.Context, b rentalRecord, id ids.ID) (domainkit.RentalBacking, error) {
	var response struct{ Data domainkit.RentalBacking }
	if s.payment == nil {
		return response.Data, apperrors.Unavailable("Payment readback unavailable.")
	}
	if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/rental-backing/" + id.String()}, &response); e != nil {
		return response.Data, httpx.ToAppError(e)
	}
	d := response.Data
	if d.Quote != id || d.Business != "rental:"+b.ID.String() || d.Buyer != b.Buyer || d.Digest != b.Digest || d.Currency != b.Terms.Currency || d.Rent != b.Terms.Rent || d.Deposit != b.Terms.Deposit || d.Refund < 0 || d.Refund > d.Deposit {
		return d, rentalConflict()
	}
	return d, nil
}
