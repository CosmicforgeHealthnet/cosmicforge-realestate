// Package providers is PM-08 discovery (spec §11, §12; S11-03, S11-05,
// S12-04): a manager finds verified artisans and professionals for a live
// mandate (searched at artisan-service and professional-services-service,
// which own identity and credentials), gets explainable provider
// suggestions, and compares the source's quotes for a maintenance request.
// Nothing here commits work, spend or access: suggestions are advice, and
// quoting, approval and assignment remain typed source commands.
package providers

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/commands"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/pagination"
)

const tag = "07 Field Work & Maintenance"

// Doer is a signed client of a provider service.
type Doer interface {
	Do(ctx context.Context, req httpx.Request, out any) error
}

// Module is the discovery bounded context.
type Module struct {
	rt                      *domainkit.Runtime
	artisans, professionals Doer
	ranker                  Ranker
	stepUp                  func(context.Context) error
}

// New builds the module; a nil client fails that search closed. model may be
// nil (deterministic matching only).
func New(rt *domainkit.Runtime, artisans, professionals Doer, model Ranker) *Module {
	return &Module{rt: rt, artisans: artisans, professionals: professionals, ranker: model}
}

// WithStepUp uses the caller's current login for sensitive delegated decisions.
func (m *Module) WithStepUp(verify func(context.Context) error) *Module { m.stepUp = verify; return m }

// Routes declares the module's HTTP operations.
func (m *Module) Routes() []api.Route {
	a := func(method, path string, status int, req any, h http.HandlerFunc, summary string, q ...api.Param) api.Route {
		return api.Route{Method: method, Path: path, Audience: api.Actor, Tag: tag, Status: status, Req: req, Handler: h, Summary: summary, Query: q}
	}
	mandate := []api.Param{{Name: "mandate_source", Required: true}, {Name: "mandate_id", Required: true}}
	return []api.Route{
		a(http.MethodGet, "/vendors", 200, nil, m.supplyOffers(true), "Published product offers and vendor storefronts for the mandate.", append(mandate, api.Param{Name: "q"}, api.Param{Name: "region"}, api.Param{Name: "cursor"})...),
		a(http.MethodGet, "/supply-offers", 200, nil, m.supplyOffers(false), "Live goods, service or equipment offers available to this mandate.", append(mandate, api.Param{Name: "kind"}, api.Param{Name: "q"}, api.Param{Name: "region"}, api.Param{Name: "cursor"})...),
		a(http.MethodGet, "/artisans", 200, nil, m.searchArtisans, "Verified, listed, available artisans for a live mandate, searched at artisan-service (trade, region, skill, availability); no contact details.",
			append(mandate, api.Param{Name: "trade"}, api.Param{Name: "region"}, api.Param{Name: "skill"}, api.Param{Name: "availability"})...),
		a(http.MethodGet, "/professionals", 200, nil, m.searchProfessionals, "Up to 20 verified, listed professionals under a live mandate with professionals.appoint. Filter by profession, region or language at professional-services-service.",
			append(mandate, api.Param{Name: "profession"}, api.Param{Name: "region"}, api.Param{Name: "language"})...),
		a(http.MethodPost, "/provider-matches", 200, matchInput{}, m.match, "Explainable artisan suggestions for a job: deterministic scored factors (trade, region, skill, availability, completed work, rework, fee within budget) or a configured model with deterministic fallback; suggestions never commit work, spend or access."),
		a(http.MethodGet, "/maintenance-quotes", 200, nil, m.compareQuotes, "The source's quotes for a maintenance request (owner) or work order (Business) side by side: amount per currency, warranty, start and validity; cheapest, longest warranty and earliest start flagged per currency. Amounts are the source's; nothing is converted or combined.",
			append(mandate, api.Param{Name: "request_id", Required: true})...),
	}
}

