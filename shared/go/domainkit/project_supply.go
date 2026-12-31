package domainkit

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// ProjectGrant is a source-issued, approved spending ceiling for a specific
// principal contractor and independent inspector. The owning service keeps
// the underlying property, approval and project budget. No funds move here.
type ProjectGrant struct {
	Company           *ids.ID         `json:"contractor_company_id,omitempty"`
	ID                ids.ID          `json:"id"`
	Source            platform.Domain `json:"source_domain"`
	Property          ids.ID          `json:"property_id"`
	Project           ids.ID          `json:"project_id"`
	Approval          ids.ID          `json:"approval_id"`
	Contract          ids.ID          `json:"contract_id"`
	Contractor        ids.ID          `json:"contractor_account_id"`
	Inspector         ids.ID          `json:"inspector_account_id"`
	Version           int64           `json:"version"`
	Scope             string          `json:"scope"`
	Currency          string          `json:"currency"`
	Budget            int64           `json:"budget_minor"`
	Expires           time.Time       `json:"expires_at"`
	State             string          `json:"state"`
	Digest            string          `json:"digest"`
	DesignAppointment *ids.ID         `json:"design_appointment_id,omitempty"`
	DesignDigest      string          `json:"design_digest,omitempty"`
}

// BindDesign pins the accepted appointment and report to this source
// property without forwarding a document ID to downstream suppliers.
func (g *ProjectGrant) BindDesign(appointment, report *ids.ID) bool {
	if appointment == nil && report == nil {
		return true
	}
	if appointment == nil || report == nil || appointment.ValidateV7() != nil || report.ValidateV7() != nil {
		return false
	}
	g.DesignAppointment = appointment
	g.DesignDigest = g.designHash(*report)
	return true
}

func (g ProjectGrant) designHash(report ids.ID) string {
	return security.SHA256Hex([]byte("project-design:v1:" + string(g.Source) + ":" + g.Property.String() + ":" + g.DesignAppointment.String() + ":" + report.String()))
}

func (g ProjectGrant) MatchesDesign(report ids.ID) bool {
	return g.DesignAppointment != nil && report.ValidateV7() == nil && g.DesignDigest == g.designHash(report)
}

func (g ProjectGrant) ComputeDigest() string {
	g.Digest = ""
	g.Expires = g.Expires.UTC().Truncate(time.Microsecond)
	data, _ := json.Marshal(g)
	return security.SHA256Hex(data)
}

// ProjectPaymentsAwaited is where Property Operations names the approved
// payments that a supplier or artisan has to confirm.
const ProjectPaymentsAwaited = "/internal/v1/property-operations/project-payments"

// CustomerProjects is where Property Operations answers for the projects of
// Marketplace customers. It decides about them under its own identity.
const CustomerProjects = "/internal/v1/property-operations/customer-projects"

// ProjectSourceOf names the source that a calling service speaks for.
func ProjectSourceOf(s platform.Service) platform.Domain {
	if s == platform.PropertyOperationsService {
		return platform.DomainMarketplace
	}
	d, _ := platform.DomainForService(s)
	return d
}

// ProjectSource says who may commission building work: an owner, a company or
// a customer of Marketplace whose right to build was confirmed.
func ProjectSource(d platform.Domain) bool {
	return d == platform.DomainBusinessOperations || d == platform.DomainIndividualOwner || d == platform.DomainMarketplace
}

func (g ProjectGrant) Valid(now time.Time) bool {
	if g.Company != nil && (g.Company.ValidateV7() != nil || *g.Company == g.Contractor || *g.Company == g.Inspector) {
		return false
	}
	for _, id := range []ids.ID{g.ID, g.Property, g.Project, g.Approval, g.Contract, g.Contractor, g.Inspector} {
		if id.ValidateV7() != nil {
			return false
		}
	}
	if g.DesignAppointment == nil && g.DesignDigest != "" || g.DesignAppointment != nil && (g.DesignAppointment.ValidateV7() != nil || !projectDigest(g.DesignDigest)) {
		return false
	}
	return g.Contractor != g.Inspector && g.State == "APPROVED" && g.Version > 0 && g.Currency == "NGN" && g.Budget > 0 && g.Budget <= 9000000000000000 &&
		g.Expires.After(now) && len(strings.TrimSpace(g.Scope)) >= 3 && len(g.Scope) <= 1500 &&
		ProjectSource(g.Source) && g.Digest == g.ComputeDigest()
}

