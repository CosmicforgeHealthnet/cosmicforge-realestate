package catalogue

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	return httpx.DecodeJSON(w, r, v, 64<<10)
}

// Entry is the public-safe directory view of a published profile. It never
// carries account ids, emails, phone numbers, addresses or identity documents.
type Entry struct {
	ProfileID         ids.ID           `json:"profile_id"`
	ProfileVersionID  ids.ID           `json:"profile_version_id"`
	OwnerType         string           `json:"owner_type"`
	DisplayName       string           `json:"display_name"`
	Bio               string           `json:"bio"`
	LogoMediaID       *ids.ID          `json:"logo_media_id"`
	YearsExperience   int              `json:"years_experience"`
	Languages         []string         `json:"languages"`
	Specialisations   []string         `json:"specialisations"`
	RegionCodes       []string         `json:"region_codes"`
	EmergencyCoverage bool             `json:"emergency_coverage"`
	EmergencyHours    string           `json:"emergency_hours"`
	Badges            []Badge          `json:"badges"`
	Offers            []Offer          `json:"offers"`
	Rating            *json.RawMessage `json:"rating"`
	PublishedAt       time.Time        `json:"published_at"`
}

// Offer summarises one published price book.
type Offer struct {
	PackageID         ids.ID `json:"package_id"`
	PriceBookID       ids.ID `json:"price_book_id"`
	ServiceCode       string `json:"service_code"`
	PropertyCategory  string `json:"property_category"`
	RegionCode        string `json:"region_code"`
	Currency          string `json:"currency"`
	Model             string `json:"model"`
	Interval          string `json:"interval"`
	FromPriceMinor    *int64 `json:"from_price_minor"`
	CapacityAvailable bool   `json:"capacity_available"`
}

type snapshot struct {
	DisplayName       string   `json:"display_name"`
	Bio               string   `json:"bio"`
	LogoMediaID       *ids.ID  `json:"logo_media_id"`
	YearsExperience   int      `json:"years_experience"`
	Languages         []string `json:"languages"`
	Specialisations   []string `json:"specialisations"`
	EmergencyCoverage bool     `json:"emergency_coverage"`
	EmergencyHours    string   `json:"emergency_hours"`
	RegionCodes       []string `json:"region_codes"`
	OwnerType         string   `json:"owner_type"`
}

// offersSQL lists live offers of profile $1 with remaining capacity.
const offersSQL = `SELECT k.id,b.id,v.service_code,v.property_category,b.region_code,b.currency,pv.rule->>'model',pv.rule->>'interval',pv.from_price_minor,
	coalesce((SELECT c.max_units - (SELECT coalesce(sum(x.units),0) FROM capacity_reservations x WHERE x.rule_id=c.id AND (x.state='CONFIRMED' OR x.state='HELD' AND x.expires_at>now()))
	  FROM capacity_rules c WHERE c.owner_type=p.owner_type AND c.owner_id=p.owner_id AND c.active AND c.service_code=v.service_code AND c.property_category=v.property_category AND c.region_code=b.region_code),0) > 0
	FROM manager_profiles p JOIN service_packages k ON k.profile_id=p.id AND k.state='PUBLISHED'
	JOIN package_versions v ON v.package_id=k.id AND v.state='PUBLISHED'
	JOIN price_books b ON b.package_id=k.id AND b.state='PUBLISHED'
	JOIN price_book_versions pv ON pv.price_book_id=b.id AND pv.state='PUBLISHED' AND pv.effective_from<=now() AND (pv.effective_to IS NULL OR pv.effective_to>now())
	WHERE p.id=$1 ORDER BY v.service_code,b.region_code,b.currency`

func (m *Module) loadEntry(r *http.Request, profile ids.ID) (Entry, error) {
	var e Entry
	var raw []byte
	var ownerID ids.ID
	err := m.rt.Pool.QueryRow(r.Context(), `SELECT p.id,pv.id,p.owner_id,pv.snapshot,pv.published_at FROM manager_profiles p JOIN profile_versions pv ON pv.id=p.published_version_id
		WHERE p.id=$1 AND p.state='PUBLISHED' AND `+verifiedOwnerSQL, profile).Scan(&e.ProfileID, &e.ProfileVersionID, &ownerID, &raw, &e.PublishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, apperrors.NotFound("MANAGER_NOT_FOUND", "Manager not found.")
	}
	if err != nil {
		return e, err
	}
	var s snapshot
	_ = json.Unmarshal(raw, &s)
	e.OwnerType, e.DisplayName, e.Bio, e.LogoMediaID, e.YearsExperience = s.OwnerType, s.DisplayName, s.Bio, s.LogoMediaID, s.YearsExperience
	e.Languages, e.Specialisations, e.RegionCodes, e.EmergencyCoverage, e.EmergencyHours = s.Languages, s.Specialisations, s.RegionCodes, s.EmergencyCoverage, s.EmergencyHours
	// Badges are read live: an expired credential disappears immediately.
	if e.Badges, err = badges(r.Context(), m.rt.Pool, e.OwnerType, ownerID); err != nil {
		return e, err
	}
	rows, err := m.rt.Pool.Query(r.Context(), offersSQL, profile)
	if err != nil {
		return e, err
	}
	defer rows.Close()
	e.Offers = []Offer{}
	for rows.Next() {
		var o Offer
		if err = rows.Scan(&o.PackageID, &o.PriceBookID, &o.ServiceCode, &o.PropertyCategory, &o.RegionCode, &o.Currency, &o.Model, &o.Interval, &o.FromPriceMinor, &o.CapacityAvailable); err != nil {
			return e, err
		}
		e.Offers = append(e.Offers, o)
	}
	return e, rows.Err()
}

