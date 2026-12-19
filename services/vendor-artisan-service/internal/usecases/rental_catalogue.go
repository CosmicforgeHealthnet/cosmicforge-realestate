package usecases

import (
	"net/http"
	"strconv"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
)

// Only expose the rate and inspection-backed availability. Neither a
// serial nor the seller's free-text collection instructions are public.
const publicRentalSQL = `SELECT e.id,'VENDOR'::text,cg.category_key,
 jsonb_build_object('id',e.id,'product_id',p.id,'product_version',p.version,'category_key',cg.category_key,
 'category_type_id',p.category_type_id,'title',v.payload->>'title','region',d.region,
 'operator_required',e.operator_required,'site_delivery',coalesce(e.terms->>'site_delivery_terms','')<>'',
 'rate_unit',e.terms->>'rate_unit','rate_minor',e.terms->'rate_minor','currency',e.terms->>'currency',
 'minimum_units',e.terms->'minimum_units','maximum_units',e.terms->'maximum_units','deposit_minor',e.terms->'deposit_minor')` + rentalDirectory + `
 AND ($1::uuid IS NULL OR e.id=$1) AND ($8='' OR d.region=$8)
 AND EXISTS(SELECT FROM searchable s WHERE s.policy_id=pp.id AND s.type_id=p.category_type_id
 AND (s.matches OR strpos(lower(v.payload->>'title'),lower($4))>0))
 AND ($9='' OR e.terms->>'rate_unit'=$9)
 AND (e.terms->>'rate_minor')::bigint >= $10 AND ($11::bigint=0 OR (e.terms->>'rate_minor')::bigint <= $11)
 AND ($12::boolean IS NULL OR e.operator_required=$12)
 AND ($13::boolean IS NULL OR (coalesce(e.terms->>'site_delivery_terms','')<>'')=$13)
 AND e.state='SAFE' AND e.inspection_until>$15 AND rv.expires_at>$15
 AND ($16::integer=0 OR $16 BETWEEN (e.terms->>'minimum_units')::integer AND (e.terms->>'maximum_units')::integer)
 AND NOT EXISTS(SELECT FROM vendor_equipment_logs l WHERE l.equipment_id=e.id AND l.action='maintenance' AND l.starts_at<$15 AND
 (l.ends_at>$14 OR l.version>(SELECT coalesce(max(version),0) FROM vendor_equipment_logs s WHERE s.equipment_id=e.id AND s.action='inspections')))
 AND NOT EXISTS(SELECT FROM vendor_rentals z WHERE z.equipment_id=e.id AND z.starts_at<$15 AND z.ends_at>$14 AND
 (z.state IN ('PAYMENT_PENDING','CONFIRMED','OUT','BREAKDOWN','OVERDUE','RETURNED') OR z.state='HELD' AND z.expires_at>statement_timestamp()))`

func (s *svc) publicRentals(w http.ResponseWriter, r *http.Request) {
	q, err := parseDiscovery(r, 20, "category_type_id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	v := r.URL.Query()
	unit := v.Get("rate_unit")
	start := s.rt.Now().UTC()
	end := start.Add(time.Microsecond)
	units := 0
	invalid := func() {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a supported rental rate and a future start with a whole number of units."))
	}
	if unit != "" && rentalEnd(start, unit, 1).IsZero() {
		invalid()
		return
	}
	if v.Has("starts_at") || v.Has("units") {
		t, e := time.Parse(time.RFC3339, v.Get("starts_at"))
		n, b := strconv.Atoi(v.Get("units"))
		if e != nil || b != nil || !t.After(start) || unit == "" || n < 1 || n > 8784 {
			invalid()
			return
		}
		start, units = t.UTC(), n
		end = rentalEnd(start, unit, n)
		if !end.After(start) || end.Year() > 9999 {
			invalid()
			return
		}
	}
	var operator, delivery *bool
	for k, p := range map[string]**bool{"operator_required": &operator, "site_delivery": &delivery} {
		if v.Has(k) {
			raw := v.Get(k)
			if raw != "true" && raw != "false" {
				invalid()
				return
			}
			b := raw == "true"
			*p = &b
		}
	}
	var out domainkit.RentalResults
	if err = s.discover(r, q, publicRentalSQL, &out.Items, &out.Facets, unit, q.MinPrice, q.MaxPrice, operator, delivery, start, end, units); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if len(out.Items) > q.Limit {
		out.Next = out.Items[q.Limit-1].ID.String()
		out.Items = out.Items[:q.Limit]
	}
	w.Header().Set("Cache-Control", "no-store")
	domainkit.Data(w, http.StatusOK, out)
}
