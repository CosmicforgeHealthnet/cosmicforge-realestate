package appointments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/pricing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ScopeItem is one property in a quoted scope, attested by the source after
// it checked the owner's authority over the property and units.
type ScopeItem struct {
	PropertyID       ids.ID   `json:"property_id" schema:"required"`
	PropertyCategory string   `json:"property_category" schema:"required,enum=RESIDENTIAL|COMMERCIAL|LAND|HOSPITALITY|MIXED"`
	RegionCode       string   `json:"region_code" schema:"required,pattern=^[A-Z]{2}(-[A-Z0-9]{1,3})?$"`
	UnitIDs          []ids.ID `json:"unit_ids" schema:"required,maxItems=1000"`
}

type quoteInput struct {
	ProfileID                  ids.ID      `json:"profile_id" schema:"required"`
	PriceBookID                ids.ID      `json:"price_book_id" schema:"required"`
	ExpectedPriceBookVersionID *ids.ID     `json:"expected_price_book_version_id,omitempty"`
	Scope                      []ScopeItem `json:"scope" schema:"required,maxItems=200"`
	Addons                     []string    `json:"addons,omitempty" schema:"maxItems=20"`
	BillingStart               string      `json:"billing_start" schema:"required,pattern=^\\d{4}-\\d{2}-\\d{2}$"`
	TermMonths                 int         `json:"term_months" schema:"required,min=1,max=120"`
}

// Quote is a locked quote.
type Quote struct {
	ID                 ids.ID         `json:"id"`
	Source             string         `json:"source"`
	SourcePartyID      ids.ID         `json:"source_party_id"`
	ProfileID          ids.ID         `json:"profile_id"`
	ManagerOwnerType   string         `json:"manager_owner_type"`
	ManagerOwnerID     ids.ID         `json:"manager_owner_id"`
	PackageID          ids.ID         `json:"package_id"`
	PackageVersionID   ids.ID         `json:"package_version_id"`
	PriceBookID        ids.ID         `json:"price_book_id"`
	PriceBookVersionID ids.ID         `json:"price_book_version_id"`
	Scope              []ScopeItem    `json:"scope"`
	ScopeDigest        string         `json:"scope_digest"`
	UnitCount          int            `json:"unit_count"`
	PropertyCount      int            `json:"property_count"`
	Addons             []string       `json:"addons"`
	Currency           string         `json:"currency"`
	Interval           string         `json:"interval"`
	Lines              []pricing.Line `json:"lines"`
	Formula            string         `json:"formula"`
	Estimated          bool           `json:"estimated"`
	GrossMinor         int64          `json:"gross_minor"`
	TaxMinor           int64          `json:"tax_minor"`
	TotalMinor         int64          `json:"total_minor"`
	BillingStart       string         `json:"billing_start"`
	TermMonths         int            `json:"term_months"`
	State              string         `json:"state"`
	ExpiresAt          time.Time      `json:"expires_at"`
	CreatedAt          time.Time      `json:"created_at"`
	capacityRule       ids.ID
}

const quoteCols = `id,source,source_party_id,profile_id,manager_owner_type,manager_owner_id,package_id,package_version_id,price_book_id,price_book_version_id,scope,scope_digest,
	unit_count,property_count,addons,currency,interval,lines,formula,estimated,gross_minor,tax_minor,total_minor,billing_start::text,term_months,
	CASE WHEN state='LOCKED' AND expires_at<=now() THEN 'EXPIRED' ELSE state END,expires_at,created_at,capacity_rule_id`

func scanQuote(row pgx.Row) (Quote, error) {
	var q Quote
	var scope, addons, lines []byte
	err := row.Scan(&q.ID, &q.Source, &q.SourcePartyID, &q.ProfileID, &q.ManagerOwnerType, &q.ManagerOwnerID, &q.PackageID, &q.PackageVersionID, &q.PriceBookID, &q.PriceBookVersionID,
		&scope, &q.ScopeDigest, &q.UnitCount, &q.PropertyCount, &addons, &q.Currency, &q.Interval, &lines, &q.Formula, &q.Estimated, &q.GrossMinor, &q.TaxMinor, &q.TotalMinor,
		&q.BillingStart, &q.TermMonths, &q.State, &q.ExpiresAt, &q.CreatedAt, &q.capacityRule)
	if errors.Is(err, pgx.ErrNoRows) {
		return q, apperrors.NotFound("QUOTE_NOT_FOUND", "Quote not found.")
	}
	_ = json.Unmarshal(scope, &q.Scope)
	_ = json.Unmarshal(addons, &q.Addons)
	_ = json.Unmarshal(lines, &q.Lines)
	return q, err
}

var regionRE = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)

