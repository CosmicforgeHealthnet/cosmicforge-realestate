// Package directory publishes the services of verified professionals. The
// answer of a search is computed from current credentials, firm state and
// restrictions, so nothing needs to be withdrawn from an index when one ends.
package directory

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// OfferingChanged tells projections to read the offering again.
var OfferingChanged = core.Event("professional.offering.changed.v1", "offering", map[string]any{"offering_id": core.UUID, "workspace_id": core.UUID, "service": core.Str, "state": core.Str, "published_version": core.Int})

func init() {
	core.Machine("offerings", "DRAFT>PUBLISHED,PUBLISHED>PAUSED,PAUSED>PUBLISHED,PUBLISHED>WITHDRAWN,PAUSED>WITHDRAWN,DRAFT>WITHDRAWN")
}

// Module manages offerings and discovery.
type Module struct{}

// Offering is one service a workspace offers, with named practitioners.
type Offering struct {
	core.Base
	CreatedBy         ids.ID     `json:"created_by"`
	Service           string     `json:"service"`
	Title             string     `json:"title"`
	Description       string     `json:"description"`
	PractitionerIDs   []ids.ID   `json:"practitioner_ids"`
	Jurisdictions     []string   `json:"jurisdictions"`
	Focus             []string   `json:"focus"`
	Languages         []string   `json:"languages"`
	ConsultationModes []string   `json:"consultation_modes"`
	Accessibility     []string   `json:"accessibility"`
	LogoMediaID       *ids.ID    `json:"logo_media_id"`
	FeeBasis          string     `json:"fee_basis"`
	FeeFromMinor      *int64     `json:"fee_from_minor"`
	FeeToMinor        *int64     `json:"fee_to_minor"`
	Currency          *string    `json:"currency"`
	TurnaroundDays    *int       `json:"turnaround_days"`
	Accepting         bool       `json:"accepting"`
	PublishedVersion  int        `json:"published_version"`
	PublishedAt       *time.Time `json:"published_at"`
}

// Input describes an offering. The fee is an indication, never a quote.
type Input struct {
	Version           int64    `json:"version" schema:"min=0"`
	Service           string   `json:"service" schema:"required,format=code"`
	Title             string   `json:"title" schema:"required,min=5,max=120"`
	Description       string   `json:"description" schema:"required,min=20,max=3000"`
	PractitionerIDs   []ids.ID `json:"practitioner_ids" schema:"items=50"`
	Jurisdictions     []string `json:"jurisdictions" schema:"required,format=region,items=60"`
	Focus             []string `json:"focus" schema:"enum=RESIDENTIAL|COMMERCIAL|LAND|DEVELOPMENT|HOSPITALITY|DISPUTES|VALUATION|RENTAL|SALE|INSURANCE,items=10"`
	Languages         []string `json:"languages" schema:"format=language,items=10"`
	ConsultationModes []string `json:"consultation_modes" schema:"enum=IN_PERSON|VIDEO|PHONE|WRITTEN,items=4"`
	Accessibility     []string `json:"accessibility" schema:"max=80,items=10"`
	LogoMediaID       *ids.ID  `json:"logo_media_id"`
	FeeBasis          string   `json:"fee_basis" schema:"required,enum=FIXED|HOURLY|MILESTONE|ON_REQUEST"`
	FeeFromMinor      *int64   `json:"fee_from_minor" schema:"min=1"`
	FeeToMinor        *int64   `json:"fee_to_minor" schema:"min=1"`
	Currency          *string  `json:"currency" schema:"format=currency"`
	TurnaroundDays    *int     `json:"turnaround_days" schema:"min=1,max=365"`
	Accepting         *bool    `json:"accepting"`
}

// Card is the public view of an offering: no contact, licence number or
// evidence, and no statement that the platform guarantees the work.
type Card struct {
	ID                ids.ID         `json:"id"`
	WorkspaceID       ids.ID         `json:"workspace_id"`
	ProviderKind      string         `json:"provider_kind"`
	ProviderName      string         `json:"provider_name"`
	VerifiedFirm      bool           `json:"verified_firm"`
	Service           string         `json:"service"`
	Title             string         `json:"title"`
	Description       string         `json:"description"`
	Jurisdictions     []string       `json:"jurisdictions"`
	Focus             []string       `json:"focus"`
	Languages         []string       `json:"languages"`
	ConsultationModes []string       `json:"consultation_modes"`
	Accessibility     []string       `json:"accessibility"`
	LogoMediaID       *ids.ID        `json:"logo_media_id"`
	FeeBasis          string         `json:"fee_basis"`
	FeeFromMinor      *int64         `json:"fee_from_minor"`
	FeeToMinor        *int64         `json:"fee_to_minor"`
	Currency          *string        `json:"currency"`
	TurnaroundDays    *int           `json:"turnaround_days"`
	Accepting         bool           `json:"accepting"`
	PublishedVersion  int            `json:"published_version"`
	Completed         int            `json:"completed"`
	RatingCount       int            `json:"rating_count"`
	RatingAverage     *float64       `json:"rating_average"`
	UpheldComplaints  int            `json:"upheld_complaints"`
	Practitioners     []Practitioner `json:"practitioners"`
	Notice            string         `json:"notice"`
}

