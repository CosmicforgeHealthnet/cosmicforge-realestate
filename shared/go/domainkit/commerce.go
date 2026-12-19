package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"regexp"
	"time"
)

type CommerceHoldRequest struct {
	Quote    ids.ID `json:"quote_id"`
	Buyer    ids.ID `json:"buyer_ref"`
	Checkout ids.ID `json:"checkout_ref"`
	Digest   string `json:"quote_digest"`
}
type CommerceHold struct {
	ID      ids.ID    `json:"id"`
	Quote   ids.ID    `json:"quote_id"`
	State   string    `json:"state"`
	Expires time.Time `json:"expires_at"`
}
type CommerceLine struct {
	Product           ids.ID `json:"product_id"`
	Revision          int64  `json:"product_version"`
	Variant           ids.ID `json:"variant_id"`
	Quantity          string `json:"quantity"`
	Unit              string `json:"unit"`
	RequestedUnit     string `json:"requested_unit,omitempty"`
	RequestedQuantity string `json:"requested_quantity,omitempty"`
}
type QuoteRequest struct {
	Coupons  map[string]string `json:"coupons,omitempty"`
	Checkout ids.ID            `json:"checkout_ref"`
	Buyer    ids.ID            `json:"buyer_ref"`
	Currency string            `json:"requested_currency"`
	Delivery string            `json:"delivery_mode"`
	Lines    []CommerceLine    `json:"lines"`
}
type QuotedLine struct {
	Characteristics       *VariantCharacteristics `json:"characteristics,omitempty"`
	Wholesale             bool                    `json:"wholesale,omitempty"`
	AllowWarrantyHandover bool                    `json:"allow_warranty_handover,omitempty"`
	AllowWarrantyTransfer bool                    `json:"allow_warranty_transfer,omitempty"`
	PriceScope            string                  `json:"price_scope,omitempty"`
	Options               *ProductOptions         `json:"options,omitempty"`
	Supply                *SupplyTerms            `json:"supply,omitempty"`
	Promotion             *ids.ID                 `json:"promotion_id,omitempty"`
	Discount              int64                   `json:"discount_minor,omitempty"`
	Conversion            *UnitConversion         `json:"conversion,omitempty"`
	ReturnDays            int                     `json:"return_window_days,omitempty"`
	WarrantyDays          int                     `json:"warranty_days,omitempty"`
	Issuer                string                  `json:"warranty_issuer,omitempty"`
	CommerceLine
	Title    string  `json:"title"`
	Label    string  `json:"variant_label"`
	Pricing  string  `json:"pricing_mode"`
	Book     *ids.ID `json:"price_book_id,omitempty"`
	Amount   int64   `json:"subtotal_minor"`
	Delivery string  `json:"delivery_terms"`
	Warranty string  `json:"warranty_terms"`
	Returns  string  `json:"return_terms"`
}
type CommerceQuote struct {
	Categories map[string]string `json:"component_categories,omitempty"`
	Visit      *MixedVisit       `json:"visit,omitempty"`
	ID         ids.ID            `json:"id"`
	Checkout   ids.ID            `json:"checkout_ref"`
	Kind       string            `json:"kind"`
	Currency   string            `json:"currency"`
	Lines      []QuotedLine      `json:"lines"`
	Amount     int64             `json:"subtotal_minor"`
	Expires    time.Time         `json:"expires_at"`
	Digest     string            `json:"digest"`
}

// CheckoutAddresses contains opaque, buyer-declared references. A reference
// cannot authorize an address lookup or identify another checkout's buyer.
type CheckoutAddresses struct {
	Payer     ids.ID `json:"payer_address_ref"`
	Recipient ids.ID `json:"recipient_address_ref"`
	Region    string `json:"region"`
}

var addressRegion = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)

func (a *CheckoutAddresses) Valid() bool {
	return a == nil || a.Payer.ValidateV7() == nil && a.Recipient.ValidateV7() == nil && addressRegion.MatchString(a.Region)
}

func (a *CheckoutAddresses) Same(b *CheckoutAddresses) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