// liveMandate resolves a live mandate the actor may work on.
func (m *Module) liveMandate(ctx context.Context, r *http.Request) (commands.Mandate, error) {
	q := r.URL.Query()
	id, err := ids.ParseV7(q.Get("mandate_id"))
	source := q.Get("mandate_source")
	if err != nil || source != "OWNER" && source != "BUSINESS" {
		return commands.Mandate{}, apperrors.InvalidRequest("mandate_source (OWNER or BUSINESS) and a canonical mandate_id are required.")
	}
	return m.mandate(ctx, source, id)
}

func (m *Module) mandate(ctx context.Context, source string, id ids.ID) (commands.Mandate, error) {
	md, err := commands.ResolveMandate(ctx, m.rt, m.rt.Pool, source, id, firms.CapMaintenance)
	if err == nil && !md.Live {
		err = apperrors.PermissionDenied(md.NotLiveReason)
	}
	// All provider directories and professional case actions, including
	// file completion and download, depend on the same fresh projection.
	if err == nil && m.rt.Now().Sub(md.SyncedAt) > commands.FreshFor {
		err = apperrors.Conflict("MANDATE_STALE", "Refresh mandate authority before working with providers.")
	}
	return md, err
}

func (m *Module) search(ctx context.Context, c Doer, path string, v url.Values) ([]map[string]any, error) {
	if c == nil {
		return nil, apperrors.Unavailable("The provider directory is not configured.")
	}
	var env struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: path, Query: v}, &env); err != nil {
		return nil, httpx.ToAppError(err)
	}
	if env.Data.Items == nil {
		env.Data.Items = []map[string]any{}
	}
	return env.Data.Items, nil
}

func filters(q url.Values, keys ...string) url.Values {
	v := url.Values{}
	for _, k := range keys {
		if s := q.Get(k); s != "" {
			v.Set(k, s)
		}
	}
	return v
}

// ArtisanEntry is the public directory projection. Contact details and
// credential documents must never pass through from an upstream response.
type ArtisanEntry struct {
	AccountID       ids.ID   `json:"account_id"`
	DisplayName     string   `json:"display_name"`
	Trades          []string `json:"trades"`
	Regions         []string `json:"regions"`
	Skills          []string `json:"skills"`
	Availability    string   `json:"availability"`
	CalloutFeeMinor *int64   `json:"callout_fee_minor"`
	FeeCurrency     *string  `json:"fee_currency"`
	Verified        bool     `json:"verified"`
	CompletedJobs   int64    `json:"completed_jobs"`
	ReworkJobs      int64    `json:"rework_jobs"`
}

var artisanRegion = regexp.MustCompile("^[A-Z]{2}(-[A-Z0-9]{1,3})?$")
var artisanCurrency = regexp.MustCompile("^[A-Z]{3}$")
var artisanSkill = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{1,39}$")

func (m *Module) directory(ctx context.Context, md commands.Mandate, v url.Values) ([]ArtisanEntry, error) {
	cap := "maintenance.request"
	if md.Source == "BUSINESS" {
		cap = "maintenance:write"
	}
	if !slices.Contains(md.Capabilities, cap) {
		return nil, apperrors.PermissionDenied("Maintenance authority is required for artisan discovery.")
	}
	if m.artisans == nil {
		return nil, apperrors.Unavailable("The artisan directory is not configured.")
	}
	var env struct {
		Data struct {
			Items []ArtisanEntry `json:"items"`
		} `json:"data"`
	}
	if err := m.artisans.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/artisans/search", Query: v}, &env); err != nil {
		return nil, httpx.ToAppError(err)
	}
	items := []ArtisanEntry{}
	// Limit results to the requested area or a provider covering the whole country.
	for _, a := range env.Data.Items {
		if !a.Verified || a.AccountID == ids.Nil || strings.TrimSpace(a.DisplayName) == "" || len(a.Trades) == 0 || len(a.Regions) == 0 || (a.Availability != "AVAILABLE" && a.Availability != "LIMITED") {
			continue
		}
		if trade := v.Get("trade"); trade != "" && !slices.Contains(a.Trades, trade) {
			continue
		}
		if area := v.Get("region"); area != "" && (!artisanRegion.MatchString(area) || !slices.Contains(a.Regions, area) && !slices.Contains(a.Regions, area[:2])) {
			continue
		}
		if s := v.Get("skill"); s != "" && !slices.Contains(a.Skills, s) {
			continue
		}
		if av := v.Get("availability"); av != "" && av != a.Availability {
			continue
		}
		if a.CompletedJobs < 0 || a.ReworkJobs < 0 || (a.CalloutFeeMinor == nil) != (a.FeeCurrency == nil) || a.CalloutFeeMinor != nil && (*a.CalloutFeeMinor < 0 || !artisanCurrency.MatchString(*a.FeeCurrency)) {
			continue
		}
		if a.Skills == nil {
			a.Skills = []string{}
		}
		items = append(items, a)
	}
	return items, nil
}

