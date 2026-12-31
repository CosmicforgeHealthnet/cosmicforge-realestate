// Package passport composes the property passport and decides whether the
// proof that a policy asks for is present before a listing goes public. It
// keeps links and standings, never copies of reports. The origin that holds
// the property proves its own authority before it calls a Holder method.
package passport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

// Property names a property in the registry of its origin. The same id in
// two origins is two properties.
type Property struct {
	Source platform.Domain
	ID     ids.ID
}

// Holder is the person or company whose authority the origin confirmed.
type Holder struct {
	Property
	Actor, Org ids.ID
}

// as calls Professional Services in the name of the holder.
func (h Holder) as(ctx context.Context) context.Context {
	return requestcontext.WithOrganization(requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(h.Source), ID: h.Actor}), h.Org)
}

// Component is a professional record linked to the passport.
type Component struct {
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
	UpdatedAt      time.Time  `json:"updated_at"`
	Verified       bool       `json:"verified"`
}

func (c Component) current(now time.Time) bool {
	return c.State == "ACCEPTED" && c.Standing == "CURRENT" && (c.ValidUntil == nil || c.ValidUntil.AddDate(0, 0, 1).After(now))
}

const base = "/internal/v1/professionals/property-passports/"

func unavailable() error {
	return apperrors.Unavailable("The professional records of this property cannot be checked now. Try again shortly.")
}

func call(ctx context.Context, client *httpx.Client, method, path string, query url.Values, key string, body, out any) error {
	if client == nil {
		return unavailable()
	}
	var reply struct {
		Data json.RawMessage `json:"data"`
	}
	if err := client.Do(ctx, httpx.Request{Method: method, Path: path, Query: query, Body: body, IdempotencyKey: key}, &reply); err != nil {
		return httpx.ToAppError(err)
	}
	return json.Unmarshal(reply.Data, out)
}

