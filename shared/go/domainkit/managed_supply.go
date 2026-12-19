package domainkit

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

const (
	ManagedPurchase = "SUPPLY_PURCHASE"
	ManagedService  = "SUPPLY_SERVICE"
	ManagedRental   = "SUPPLY_RENTAL"
	ManagedReturn   = "SUPPLY_RETURN"
)

func ManagedAction(action string) bool {
	switch action {
	case ManagedPurchase, ManagedService, ManagedRental, ManagedReturn:
		return true
	}
	return false
}

// ManagedTerms is the canonical payload of a PM approval and command.
// A service request conveys scope and region only. Entry still needs a
// separate grant, even when the approved spending limit is sufficient.
type ManagedTerms struct {
	WholesaleBook *ids.ID         `json:"wholesale_price_book_id,omitempty"`
	ProjectHire   *ProjectHireRef `json:"project_hire,omitempty"`
	RentalDeposit int64           `json:"rental_deposit_minor,omitempty"`
	RentalTax     int64           `json:"rental_tax_minor,omitempty"`
	RFQ           *SupplyAwardRef `json:"rfq,omitempty"`
	Claim         string          `json:"claim_kind,omitempty"`
	Delivery      string          `json:"delivery_digest,omitempty"`
	Tax           int64           `json:"goods_tax_minor,omitempty"`
	PropertyType  string          `json:"property_type,omitempty"`
	SourceVersion int64           `json:"source_version"`
	UnitID        *ids.ID         `json:"unit_id,omitempty"`
	Listing       ids.ID          `json:"listing_id"`
	Revision      int64           `json:"listing_version"`
	Amount        int64           `json:"amount_minor"`
	Currency      string          `json:"currency"`
	Deadline      time.Time       `json:"deadline"`
	Variant       *ids.ID         `json:"variant_id,omitempty"`
	Unit          string          `json:"unit,omitempty"`
	Quantity      string          `json:"quantity,omitempty"`
	Region        string          `json:"region,omitempty"`
	Scope         string          `json:"scope,omitempty"`
	Start         *time.Time      `json:"starts_at,omitempty"`
	Duration      int             `json:"duration_units,omitempty"`
	Original      *ids.ID         `json:"original_command_id,omitempty"`
}

func ParseManagedTerms(action string, payload map[string]any, now time.Time) (ManagedTerms, bool) {
	var t ManagedTerms
	raw, e := json.Marshal(payload)
	if e != nil {
		return t, false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&t) != nil || t.SourceVersion < 1 || t.Listing.ValidateV7() != nil || t.Revision < 1 || t.Currency != "NGN" || t.Amount < 0 || t.Amount > 9000000000000000 || !t.Deadline.After(now) || t.Deadline.After(now.AddDate(0, 0, 30)) || t.UnitID != nil && t.UnitID.ValidateV7() != nil {
		return t, false
	}
	if t.RentalTax < 0 || t.RentalDeposit < 0 || (t.RentalTax != 0 || t.RentalDeposit != 0) && (action != ManagedRental || t.RentalDeposit >= t.Amount || t.RentalTax >= t.Amount-t.RentalDeposit) {
		return t, false
	}
	if t.Tax < 0 || t.Tax > 0 && (action != ManagedPurchase || t.Tax >= t.Amount) {
		return t, false
	}
	if t.ProjectHire != nil && (action != ManagedRental || t.UnitID != nil || !t.ProjectHire.valid()) {
		return t, false
	}
	if t.WholesaleBook != nil && (action != ManagedPurchase || t.RFQ != nil || t.WholesaleBook.ValidateV7() != nil) {
		return t, false
	}
	if t.RFQ != nil && (action != ManagedPurchase || !t.RFQ.Valid()) {
		return t, false
	}
	if t.Claim != "" || t.Delivery != "" {
		if action != ManagedReturn || (t.Claim != "RETURN" && t.Claim != "WARRANTY") || len(t.Delivery) != 64 || strings.Trim(t.Delivery, "0123456789abcdef") != "" {
			return t, false
		}
	}
	if action != ManagedReturn && (t.Amount == 0 || t.Original != nil) {
		return t, false
	}
	if action != ManagedService && t.PropertyType != "" {
		return t, false
	}
	hasStock := t.Variant != nil || t.Quantity != "" || t.Unit != ""
	hasDate := t.Start != nil || t.Duration != 0
	described := len(strings.TrimSpace(t.Scope)) >= 5 && len(t.Scope) <= 500
	switch action {
	case ManagedPurchase:
		return t, !hasDate && t.Region == "" && t.Scope == "" && t.Variant != nil && t.Variant.ValidateV7() == nil && ValidStockQuantity(t.Quantity, t.Unit)
	case ManagedService:
		return t, !hasStock && !hasDate && described && len(t.PropertyType) >= 2 && len(t.PropertyType) <= 50 && len(t.Region) >= 2 && len(t.Region) <= 32
	case ManagedRental:
		return t, !hasStock && t.Region == "" && t.Scope == "" && t.Start != nil && t.Start.After(t.Deadline) && t.Start.Before(now.AddDate(1, 0, 0)) && t.Duration > 0 && t.Duration <= 8760
	case ManagedReturn:
		return t, !hasStock && !hasDate && t.Region == "" && t.Amount == 0 && t.Original != nil && t.Original.ValidateV7() == nil && described
	}
	return t, false
}

// ManagedGrant comes exclusively from signed readback of a source receipt.
// The source binds its own assignment, property, manager, approval and actor.
type ManagedGrant struct {
	RentalAuthority *SupplyRentalAuthority `json:"rental_authority,omitempty"`
	Origin          *SupplyOrigin          `json:"claim_origin,omitempty"`
	Decision        *SupplyDecision        `json:"decision,omitempty"`
	Command         ids.ID                 `json:"command_id"`
	Assignment      ids.ID                 `json:"assignment_id"`
	Property        ids.ID                 `json:"property_id"`
	Manager         ids.ID                 `json:"manager_id"`
	Actor           ids.ID                 `json:"actor_id"`
	Approval        ids.ID                 `json:"approval_id"`
	Action          string                 `json:"action"`
	Digest          string                 `json:"digest"`
	Terms           ManagedTerms           `json:"terms"`
}
type ManagedDispatch struct {
	Organisation *ids.ID `json:"organisation_id,omitempty"`
	Source       string  `json:"mandate_source"`
	Command      ids.ID  `json:"command_id"`
}
type ManagedResult struct {
	Delivery     string `json:"delivery_digest,omitempty"`
	Command      ids.ID `json:"command_id"`
	ID           ids.ID `json:"id"`
	State        string `json:"state"`
	Version      int64  `json:"version"`
	WarrantyDays int    `json:"warranty_days,omitempty"`
}
