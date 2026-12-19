package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) customerRFQ(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	buyer := domainkit.ActorID(r.Context())
	if !signedBuyer(r.Context(), buyer) {
		domainkit.Fail(w, r, procurementMissing())
		return
	}
	var input domainkit.CustomerRFQ
	s.rt.Command(w, r, "procurement.customer_request", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !input.Valid(s.rt.Now()) {
			return domainkit.Change{}, procurementInput()
		}
		id := ids.New()
		access := "PRIVATE"
		if len(input.Products) > 1 {
			access = "LIMITED"
		}
		digest := input.Digest(buyer)
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_rfqs(id,marketplace_buyer_id,source_digest,source_region,access,deadline,currency,budget)
 SELECT $1,$2,$3,$4,$5,$6,'NGN',$7 WHERE $6::timestamptz>clock_timestamp() AND $8::timestamptz>$6`, id, buyer, digest, input.Region, access, input.Deadline, input.Budget, input.Due)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementInput()
		}
		var category ids.ID
		for i, p := range input.Products {
			var seller, leaf ids.ID
			// Resolve workspace IDs only inside Provider and reuse the public
			// publication, role, credential, policy and recall filters.
			e = tx.QueryRow(ctx, `SELECT p.workspace_id,p.category_type_id`+publicProductSource+`
 AND p.id=$1 AND p.version=$2 AND v.payload->'listing_modes' ? 'RFQ' AND rule.policy->'listing_modes' ? 'RFQ'
 AND v.payload->'attributes'->>'unit_of_sale'=$3 AND v.payload->>'currency'='NGN'
 FOR SHARE OF p,g,c,r`, p.ID, p.Version, input.Unit).Scan(&seller, &leaf)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, procurementMissing()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if i > 0 && category != leaf {
				return domainkit.Change{}, procurementInput()
			}
			category = leaf
			tag, e = tx.Exec(ctx, `INSERT INTO vendor_rfq_invitations(rfq_id,seller_id,product_id,product_version)
 VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, id, seller, p.ID, p.Version)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, procurementInput()
			}
		}
		// No free text, buyer identity or private address is sent to bidders.
		_, e = tx.Exec(ctx, `INSERT INTO vendor_rfq_lines(id,rfq_id,type_id,specification,allowed_brands,allowed_grades,qty,unit,due_at)
 VALUES($1,$2,$3,'Quote the invited listing and revision','{}','{}',$4::text::numeric,$5,$6)`, ids.New(), id, category, input.Quantity, input.Unit, input.Due)
		if e != nil {
			return domainkit.Change{}, e
		}
		return procurementChange("customer_requested", "rfq", id, 201, map[string]any{"digest": digest, "version": 1, "state": "OPEN"}), s.rfqEvent(ctx, tx, id, "OPEN", 1)
	})
}

func (s *svc) cancelCustomerRFQ(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	actor := domainkit.ActorID(r.Context())
	if err != nil || !signedBuyer(r.Context(), actor) {
		domainkit.Fail(w, r, procurementMissing())
		return
	}
	var in domainkit.CustomerRFQCancel
	s.rt.Command(w, r, "procurement.cancel_customer_request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var receipt domainkit.CustomerRFQReceipt
		e := tx.QueryRow(ctx, `UPDATE vendor_rfqs SET state='CANCELLED',version=version+1 WHERE id=$1 AND marketplace_buyer_id=$2
 AND version=$3 AND source_digest=$4 AND state='OPEN' AND deadline>clock_timestamp() RETURNING id,source_digest,state,version`, id, actor, in.Version, in.Digest).Scan(&receipt.ID, &receipt.Digest, &receipt.State, &receipt.Version)
		if e != nil {
			return domainkit.Change{}, procurementErr(e)
		}
		return domainkit.Change{Body: receipt, Audit: &audit.Event{Action: "procurement.customer_cancelled", TargetType: "rfq", TargetID: id}}, s.rfqEvent(ctx, tx, id, receipt.State, receipt.Version)
	})
}