// Sync reads the accepted components of a property and stores their
// standing. The call carries no user.
func Sync(ctx context.Context, db database.Beginner, client *httpx.Client, p Property) error {
	started := time.Now()
	var list struct {
		Items []Component `json:"items"`
	}
	quiet := requestcontext.WithOrganization(requestcontext.WithActor(ctx, requestcontext.Actor{}), ids.Nil)
	if err := call(quiet, client, http.MethodGet, base+p.ID.String()+"/components", url.Values{"source": {string(p.Source)}}, "", nil, &list); err != nil {
		return err
	}
	return database.WithTx(ctx, db, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		seen := []ids.ID{}
		for _, c := range list.Items {
			if c.PropertyRef != p.ID || c.Source != string(p.Source) || c.ID.ValidateV7() != nil || c.Version < 1 {
				return errors.New("professional services answered for another property")
			}
			seen = append(seen, c.ID)
			if _, err := tx.Exec(ctx, `INSERT INTO property_operations.passport_components AS t(id,source_domain,property_id,component_version,kind,state,standing,visibility,entry,signed_at,valid_until,synced_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
 ON CONFLICT (id) DO UPDATE SET component_version=excluded.component_version,state=excluded.state,standing=excluded.standing,visibility=excluded.visibility,entry=excluded.entry,signed_at=excluded.signed_at,valid_until=excluded.valid_until,synced_at=excluded.synced_at
 WHERE t.source_domain=excluded.source_domain AND t.property_id=excluded.property_id AND t.component_version<=excluded.component_version`,
				c.ID, p.Source, p.ID, c.Version, c.Kind, c.State, c.Standing, c.Visibility, c, c.SignedAt, c.ValidUntil, started); err != nil {
				return err
			}
		}
		// A component that the source no longer names proves nothing.
		if _, err := tx.Exec(ctx, `UPDATE property_operations.passport_components SET state='WITHDRAWN',synced_at=$4 WHERE source_domain=$1 AND property_id=$2 AND state='ACCEPTED' AND NOT id=ANY($3) AND synced_at<$4`, p.Source, p.ID, seen, started); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO property_operations.passport_syncs AS s VALUES($1,$2,false,$3) ON CONFLICT (source_domain,property_id) DO UPDATE SET dirty=false,synced_at=excluded.synced_at`, p.Source, p.ID, started)
		return err
	})
}

// Offers are the components that wait for the holder.
func Offers(ctx context.Context, client *httpx.Client, h Holder) ([]Component, error) {
	var list struct {
		Items []Component `json:"items"`
	}
	err := call(h.as(ctx), client, http.MethodGet, base+h.ID.String()+"/offers", nil, "", nil, &list)
	return append([]Component{}, list.Items...), err
}

// Decision is what the holder decides about one component.
type Decision struct {
	Version    int64  `json:"version"`
	Action     string `json:"action"`
	Visibility string `json:"visibility,omitempty"`
	Reason     string `json:"reason"`
}

// Decide records the holder's decision at Professional Services and then
// refreshes the passport.
func Decide(ctx context.Context, db database.Beginner, client *httpx.Client, h Holder, component ids.ID, in Decision, key string) (Component, error) {
	var out struct {
		ID      ids.ID `json:"id"`
		Version int64  `json:"version"`
		State   string `json:"state"`
	}
	if !slices.Contains([]string{"ACCEPT", "REJECT", "REVOKE"}, in.Action) || len(strings.TrimSpace(in.Reason)) < 5 {
		return Component{}, apperrors.InvalidRequest("Choose ACCEPT, REJECT or REVOKE and give a reason.")
	}
	if err := call(h.as(ctx), client, http.MethodPost, base+h.ID.String()+"/components/"+component.String()+"/decide", nil, key, in, &out); err != nil {
		return Component{}, err
	}
	if err := Sync(ctx, db, client, h.Property); err != nil {
		return Component{}, err
	}
	return Component{ID: out.ID, Version: out.Version, State: out.State, Source: string(h.Source), PropertyRef: h.ID}, nil
}

// Report opens the signed report behind a component. audience is OWNER for
// the holder and BUYER for somebody the holder let in.
func Report(ctx context.Context, client *httpx.Client, h Holder, component ids.ID, audience, reader, purpose, key string) (json.RawMessage, error) {
	var out json.RawMessage
	err := call(h.as(ctx), client, http.MethodPost, base+h.ID.String()+"/components/"+component.String()+"/report", nil, key, map[string]string{"audience": audience, "reader": reader, "purpose": purpose}, &out)
	return out, err
}

// View is the passport for one audience.
type View struct {
	Source     string          `json:"source"`
	PropertyID ids.ID          `json:"property_id"`
	Audience   string          `json:"audience"`
	Sections   json.RawMessage `json:"sections"`
	Components []Component     `json:"components"`
	Clearance  *Clearance      `json:"legal_review"`
	SyncedAt   *time.Time      `json:"synced_at"`
	Notice     string          `json:"notice"`
}

const notice = "Verified marks a current signed professional record that the property's holder accepted. It is not a guarantee of title."

// Read composes the passport. PUBLIC sees that a kind of proof exists and
// its public summary, never who, when, which digest or which document.
func Read(ctx context.Context, q database.Querier, p Property, audience string, now time.Time) (View, error) {
	v := View{Source: string(p.Source), PropertyID: p.ID, Audience: audience, Components: []Component{}, Notice: notice}
	var known bool
	if err := q.QueryRow(ctx, `SELECT s,(s->>'known')::boolean FROM property_operations.passport_sections($1,$2,$3) s`, p.Source, p.ID, audience).Scan(&v.Sections, &known); err != nil {
		return v, err
	}
	if !known {
		return View{}, apperrors.NotFound("PASSPORT_NOT_FOUND", "No passport matched the request.")
	}
	list, err := components(ctx, q, p)
	if err != nil {
		return v, err
	}
	for _, c := range list {
		c.Verified = c.current(now)
		switch audience {
		case "PUBLIC":
			if c.Visibility != "PUBLIC" || !c.Verified {
				continue
			}
			c = Component{ID: c.ID, Kind: c.Kind, PublicSummary: c.PublicSummary, Visibility: c.Visibility, State: c.State, Standing: c.Standing, Disciplines: c.Disciplines, Verified: true}
		case "BUYER":
			if c.Visibility == "OWNER" || c.State != "ACCEPTED" {
				continue
			}
		}
		v.Components = append(v.Components, c)
	}
	if v.Clearance, err = LegalReview(ctx, q, p, now); err != nil {
		return v, err
	}
	err = q.QueryRow(ctx, `SELECT max(synced_at) FROM property_operations.passport_syncs WHERE source_domain=$1 AND property_id=$2`, p.Source, p.ID).Scan(&v.SyncedAt)
	return v, err
}

func components(ctx context.Context, q database.Querier, p Property) ([]Component, error) {
	rows, err := q.Query(ctx, `SELECT entry,component_version,state,standing FROM property_operations.passport_components WHERE source_domain=$1 AND property_id=$2 ORDER BY id DESC LIMIT 500`, p.Source, p.ID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Component, error) {
		var c Component
		var version int64
		var state, standing string
		err := r.Scan(&c, &version, &state, &standing)
		c.Version, c.State, c.Standing = version, state, standing
		return c, err
	})
}

// Requirement is one kind of proof a publication needs. Any of the report
// kinds satisfies it; MaxAgeDays limits how old the signature may be.
type Requirement struct {
	Code       string   `json:"code"`
	AnyOf      []string `json:"any_of"`
	MaxAgeDays int      `json:"max_age_days"`
}

// Policy says what publications of a category must prove. Rows are never
// changed: a new version replaces the last, and an empty list ends it.
type Policy struct {
	ID                ids.ID        `json:"id"`
	Source            string        `json:"source_domain"`
	Category          string        `json:"category"`
	Version           int           `json:"policy_version"`
	Requirements      []Requirement `json:"requirements"`
	EffectiveFrom     time.Time     `json:"effective_from"`
	AppliesToLiveFrom time.Time     `json:"applies_to_live_from"`
	Reason            string        `json:"reason"`
	DecidedBy         ids.ID        `json:"decided_by"`
	DecisionReference string        `json:"decision_reference"`
	CreatedAt         time.Time     `json:"created_at"`
}

const policyFields = `id,source_domain,category,policy_version,requirements,effective_from,applies_to_live_from,reason,decided_by,decision_reference,created_at`

// Kinds are the reports that can count as proof.
var Kinds = []string{"TITLE_REPORT", "SURVEY_REPORT", "VALUATION_REPORT", "INSPECTION_REPORT", "ASSESSMENT_REPORT", "PLANNING_REPORT", "STAGE_CERTIFICATE", "COST_CERTIFICATE", "HANDOVER_REPORT", "LEGAL_OPINION"}

var code = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,39}$`)

// SetPolicy stores the next version of a policy that Admin decided.
func SetPolicy(ctx context.Context, tx pgx.Tx, p Policy, now time.Time) (Policy, error) {
	invalid := func(m string) (Policy, error) { return Policy{}, apperrors.InvalidRequest(m) }
	if platform.Domain(p.Source) != platform.DomainIndividualOwner && platform.Domain(p.Source) != platform.DomainBusinessOperations || p.Category != "*" && !code.MatchString(p.Category) {
		return invalid("Name the source and the category of listings.")
	}
	if len(strings.TrimSpace(p.Reason)) < 10 || len(p.Reason) > 1000 || len(p.DecisionReference) < 3 || len(p.DecisionReference) > 200 || p.DecidedBy.ValidateV7() != nil {
		return invalid("A policy needs a reason, the decision reference and the administrator who decided.")
	}
	if p.EffectiveFrom.IsZero() {
		p.EffectiveFrom = now
	}
	if p.AppliesToLiveFrom.IsZero() {
		return invalid("Say from when the policy applies to listings that are already public.")
	}
	if p.EffectiveFrom.Before(now.Add(-time.Minute)) || p.AppliesToLiveFrom.Before(p.EffectiveFrom) {
		return invalid("A policy cannot start in the past or reach live listings before new ones.")
	}
	seen := map[string]bool{}
	for _, r := range p.Requirements {
		if !code.MatchString(r.Code) || seen[r.Code] || len(r.AnyOf) == 0 || r.MaxAgeDays < 0 || r.MaxAgeDays > 3650 || slices.ContainsFunc(r.AnyOf, func(k string) bool { return !slices.Contains(Kinds, k) }) {
			return invalid("Each requirement needs its own code, known report kinds and a sensible age.")
		}
		seen[r.Code] = true
	}
	if len(p.Requirements) > 20 {
		return invalid("A policy holds at most 20 requirements.")
	}
	if p.Requirements == nil {
		p.Requirements = []Requirement{}
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('passport-policy:'||$1||':'||$2,0))`, p.Source, p.Category); err != nil {
		return p, err
	}
	p.ID = ids.New()
	err := tx.QueryRow(ctx, `INSERT INTO property_operations.passport_policies(id,source_domain,category,policy_version,requirements,effective_from,applies_to_live_from,reason,decided_by,decision_reference)
 SELECT $1::uuid,$2::text,$3::text,coalesce(max(policy_version),0)+1,$4::jsonb,$5::timestamptz,$6::timestamptz,$7::text,$8::uuid,$9::text FROM property_operations.passport_policies WHERE source_domain=$2 AND category=$3 RETURNING policy_version,created_at`,
		p.ID, p.Source, p.Category, p.Requirements, p.EffectiveFrom, p.AppliesToLiveFrom, p.Reason, p.DecidedBy, p.DecisionReference).Scan(&p.Version, &p.CreatedAt)
	if database.IsUniqueViolation(err, "passport_policies_decision_reference_key") {
		return p, apperrors.Conflict("DECISION_ALREADY_APPLIED", "This decision was already applied.")
	}
	return p, err
}

// Policies lists every version, newest first.
func Policies(ctx context.Context, q database.Querier) ([]Policy, error) {
	rows, err := q.Query(ctx, `SELECT `+policyFields+` FROM property_operations.passport_policies ORDER BY created_at DESC,id DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Policy])
}

