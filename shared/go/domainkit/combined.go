package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

// Separate issuers sign independent terms. The commercial digest binds
// this revision without publishing either verification reference.
type PackagePartnership struct {
	Seller    string `json:"seller"`
	Installer string `json:"installer"`
	Terms     string `json:"installation_terms"`
	Digest    string `json:"terms_digest"`
}

// A published package contains a product and an independently priced visit.
// Neither its public snapshot nor the quote includes provider verification IDs.
type MixedPackage struct {
	Equipment    *OperatorOffer      `json:"equipment,omitempty"`
	Partnership  *PackagePartnership `json:"partnership,omitempty"`
	ID           ids.ID              `json:"id"`
	Version      int64               `json:"version"`
	Name         string              `json:"name"`
	Cancellation string              `json:"cancellation_terms"`
	Dependency   string              `json:"dependency"`
	Goods        QuotedLine          `json:"goods"`
	Service      PublicService       `json:"service"`
}

type MixedSelection struct {
	Package  ids.ID `json:"package_id"`
	Version  int64  `json:"package_version"`
	Slot     ids.ID `json:"slot_id"`
	Property string `json:"property_type"`
}

type MixedQuoteRequest struct {
	MixedSelection
	Checkout ids.ID `json:"checkout_ref"`
	Buyer    ids.ID `json:"buyer_ref"`
}

type MixedVisit struct {
	Partnership  *PackagePartnership `json:"partnership,omitempty"`
	Package      ids.ID              `json:"package_id"`
	Version      int64               `json:"package_version"`
	Name         string              `json:"name"`
	Cancellation string              `json:"cancellation_terms"`
	Dependency   string              `json:"dependency"`
	Booking      ids.ID              `json:"booking_id"`
	Terms        BookingTerms        `json:"terms"`
}

type MixedCharge struct {
	Booking ids.ID `json:"booking_id"`
	Amount  int64  `json:"labour_minor"`
	Fee     int64  `json:"service_fee_minor"`
	Tax     int64  `json:"tax_minor"`
}

type InstallationReview struct {
	Booking ids.ID `json:"booking_id"`
	Amount  int64  `json:"amount_minor"`
	Confirm bool   `json:"request_refund"`
}

type InstallationDecision struct {
	Checkout ids.ID `json:"checkout_id"`
	Return   ids.ID `json:"return_id"`
	Booking  ids.ID `json:"booking_id"`
	Amount   int64  `json:"amount_minor"`
	State    string `json:"state"`
}