type cursor struct {
	At time.Time `json:"t"`
	ID ids.ID    `json:"i"`
}

func (m *Module) directory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 20
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 && v <= 50 {
		limit = v
	}
	where := []string{`p.state='PUBLISHED'`, verifiedOwnerSQL}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	offer := []string{}
	if v := q.Get("region_code"); v != "" {
		if !regionRE.MatchString(v) {
			domainkit.Fail(w, r, apperrors.InvalidRequest("region_code must look like NG-LA."))
			return
		}
		offer = append(offer, `b.region_code=`+arg(v))
	}
	if v := q.Get("service_code"); v != "" {
		offer = append(offer, `v.service_code=`+arg(v))
	}
	if v := q.Get("property_category"); v != "" {
		offer = append(offer, `v.property_category=`+arg(v))
	}
	if v := q.Get("currency"); v != "" {
		offer = append(offer, `b.currency=`+arg(strings.ToUpper(v)))
	}
	if v := q.Get("max_from_price_minor"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			domainkit.Fail(w, r, apperrors.InvalidRequest("max_from_price_minor must be a non-negative integer."))
			return
		}
		offer = append(offer, `pv.from_price_minor<=`+arg(n))
	}
	if q.Get("capacity_available") == "true" {
		offer = append(offer, `EXISTS(SELECT 1 FROM capacity_rules c WHERE c.owner_type=p.owner_type AND c.owner_id=p.owner_id AND c.active AND c.service_code=v.service_code AND c.property_category=v.property_category AND c.region_code=b.region_code
			AND c.max_units > (SELECT coalesce(sum(x.units),0) FROM capacity_reservations x WHERE x.rule_id=c.id AND (x.state='CONFIRMED' OR x.state='HELD' AND x.expires_at>now())))`)
	}
	// Every listed manager has at least one live offer matching the filters.
	where = append(where, `EXISTS(SELECT 1 FROM service_packages k JOIN package_versions v ON v.package_id=k.id AND v.state='PUBLISHED'
		JOIN price_books b ON b.package_id=k.id AND b.state='PUBLISHED' JOIN price_book_versions pv ON pv.price_book_id=b.id AND pv.state='PUBLISHED'
		WHERE k.profile_id=p.id AND k.state='PUBLISHED' `+andAll(offer)+`)`)
	if v := q.Get("language"); v != "" {
		where = append(where, `pv0.snapshot->'languages' ? `+arg(strings.ToLower(v)))
	}
	if q.Get("emergency") == "true" {
		where = append(where, `(pv0.snapshot->>'emergency_coverage')::boolean`)
	}
	if v := q.Get("cursor"); v != "" {
		var c cursor
		raw, err := base64.RawURLEncoding.DecodeString(v)
		if err != nil || json.Unmarshal(raw, &c) != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("cursor is invalid."))
			return
		}
		where = append(where, `(p.published_at,p.id) < (`+arg(c.At)+`,`+arg(c.ID)+`)`)
	}
	sql := `SELECT p.id,p.published_at FROM manager_profiles p JOIN profile_versions pv0 ON pv0.id=p.published_version_id WHERE ` + strings.Join(where, " AND ") +
		` ORDER BY p.published_at DESC, p.id DESC LIMIT ` + strconv.Itoa(limit+1)
	rows, err := m.rt.Pool.Query(r.Context(), sql, args...)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type hit struct {
		id ids.ID
		at time.Time
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err = rows.Scan(&h.id, &h.at); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		hits = append(hits, h)
	}
	rows.Close()
	page := map[string]any{}
	if len(hits) > limit {
		last := hits[limit-1]
		raw, _ := json.Marshal(cursor{At: last.at, ID: last.id})
		page["next_cursor"] = base64.RawURLEncoding.EncodeToString(raw)
		hits = hits[:limit]
	}
	items := []Entry{}
	for _, h := range hits {
		e, err := m.loadEntry(r, h.id)
		if err != nil {
			continue // unpublished or lost verification between the two reads
		}
		items = append(items, e)
	}
	page["items"] = items
	domainkit.Data(w, http.StatusOK, page)
}

