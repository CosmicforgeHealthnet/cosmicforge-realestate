package usecases

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

func (s *svc) publishBusinessRFQ(w http.ResponseWriter, r *http.Request) {
	var in domainkit.SupplyRFQDispatch
	var g domainkit.SupplyRFQ
	pre := func(ctx context.Context) error {
		if in.Request.ValidateV7() != nil {
			return procurementInput()
		}
		ctx = requestcontext.WithActor(ctx, requestcontext.Actor{})
		path := "/procurement/requests/" + in.Request.String()
		if in.Owner != nil {
			if !sourceCaller(ctx, "OWNER") || !in.Organisation.IsZero() || in.Owner.ValidateV7() != nil || s.rt.Owner == nil {
				return procurementInput()
			}
			var envelope struct{ Data domainkit.SupplyRFQ }
			if e := s.rt.Owner.Do(ctx, httpx.Request{Method: "GET", Path: domainkit.OwnerPrefix + path}, &envelope); e != nil {
				return httpx.ToAppError(e)
			}
			g = envelope.Data
			if g.Owner == nil || *g.Owner != *in.Owner {
				return procurementStale()
			}
		} else {
			if !sourceCaller(ctx, "BUSINESS") || in.Organisation.ValidateV7() != nil {
				return procurementInput()
			}
			if e := s.rt.CallBusiness(ctx, in.Organisation, "GET", path, "", nil, &g); e != nil {
				return e
			}
			if g.Owner != nil {
				return procurementStale()
			}
		}
		if !g.Valid(s.rt.Now()) || g.Organisation != in.Organisation || g.ID != in.Request || g.Approval.ValidateV7() != nil {
			return procurementStale()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "procurement.publish-business", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		access := "LIMITED"
		if len(g.Sellers) == 1 {
			access = "PRIVATE"
		}
		tag, e := tx.Exec(ctx, `INSERT INTO vendor_rfqs(id,business_id,owner_account_id,source_digest,source_region,access,deadline,currency,budget)
 SELECT $1,CASE WHEN $8::uuid IS NULL THEN $2::uuid END,$8,$3,$4,$5,$6,'NGN',$7 WHERE $6::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING`, g.ID, g.Organisation, g.Digest, g.Region, access, g.Deadline, g.Ceiling, g.Owner)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, procurementStale()
		}
		for _, seller := range g.Sellers {
			if e = staffRole(ctx, tx, seller, vendorRole); e != nil {
				return domainkit.Change{}, e
			}
			if _, e = tx.Exec(ctx, "INSERT INTO vendor_rfq_invitations(rfq_id,seller_id) VALUES($1,$2)", g.ID, seller); e != nil {
				return domainkit.Change{}, e
			}
		}
		for _, line := range g.Lines {
			if !jobText(line.Specification) || !validOptions(line.Brands) || !validOptions(line.Grades) {
				return domainkit.Change{}, procurementInput()
			}
			tag, e = tx.Exec(ctx, `INSERT INTO vendor_rfq_lines(id,rfq_id,type_id,specification,allowed_brands,allowed_grades,qty,unit,due_at)
 SELECT $1,$2,$3,$4,coalesce($5::text[],'{}'),coalesce($6::text[],'{}'),$7::text::numeric,$8,$9
 FROM provider_taxonomy_nodes n JOIN provider_taxonomy_seed_units u ON u.code=$8
 WHERE n.id=$3 AND n.level='PRODUCT_TYPE' AND n.role='VENDOR' ON CONFLICT DO NOTHING`, line.ID, g.ID, line.Type, line.Specification, line.Brands, line.Grades, line.Quantity, line.Unit, line.Due)
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, procurementStale()
			}
		}
		return procurementChange("published", "rfq", g.ID, 201, map[string]any{"version": 1, "state": "OPEN"}), s.rfqEvent(ctx, tx, g.ID, "OPEN", 1)
	})
}

func (t supplyTerms) businessOffer(ref domainkit.SupplyAwardRef, seller ids.ID, unit string, due time.Time) (domainkit.SupplyOffer, error) {
	if t.Basis != "STOCK" || t.validate(false) != nil {
		return domainkit.SupplyOffer{}, procurementStale()
	}
	v := domainkit.SupplyOffer{Award: ref, Seller: seller, Product: *t.Product, Variant: *t.SKU, Revision: t.Revision, Unit: unit, Quantity: t.Quantity, Price: t.UnitMinor, Tax: *t.Tax, Shipping: *t.Shipping, Brand: t.Brand, Grade: t.Grade, Lead: t.Lead, Warranty: t.Warranty, Detail: t.Detail, Expires: t.Expires.UTC(), Due: due.UTC()}
	v.Award.Digest = v.ComputeDigest()
	return v, nil
}

func (s *svc) readBusinessRFQ(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	var org, owner *ids.ID
	query := r.URL.Query()
	switch {
	case sourceCaller(r.Context(), "BUSINESS") && !query.Has("owner_account_id") && len(query["organisation_id"]) == 1:
		who, err := ids.ParseV7(query.Get("organisation_id"))
		if err == nil {
			org = &who
		}
	case sourceCaller(r.Context(), "OWNER") && !query.Has("organisation_id") && len(query["owner_account_id"]) == 1:
		who, err := ids.ParseV7(query.Get("owner_account_id"))
		if err == nil {
			owner = &who
		}
	}
	if e != nil || org == nil && owner == nil {
		domainkit.Fail(w, r, procurementMissing())
		return
	}
	var out domainkit.SupplyRFQStatus
	out.Request = id
	out.Offers = []domainkit.SupplyOffer{}
	rows, e := s.rt.Pool.Query(r.Context(), `SELECT r.source_digest,CASE WHEN r.deadline<=clock_timestamp() AND r.state IN ('OPEN','PARTIALLY_AWARDED') THEN 'EXPIRED' ELSE r.state END,r.version,r.committed,
 v.line_id,v.bid_id,v.version,v.seller_id,v.unit,v.due_at,v.terms FROM vendor_rfqs r
 LEFT JOIN LATERAL (SELECT b.line_id,b.id bid_id,b.version,b.seller_id,l.unit,l.due_at,q.terms FROM vendor_supplier_bids b
 JOIN vendor_bid_versions q ON q.bid_id=b.id AND q.version=b.version JOIN vendor_rfq_lines l ON l.id=b.line_id
 WHERE b.rfq_id=r.id AND b.state='SUBMITTED' AND q.expires_at>clock_timestamp() AND `+activeRFQ+`)v ON TRUE
 WHERE r.id=$1 AND (r.business_id=$2 OR r.owner_account_id=$3) ORDER BY v.bid_id`, id, org, owner)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var line, bid, seller *ids.ID
		var version *int64
		var unit *string
		var due *time.Time
		var terms *supplyTerms
		if e = rows.Scan(&out.Digest, &out.State, &out.Version, &out.Committed, &line, &bid, &version, &seller, &unit, &due, &terms); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if bid != nil {
			v, e := terms.businessOffer(domainkit.SupplyAwardRef{Request: id, Line: *line, Version: out.Version, Bid: *bid, BidVersion: *version}, *seller, *unit, *due)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			out.Offers = append(out.Offers, v)
		}
	}
	if e = rows.Err(); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if out.Version < 1 {
		domainkit.Fail(w, r, procurementMissing())
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, out)
}
