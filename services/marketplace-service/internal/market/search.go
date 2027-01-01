package market

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Card is a place in a list.
type Card struct {
	ID              ids.ID     `json:"id" db:"id"`
	Source          string     `json:"source" db:"source"`
	Journey         string     `json:"journey" db:"journey"`
	Deal            string     `json:"deal" db:"deal"`
	Category        string     `json:"category" db:"category"`
	PropertyType    string     `json:"property_type" db:"property_type"`
	Title           string     `json:"title" db:"title"`
	Summary         string     `json:"summary" db:"summary"`
	City            string     `json:"city" db:"city"`
	Region          string     `json:"state_region" db:"state_region"`
	Country         string     `json:"country_code" db:"country_code"`
	Area            string     `json:"area_label" db:"area_label"`
	Latitude        *float64   `json:"latitude" db:"latitude"`
	Longitude       *float64   `json:"longitude" db:"longitude"`
	Bedrooms        *int       `json:"bedrooms" db:"bedrooms"`
	Bathrooms       *int       `json:"bathrooms" db:"bathrooms"`
	FloorArea       *float64   `json:"floor_area_sqm" db:"floor_area_sqm"`
	LandArea        *float64   `json:"land_area_sqm" db:"land_area_sqm"`
	Currency        string     `json:"currency" db:"currency"`
	PriceMinor      *int64     `json:"price_minor" db:"price_minor"`
	Period          string     `json:"price_period" db:"price_period"`
	MonthlyMinor    *int64     `json:"monthly_equivalent_minor" db:"monthly_minor"`
	UpfrontMinor    *int64     `json:"due_before_start_minor" db:"upfront_minor"`
	PerSqmMinor     *int64     `json:"price_per_sqm_minor" db:"price_sqm_minor"`
	ChargesUnknown  bool       `json:"charges_unknown" db:"charges_unknown"`
	Features        []string   `json:"features" db:"features"`
	Organisation    string     `json:"offered_by" db:"organisation_name"`
	Verified        bool       `json:"authority_verified" db:"verified"`
	VerifiedUntil   *time.Time `json:"verified_until" db:"verified_until"`
	Availability    string     `json:"availability" db:"availability"`
	AvailableFrom   *string    `json:"available_from" db:"available_from"`
	ConfirmedAt     *time.Time `json:"confirmed_at" db:"confirmed_at"`
	Cover           *ids.ID    `json:"cover_media_id" db:"cover_media_id"`
	RatingAverage   *float64   `json:"rating_average" db:"rating_average"`
	RatingCount     int        `json:"rating_count" db:"rating_count"`
	PublishedAt     *time.Time `json:"published_at" db:"published_at"`
	DistanceKM      *float64   `json:"distance_km,omitempty" db:"distance_km"`
	StayTotalMinor  *int64     `json:"stay_total_minor,omitempty" db:"stay_total_minor"`
	Reasons         []string   `json:"why_shown,omitempty" db:"-"`
	AvailableToSign bool       `json:"live" db:"live"`
}

const cardFields = `p.id,p.source,p.journey,p.deal,p.category,p.property_type,p.title,left(p.description,280) AS summary,p.city,p.state_region,p.country_code,p.area_label,p.latitude,p.longitude,p.bedrooms,p.bathrooms,p.floor_area_sqm,p.land_area_sqm,
 p.currency,p.price_minor,p.price_period,p.monthly_minor,p.upfront_minor,p.price_sqm_minor,p.charges_unknown,p.features,p.organisation_name,p.verified,p.verified_until,p.availability,p.available_from::text AS available_from,p.confirmed_at,p.cover_media_id,p.rating_average::float8 AS rating_average,p.rating_count,p.published_at,(` + live + `) AS live`

// cards runs a list query whose select list starts with cardFields.
func cards(ctx context.Context, q database.Querier, sql string, args ...any) ([]Card, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[Card])
	if out == nil {
		out = []Card{}
	}
	return out, err
}