// Problem is one missing or unusable proof.
type Problem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Outcome is a gate decision. A nil Policy means that no policy applies.
type Outcome struct {
	Policy   *ids.ID
	Problems []Problem
}

var messages = map[string]string{
	"BLOCKING":  "A professional reported an unresolved problem: ",
	"MISSING":   "This listing needs an accepted professional report: ",
	"UNCHECKED": "The current standing could not be confirmed: ",

	"LEGAL_REVIEW": "The legal team has not cleared this property for publication, or the clearance ended.",
	"RISK_CASE":    "The platform is holding this property while it looks into a report.",
}

// Installed reports whether the canonical schema is there. An origin schema
// that is tested alone has none; the service does not start without it.
func Installed(ctx context.Context, q database.Querier) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT to_regclass('property_operations.passport_policies') IS NOT NULL`).Scan(&ok)
	return ok, err
}

// OnHold says whether the platform holds a property while it looks into a
// report. Nobody starts a new payment for it meanwhile.
func OnHold(ctx context.Context, q database.Querier, p Property) (held bool, err error) {
	if ok, err := Installed(ctx, q); err != nil || !ok {
		return false, err
	}
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM property_operations.risk_cases WHERE source_domain=$1 AND property_id=$2 AND held)`, p.Source, p.ID).Scan(&held)
	return held, err
}

