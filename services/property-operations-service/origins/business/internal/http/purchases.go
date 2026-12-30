package businesshttp

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
)

// ReleasePurchase retires a company's record of a place whose buyer has been
// recognised, and returns what the buyer's own record starts from. Its
// history, sale and accounts stay with the company. Open business stops it.
func ReleasePurchase(ctx context.Context, tx pgx.Tx, store *outbox.Store, org ids.ID, h passport.Handover) (passport.Asset, error) {
	var a passport.Asset
	place := h.Property
	if h.Unit != nil {
		place = *h.Unit
	}
	n, err := portfolio.Get(ctx, tx, org, place)
	if err != nil {
		return a, err
	}
	root, err := portfolio.Get(ctx, tx, org, h.Property)
	if err != nil {
		return a, err
	}
	var actor ids.ID
	if err = tx.QueryRow(ctx, `SELECT representative_account_id FROM organisations WHERE id=$1`, org).Scan(&actor); err != nil {
		return a, err
	}
	nodes, err := portfolio.PhysicalSubtree(ctx, tx, org, place)
	if err != nil {
		return a, err
	}
	all := make([]ids.ID, 0, len(nodes))
	for _, x := range nodes {
		all = append(all, x.ID)
	}
	var busy string
	if err = tx.QueryRow(ctx, `SELECT CASE
 WHEN EXISTS(SELECT FROM tenancies WHERE organisation_id=$1 AND state IN ('PENDING_SIGNATURE','ACTIVE','NOTICE_GIVEN') AND (scope_id=ANY($2) OR subject_id=ANY($2))) THEN 'tenancy'
 WHEN EXISTS(SELECT FROM maintenance_requests WHERE organisation_id=$1 AND state IN ('TRIAGED','WORK_ORDER_CREATED') AND (scope_id=ANY($2) OR subject_id=ANY($2))) THEN 'maintenance request'
 WHEN EXISTS(SELECT FROM reservations WHERE organisation_id=$1 AND property_id=ANY($2) AND state IN ('HOLD','PENDING_PAYMENT','PENDING_APPROVAL','CONFIRMED','CHECKED_IN','DISPUTED')) THEN 'reservation'
 ELSE '' END`, org, all).Scan(&busy); err != nil {
		return a, err
	}
	if busy != "" {
		return a, apperrors.Conflict("HOLDER_HAS_ACTIVE_BUSINESS", "The seller's record has an active "+busy+".")
	}
	a = assetOf(n, root, h.Unit != nil)
	rows, err := tx.Query(ctx, `SELECT coalesce(nullif(p.attributes->>'cadastral_reference',''),nullif(p.attributes->>'survey_reference','')),p.attributes->>'area_square_metres' FROM inventory_nodes p
 WHERE p.organisation_id=$1 AND p.kind='PARCEL' AND (p.id=$2 OR EXISTS(SELECT FROM inventory_edges e WHERE e.organisation_id=$1 AND e.parent_id=p.id AND e.child_id=$2)) ORDER BY p.id`, org, place)
	if err != nil {
		return a, err
	}
	for rows.Next() {
		var ref, area *string
		if err = rows.Scan(&ref, &area); err != nil {
			rows.Close()
			return a, err
		}
		if ref != nil {
			p := passport.AssetParcel{Reference: *ref}
			if area != nil {
				p.AreaSqm = wholeMetres(*area)
			}
			a.Parcels = append(a.Parcels, p)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return a, err
	}
	// Children first: a live child needs a live parent.
	for i, j := 0, len(nodes)-1; i < j; i, j = i+1, j-1 {
		nodes[i], nodes[j] = nodes[j], nodes[i]
	}
	for _, x := range nodes {
		to := "RETIRED"
		if x.State == "DRAFT" {
			to = "ARCHIVED"
		}
		if x.State == "RETIRED" || x.State == "ARCHIVED" {
			continue
		}
		before, err := portfolio.Get(ctx, tx, org, x.ID)
		if err != nil {
			return a, err
		}
		if _, err = tx.Exec(ctx, `UPDATE inventory_nodes SET state=$3,version=version+1,updated_at=now(),updated_by=$4 WHERE organisation_id=$1 AND id=$2`, org, x.ID, to, actor); err != nil {
			return a, err
		}
		if err = (portfolio.Repository{Outbox: store}).Commit(ctx, tx, org, x.ID, actor, "SOLD", &before); err != nil {
			return a, err
		}
	}
	return a, audit(ctx, tx, tenant{Organisation: org, Account: actor}, "PURCHASE_RELEASED", "inventory_node", place, map[string]any{"sale_id": h.Sale})
}

func assetOf(n, root portfolio.Node, unit bool) passport.Asset {
	first := func(a, b string) string {
		if strings.TrimSpace(a) != "" {
			return strings.TrimSpace(a)
		}
		return strings.TrimSpace(b)
	}
	a := passport.Asset{Category: "RESIDENTIAL", Type: "OTHER", Title: n.Name, Unit: unit, Line1: first(n.Attributes.Address, root.Attributes.Address),
		City: first(n.Attributes.City, root.Attributes.City), Country: first(n.Attributes.Jurisdiction, root.Attributes.Jurisdiction)}
	a.State = a.City
	if a.Latitude, a.Longitude = n.Attributes.Latitude, n.Attributes.Longitude; a.Latitude == nil {
		a.Latitude, a.Longitude = root.Attributes.Latitude, root.Attributes.Longitude
	}
	class := strings.ToUpper(first(n.Attributes.Classification, root.Attributes.Classification))
	switch {
	case n.Kind == portfolio.Parcel || strings.Contains(class, "LAND"):
		a.Category, a.Type = "LAND", "PLOT"
	case strings.Contains(class, "COMMERCIAL") || strings.Contains(class, "OFFICE") || strings.Contains(class, "RETAIL") || strings.Contains(class, "INDUSTRIAL"):
		a.Category, a.Type = "COMMERCIAL", "COMMERCIAL_SPACE"
	case unit:
		a.Type = "APARTMENT"
	}
	if unit {
		a.Title = n.Name + ", " + root.Name
		if a.Line1 != "" {
			a.Line1 = n.Name + ", " + a.Line1
		}
	}
	a.FloorSqm = wholeMetres(n.Attributes.AreaSquareMetres)
	if beds := n.Attributes.Beds; beds != nil && *beds <= 500 {
		b := int32(*beds)
		a.Bedrooms = &b
	}
	return a
}

func wholeMetres(v string) *int32 {
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || f < 1 || f > 100000000 {
		return nil
	}
	n := int32(math.Round(f))
	return &n
}

// ReceivePurchase opens the buying company's own record of the place, as a
// draft in its first active branch. Activation keeps its ordinary checks.
func ReceivePurchase(ctx context.Context, tx pgx.Tx, store *outbox.Store, h passport.Handover, a passport.Asset) (ids.ID, error) {
	var branch, representative ids.ID
	var timezone, currency string
	err := tx.QueryRow(ctx, `SELECT b.id,o.representative_account_id,b.timezone,b.currency FROM branches b JOIN organisations o ON o.id=b.organisation_id WHERE o.id=$1 AND o.state='ACTIVE' AND b.status='ACTIVE' ORDER BY b.id LIMIT 1`, h.Organisation).
		Scan(&branch, &representative, &timezone, &currency)
	if err != nil {
		if err == pgx.ErrNoRows {
			err = apperrors.Conflict("COMPANY_NOT_READY", "The company needs an active branch before it can receive a property.")
		}
		return ids.Nil, err
	}
	if representative != h.Account {
		return ids.Nil, apperrors.Conflict("COMPANY_AUTHORITY_REQUIRED", "Only the company's representative may receive a property for it.")
	}
	id := ids.New()
	n := portfolio.Node{ID: id, OrganisationID: h.Organisation, BranchID: branch, Kind: portfolio.Property, Code: "PUR-" + strings.ToUpper(id.String()[24:]), Name: a.Title, State: "DRAFT",
		Timezone: timezone, Currency: currency, PolicyCode: "STANDARD", PolicyVersion: 1,
		Attributes: portfolio.Attributes{Classification: a.Category, Address: a.Line1, City: a.City, Jurisdiction: a.Country, Latitude: a.Latitude, Longitude: a.Longitude}}
	if a.FloorSqm != nil {
		n.Attributes.AreaSquareMetres = strconv.Itoa(int(*a.FloorSqm))
	}
	if len(a.Parcels) > 0 {
		n.Attributes.CadastralReference = a.Parcels[0].Reference
	}
	if err = portfolio.Create(ctx, tx, n, nil, ids.Nil, representative); err != nil {
		return ids.Nil, err
	}
	if err = (portfolio.Repository{Outbox: store}).Commit(ctx, tx, h.Organisation, id, representative, "CREATED", nil); err != nil {
		return ids.Nil, err
	}
	return id, audit(ctx, tx, tenant{Organisation: h.Organisation, Account: representative}, "PURCHASE_RECEIVED", "inventory_node", id, map[string]any{"sale_id": h.Sale})
}