// sorts give every order a number that rises with quality or falls with it,
// so that a cursor can continue after the last row.
var sorts = map[string]struct{ key, order string }{
	"newest":        {"coalesce(date_part('epoch',p.published_at),0)", "DESC"},
	"confirmed":     {"coalesce(date_part('epoch',p.confirmed_at),0)", "DESC"},
	"price":         {"coalesce(p.price_minor,9e15::float8)", "ASC"},
	"price_desc":    {"coalesce(p.price_minor,-1)", "DESC"},
	"total":         {"coalesce(p.upfront_minor,9e15::float8)", "ASC"},
	"price_per_sqm": {"coalesce(p.price_sqm_minor,9e15::float8)", "ASC"},
	"verification":  {"coalesce(date_part('epoch',p.verified_at),0)", "DESC"},
	"rating":        {"coalesce(p.rating_average,0)", "DESC"},
	// Without words to rank by, the fullest and freshest statement comes first.
	"relevance": {"p.fullness", "DESC"},
	"distance":  {"", "ASC"},
}

type cursor struct {
	Sort string `json:"s"`
	Key  string `json:"k"`
	ID   ids.ID `json:"i"`
}

func (c cursor) String() string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

// find runs one page of a search.
func (s *Service) find(ctx context.Context, f map[string]string, order, after string, limit int, only []ids.ID) ([]Card, string, *where, error) {
	w, err := build(f)
	if err != nil {
		return nil, "", nil, err
	}
	if order == "" {
		order = "relevance"
	}
	o, ok := sorts[order]
	if !ok {
		return nil, "", nil, bad("sort", "sort must be one of "+strings.Join(sortNames(), ", ")+".")
	}
	if strings.HasPrefix(order, "price") || order == "total" {
		if f["currency"] == "" {
			return nil, "", nil, bad("currency", "Name one currency to sort by an amount.")
		}
	}
	switch {
	case order == "distance" && w.distance == "":
		return nil, "", nil, bad("near", "Sorting by distance needs near.")
	case order == "distance":
		o.key = w.distance
	case order == "relevance" && w.rank != "":
		o.key = w.rank
	}
	if only != nil {
		w.add("p.id=ANY(%s)", only)
	}
	filtered := w.sql()
	key := "(" + o.key + ")::float8"
	fields := cardFields
	if w.distance != "" {
		fields += ",round(" + w.distance + "::numeric,2)::float8 AS distance_km"
	}
	if w.stay != nil {
		from, to, rooms := w.arg(w.stay.from), w.arg(w.stay.to), w.arg(w.stay.rooms)
		fields += `,(SELECT sum(d.amount_minor)*` + rooms + `::int FROM market_stay_days d WHERE d.property_id=p.id AND d.day>=` + from + `::text::date AND d.day<` + to + `::text::date)::bigint AS stay_total_minor`
	}
	if after != "" {
		var c cursor
		raw, err := base64.RawURLEncoding.DecodeString(after)
		if err != nil || json.Unmarshal(raw, &c) != nil || c.Sort != order || c.ID.IsZero() {
			return nil, "", nil, bad("cursor", "This cursor belongs to another search.")
		}
		if _, err = strconv.ParseFloat(c.Key, 64); err != nil {
			return nil, "", nil, bad("cursor", "This cursor cannot be read.")
		}
		compare := "<"
		if o.order == "ASC" {
			compare = ">"
		}
		k, id := w.arg(c.Key), w.arg(c.ID)
		filtered += fmt.Sprintf(" AND (%s%s%s::text::float8 OR %s=%s::text::float8 AND p.id<%s)", key, compare, k, key, k, id)
	}
	// Only the page is read whole. The rest gives its key and nothing more.
	rows, err := s.RT.Pool.Query(ctx, `SELECT `+fields+`,k.sort_key::text AS sort_key FROM (SELECT p.id,`+key+` AS sort_key FROM market_properties p WHERE `+filtered+` ORDER BY 2 `+o.order+`,1 DESC LIMIT `+strconv.Itoa(limit+1)+`) k JOIN market_properties p ON p.id=k.id ORDER BY k.sort_key `+o.order+`,p.id DESC`, w.args...)
	if err != nil {
		return nil, "", nil, err
	}
	type row struct {
		Card
		Key string `db:"sort_key"`
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByNameLax[row])
	if err != nil {
		return nil, "", nil, err
	}
	next := ""
	if len(found) > limit {
		found = found[:limit]
		next = cursor{Sort: order, Key: found[limit-1].Key, ID: found[limit-1].ID}.String()
	}
	out := make([]Card, len(found))
	for i, x := range found {
		out[i] = x.Card
		out[i].Reasons = append([]string{}, w.reasons...)
	}
	return out, next, w, nil
}

