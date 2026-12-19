package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type servicingAssignment struct {
	Warranty, Successor ids.ID
}

// Resolve the category from the approved version actually purchased. An
// unrelated current listing or a client-supplied category is insufficient.
func servicingScope(ctx context.Context, db querier, a servicingAssignment, lock bool) (saleScope, error) {
	query := `SELECT pr.product_id,sw.id,c.id,l.id,c.verification_id,l.verification_id,l.subject_id,policy.id,l.requirement_key,c.category_key
 FROM vendor_product_warranties w JOIN vendor_shipments sh ON sh.id=w.shipment_id
 JOIN vendor_order_lines ol ON ol.id=sh.line_id
 JOIN vendor_publication_reviews pr ON pr.product_id=(ol.snapshot->>'product_id')::uuid AND pr.version=(ol.snapshot->>'product_version')::bigint
 JOIN provider_category_verification_cases src ON src.id=pr.category_case_id
 JOIN provider_publication_policies original ON original.id=pr.policy_id
 JOIN provider_publication_policies policy ON policy.id=(SELECT id FROM provider_publication_policies WHERE type_id=original.type_id
 AND effective_at<=clock_timestamp() ORDER BY revision DESC LIMIT 1)
 JOIN provider_workspaces sw ON sw.id=$2 AND sw.closed_at IS NULL
 JOIN provider_workspace_memberships m ON m.workspace_id=sw.id AND m.membership='OWNER' AND m.account_id=sw.created_by
 JOIN domain_accounts a ON a.id=m.account_id AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN provider_category_grants cg ON cg.workspace_id=sw.id AND cg.category_key=src.category_key AND cg.state='ACTIVE'
 JOIN provider_role_grants g ON g.id=cg.role_id AND g.role='VENDOR' AND g.state='ACTIVE' AND g.workspace_id=sw.id
 JOIN provider_category_verification_cases c ON c.id=cg.category_case_id AND c.workspace_id=sw.id AND c.category_key=cg.category_key AND c.provider_role=g.role
 JOIN provider_eligibility_reviews r ON r.category_case_id=c.id AND r.category_verification_id=c.verification_id AND r.state='APPROVED' AND r.expires_at>clock_timestamp()
 JOIN provider_workspace_verification_cases l ON l.id=r.legal_case_id AND l.workspace_id=sw.id AND l.verification_id=r.legal_verification_id
 WHERE w.id=$1 AND NOT coalesce((policy.policy->>'retired')::boolean,false)
 AND NOT EXISTS(SELECT FROM provider_intake_paused ip WHERE ip.workspace_id=sw.id AND ip.role='VENDOR')`
	if lock {
		query += " FOR SHARE OF sw,m,a,cg,g,c,r,l,policy"
	}
	var v saleScope
	err := db.QueryRow(ctx, query, a.Warranty, a.Successor).Scan(&v.Product, &v.Workspace, &v.Category, &v.Legal, &v.CategoryProof, &v.LegalProof, &v.Subject, &v.Policy, &v.Requirement, &v.Key)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, claimConflict()
	}
	return v, err
}

func (s *svc) verifyServicing(ctx context.Context, assignments []servicingAssignment) (saleChecks, error) {
	var checks saleChecks
	if len(assignments) == 0 {
		return checks, nil
	}
	if s.verify == nil {
		return checks, apperrors.Unavailable("Warranty servicing verification is unavailable.")
	}
	checks.validUntil = s.rt.Now().Add(5 * time.Minute)
	for _, a := range assignments {
		v, e := servicingScope(ctx, s.rt.Pool, a, false)
		if e != nil {
			return checks, e
		}
		checks.scopes = append(checks.scopes, v)
	}
	return s.verifyScopes(ctx, checks, vendorRole)
}

func (s *svc) lockServicing(ctx context.Context, tx pgx.Tx, checks saleChecks, assignments []servicingAssignment) error {
	if len(assignments) != len(checks.scopes) {
		return claimConflict()
	}
	for i, a := range assignments {
		v, e := servicingScope(ctx, tx, a, true)
		if e != nil {
			return e
		}
		if v != checks.scopes[i] || !s.rt.Now().Before(checks.validUntil) {
			return claimConflict()
		}
	}
	return nil
}

// Closing the originating workspace must recheck the currently responsible
// vendor even when the buyer's consent was given much earlier.
func activeServicing(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}, origin ids.ID, role string) ([]servicingAssignment, error) {
	if role == Role {
		return nil, nil
	}
	rows, e := db.Query(ctx, `SELECT z.warranty_id,z.successor FROM vendor_warranty_servicing z
 JOIN vendor_product_warranties w ON w.id=z.warranty_id WHERE z.origin=$1 AND
 ((w.state='ACTIVE' AND w.ends_at>clock_timestamp()) OR EXISTS(SELECT FROM vendor_warranty_claims c WHERE c.warranty_id=w.id AND c.state<>'ACCEPTED'))
 ORDER BY z.successor,z.warranty_id`, origin)
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[servicingAssignment])
}

type closureServicing struct {
	assignments []servicingAssignment
	checks      saleChecks
}

func (s *svc) checkClosureServicing(ctx context.Context, workspace ids.ID, role string) (closureServicing, error) {
	var c closureServicing
	var e error
	c.assignments, e = activeServicing(ctx, s.rt.Pool, workspace, role)
	if e != nil {
		return c, e
	}
	c.checks, e = s.verifyServicing(ctx, c.assignments)
	return c, e
}