type addonDef struct {
	Key  string       `json:"key"`
	Name string       `json:"name"`
	Rule pricing.Rule `json:"rule"`
}

func (m *Module) createQuote(w http.ResponseWriter, r *http.Request) {
	var in quoteInput
	m.rt.Command(w, r, "appointments.quote", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		pty, err := sourceParty(ctx)
		if err != nil {
			return domainkit.Change{}, err
		}
		q, _, err := m.price(ctx, tx, in, capacityCredit{})
		if err != nil {
			return domainkit.Change{}, err
		}
		q.Source, q.SourcePartyID = pty.Source, pty.ID
		if err = m.insertQuote(ctx, tx, &q, pty.Actor, nil); err != nil {
			return domainkit.Change{}, err
		}
		ev, err := m.rt.Event(ctx, "property_manager.quote.locked.v1", "fee_quote", q.ID, map[string]any{"quote_id": q.ID, "source": q.Source, "source_party_id": q.SourcePartyID,
			"profile_id": q.ProfileID, "price_book_version_id": q.PriceBookVersionID, "total_minor": q.TotalMinor, "currency": q.Currency, "expires_at": q.ExpiresAt})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Status: http.StatusCreated, Body: q, Events: []events.Envelope{ev},
			Audit: &audit.Event{Action: "quote.locked", TargetType: "fee_quote", TargetID: q.ID, Metadata: map[string]any{"total_minor": q.TotalMinor, "currency": q.Currency, "scope_digest": q.ScopeDigest}}}, nil
	})
}

// capacityCredit is capacity the caller already holds on a rule (an
// agreement's confirmed units, when an amendment re-prices its scope).
type capacityCredit struct {
	Rule  ids.ID
	Units int
}