func sortNames() []string {
	out := []string{}
	for k := range sorts {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func limitOf(v string, normal, top int) (int, error) {
	if v == "" {
		return normal, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > top {
		return 0, bad("limit", "limit must be between 1 and "+strconv.Itoa(top)+".")
	}
	return n, nil
}

func (s *Service) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := limitOf(q.Get("limit"), 24, 60)
	var f map[string]string
	if err == nil {
		f, err = fromQuery(q, "limit", "sort", "cursor", "facets", "view")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	found, next, _, err := s.find(r.Context(), f, q.Get("sort"), q.Get("cursor"), limit, nil)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := map[string]any{"items": found, "next_cursor": next, "applied_filters": f, "supported_filters": filtersFor(strings.ToUpper(f["journey"])), "sort": q.Get("sort"), "as_of": s.RT.Now().UTC(),
		"note": "Prices and availability are the last statement of the owner or company. They are checked again before anything is requested."}
	if q.Get("view") == "compact" {
		out["items"] = compact(found)
	}
	if q.Get("facets") == "true" && q.Get("cursor") == "" {
		if out["facets"], err = s.facets(r.Context(), f); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
	}
	if account := domainkit.ActorID(r.Context()); !account.IsZero() && q.Get("cursor") == "" && len(f) > 0 {
		if err = s.remember(r.Context(), account, "SEARCH", ids.Nil, f); err != nil {
			s.RT.Log.Warn("recent search not stored", "error", err)
		}
	}
	domainkit.Data(w, http.StatusOK, out)
}

// compact is the list for a slow connection: text first, no coordinates.
func compact(found []Card) []map[string]any {
	out := make([]map[string]any, 0, len(found))
	for _, c := range found {
		out = append(out, map[string]any{"id": c.ID, "title": c.Title, "city": c.City, "area_label": c.Area, "currency": c.Currency, "price_minor": c.PriceMinor, "price_period": c.Period, "due_before_start_minor": c.UpfrontMinor, "bedrooms": c.Bedrooms, "authority_verified": c.Verified})
	}
	return out
}

// Facet is one value of a filter and how many places have it.
type Facet struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

func (s *Service) facets(ctx context.Context, f map[string]string) (map[string][]Facet, error) {
	w, err := build(f)
	if err != nil {
		return nil, err
	}
	rows, err := s.RT.Pool.Query(ctx, `WITH m AS MATERIALIZED (SELECT p.journey,p.category,p.property_type,p.city,p.currency,p.source,p.furnishing,p.bedrooms,p.features,count(*) n FROM market_properties p WHERE `+w.sql()+` GROUP BY 1,2,3,4,5,6,7,8,9),
 v AS (SELECT k.name,k.value,sum(n)::bigint n FROM m,LATERAL (VALUES ('journey',journey),('category',category),('property_type',property_type),('city',city),('currency',currency),('source',source),('furnishing',furnishing),('bedrooms',bedrooms::text)) k(name,value) WHERE k.value<>'' GROUP BY 1,2
  UNION ALL SELECT 'features',x,sum(n)::bigint FROM m,unnest(features) x GROUP BY 2)
 SELECT name,value,n FROM (SELECT *,row_number() OVER (PARTITION BY name ORDER BY n DESC,value) r FROM v) t WHERE r<=30 ORDER BY name,r`, w.args...)
	if err != nil {
		return nil, err
	}
	out := map[string][]Facet{}
	var name string
	var x Facet
	_, err = pgx.ForEachRow(rows, []any{&name, &x.Value, &x.Count}, func() error { out[name] = append(out[name], x); return nil })
	return out, err
}

// Categories are the words of the menu. The keys never change.
var Categories = map[string][]string{
	"RENT":               {"APARTMENT", "FLAT", "DUPLEX", "DETACHED_HOUSE", "SEMI_DETACHED_HOUSE", "TERRACE", "ROOM", "SELF_CONTAINED", "HOSTEL", "STUDENT_HOUSING", "CO_LIVING", "SERVICED_RESIDENCE"},
	"BUY":                {"APARTMENT", "FLAT", "DUPLEX", "DETACHED_HOUSE", "SEMI_DETACHED_HOUSE", "TERRACE", "BLOCK_OF_FLATS"},
	"SHORT_LET":          {"SHORT_LET_APARTMENT", "SERVICED_APARTMENT", "VACATION_HOME", "VILLA"},
	"HOTELS_AND_RESORTS": {"HOTEL", "RESORT", "GUEST_HOUSE", "LODGE", "CHALET"},
	"COMMERCIAL":         {"OFFICE", "SHOP", "WAREHOUSE", "FACTORY", "CLINIC", "SCHOOL", "RESTAURANT", "PETROL_STATION", "EVENT_CENTRE", "SHOPPING_FACILITY", "HOTEL_BUILDING", "MIXED_USE_SPACE"},
	"LAND":               {"RESIDENTIAL_LAND", "COMMERCIAL_LAND", "INDUSTRIAL_LAND", "AGRICULTURAL_LAND", "MIXED_USE_LAND", "DEVELOPMENT_LAND", "TEMPORARY_USE_LAND"},
	"NEW_DEVELOPMENTS":   {"APARTMENT", "DUPLEX", "DETACHED_HOUSE", "TERRACE", "PLOT", "OFFICE", "SHOP"},
}

func (s *Service) categories(w http.ResponseWriter, r *http.Request) {
	rows, err := s.RT.Pool.Query(r.Context(), `SELECT p.journey,p.property_type,count(*) FROM market_properties p WHERE `+live+` GROUP BY 1,2`)
	counts := map[string]int64{}
	if err == nil {
		var journey, kind string
		var n int64
		_, err = pgx.ForEachRow(rows, []any{&journey, &kind, &n}, func() error { counts[journey] += n; counts[journey+"/"+kind] += n; return nil })
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out := []map[string]any{}
	for _, j := range Journeys {
		kinds := []Facet{}
		for _, k := range Categories[j] {
			kinds = append(kinds, Facet{Value: k, Count: counts[j+"/"+k]})
		}
		out = append(out, map[string]any{"journey": j, "live": counts[j], "property_types": kinds, "filters": filtersFor(j), "sorts": sortNames(), "search": "/properties/search?journey=" + j})
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"journeys": out})
}

// ---------------------------------------------------------------- one place

// Property is everything the public may know of one place.
type Property struct {
	Card
	ListingID     ids.ID     `json:"listing_id" db:"listing_id"`
	PropertyRef   *ids.ID    `json:"property_ref" db:"property_id"`
	Development   *ids.ID    `json:"development_id" db:"development_id"`
	OrgID         *ids.ID    `json:"organisation_id" db:"organisation_id"`
	Version       int64      `json:"version" db:"version"`
	Description   string     `json:"description" db:"description"`
	Furnishing    string     `json:"furnishing" db:"furnishing"`
	Pets          *bool      `json:"pets_allowed" db:"pets_allowed"`
	Parking       *int       `json:"parking_spaces" db:"parking_spaces"`
	Guests        *int       `json:"max_guests" db:"max_guests"`
	MinTerm       *int       `json:"minimum_term_months" db:"min_term_months"`
	TitleDocument string     `json:"title_document" db:"title_document"`
	PermittedUse  string     `json:"permitted_use" db:"permitted_use"`
	Fenced        *bool      `json:"fenced" db:"fenced"`
	Stage         string     `json:"stage" db:"stage"`
	Phase         string     `json:"phase" db:"phase"`
	Completion    *string    `json:"completion_on" db:"completion_on"`
	VerifiedAt    *time.Time `json:"verified_at" db:"verified_at"`
	Level         string     `json:"verification_level" db:"verification_level"`
	State         string     `json:"state" db:"state"`
	HiddenReason  string     `json:"-" db:"hidden_reason"`
	Detail        Detail     `json:"detail" db:"detail"`
}

func (s *Service) load(ctx context.Context, q database.Querier, id ids.ID) (Property, error) {
	rows, err := q.Query(ctx, `SELECT `+cardFields+`,p.listing_id,p.property_id,p.development_id,p.organisation_id,p.version,p.description,p.furnishing,p.pets_allowed,p.parking_spaces,p.max_guests,p.min_term_months,p.title_document,p.permitted_use,p.fenced,p.stage,p.phase,p.completion_on::text AS completion_on,p.verified_at,p.verification_level,p.state,p.hidden_reason,p.detail
 FROM market_properties p WHERE p.id=$1`, id)
	if err != nil {
		return Property{}, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByNameLax[Property])
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperrors.NotFound("PROPERTY_NOT_FOUND", "This place is not on Marketplace.")
	}
	return p, err
}

// actions are the requests that a place takes. Who offers it decides them.
func (p Property) actions() []string {
	switch p.Deal {
	case "RENT":
		return []string{"INQUIRE", "VIEW", "APPLY"}
	case "SHORT_LET", "HOSPITALITY":
		return []string{"QUOTE", "BOOK"}
	case "COMMERCIAL_LEASE":
		return []string{"INQUIRE", "VIEW", "LETTER_OF_INTENT"}
	case "LAND_LEASE":
		return []string{"INQUIRE", "VIEW", "APPLY"}
	case "OFF_PLAN":
		return []string{"RESERVE"}
	}
	return []string{"INQUIRE", "VIEW", "MAKE_OFFER"}
}

// refresh asks the origin for its current statement and stores it. The
// answer says whether the origin was reached; a place that the origin no
// longer offers is hidden at once.
func (s *Service) refresh(ctx context.Context, p Property) (Property, bool, error) {
	if p.Source == "STAY" {
		// Stays arrive through the supply contract and are quoted live.
		return p, true, nil
	}
	now := s.RT.Now().UTC()
	var next place
	var ended string
	switch p.Source {
	case "OWNER":
		var in struct {
			Listing  ids.ID          `json:"listing_id"`
			Status   string          `json:"status"`
			Version  int64           `json:"published_version_no"`
			Verified bool            `json:"authority_verified"`
			Bookable bool            `json:"bookable"`
			Snapshot json.RawMessage `json:"snapshot"`
		}
		err := s.call(ctx, ids.Nil, ids.Nil, http.MethodGet, personalPrefix+"/listings/"+p.ListingID.String(), "", nil, &in)
		if err != nil && !refused(err) {
			return p, false, nil
		}
		var o ownerSnapshot
		switch {
		case err != nil:
			ended = "WITHDRAWN"
		case in.Status != "PUBLISHED" || !in.Verified || !in.Bookable:
			ended = "PAUSED"
		case json.Unmarshal(in.Snapshot, &o) != nil || o.Listing != p.ListingID || o.Pricing == nil:
			return p, false, nil
		default:
			next = ownerPlace(o, in.Status, now)
			next.Verified = in.Verified
		}
	case "COMPANY":
		var in struct {
			Record struct {
				ID       ids.ID  `json:"id"`
				Kind     string  `json:"kind"`
				State    string  `json:"state"`
				Title    string  `json:"title"`
				ScopeID  ids.ID  `json:"scope_id"`
				Subject  *ids.ID `json:"subject_id"`
				Amount   *int64  `json:"amount_minor"`
				Currency *string `json:"currency"`
				Version  int64   `json:"version"`
			} `json:"record"`
			Attributes map[string]any `json:"attributes"`
		}
		err := s.call(ctx, ids.Nil, *p.OrgID, http.MethodGet, companyPrefix+"/market-offers/"+p.ListingID.String(), "", nil, &in)
		if err != nil && !refused(err) {
			return p, false, nil
		}
		x := in.Record
		if err != nil {
			ended = "WITHDRAWN"
		} else if x.State != "PUBLISHED" {
			ended = x.State
		} else {
			var ok bool
			if next, ok = companyPlace(*p.OrgID, p.ListingID, x.Version, now, x.Kind, x.Title, x.ScopeID, x.Subject, x.Amount, x.Currency, in.Attributes); !ok {
				return p, false, nil
			}
		}
	}
	err := inTx(ctx, s, func(ctx context.Context, tx pgx.Tx) error {
		if ended != "" {
			_, err := tx.Exec(ctx, `UPDATE market_properties SET state=CASE WHEN $2 IN ('PAUSED','IN_REVIEW','DRAFT') THEN 'PAUSED' ELSE 'ENDED' END,hidden_reason=$2,occurred_at=$3,updated_at=now() WHERE id=$1 AND state='LIVE' AND occurred_at<=$3`, p.ID, ended, now)
			return err
		}
		return put(ctx, tx, next)
	})
	if err != nil {
		return p, false, err
	}
	if p.ID.IsZero() {
		return p, true, errUnknownPlace
	}
	p, err = s.load(ctx, s.RT.Pool, p.ID)
	return p, true, err
}

// current reads a place for the public: a place that is not offered any more
// is not found, unless the reader has saved it or dealt with it.
func (s *Service) current(ctx context.Context, id ids.ID) (Property, bool, error) {
	p, err := s.load(ctx, s.RT.Pool, id)
	if err != nil {
		return p, false, err
	}
	p, fresh, err := s.refresh(ctx, p)
	if err != nil {
		return p, false, err
	}
	if !p.AvailableToSign {
		return p, fresh, apperrors.NotFound("PROPERTY_NOT_AVAILABLE", "This place is not offered any more.")
	}
	return p, fresh, nil
}

func (s *Service) property(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var p Property
	var fresh bool
	if err == nil {
		p, fresh, err = s.current(r.Context(), id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	if account := domainkit.ActorID(r.Context()); !account.IsZero() {
		if err = s.remember(r.Context(), account, "VIEW", id, nil); err != nil {
			s.RT.Log.Warn("recent view not stored", "error", err)
		}
	}
	offered := map[string]any{"role": "OWNER", "label": "Offered by the owner"}
	if p.Source != "OWNER" {
		offered = map[string]any{"role": "COMPANY", "label": p.Organisation, "organisation_id": p.OrgID}
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"property": p, "offered_by": offered, "trust": trust(p), "actions": p.actions(),
		"freshness": map[string]any{"checked_with_source": fresh, "checked_at": s.RT.Now().UTC(), "confirmed_at": p.ConfirmedAt, "published_at": p.PublishedAt}})
}

// trust says what was checked, by whom and what that does not prove.
func trust(p Property) map[string]any {
	badges := []map[string]any{}
	if p.Verified {
		badges = append(badges, map[string]any{"badge": "AUTHORITY_TO_OFFER_VERIFIED", "meaning": "Our verification team or an accredited provider checked documents that let this party offer the place.", "at": p.VerifiedAt, "until": p.VerifiedUntil, "level": p.Level,
			"limitations": "This is a check of documents. It is not a confirmation by a land registry and does not promise that no other claim exists."})
	}
	if p.Detail.LegalReview != nil {
		badges = append(badges, map[string]any{"badge": "LEGAL_REVIEW", "meaning": "A legal reviewer looked at the documents before the place was published.", "review": p.Detail.LegalReview,
			"limitations": "The review covers the checks that it names. Take your own legal advice before you pay or sign."})
	}
	return map[string]any{"badges": badges, "advice": "Pay only through this platform. Payments made elsewhere are not protected by it."}
}

func (s *Service) cost(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var p Property
	var fresh bool
	if err == nil {
		p, fresh, err = s.current(r.Context(), id)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"property_id": id, "property_version": p.Version, "cost": p.Detail.Cost, "price_per_sqm_minor": p.PerSqmMinor, "checked_with_source": fresh, "valid_until": s.RT.Now().UTC().Add(15 * time.Minute),
		"note": "The final amount is fixed when an offer, booking or agreement is made."})
}

func (s *Service) priceHistory(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		_, _, err = s.current(r.Context(), id)
	}
	var steps []PriceStep
	if err == nil {
		var rows pgx.Rows
		if rows, err = s.RT.Pool.Query(r.Context(), `SELECT created_at,currency,price_minor,upfront_minor,price_period FROM market_property_changes WHERE property_id=$1 AND kinds && '{NEW,PRICE_DROP,PRICE_CHANGED}' ORDER BY id DESC LIMIT 60`, id); err == nil {
			steps, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PriceStep])
		}
	}
	if steps == nil {
		steps = []PriceStep{}
	}
	s.reply(w, r, map[string]any{"items": steps, "note": "Prices since the place first appeared on Marketplace."}, err)
}

