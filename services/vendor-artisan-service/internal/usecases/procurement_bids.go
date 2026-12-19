package usecases

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type supplyTerms struct {
	Quantity  string    `json:"quantity"`
	UnitMinor int64     `json:"unit_minor"`
	Tax       *int64    `json:"tax_per_unit_minor"`
	Shipping  *int64    `json:"shipping_per_unit_minor"`
	Brand     string    `json:"brand"`
	Grade     string    `json:"grade"`
	Lead      int       `json:"lead_days"`
	Warranty  string    `json:"warranty"`
	Detail    string    `json:"terms"`
	Expires   time.Time `json:"expires_at"`
	Basis     string    `json:"basis"`
	Price     *ids.ID   `json:"supplier_price_id,omitempty"`
	Product   *ids.ID   `json:"product_id,omitempty"`
	SKU       *ids.ID   `json:"sku_id,omitempty"`
	Revision  int64     `json:"product_version,omitempty"`
}

func (b supplyTerms) validate(direct bool) error {
	const cap = 9000000000000000
	if b.UnitMinor < 1 || b.UnitMinor > cap || b.Tax == nil || *b.Tax < 0 || *b.Tax > cap || b.Shipping == nil || *b.Shipping < 0 || *b.Shipping > cap ||
		b.Lead < 0 || b.Lead > 1825 || !jobText(b.Detail) || !jobText(b.Warranty) || len(b.Brand) > 100 || len(b.Grade) > 100 || strings.TrimSpace(b.Brand) == "" || strings.TrimSpace(b.Grade) == "" ||
		(b.Basis != "PRODUCTION" && b.Basis != "SCHEDULED_SUPPLY" && (direct || b.Basis != "STOCK")) {
		return procurementInput()
	}
	if direct {
		if b.Product != nil || b.SKU != nil || b.Revision != 0 {
			return procurementInput()
		}
	} else if b.Price != nil || b.Product == nil || b.Product.ValidateV7() != nil || b.SKU == nil || b.SKU.ValidateV7() != nil || b.Revision <= 0 {
		return procurementInput()
	}
	return nil
}

func (b supplyTerms) amount(unit, qty string) (int64, error) {
	return (priceBook{Unit: unit, Mode: "ALL_UNITS", Tiers: []volumeTier{{Price: b.UnitMinor + *b.Tax + *b.Shipping}}}).subtotal(qty)
}

func (b supplyTerms) quote() domainkit.CommerceQuote {
	return domainkit.CommerceQuote{Expires: b.Expires, Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: *b.Product, Revision: b.Revision, Variant: *b.SKU}}}}
}

// A supplier bid cannot authorize a checkout, pickup or payout. On-hand stock
// is reserved separately when an approved order is committed.
func (s *svc) lockSupply(ctx context.Context, tx pgx.Tx, b supplyTerms, checks saleChecks, seller, line ids.ID) error {
	if e := checks.lockNewSale(ctx, tx, b.quote()); e != nil {
		return e
	}
	if len(checks.scopes) != 1 || checks.scopes[0].Workspace != seller {
		return procurementStale()
	}
	var ok bool
	e := tx.QueryRow(ctx, `SELECT true FROM vendor_products p JOIN vendor_product_versions v ON v.product_id=p.id AND p.version=v.version
 JOIN vendor_rfq_lines l ON l.id=$5 AND l.type_id=p.category_type_id AND l.unit=v.payload->'attributes'->>'unit_of_sale'
 JOIN provider_publication_policies pp ON pp.id=$6 AND pp.policy->>'retired'='false'
 WHERE p.id=$1 AND p.workspace_id=$2 AND p.version=$3 AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',$4::uuid))
 AND ((v.payload->'listing_modes' ? 'RFQ' AND pp.policy->'listing_modes' ? 'RFQ') OR
 (v.payload->'listing_modes' ? 'CONTRACT_SUPPLY' AND pp.policy->'listing_modes' ? 'CONTRACT_SUPPLY')) AND v.payload->>'currency'='NGN'
 AND coalesce(nullif(v.payload->'attributes'->>'brand',''),$7)=$7 AND clock_timestamp()<$8::timestamptz`,
		b.Product, seller, b.Revision, b.SKU, line, checks.scopes[0].Policy, b.Brand, checks.validUntil).Scan(&ok)
	return procurementErr(e)
}

const activeRFQ = ` r.state IN ('OPEN','PARTIALLY_AWARDED') AND r.deadline>clock_timestamp() `
const directStaff = ` EXISTS(SELECT FROM provider_staff g WHERE g.workspace_id=r.workspace_id AND g.warehouse_id=r.warehouse_id
 AND g.account_id=$1 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions)) `