type PickupRequest struct {
	Addresses *CheckoutAddresses `json:"addresses,omitempty"`
	CommerceHoldRequest
	Windows []ids.ID `json:"window_ids"`
}
type PickupWindow struct {
	ID    ids.ID    `json:"id"`
	Point string    `json:"public_point"`
	Start time.Time `json:"starts_at"`
	End   time.Time `json:"ends_at"`
}
type PickupGroup struct {
	Items []struct {
		Variant  ids.ID `json:"variant_id"`
		Quantity string `json:"quantity"`
		Unit     string `json:"unit"`
	} `json:"items"`
	Options  []PickupWindow `json:"options"`
	Selected *ids.ID        `json:"selected,omitempty"`
}
type PickupPlan struct {
	Addresses *CheckoutAddresses `json:"addresses,omitempty"`
	Hold      ids.ID             `json:"hold_ref"`
	Expires   time.Time          `json:"expires_at"`
	Groups    []PickupGroup      `json:"groups"`
}
type CommerceAmount struct {
	Variant ids.ID `json:"variant_id"`
	Goods   int64  `json:"goods_minor"`
	Tax     int64  `json:"tax_minor"`
	Fee     int64  `json:"seller_fee_minor"`
}

type SellerOrderRequest struct {
	Addresses *CheckoutAddresses `json:"addresses,omitempty"`
	Labour    *MixedCharge       `json:"labour,omitempty"`
	CommerceHoldRequest
	Acceptance ids.ID           `json:"acceptance_id"`
	Terms      string           `json:"terms_digest"`
	Expires    time.Time        `json:"expires_at"`
	Policy     ids.ID           `json:"policy_id"`
	Version    string           `json:"policy_version"`
	Lines      []CommerceAmount `json:"lines"`
}
type LineCancellationInput struct {
	Order   ids.ID `json:"order_id"`
	Line    ids.ID `json:"line_id"`
	Version int64  `json:"order_version"`
	Reason  string `json:"reason"`
	Amount  int64  `json:"amount_minor"`
}
type BuyerLineCancellation struct {
	CommerceHoldRequest
	LineCancellationInput
}
type LineCancellation struct {
	Order    ids.ID     `json:"order_id"`
	Line     ids.ID     `json:"line_id"`
	ID       ids.ID     `json:"id"`
	Version  int64      `json:"version"`
	State    string     `json:"state"`
	Reason   string     `json:"reason"`
	Amount   int64      `json:"amount_minor"`
	Refunded int64      `json:"refunded_minor"`
	Decision string     `json:"decision,omitempty"`
	Released *time.Time `json:"released_at,omitempty"`
}
type SellerOrderLine struct {
	Disputes     []OrderDispute    `json:"disputes,omitempty"`
	State        string            `json:"state,omitempty"`
	Accepted     string            `json:"accepted_qty,omitempty"`
	Returned     string            `json:"returned_qty,omitempty"`
	Cancellation *LineCancellation `json:"cancellation,omitempty"`
	Recall       string            `json:"recall_state,omitempty"`
	ID           ids.ID            `json:"id"`
	Product      QuotedLine        `json:"product"`
	Fee          int64             `json:"seller_fee_minor"`
	Tax          int64             `json:"tax_minor"`
}
type ReplacementInput struct {
	Serial  string `json:"serial,omitempty"`
	Return  ids.ID `json:"return_id"`
	Version int64  `json:"version"`
	Batch   string `json:"batch"`
	Code    string `json:"code"`
}
type BuyerReplacement struct {
	CommerceHoldRequest
	ReplacementInput
}
type Replacement struct {
	Warranty  *ids.ID    `json:"warranty_id,omitempty"`
	Serial    string     `json:"serial,omitempty"`
	Batch     string     `json:"batch"`
	Until     time.Time  `json:"expires_at"`
	Collected *time.Time `json:"collected_at,omitempty"`
}
type ReturnCollection struct {
	Start   time.Time `json:"starts_at"`
	End     time.Time `json:"ends_at"`
	Pickup  ids.ID    `json:"pickup_ref"`
	Code    string    `json:"code"`
	Consent bool      `json:"allow_vendor_pickup"`
}

func (c *ReturnCollection) Valid(now time.Time) bool {
	return c != nil && c.Pickup.ValidateV7() == nil && c.Consent && c.End.After(now) && c.End.After(c.Start) && !c.Start.Before(now.Add(-5*time.Minute)) && !c.End.After(now.Add(14*24*time.Hour)) && c.End.Sub(c.Start) <= 24*time.Hour
}

type CollectionStatus struct {
	Start time.Time `json:"starts_at"`
	End   time.Time `json:"ends_at"`
	State string    `json:"state"`
}