// price computes a quote (not yet stored) on the manager's currently
// published price book for a scope the source attests to. It returns the
// package's service code as well.
func (m *Module) price(ctx context.Context, tx pgx.Tx, in quoteInput, credit capacityCredit) (Quote, string, error) {
	start, err := time.Parse("2006-01-02", in.BillingStart)
	if err != nil || in.TermMonths < 1 || in.TermMonths > 120 || len(in.Scope) == 0 || len(in.Scope) > 200 || start.Before(m.rt.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -1)) {
		return Quote{}, "", apperrors.InvalidRequest("scope (1-200 properties), a billing_start that is not in the past and term_months (1-120) are required.")
	}
	// The published profile, package version and price-book version, from a verified owner.
	var q Quote
	var ownerOK bool
	var ruleRaw, addonsRaw, taxRaw []byte
	var serviceCode, category, region string
	err = tx.QueryRow(ctx, `SELECT p.id,p.owner_type,p.owner_id,k.id,v.id,b.id,pv.id,b.currency,b.region_code,v.service_code,v.property_category,pv.rule,pv.addons,pv.tax,
			(p.owner_type='FIRM' AND EXISTS(SELECT 1 FROM manager_firms f WHERE f.id=p.owner_id AND f.state='ACTIVE')
			 OR p.owner_type='ACCOUNT' AND EXISTS(SELECT 1 FROM verification_refs vr WHERE vr.account_id=p.owner_id AND vr.verification_type='IDENTITY' AND vr.status='VERIFIED' AND (vr.expires_at IS NULL OR vr.expires_at>now())))
		FROM price_books b JOIN service_packages k ON k.id=b.package_id AND k.state='PUBLISHED' JOIN manager_profiles p ON p.id=k.profile_id AND p.state='PUBLISHED'
		JOIN package_versions v ON v.package_id=k.id AND v.state='PUBLISHED'
		JOIN price_book_versions pv ON pv.price_book_id=b.id AND pv.state='PUBLISHED' AND pv.effective_from<=now() AND (pv.effective_to IS NULL OR pv.effective_to>now())
		WHERE b.id=$1 AND b.state='PUBLISHED' AND p.id=$2`, in.PriceBookID, in.ProfileID).
		Scan(&q.ProfileID, &q.ManagerOwnerType, &q.ManagerOwnerID, &q.PackageID, &q.PackageVersionID, &q.PriceBookID, &q.PriceBookVersionID, &q.Currency, &region, &serviceCode, &category,
			&ruleRaw, &addonsRaw, &taxRaw, &ownerOK)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !ownerOK {
		return Quote{}, "", apperrors.NotFound("OFFER_NOT_AVAILABLE", "The manager does not currently publish this price book.")
	}
	if err != nil {
		return Quote{}, "", err
	}
	if in.ExpectedPriceBookVersionID != nil && *in.ExpectedPriceBookVersionID != q.PriceBookVersionID {
		return Quote{}, "", apperrors.Conflict("PRICE_CHANGED", "The manager published a new price version; review the current price ("+q.PriceBookVersionID.String()+") and quote again.")
	}
	// Scope: distinct properties and units, each in the price book's region and the package's category.
	seenProp, seenUnit := map[ids.ID]bool{}, map[ids.ID]bool{}
	maxPerProperty := 0
	for i := range in.Scope {
		it := &in.Scope[i]
		switch {
		case it.PropertyID.ValidateV7() != nil || seenProp[it.PropertyID]:
			return Quote{}, "", apperrors.InvalidRequest("scope properties must be distinct canonical ids.")
		case !regionRE.MatchString(it.RegionCode) || it.RegionCode != region:
			return Quote{}, "", apperrors.Unprocessable("SCOPE_OUTSIDE_PRICE_BOOK", "Property "+it.PropertyID.String()+" is outside the price book's region "+region+".")
		case category != "MIXED" && it.PropertyCategory != category:
			return Quote{}, "", apperrors.Unprocessable("SCOPE_OUTSIDE_PACKAGE", "Property "+it.PropertyID.String()+" is not a "+category+" property.")
		case len(it.UnitIDs) == 0:
			return Quote{}, "", apperrors.InvalidRequest("Each scoped property needs its canonical unit ids.")
		}
		seenProp[it.PropertyID] = true
		for _, u := range it.UnitIDs {
			if u.ValidateV7() != nil || seenUnit[u] {
				return Quote{}, "", apperrors.InvalidRequest("Each unit is counted once: duplicate or invalid unit id " + u.String() + ".")
			}
			seenUnit[u] = true
		}
		sort.Slice(it.UnitIDs, func(a, b int) bool { return it.UnitIDs[a].String() < it.UnitIDs[b].String() })
		maxPerProperty = max(maxPerProperty, len(it.UnitIDs))
	}
	sort.Slice(in.Scope, func(a, b int) bool { return in.Scope[a].PropertyID.String() < in.Scope[b].PropertyID.String() })
	q.Scope, q.UnitCount, q.PropertyCount = in.Scope, len(seenUnit), len(seenProp)
	q.ScopeDigest, _ = digestOf(q.Scope)
	// Capacity must exist for the service, category and region (held at appointment).
	var free int
	err = tx.QueryRow(ctx, `SELECT c.id, c.max_units - (SELECT coalesce(sum(x.units),0) FROM capacity_reservations x WHERE x.rule_id=c.id AND (x.state='CONFIRMED' OR x.state='HELD' AND x.expires_at>now()))
		FROM capacity_rules c WHERE c.owner_type=$1 AND c.owner_id=$2 AND c.active AND c.service_code=$3 AND c.property_category=$4 AND c.region_code=$5`,
		q.ManagerOwnerType, q.ManagerOwnerID, serviceCode, category, region).Scan(&q.capacityRule, &free)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && free+credit.units(q.capacityRule) < q.UnitCount {
		return Quote{}, "", apperrors.Conflict("CAPACITY_EXHAUSTED", "The manager has no remaining capacity for this scope.")
	}
	if err != nil {
		return Quote{}, "", err
	}
	// Price: the exact published rule, chosen add-ons and tax.
	var rule pricing.Rule
	var addons []addonDef
	var tax *pricing.Tax
	_ = json.Unmarshal(ruleRaw, &rule)
	_ = json.Unmarshal(addonsRaw, &addons)
	if len(taxRaw) > 0 && string(taxRaw) != "null" {
		tax = &pricing.Tax{}
		_ = json.Unmarshal(taxRaw, tax)
	}
	res, err := pricing.Price(rule, pricing.Input{Units: q.UnitCount, Properties: q.PropertyCount, UnitsPerProperty: maxPerProperty, Instances: 1})
	if errors.Is(err, pricing.ErrUncovered) {
		return Quote{}, "", apperrors.Unprocessable("QUANTITY_NOT_COVERED", "The published price does not cover this scope; it is never extrapolated.")
	}
	if err != nil {
		return Quote{}, "", err
	}
	q.Lines, q.Formula, q.Estimated, q.Interval, q.GrossMinor = res.Lines, res.Formula, res.Estimated, res.Interval, res.GrossMinor
	q.Addons = []string{}
	for _, key := range in.Addons {
		var def *addonDef
		for i := range addons {
			if addons[i].Key == key {
				def = &addons[i]
			}
		}
		if def == nil {
			return Quote{}, "", apperrors.InvalidRequest("Unknown add-on " + key + ".")
		}
		ar, err := pricing.Price(def.Rule, pricing.Input{Units: q.UnitCount, Properties: q.PropertyCount, UnitsPerProperty: maxPerProperty, Instances: 1})
		if err != nil {
			return Quote{}, "", apperrors.Unprocessable("QUANTITY_NOT_COVERED", "Add-on "+key+" does not cover this scope.")
		}
		for _, l := range ar.Lines {
			l.Kind, l.Description = "ADDON", def.Name+" ("+l.Description+")"
			q.Lines = append(q.Lines, l)
			q.GrossMinor += l.AmountMinor
		}
		q.Addons = append(q.Addons, key)
	}
	q.TotalMinor = q.GrossMinor
	if tax != nil {
		l, err := pricing.TaxLine(*tax, q.GrossMinor)
		if err != nil {
			return Quote{}, "", err
		}
		q.Lines = append(q.Lines, l)
		q.TaxMinor = l.AmountMinor
		if !tax.Inclusive {
			q.TotalMinor += l.AmountMinor
		}
	}
	q.State, q.BillingStart, q.TermMonths = "LOCKED", in.BillingStart, in.TermMonths
	return q, serviceCode, nil
}

