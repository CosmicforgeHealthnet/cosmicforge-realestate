package usecases

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func projectSourceMatches(ctx context.Context, in domainkit.ProjectPayableRequest) bool {
	caller, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService)
	if e != nil || in.Sponsor.ValidateV7() != nil {
		return false
	}
	source := domainkit.ProjectSourceOf(caller.Service)
	d := caller.Delegation
	if in.Schedule.Grant.Source != source {
		return false
	}
	if source != platform.DomainBusinessOperations {
		return d.ActorDomain == source && d.ActorID == in.Sponsor && d.OrganizationID.IsZero()
	}
	return d.OrganizationID == in.Sponsor && ((d.ActorDomain == "" && d.ActorID.IsZero()) || (d.ActorDomain == source && d.ActorID.ValidateV7() == nil))
}

// The current source attests its own exact sponsor and schedule. These
// facts are checked against the Provider's own awarded orders and bookings.
// This is a read, not consent to debit, pay out or settle off platform.
func (s *svc) projectPayables(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	var in domainkit.ProjectPayableRequest
	if e == nil {
		e = httpx.DecodeJSON(w, r, &in, 2<<20)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	plan := in.Schedule
	now := s.rt.Now()
	if id != plan.Grant.Contract || !projectSourceMatches(ctx, in) {
		domainkit.Fail(w, r, missingProject())
		return
	}
	if !plan.Valid(now) {
		domainkit.Fail(w, r, staleProject())
		return
	}
	if a := in.Receipt; a != nil {
		if !validProjectAcceptance(*a, plan, now) {
			domainkit.Fail(w, r, staleProject())
			return
		}
		current, e := s.verifiedProjectOutcome(ctx, plan)
		if e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if current.Digest != a.Handover.Outcome.Digest {
			domainkit.Fail(w, r, staleProject())
			return
		}
	}
	items, e := s.payableLines(ctx, plan)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func validProjectAcceptance(a domainkit.ProjectReceipt, p domainkit.ProjectSchedule, now time.Time) bool {
	return a.Acceptance != nil && a.Acceptance.ValidateV7() == nil && a.AcceptedAt != nil && !a.AcceptedAt.IsZero() && !a.AcceptedAt.After(now) && a.Handover.Approved(p, now)
}

const payableProjectSelect = `SELECT p.kind,p.line_id,p.request_id,p.reference_id,p.invoice_id,p.workspace_id,p.seller,p.category_key,
 p.amount_minor,'NGN'::text,p.evidence_digest,p.receipt_digest,p.listing_id,p.contract_id,p.schedule_digest
 FROM provider_project_payables p
 JOIN provider_workspace_memberships m ON m.workspace_id=p.workspace_id AND m.account_id=p.seller AND m.membership='OWNER'
 JOIN domain_accounts a ON a.id=m.account_id AND a.status='ACTIVE'`

type projectPayee struct {
	domainkit.ProjectPayable
	listing, contract ids.ID
	schedule          string
}

func scanProjectPayee(row pgx.Row) (projectPayee, error) {
	var p projectPayee
	e := row.Scan(&p.Kind, &p.Line, &p.Request, &p.Reference, &p.Invoice, &p.Workspace, &p.Seller, &p.Category,
		&p.Amount, &p.Currency, &p.EvidenceDigest, &p.ReceiptDigest, &p.listing, &p.contract, &p.schedule)
	if e != nil {
		return p, projectError(e)
	}
	if !p.Valid() {
		return p, staleProject()
	}
	return p, nil
}

func (s *svc) payableLines(ctx context.Context, plan domainkit.ProjectSchedule) ([]domainkit.ProjectPayable, error) {
	g := plan.Grant
	rows, e := s.rt.Pool.Query(ctx, payableProjectSelect+`
 WHERE p.source_domain=$1 AND p.grant_id=$2 AND p.contract_id=$3 AND p.schedule_digest=$4
 AND p.contractor=$5 AND p.inspector=$6 AND p.boq_version=$7
 ORDER BY p.line_id,p.reference_id`, g.Source, g.ID, g.Contract, plan.Digest, g.Contractor, g.Inspector, plan.Version)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	lines := make(map[ids.ID]domainkit.ProjectLine, len(plan.Lines))
	for _, line := range plan.Lines {
		lines[line.ID] = line
	}
	items := []domainkit.ProjectPayable{}
	for rows.Next() {
		p, e := scanProjectPayee(rows)
		if e != nil {
			return nil, e
		}
		line, ok := lines[p.Line]
		if !ok || line.Kind != p.Kind || p.Amount > line.Ceiling || p.Currency != g.Currency || (p.Kind == domainkit.ProjectMaterial && !line.InvoiceRequired) {
			return nil, staleProject()
		}
		line.Ceiling -= p.Amount
		lines[p.Line] = line
		items = append(items, p.ProjectPayable)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return items, nil
}
