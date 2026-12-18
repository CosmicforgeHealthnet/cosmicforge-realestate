package usecases

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) businessAward(w http.ResponseWriter, r *http.Request) {
	s.submitManagedSupply(w, r, true)
}

// A signed Business grant is the purchase order. Atomically consume the
// approved bid revision and lock the negotiated subtotal before reserving
// inventory. Any later failure rolls back the entire award.
func (s *svc) awardBusinessStock(ctx context.Context, tx pgx.Tx, rec *managedRecord, g domainkit.ManagedGrant, in domainkit.ManagedDispatch, checks saleChecks, q domainkit.CommerceQuote) error {
	t := g.Terms
	ref := *t.RFQ
	var terms supplyTerms
	var seller ids.ID
	var unit string
	var due time.Time
	e := tx.QueryRow(ctx, `SELECT b.seller_id,v.terms,l.unit,l.due_at FROM vendor_rfqs r JOIN vendor_rfq_lines l ON l.rfq_id=r.id
 JOIN vendor_supplier_bids b ON b.line_id=l.id JOIN vendor_bid_versions v ON v.bid_id=b.id AND v.version=b.version
 WHERE r.id=$1 AND (($7='BUSINESS' AND r.business_id=$2) OR ($7='OWNER' AND r.owner_account_id=$8)) AND r.version=$3 AND l.id=$4 AND b.id=$5 AND b.version=$6
 AND v.expires_at>clock_timestamp() AND b.state='SUBMITTED' AND `+activeRFQ+` FOR UPDATE OF r,l,b`,
		ref.Request, in.Organisation, ref.Version, ref.Line, ref.Bid, ref.BidVersion, in.Source, g.Actor).Scan(&seller, &terms, &unit, &due)
	if e != nil {
		return procurementErr(e)
	}
	offer, e := terms.businessOffer(ref, seller, unit, due)
	if e != nil || !offer.Matches(t, s.rt.Now()) {
		return procurementStale()
	}
	if e = s.lockSupply(ctx, tx, terms, checks, seller, ref.Line); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `UPDATE vendor_rfq_lines SET awarded=awarded+$2::text::numeric WHERE id=$1 AND qty-awarded>=$2::text::numeric`, ref.Line, t.Quantity)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return procurementStale()
	}
	var state string
	e = tx.QueryRow(ctx, `UPDATE vendor_rfqs r SET committed=committed+$2,version=version+1,
 state=CASE WHEN EXISTS(SELECT FROM vendor_rfq_lines WHERE rfq_id=r.id AND awarded<qty) THEN 'PARTIALLY_AWARDED' ELSE 'AWARDED' END
 WHERE r.id=$1 AND r.budget-r.committed>=$2 AND `+activeRFQ+` AND $3::timestamptz>clock_timestamp() RETURNING state`,
		ref.Request, t.Amount, terms.Expires).Scan(&state)
	if e != nil {
		return procurementErr(e)
	}
	if _, e = tx.Exec(ctx, "UPDATE vendor_supplier_bids SET state='AWARDED' WHERE id=$1", ref.Bid); e != nil {
		return e
	}
	if e = s.rfqEvent(ctx, tx, ref.Request, state, ref.Version+1); e != nil {
		return e
	}
	if e = s.bidEvent(ctx, tx, ref.Bid, "AWARDED", ref.BidVersion); e != nil {
		return e
	}
	line := domainkit.QuotedLine{CommerceLine: q.Lines[0].CommerceLine, Amount: t.Amount - t.Tax, Pricing: "RFQ", Delivery: terms.Detail, Warranty: terms.Warranty}
	e = tx.QueryRow(ctx, `SELECT v.payload->>'title',coalesce(k->>'label',''),coalesce(v.payload->>'return_terms',''),
 coalesce((v.payload->>'return_window_days')::int,0),coalesce((v.payload->>'warranty_days')::int,0),coalesce(v.payload->>'warranty_issuer','')
 FROM vendor_product_versions v CROSS JOIN LATERAL jsonb_array_elements(v.payload->'variants') k
 WHERE v.product_id=$1 AND v.version=$2 AND k->>'id'=$3`, offer.Product, offer.Revision, offer.Variant.String()).Scan(&line.Title, &line.Label, &line.Returns, &line.ReturnDays, &line.WarrantyDays, &line.Issuer)
	if e != nil {
		return procurementErr(e)
	}
	return rec.reserveQuoted(ctx, tx, t, checks, line)
}