func (m *Module) searchArtisans(w http.ResponseWriter, r *http.Request) {
	md, err := m.liveMandate(r.Context(), r)
	var items []ArtisanEntry
	if err == nil {
		items, err = m.directory(r.Context(), md, filters(r.URL.Query(), "trade", "region", "skill", "availability"))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items, "mandate_id": md.ID, "source": "artisan-service"})
}

func (m *Module) searchProfessionals(w http.ResponseWriter, r *http.Request) {
	md, err := m.liveMandate(r.Context(), r)
	var items []map[string]any
	if err == nil {
		if !slices.Contains(md.Capabilities, appointCapability) {
			domainkit.Fail(w, r, apperrors.PermissionDenied("This mandate does not let you work with professionals."))
			return
		}
		items, err = m.search(r.Context(), m.professionals, "/internal/v1/professionals/search", filters(r.URL.Query(), "profession", "region", "language"))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items, "mandate_id": md.ID, "source": "professional-services-service"})
}

type matchInput struct {
	MandateSource string `json:"mandate_source" schema:"required,enum=OWNER|BUSINESS"`
	MandateID     ids.ID `json:"mandate_id" schema:"required"`
	Trade         string `json:"trade" schema:"required,max=40"`
	Region        string `json:"region" schema:"required,pattern=^[A-Z]{2}(-[A-Z0-9]{1,3})?$"`
	Skill         string `json:"skill,omitempty" schema:"max=40"`
	BudgetMinor   *int64 `json:"budget_minor,omitempty"`
	Currency      string `json:"currency,omitempty" schema:"pattern=^[A-Z]{3}$"`
	Emergency     bool   `json:"emergency,omitempty"`
}