// Practitioner is a named person whose current qualification backs the offering.
type Practitioner struct {
	AccountID   ids.ID    `json:"account_id"`
	Name        string    `json:"name"`
	Profession  string    `json:"profession"`
	IssuingBody string    `json:"issuing_body"`
	Region      string    `json:"region"`
	ValidUntil  time.Time `json:"valid_until"`
}

// Results is one page of a search. No total is given.
type Results struct {
	Items      []Card  `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

const notice = "Verification covers the licence shown, on its dates. It is not a guarantee of the work, a title or an approval."

var sources = core.From(platform.MarketplaceService, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService, platform.PropertyManagerService, platform.AdminService)

// Routes declares the directory API.
func (m *Module) Routes() []core.Route {
	filters := []core.Option{core.Q("service", "Service code."), core.Q("jurisdiction", "ISO 3166 region the work is in."), core.Q("focus", "Property focus."), core.Q("language", "ISO 639-1 language."), core.Q("mode", "Consultation mode."), core.Q("currency", "Currency of max_fee_minor."), core.Q("max_fee_minor", "Highest starting fee."),
		core.Q("min_rating", "Lowest average rating, 1-5."), core.Q("verified_firm", "true for verified firms only."), core.Q("accepting", "true for those taking new work."), core.Q("sort", "relevance, fee, rating or newest."), core.Q("limit", "Page size, 1-50."), core.Q("cursor", "next_cursor of the previous page.")}
	return slices.Concat(core.Tagged("Services and directory",
		core.Get("/offerings", "workspace.view", "List the workspace's services", func(c *core.C) (core.Page[Offering], error) {
			return core.List[Offering](c, "offerings", "workspace_id=$1", c.P.Workspace)
		}, core.Paging()),
		core.Post("/offerings", "offering.manage", "Draft a service", m.create, core.Status(201)),
		core.Put("/offerings/{id}", "offering.manage", "Change a service; a published one is checked and versioned again", m.update),
		core.Post("/offerings/{id}/publish", "offering.manage", "Publish a service backed by current qualifications", m.publish),
		core.Post("/offerings/{id}/pause", "offering.manage", "Hide a service for now", m.move("PAUSED")),
		core.Post("/offerings/{id}/withdraw", "offering.manage", "Withdraw a service for good", m.move("WITHDRAWN")),
		core.Get("/directory", "", "Search verified professionals and firms", m.search, append(filters, core.Anonymous())...),
		core.Get("/directory/{id}", "", "One listed service", m.card, core.Anonymous()),
	), core.Tagged("Directory for other services",
		core.Get("/professionals/offerings", "", "Signed directory search", m.search, append(filters, sources)...),
		core.Get("/professionals/offerings/{id}", "", "Signed readback of a listed service; not found once it is no longer eligible", m.card, sources),
	))
}

func (m *Module) check(c *core.C, in Input) (Input, error) {
	if len(in.PractitionerIDs) == 0 {
		in.PractitionerIDs = []ids.ID{c.P.Account}
	}
	n := 0
	if _, err := c.Scan([]any{&n}, `SELECT count(DISTINCT account_id)::int FROM workspace_memberships WHERE workspace_id=$1 AND account_id=ANY($2) AND state='ACTIVE'`, c.P.Workspace, in.PractitionerIDs); err != nil || n != len(in.PractitionerIDs) {
		return in, errors.Join(err, core.Bad("UNKNOWN_PRACTITIONER", "Every practitioner must be an active member of this workspace, named once."))
	}
	if in.FeeBasis == "ON_REQUEST" != (in.FeeFromMinor == nil) || (in.FeeFromMinor == nil) != (in.Currency == nil) || in.FeeToMinor != nil && (in.FeeFromMinor == nil || *in.FeeToMinor < *in.FeeFromMinor) {
		return in, core.Bad("INVALID_FEE", "Give a starting fee with its currency, or choose ON_REQUEST.")
	}
	return in, nil
}

func (in Input) set() core.Set {
	s := core.Set{"title": in.Title, "description": in.Description, "practitioner_ids": in.PractitionerIDs, "jurisdictions": in.Jurisdictions, "focus": append([]string{}, in.Focus...), "languages": append([]string{}, in.Languages...), "consultation_modes": append([]string{}, in.ConsultationModes...),
		"accessibility": append([]string{}, in.Accessibility...), "logo_media_id": in.LogoMediaID, "fee_basis": in.FeeBasis, "fee_from_minor": in.FeeFromMinor, "fee_to_minor": in.FeeToMinor, "currency": in.Currency, "turnaround_days": in.TurnaroundDays}
	if in.Accepting != nil {
		s["accepting"] = *in.Accepting
	}
	return s
}

func (m *Module) create(c *core.C, in Input) (Offering, error) {
	in, err := m.check(c, in)
	if err != nil {
		return Offering{}, err
	}
	if _, err = core.One[credentials.ServiceType](c, "service", `current_services WHERE code=$1 AND active`, in.Service); err != nil {
		return Offering{}, err
	}
	o, err := core.Insert(c, "offerings", Offering{Base: c.New("DRAFT"), CreatedBy: c.P.Account, Service: in.Service, Title: in.Title, Description: in.Description, PractitionerIDs: in.PractitionerIDs, Jurisdictions: in.Jurisdictions, Focus: in.Focus, Languages: in.Languages, ConsultationModes: in.ConsultationModes,
		Accessibility: in.Accessibility, LogoMediaID: in.LogoMediaID, FeeBasis: in.FeeBasis, FeeFromMinor: in.FeeFromMinor, FeeToMinor: in.FeeToMinor, Currency: in.Currency, TurnaroundDays: in.TurnaroundDays, Accepting: in.Accepting == nil || *in.Accepting})
	c.Audit("offering.drafted", "offering", o.ID, map[string]any{"service": o.Service})
	return o, err
}

func (m *Module) update(c *core.C, in Input) (Offering, error) {
	o, err := core.Lock[Offering](c, "offerings", "offering", c.ID("id"))
	if err != nil {
		return o, err
	}
	if in.Service != o.Service || o.State == "WITHDRAWN" {
		return o, core.Refuse("OFFERING_LOCKED", "Another service needs another offering, and a withdrawn one stays withdrawn.")
	}
	if in, err = m.check(c, in); err != nil {
		return o, err
	}
	if o, err = core.Update[Offering](c, "offerings", o.ID, in.Version, in.set()); err != nil || o.State != "PUBLISHED" {
		return o, err
	}
	return m.version(c, o)
}

// version checks the content against current authority and freezes it.
func (m *Module) version(c *core.C, o Offering) (Offering, error) {
	if err := workspaces.Verified(c); err != nil {
		return o, err
	}
	for _, j := range o.Jurisdictions {
		reason := ""
		ok := false
		for _, p := range o.PractitionerIDs {
			e, err := credentials.Eligible(c, p, o.Service, j, false)
			if err != nil {
				return o, err
			}
			ok, reason = ok || e.Eligible, e.Reason
		}
		if !ok {
			return o, core.Denied("NOT_ELIGIBLE", "Nobody named in this offering can do this service in "+j+". "+reason)
		}
	}
	o, err := core.Update[Offering](c, "offerings", o.ID, o.Version, core.Set{"state": "PUBLISHED", "published_version": o.PublishedVersion + 1, "published_at": c.Now()})
	if err != nil {
		return o, err
	}
	if _, err = c.Exec(`INSERT INTO offering_versions(offering_id,published_version,content,published_by) VALUES($1,$2,$3,$4)`, o.ID, o.PublishedVersion, o, c.P.Account); err != nil {
		return o, err
	}
	c.Audit("offering.published", "offering", o.ID, map[string]any{"published_version": o.PublishedVersion})
	return o, changed(c, o)
}

func changed(c *core.C, o Offering) error {
	return c.Emit(OfferingChanged, "offering", o.ID, map[string]any{"offering_id": o.ID, "workspace_id": o.WorkspaceID, "service": o.Service, "state": o.State, "published_version": o.PublishedVersion})
}

func (m *Module) publish(c *core.C, _ core.None) (Offering, error) {
	o, err := core.Lock[Offering](c, "offerings", "offering", c.ID("id"))
	if err != nil {
		return o, err
	}
	if o.State == "WITHDRAWN" || o.State == "PUBLISHED" {
		return o, apperrors.InvalidStateTransition(o.State, "PUBLISHED")
	}
	return m.version(c, o)
}

func (m *Module) move(to string) func(*core.C, core.None) (Offering, error) {
	return func(c *core.C, _ core.None) (Offering, error) {
		o, err := core.Lock[Offering](c, "offerings", "offering", c.ID("id"))
		if err != nil {
			return o, err
		}
		if o, err = core.Transition[Offering](c, "offerings", o.Base, to, nil); err != nil {
			return o, err
		}
		c.Audit("offering."+strings.ToLower(to), "offering", o.ID, nil)
		return o, changed(c, o)
	}
}

// listed is the live eligibility of an offering o for region $1 (” = any).
const listed = `o.state='PUBLISHED' AND w.state='ACTIVE' AND (f.id IS NULL OR f.state='VERIFIED' AND (f.expires_at IS NULL OR f.expires_at>now()))
 AND NOT EXISTS(SELECT 1 FROM restrictions r WHERE r.state='ACTIVE' AND (r.expires_at IS NULL OR r.expires_at>now()) AND r.effect IN ('FULL','UNLISTED','NO_NEW_WORK') AND (r.target_id=o.id OR r.target_id=f.id))
 AND ($1='' OR EXISTS(SELECT 1 FROM unnest(o.jurisdictions) j WHERE j=$1 OR length(j)=2 AND $1 LIKE j||'-%'))
 AND EXISTS(SELECT 1 FROM unnest(o.practitioner_ids) p JOIN domain_accounts a ON a.id=p AND a.status='ACTIVE' JOIN workspace_memberships m ON m.workspace_id=o.workspace_id AND m.account_id=p AND m.state='ACTIVE' AND (m.expires_at IS NULL OR m.expires_at>now())
  WHERE NOT EXISTS(SELECT 1 FROM restrictions r WHERE r.target_id=p AND r.state='ACTIVE' AND (r.expires_at IS NULL OR r.expires_at>now()) AND r.effect IN ('FULL','UNLISTED','NO_NEW_WORK'))
  AND (NOT s.regulated OR EXISTS(SELECT 1 FROM credentials k WHERE k.account_id=p AND ` + backs + ` AND (NOT s.requires_insurance OR EXISTS(SELECT 1 FROM credential_proofs i WHERE i.credential_id=k.id AND i.kind='PROFESSIONAL_INDEMNITY' AND i.state='VERIFIED' AND i.expires_at>now())))))`

const backs = `k.profession=ANY(s.professions) AND k.state='VERIFIED' AND NOT k.quarantined AND k.expires_at>now() AND ($1='' OR k.jurisdiction=$1 OR length(k.jurisdiction)=2 AND $1 LIKE k.jurisdiction||'-%')
 AND NOT EXISTS(SELECT 1 FROM restrictions r WHERE r.target_id=k.id AND r.state='ACTIVE' AND (r.expires_at IS NULL OR r.expires_at>now()) AND r.effect IN ('FULL','UNLISTED','NO_NEW_WORK'))`

const cards = `SELECT o.id,o.workspace_id,w.kind AS provider_kind,CASE WHEN f.id IS NULL THEN (SELECT display_name FROM domain_accounts WHERE id=w.account_id) ELSE coalesce(nullif(f.trading_name,''),f.legal_name) END AS provider_name,f.id IS NOT NULL AS verified_firm,o.service,o.title,o.description,o.jurisdictions,o.focus,o.languages,o.consultation_modes,o.accessibility,o.logo_media_id,
 o.fee_basis,o.fee_from_minor,o.fee_to_minor,o.currency,o.turnaround_days,o.accepting,o.published_version,coalesce(q.completed,0) AS completed,coalesce(q.rating_count,0) AS rating_count,CASE WHEN q.rating_count>0 THEN round(q.rating_sum::numeric/(5*q.rating_count),2)::float8 END AS rating_average,coalesce(q.upheld_complaints,0) AS upheld_complaints,
 coalesce((SELECT jsonb_agg(jsonb_build_object('account_id',x.id,'name',x.display_name,'profession',x.profession,'issuing_body',x.issuing_body,'region',x.jurisdiction,'valid_until',x.expires_at)) FROM (SELECT a.id,a.display_name,k.profession,k.issuing_body,k.jurisdiction,k.expires_at FROM credentials k JOIN domain_accounts a ON a.id=k.account_id WHERE k.account_id=ANY(o.practitioner_ids) AND ` + backs + ` ORDER BY a.display_name,k.id LIMIT 20) x),'[]') AS practitioners,
 '` + notice + `' AS notice,o.published_at
 FROM offerings o JOIN workspaces w ON w.id=o.workspace_id LEFT JOIN firms f ON f.id=w.firm_id JOIN current_services s ON s.code=o.service AND s.active LEFT JOIN reputations q ON q.workspace_id=o.workspace_id WHERE ` + listed

func (m *Module) card(c *core.C) (Card, error) {
	region := c.Query("jurisdiction")
	return core.One[Card](c, "service", `(`+cards+` AND o.id=$2) x`, region, c.ID("id"))
}

func (m *Module) search(c *core.C) (Results, error) {
	region := c.Query("jurisdiction")
	if region != "" && !core.Format("region", region) {
		return Results{}, apperrors.InvalidRequest("jurisdiction must be an ISO 3166 region.")
	}
	args, where := []any{region}, ""
	add := func(cond string, v any) {
		args = append(args, v)
		where += fmt.Sprintf(" AND "+cond, len(args))
	}
	for q, cond := range map[string]string{"service": "o.service=$%d", "focus": "$%d=ANY(o.focus)", "language": "$%d=ANY(o.languages)", "mode": "$%d=ANY(o.consultation_modes)"} {
		if v := c.Query(q); v != "" {
			add(cond, v)
		}
	}
	number := func(q string, max int64) (int64, error) {
		v := c.Query(q)
		if v == "" {
			return 0, nil
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 || n > max {
			return 0, apperrors.InvalidRequest(q + " is out of range.")
		}
		return n, nil
	}
	fee, err := number("max_fee_minor", 1<<53)
	if err != nil {
		return Results{}, err
	}
	if fee > 0 {
		if c.Query("currency") == "" {
			return Results{}, apperrors.InvalidRequest("max_fee_minor needs a currency.")
		}
		add("o.fee_from_minor<=$%d", fee)
	}
	if v := c.Query("currency"); v != "" {
		add("o.currency=$%d", v)
	}
	rating, err := number("min_rating", 5)
	if err != nil {
		return Results{}, err
	}
	if rating > 0 {
		add("q.rating_count>0 AND q.rating_sum::numeric/(5*q.rating_count)>=$%d", rating)
	}
	if c.Query("verified_firm") == "true" {
		where += " AND f.id IS NOT NULL"
	}
	if c.Query("accepting") == "true" {
		where += " AND o.accepting"
	}
	limit, err := number("limit", 50)
	if err != nil {
		return Results{}, err
	}
	if limit == 0 {
		limit = 20
	}
	offset, err := number("cursor", 1000)
	if err != nil {
		return Results{}, err
	}
	order, ok := map[string]string{"": "completed DESC,published_at DESC,id", "relevance": "completed DESC,published_at DESC,id", "fee": "currency NULLS LAST,fee_from_minor NULLS LAST,id", "rating": "rating_average DESC NULLS LAST,rating_count DESC,id", "newest": "published_at DESC,id"}[c.Query("sort")]
	if !ok {
		return Results{}, apperrors.InvalidRequest("sort must be relevance, fee, rating or newest.")
	}
	args = append(args, limit+1, offset)
	items, err := core.All[Card](c, fmt.Sprintf(`(%s%s) x ORDER BY %s LIMIT $%d OFFSET $%d`, cards, where, order, len(args)-1, len(args)), args...)
	if err != nil {
		return Results{}, err
	}
	r := Results{Items: items}
	if int64(len(items)) > limit {
		r.Items = items[:limit]
		next := strconv.FormatInt(offset+limit, 10)
		r.NextCursor = &next
	}
	return r, nil
}

// Published reports the workspace and service of an offering that is
// eligible now; other modules use it to accept a request for it.
func Published(c *core.C, id ids.ID, region string) (Card, error) {
	return core.One[Card](c, "service", `(`+cards+` AND o.id=$2 AND o.accepting) x`, region, id)
}

// Withdrawn announces every offering that a decision may have hidden, so
// that projections elsewhere read it again.
func Withdrawn(c *core.C, r credentials.Restriction) error {
	list, err := core.All[Offering](c, `offerings WHERE state='PUBLISHED' AND (id=$1 OR $1=ANY(practitioner_ids) OR workspace_id IN (SELECT id FROM workspaces WHERE firm_id=$1) OR practitioner_ids && ARRAY(SELECT account_id FROM credentials WHERE id=$1)) LIMIT 500`, r.TargetID)
	for _, o := range list {
		if err = errors.Join(err, changed(c, o)); err != nil {
			return err
		}
	}
	return err
}
