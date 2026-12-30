package usecases

import (
	"context"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TakeOver gives a whole property to the buyer of a completed sale when both
// are people here. It runs the ordinary sale transfer, already reviewed by
// the platform on the buyer's claim, so managers, listings, shared passports
// and the seller's access end exactly as in a transfer the seller opened.
// The buyer's ownership starts as DRAFT and needs its own verification.
func (s *Service) TakeOver(ctx context.Context, h passport.Handover) (ids.ID, error) {
	tx, now := mustTx(ctx), s.now()
	p, err := s.q.GetPropertyForUpdate(ctx, tx, h.Property)
	if err != nil {
		return ids.Nil, err
	}
	if p.OwnerAccountID == h.Account {
		return ids.Nil, conflict("ALREADY_HOLDER", "This property is already in the buyer's own workspace.")
	}
	if p.Status != "ACTIVE" {
		return ids.Nil, conflict("PROPERTY_NOT_TRANSFERABLE", "The seller's record is "+p.Status+"; decide that first.")
	}
	rec, err := s.q.GetPrimaryOwnershipRecordForUpdate(ctx, tx, h.Property)
	if err != nil {
		return ids.Nil, err
	}
	to, err := s.verifiedEmail(ctx, h.Account)
	if err != nil {
		return ids.Nil, err
	}
	reason := "Completed purchase claimed by the buyer"
	c, err := s.q.InsertSaleChangeCase(ctx, tx, db.InsertSaleChangeCaseParams{ID: ids.New(), PropertyID: h.Property, FromRecordID: rec.ID, ToEmail: &to,
		RequestedByAccount: p.OwnerAccountID, Reason: &reason, SaleID: &h.Sale, CreatedAt: now})
	if isUnique(err, "ownership_change_cases_open_uniq") || isUnique(err, "ownership_change_cases_sale_uniq") {
		return ids.Nil, conflict("TRANSFER_ALREADY_OPEN", "The seller has an ownership change in progress for this property.")
	}
	if err != nil {
		return ids.Nil, err
	}
	if err = domain.OwnershipChange.RecordCreation(ctx, tx, c.ID, &h.Property, "OPEN", now); err != nil {
		return ids.Nil, err
	}
	if _, _, err = s.transition(ctx, domain.Ownership, rec.ID, lifecycle.Change{To: "TRANSFER_PENDING", Command: "purchase_claim"}); err != nil {
		return ids.Nil, err
	}
	if _, _, err = s.transition(ctx, domain.Property, h.Property, lifecycle.Change{To: "TRANSFER_PENDING", Command: "purchase_claim"}); err != nil {
		return ids.Nil, err
	}
	if err = s.afterTransferLock(ctx, h.Property); err != nil {
		return ids.Nil, err
	}
	if err = s.q.SetChangeCaseRecipient(ctx, tx, db.SetChangeCaseRecipientParams{ID: c.ID, ToAccountID: &h.Account, UpdatedAt: now}); err != nil {
		return ids.Nil, err
	}
	for _, state := range []string{"EVIDENCE_PENDING", "UNDER_REVIEW"} {
		if _, _, err = s.transition(ctx, domain.OwnershipChange, c.ID, lifecycle.Change{To: state, Command: "purchase_claim"}); err != nil {
			return ids.Nil, err
		}
	}
	reviewer := authz.Subject{Kind: authz.KindService, Service: platform.AdminService, ActorDomain: platform.DomainAdmin, ActorID: h.Reviewer}
	if _, err = s.DecideTransfer(ctx, reviewer, c.ID, AdminDecisionInput{Decision: "APPROVE", Note: &reason}); err != nil {
		return ids.Nil, err
	}
	return h.Property, s.buyers(ctx, h.Property, h)
}

// buyers records who bought and in what shares, and the documents the buyer
// agreed to reuse. Only the claiming buyer has access; the others are named
// until they claim their own share.
func (s *Service) buyers(ctx context.Context, property ids.ID, h passport.Handover) error {
	tx, now := mustTx(ctx), s.now()
	rec, err := s.q.GetPrimaryOwnershipRecordForUpdate(ctx, tx, property)
	if err != nil {
		return err
	}
	if h.Joint {
		if _, err = tx.Exec(ctx, `UPDATE ownership_records SET claim_type='JOINT',version=version+1,updated_at=$2 WHERE id=$1`, rec.ID, now); err != nil {
			return err
		}
	}
	for _, b := range h.Parties {
		if b.Claiming {
			_, err = tx.Exec(ctx, `UPDATE ownership_parties SET display_name=$3,share_bps=$4,updated_at=$5 WHERE ownership_record_id=$1 AND account_id=$2 AND party_role='OWNER' AND status='ACTIVE'`, rec.ID, h.Account, clip(b.Name), b.ShareBps, now)
		} else {
			_, err = s.q.InsertOwnershipParty(ctx, tx, db.InsertOwnershipPartyParams{ID: b.ID, OwnershipRecordID: rec.ID, PropertyID: property, PartyRole: "BENEFICIAL_OWNER",
				DisplayName: clip(b.Name), ShareBps: ptr(b.ShareBps), Capabilities: []string{}, Status: "ACTIVE", ValidFrom: &now, CreatedAt: now})
		}
		if err != nil {
			return err
		}
	}
	for _, m := range h.Evidence {
		if _, err = s.q.InsertAuthorityDocument(ctx, tx, db.InsertAuthorityDocumentParams{ID: ids.New(), OwnershipRecordID: rec.ID, PropertyID: property, MediaID: m,
			DocumentType: "PURCHASE_EVIDENCE", MediaStatus: "READY", UploadedByAccount: h.Account, CreatedAt: now}); err != nil && !isNoRows(err) {
			return err
		}
	}
	return s.propertyHistory(ctx, property, "PURCHASE_CLAIMED", "The buyer of a completed purchase received this property", "sale_transaction", h.Sale)
}

func clip(name string) string {
	if r := []rune(strings.TrimSpace(name)); len(r) > 160 {
		return string(r[:160])
	}
	return strings.TrimSpace(name)
}

// Release ends the seller's record of a place that goes to a company or is
// one unit of a larger property, and returns what the buyer's record starts
// from. Open business stops it: nobody's tenancy or booking is cut off.
func (s *Service) Release(ctx context.Context, h passport.Handover) (passport.Asset, error) {
	var a passport.Asset
	tx, now := mustTx(ctx), s.now()
	p, err := s.q.GetPropertyForUpdate(ctx, tx, h.Property)
	if err != nil {
		return a, err
	}
	a = passport.Asset{Category: p.Category, Type: p.PropertyType, Title: p.Title, Bedrooms: p.Bedrooms, Bathrooms: p.Bathrooms, FloorSqm: p.FloorAreaSqm, YearBuilt: p.YearBuilt}
	var area *string
	if err = tx.QueryRow(ctx, `SELECT line1,city,state_region,country_code,area_label,latitude,longitude FROM property_addresses WHERE property_id=$1`, h.Property).
		Scan(&a.Line1, &a.City, &a.State, &a.Country, &area, &a.Latitude, &a.Longitude); err != nil {
		return a, err
	}
	a.Area = deref(area)
	if h.Unit != nil {
		var label, status string
		if err = tx.QueryRow(ctx, `SELECT label,status,bedrooms,bathrooms,floor_area_sqm FROM property_units WHERE id=$1 AND property_id=$2 FOR UPDATE`, *h.Unit, h.Property).
			Scan(&label, &status, &a.Bedrooms, &a.Bathrooms, &a.FloorSqm); err != nil {
			return a, err
		}
		if status != "ACTIVE" {
			return a, conflict("UNIT_NOT_TRANSFERABLE", "The seller's record of this unit is no longer active.")
		}
		children, err := s.q.CountActiveChildUnits(ctx, tx, h.Unit)
		if err != nil {
			return a, err
		}
		if children > 0 {
			return a, conflict("UNIT_HAS_CHILDREN", "The seller must archive the unit's own child units first.")
		}
		if err = s.withdrawListings(ctx, h.Property, h.Unit); err != nil {
			return a, err
		}
		for _, c := range unitArchiveChecks {
			var busy bool
			if err = tx.QueryRow(ctx, c.sql, *h.Unit).Scan(&busy); err != nil {
				return a, err
			}
			if busy {
				return a, conflict("HOLDER_HAS_ACTIVE_BUSINESS", "The unit has an active "+c.name+" at the seller.")
			}
		}
		if _, err = tx.Exec(ctx, `UPDATE property_units SET status='ARCHIVED',version=version+1,updated_at=$2 WHERE id=$1`, *h.Unit, now); err != nil {
			return a, err
		}
		a.Unit, a.Line1, a.Title = true, clipTo(label+", "+a.Line1, 200), clipTo(label+", "+a.Title, 160)
		return a, s.propertyHistory(ctx, h.Property, "UNIT_SOLD", "Unit "+label+" went to its buyer", "property_unit", *h.Unit)
	}
	if p.Status != "ACTIVE" {
		return a, conflict("PROPERTY_NOT_TRANSFERABLE", "The seller's record is "+p.Status+"; decide that first.")
	}
	if a.Parcels, err = s.parcelsOf(ctx, h.Property); err != nil {
		return a, err
	}
	for _, hook := range ownerChangedHooks {
		if err = hook(s, ctx, h.Property, p.OwnerAccountID, ids.Nil); err != nil {
			return a, err
		}
	}
	blockers, err := s.archiveBlockers(ctx, h.Property)
	if err != nil {
		return a, err
	}
	if len(blockers) > 0 {
		return a, conflict("HOLDER_HAS_ACTIVE_BUSINESS", "The seller's record has active business: "+strings.Join(blockers, ", ")+".")
	}
	if _, _, err = s.transition(ctx, domain.Property, h.Property, lifecycle.Change{To: "ARCHIVED", Command: "purchase_claim", Reason: "SOLD"}); err != nil {
		return a, err
	}
	if p, err = s.q.GetProperty(ctx, tx, h.Property); err != nil {
		return a, err
	}
	if err = s.propertyHistory(ctx, h.Property, "PROPERTY_SOLD", "The property went to its buyer", "sale_transaction", h.Sale); err != nil {
		return a, err
	}
	return a, s.emitProperty(ctx, "property.updated.v1", p, []string{"status"})
}

func clipTo(v string, n int) string {
	if r := []rune(v); len(r) > n {
		return string(r[:n])
	}
	return v
}

func (s *Service) withdrawListings(ctx context.Context, property ids.ID, unit *ids.ID) error {
	live, err := s.q.LiveListingsForProperty(ctx, mustTx(ctx), property)
	if err != nil {
		return err
	}
	for _, l := range live {
		if unit == nil || l.UnitID != nil && *l.UnitID == *unit {
			if err = s.closeListingTx(ctx, l, "WITHDRAWN", "SYSTEM", "SOLD"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) parcelsOf(ctx context.Context, property ids.ID) ([]passport.AssetParcel, error) {
	rows, err := mustTx(ctx).Query(ctx, `SELECT parcel_ref,area_sqm FROM land_parcels WHERE property_id=$1 AND status='ACTIVE' ORDER BY id`, property)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []passport.AssetParcel
	for rows.Next() {
		var p passport.AssetParcel
		if err = rows.Scan(&p.Reference, &p.AreaSqm); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Receive opens the buyer's own record of a place that came from a company
// or was one unit of a larger property.
func (s *Service) Receive(ctx context.Context, h passport.Handover, a passport.Asset) (ids.ID, error) {
	in := CreatePropertyInput{Category: a.Category, PropertyType: a.Type, Title: a.Title, Bedrooms: a.Bedrooms, Bathrooms: a.Bathrooms, FloorAreaSqm: a.FloorSqm, YearBuilt: a.YearBuilt,
		Address: AddressInput{Line1: a.Line1, City: a.City, StateRegion: a.State, CountryCode: a.Country, Latitude: a.Latitude, Longitude: a.Longitude}}
	if a.Area != "" {
		in.Address.AreaLabel = &a.Area
	}
	if h.Joint {
		in.ClaimType = "JOINT"
	}
	p, err := s.createPropertyTx(ctx, h.Account, in, nil)
	if err != nil {
		return ids.Nil, err
	}
	for _, x := range a.Parcels {
		if _, err = s.q.InsertParcel(ctx, mustTx(ctx), db.InsertParcelParams{ID: ids.New(), PropertyID: p.ID, ParcelRef: x.Reference, AreaSqm: x.AreaSqm, CreatedAt: s.now()}); err != nil {
			return ids.Nil, err
		}
	}
	return p.ID, s.buyers(ctx, p.ID, h)
}

// JoinOwner gives a named co-buyer, who now claimed too, access to the
// property that another buyer already holds.
func (s *Service) JoinOwner(ctx context.Context, property, account, party ids.ID, name string) error {
	now := s.now()
	tag, err := mustTx(ctx).Exec(ctx, `UPDATE ownership_parties p SET party_role='CO_OWNER',account_id=$3,display_name=$4,updated_at=$5
 FROM ownership_records r WHERE p.id=$2 AND p.property_id=$1 AND p.status='ACTIVE' AND p.account_id IS NULL AND r.id=p.ownership_record_id AND r.is_primary`, property, party, account, clip(name), now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return conflict("SHARE_NOT_FOUND", "This share is no longer part of the current ownership record.")
	}
	return s.propertyHistory(ctx, property, "CO_OWNER_JOINED", "A joint buyer received access to their share", "ownership_party", party)
}