func (m *Module) match(w http.ResponseWriter, r *http.Request) {
	var in matchInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil || in.Trade == "" || len(in.Trade) > 40 || !artisanRegion.MatchString(in.Region) || in.Skill != "" && !artisanSkill.MatchString(in.Skill) || in.Currency != "" && !artisanCurrency.MatchString(in.Currency) || in.BudgetMinor != nil && (*in.BudgetMinor <= 0 || in.Currency == "") {
		domainkit.Fail(w, r, apperrors.InvalidRequest("mandate_source, mandate_id, trade and region are required; a budget needs its currency."))
		return
	}
	ctx := r.Context()
	md, err := m.mandate(ctx, in.MandateSource, in.MandateID)
	var candidates []map[string]any
	if err == nil {
		// The directory includes country-wide providers when a region is
		// requested. Truncating NG-LA to NG excluded Lagos-only providers.
		var entries []ArtisanEntry
		entries, err = m.directory(ctx, md, url.Values{"trade": {in.Trade}, "region": {in.Region}, "limit": {"50"}})
		if err == nil {
			// Preserve the installed model adapter's JSON candidate format.
			var raw []byte
			if raw, err = json.Marshal(entries); err == nil {
				err = json.Unmarshal(raw, &candidates)
			}
		}
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	req := MatchRequest{Trade: in.Trade, Region: in.Region, Skill: in.Skill, BudgetMinor: in.BudgetMinor, Currency: in.Currency, Emergency: in.Emergency}
	method, fallback := "DETERMINISTIC", ""
	suggestions := Deterministic{}.Rank(req, candidates)
	if m.ranker != nil {
		if s, err := m.ranker.Rank(ctx, req, candidates); err == nil {
			suggestions, method = s, "MODEL"
		} else {
			fallback = "MODEL_UNAVAILABLE"
		}
	}
	out := map[string]any{"mandate_id": md.ID, "method": method, "rules_version": RulesVersion, "suggestions": suggestions, "candidates": len(candidates),
		"auto_commit": false, "generated_at": m.rt.Now().UTC(),
		"note": "Advice only: request quotes, approve and assign through the source's typed commands."}
	if fallback != "" {
		out["fallback_reason"] = fallback
	}
	domainkit.Data(w, http.StatusOK, out)
}

// RulesVersion names the deterministic scoring rules.
const RulesVersion = "provider-match-v1"

// MatchRequest is what a job needs.
type MatchRequest struct {
	Trade, Region, Skill, Currency string
	BudgetMinor                    *int64
	Emergency                      bool
}

// Factor is one scored reason.
type Factor struct {
	Name   string  `json:"name"`
	Points float64 `json:"points"`
	Detail string  `json:"detail"`
}

// Suggestion is one ranked candidate with its reasons.
type Suggestion struct {
	AccountID   string   `json:"account_id"`
	DisplayName string   `json:"display_name"`
	Score       float64  `json:"score"`
	Factors     []Factor `json:"factors"`
}

// Ranker ranks candidates; a model adapter implements it, and errors fall
// back to Deterministic.
type Ranker interface {
	Rank(ctx context.Context, req MatchRequest, candidates []map[string]any) ([]Suggestion, error)
}

// Deterministic is the explainable rule-based ranking (the fallback).
type Deterministic struct{}

func strs(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func num(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

// Rank scores each candidate holding the trade: region (exact 30, country
// 15), skill 15, availability (AVAILABLE 15, LIMITED 5; an emergency only
// counts AVAILABLE), completed work (up to 20, logarithmic), rework (-5 per
// rework job, at most -15) and call-out fee within budget in the same
// currency (10). Unknown values score zero and say so. Ties break on
// account id, so the order is reproducible.
func (Deterministic) Rank(req MatchRequest, candidates []map[string]any) []Suggestion {
	out := []Suggestion{}
	for _, c := range candidates {
		if !slices.Contains(strs(c["trades"]), req.Trade) {
			continue
		}
		s := Suggestion{AccountID: fmtString(c["account_id"]), DisplayName: fmtString(c["display_name"])}
		add := func(name string, points float64, detail string) {
			s.Factors = append(s.Factors, Factor{Name: name, Points: points, Detail: detail})
			s.Score += points
		}
		regions := strs(c["regions"])
		switch {
		case slices.Contains(regions, req.Region):
			add("region", 30, "serves "+req.Region)
		case slices.Contains(regions, req.Region[:2]):
			add("region", 15, "serves all of "+req.Region[:2])
		default:
			add("region", 0, "does not list "+req.Region)
		}
		if req.Skill != "" {
			if slices.Contains(strs(c["skills"]), req.Skill) {
				add("skill", 15, "lists "+req.Skill)
			} else {
				add("skill", 0, "does not list "+req.Skill)
			}
		}
		switch av := fmtString(c["availability"]); {
		case av == "AVAILABLE":
			add("availability", 15, "available")
		case av == "LIMITED" && !req.Emergency:
			add("availability", 5, "limited availability")
		default:
			add("availability", 0, "not available for this job")
		}
		if n, ok := num(c["completed_jobs"]); ok && n > 0 {
			add("completed_work", math.Min(20, math.Round(5*math.Log2(1+n)*10)/10), "completed jobs on the platform")
		} else {
			add("completed_work", 0, "no completed platform jobs yet")
		}
		if n, ok := num(c["rework_jobs"]); ok && n > 0 {
			add("rework", -math.Min(15, 5*n), "rework jobs on the platform")
		}
		if req.BudgetMinor != nil {
			fee, ok := num(c["callout_fee_minor"])
			switch {
			case !ok:
				add("fee", 0, "no published call-out fee")
			case fmtString(c["fee_currency"]) != req.Currency:
				add("fee", 0, "fee in another currency (not converted)")
			case int64(fee) <= *req.BudgetMinor:
				add("fee", 10, "call-out fee within budget")
			default:
				add("fee", 0, "call-out fee above budget")
			}
		}
		out = append(out, s)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].AccountID < out[j].AccountID
	})
	return out
}

func fmtString(v any) string {
	s, _ := v.(string)
	return s
}

// QuoteRow is one source quote in a comparison.
type QuoteRow struct {
	ID              string  `json:"id"`
	Provider        string  `json:"provider"`
	ProviderRef     *ids.ID `json:"provider_ref"`
	Source          string  `json:"source"`
	Scope           string  `json:"scope"`
	Status          string  `json:"status"`
	AmountMinor     *int64  `json:"amount_minor"`
	Currency        string  `json:"currency"`
	WarrantyDays    *int64  `json:"warranty_days"`
	EarliestStartAt *string `json:"earliest_start_at"`
	ValidUntil      *string `json:"valid_until"`
	Expired         bool    `json:"expired"`
	// Breakdown: the sources do not split labour and materials.
	Breakdown string   `json:"labour_material_breakdown"`
	Flags     []string `json:"flags"`
}

func (m *Module) compareQuotes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	md, err := m.liveMandate(ctx, r)
	request, rerr := ids.ParseV7(r.URL.Query().Get("request_id"))
	if err == nil && rerr != nil {
		err = apperrors.InvalidRequest("A canonical request_id is required.")
	}
	var rows []QuoteRow
	if err == nil {
		rows, err = m.sourceQuotes(ctx, md, request)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	flagQuotes(rows, m.rt.Now())
	domainkit.Data(w, http.StatusOK, map[string]any{"mandate_id": md.ID, "request_id": request, "quotes": rows, "read_at": m.rt.Now().UTC(), "source": strings.ToLower(md.Source)})
}

func (m *Module) sourceQuotes(ctx context.Context, md commands.Mandate, request ids.ID) ([]QuoteRow, error) {
	rows := []QuoteRow{}
	if md.Source == "OWNER" {
		var view struct {
			PropertyID ids.ID `json:"property_id"`
			Quotes     []struct {
				ID              string  `json:"id"`
				ProviderName    string  `json:"provider_display_name"`
				ProviderRef     *ids.ID `json:"provider_ref"`
				Source          string  `json:"source"`
				Scope           string  `json:"scope"`
				Status          string  `json:"status"`
				AmountMinor     *int64  `json:"amount_minor"`
				Currency        string  `json:"currency"`
				WarrantyDays    *int64  `json:"warranty_days"`
				EarliestStartAt *string `json:"earliest_start_at"`
				ValidUntil      *string `json:"valid_until"`
			} `json:"quotes"`
		}
		if err := m.rt.CallOwner(ctx, md.ManagerAccountID, http.MethodGet, "/managed/maintenance/"+request.String(), "", nil, &view); err != nil {
			return nil, err
		}
		if view.PropertyID != md.PropertyID {
			return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "Resource not found.")
		}
		for _, q := range view.Quotes {
			rows = append(rows, QuoteRow{ID: q.ID, Provider: q.ProviderName, ProviderRef: q.ProviderRef, Source: q.Source, Scope: q.Scope, Status: q.Status, AmountMinor: q.AmountMinor, Currency: q.Currency, WarrantyDays: q.WarrantyDays, EarliestStartAt: q.EarliestStartAt, ValidUntil: q.ValidUntil})
		}
		return rows, nil
	}
	if md.OrganisationID == nil {
		return nil, apperrors.Unavailable("The mandate has no source organisation.")
	}
	v := url.Values{"account_id": {md.ManagerAccountID.String()}, "kind": {"vendor-quotes"}, "work_order_id": {request.String()}}
	seen := map[string]bool{}
	for {
		var out struct {
			Page         pagination.Page `json:"page"`
			PropertyID   ids.ID          `json:"property_id"`
			DelegationID ids.ID          `json:"delegation_id"`
			Items        []struct {
				ID           string         `json:"id"`
				ParentID     *string        `json:"parent_id"`
				State        string         `json:"state"`
				Counterparty string         `json:"counterparty_reference"`
				AmountMinor  *int64         `json:"amount_minor"`
				Currency     *string        `json:"currency"`
				StartsAt     *string        `json:"starts_at"`
				EndsAt       *string        `json:"ends_at"`
				Attributes   map[string]any `json:"attributes"`
			} `json:"items"`
		}
		if err := m.rt.CallBusiness(ctx, *md.OrganisationID, http.MethodGet, "/manager-records/"+md.AssignmentID.String()+"?"+v.Encode(), "", nil, &out); err != nil {
			return nil, err
		}
		if out.PropertyID != md.PropertyID || out.DelegationID != md.AssignmentID {
			return nil, apperrors.Unavailable("Business did not confirm the requested delegation and property.")
		}
		for _, q := range out.Items {
			if q.ParentID == nil || *q.ParentID != request.String() {
				continue
			}
			row := QuoteRow{ID: q.ID, Source: "BUSINESS", Provider: q.Counterparty, Status: q.State, AmountMinor: q.AmountMinor, EarliestStartAt: q.StartsAt, ValidUntil: q.EndsAt}
			if q.Currency != nil {
				row.Currency = *q.Currency
			}
			if d, ok := q.Attributes["warranty_days"].(float64); ok {
				days := int64(d)
				row.WarrantyDays = &days
			}
			rows = append(rows, row)
		}
		if !out.Page.HasMore {
			return rows, nil
		}
		next := out.Page.NextCursor
		// Fail closed on partial results. A cheapest flag based on one page
		// would mislead the manager. Never retry a cyclic source cursor.
		if next == nil || *next == "" || len(*next) > 1024 || seen[*next] || len(out.Items) == 0 {
			return nil, apperrors.Unavailable("Business did not confirm the complete quote list.")
		}
		seen[*next] = true
		v.Set("cursor", *next)
	}
}