func (s *svc) readCustomerRFQ(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx := r.Context()
	id, e := pathID(r)
	buyer := domainkit.ActorID(ctx)
	if e != nil || !signedBuyer(ctx, buyer) {
		domainkit.Fail(w, r, procurementMissing())
		return
	}
	var v domainkit.CustomerRFQView
	v.Buyer = &buyer
	q := &v.Request
	e = s.rt.Pool.QueryRow(ctx, `SELECT f.id,f.source_digest,f.version,CASE WHEN f.state='OPEN' AND f.deadline<=clock_timestamp() THEN 'EXPIRED' ELSE f.state END,
 f.budget,f.source_region,f.deadline,l.due_at,trim_scale(l.qty)::text,l.unit,
 (SELECT jsonb_agg(jsonb_build_object('product_id',i.product_id,'product_version',i.product_version) ORDER BY i.product_id) FROM vendor_rfq_invitations i WHERE i.rfq_id=f.id),
 coalesce((SELECT jsonb_agg(jsonb_build_object('id',b.id,'version',b.version,'product_id',i.product_id,'product_version',i.product_version,
 'sku_id',t.terms->'sku_id','quantity',t.terms->'quantity','unit_minor',t.terms->'unit_minor','tax_per_unit_minor',t.terms->'tax_per_unit_minor',
 'shipping_per_unit_minor',t.terms->'shipping_per_unit_minor','lead_days',t.terms->'lead_days','expires_at',t.expires_at) ORDER BY b.id)
 FROM vendor_supplier_bids b JOIN vendor_bid_versions t ON t.bid_id=b.id AND b.version=t.version
 JOIN vendor_rfq_invitations i ON i.rfq_id=b.rfq_id AND i.seller_id=b.seller_id
 JOIN LATERAL (SELECT p.id `+publicProductSource+` AND p.id=i.product_id AND p.version=i.product_version AND listed.available
 AND EXISTS(SELECT FROM vendor_stock_lots lot WHERE lot.sku_id=(t.terms->>'sku_id')::uuid AND lot.workspace_id=i.seller_id
 AND lot.unit=l.unit AND lot.owner_ref='VENDOR' AND (lot.expires_at IS NULL OR lot.expires_at>l.due_at)
 AND lot.on_hand>=(t.terms->>'quantity')::numeric+(SELECT coalesce(sum(h.qty),0) FROM vendor_stock_reservations h
 WHERE h.lot_id=lot.id AND h.state='HELD' AND h.expires_at>clock_timestamp()))) live ON true
 WHERE b.line_id=l.id AND b.state='SUBMITTED' AND f.state='OPEN' AND f.deadline>clock_timestamp() AND t.expires_at>clock_timestamp()),'[]'::jsonb)
 FROM vendor_rfqs f JOIN vendor_rfq_lines l ON l.rfq_id=f.id WHERE f.id=$1 AND f.marketplace_buyer_id=$2`, id, buyer).Scan(
		&v.ID, &v.Digest, &v.Version, &v.State, &q.Budget, &q.Region, &q.Deadline, &q.Due, &q.Quantity, &q.Unit, &q.Products, &v.Offers)
	if errors.Is(e, pgx.ErrNoRows) {
		e = procurementMissing()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if q.Digest(buyer) != v.Digest {
		domainkit.Fail(w, r, procurementStale())
		return
	}
	if v.State != "OPEN" {
		v.Offers = []domainkit.CustomerRFQOffer{}
	}
	domainkit.Data(w, http.StatusOK, v)
}

func (s *svc) customerRFQHistory(w http.ResponseWriter, r *http.Request) {
	if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
		domainkit.Fail(w, r, procurementMissing())
		return
	}
	s.privatePage(w, r, `SELECT id,jsonb_build_object('id',id,'buyer_id',marketplace_buyer_id,'version',version,'digest',source_digest,
 'state',CASE WHEN state='OPEN' AND deadline<=clock_timestamp() THEN 'EXPIRED' ELSE state END,'deadline',deadline,'budget_minor',budget,'region',source_region)
 FROM vendor_rfqs WHERE marketplace_buyer_id=$1 AND ($2::uuid IS NULL OR id<$2) ORDER BY id DESC LIMIT 51`)
}