// Check asks whether the property proves what the policy wants. live is
// true for a listing that is already public.
func Check(ctx context.Context, q database.Querier, p Property, category string, live bool, now time.Time) (Outcome, error) {
	var out Outcome
	if ok, err := Installed(ctx, q); err != nil || !ok {
		return out, err
	}
	var codes []string
	err := q.QueryRow(ctx, `SELECT policy_id,problems FROM property_operations.passport_gate($1,$2,$3,$4,$5)`, p.Source, p.ID, category, live, now).Scan(&out.Policy, &codes)
	if errors.Is(err, pgx.ErrNoRows) {
		return Outcome{}, nil
	}
	for _, c := range codes {
		kind, what, _ := strings.Cut(strings.TrimPrefix(c, "PROOF_"), ":")
		if c == "PROOF_MISSING:LEGAL_REVIEW" || c == "PROOF_BLOCKING:RISK_CASE" {
			out.Problems = append(out.Problems, Problem{c, messages[what]})
			continue
		}
		text := messages[kind]
		if text == "" {
			text = "The professional report can no longer be relied on: "
		}
		out.Problems = append(out.Problems, Problem{c, text + strings.ToLower(strings.ReplaceAll(what, "_", " ")) + "."})
	}
	return out, err
}

// Record keeps the decision that let a listing go public or took it down.
func (o Outcome) Record(ctx context.Context, tx pgx.Tx, p Property, listing ids.ID, category string) error {
	if o.Policy == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.passport_decisions(id,source_domain,property_id,listing_id,category,policy_id,eligible,problems,components)
 SELECT $1,$2,$3,$4,$5,$6,$7,$8,coalesce(jsonb_agg(jsonb_build_object('id',c.id,'version',c.component_version,'kind',c.kind,'standing',c.standing,'manifest_digest',c.entry->>'manifest_digest') ORDER BY c.id),'[]')
 FROM property_operations.passport_components c WHERE c.source_domain=$2 AND c.property_id=$3 AND c.state='ACCEPTED'`,
		ids.New(), p.Source, p.ID, listing, category, *o.Policy, len(o.Problems) == 0, append([]Problem{}, o.Problems...))
	return err
}

// Refresh brings the standing up to date before a publication that a policy
// covers. When that fails the publication fails: unknown is not proof.
func Refresh(ctx context.Context, db interface {
	database.Beginner
	database.Querier
}, client *httpx.Client, p Property, category string, now time.Time) error {
	out, err := Check(ctx, db, p, category, false, now)
	if err != nil || out.Policy == nil {
		return err
	}
	return Sync(ctx, db, client, p)
}

// Transferred ends the access that the former holder gave. The history of
// the property stays; the new holder's reading of older private reports is
// limited where those are kept.
func Transferred(ctx context.Context, tx pgx.Tx, p Property, now time.Time) error {
	if ok, err := Installed(ctx, tx); err != nil || !ok {
		return err
	}
	if err := endReviews(ctx, tx, p, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE property_operations.passport_grants SET ended_at=$3,end_reason='PROPERTY_TRANSFERRED' WHERE source_domain=$1 AND property_id=$2 AND ended_at IS NULL`, p.Source, p.ID, now)
	return err
}