const bidderAccess = ` EXISTS(SELECT FROM provider_workspace_memberships m JOIN provider_role_grants g ON g.workspace_id=m.workspace_id
 JOIN provider_category_grants cg ON cg.role_id=g.id AND cg.state='ACTIVE'
 JOIN provider_eligibility_reviews v ON v.category_case_id=cg.category_case_id AND v.state='APPROVED' AND v.expires_at>clock_timestamp()
 WHERE m.account_id=$1 AND m.membership='OWNER' AND g.role='VENDOR' AND g.state='ACTIVE' AND m.workspace_id IS DISTINCT FROM r.workspace_id
 AND (r.access='OPEN' OR EXISTS(SELECT FROM vendor_rfq_invitations i WHERE i.rfq_id=r.id AND i.seller_id=m.workspace_id))) `

func (s *svc) supplyBid(direct bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			RFQ      ids.ID      `json:"rfq_id"`
			Line     ids.ID      `json:"line_id"`
			Seller   *ids.ID     `json:"seller_id"`
			Supplier *ids.ID     `json:"supplier_id"`
			Version  *int64      `json:"expected_version"`
			Terms    supplyTerms `json:"offer"`
		}
		var checks saleChecks
		var id ids.ID
		action := "procurement.bid"
		if direct {
			action = "procurement.request_order"
		} else {
			ref, e := pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			id = ref
		}
		pre := func(ctx context.Context) error {
			if in.Version == nil || *in.Version < 0 || in.Line.ValidateV7() != nil || direct != (in.Supplier != nil) || direct == (in.Seller != nil) {
				return procurementInput()
			}
			if err := in.Terms.validate(direct); err != nil {
				return err
			}
			if direct {
				id = in.RFQ
				if id.ValidateV7() != nil {
					return procurementInput()
				}
				return nil
			}
			if !in.RFQ.IsZero() {
				return procurementInput()
			}
			if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
				return e
			}
			var ok bool
			err := s.rt.Pool.QueryRow(ctx, `SELECT true FROM vendor_rfqs r JOIN provider_workspaces w ON w.id=$3 AND w.created_by=$1
 JOIN vendor_products p ON p.workspace_id=w.id AND p.id=$4
 WHERE r.id=$2 AND r.created_by IS DISTINCT FROM $1 AND `+activeRFQ+` AND (r.access='OPEN' OR EXISTS(SELECT FROM vendor_rfq_invitations i WHERE i.rfq_id=r.id AND i.seller_id=w.id))`,
				domainkit.ActorID(ctx), id, in.Seller, in.Terms.Product).Scan(&ok)
			if errors.Is(err, pgx.ErrNoRows) {
				return procurementMissing()
			}
			if err != nil {
				return err
			}
			checks, err = s.verifySale(ctx, in.Terms.quote())
			return err
		}
		s.rt.CommandWithPre(w, r, action, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			actor := domainkit.ActorID(ctx)
			var buyer *ids.ID
			var unit string
			var e error
			filter := ` (r.access='OPEN' OR EXISTS(SELECT FROM vendor_rfq_invitations i WHERE i.rfq_id=r.id AND i.seller_id=$4)) AND EXISTS(SELECT FROM provider_workspaces WHERE id=$4 AND created_by=$1) `
			party := in.Seller
			if direct {
				filter = `r.access='DIRECT' AND EXISTS(SELECT FROM vendor_supplier_profiles sp WHERE sp.id=$4 AND sp.workspace_id=r.workspace_id) AND NOT EXISTS(SELECT FROM vendor_purchase_reorders x WHERE x.rfq_id=r.id AND x.supplier_id<>$4) AND ` + directStaff
				party = in.Supplier
			}
			e = tx.QueryRow(ctx, `SELECT r.workspace_id,l.unit FROM vendor_rfqs r JOIN vendor_rfq_lines l ON l.rfq_id=r.id WHERE r.id=$2 AND l.id=$3 AND r.created_by IS DISTINCT FROM $1 AND `+activeRFQ+" AND "+filter+" FOR UPDATE OF r", actor, id, in.Line, party).Scan(&buyer, &unit)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, procurementMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if buyer != nil {
				if e = staffRole(ctx, tx, *buyer, vendorRole); e != nil {
					return domainkit.Change{}, e
				}
			} else if direct || in.Terms.Basis != "STOCK" {
				return domainkit.Change{}, procurementInput()
			} else {
				// A private customer invited a specific published revision, not every
				// other product that this supplier might sell in the same category.
				var allowed bool
				e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_rfq_invitations i WHERE i.rfq_id=$1 AND i.seller_id=$2
 AND (i.product_id IS NULL OR (i.product_id=$3 AND i.product_version=$4)))`, id, in.Seller, in.Terms.Product, in.Terms.Revision).Scan(&allowed)
				if e != nil {
					return domainkit.Change{}, e
				}
				if !allowed {
					return domainkit.Change{}, procurementStale()
				}
			}
			b := in.Terms
			if _, e = b.amount(unit, b.Quantity); e != nil {
				return domainkit.Change{}, e
			}
			if direct {
				if e = lockSupplierPrice(ctx, tx, *in.Supplier, in.Line, b); e != nil {
					return domainkit.Change{}, e
				}
				var ok bool
				e = tx.QueryRow(ctx, `SELECT true FROM provider_staff g JOIN vendor_rfqs r ON r.warehouse_id=g.warehouse_id WHERE g.account_id=$1 AND r.id=$2 AND g.state='ACTIVE' AND 'VENDOR_WAREHOUSE'=ANY(g.permissions) FOR SHARE OF g`, actor, id).Scan(&ok)
				if e != nil {
					return domainkit.Change{}, procurementErr(e)
				}
			} else {
				if e = procurementOwner(ctx, tx, *in.Seller); e != nil {
					return domainkit.Change{}, e
				}
				if e = s.lockSupply(ctx, tx, b, checks, *in.Seller, in.Line); e != nil {
					return domainkit.Change{}, e
				}
			}
			if b.Basis == "STOCK" {
				if _, e = purchaseLot(ctx, tx, *in.Seller, in.Line, b, b.Quantity); e != nil {
					return domainkit.Change{}, e
				}
			}
			var bid ids.ID
			version := *in.Version + 1
			if version == 1 {
				e = tx.QueryRow(ctx, `INSERT INTO vendor_supplier_bids(id,rfq_id,line_id,seller_id,supplier_id,submitted_by,version)
 VALUES($1,$2,$3,$4,$5,$6,1) ON CONFLICT DO NOTHING RETURNING id`, ids.New(), id, in.Line, in.Seller, in.Supplier, actor).Scan(&bid)
			} else {
				e = tx.QueryRow(ctx, `UPDATE vendor_supplier_bids SET version=version+1,state='SUBMITTED'
 WHERE line_id=$1 AND submitted_by=$2 AND coalesce(seller_id,supplier_id)=$3 AND version=$4 AND state<>'AWARDED' RETURNING id`, in.Line, actor, party, *in.Version).Scan(&bid)
			}
			if e != nil {
				return domainkit.Change{}, procurementErr(e)
			}
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_bid_versions(bid_id,version,terms,expires_at)
 SELECT $1,$2,$3,$4 FROM vendor_rfq_lines l JOIN vendor_rfqs r ON r.id=l.rfq_id WHERE l.id=$5 AND `+activeRFQ+`
 AND l.qty-l.awarded>=$6::text::numeric AND $4::timestamptz>clock_timestamp() AND $4<=l.due_at
 AND clock_timestamp()+$7::int*interval '1 day'<=l.due_at
 AND (cardinality(l.allowed_brands)=0 OR $8=ANY(l.allowed_brands)) AND (cardinality(l.allowed_grades)=0 OR $9=ANY(l.allowed_grades))`,
				bid, version, b, b.Expires, in.Line, b.Quantity, b.Lead, b.Brand, b.Grade)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, procurementStale()
			}
			e = s.bidEvent(ctx, tx, bid, "SUBMITTED", version)
			return procurementChange("bid_submitted", "supplier_bid", bid, 201, map[string]any{"version": version, "state": "SUBMITTED"}), e
		})
	}
}

