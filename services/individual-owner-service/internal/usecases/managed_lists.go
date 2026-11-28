package usecases

import (
	"context"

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