// Grant is limited access for a prospective buyer, professional or manager.
type Grant struct {
	ID            ids.ID     `json:"id"`
	Source        string     `json:"source"`
	PropertyID    ids.ID     `json:"property_id"`
	HolderID      ids.ID     `json:"-"`
	HolderOrg     *ids.ID    `json:"-"`
	GranteeDomain string     `json:"grantee_domain"`
	GranteeID     ids.ID     `json:"grantee_id"`
	Purpose       string     `json:"purpose"`
	ExpiresAt     time.Time  `json:"expires_at"`
	EndedAt       *time.Time `json:"ended_at"`
	EndReason     string     `json:"end_reason"`
	CreatedAt     time.Time  `json:"created_at"`
}

const grantFields = `id,source_domain,property_id,holder_id,holder_org,grantee_domain,grantee_id,purpose,expires_at,ended_at,end_reason,created_at`

// ShareInput names who may look, why and until when.
type ShareInput struct {
	GranteeDomain string    `json:"grantee_domain"`
	GranteeID     ids.ID    `json:"grantee_id"`
	Purpose       string    `json:"purpose"`
	ExpiresAt     time.Time `json:"expires_at"`
}

// Share lets one person look at the passport for a limited time.
func Share(ctx context.Context, tx pgx.Tx, h Holder, in ShareInput, now time.Time) (Grant, error) {
	if !slices.Contains([]platform.Domain{platform.DomainMarketplace, platform.DomainProfessionalServices, platform.DomainPropertyManager}, platform.Domain(in.GranteeDomain)) || in.GranteeID.ValidateV7() != nil || len(strings.TrimSpace(in.Purpose)) < 5 || len(in.Purpose) > 300 {
		return Grant{}, apperrors.InvalidRequest("Name the person, their service and the purpose.")
	}
	if !in.ExpiresAt.After(now) || in.ExpiresAt.After(now.AddDate(0, 0, 90)) {
		return Grant{}, apperrors.InvalidRequest("Access ends within 90 days.")
	}
	var org *ids.ID
	if !h.Org.IsZero() {
		org = &h.Org
	}
	rows, err := tx.Query(ctx, `INSERT INTO property_operations.passport_grants(id,source_domain,property_id,holder_id,holder_org,grantee_domain,grantee_id,purpose,expires_at,created_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+grantFields, ids.New(), h.Source, h.ID, h.Actor, org, in.GranteeDomain, in.GranteeID, in.Purpose, in.ExpiresAt, now)
	if err != nil {
		return Grant{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Grant])
}

// Shares lists who was let in.
func Shares(ctx context.Context, q database.Querier, p Property) ([]Grant, error) {
	rows, err := q.Query(ctx, `SELECT `+grantFields+` FROM property_operations.passport_grants WHERE source_domain=$1 AND property_id=$2 ORDER BY id DESC LIMIT 200`, p.Source, p.ID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Grant])
	return append([]Grant{}, out...), err
}

// Unshare ends access at once.
func Unshare(ctx context.Context, tx pgx.Tx, p Property, id ids.ID, now time.Time) (Grant, error) {
	rows, err := tx.Query(ctx, `UPDATE property_operations.passport_grants SET ended_at=coalesce(ended_at,$4),end_reason=CASE WHEN ended_at IS NULL THEN 'REVOKED' ELSE end_reason END WHERE id=$1 AND source_domain=$2 AND property_id=$3 RETURNING `+grantFields, id, p.Source, p.ID, now)
	if err != nil {
		return Grant{}, err
	}
	g, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Grant])
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("PASSPORT_GRANT_NOT_FOUND", "No access grant matched the request.")
	}
	return g, err
}

// Open resolves a grant for the person who holds it and records the visit.
func Open(ctx context.Context, tx pgx.Tx, id ids.ID, domain platform.Domain, person ids.ID, component *ids.ID, now time.Time) (Grant, error) {
	rows, err := tx.Query(ctx, `SELECT `+grantFields+` FROM property_operations.passport_grants WHERE id=$1 AND grantee_domain=$2 AND grantee_id=$3 AND ended_at IS NULL AND expires_at>$4 FOR SHARE`, id, domain, person, now)
	if err != nil {
		return Grant{}, err
	}
	g, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Grant])
	if errors.Is(err, pgx.ErrNoRows) {
		return g, apperrors.NotFound("PASSPORT_GRANT_NOT_FOUND", "This access ended or was never given.")
	}
	if err == nil {
		_, err = tx.Exec(ctx, `INSERT INTO property_operations.passport_reads(id,grant_id,component_id) VALUES($1,$2,$3)`, ids.New(), g.ID, component)
	}
	return g, err
}

// Holder is the party who gave the grant.
func (g Grant) Holder() Holder {
	h := Holder{Property: Property{platform.Domain(g.Source), g.PropertyID}, Actor: g.HolderID}
	if g.HolderOrg != nil {
		h.Org = *g.HolderOrg
	}
	return h
}