func (s *svc) bidEvent(ctx context.Context, tx pgx.Tx, id ids.ID, state string, version int64) error {
	return s.emit(ctx, tx, "artisan.bid.changed.v1", "supplier_bid", id, map[string]any{"id": id, "version": version, "state": state})
}

func (s *svc) bidNote(withdraw bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Bid     ids.ID `json:"bid_id"`
			Version int64  `json:"version"`
			Detail  string `json:"detail"`
		}
		action := "clarified"
		if withdraw {
			action = "withdrawn"
		}
		s.rt.Command(w, r, "procurement."+action, &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if !jobText(in.Detail) {
				return domainkit.Change{}, procurementInput()
			}
			var buyer bool
			e := tx.QueryRow(ctx, `SELECT coalesce(r.created_by=$1,false) FROM vendor_rfqs r JOIN vendor_supplier_bids b ON b.rfq_id=r.id
 WHERE r.id=$2 AND b.id=$3 AND b.version=$4 AND b.state='SUBMITTED' AND `+activeRFQ+` AND
 (r.created_by=$1 OR (b.submitted_by=$1 AND (b.seller_id IS NOT NULL OR `+directStaff+`))) FOR UPDATE OF r,b`, domainkit.ActorID(ctx), id, in.Bid, in.Version).Scan(&buyer)
			if errors.Is(e, pgx.ErrNoRows) || e == nil && buyer && withdraw {
				return domainkit.Change{}, procurementMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			note := ids.New()
			_, e = tx.Exec(ctx, "INSERT INTO vendor_bid_clarifications(id,bid_id,bid_version,from_buyer,detail) VALUES($1,$2,$3,$4,$5)", note, in.Bid, in.Version, buyer, in.Detail)
			if e != nil {
				return domainkit.Change{}, e
			}
			if withdraw {
				if _, e = tx.Exec(ctx, "UPDATE vendor_supplier_bids SET state='WITHDRAWN' WHERE id=$1", in.Bid); e != nil {
					return domainkit.Change{}, e
				}
				e = s.bidEvent(ctx, tx, in.Bid, "WITHDRAWN", in.Version)
			}
			return procurementChange(action, "supplier_bid", in.Bid, 200, map[string]any{"clarification_id": note}), e
		})
	}
}