// similarPlaces compares only the nearest prices above and below: of the same
// city and type, of the city, and of the region. A large city has thousands of
// places of one kind, and reading them all takes seconds.
var similarPlaces = func() string {
	var near []string
	for _, where := range []string{"lower(p.city)=lower($5) AND p.property_type=$7", "lower(p.city)=lower($5)", "$6<>'' AND lower(p.state_region)=lower($6)"} {
		for _, side := range []string{">=coalesce($9::bigint,0) ORDER BY coalesce(p.price_minor,0),p.id", "<coalesce($9::bigint,0) ORDER BY coalesce(p.price_minor,0) DESC,p.id DESC"} {
			near = append(near, "(SELECT p.id FROM market_properties p WHERE "+live+" AND p.id<>$1 AND p.journey=$2 AND p.deal=$3 AND p.currency=$4 AND "+where+" AND coalesce(p.price_minor,0)"+side+" LIMIT 60)")
		}
	}
	return "SELECT " + cardFields + " FROM market_properties p WHERE p.id IN (" + strings.Join(near, " UNION ") + `)
 ORDER BY (lower(p.city)=lower($5))::int+(p.property_type=$7)::int+(p.bedrooms IS NOT DISTINCT FROM $8)::int DESC,abs(coalesce(p.price_minor,0)-coalesce($9::bigint,0)),p.id DESC LIMIT 12`
}()