func andAll(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return " AND " + strings.Join(conds, " AND ")
}

func (m *Module) directoryEntry(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "profile_id")
	var e Entry
	if err == nil {
		e, err = m.loadEntry(r, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, e)
}

// PublicPackage is a published package with its exact published prices.
type PublicPackage struct {
	PackageID        ids.ID        `json:"package_id"`
	PackageVersionID ids.ID        `json:"package_version_id"`
	Name             string        `json:"name"`
	Description      string        `json:"description"`
	ServiceCode      string        `json:"service_code"`
	PropertyCategory string        `json:"property_category"`
	Inclusions       []string      `json:"inclusions"`
	Exclusions       []string      `json:"exclusions"`
	Terms            string        `json:"terms"`
	PriceBooks       []PublicPrice `json:"price_books"`
}

// PublicPrice is a published price-book version.
type PublicPrice struct {
	PriceBookID        ids.ID       `json:"price_book_id"`
	PriceBookVersionID ids.ID       `json:"price_book_version_id"`
	RegionCode         string       `json:"region_code"`
	Currency           string       `json:"currency"`
	Version            PriceVersion `json:"version"`
}

func (m *Module) directoryPackages(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "profile_id")
	if err == nil {
		_, err = m.loadEntry(r, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	rows, err := m.rt.Pool.Query(r.Context(), `SELECT k.id,v.id,v.name,v.description,v.service_code,v.property_category,v.inclusions,v.exclusions,v.terms
		FROM service_packages k JOIN package_versions v ON v.package_id=k.id AND v.state='PUBLISHED' WHERE k.profile_id=$1 AND k.state='PUBLISHED' ORDER BY v.service_code,v.name`, id)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var pkgs []PublicPackage
	for rows.Next() {
		var p PublicPackage
		if err = rows.Scan(&p.PackageID, &p.PackageVersionID, &p.Name, &p.Description, &p.ServiceCode, &p.PropertyCategory, &p.Inclusions, &p.Exclusions, &p.Terms); err != nil {
			rows.Close()
			domainkit.Fail(w, r, err)
			return
		}
		pkgs = append(pkgs, p)
	}
	rows.Close()
	out := []PublicPackage{}
	for _, p := range pkgs {
		prows, err := m.rt.Pool.Query(r.Context(), `SELECT b.id,b.region_code,b.currency,`+prefixed("pv", pbvCols)+` FROM price_books b JOIN price_book_versions pv ON pv.price_book_id=b.id AND pv.state='PUBLISHED'
			WHERE b.package_id=$1 AND b.state='PUBLISHED' AND pv.effective_from<=now() AND (pv.effective_to IS NULL OR pv.effective_to>now()) ORDER BY b.region_code,b.currency`, p.PackageID)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		p.PriceBooks = []PublicPrice{}
		for prows.Next() {
			var pp PublicPrice
			var rule, addons, tax []byte
			v := &pp.Version
			if err = prows.Scan(&pp.PriceBookID, &pp.RegionCode, &pp.Currency, &v.ID, &v.Number, &rule, &addons, &tax, &v.FromPriceMinor, &v.EffectiveFrom, &v.EffectiveTo, &v.State, &v.PublishedAt); err != nil {
				prows.Close()
				domainkit.Fail(w, r, err)
				return
			}
			_ = json.Unmarshal(rule, &v.Rule)
			_ = json.Unmarshal(addons, &v.Addons)
			if len(tax) > 0 && string(tax) != "null" {
				_ = json.Unmarshal(tax, &v.Tax)
			}
			pp.PriceBookVersionID = v.ID
			p.PriceBooks = append(p.PriceBooks, pp)
		}
		prows.Close()
		if len(p.PriceBooks) > 0 {
			out = append(out, p)
		}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": out})
}

func (m *Module) directoryAvailability(w http.ResponseWriter, r *http.Request) {
	id, err := param(r, "profile_id")
	if err == nil {
		_, err = m.loadEntry(r, id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	type avail struct {
		ServiceCode      string `json:"service_code"`
		PropertyCategory string `json:"property_category"`
		RegionCode       string `json:"region_code"`
		UnitsAvailable   int    `json:"units_available"`
	}
	list(w, r, m, `SELECT c.service_code,c.property_category,c.region_code,
		greatest(c.max_units - (SELECT coalesce(sum(x.units),0) FROM capacity_reservations x WHERE x.rule_id=c.id AND (x.state='CONFIRMED' OR x.state='HELD' AND x.expires_at>now())),0)
		FROM capacity_rules c JOIN manager_profiles p ON p.owner_type=c.owner_type AND p.owner_id=c.owner_id WHERE p.id=$1 AND c.active ORDER BY 1,2,3`,
		func(rows pgx.Rows) (avail, error) {
			var a avail
			return a, rows.Scan(&a.ServiceCode, &a.PropertyCategory, &a.RegionCode, &a.UnitsAvailable)
		}, id)
}
