package domainkit

import "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"

type ManufacturingConsent struct {
	Version   int64  `json:"version"`
	Deposit   int64  `json:"deposit_minor"`
	Amount    int64  `json:"amount_minor"`
	Authorize bool   `json:"authorize_payment"`
	Agreement string `json:"agreement_digest"`
	Terms     string `json:"terms_digest"`
}
type ManufacturingBacking struct {
	ReturnCase     *ids.ID `json:"return_case_id,omitempty"`
	ReturnDigest   string  `json:"return_digest,omitempty"`
	ReturnOutcome  string  `json:"return_outcome,omitempty"`
	ReturnRefunded int64   `json:"return_refunded_minor,omitempty"`
	Order          ids.ID  `json:"order_id"`
	Quote          ids.ID  `json:"quote_id"`
	Buyer          ids.ID  `json:"buyer_ref"`
	Agreement      string  `json:"agreement_digest"`
	Terms          string  `json:"terms_digest"`
	Amount         int64   `json:"amount_minor"`
	Deposit        int64   `json:"deposit_minor"`
	Currency       string  `json:"currency"`
	Intent         *ids.ID `json:"intent_id,omitempty"`
	Allocation     *ids.ID `json:"allocation_id,omitempty"`
	State          string  `json:"state"`
	Refunded       int64   `json:"refunded_minor"`
	Fee            *int64  `json:"fee_minor,omitempty"`
	Funded         bool    `json:"funding_confirmed"`
	Reversed       bool    `json:"reversed"`
	Protected      bool    `json:"protected"`
}

type ManufacturingHandover struct {
	Version int64  `json:"version"`
	Code    string `json:"code"`
}
type ManufacturingInstallation struct {
	Version int64  `json:"version"`
	Booking ids.ID `json:"booking_id"`
}
type ManufacturingRequest struct {
	Product  ids.ID `json:"product_id"`
	Revision int64  `json:"product_version"`
	SKU      ids.ID `json:"sku_id"`
	Quantity string `json:"quantity"`
	Unit     string `json:"unit"`
	Brief    string `json:"brief"`
}

type ManufacturingVariationDecision struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
	Accept  *bool  `json:"accept"`
}

type ManufacturingApproval struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
}

type ManufacturingDecision struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

type ManufacturingReceipt struct {
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
	State   string `json:"state"`
	Digest  string `json:"digest"`
}
