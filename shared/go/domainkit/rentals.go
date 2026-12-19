package domainkit

import (
	"encoding/json"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

type EquipmentRates struct {
	DeliveryTerms string `json:"site_delivery_terms,omitempty"`
	Unit          string `json:"rate_unit"`
	Rate          int64  `json:"rate_minor"`
	Minimum       int    `json:"minimum_units"`
	Maximum       int    `json:"maximum_units"`
	Deposit       int64  `json:"deposit_minor"`
	Currency      string `json:"currency"`
	Collection    string `json:"collection_terms"`
}

// An operator package reserves one inspected asset and links an already
// confirmed, independently paid operator. No employee identity is public.
type OperatorOffer struct {
	Equipment ids.ID `json:"equipment_id"`
	Region    string `json:"region"`
	Unit      string `json:"rate_unit"`
	Rate      int64  `json:"rate_minor"`
	Deposit   int64  `json:"deposit_minor"`
	Minimum   int    `json:"minimum_units"`
	Maximum   int    `json:"maximum_units"`
	Separate  bool   `json:"separate_payments"`
}
type OperatorHire struct {
	Package      ids.ID              `json:"package_id"`
	Version      int64               `json:"package_version"`
	Name         string              `json:"name"`
	Service      ids.ID              `json:"service_id"`
	Scope        string              `json:"scope"`
	Rate         int64               `json:"labour_minor"`
	Consent      string              `json:"operator_booking_digest"`
	Cancellation string              `json:"cancellation_terms"`
	Separate     bool                `json:"separate_payments"`
	Partnership  *PackagePartnership `json:"partnership,omitempty"`
}

type RentalTerms struct {
	Package        *OperatorHire `json:"operator_package,omitempty"`
	Destination    *ids.ID       `json:"destination_ref,omitempty"`
	ContinuationOf *ids.ID       `json:"continuation_of,omitempty"`
	EquipmentRates
	ID        ids.ID    `json:"rental_id"`
	Equipment ids.ID    `json:"equipment_id"`
	Product   ids.ID    `json:"product_id"`
	Revision  int64     `json:"product_version"`
	Region    string    `json:"region"`
	Title     string    `json:"title"`
	Operator  *ids.ID   `json:"operator_booking_id,omitempty"`
	Start     time.Time `json:"starts_at"`
	End       time.Time `json:"ends_at"`
	Units     int       `json:"units"`
	Rent      int64     `json:"rent_minor"`
}

func (t RentalTerms) Digest() string { b, _ := json.Marshal(t); return security.SHA256Hex(b) }

// RentalReplacement documents a same-price serial swap after a breakdown.
// The original contract and Payment digest stay immutable.
type RentalReplacement struct {
	Equipment        ids.ID    `json:"equipment_id"`
	EquipmentVersion int64     `json:"equipment_version"`
	Expires          time.Time `json:"expires_at"`
	Digest           string    `json:"digest"`
}

// RentalEarlyReturn is a mutual change to the return deadline only.
// It preserves prepaid extensions, deposit protection and inspection rights.
type RentalEarlyReturn struct {
	ReturnBy   time.Time `json:"return_by"`
	AgreedRent int64     `json:"agreed_rent_minor"`
	Detail     string    `json:"detail"`
	Digest     string    `json:"digest"`
	Accepted   bool      `json:"accepted"`
}

// EarlyReturnTerms binds the active serial and all prepaid units to the
// request version. An identical later request requires fresh consent.
func (b Rental) EarlyReturnTerms(version int64, by time.Time, detail string) RentalEarlyReturn {
	t := RentalEarlyReturn{ReturnBy: by.UTC().Truncate(time.Microsecond), AgreedRent: b.Terms.Rent + int64(b.AdditionalUnits)*b.Terms.Rate, Detail: detail}
	p, _ := json.Marshal(struct {
		ID        ids.ID
		Terms     string
		Equipment ids.ID
		PriorEnd  time.Time
		Version   int64
		Request   RentalEarlyReturn
	}{b.ID, b.Digest, b.ActiveEquipment(), b.DueAt(), version, t})
	t.Digest = security.SHA256Hex(p)
	return t
}

type Rental struct {
	EarlyReturn         *RentalEarlyReturn `json:"early_return,omitempty"`
	RemedyID            *ids.ID            `json:"remedy_id,omitempty"`
	RemedyState         string             `json:"remedy_state,omitempty"`
	DispatchedAt        *time.Time         `json:"dispatched_at,omitempty"`
	ReceivedAt          *time.Time         `json:"received_at,omitempty"`
	RevisedEnd          *time.Time         `json:"revised_end,omitempty"`
	AdditionalUnits     int                `json:"additional_units,omitempty"`
	Replacement         *RentalReplacement `json:"replacement,omitempty"`
	CurrentEquipment    *ids.ID            `json:"current_equipment_id,omitempty"`
	AcceptedReplacement string             `json:"accepted_replacement_digest,omitempty"`
	EarningsReady       bool               `json:"earnings_ready"`
	ID                  ids.ID             `json:"id"`
	State               string             `json:"state"`
	Version             int64              `json:"version"`
	Terms               RentalTerms        `json:"terms"`
	Digest              string             `json:"digest"`
	Expires             time.Time          `json:"expires_at"`
	Extension           *RentalTerms       `json:"extension,omitempty"`
	ExtensionDigest     string             `json:"extension_digest,omitempty"`
	ExtensionExpires    *time.Time         `json:"extension_expires,omitempty"`
	Damage              int64              `json:"damage_minor"`
	DamageDetail        string             `json:"damage_detail,omitempty"`
	Usage               int64              `json:"usage_minutes"`
	Refund              int64              `json:"refunded_minor"`
}

func (b Rental) DueAt() time.Time {
	if b.EarlyReturn != nil && b.EarlyReturn.Accepted {
		return b.EarlyReturn.ReturnBy
	}
	if b.RevisedEnd != nil {
		return *b.RevisedEnd
	}
	return b.Terms.End
}

func (b Rental) ActiveEquipment() ids.ID {
	if b.CurrentEquipment != nil {
		return *b.CurrentEquipment
	}
	return b.Terms.Equipment
}

type RentalInput struct {
	Package           *ids.ID    `json:"package_id,omitempty"`
	Revision          int64      `json:"package_version,omitempty"`
	ReturnBy          *time.Time `json:"return_by,omitempty"`
	AgreedRent        *int64     `json:"agreed_rent_minor,omitempty"`
	EarlyDigest       string     `json:"early_return_digest,omitempty"`
	ApproveEarly      *bool      `json:"approve_early_return,omitempty"`
	Destination       *ids.ID    `json:"destination_ref,omitempty"`
	ReplacementDigest string     `json:"replacement_digest,omitempty"`
	ExtensionDigest   string     `json:"extension_digest,omitempty"`
	Equipment         ids.ID     `json:"equipment_id,omitempty"`
	Operator          *ids.ID    `json:"operator_booking_id,omitempty"`
	Start             time.Time  `json:"starts_at,omitempty"`
	Units             int        `json:"units,omitempty"`
	Version           int64      `json:"version,omitempty"`
	Digest            string     `json:"digest,omitempty"`
	Payment           *ids.ID    `json:"payment_quote_id,omitempty"`
	Detail            string     `json:"detail,omitempty"`
	Damage            *int64     `json:"damage_minor,omitempty"`
	Usage             *int64     `json:"usage_minutes,omitempty"`
}

// RentalBacking is a limited Payment projection. Never include wallet details,
// provider references or details of another payer's account.
type RentalBacking struct {
	Source     string  `json:"source_domain,omitempty"`
	Consent    string  `json:"payer_consent_ref,omitempty"`
	Agreement  string  `json:"agreement_digest,omitempty"`
	Intent     *ids.ID `json:"intent_id,omitempty"`
	Allocation *ids.ID `json:"allocation_id,omitempty"`
	State      string  `json:"state"`
	Quote      ids.ID  `json:"quote_id"`
	Business   string  `json:"business_ref"`
	Digest     string  `json:"terms_digest"`
	Buyer      ids.ID  `json:"buyer_ref"`
	Currency   string  `json:"currency"`
	Rent       int64   `json:"rent_minor"`
	Deposit    int64   `json:"deposit_minor"`
	Refund     int64   `json:"refunded_deposit_minor"`
	Protected  bool    `json:"protected"`
}
