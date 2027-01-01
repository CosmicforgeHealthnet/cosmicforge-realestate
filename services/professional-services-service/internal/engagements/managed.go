package engagements

import (
	"fmt"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A principal can inspect a manager's enquiries only through Property
// Operations. The assignment and property path are attested by that service,
// never a search filter passed straight through from a public client.
const managedBase = "/managed-professional-requests/{assignment_id}/{property_id}"
const managedWhere = `party_domain='property-manager' AND party_org IS NOT NULL AND party_org=origin_id
 AND origin_type='MANAGEMENT_MANDATE' AND party_role='MANAGER'
 AND property_ref=$1 AND authority_reference=$2 AND project_ref IS NULL AND sale_ref IS NULL`

func managedPrincipal(c *core.C) (Party, string, error) {
	p, err := FromService(c)
	if err != nil {
		return Party{}, "", err
	}
	switch {
	case p.Domain == platform.DomainIndividualOwner && p.Org.IsZero():
		return p, "owner-assignment:" + c.ID("assignment_id").String(), nil
	case p.Domain == platform.DomainBusinessOperations && !p.Org.IsZero():
		return p, "business-assignment:" + c.ID("assignment_id").String(), nil
	}
	return Party{}, "", core.Missing("assignment")
}

func (m *Module) managedRoutes() []core.Route {
	source := core.From(platform.PropertyOperationsService, platform.IndividualOwnerService, platform.BusinessOperationsService)
	return core.Tagged("Principal decisions",
		core.Get(managedBase+"/requests", "", "Manager requests for the verified assignment and property", func(c *core.C) (core.Page[Request], error) {
			_, ref, err := managedPrincipal(c)
			if err != nil {
				return core.Page[Request]{}, err
			}
			return core.List[Request](c, "service_requests", managedWhere, c.ID("property_id"), ref)
		}, source, core.Paging()),
		core.Get(managedBase+"/requests/{id}", "", "One manager request with issued quotes for principal review", func(c *core.C) (RequestDetail, error) {
			_, ref, err := managedPrincipal(c)
			if err != nil {
				return RequestDetail{}, err
			}
			r, err := core.One[Request](c, "request", "service_requests WHERE "+managedWhere+" AND id=$3", c.ID("property_id"), ref, c.ID("id"))
			if err != nil {
				return RequestDetail{}, err
			}
			return m.detail(c, r, true)
		}, source),
		core.Post(managedBase+"/quotes/{id}/accept", "", "Principal accepts one exact manager quote after step-up. No payment is authorised.", m.acceptManaged, source, core.Status(201)),
	)
}

func (m *Module) acceptManaged(c *core.C, in Accept) (Mandate, error) {
	p, ref, err := managedPrincipal(c)
	if err != nil {
		return Mandate{}, err
	}
	// Match before locking and use the same request-before-quote order as partyQuote.
	r, err := core.One[Request](c, "request", "service_requests WHERE "+managedWhere+
		" AND id=(SELECT request_id FROM quotes WHERE id=$3 AND state<>'DRAFT') FOR UPDATE", c.ID("property_id"), ref, c.ID("id"))
	if err != nil {
		return Mandate{}, err
	}
	q, err := core.One[Quote](c, "quote", "quotes WHERE id=$1 AND request_id=$2 FOR UPDATE", c.ID("id"), r.ID)
	if err != nil {
		return Mandate{}, err
	}
	in.AuthorityReference = ref
	return m.acceptQuote(c, p, in, r, q, true)
}

// MatchMandates is for mandate rows only. A manager can continue the case
// begun by its own request. It never acquires the client's other engagements,
// even at the same practice or property. Principal financial identity stays
// on the mandate and the original quote and request are never rewritten.
func (p Party) MatchMandates(n int) (string, []any) {
	direct, args := p.Match(n)
	if p.Domain != platform.DomainPropertyManager || p.Org.IsZero() {
		return direct, args
	}
	return fmt.Sprintf(`((%s) OR (mandates.origin_type='MANAGEMENT_MANDATE'
    AND mandates.origin_id=$%d AND mandates.party_domain IN ('individual-owner','business-operations')
    AND EXISTS(SELECT 1 FROM service_requests sr WHERE sr.id=mandates.request_id
       AND sr.workspace_id=mandates.workspace_id AND sr.state='ACCEPTED'
       AND sr.party_domain=$%d AND sr.party_org=mandates.origin_id AND sr.origin_id=sr.party_org
       AND sr.origin_type=mandates.origin_type AND sr.property_ref=mandates.property_ref)))`, direct, n+1, n), args
}
