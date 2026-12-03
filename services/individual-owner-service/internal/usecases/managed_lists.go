package usecases

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/individual-owner-service/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
)

// Property-scoped lists for a delegated manager. Each authorizes the same
// capability the single-record read needs, on the property, under the
// owner's live policy (a revoked or expired assignment, or another property,
// is refused); the rows are the owner's own records, never a copy.

// ManagerListListings lists a property's listings (listing.manage).
func (s *Service) ManagerListListings(ctx context.Context, subj authz.Subject, propertyID ids.ID, status, cursor string, limit int) (pagination.Response[ListingView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapListingManage), propertyID); err != nil {
		return pagination.Response[ListingView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ListingView]{}, err
	}
	rows, err := s.q.ListListingsByProperty(ctx, s.dbq(ctx), db.ListListingsByPropertyParams{PropertyID: propertyID, Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ListingView]{}, err
	}
	out := make([]ListingView, 0, len(rows))
	for _, r := range rows {
		v, err := s.listingView(ctx, r)
		if err != nil {
			return pagination.Response[ListingView]{}, err
		}
		out = append(out, v)
	}
	return pagination.Build(out, limit, func(v ListingView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ManagerListViewings lists a property's viewings (viewings.manage).
func (s *Service) ManagerListViewings(ctx context.Context, subj authz.Subject, propertyID, listingID ids.ID, status, cursor string, limit int) (pagination.Response[ViewingView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapViewingsManage), propertyID); err != nil {
		return pagination.Response[ViewingView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ViewingView]{}, err
	}
	rows, err := s.q.ListViewingsByProperty(ctx, s.dbq(ctx), db.ListViewingsByPropertyParams{PropertyID: propertyID, ListingID: idp(listingID), Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ViewingView]{}, err
	}
	out := make([]ViewingView, 0, len(rows))
	for _, r := range rows {
		v, err := s.viewingView(ctx, r)
		if err != nil {
			return pagination.Response[ViewingView]{}, err
		}
		out = append(out, v)
	}
	return pagination.Build(out, limit, func(v ViewingView) any { return timeCursor{At: v.StartsAt, ID: v.ID} })
}

// ManagerListApplications lists a property's applications (applications.review).
func (s *Service) ManagerListApplications(ctx context.Context, subj authz.Subject, propertyID, listingID ids.ID, status, cursor string, limit int) (pagination.Response[ApplicationView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapApplicationReview), propertyID); err != nil {
		return pagination.Response[ApplicationView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ApplicationView]{}, err
	}
	rows, err := s.q.ListApplicationsByProperty(ctx, s.dbq(ctx), db.ListApplicationsByPropertyParams{PropertyID: propertyID, ListingID: idp(listingID), Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[ApplicationView]{}, err
	}
	out := make([]ApplicationView, 0, len(rows))
	for _, r := range rows {
		v, err := s.applicationView(ctx, r)
		if err != nil {
			return pagination.Response[ApplicationView]{}, err
		}
		out = append(out, v)
	}
	return pagination.Build(out, limit, func(v ApplicationView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ManagerListMaintenance lists a property's maintenance requests (maintenance.request).
func (s *Service) ManagerListMaintenance(ctx context.Context, subj authz.Subject, propertyID ids.ID, status, cursor string, limit int) (pagination.Response[MaintenanceView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapMaintenanceReq), propertyID); err != nil {
		return pagination.Response[MaintenanceView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[MaintenanceView]{}, err
	}
	rows, err := s.q.ListMaintenanceByProperty(ctx, s.dbq(ctx), db.ListMaintenanceByPropertyParams{PropertyID: propertyID, Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[MaintenanceView]{}, err
	}
	out := make([]MaintenanceView, 0, len(rows))
	for _, r := range rows {
		out = append(out, maintenanceBase(r))
	}
	return pagination.Build(out, limit, func(v MaintenanceView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ManagerListTenancies lists a property's tenancies (tenancy.manage).
func (s *Service) ManagerListTenancies(ctx context.Context, subj authz.Subject, propertyID ids.ID, status, cursor string, limit int) (pagination.Response[TenancyView], error) {
	if _, err := s.authorize(ctx, subj, authz.Do(authz.CapTenancyManage), propertyID); err != nil {
		return pagination.Response[TenancyView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[TenancyView]{}, err
	}
	rows, err := s.q.ListTenanciesByProperty(ctx, s.dbq(ctx), db.ListTenanciesByPropertyParams{PropertyID: propertyID, Status: strp(status), CursorAt: at, CursorID: cid, MaxRows: int32(limit + 1)})
	if err != nil {
		return pagination.Response[TenancyView]{}, err
	}
	out := make([]TenancyView, 0, len(rows))
	for _, r := range rows {
		out = append(out, tenancyBase(r))
	}
	return pagination.Build(out, limit, func(v TenancyView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}

// ObligationView is a rent or deposit obligation as a delegated manager sees
// it: amounts and the state read back from payment-service, never the
// payer's payment details.
type ObligationView struct {
	ID                ids.ID    `json:"id"`
	Kind              string    `json:"kind"`
	TenancyID         ids.ID    `json:"tenancy_id"`
	DueDate           *string   `json:"due_date"`
	AmountMinor       int64     `json:"amount_minor"`
	SettledMinor      int64     `json:"settled_minor" doc:"Paid (rent) or funded (deposit) minor units, as read back from payment-service"`
	RefundedMinor     int64     `json:"refunded_minor"`
	Currency          string    `json:"currency"`
	Status            string    `json:"status"`
	PaymentReadback   *string   `json:"payment_readback" doc:"The last payment status read back from payment-service, if any"`
	PlatformCollected bool      `json:"platform_collected"`
	CreatedAt         time.Time `json:"created_at"`
}

// ManagerListObligations lists a property's rent obligations and deposits
// for a manager holding rent.view on it (PM J08 readback).
func (s *Service) ManagerListObligations(ctx context.Context, subj authz.Subject, propertyID ids.ID, kind, status, cursor string, limit int) (pagination.Response[ObligationView], error) {
	if _, err := s.authorize(ctx, subj, authz.Read(authz.CapRentView), propertyID); err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	at, cid, err := decodeTimeCursor(cursor)
	if err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	q := `SELECT id,kind,tenancy_id,due_date::text,amount_minor,paid_minor,refunded_minor,currency,status,last_payment_status,payment_intent_ref IS NOT NULL,created_at FROM rent_obligations`
	if kind == "deposit" {
		q = `SELECT id,'DEPOSIT',tenancy_id,NULL::text,amount_minor,funded_minor,0::bigint,currency,status,last_payment_status,payment_intent_ref IS NOT NULL,created_at FROM deposit_obligations`
	}
	rows, err := s.dbq(ctx).Query(ctx, q+` WHERE property_id=$1 AND ($2::text IS NULL OR status=$2) AND ($3::timestamptz IS NULL OR (created_at,id)<($3,$4)) ORDER BY created_at DESC,id DESC LIMIT $5`,
		propertyID, strp(status), at, cid, limit+1)
	if err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	defer rows.Close()
	out := []ObligationView{}
	for rows.Next() {
		var v ObligationView
		if err = rows.Scan(&v.ID, &v.Kind, &v.TenancyID, &v.DueDate, &v.AmountMinor, &v.SettledMinor, &v.RefundedMinor, &v.Currency, &v.Status, &v.PaymentReadback, &v.PlatformCollected, &v.CreatedAt); err != nil {
			return pagination.Response[ObligationView]{}, err
		}
		out = append(out, v)
	}
	if err = rows.Err(); err != nil {
		return pagination.Response[ObligationView]{}, err
	}
	return pagination.Build(out, limit, func(v ObligationView) any { return timeCursor{At: v.CreatedAt, ID: v.ID} })
}