type ProjectLine struct {
	Equipment       *ProjectEquipment `json:"equipment,omitempty"`
	ID              ids.ID            `json:"id"`
	Kind            string            `json:"kind"`
	Type            ids.ID            `json:"type_id"`
	Specification   string            `json:"specification"`
	Quantity        string            `json:"quantity"`
	Unit            string            `json:"unit"`
	Ceiling         int64             `json:"ceiling_minor"`
	InvoiceRequired bool              `json:"invoice_required,omitempty"`
}
type ProjectSeal struct {
	Contract ids.ID `json:"contract_id"`
	Revision int64  `json:"boq_version"`
	Digest   string `json:"digest"`
}

type ProjectVariation struct {
	Previous string `json:"previous_digest"`
	Reason   string `json:"reason"`
}

type ProjectSchedule struct {
	Variation *ProjectVariation `json:"variation,omitempty"`
	Grant     ProjectGrant      `json:"grant"`
	Version   int64             `json:"boq_version"`
	Lines     []ProjectLine     `json:"lines"`
	Digest    string            `json:"digest"`
}

func (p ProjectSchedule) ComputeDigest() string {
	p.Digest = ""
	p.Grant.Expires = p.Grant.Expires.UTC().Truncate(time.Microsecond)
	data, _ := json.Marshal(p)
	return security.SHA256Hex(data)
}

// Replaces permits a new technical specification before any invitation. Money,
// quantities, scope and the original source authority survive unchanged.
func (p ProjectSchedule) Replaces(prior *ProjectSchedule) bool {
	if prior == nil {
		return p.Variation == nil
	}
	if p.Variation == nil || p.Grant.Digest != prior.Grant.Digest || p.Version <= prior.Version || p.Variation.Previous != prior.Digest || len(p.Lines) != len(prior.Lines) {
		return false
	}
	changed := false
	for i, l := range p.Lines {
		old := prior.Lines[i]
		if old.ID != l.ID || old.Kind != l.Kind || old.Quantity != l.Quantity || old.Unit != l.Unit || old.Ceiling != l.Ceiling || old.InvoiceRequired != l.InvoiceRequired {
			return false
		}
		if !old.Equipment.matches(l.Equipment) || old.Type != l.Type || old.Specification != l.Specification {
			changed = true
		}
	}
	return changed
}

func (p ProjectSchedule) Valid(now time.Time) bool {
	if v := p.Variation; v != nil && (p.Version < 2 || !projectDigest(v.Previous) || v.Previous == p.Digest || len(strings.TrimSpace(v.Reason)) < 3 || len(v.Reason) > 1500) {
		return false
	}

	if !p.Grant.Valid(now) || p.Version < 1 || len(p.Lines) < 1 || len(p.Lines) > 100 || p.ComputeDigest() != p.Digest {
		return false
	}
	remaining := p.Grant.Budget
	seen := map[ids.ID]bool{}
	for _, line := range p.Lines {
		if line.ID.ValidateV7() != nil || seen[line.ID] || (line.Type.Version() != 5 && line.Type.Version() != 7) || line.Kind != "MATERIAL" && line.Kind != "TRADE" && line.Kind != "EQUIPMENT" || !line.validEquipment(p.Grant.Expires) ||
			line.InvoiceRequired && line.Kind != "MATERIAL" || !ValidStockQuantity(line.Quantity, line.Unit) || line.Ceiling <= 0 || line.Ceiling > remaining || len(strings.TrimSpace(line.Specification)) < 3 || len(line.Specification) > 1500 {
			return false
		}
		remaining -= line.Ceiling
		seen[line.ID] = true
	}
	return true
}

type ProjectRequest struct {
	Contract     ids.ID    `json:"contract_id"`
	Line         ids.ID    `json:"line_id"`
	Digest       string    `json:"digest"`
	Listings     []ids.ID  `json:"listing_ids"`
	Deadline     time.Time `json:"deadline"`
	Region       string    `json:"region,omitempty"`
	PropertyType string    `json:"property_type,omitempty"`
	Access       string    `json:"access,omitempty"`
}
type ProjectAction struct {
	Version   int64  `json:"version"`
	Offer     ids.ID `json:"offer_id,omitempty"`
	Amount    int64  `json:"amount_minor,omitempty"`
	Order     ids.ID `json:"order_id,omitempty"`
	Reference ids.ID `json:"reference,omitempty"`
	Action    string `json:"action,omitempty"`
	Quantity  string `json:"quantity,omitempty"`
	Reason    string `json:"reason,omitempty"`
}