func (s *Service) similar(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var p Property
	if err == nil {
		p, err = s.load(r.Context(), s.RT.Pool, id)
	}
	var found []Card
	if err == nil {
		found, err = cards(r.Context(), s.RT.Pool, similarPlaces, id, p.Journey, p.Deal, p.Currency, p.City, p.Region, p.PropertyType, p.Bedrooms, p.PriceMinor)
	}
	s.reply(w, r, map[string]any{"items": found, "why": "Same kind of offer in the same area, closest in type, size and price."}, err)
}

func (s *Service) propertyPassport(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var p Property
	if err == nil {
		p, _, err = s.current(r.Context(), id)
	}
	var out json.RawMessage
	if err == nil {
		if p.PropertyRef == nil {
			err = apperrors.NotFound("PASSPORT_NOT_FOUND", "This place has no public passport.")
		} else {
			domain := "individual-owner"
			if p.Source != "OWNER" {
				domain = "business-operations"
			}
			err = s.call(r.Context(), ids.Nil, ids.Nil, http.MethodGet, "/internal/v1/property-operations/passports/public/"+domain+"/"+p.PropertyRef.String(), "", nil, &out)
		}
	}
	s.reply(w, r, out, err)
}

// media gives a short-lived link to one photograph or plan of a live place.
func (s *Service) media(w http.ResponseWriter, r *http.Request) {
	private(w)
	id, err := pathID(r, "id")
	file, err2 := pathID(r, "media_id")
	var p Property
	if err = errors.Join(err, err2); err == nil {
		p, err = s.load(r.Context(), s.RT.Pool, id)
	}
	if err == nil && (!p.AvailableToSign || !slices.ContainsFunc(p.Detail.Media, func(m Medium) bool { return m.ID == file })) {
		err = apperrors.NotFound("MEDIA_NOT_FOUND", "This place has no such picture.")
	}
	var out json.RawMessage
	if err == nil {
		size := r.URL.Query().Get("size")
		if size != "" && size != "THUMBNAIL" && size != "SMALL" && size != "LARGE" {
			err = bad("size", "Ask for THUMBNAIL, SMALL or LARGE.")
		} else {
			out, err = s.RT.MediaCopy(r.Context(), file, "marketplace property", size, "")
		}
	}
	s.reply(w, r, out, err)
}

