package usecases

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"reflect"
	"slices"
)

// A serial is linked to a product, not to an arbitrary variant. Only a
// single-variant published rental can be represented as this SKU.
func lockOperatorPackage(ctx context.Context, tx pgx.Tx, p *domainkit.MixedPackage, create bool) error {
	var rates domainkit.EquipmentRates
	var title, label, region, category string
	g := p.Goods.CommerceLine
	err := tx.QueryRow(ctx, `SELECT e.terms,v.payload->>'title',v.payload#>>'{variants,0,label}',d.region,
 (SELECT key FROM provider_taxonomy_nodes WHERE id=p.category_type_id)`+rentalDirectory+`
 AND e.id=$1 AND e.product_id=$2 AND e.product_version=$3 AND e.inspection_until>now() AND e.state='SAFE'
 AND v.payload#>>'{attributes,unit_of_sale}'='PIECE' AND jsonb_array_length(v.payload->'variants')=1 AND v.payload#>>'{variants,0,id}'=$4
 FOR SHARE OF e,p,d`, p.Equipment.Equipment, g.Product, g.Revision, g.Variant.String()).Scan(&rates, &title, &label, &region, &category)
	if err != nil {
		return mixedError(err)
	}
	rows, err := tx.Query(ctx, publicOfferings+` AND s.id=$1 AND s.version=$2 AND n.key=`+operatorTrade, p.Service.ID, p.Service.Version, category)
	if err != nil {
		return err
	}
	service, err := pgx.CollectExactlyOneRow(rows, scanPublicService)
	if err != nil {
		return mixedError(err)
	}
	if !fixedVisit(service, false) || service.Currency != "NGN" || !slices.Contains(service.Areas, region) || rates.Currency != "NGN" || rates.Minimum < 1 || rates.Maximum < rates.Minimum || rates.Rate <= 0 || rates.Rate > 9000000000000000/int64(rates.Maximum) {
		return mixedChanged()
	}
	offer := domainkit.OperatorOffer{Equipment: p.Equipment.Equipment, Region: region, Unit: rates.Unit, Rate: rates.Rate, Deposit: rates.Deposit, Minimum: rates.Minimum, Maximum: rates.Maximum, Separate: true}
	line := domainkit.QuotedLine{CommerceLine: g, Title: title, Label: label, Pricing: "RENTAL", Amount: rates.Rate * int64(rates.Minimum)}
	if !create && (*p.Equipment != offer || !reflect.DeepEqual(service, p.Service) || !reflect.DeepEqual(line, p.Goods)) {
		return mixedChanged()
	}
	p.Equipment, p.Goods, p.Service = &offer, line, service
	return nil
}

// Equipment and operator contracts use two disclosed collections. The buyer
// retains any earlier confirmed appointment when the equipment is unavailable.
func operatorOffer(ctx context.Context, db querier, t domainkit.RentalTerms, buyer, packageID ids.ID, version int64, lock bool) (domainkit.MixedPackage, *domainkit.OperatorHire, error) {
	var p domainkit.MixedPackage
	var terms domainkit.BookingTerms
	var consent string
	query := `SELECT p.snapshot,b.snapshot,b.digest FROM provider_mixed_packages p JOIN artisan_service_bookings b ON b.id=$3
 JOIN artisan_service_slots a ON a.id=b.slot_id AND a.service_id=p.service_id AND a.service_version=(p.snapshot#>>'{service,version}')::bigint
 WHERE p.id=$1 AND p.version=$2 AND b.buyer_ref=$4 AND b.state='CONFIRMED' AND b.accepted_at IS NOT NULL AND ` + activeMixed
	if lock {
		query += " FOR SHARE OF p,b,a"
	}
	if e := db.QueryRow(ctx, query, packageID, version, *t.Operator, buyer).Scan(&p, &terms, &consent); e != nil {
		return p, nil, mixedError(e)
	}
	offer := p.Equipment
	if offer == nil || offer.Equipment != t.Equipment || offer.Region != t.Region || offer.Unit != t.Unit || offer.Rate != t.Rate || offer.Deposit != t.Deposit || offer.Minimum != t.Minimum || offer.Maximum != t.Maximum || !offer.Separate ||
		p.Goods.Product != t.Product || p.Goods.Revision != t.Revision || p.Dependency != "OPERATOR_BEFORE_HIRE" ||
		terms.Quote != nil || terms.Contract != nil || !reflect.DeepEqual(terms.Service, p.Service) || len(consent) != 64 {
		return p, nil, mixedChanged()
	}
	return p, &domainkit.OperatorHire{Package: p.ID, Version: p.Version, Name: p.Name, Service: p.Service.ID, Scope: p.Service.Scope, Rate: p.Service.Rate, Consent: consent, Cancellation: p.Cancellation, Separate: true, Partnership: p.Partnership}, nil
}

func selectOperatorPackage(ctx context.Context, db querier, in domainkit.RentalInput, t *domainkit.RentalTerms) error {
	if in.Package == nil && in.Revision == 0 {
		return nil
	}
	if in.Package == nil || in.Package.ValidateV7() != nil || in.Revision <= 0 || t.Operator == nil || t.Operator.ValidateV7() != nil {
		return mixedChanged()
	}
	_, hire, e := operatorOffer(ctx, db, *t, domainkit.ActorID(ctx), *in.Package, in.Revision, false)
	if e == nil {
		t.Package = hire
	}
	return e
}

func validateOperatorHire(ctx context.Context, tx pgx.Tx, c rentalEligibility, t domainkit.RentalTerms, buyer ids.ID) error {
	hire := t.Package
	if hire == nil {
		return nil
	}
	if t.Operator == nil || len(c.vendor.scopes) != 1 || len(c.operator.scopes) != 1 {
		return mixedChanged()
	}
	p, current, e := operatorOffer(ctx, tx, t, buyer, hire.Package, hire.Version, true)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(current, hire) {
		return mixedChanged()
	}
	seller, operator := c.vendor.scopes[0], c.operator.scopes[0]
	if e := requireIntake(ctx, tx, "ARTISAN", operator.Workspace); e != nil {
		return e
	}
	if p.Partnership != nil {
		return checkPartnership(ctx, tx, p.ID, p.Partnership.Digest, operator, &seller, true)
	}
	if seller.Workspace != operator.Workspace || seller.LegalProof != operator.LegalProof {
		return mixedChanged()
	}
	return nil
}
