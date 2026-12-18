package domainkit

import (
	"encoding/json"
	"math/big"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const ProcurementPrefix = "/internal/v1/vendor-artisan/procurement"

type SupplyRFQLine struct {
	ID            ids.ID    `json:"id"`
	Type          ids.ID    `json:"type_id"`
	Specification string    `json:"specification"`
	Quantity      string    `json:"quantity"`
	Unit          string    `json:"unit"`
	Brands        []string  `json:"allowed_brands"`
	Grades        []string  `json:"allowed_grades"`
	Due           time.Time `json:"due_at"`
}
type SupplyRFQ struct {
	ID            ids.ID          `json:"id"`
	Organisation  ids.ID          `json:"organisation_id"`
	Property      ids.ID          `json:"property_id"`
	SourceVersion int64           `json:"source_version"`
	Budget        ids.ID          `json:"budget_id"`
	Line          int             `json:"budget_line_no"`
	Approval      ids.ID          `json:"approval_id"`
	Region        string          `json:"region"`
	Ceiling       int64           `json:"budget_minor"`
	Deadline      time.Time       `json:"deadline"`
	Sellers       []ids.ID        `json:"invite"`
	Lines         []SupplyRFQLine `json:"lines"`
	Digest        string          `json:"digest"`
}

func (g SupplyRFQ) ComputeDigest() string {
	g.Digest = ""
	g.Approval = ids.Nil
	raw, _ := json.Marshal(g)
	return security.SHA256Hex(raw)
}
func (g SupplyRFQ) Valid(now time.Time) bool {
	if g.ID.ValidateV7() != nil || g.Organisation.ValidateV7() != nil || g.Property.ValidateV7() != nil || g.Budget.ValidateV7() != nil || g.SourceVersion < 1 || g.Line <= 0 || g.Ceiling < 1 || g.Ceiling > 9000000000000000 || len(g.Region) < 2 || len(g.Region) > 32 || !g.Deadline.After(now) || g.Deadline.After(now.AddDate(0, 0, 29)) || len(g.Sellers) < 1 || len(g.Sellers) > 10 || len(g.Lines) < 1 || len(g.Lines) > 10 || g.Digest != g.ComputeDigest() {
		return false
	}
	seen := map[ids.ID]bool{}
	for _, id := range g.Sellers {
		if id.ValidateV7() != nil || seen[id] {
			return false
		}
		seen[id] = true
	}
	for _, line := range g.Lines {
		if line.ID.ValidateV7() != nil || seen[line.ID] || line.Type.IsZero() || !ValidStockQuantity(line.Quantity, line.Unit) || !line.Due.After(g.Deadline) || line.Due.After(now.AddDate(0, 0, 30)) || len(strings.TrimSpace(line.Specification)) < 5 || len(line.Specification) > 500 {
			return false
		}
		seen[line.ID] = true
		for _, options := range [][]string{line.Brands, line.Grades} {
			if len(options) > 20 {
				return false
			}
			for _, item := range options {
				if len(strings.TrimSpace(item)) == 0 || len(item) > 100 {
					return false
				}
			}
		}
	}
	return true
}

type SupplyRFQDispatch struct {
	Request      ids.ID `json:"request_id"`
	Organisation ids.ID `json:"organisation_id"`
}
type SupplyAwardRef struct {
	Request    ids.ID `json:"request_id"`
	Line       ids.ID `json:"line_id"`
	Version    int64  `json:"request_version"`
	Bid        ids.ID `json:"bid_id"`
	BidVersion int64  `json:"bid_version"`
	Digest     string `json:"offer_digest"`
}

func (a SupplyAwardRef) Valid() bool {
	return a.Request.ValidateV7() == nil && a.Line.ValidateV7() == nil && a.Bid.ValidateV7() == nil && a.Version > 0 && a.BidVersion > 0 && len(a.Digest) == 64
}

type SupplyOffer struct {
	Award    SupplyAwardRef `json:"rfq"`
	Seller   ids.ID         `json:"seller_id"`
	Product  ids.ID         `json:"product_id"`
	Variant  ids.ID         `json:"variant_id"`
	Revision int64          `json:"product_version"`
	Unit     string         `json:"unit"`
	Quantity string         `json:"quantity"`
	Price    int64          `json:"unit_minor"`
	Tax      int64          `json:"tax_per_unit_minor"`
	Shipping int64          `json:"shipping_per_unit_minor"`
	Brand    string         `json:"brand"`
	Grade    string         `json:"grade"`
	Lead     int            `json:"lead_days"`
	Warranty string         `json:"warranty"`
	Detail   string         `json:"terms"`
	Expires  time.Time      `json:"expires_at"`
	Due      time.Time      `json:"due_at"`
}

func (v SupplyOffer) ComputeDigest() string {
	v.Award.Digest = ""
	v.Expires = v.Expires.UTC()
	v.Due = v.Due.UTC()
	raw, _ := json.Marshal(v)
	return security.SHA256Hex(raw)
}
func (v SupplyOffer) Matches(t ManagedTerms, now time.Time) bool {
	const cap = 9000000000000000
	if t.RFQ == nil || *t.RFQ != v.Award || !v.Award.Valid() || v.Award.Digest != v.ComputeDigest() || v.Product != t.Listing || v.Revision != t.Revision || t.Variant == nil || *t.Variant != v.Variant || v.Unit != t.Unit || v.Quantity != t.Quantity || !ValidStockQuantity(t.Quantity, t.Unit) || !v.Expires.After(now) || !v.Due.Equal(t.Deadline) || v.Lead < 0 || v.Lead > 1825 || v.Due.Before(now.AddDate(0, 0, v.Lead)) || v.Price < 1 || v.Price > cap || v.Tax < 0 || v.Tax > cap || v.Shipping < 0 || v.Shipping > cap {
		return false
	}
	qty, ok := new(big.Rat).SetString(v.Quantity)
	if !ok {
		return false
	}
	equal := func(rate, amount int64) bool {
		n := new(big.Rat).Mul(qty, big.NewRat(rate, 1))
		return n.Cmp(big.NewRat(amount, 1)) == 0
	}
	return equal(v.Price+v.Tax+v.Shipping, t.Amount) && equal(v.Tax, t.Tax)
}

type SupplyRFQStatus struct {
	Request   ids.ID        `json:"request_id"`
	Digest    string        `json:"source_digest"`
	State     string        `json:"state"`
	Version   int64         `json:"version"`
	Committed int64         `json:"committed_minor"`
	Offers    []SupplyOffer `json:"offers"`
}
