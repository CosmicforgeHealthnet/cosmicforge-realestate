package domainkit

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// CustomerRFQ selects vendors by public listing, never by private workspace
// identifiers. It cannot change a cart, place a hold or authorize a payment.
type CustomerRFQ struct {
	Products []RFQProduct `json:"products"`
	Region   string       `json:"region"`
	Quantity string       `json:"quantity"`
	Unit     string       `json:"unit"`
	Budget   int64        `json:"budget_minor"`
	Deadline time.Time    `json:"deadline"`
	Due      time.Time    `json:"due_at"`
}
type RFQProduct struct {
	ID      ids.ID `json:"product_id"`
	Version int64  `json:"product_version"`
}

var requestRegion = regexp.MustCompile("^[A-Z]{2}-[A-Z0-9]{1,3}$")

func (q CustomerRFQ) Valid(now time.Time) bool {
	if len(q.Products) < 1 || len(q.Products) > 20 || !requestRegion.MatchString(q.Region) || !ValidStockQuantity(q.Quantity, q.Unit) || q.Budget < 1 || q.Budget > 9000000000000000 || !q.Deadline.After(now) || q.Deadline.After(now.AddDate(1, 0, 0)) || !q.Due.After(q.Deadline) || q.Due.After(q.Deadline.AddDate(5, 0, 0)) {
		return false
	}
	seen := map[ids.ID]bool{}
	for _, p := range q.Products {
		if p.ID.ValidateV7() != nil || p.Version < 1 || seen[p.ID] {
			return false
		}
		seen[p.ID] = true
	}
	return true
}

func (q CustomerRFQ) Digest(actor ids.ID) string {
	q.Deadline = q.Deadline.UTC().Truncate(time.Microsecond)
	q.Due = q.Due.UTC().Truncate(time.Microsecond)
	if strings.Contains(q.Quantity, ".") {
		q.Quantity = strings.TrimSuffix(strings.TrimRight(q.Quantity, "0"), ".")
	}
	q.Products = slices.Clone(q.Products)
	slices.SortFunc(q.Products, func(a, b RFQProduct) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	raw, _ := json.Marshal([]any{actor, q})
	return security.SHA256Hex(raw)
}

type CustomerRFQCancel struct {
	Version int64  `json:"version"`
	Digest  string `json:"digest"`
}
type CustomerRFQReceipt struct {
	ID      ids.ID `json:"id"`
	Digest  string `json:"digest"`
	Version int64  `json:"version"`
	State   string `json:"state"`
}
type CustomerRFQView struct {
	CustomerRFQReceipt
	Buyer   *ids.ID            `json:"buyer_id,omitempty"`
	Request CustomerRFQ        `json:"request"`
	Offers  []CustomerRFQOffer `json:"offers"`
}
type CustomerRFQOffer struct {
	RFQProduct
	ID       ids.ID    `json:"id"`
	Version  int64     `json:"version"`
	SKU      ids.ID    `json:"sku_id"`
	Quantity string    `json:"quantity"`
	Price    int64     `json:"unit_minor"`
	Tax      int64     `json:"tax_per_unit_minor"`
	Shipping int64     `json:"shipping_per_unit_minor"`
	Lead     int       `json:"lead_days"`
	Expires  time.Time `json:"expires_at"`
}