func (c capacityCredit) units(rule ids.ID) int {
	if !c.Rule.IsZero() && c.Rule == rule {
		return c.Units
	}
	return 0
}

// insertQuote stores a priced quote (source and party set by the caller);
// amends names the agreement an amendment quote re-prices.
func (m *Module) insertQuote(ctx context.Context, tx pgx.Tx, q *Quote, actor ids.ID, amends *ids.ID) error {
	start, _ := time.Parse("2006-01-02", q.BillingStart)
	q.ID, q.ExpiresAt = ids.New(), m.rt.Now().Add(quoteTTL)
	scope, _ := json.Marshal(q.Scope)
	addonsJSON, _ := json.Marshal(q.Addons)
	lines, _ := json.Marshal(q.Lines)
	return tx.QueryRow(ctx, `INSERT INTO fee_quotes(id,source,source_party_id,requested_by,profile_id,manager_owner_type,manager_owner_id,package_id,package_version_id,price_book_id,price_book_version_id,capacity_rule_id,
			scope,scope_digest,unit_count,property_count,addons,currency,interval,lines,formula,estimated,gross_minor,tax_minor,total_minor,billing_start,term_months,expires_at,amends_agreement_id)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27,$28,$29) RETURNING created_at`,
		q.ID, q.Source, q.SourcePartyID, actor, q.ProfileID, q.ManagerOwnerType, q.ManagerOwnerID, q.PackageID, q.PackageVersionID, q.PriceBookID, q.PriceBookVersionID, q.capacityRule,
		scope, q.ScopeDigest, q.UnitCount, q.PropertyCount, addonsJSON, q.Currency, q.Interval, lines, q.Formula, q.Estimated, q.GrossMinor, q.TaxMinor, q.TotalMinor, start, q.TermMonths, q.ExpiresAt, amends).
		Scan(&q.CreatedAt)
}

func (m *Module) getQuoteSource(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "quote_id")
	var pty party
	if err == nil {
		pty, err = sourceParty(r.Context())
	}
	var q Quote
	if err == nil {
		q, err = scanQuote(m.rt.Pool.QueryRow(r.Context(), `SELECT `+quoteCols+` FROM fee_quotes WHERE id=$1 AND source=$2 AND source_party_id=$3`, id, pty.Source, pty.ID))
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, q)
}

func (m *Module) quoteForManager(r *http.Request) (Quote, error) {
	id, err := param(r, "quote_id")
	if err != nil {
		return Quote{}, err
	}
	q, err := scanQuote(m.rt.Pool.QueryRow(r.Context(), `SELECT `+quoteCols+` FROM fee_quotes WHERE id=$1`, id))
	if err != nil {
		return q, err
	}
	if err = m.managerRights(r.Context(), m.rt.Pool, q.ManagerOwnerType, q.ManagerOwnerID, false); err != nil {
		return q, apperrors.NotFound("QUOTE_NOT_FOUND", "Quote not found.")
	}
	// Managers see a quote once it is addressed to them by an appointment.
	var requested bool
	if err = m.rt.Pool.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM appointment_requests WHERE quote_id=$1)`, id).Scan(&requested); err != nil || !requested {
		return q, apperrors.NotFound("QUOTE_NOT_FOUND", "Quote not found.")
	}
	return q, nil
}

func (m *Module) getQuoteManager(w http.ResponseWriter, r *http.Request) {
	q, err := m.quoteForManager(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, q)
}

func (m *Module) getBreakdownManager(w http.ResponseWriter, r *http.Request) {
	q, err := m.quoteForManager(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"quote_id": q.ID, "currency": q.Currency, "interval": q.Interval, "lines": q.Lines, "formula": q.Formula,
		"estimated": q.Estimated, "gross_minor": q.GrossMinor, "tax_minor": q.TaxMinor, "total_minor": q.TotalMinor, "unit_count": q.UnitCount, "property_count": q.PropertyCount})
}
