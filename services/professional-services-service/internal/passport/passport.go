// Package passport links signed reports to the passport of a property. The
// passport belongs to Property Operations: only the service that holds the
// property accepts a component, and only that service decides about listings.
// A report never becomes a title or a guarantee by being linked.
package passport

import (
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Changed tells the property's service to read the passport again.
var Changed = core.Event("professional.passport.component_changed.v1", "passport_component", map[string]any{"component_id": core.UUID, "component_version": core.Int, "source": core.Str, "property_ref": core.UUID, "kind": core.Str, "state": core.Str, "standing": core.Str})

func init() {
	core.Machine("passport_components", "PROPOSED>ACCEPTED,PROPOSED>REJECTED,PROPOSED>WITHDRAWN,ACCEPTED>REVOKED,ACCEPTED>SUPERSEDED,ACCEPTED>WITHDRAWN")
}

// Module runs the links.
type Module struct {
	Reports *reports.Module
}

// Component is one report offered to or accepted into a passport.
type Component struct {
	core.Base
	ReportID       ids.ID     `json:"report_id"`
	SeriesID       ids.ID     `json:"series_id"`
	MandateID      ids.ID     `json:"mandate_id"`
	Source         string     `json:"source"`
	PropertyRef    ids.ID     `json:"property_ref"`
	Kind           string     `json:"kind"`
	Title          string     `json:"title"`
	PublicSummary  string     `json:"public_summary"`
	Visibility     string     `json:"visibility"`
	ManifestDigest string     `json:"manifest_digest"`
	Standing       string     `json:"standing"`
	ContributedBy  ids.ID     `json:"contributed_by"`
	ConsentedBy    string     `json:"consented_by"`
	ConsentedAt    *time.Time `json:"consented_at"`
	DecidedBy      string     `json:"decided_by"`
	DecidedAt      *time.Time `json:"decided_at"`
	HolderID       *ids.ID    `json:"holder_id"`
	HolderOrg      *ids.ID    `json:"holder_org"`
	EndReason      string     `json:"end_reason"`
}

// standing is the truth about the report behind component p: its own state,
// its validity and the qualifications of everybody who signed it. A report
// without a structured conclusion is INCONCLUSIVE: it informs, but proves nothing.
const standing = `(SELECT CASE WHEN r.state='SIGNED' AND r.valid_until<($1::timestamptz)::date THEN 'EXPIRED'
 WHEN r.state='SIGNED' AND EXISTS(SELECT 1 FROM report_signatures s LEFT JOIN credentials k ON k.id=s.credential_id JOIN domain_accounts a ON a.id=s.account_id WHERE s.report_id=r.id AND (k.state IN ('SUSPENDED','REVOKED') OR a.status='SUSPENDED')) THEN 'SIGNER_RESTRICTED'
 WHEN r.state='SIGNED' AND r.outcome='' THEN 'INCONCLUSIVE' WHEN r.state='SIGNED' AND r.blocking THEN 'BLOCKING' WHEN r.state='SIGNED' THEN 'CURRENT' WHEN r.state='SUPERSEDED' THEN 'SUPERSEDED' WHEN r.state='QUARANTINED' THEN 'QUARANTINED' ELSE 'WITHDRAWN' END FROM reports r WHERE r.id=p.report_id)`

func emit(c *core.C, x Component) error {
	return c.Emit(Changed, "passport_component", x.ID, map[string]any{"component_id": x.ID, "component_version": x.Version, "source": x.Source, "property_ref": x.PropertyRef, "kind": x.Kind, "state": x.State, "standing": x.Standing})
}

// refresh updates the standing of live components and announces changes.
func refresh(c *core.C, where string, args ...any) error {
	type change struct {
		ID       ids.ID `json:"id"`
		Standing string `json:"standing"`
	}
	list, err := core.All[change](c, `(SELECT p.id,`+standing+` AS standing FROM passport_components p WHERE p.state IN ('PROPOSED','ACCEPTED') AND `+where+` AND p.standing<>`+standing+` ORDER BY p.id LIMIT 200) q`, append([]any{c.Now()}, args...)...)
	if err != nil {
		return err
	}
	for _, n := range list {
		x, err := core.One[Component](c, "component", `passport_components WHERE id=$1 AND state IN ('PROPOSED','ACCEPTED') AND standing<>$2 FOR UPDATE SKIP LOCKED`, n.ID, n.Standing)
		if core.Code(err) == "COMPONENT_NOT_FOUND" {
			continue
		}
		if err != nil {
			return err
		}
		if x, err = core.Update[Component](c, "passport_components", x.ID, x.Version, core.Set{"standing": n.Standing}); err != nil {
			return err
		}
		if x.State == "ACCEPTED" {
			if err = emit(c, x); err != nil {
				return err
			}
		}
	}
	return nil
}

// Ended follows a report that can no longer be relied on.
func Ended(c *core.C, r reports.Report, _ engagements.Mandate) error {
	return refresh(c, `p.report_id=$2`, r.ID)
}

// Sweep notices expiry, restored reports and restricted signers.
func (m *Module) Sweep(c *core.C) error {
	return c.InTx(func() error { return refresh(c, `$2`, true) })
}

// Input offers a report to a passport.
type Input struct {
	Source        string `json:"source" schema:"required,enum=individual-owner|business-operations"`
	PropertyRef   ids.ID `json:"property_ref" schema:"required"`
	PublicSummary string `json:"public_summary" schema:"required,min=10,max=500"`
	Visibility    string `json:"visibility" schema:"required,enum=OWNER|BUYER|PUBLIC"`
}

func (m *Module) contribute(c *core.C, in Input) (Component, error) {
	r, err := core.One[reports.Report](c, "report", `reports WHERE id=$1 AND workspace_id=$2 FOR UPDATE`, c.ID("id"), c.P.Workspace)
	if err != nil {
		return Component{}, err
	}
	v, err := engagements.Working(c, r.MandateID, false)
	if err != nil {
		return Component{}, core.Missing("report")
	}
	if v.PropertyRef == nil || *v.PropertyRef != in.PropertyRef || r.PropertyRef == nil || *r.PropertyRef != in.PropertyRef {
		return Component{}, core.Refuse("PROPERTY_MISMATCH", "This report was not written about that property.")
	}
	if !r.Current(c.Now()) || r.DeliveredAt == nil {
		return Component{}, core.Refuse("REPORT_NOT_CURRENT", "Only a current signed report that the client received can join a passport.")
	}
	x := Component{Base: c.New("PROPOSED"), ReportID: r.ID, SeriesID: r.SeriesID, MandateID: v.ID, Source: in.Source, PropertyRef: in.PropertyRef, Kind: r.Kind, Title: r.Title, PublicSummary: in.PublicSummary, Visibility: in.Visibility, ManifestDigest: r.ManifestDigest, Standing: "CURRENT", ContributedBy: c.P.Account}
	if x, err = core.Insert(c, "passport_components", x); err != nil {
		return x, err
	}
	if err = refresh(c, `p.id=$2`, x.ID); err != nil {
		return x, err
	}
	if x, err = core.One[Component](c, "component", `passport_components WHERE id=$1`, x.ID); err != nil {
		return x, err
	}
	c.Audit("passport.contributed", "passport_component", x.ID, map[string]any{"report_id": r.ID, "source": x.Source, "property_ref": x.PropertyRef, "visibility": x.Visibility})
	return x, engagements.TellClient(c, v.ClientID, "May this report join the property's record?", "passport_component", x.ID, "passport:"+x.ID.String())
}

// Reason explains a step.
type Reason struct {
	Version int64  `json:"version" schema:"required,min=1"`
	Reason  string `json:"reason" schema:"required,min=5,max=1000"`
}

func live(c *core.C, id ids.ID, version int64) (Component, error) {
	x, err := core.One[Component](c, "component", `passport_components WHERE id=$1 FOR UPDATE`, id)
	if err == nil && version != x.Version {
		err = core.ErrStale
	}
	return x, err
}

func (m *Module) withdraw(c *core.C, in Reason) (Component, error) {
	x, err := core.One[Component](c, "component", `passport_components WHERE id=$1 AND workspace_id=$2 FOR UPDATE`, c.ID("id"), c.P.Workspace)
	if err != nil {
		return x, err
	}
	if in.Version != x.Version {
		return x, core.ErrStale
	}
	return end(c, x, "WITHDRAWN", in.Reason, "professional:"+c.P.Account.String())
}

func end(c *core.C, x Component, to, reason, by string) (Component, error) {
	was := x.State
	x, err := core.Transition[Component](c, "passport_components", x.Base, to, core.Set{"end_reason": reason})
	if err != nil {
		return x, err
	}
	c.Audit("passport.component_ended", "passport_component", x.ID, map[string]any{"state": to, "by": by})
	if was != "ACCEPTED" {
		return x, nil
	}
	return x, emit(c, x)
}

// Consent is the client's answer: the report was written for them, so it
// joins a passport only when they agree.
type Consent struct {
	Version int64 `json:"version" schema:"required,min=1"`
	Allow   bool  `json:"allow"`
}

func mine(c *core.C, p engagements.Party, id ids.ID) (Component, error) {
	x, err := core.One[Component](c, "component", `passport_components WHERE id=$1 FOR UPDATE`, id)
	if err != nil {
		return x, err
	}
	if _, err = engagements.ForParty(c, p, x.MandateID, false); err != nil {
		return Component{}, core.Missing("component")
	}
	return x, nil
}

func (m *Module) consent(c *core.C, p engagements.Party, in Consent) (Component, error) {
	x, err := mine(c, p, c.ID("id"))
	if err != nil {
		return x, err
	}
	if in.Version != x.Version {
		return x, core.ErrStale
	}
	switch {
	case !in.Allow && x.State == "PROPOSED":
		return end(c, x, "REJECTED", "The client did not agree.", p.Name())
	case !in.Allow && x.State == "ACCEPTED":
		return end(c, x, "WITHDRAWN", "The client withdrew consent.", p.Name())
	case x.State != "PROPOSED" || x.ConsentedAt != nil:
		return x, core.Refuse("ALREADY_ANSWERED", "This question was already answered.")
	}
	if x, err = core.Update[Component](c, "passport_components", x.ID, x.Version, core.Set{"consented_by": p.Name(), "consented_at": c.Now()}); err != nil {
		return x, err
	}
	c.Audit("passport.consented", "passport_component", x.ID, map[string]any{"by": p.Name()})
	return x, nil
}

// Entry is what the property's service may know about a component.
type Entry struct {
	ID             ids.ID     `json:"id"`
	Version        int64      `json:"version"`
	Source         string     `json:"source"`
	PropertyRef    ids.ID     `json:"property_ref"`
	ReportID       ids.ID     `json:"report_id"`
	Revision       int        `json:"revision"`
	Kind           string     `json:"kind"`
	Title          string     `json:"title"`
	PublicSummary  string     `json:"public_summary"`
	Visibility     string     `json:"visibility"`
	ManifestDigest string     `json:"manifest_digest"`
	State          string     `json:"state"`
	Standing       string     `json:"standing"`
	Issuer         string     `json:"issuer"`
	Disciplines    []string   `json:"disciplines"`
	SignedAt       *time.Time `json:"signed_at"`
	ValidUntil     *time.Time `json:"valid_until"`
	Consented      bool       `json:"consented"`
	HolderID       *ids.ID    `json:"holder_id"`
	HolderOrg      *ids.ID    `json:"holder_org"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// Items is a complete, bounded list.
type Items struct {
	Items []Entry `json:"items"`
}

const entries = `(SELECT p.id,p.version,p.source,p.property_ref,p.report_id,r.revision,p.kind,p.title,p.public_summary,p.visibility,p.manifest_digest,p.state,` + standing + ` AS standing,w.name AS issuer,ARRAY(SELECT DISTINCT s.discipline FROM report_signatures s WHERE s.report_id=r.id ORDER BY 1) AS disciplines,r.signed_at,r.valid_until,p.consented_at IS NOT NULL AS consented,p.holder_id,p.holder_org,p.updated_at,p.mandate_id
 FROM passport_components p JOIN reports r ON r.id=p.report_id JOIN workspaces w ON w.id=p.workspace_id WHERE p.source=$2 AND p.property_ref=$3) q`

// holds are the only services that hold properties.
var holds = core.From(platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService)

func source(c *core.C, name string) (string, error) {
	switch s := platform.Domain(name); {
	case s == platform.DomainIndividualOwner && c.P.Service != platform.BusinessOperationsService, s == platform.DomainBusinessOperations && c.P.Service != platform.IndividualOwnerService:
		return name, nil
	}
	return "", core.Missing("passport")
}

// standings lists what was accepted. The caller has no user behind it, so
// it learns the standing of components but never what a report says.
func (m *Module) standings(c *core.C) (Items, error) {
	src, err := source(c, c.Query("source"))
	if err != nil {
		return Items{}, err
	}
	list, err := core.All[Entry](c, entries+` WHERE state<>'PROPOSED' AND consented ORDER BY id DESC LIMIT 500`, c.Now(), src, c.ID("property_id"))
	return Items{Items: list}, err
}

// offered lists what waits for a decision by the property's holder.
func (m *Module) offered(c *core.C) (Items, error) {
	p, err := holder(c)
	if err != nil {
		return Items{}, err
	}
	where, args := p.Match(4)
	list, err := core.All[Entry](c, entries+` WHERE state='PROPOSED' AND (consented OR EXISTS(SELECT 1 FROM mandates WHERE mandates.id=q.mandate_id AND `+where+`)) ORDER BY id DESC LIMIT 200`, append([]any{c.Now(), string(p.Domain), c.ID("property_id")}, args...)...)
	return Items{Items: list}, err
}

// holder is the user whose service vouches that they hold the property.
func holder(c *core.C) (engagements.Party, error) {
	p, err := engagements.FromService(c)
	if err == nil {
		_, err = source(c, string(p.Domain))
	}
	return p, err
}

// Decision is the holder's decision about one component.
type Decision struct {
	Version    int64  `json:"version" schema:"required,min=1"`
	Action     string `json:"action" schema:"required,enum=ACCEPT|REJECT|REVOKE"`
	Visibility string `json:"visibility" schema:"enum=OWNER|BUYER|PUBLIC"`
	Reason     string `json:"reason" schema:"required,min=5,max=1000"`
}

var width = map[string]int{"OWNER": 0, "BUYER": 1, "PUBLIC": 2}

func (m *Module) decide(c *core.C, in Decision) (Component, error) {
	p, err := holder(c)
	if err != nil {
		return Component{}, err
	}
	x, err := live(c, c.ID("id"), in.Version)
	if err != nil {
		return x, err
	}
	if x.PropertyRef != c.ID("property_id") || x.Source != string(p.Domain) {
		return Component{}, core.Missing("component")
	}
	_, err = engagements.ForParty(c, p, x.MandateID, false)
	client := err == nil
	if x.ConsentedAt == nil && !client {
		return Component{}, core.Missing("component") // nobody else learns that it exists
	}
	switch in.Action {
	case "REJECT":
		return end(c, x, "REJECTED", in.Reason, p.Name())
	case "REVOKE":
		return end(c, x, "REVOKED", in.Reason, p.Name())
	}
	if err = refresh(c, `p.id=$2`, x.ID); err != nil {
		return x, err
	}
	if x, err = core.One[Component](c, "component", `passport_components WHERE id=$1`, x.ID); err != nil {
		return x, err
	}
	if !slices.Contains([]string{"CURRENT", "BLOCKING", "INCONCLUSIVE"}, x.Standing) {
		return x, core.Refuse("REPORT_NOT_CURRENT", "The report behind this entry can no longer be relied on.")
	}
	if in.Visibility == "" {
		in.Visibility = x.Visibility
	}
	if width[in.Visibility] > width[x.Visibility] {
		return x, core.Refuse("VISIBILITY_TOO_WIDE", "The client allowed a narrower audience.")
	}
	old, err := core.All[Component](c, `passport_components WHERE series_id=$1 AND state='ACCEPTED' FOR UPDATE`, x.SeriesID)
	if err != nil {
		return x, err
	}
	for _, o := range old {
		if _, err = end(c, o, "SUPERSEDED", "A corrected report replaced this one.", p.Name()); err != nil {
			return x, err
		}
	}
	set := core.Set{"decided_by": p.Name(), "decided_at": c.Now(), "holder_id": p.ID, "visibility": in.Visibility}
	if !p.Org.IsZero() {
		set["holder_org"] = p.Org
	}
	if x.ConsentedAt == nil {
		set["consented_by"], set["consented_at"] = p.Name(), c.Now()
	}
	if x, err = core.Transition[Component](c, "passport_components", x.Base, "ACCEPTED", set); err != nil {
		return x, err
	}
	c.Audit("passport.component_accepted", "passport_component", x.ID, map[string]any{"by": p.Name(), "visibility": x.Visibility, "manifest_digest": x.ManifestDigest})
	return x, emit(c, x)
}

// private kinds stay with the person they were written for when the property
// changes hands.
var private = []string{"LEGAL_OPINION", "VALUATION_REPORT"}

// Open names who reads a report behind a component and why.
type Open struct {
	Audience string `json:"audience" schema:"required,enum=OWNER|BUYER"`
	Reader   string `json:"reader" schema:"required,min=3,max=200"`
	Purpose  string `json:"purpose" schema:"required,min=3,max=300"`
}

// open shows the signed report to somebody whom the property's service let
// in. That service answers for the property; the limits here are the
// client's and the professional's.
func (m *Module) open(c *core.C, in Open) (reports.Detail, error) {
	p, err := holder(c)
	if err != nil {
		return reports.Detail{}, err
	}
	x, err := core.One[Component](c, "component", `passport_components WHERE id=$1 AND source=$2 AND property_ref=$3 AND state='ACCEPTED'`, c.ID("id"), string(p.Domain), c.ID("property_id"))
	if err != nil {
		return reports.Detail{}, err
	}
	same := x.HolderOrg != nil && *x.HolderOrg == p.Org || x.HolderOrg == nil && p.Org.IsZero() && x.HolderID != nil && *x.HolderID == p.ID
	if in.Audience == "BUYER" && x.Visibility == "OWNER" || !same && slices.Contains(private, x.Kind) {
		return reports.Detail{}, core.Missing("component")
	}
	return m.Reports.Shared(c, x.ReportID, p.Name()+" for "+in.Reader, in.Purpose)
}

// Routes declares the passport API.
func (m *Module) Routes() []core.Route {
	state := core.Q("state", "Only this state.")
	return slices.Concat(core.Tagged("Property passports",
		core.Get("/passport", "passport.publish", "Reports offered to property passports", func(c *core.C) (core.Page[Component], error) {
			return core.List[Component](c, "passport_components", `workspace_id=$1 AND ($2='' OR state=$2)`, c.P.Workspace, c.Query("state"))
		}, state, core.Paging()),
		core.Post("/reports/{id}/passport", "passport.publish", "Offer a signed report to the passport of the property it is about", m.contribute, core.Status(201)),
		core.Post("/passport/{id}/withdraw", "passport.publish", "Take a report out of a passport and tell the property's service", m.withdraw),
		core.Get("/professionals/property-passports/{property_id}/components", "", "Accepted components and their live standing; no report content", m.standings, core.Q("source", "individual-owner or business-operations."), holds),
		core.Get("/professionals/property-passports/{property_id}/offers", "", "Components that wait for the property holder", m.offered, holds),
		core.Post("/professionals/property-passports/{property_id}/components/{id}/decide", "", "Accept, reject or revoke a component as the property's holder", m.decide, holds),
		core.Plain("POST", "/professionals/property-passports/{property_id}/components/{id}/report", "", "Open the signed report behind a component; the access is recorded", m.open, holds),
	), core.Tagged("Property passports",
		slices.Concat(
			engagements.Reads("/passport-consents", "Reports about my property that ask to join its passport", func(c *core.C, p engagements.Party) (core.Page[Component], error) {
				where, args := p.Match(2)
				return core.List[Component](c, "passport_components", `($1='' OR state=$1) AND EXISTS(SELECT 1 FROM mandates WHERE mandates.id=passport_components.mandate_id AND `+where+`)`, append([]any{c.Query("state")}, args...)...)
			}, state, core.Paging()),
			engagements.Both("/passport-consents/{id}", "Allow or refuse that my report joins a passport", m.consent))...))
}
