package engagements

import (
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Order is one assignment under a standing agreement that both sides signed.
// Its price and terms were agreed there, so nobody quotes again. The
// professional still checks conflicts and signs every single mandate.
type Order struct {
	Award
	Agreement  string // digest of the agreement
	SignedBy   ids.ID // the provider's signatory of the agreement
	ApprovedBy string
	Reliance   string
	Terms      string
	EndsOn     time.Time
}

// Commission opens the request, repeats the agreed terms as a quote and
// accepts it for the client. The mandate waits for the professional.
func (m *Module) Commission(c *core.C, o Order) (Mandate, error) {
	r := o.request(core.Base{ID: ids.New(), WorkspaceID: o.Workspace, State: "OPEN"})
	var err error
	if r.ClientID, err = PlatformClient(c, o.Workspace, o.Party, o.Name); err != nil {
		return Mandate{}, err
	}
	r.OriginType, r.OriginID, r.AssigneeID, r.PartyDomain, r.PartyID, r.AgreedMinor, r.AgreedExpenseMinor = "BATCH_ROW", o.Origin, &o.Lead, string(o.Party.Domain), &o.Party.ID, &o.Amount, &o.Expenses
	if !o.Party.Org.IsZero() {
		r.PartyOrg = &o.Party.Org
	}
	r.ExpiresAt = c.Now().AddDate(0, 0, 30)
	if r, err = core.Insert(c, "service_requests", r); err != nil {
		return Mandate{}, err
	}
	now := c.Now()
	q := Quote{Base: core.Base{ID: ids.New(), WorkspaceID: r.WorkspaceID, State: "ISSUED"}, RequestID: r.ID, Revision: 1, Basis: "FIXED", Currency: r.Currency, AmountMinor: o.Amount, Lines: []Line{{Code: "ASSIGNMENT", Description: "Work as agreed for this service", Component: "REPORT", AmountMinor: o.Amount}}, Deliverables: r.Deliverables,
		Assumptions: "Standing agreement " + o.Agreement, Reliance: o.Reliance, CancellationTerms: o.Terms, ExpenseCapMinor: o.Expenses, EndsOn: o.EndsOn, ValidUntil: now.AddDate(0, 0, 14).Truncate(time.Second), IssuedBy: &o.SignedBy, IssuedAt: &now}
	q.Digest = digest(q.terms(r))
	if q, err = core.Insert(c, "quotes", q); err != nil {
		return Mandate{}, err
	}
	if _, err = core.Transition[Request](c, "service_requests", r.Base, "QUOTED", nil); err != nil {
		return Mandate{}, err
	}
	c.Audit("request.commissioned", "request", r.ID, map[string]any{"service": r.Service, "agreement": o.Agreement, "approved_by": o.ApprovedBy})
	return m.accept(c, o.Party, q.ID, Accept{Digest: q.Digest, Name: o.Name, Capacity: "Approved batch", AuthorityReference: o.ApprovedBy})
}

// Refuse ends a mandate that the professional has not signed.
func (m *Module) refuse(c *core.C, in Reason) (Mandate, error) {
	v, err := core.Lock[Mandate](c, "mandates", "mandate", c.ID("id"))
	if err != nil {
		return v, err
	}
	if v.State != "PENDING" {
		return v, core.Refuse("MANDATE_SIGNED", "The mandate is no longer waiting for a signature. End it instead.")
	}
	if v.LeadID != c.P.Account && !c.P.Can("engagement.view_all") {
		return v, core.Missing("mandate")
	}
	if in.Reason == "" {
		return v, core.Bad("REASON_REQUIRED", "Say why you refuse.")
	}
	if v, err = m.End(c, v, "TERMINATED", in.Reason, "PROVIDER:"+c.P.Account.String()); err != nil {
		return v, err
	}
	return v, errors.Join(m.tellClient(c, v.ClientID, "A professional refused an assignment", "mandate", v.ID, "refused:"+v.ID.String()))
}

// Hindered reports a conflict that no waiver could cure, before anybody is
// asked. It does not replace the professional's own declaration.
func Hindered(c *core.C, w Work, workspace, account ids.ID) (bool, error) {
	strict, err := independent(c, w.Service)
	if err != nil {
		return false, err
	}
	r := w.request(core.Base{WorkspaceID: workspace})
	found, err := search(c, r, account, nil)
	for _, f := range found {
		if !waivable(f.Code, strict) {
			return true, err
		}
	}
	return false, err
}