type GoodsReturn struct {
	Collection   *CollectionStatus `json:"collection,omitempty"`
	FollowUp     *time.Time        `json:"followup_due_at,omitempty"`
	Escalated    *time.Time        `json:"escalated_at,omitempty"`
	Serial       string            `json:"serial,omitempty"`
	Replacement  *Replacement      `json:"replacement,omitempty"`
	Requested    int64             `json:"requested_minor,omitempty"`
	Refunded     int64             `json:"refunded_minor,omitempty"`
	Acknowledged bool              `json:"review_received,omitempty"`
	ID           ids.ID            `json:"id"`
	Batch        string            `json:"batch"`
	Quantity     string            `json:"quantity"`
	Reason       string            `json:"reason"`
	Amount       int64             `json:"amount_minor"`
	State        string            `json:"state"`
	Version      int64             `json:"version"`
	Disposition  string            `json:"disposition,omitempty"`
}
type ReturnedBatch struct {
	Serial   string `json:"serial,omitempty"`
	Batch    string `json:"batch"`
	Quantity string `json:"quantity"`
}
type ReturnRequest struct {
	Collection *ReturnCollection `json:"collection,omitempty"`
	Serial     string            `json:"serial,omitempty"`
	Shipment   ids.ID            `json:"shipment_id"`
	Batch      string            `json:"batch"`
	Quantity   string            `json:"quantity"`
	Reason     string            `json:"reason"`
}
type BuyerReturn struct {
	CommerceHoldRequest
	ReturnRequest
}
type WarrantyHandover struct {
	ID    ids.ID `json:"handover_id"`
	Name  string `json:"servicing_name"`
	Terms string `json:"terms_digest"`
}
type WarrantyConsent struct {
	ID       ids.ID `json:"handover_id"`
	Warranty ids.ID `json:"warranty_id"`
	Terms    string `json:"terms_digest"`
	Accept   bool   `json:"accept"`
}
type BuyerWarrantyConsent struct {
	Transfer *ids.ID `json:"beneficiary_transfer,omitempty"`
	CommerceHoldRequest
	WarrantyConsent
}
type WarrantyExtension struct {
	ID       ids.ID    `json:"id"`
	Scope    string    `json:"scope"`
	Issuer   string    `json:"issuer"`
	PriorEnd time.Time `json:"prior_end"`
	NewEnd   time.Time `json:"new_end"`
	State    string    `json:"state"`
	Terms    string    `json:"terms_digest"`
	Expires  time.Time `json:"expires_at"`
}

type ExtensionConsent struct {
	ID       ids.ID `json:"extension_id"`
	Terms    string `json:"terms_digest"`
	Decision string `json:"decision"`
}

func (e ExtensionConsent) Valid() bool {
	return e.ID.ValidateV7() == nil && len(e.Terms) == 64 && (e.Decision == "ACCEPT" || e.Decision == "DECLINE")
}

type ExtensionChoice struct {
	ExtensionConsent
	Warranty ids.ID `json:"warranty_id"`
}
type BuyerExtensionConsent struct {
	CommerceHoldRequest
	ExtensionChoice
}

type ProductWarranty struct {
	Transferred bool                `json:"transferred,omitempty"`
	OriginalEnd *time.Time          `json:"original_ends_at,omitempty"`
	Extensions  []WarrantyExtension `json:"extensions,omitempty"`
	Version     int64               `json:"version,omitempty"`
	Proposal    *WarrantyHandover   `json:"handover,omitempty"`
	Servicing   string              `json:"servicing_name,omitempty"`
	Items       []ReturnedBatch     `json:"items,omitempty"`
	ID          ids.ID              `json:"id"`
	Issuer      string              `json:"issuer"`
	Terms       string              `json:"terms"`
	Start       time.Time           `json:"starts_at"`
	End         time.Time           `json:"ends_at"`
	State       string              `json:"state"`
	Claims      []ProductClaim      `json:"claims,omitempty"`
}
type ClaimEntry struct {
	Escalated *time.Time `json:"escalated_at,omitempty"`
	State     string     `json:"state"`
	Detail    string     `json:"detail"`
	At        time.Time  `json:"at"`
}
type ProductClaim struct {
	Visits    []WarrantyVisit `json:"visits,omitempty"`
	Serial    string          `json:"serial,omitempty"`
	Due       *time.Time      `json:"response_due,omitempty"`
	Escalated *time.Time      `json:"escalated_at,omitempty"`
	History   []ClaimEntry    `json:"history,omitempty"`
	ID        ids.ID          `json:"id"`
	Batch     string          `json:"batch"`
	Issue     string          `json:"issue"`
	State     string          `json:"state"`
	Submitted time.Time       `json:"submitted_at"`
	Diagnosis string          `json:"diagnosis,omitempty"`
	Remedy    string          `json:"remedy,omitempty"`
	Decision  string          `json:"decision,omitempty"`
	Version   int64           `json:"version"`
}
type ClaimInput struct {
	Warranty ids.ID  `json:"warranty_id"`
	Claim    *ids.ID `json:"claim_id,omitempty"`
	Action   string  `json:"action"`
	Detail   string  `json:"detail"`
	Batch    string  `json:"batch,omitempty"`
	Version  int64   `json:"version,omitempty"`
}
type BuyerClaim struct {
	Evidence []ids.ID `json:"evidence_media_ids,omitempty"`
	Transfer *ids.ID  `json:"beneficiary_transfer,omitempty"`
	Serial   string   `json:"serial,omitempty"`
	CommerceHoldRequest
	ClaimInput
}