// flagQuotes marks, per currency and among unexpired quotes with an amount,
// the cheapest, the longest warranty and the earliest start.
func flagQuotes(rows []QuoteRow, now time.Time) {
	for i := range rows {
		rows[i].Breakdown = "NOT_PROVIDED_BY_SOURCE"
		rows[i].Flags = []string{}
		if rows[i].ValidUntil != nil {
			if t, err := time.Parse(time.RFC3339, *rows[i].ValidUntil); err != nil || !now.Before(t) {
				rows[i].Expired = true
			}
		}
	}
	best := func(flag string, better func(a, b QuoteRow) bool, has func(QuoteRow) bool) {
		winners := map[string][]int{}
		for i, q := range rows {
			if (q.Status != "SUBMITTED" && q.Status != "RECEIVED") || q.Currency == "" || q.Expired || q.AmountMinor == nil || !has(q) {
				continue
			}
			if js := winners[q.Currency]; len(js) == 0 || better(q, rows[js[0]]) {
				winners[q.Currency] = []int{i}
			} else if !better(rows[js[0]], q) {
				winners[q.Currency] = append(js, i)
			}
		}
		for _, group := range winners {
			for _, i := range group {
				rows[i].Flags = append(rows[i].Flags, flag)
			}
		}
	}
	best("CHEAPEST", func(a, b QuoteRow) bool { return *a.AmountMinor < *b.AmountMinor }, func(QuoteRow) bool { return true })
	best("LONGEST_WARRANTY", func(a, b QuoteRow) bool { return *a.WarrantyDays > *b.WarrantyDays }, func(q QuoteRow) bool { return q.WarrantyDays != nil && *q.WarrantyDays > 0 })
	start := func(q QuoteRow) (time.Time, bool) {
		if q.EarliestStartAt == nil {
			return time.Time{}, false
		}
		t, err := time.Parse(time.RFC3339, *q.EarliestStartAt)
		return t, err == nil
	}
	best("EARLIEST_START", func(a, b QuoteRow) bool { x, _ := start(a); y, _ := start(b); return x.Before(y) }, func(q QuoteRow) bool { _, ok := start(q); return ok })
}
