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

func rentalEnd(start time.Time, unit string, count int) time.Time {
	if count < 1 || count > 8784 {
		return time.Time{}
	}
	switch unit {
	case "HOUR":
		return start.Add(time.Duration(count) * time.Hour)
	case "DAY":
		return start.AddDate(0, 0, count)
	case "WEEK":
		return start.AddDate(0, 0, 7*count)
	case "MONTH":
		first := time.Date(start.Year(), start.Month(), 1, start.Hour(), start.Minute(), start.Second(), start.Nanosecond(), time.UTC).AddDate(0, count, 0)
		return first.AddDate(0, 0, min(start.Day(), first.AddDate(0, 1, -1).Day())-1)
	}
	return time.Time{}
}

const rentalDirectory = ` FROM vendor_equipment e
 JOIN vendor_products p ON p.id=e.product_id AND e.product_version=p.version AND p.state='PUBLISHED' AND p.recall_state=''
 JOIN vendor_product_versions v ON v.product_id=p.id AND p.version=v.version AND v.payload->'listing_modes' ? 'RENTAL'
 JOIN vendor_publication_reviews pr ON pr.product_id=p.id AND pr.version=p.version AND pr.decision='KEEP'
 JOIN provider_publication_policies pp ON pp.id=pr.policy_id AND pp.policy->'listing_modes' ? 'RENTAL' AND pp.policy->>'retired'='false'
 JOIN provider_category_grants cg ON cg.category_case_id=pr.category_case_id AND cg.state='ACTIVE'
 JOIN provider_eligibility_reviews rv ON rv.category_case_id=cg.category_case_id AND rv.state='APPROVED' AND rv.expires_at>now()
 JOIN provider_role_grants g ON g.id=cg.role_id AND g.workspace_id=e.workspace_id AND g.state='ACTIVE' AND g.role='VENDOR'
 JOIN provider_workspaces w ON w.id=e.workspace_id AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=g.workspace_id AND ip.role=g.role) JOIN domain_accounts a ON a.id=w.created_by AND a.status='ACTIVE'
 JOIN vendor_warehouses d ON d.id=e.warehouse_id
 WHERE d.closed_at IS NULL AND w.closed_at IS NULL AND p.workspace_id=e.workspace_id AND d.workspace_id=e.workspace_id
 AND NOT EXISTS(SELECT FROM provider_evidence_signals sig WHERE sig.source_kind='media' AND sig.precedence>=3
 AND (v.payload->'media_ids' ? sig.source_id::text OR v.payload->'attributes'->'safety_document_refs' ? sig.source_id::text OR v.payload->'attributes'->'certification_refs' ? sig.source_id::text))
 AND pp.id=(SELECT id FROM provider_publication_policies WHERE type_id=p.category_type_id AND effective_at<=statement_timestamp() ORDER BY revision DESC LIMIT 1) `

func (s *svc) rentalCatalogue(w http.ResponseWriter, r *http.Request) {
	if !signedBuyer(r.Context(), domainkit.ActorID(r.Context())) {
		domainkit.Fail(w, r, rentalMissing())
		return
	}
	s.privatePage(w, r, `SELECT e.id,jsonb_build_object('id',e.id,'product_id',p.id,'title',v.payload->>'title','region',d.region,
 'operator_required',e.operator_required,'terms',e.terms,'inspected_until',e.inspection_until)`+rentalDirectory+`
 AND $1::uuid IS NOT NULL AND ($2::uuid IS NULL OR e.id<$2) AND e.state='SAFE' AND e.inspection_until>now()
 AND NOT EXISTS(SELECT FROM vendor_equipment_logs l WHERE l.equipment_id=e.id AND l.action='maintenance' AND l.starts_at<=now() AND l.ends_at>now())
 ORDER BY e.id DESC LIMIT 51`)
}

type rentalEligibility struct {
	vendor   saleChecks
	operator saleChecks
	crew     []workerCheck
}

