package domainkit

import (
	"context"
	"encoding/json"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
	"math/big"
	"net/url"
	"slices"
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

// SupplyReplacement pins the source asset without exporting its serial, history or location to bidders.
type SupplyReplacement struct {
	Asset   ids.ID `json:"asset_id"`
	Version int64  `json:"version"`
}

type SupplyRFQ struct {
	Replacement   *SupplyReplacement `json:"replacement,omitempty"`
	Owner         *ids.ID            `json:"owner_account_id,omitempty"`
	ID            ids.ID             `json:"id"`
	Organisation  ids.ID             `json:"organisation_id"`
	Property      ids.ID             `json:"property_id"`
	SourceVersion int64              `json:"source_version"`
	Budget        ids.ID             `json:"budget_id"`
	Line          int                `json:"budget_line_no"`
	Approval      ids.ID             `json:"approval_id"`
	Region        string             `json:"region"`
	Ceiling       int64              `json:"budget_minor"`
	Deadline      time.Time          `json:"deadline"`
	Sellers       []ids.ID           `json:"invite"`
	Lines         []SupplyRFQLine    `json:"lines"`
	Digest        string             `json:"digest"`
}

func (g SupplyRFQ) ComputeDigest() string {
	g.Digest = ""
	g.Approval = ids.Nil
	raw, _ := json.Marshal(g)
	return security.SHA256Hex(raw)
}
func (g SupplyRFQ) Valid(now time.Time) bool {
	if g.Replacement != nil && (g.Replacement.Asset.ValidateV7() != nil || g.Replacement.Version < 1) {
		return false
	}
	if g.Owner == nil {
		if g.Organisation.ValidateV7() != nil || g.Budget.ValidateV7() != nil || g.Line <= 0 {
			return false
		}
	} else if g.Owner.ValidateV7() != nil || !g.Organisation.IsZero() || !g.Budget.IsZero() || g.Line != 0 {
		return false
	}
	if g.ID.ValidateV7() != nil || g.Property.ValidateV7() != nil || g.SourceVersion < 1 || g.Ceiling < 1 || g.Ceiling > 9000000000000000 || len(g.Region) < 2 || len(g.Region) > 32 || !g.Deadline.After(now) || g.Deadline.After(now.AddDate(0, 0, 29)) || len(g.Sellers) < 1 || len(g.Sellers) > 10 || len(g.Lines) < 1 || len(g.Lines) > 10 || g.Digest != g.ComputeDigest() {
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
	Owner        *ids.ID `json:"owner_account_id,omitempty"`
	Request      ids.ID  `json:"request_id"`
	Organisation ids.ID  `json:"organisation_id"`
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

// Read the signed projection even if the publication response was lost.
// Both interactive and automatic recovery use the original command key.
func FetchSupplyRFQ(ctx context.Context, supplier *httpx.Client, g SupplyRFQ, publish bool, current *SupplyRFQStatus) (*SupplyRFQStatus, error) {
	if supplier == nil {
		return nil, SupplyConflict()
	}
	query := url.Values{"organisation_id": {g.Organisation.String()}}
	if g.Owner != nil {
		query = url.Values{"owner_account_id": {g.Owner.String()}}
	}
	id := g.ID
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{})
	var submitted error
	if publish {
		submitted = supplier.Do(ctx, httpx.Request{Method: "POST", Path: ProcurementPrefix + "/requests", Body: SupplyRFQDispatch{Request: id, Organisation: g.Organisation, Owner: g.Owner}, IdempotencyKey: "rfq-" + id.String()}, nil)
	}
	var out struct{ Data SupplyRFQStatus }
	e := supplier.Do(ctx, httpx.Request{Method: "GET", Path: ProcurementPrefix + "/requests/" + id.String(), Query: query}, &out)
	if e != nil {
		if submitted != nil {
			e = submitted
		}
		return nil, httpx.ToAppError(e)
	}
	v := out.Data
	if v.Request != id || v.Digest != g.Digest || v.Version < 1 || v.Committed < 0 || v.Committed > g.Ceiling || len(v.Offers) > 100 || current != nil && v.Version < current.Version {
		return nil, SupplyConflict()
	}
	seen := map[ids.ID]bool{}
	for _, b := range v.Offers {
		line := slices.IndexFunc(g.Lines, func(l SupplyRFQLine) bool {
			return l.ID == b.Award.Line && l.Unit == b.Unit && l.Due.Equal(b.Due) && (len(l.Brands) == 0 || slices.Contains(l.Brands, b.Brand)) && (len(l.Grades) == 0 || slices.Contains(l.Grades, b.Grade))
		})
		if line < 0 || seen[b.Award.Bid] || !slices.Contains(g.Sellers, b.Seller) || b.Product.ValidateV7() != nil || b.Variant.ValidateV7() != nil || b.Revision < 1 || !ValidStockQuantity(b.Quantity, b.Unit) || !b.Award.Valid() || b.Award.Request != id || b.Award.Version != v.Version || b.Award.Digest != b.ComputeDigest() {
			return nil, SupplyConflict()
		}
		seen[b.Award.Bid] = true
	}
	return &v, nil
}

// CheckApprovedOffer runs while the owning service holds the source RFQ
// lock. Each approval consumes its exact offer and tender revision once.
func (g SupplyRFQ) CheckApprovedOffer(ctx context.Context, tx pgx.Tx, principal ids.ID, supplier *SupplyRFQStatus, o SupplyOrder, now time.Time) error {
	ref := o.Terms.RFQ
	if ref == nil || supplier == nil || supplier.Request != g.ID || supplier.Digest != g.Digest ||
		ref.Request != g.ID || supplier.Version != ref.Version || g.Property != o.Property || g.SourceVersion != o.Terms.SourceVersion ||
		(supplier.State != "OPEN" && supplier.State != "PARTIALLY_AWARDED") || !g.Valid(now) {
		return SupplyConflict()
	}
	var qty string
	for _, l := range g.Lines {
		if l.ID == ref.Line && l.Unit == o.Terms.Unit && l.Due.Equal(o.Terms.Deadline) {
			qty = l.Quantity
			break
		}
	}
	if qty == "" {
		return SupplyConflict()
	}
	for _, offer := range supplier.Offers {
		if !offer.Matches(o.Terms, now) {
			continue
		}
		var valid bool
		e := tx.QueryRow(ctx, `SELECT coalesce(sum(amount_minor),0)<=$3 AND coalesce(sum((grant_data->'terms'->>'quantity')::numeric) FILTER (WHERE grant_data#>>'{terms,rfq,line_id}'=$4),0)+$5::text::numeric<=$6::text::numeric
 AND count(*) FILTER(WHERE grant_data#>>'{terms,rfq,bid_id}'=$7 OR (grant_data#>>'{terms,rfq,request_version}')::bigint >= $9)=0
 FROM property_supply_orders WHERE principal_id=$1 AND grant_data#>>'{terms,rfq,request_id}'=$2
 AND approval_id IS NOT NULL AND id<>$8`, principal, g.ID.String(), g.Ceiling-o.Terms.Amount, ref.Line.String(), o.Terms.Quantity, qty, ref.Bid.String(), o.ID, ref.Version).Scan(&valid)
		if e != nil {
			return e
		}
		if valid {
			return nil
		}
	}
	return SupplyConflict()
}
