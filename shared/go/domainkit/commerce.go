package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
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
	Product  ids.ID `json:"product_id"`
	Revision int64  `json:"product_version"`
	Variant  ids.ID `json:"variant_id"`
	Quantity string `json:"quantity"`
	Unit     string `json:"unit"`
}
type QuoteRequest struct {
	Checkout ids.ID         `json:"checkout_ref"`
	Buyer    ids.ID         `json:"buyer_ref"`
	Currency string         `json:"requested_currency"`
	Delivery string         `json:"delivery_mode"`
	Lines    []CommerceLine `json:"lines"`
}
type QuotedLine struct {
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
	ID       ids.ID       `json:"id"`
	Checkout ids.ID       `json:"checkout_ref"`
	Kind     string       `json:"kind"`
	Currency string       `json:"currency"`
	Lines    []QuotedLine `json:"lines"`
	Amount   int64        `json:"subtotal_minor"`
	Expires  time.Time    `json:"expires_at"`
	Digest   string       `json:"digest"`
}