func (s *svc) rentalEligibility(ctx context.Context, t domainkit.RentalTerms, buyer ids.ID) (rentalEligibility, error) {
	var c rentalEligibility
	q := domainkit.CommerceQuote{Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: t.Product}}}, Expires: t.End.Add(time.Hour)}
	var err error
	c.vendor, err = s.verifySale(ctx, q)
	if err != nil {
		return c, err
	}
	if !c.vendor.validUntil.After(t.End) {
		return c, staleSale()
	}
	var needsCover bool
	if err = s.rt.Pool.QueryRow(ctx, "SELECT operator_required FROM vendor_equipment WHERE id=$1", t.Equipment).Scan(&needsCover); err != nil {
		return c, err
	}
	if needsCover {
		until, e := s.activeCover(ctx, c.vendor.scopes[0].Category, "EQUIPMENT", nil)
		if e != nil {
			return c, e
		}
		if !until.After(t.End) {
			return c, coverRequired()
		}
	}
	if t.Operator != nil {
		var owns bool
		if err := s.rt.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM artisan_service_bookings WHERE id=$1 AND buyer_ref=$2 AND state='CONFIRMED')`, *t.Operator, buyer).Scan(&owns); err != nil {
			return c, err
		}
		if !owns {
			return c, workerChanged()
		}
		proof, e := visitProof(ctx, s.rt.Pool, *t.Operator, false)
		if e != nil {
			return c, e
		}
		if proof.Key != "artisan/manpower-property-support/equipment-operators" {
			return c, workerChanged()
		}
		c.operator, e = s.verifyScopes(ctx, saleChecks{[]saleScope{proof}, q.Expires}, Role)
		if e != nil {
			return c, e
		}
		if !c.operator.validUntil.After(t.End) {
			return c, workerChanged()
		}
		c.crew, e = s.liveCrew(ctx, *t.Operator)
		if e != nil {
			return c, e
		}
		if len(c.crew) == 0 {
			return c, workerChanged()
		}
	}
	return c, nil
}

const operatorTrade = `'artisan/manpower-property-support/equipment-operators/operators/'||
 CASE WHEN $3::text LIKE '%/excavators' THEN 'excavator-operators' WHEN $3 LIKE '%/cranes' THEN 'crane-operators'
 WHEN $3 LIKE '%/forklifts' THEN 'forklift-operators' WHEN $3 LIKE '%/concrete-%' THEN 'concrete-equipment-operators'
 WHEN $3 LIKE '%/scaffolding-access-lifting/%' THEN 'lifting-equipment-operators' ELSE 'qualified-machinery-personnel' END`

// All availability changes lock the serial row first. The subsequent
// overlap query runs as a new statement against the committed calendar.
func (c rentalEligibility) check(ctx context.Context, tx pgx.Tx, t domainkit.RentalTerms, buyer ids.ID, out bool) error {
	if err := c.vendor.lock(ctx, tx, domainkit.CommerceQuote{Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: t.Product}}}}); err != nil {
		return err
	}
	var needed bool
	var equipment string
	err := tx.QueryRow(ctx, `SELECT e.operator_required,n.key FROM vendor_equipment e JOIN vendor_products p ON p.id=e.product_id AND p.version=e.product_version
 JOIN provider_taxonomy_nodes n ON n.id=p.category_type_id
 JOIN provider_eligibility_reviews rv ON rv.category_case_id=$5 AND rv.expires_at>$3
 WHERE e.id=$1 AND e.product_id=$2 AND e.inspection_until>$3 AND (e.state='SAFE' OR ($4 AND e.state='OUT'))
 AND NOT EXISTS(SELECT FROM vendor_equipment_logs l WHERE l.equipment_id=e.id AND l.action='maintenance' AND l.starts_at<$3 AND (l.ends_at>$6 OR l.version>(SELECT coalesce(max(version),0) FROM vendor_equipment_logs s WHERE s.equipment_id=e.id AND s.action='inspections')))
 AND NOT EXISTS(SELECT FROM vendor_rentals z WHERE z.equipment_id=e.id AND z.id<>$7 AND ($8::uuid IS NULL OR z.id<>$8)
 AND (z.state IN ('PAYMENT_PENDING','CONFIRMED','OUT','BREAKDOWN','OVERDUE','RETURNED') OR z.state='HELD' AND z.expires_at>clock_timestamp()) AND z.starts_at<$3 AND z.ends_at>$6)
 AND $3>clock_timestamp()`, t.Equipment, t.Product, t.End, out, c.vendor.scopes[0].Category, t.Start, t.ID, t.ContinuationOf).Scan(&needed, &equipment)
	if errors.Is(err, pgx.ErrNoRows) {
		return rentalConflict()
	}
	if err != nil {
		return err
	}
	if t.Operator == nil {
		if needed {
			return workerChanged()
		}
		return nil
	}
	if len(c.crew) == 0 {
		return workerChanged()
	}
	// A particular booking belongs to the same buyer, is distinct from stock,
	// and may operate only one asset. Check the actual service leaf and shift.
	var id ids.ID
	err = tx.QueryRow(ctx, `SELECT b.id FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id
 JOIN artisan_services s ON s.id=t.service_id JOIN provider_taxonomy_nodes n ON n.id=s.service_type_id
 WHERE b.id=$1 AND b.state='CONFIRMED' AND b.visit_state IN ('SCHEDULED','CHECKED_IN','WORKING') AND b.buyer_ref=$2
 AND t.region=$3 AND t.starts_at<=$4 AND t.ends_at>=$5 AND t.closed_at IS NULL
 AND n.key=`+strings.ReplaceAll(operatorTrade, "$3", "$6")+`
 FOR UPDATE OF b FOR SHARE OF t`, *t.Operator, buyer, t.Region, t.Start, t.End, equipment).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return workerChanged()
	}
	if err != nil {
		return err
	}
	if err = installationFrozen(ctx, tx, id); err != nil {
		return err
	}
	if err = requireClearance(ctx, tx, id, "rental"); err != nil {
		return err
	}
	if err = checkOperatorAvailability(ctx, tx, id, &t.ID, t.ContinuationOf); err != nil {
		return err
	}
	proof, e := visitProof(ctx, tx, id, true)
	if e != nil {
		return e
	}
	if proof != c.operator.scopes[0] {
		return workerChanged()
	}
	return lockCrew(ctx, tx, id, c.crew)
}

// Call only after locking the booking. Recheck in a separate statement to see
// competing reservations that committed while acquiring that lock.
func checkOperatorAvailability(ctx context.Context, tx pgx.Tx, booking ids.ID, current, previous *ids.ID) error {
	var busy bool
	err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM vendor_rentals WHERE operator_booking=$1
 AND id IS DISTINCT FROM $2::uuid AND id IS DISTINCT FROM $3::uuid
 AND (state IN ('PAYMENT_PENDING','CONFIRMED','OUT','BREAKDOWN','OVERDUE') OR state='HELD' AND expires_at>clock_timestamp()))`, booking, current, previous).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return workerChanged()
	}
	return nil
}
