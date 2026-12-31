package market

import (
	"fmt"
	"math"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// where collects the conditions of one search. Values are always arguments.
type where struct {
	conditions []string
	args       []any
	reasons    []string
	distance   string
	rank       string
	stay       *stay
}

type stay struct {
	from, to string
	rooms    int
}

func (w *where) arg(v any) string {
	w.args = append(w.args, v)
	return "$" + strconv.Itoa(len(w.args))
}

func (w *where) add(sql string, v ...any) {
	n := make([]any, len(v))
	for i := range v {
		n[i] = w.arg(v[i])
	}
	w.conditions = append(w.conditions, fmt.Sprintf(sql, n...))
}

func (w *where) sql() string { return strings.Join(w.conditions, " AND ") }

// Journeys are the ways into Marketplace, in the order of the menu.
var Journeys = []string{"RENT", "BUY", "SHORT_LET", "HOTELS_AND_RESORTS", "COMMERCIAL", "LAND", "NEW_DEVELOPMENTS"}

// general filters fit every journey; the others only fit those listed. A
// filter that does not fit is refused instead of silently ignored.
var general = []string{"q", "journey", "deal", "category", "property_type", "country", "state", "city", "area", "currency", "price_min", "price_max", "total_max", "features", "verified", "source", "bounds", "near", "radius_km", "available_by", "organisation_id", "rating_min", "charges_known"}

var special = map[string][]string{
	"bedrooms_min":         {"RENT", "BUY", "SHORT_LET", "NEW_DEVELOPMENTS"},
	"bathrooms_min":        {"RENT", "BUY", "SHORT_LET", "NEW_DEVELOPMENTS", "COMMERCIAL"},
	"furnishing":           {"RENT", "BUY", "SHORT_LET", "COMMERCIAL"},
	"pets":                 {"RENT", "SHORT_LET", "HOTELS_AND_RESORTS"},
	"parking_min":          {"RENT", "BUY", "SHORT_LET", "HOTELS_AND_RESORTS", "COMMERCIAL", "NEW_DEVELOPMENTS"},
	"floor_area_min":       {"RENT", "BUY", "COMMERCIAL", "NEW_DEVELOPMENTS", "SHORT_LET"},
	"floor_area_max":       {"RENT", "BUY", "COMMERCIAL", "NEW_DEVELOPMENTS", "SHORT_LET"},
	"land_area_min":        {"LAND", "BUY"},
	"land_area_max":        {"LAND", "BUY"},
	"price_per_sqm_max":    {"RENT", "BUY", "COMMERCIAL", "LAND", "NEW_DEVELOPMENTS"},
	"monthly_max":          {"RENT", "COMMERCIAL", "LAND"},
	"rent_period":          {"RENT", "COMMERCIAL", "LAND"},
	"term_months":          {"RENT", "COMMERCIAL", "LAND"},
	"deposit_max":          {"RENT", "COMMERCIAL", "LAND"},
	"service_charge_max":   {"RENT", "BUY", "COMMERCIAL"},
	"title_document":       {"BUY", "LAND", "COMMERCIAL"},
	"permitted_use":        {"COMMERCIAL", "LAND"},
	"fit_out":              {"COMMERCIAL"},
	"fenced":               {"LAND", "BUY"},
	"stage":                {"NEW_DEVELOPMENTS"},
	"phase":                {"NEW_DEVELOPMENTS"},
	"development_id":       {"NEW_DEVELOPMENTS"},
	"payment_plan":         {"NEW_DEVELOPMENTS", "BUY", "LAND"},
	"joint_venture":        {"LAND"},
	"guests":               {"SHORT_LET", "HOTELS_AND_RESORTS"},
	"rooms":                {"SHORT_LET", "HOTELS_AND_RESORTS"},
	"check_in":             {"SHORT_LET", "HOTELS_AND_RESORTS"},
	"check_out":            {"SHORT_LET", "HOTELS_AND_RESORTS"},
	"instant_book":         {"SHORT_LET", "HOTELS_AND_RESORTS"},
	"minimum_nights_max":   {"SHORT_LET", "HOTELS_AND_RESORTS"},
	"completion_by":        {"NEW_DEVELOPMENTS"},
	"escalation_bps_max":   {"COMMERCIAL", "LAND"},
	"rent_free_months_min": {"COMMERCIAL", "LAND"},
}

// filtersFor lists what may be asked on one journey ("" is all of them).
func filtersFor(journey string) []string {
	out := slices.Clone(general)
	for k, fit := range special {
		if journey == "" || slices.Contains(fit, journey) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func bad(field, message string) error {
	return apperrors.InvalidRequest(message, apperrors.Detail{Field: field, Code: "INVALID", Message: message})
}

func list(v string) []string {
	var out []string
	for _, x := range strings.Split(v, ",") {
		if x = strings.TrimSpace(x); x != "" && !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

func upper(v []string) []string {
	for i := range v {
		v[i] = strings.ToUpper(v[i])
	}
	return v
}

const live = `p.state='LIVE' AND p.verified AND (p.verified_until IS NULL OR p.verified_until>now())`

// fromQuery takes the filters out of a query string.
func fromQuery(q url.Values, ignore ...string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range q {
		if slices.Contains(ignore, k) {
			continue
		}
		if len(v) != 1 {
			return nil, bad(k, "Give "+k+" once; separate several values with commas.")
		}
		if t := strings.TrimSpace(v[0]); t != "" {
			out[k] = t
		}
	}
	return out, nil
}

// build turns filters into conditions. The same code serves the search, a
// saved search and its alerts, so an alert never means something else.
func build(f map[string]string) (*where, error) {
	w := &where{conditions: []string{live}}
	journey := strings.ToUpper(f["journey"])
	if journey != "" && !slices.Contains(Journeys, journey) {
		return nil, bad("journey", "journey must be one of "+strings.Join(Journeys, ", ")+".")
	}
	allowed := filtersFor(journey)
	for _, k := range sortedKeys(f) {
		if len(f[k]) > 300 {
			return nil, bad(k, k+" is too long.")
		}
		if !slices.Contains(allowed, k) {
			if _, known := special[k]; known {
				return nil, apperrors.InvalidRequest("The filter "+k+" does not fit "+journey+".", apperrors.Detail{Field: k, Code: "FILTER_NOT_APPLICABLE", Message: "Fits " + strings.Join(special[k], ", ") + "."})
			}
			return nil, apperrors.InvalidRequest("The filter "+k+" is not supported.", apperrors.Detail{Field: k, Code: "FILTER_NOT_SUPPORTED", Message: "Supported: " + strings.Join(allowed, ", ") + "."})
		}
	}
	number := func(k string) (float64, bool, error) {
		v, ok := f[k]
		if !ok {
			return 0, false, nil
		}
		n, err := strconv.ParseFloat(v, 64)
		if err != nil || n < 0 || n > 1e15 || math.IsNaN(n) {
			return 0, false, bad(k, k+" must be a positive number.")
		}
		return n, true, nil
	}
	yes := func(k string) (bool, error) {
		switch f[k] {
		case "", "false":
			return false, nil
		case "true":
			return true, nil
		}
		return false, bad(k, k+" must be true or false.")
	}
	oneOf := func(k, column string) {
		if v := upper(list(f[k])); len(v) > 0 {
			if len(v) == 1 { // One value lets an index keep the order.
				w.add("p."+column+"=%s", v[0])
			} else {
				w.add("p."+column+"=ANY(%s)", v)
			}
			w.reasons = append(w.reasons, k)
		}
	}
	oneOf("journey", "journey")
	oneOf("deal", "deal")
	oneOf("category", "category")
	oneOf("property_type", "property_type")
	oneOf("country", "country_code")
	oneOf("furnishing", "furnishing")
	oneOf("title_document", "title_document")
	oneOf("source", "source")
	oneOf("stage", "stage")
	oneOf("rent_period", "price_period")
	for k, column := range map[string]string{"state": "state_region", "city": "city", "area": "area_label", "phase": "phase"} {
		if v := f[k]; v != "" {
			w.add("lower(p."+column+")=lower(%s)", v)
			w.reasons = append(w.reasons, k)
		}
	}
	if v := f["q"]; v != "" {
		if len([]rune(v)) > 100 {
			return nil, bad("q", "Search text is limited to 100 characters.")
		}
		// Every word must appear; the last may be unfinished.
		words := strings.FieldsFunc(strings.ToLower(v), func(r rune) bool { return !unicode.In(r, unicode.L, unicode.N, unicode.M) })
		for i, x := range words {
			words[i] = "'" + x + "':*"
		}
		q := w.arg(strings.Join(words, " & ")) + "::text::tsquery"
		w.conditions = append(w.conditions, "p.words @@ "+q)
		w.rank, w.reasons = "ts_rank(p.words,"+q+")", append(w.reasons, "q")
	}
	currency := strings.ToUpper(f["currency"])
	if currency != "" {
		if len(currency) != 3 {
			return nil, bad("currency", "currency must be a three-letter code.")
		}
		w.add("p.currency=%s", currency)
	}
	for k, sql := range map[string]string{
		"price_min": "p.price_minor>=%s", "price_max": "p.price_minor<=%s", "total_max": "p.upfront_minor<=%s", "price_per_sqm_max": "p.price_sqm_minor<=%s", "monthly_max": "p.monthly_minor<=%s",
		"deposit_max":        "coalesce((p.detail->'cost'->>'refundable_minor')::bigint,0)<=%s",
		"service_charge_max": "coalesce((SELECT sum((l->>'amount_minor')::bigint) FROM jsonb_array_elements(p.detail->'cost'->'lines') l WHERE l->>'code' ILIKE '%%SERVICE%%'),0)<=%s"} {
		n, ok, err := number(k)
		if err != nil {
			return nil, err
		}
		if ok {
			if currency == "" {
				return nil, bad("currency", "Name the currency of "+k+"; amounts of different currencies are not compared.")
			}
			w.add(sql, int64(n))
			w.reasons = append(w.reasons, k)
		}
	}
	for k, sql := range map[string]string{
		"bedrooms_min": "p.bedrooms>=%s", "bathrooms_min": "p.bathrooms>=%s", "parking_min": "p.parking_spaces>=%s", "floor_area_min": "p.floor_area_sqm>=%s", "floor_area_max": "p.floor_area_sqm<=%s",
		"land_area_min": "p.land_area_sqm>=%s", "land_area_max": "p.land_area_sqm<=%s", "term_months": "coalesce(p.min_term_months,0)<=%s", "guests": "p.max_guests>=%s", "rating_min": "p.rating_average>=%s",
		"minimum_nights_max": "coalesce((p.detail->>'minimum_nights')::int,1)<=%s",
		"escalation_bps_max": "coalesce((p.detail->'terms'->>'escalation_bps')::int,0)<=%s", "rent_free_months_min": "(p.detail->'terms'->>'rent_free_months')::int>=%s"} {
		n, ok, err := number(k)
		if err != nil {
			return nil, err
		}
		if ok {
			w.add(sql, n)
			w.reasons = append(w.reasons, k)
		}
	}
	for k, sql := range map[string]string{"pets": "p.pets_allowed", "fenced": "p.fenced", "verified": "p.verified", "charges_known": "NOT p.charges_unknown", "instant_book": "(p.detail->>'instant_book')::boolean",
		"payment_plan": "p.detail ? 'payment_plan'", "joint_venture": "(p.detail->>'accepts_joint_venture')::boolean"} {
		on, err := yes(k)
		if err != nil {
			return nil, err
		}
		if on {
			w.conditions, w.reasons = append(w.conditions, sql), append(w.reasons, k)
		}
	}
	if v := list(strings.ToLower(f["features"])); len(v) > 0 {
		w.add("p.features@>%s", v)
		w.reasons = append(w.reasons, "features")
	}
	if v := f["permitted_use"]; v != "" {
		w.add("strpos(lower(p.permitted_use),lower(%s))>0", v)
		w.reasons = append(w.reasons, "permitted_use")
	}
	if v := f["fit_out"]; v != "" {
		w.add("(p.detail->>'fit_out'=%s)", strings.ToUpper(v))
	}
	for k, sql := range map[string]string{"available_by": "(p.available_from IS NULL OR p.available_from<=%s::text::date)", "completion_by": "p.completion_on<=%s::text::date"} {
		if v := f[k]; v != "" {
			if _, err := time.Parse(time.DateOnly, v); err != nil {
				return nil, bad(k, k+" must be a date.")
			}
			w.add(sql, v)
			w.reasons = append(w.reasons, k)
		}
	}
	for k, column := range map[string]string{"organisation_id": "organisation_id", "development_id": "development_id"} {
		if v := f[k]; v != "" {
			id, err := ids.ParseV7(v)
			if err != nil {
				return nil, bad(k, k+" must be an identifier.")
			}
			w.add("p."+column+"=%s", id)
		}
	}
	if v := f["bounds"]; v != "" {
		b, err := numbers(v, 4)
		if err != nil || b[0] < -180 || b[2] > 180 || b[1] < -90 || b[3] > 90 || b[0] >= b[2] || b[1] >= b[3] {
			return nil, bad("bounds", "bounds must be west,south,east,north in degrees.")
		}
		w.add("p.latitude BETWEEN %s AND %s AND p.longitude BETWEEN %s AND %s", b[1], b[3], b[0], b[2])
		w.reasons = append(w.reasons, "bounds")
	}
	if v := f["near"]; v != "" {
		b, err := numbers(v, 2)
		if err != nil || math.Abs(b[0]) > 90 || math.Abs(b[1]) > 180 {
			return nil, bad("near", "near must be latitude,longitude in degrees.")
		}
		radius, ok, err := number("radius_km")
		if err != nil || ok && (radius < 0.1 || radius > 200) {
			return nil, bad("radius_km", "radius_km must be between 0.1 and 200.")
		}
		if !ok {
			radius = 25
		}
		la, lo := w.arg(b[0]), w.arg(b[1])
		w.distance = `(12742*asin(least(1,sqrt(power(sin(radians(p.latitude-` + la + `)/2),2)+cos(radians(` + la + `))*cos(radians(p.latitude))*power(sin(radians(p.longitude-` + lo + `)/2),2)))))`
		// The box lets the index do the first cut.
		w.add("p.latitude BETWEEN "+la+"::float8-%s AND "+la+"::float8+%[1]s", radius/110.5)
		w.add(w.distance+"<=%s", radius)
		w.reasons = append(w.reasons, "near")
	} else if f["radius_km"] != "" {
		return nil, bad("near", "radius_km needs near.")
	}
	return w, w.dates(f, number)
}

func (w *where) dates(f map[string]string, number func(string) (float64, bool, error)) error {
	from, to := f["check_in"], f["check_out"]
	rooms, _, err := number("rooms")
	if err != nil {
		return err
	}
	if from == "" && to == "" {
		return nil
	}
	a, e1 := time.Parse(time.DateOnly, from)
	b, e2 := time.Parse(time.DateOnly, to)
	if e1 != nil || e2 != nil || !b.After(a) || b.Sub(a) > 366*24*time.Hour {
		return bad("check_out", "Give check_in and check_out as dates, up to a year apart.")
	}
	w.stay = &stay{from: from, to: to, rooms: max(1, int(rooms))}
	// Every night must be open for the party and the rules of arrival met.
	// A private host has one place to give: it is free unless a booking takes
	// one of the nights. The host's own calendar decides when it is quoted.
	w.add(`(p.source='STAY' AND (SELECT count(*)=(%[2]s::text::date-%[1]s::text::date) AND bool_and(d.available>=%[3]s AND NOT d.stop_sell AND (d.day>%[1]s::text::date OR NOT d.closed_to_arrival AND d.minimum_nights<=(%[2]s::text::date-%[1]s::text::date) AND (d.maximum_nights=0 OR d.maximum_nights>=(%[2]s::text::date-%[1]s::text::date))))
 FROM market_stay_days d WHERE d.property_id=p.id AND d.day>=%[1]s::text::date AND d.day<%[2]s::text::date)
 OR p.source='OWNER' AND p.deal='SHORT_LET' AND %[3]s=1 AND coalesce((p.detail->>'minimum_nights')::int,0)<=(%[2]s::text::date-%[1]s::text::date) AND NOT EXISTS (SELECT 1 FROM market_booked_nights b WHERE b.listing_id=p.listing_id AND b.closes AND b.check_in<%[2]s::text::date AND b.check_out>%[1]s::text::date))`, from, to, w.stay.rooms)
	w.reasons = append(w.reasons, "dates")
	return nil
}

func numbers(v string, n int) ([]float64, error) {
	parts := strings.Split(v, ",")
	if len(parts) != n {
		return nil, bad("", "wrong count")
	}
	out := make([]float64, n)
	for i, p := range parts {
		x, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, bad("", "not a number")
		}
		out[i] = x
	}
	return out, nil
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