// DeliveryProgress deliberately omits commercial terms, destination, job and proof identifiers.
type DeliveryProgress struct {
	Appointment *DeliveryAppointment `json:"appointment,omitempty"`
	Mode        string               `json:"mode"`
	State       string               `json:"state"`
	Version     int64                `json:"version"`
	UpdatedAt   time.Time            `json:"updated_at"`
}

type Shipment struct {
	HandoverEvidence bool              `json:"handover_evidence_recorded,omitempty"`
	Delivery         *DeliveryProgress `json:"delivery,omitempty"`
	Warranty         *ProductWarranty  `json:"warranty,omitempty"`
	SellerAmount     int64             `json:"seller_amount_minor,omitempty"`
	Released         bool              `json:"released,omitempty"`
	Batches          []ReturnedBatch   `json:"batches,omitempty"`
	Returns          []GoodsReturn     `json:"returns,omitempty"`
	ID               ids.ID            `json:"id"`
	Line             ids.ID            `json:"line_id"`
	Window           ids.ID            `json:"window_id"`
	Quantity         string            `json:"quantity"`
	State            string            `json:"state"`
	ProofUntil       *time.Time        `json:"proof_until,omitempty"`
	Inspected        *time.Time        `json:"inspected_at,omitempty"`
}
type PickupInspection struct {
	Photo            *ids.ID `json:"photo_media_id,omitempty"`
	Signature        *ids.ID `json:"signature_media_id,omitempty"`
	ConfirmSignature bool    `json:"confirm_signature,omitempty"`
	Shipment         ids.ID  `json:"shipment_id"`
	Code             string  `json:"code"`
	Outcome          string  `json:"outcome"`
}
type BuyerInspection struct {
	CommerceHoldRequest
	PickupInspection
}
type SellerOrder struct {
	DeliveryRegion string            `json:"delivery_region,omitempty"`
	Shipments      []Shipment        `json:"shipments,omitempty"`
	EarningsReady  bool              `json:"earnings_ready"`
	ID             ids.ID            `json:"id"`
	State          string            `json:"state"`
	Version        int64             `json:"version"`
	Expires        time.Time         `json:"expires_at"`
	Lines          []SellerOrderLine `json:"lines"`
	Pickup         []PickupGroup     `json:"pickup"`
}
type OrderGroup struct {
	Acceptance ids.ID        `json:"acceptance_id"`
	Terms      string        `json:"terms_digest"`
	Orders     []SellerOrder `json:"orders"`
}

type GoodsAuthorization struct {
	CommerceHoldRequest
	Acceptance ids.ID `json:"acceptance_id"`
	Terms      string `json:"terms_digest"`
	Amount     int64  `json:"amount_minor"`
}
type GoodsStatus struct {
	Quote      ids.ID    `json:"quote_id"`
	Business   string    `json:"business_ref"`
	Digest     string    `json:"terms_digest"`
	Amount     int64     `json:"amount_minor"`
	Currency   string    `json:"currency"`
	Expires    time.Time `json:"expires_at"`
	Hold       *ids.ID   `json:"hold_ref,omitempty"`
	Intent     *ids.ID   `json:"intent_id,omitempty"`
	Allocation *ids.ID   `json:"allocation_id,omitempty"`
	State      string    `json:"state"`
}
