package usecases

import (
	"context"
	"errors"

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
	var i domainkit.SupplyInvoice
	var source string
	payer, digest, business := b.Buyer, b.Digest, "rental:"+b.ID.String()
	if b.Buyer == b.ID {
		err := s.rt.Pool.QueryRow(ctx, "SELECT payer_ref,source_domain,invoice FROM managed_rental_invoices WHERE rental_id=$1", b.ID).Scan(&payer, &source, &i)
		if err != nil {
			return response.Data, managedError(err)
		}
		if i.Rental == nil || i.Order != b.ID || i.Command != id || i.Rental.Agreement != b.Digest || i.ComputeDigest() != i.Digest {
			return response.Data, rentalConflict()
		}
		digest, business = i.Digest, "property-rental:"+b.ID.String()
	}
	if e := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/rental-backing/" + id.String()}, &response); e != nil {
		// Before source checkout only Payment's explicit absence, never an
		// outage or generic 404, is evidence that this invoice has no quote.
		var remote *httpx.RemoteError
		if b.Buyer == b.ID && b.State == "PAYMENT_PENDING" && errors.As(e, &remote) && remote.Status == 404 && remote.Code == "RENTAL_BACKING_NOT_FOUND" {
			response.Data.State = "UNATTEMPTED"
			if !s.rt.Now().Before(i.Expires) {
				response.Data.State = "EXPIRED"
			}
			return response.Data, nil
		}
		return response.Data, httpx.ToAppError(e)
	}
	d := response.Data
	if d.Quote != id || d.Business != business || d.Buyer != payer || d.Source != source || source != "" && d.Agreement != b.Digest || d.Digest != digest || d.Currency != b.Terms.Currency || d.Rent != b.Terms.Rent || d.Deposit != b.Terms.Deposit || d.Refund < 0 || d.Refund > d.Deposit {
		return d, rentalConflict()
	}
	return d, nil
}
