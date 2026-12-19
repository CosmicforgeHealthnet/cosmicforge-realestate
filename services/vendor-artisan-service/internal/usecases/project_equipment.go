package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type projectHire struct {
	schedule domainkit.ProjectSchedule
	line     domainkit.ProjectLine
}

func (s *svc) projectHire(ctx context.Context, g domainkit.ManagedGrant, source string, equipment domainkit.RentalTerms) (projectHire, error) {
	var h projectHire
	r := g.Terms.ProjectHire
	if r == nil || g.Assignment != g.Command || g.Action != domainkit.ManagedRental || g.RentalAuthority == nil || g.Terms.RentalDeposit != equipment.Deposit {
		return h, staleManaged()
	}
	domain := platform.DomainIndividualOwner
	if source == "BUSINESS" {
		domain = platform.DomainBusinessOperations
	} else if source != "OWNER" {
		return h, staleManaged()
	}
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{})
	p, e := s.approvedSchedule(ctx, r.Contract, r.Digest)
	if e != nil {
		return h, e
	}
	line, ok := p.MatchHire(domain, g.Property, g.Terms, s.rt.Now())
	if !ok || line.Unit != equipment.Unit || equipment.End.After(p.Grant.Expires) {
		return h, staleProject()
	}
	return projectHire{schedule: p, line: line}, nil
}

// Recheck the approved hire before invoicing, confirming and releasing the
// serial. A physical handback may still be recorded after a grant lapses.
func (s *svc) checkProjectHire(ctx context.Context, id ids.ID, g domainkit.ManagedGrant, equipment domainkit.RentalTerms) error {
	var source string
	r := g.Terms.ProjectHire
	err := s.rt.Pool.QueryRow(ctx, `SELECT s.mandate_source FROM project_equipment_hires h
 JOIN managed_supply_requests s ON s.id=h.request_id AND s.rental_id=s.id AND s.direct_order
 WHERE h.request_id=$1 AND h.contract_id=$2 AND h.line_id=$3 AND h.grant_id=$4 AND h.digest=$5 AND s.digest=$6`, id, r.Contract, r.Line, r.Grant, r.Digest, g.Digest).Scan(&source)
	if err != nil {
		return projectError(err)
	}
	_, err = s.projectHire(ctx, g, source, equipment)
	return err
}

func (h projectHire) record(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	p, l := h.schedule, h.line
	g := p.Grant
	if e := lockProjectSchedule(ctx, tx, g.Contract); e != nil {
		return e
	}
	tag, e := tx.Exec(ctx, `INSERT INTO project_equipment_hires(request_id,contract_id,line_id,source_domain,grant_id,contractor,inspector,digest,boq_version,item)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10 FROM vendor_rentals b
 JOIN vendor_equipment q ON q.id=b.equipment_id JOIN vendor_products v ON v.id=q.product_id
 WHERE b.id=$1 AND b.equipment_id=$11 AND v.category_type_id=$12 AND v.version=$13
 AND NOT EXISTS(SELECT FROM project_schedule_seals WHERE contract_id=$2 AND revision>=$9)
 ON CONFLICT DO NOTHING`, id, g.Contract, l.ID, g.Source, g.ID, g.Contractor, g.Inspector, p.Digest, p.Version, l, l.Equipment.Listing, l.Type, l.Equipment.Revision)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return staleProject()
	}
	return nil
}