// Backfill reads listings that Marketplace knew before it kept their places,
// and those that a live check hid although their owner never took them down.
func (s *Service) Backfill(ctx context.Context) error {
	if s.Properties == nil {
		return nil
	}
	rows, err := s.RT.Pool.Query(ctx, `SELECT listing_id,last_occurred_at,version_no FROM owner_listings o WHERE status='PUBLISHED' AND NOT EXISTS (SELECT 1 FROM market_properties p WHERE p.source='OWNER' AND p.listing_id=o.listing_id AND p.state='LIVE') AND place_checked_at<now()-interval '1 hour' ORDER BY place_checked_at LIMIT 20`)
	if err != nil {
		return err
	}
	type known struct {
		ID      ids.ID
		At      time.Time
		Version int64
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[known])
	if err != nil {
		return err
	}
	for _, x := range due {
		if _, err = s.RT.Pool.Exec(ctx, `UPDATE owner_listings SET place_checked_at=now() WHERE listing_id=$1`, x.ID); err != nil {
			return err
		}
		if _, _, err = s.refresh(ctx, Property{Card: Card{Source: "OWNER"}, ListingID: x.ID}); err != nil && !errors.Is(err, errUnknownPlace) {
			return err
		}
	}
	return nil
}

var errUnknownPlace = errors.New("the origin does not offer this place")