func (s *svc) lockClosureServicing(ctx context.Context, tx pgx.Tx, workspace ids.ID, role string, c closureServicing) error {
	current, e := activeServicing(ctx, tx, workspace, role)
	if e != nil {
		return e
	}
	if !slices.Equal(c.assignments, current) {
		return privacyChanged()
	}
	return s.lockServicing(ctx, tx, c.checks, current)
}

type servicingOffer struct {
	Origin, Successor, Request, Owner ids.ID
	Name                              string
	Version                           int64
}

func readServicingOffer(ctx context.Context, db querier, in domainkit.BuyerWarrantyConsent) (servicingOffer, error) {
	var o servicingOffer
	e := db.QueryRow(ctx, `SELECT v.origin,v.successor,p.id,p.owner_id,v.servicing_name,p.version
 FROM vendor_warranty_proposals v JOIN vendor_product_warranties w ON w.id=v.warranty_id
 JOIN provider_handover_refs h ON h.id=v.handover_id JOIN provider_privacy_requests p ON p.id=h.request_id
 JOIN provider_workspaces ws ON ws.id=v.origin AND ws.created_by=p.owner_id AND ws.closed_at IS NULL
 JOIN domain_accounts a ON a.id=ws.created_by AND a.status='ACTIVE' AND a.email_verified_at IS NOT NULL
 JOIN vendor_shipments s ON s.id=w.shipment_id JOIN vendor_seller_orders so ON so.id=s.order_id
 JOIN vendor_checkout_holds hold ON hold.id=so.hold_id JOIN vendor_commerce_quotes q ON q.id=hold.quote_id
 WHERE v.warranty_id=$1 AND v.handover_id=$2 AND v.terms_digest=$3 AND v.buyer_ref=$4
 AND ($8::uuid IS NULL AND q.buyer_ref=$4 AND q.id=$5 AND q.checkout_ref=$6 AND q.digest=$7
 OR $8 IS NOT NULL AND EXISTS(SELECT FROM vendor_warranty_beneficiaries b WHERE b.warranty_id=w.id AND b.id=$8 AND b.recipient=$4))`, in.Warranty, in.ID, in.Terms, in.Buyer, in.Quote, in.Checkout, in.Digest, in.Transfer).Scan(&o.Origin, &o.Successor, &o.Request, &o.Owner, &o.Name, &o.Version)
	if errors.Is(e, pgx.ErrNoRows) {
		return o, missingWarranty()
	}
	return o, e
}

func (s *svc) acceptWarrantyHandover(w http.ResponseWriter, r *http.Request) {
	var in domainkit.BuyerWarrantyConsent
	var offer servicingOffer
	var checks saleChecks
	var assignments []servicingAssignment
	pre := func(ctx context.Context) error {
		if !signedBuyer(ctx, in.Buyer) || !in.Accept || in.ID.ValidateV7() != nil || in.Warranty.ValidateV7() != nil || len(in.Terms) != 64 {
			return missingWarranty()
		}
		var e error
		offer, e = readServicingOffer(ctx, s.rt.Pool, in)
		if e != nil {
			return e
		}
		if e = s.confirmPrivacyApproval(ctx, offer.Request, offer.Owner, offer.Version, "BLOCKED"); e != nil {
			return e
		}
		assignments = []servicingAssignment{{in.Warranty, offer.Successor}}
		checks, e = s.verifyServicing(ctx, assignments)
		return e
	}
	s.rt.CommandWithPre(w, r, "product_warranty.handover", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		// Serialize against buyer intake before reading claims again. Transaction
		// start time alone is insufficient if an intake is currently committing.
		var locked ids.ID
		e := tx.QueryRow(ctx, `SELECT w.id FROM vendor_product_warranties w
  JOIN provider_handover_refs h ON h.resource_id=w.id AND h.id=$2
  JOIN provider_privacy_requests p ON p.id=h.request_id JOIN provider_workspaces ws ON ws.id=p.workspace_id
  JOIN domain_accounts a ON a.id=ws.created_by JOIN vendor_shipments sh ON sh.id=w.shipment_id
  WHERE w.id=$1 FOR UPDATE OF w,p,h,sh FOR SHARE OF ws,a`, in.Warranty, in.ID).Scan(&locked)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingWarranty()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = s.lockServicing(ctx, tx, checks, assignments); e != nil {
			return domainkit.Change{}, e
		}
		current, e := readServicingOffer(ctx, tx, in)
		if e != nil {
			return domainkit.Change{}, e
		}
		if current != offer {
			return domainkit.Change{}, claimConflict()
		}
		_, e = tx.Exec(ctx, `INSERT INTO vendor_warranty_servicing(warranty_id,handover_id,origin,successor,buyer_ref,terms_digest,servicing_name)
  VALUES($1,$2,$3,$4,$5,$6,$7)`, in.Warranty, in.ID, offer.Origin, offer.Successor, in.Buyer, in.Terms, offer.Name)
		if e != nil {
			return domainkit.Change{}, e
		}
		if _, e = tx.Exec(ctx, "UPDATE provider_privacy_requests SET next_check=now() WHERE id=$1", offer.Request); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: in.WarrantyConsent, Audit: &audit.Event{Action: "product_warranty.handover", TargetType: "product_warranty", TargetID: in.Warranty, Changes: map[string]any{"handover_id": in.ID, "terms_digest": in.Terms}}}, nil
	})
}
