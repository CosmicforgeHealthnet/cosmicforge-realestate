package market

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Indicators are the facts that Marketplace shows about an area. There is no
// score and nothing about who lives there.
var Indicators = []string{"POWER", "WATER", "INTERNET", "MOBILE_NETWORK", "FLOOD", "DRAINAGE", "NOISE", "TRAFFIC", "CONSTRUCTION", "ROADS", "TRANSPORT", "SCHOOLS", "HEALTHCARE", "MARKETS", "SHOPPING", "RECREATION", "WORSHIP", "EMERGENCY_SERVICES", "SERVICE_CHARGE"}

// Fact is one sourced statement, or the plain word that there is none.
type Fact struct {
	Indicator   string          `json:"indicator"`
	Known       bool            `json:"known"`
	Value       string          `json:"value"`
	Places      json.RawMessage `json:"places,omitempty"`
	Source      string          `json:"source,omitempty"`
	Reference   string          `json:"source_reference,omitempty"`
	ObservedOn  string          `json:"observed_on,omitempty"`
	Outdated    bool            `json:"outdated,omitempty"`
	Coverage    string          `json:"coverage,omitempty"`
	Confidence  string          `json:"confidence,omitempty"`
	Limitations string          `json:"limitations"`
}

// areaFacts gives every indicator an answer. The closest area wins; an
// indicator without a source is unknown, which never means that it is good.
func (s *Service) areaFacts(ctx context.Context, country, region, city, area string) ([]Fact, error) {
	rows, err := s.RT.Pool.Query(ctx, `SELECT DISTINCT ON (indicator) indicator,true,value,places,source_name,source_reference,observed_on::text,coalesce(valid_until<current_date,observed_on<current_date-730),coverage,confidence,limitations
 FROM market_area_indicators WHERE withdrawn_at IS NULL AND country_code=upper($1) AND (state_region='' OR lower(state_region)=lower($2)) AND (city='' OR lower(city)=lower($3)) AND (area_label='' OR lower(area_label)=lower($4))
 ORDER BY indicator,(area_label<>'') DESC,(city<>'') DESC,(state_region<>'') DESC,observed_on DESC,id DESC`, country, region, city, area)
	if err != nil {
		return nil, err
	}
	known, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Fact])
	if err != nil {
		return nil, err
	}
	out := make([]Fact, 0, len(Indicators))
	for _, name := range Indicators {
		if i := slices.IndexFunc(known, func(f Fact) bool { return f.Indicator == name }); i >= 0 {
			out = append(out, known[i])
			continue
		}
		out = append(out, Fact{Indicator: name, Value: "UNKNOWN", Limitations: "Nobody has given a sourced answer for this area. Unknown does not mean that there is no problem."})
	}
	return out, nil
}

// Market is what Marketplace itself has seen in an area.
type Market struct {
	Deal     string `json:"deal"`
	Type     string `json:"property_type"`
	Currency string `json:"currency"`
	Period   string `json:"price_period"`
	Offers   int64  `json:"offers"`
	Median   int64  `json:"median_price_minor"`
	Low      int64  `json:"lower_quarter_minor"`
	High     int64  `json:"upper_quarter_minor"`
	Previous *int64 `json:"median_six_months_ago_minor"`
}

const smallestSample = 5

func (s *Service) areaMarket(ctx context.Context, country, region, city, area string) ([]Market, error) {
	rows, err := s.RT.Pool.Query(ctx, `WITH seen AS (SELECT p.deal,p.property_type,p.currency,p.price_period,p.price_minor,p.state,p.verified,
  (SELECT c.price_minor FROM market_property_changes c WHERE c.property_id=p.id AND c.created_at<now()-interval '6 months' ORDER BY c.id DESC LIMIT 1) old
  FROM market_properties p WHERE p.country_code=upper($1) AND lower(p.state_region)=lower($2) AND lower(p.city)=lower($3) AND ($4='' OR lower(p.area_label)=lower($4)) AND p.price_minor>0 AND p.updated_at>now()-interval '12 months')
 SELECT deal,property_type,currency,price_period,count(*),percentile_disc(0.5) WITHIN GROUP (ORDER BY price_minor),percentile_disc(0.25) WITHIN GROUP (ORDER BY price_minor),percentile_disc(0.75) WITHIN GROUP (ORDER BY price_minor),
  CASE WHEN count(old)>=$5 THEN percentile_disc(0.5) WITHIN GROUP (ORDER BY old) END FROM seen WHERE state='LIVE' AND verified GROUP BY 1,2,3,4 HAVING count(*)>=$5 ORDER BY 5 DESC LIMIT 40`, country, region, city, area, smallestSample)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Market])
	if out == nil {
		out = []Market{}
	}
	return out, err
}

func (s *Service) areaView(ctx context.Context, country, region, city, area string) (map[string]any, error) {
	facts, err := s.areaFacts(ctx, country, region, city, area)
	if err != nil {
		return nil, err
	}
	market, err := s.areaMarket(ctx, country, region, city, area)
	return map[string]any{"country_code": strings.ToUpper(country), "state_region": region, "city": city, "area_label": area, "indicators": facts, "market": market,
		"market_note": "Asking prices of verified offers on Marketplace in the last twelve months. Groups with fewer than five offers are left out."}, err
}

func (s *Service) areaIndicators(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	country := q.Get("country")
	if country == "" {
		country = "NG"
	}
	if q.Get("state") == "" || q.Get("city") == "" || len(country) != 2 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Name the state and the city."))
		return
	}
	out, err := s.areaView(r.Context(), country, q.Get("state"), q.Get("city"), q.Get("area"))
	s.reply(w, r, out, err)
}

// area describes the surroundings of a place and how far it is to the points
// that the reader names. Distances are straight lines and say so.
func (s *Service) area(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var p Property
	if err == nil {
		p, err = s.load(r.Context(), s.RT.Pool, id)
	}
	if err == nil && !p.AvailableToSign {
		err = apperrors.NotFound("PROPERTY_NOT_AVAILABLE", "This place is not offered any more.")
	}
	var out map[string]any
	if err == nil {
		out, err = s.areaView(r.Context(), p.Country, p.Region, p.City, p.Area)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	out["location"] = map[string]any{"shown": "AREA", "note": "The exact address is given to people with a confirmed viewing, booking or agreement."}
	if p.Latitude != nil && p.Longitude != nil {
		out["location"] = map[string]any{"shown": "POINT", "latitude": p.Latitude, "longitude": p.Longitude, "directions": "https://www.openstreetmap.org/?mlat=" + trim(*p.Latitude) + "&mlon=" + trim(*p.Longitude)}
	}
	to := r.URL.Query()["to"]
	if len(to) > 5 {
		domainkit.Fail(w, r, bad("to", "Name up to five points."))
		return
	}
	distances := []map[string]any{}
	for _, v := range to {
		b, err := numbers(v, 2)
		if err != nil || math.Abs(b[0]) > 90 || math.Abs(b[1]) > 180 {
			domainkit.Fail(w, r, bad("to", "to must be latitude,longitude in degrees."))
			return
		}
		if p.Latitude == nil || p.Longitude == nil {
			distances = append(distances, map[string]any{"to": v, "known": false, "note": "The position of this place is not public."})
			continue
		}
		km := math.Round(kilometres(*p.Latitude, *p.Longitude, b[0], b[1])*10) / 10
		// Roads are longer than straight lines and city traffic is slow.
		distances = append(distances, map[string]any{"to": v, "known": true, "straight_line_km": km, "estimated_minutes_walking": int(math.Ceil(km * 1.3 / 4.8 * 60)), "estimated_minutes_driving": []int{int(math.Ceil(km * 1.3 / 40 * 60)), int(math.Ceil(km * 1.3 / 15 * 60))},
			"note": "An estimate from the straight line, not a route. The driving range covers free and heavy traffic."})
	}
	out["distances"] = distances
	domainkit.Data(w, http.StatusOK, out)
}

func trim(v float64) string {
	b, _ := json.Marshal(math.Round(v*1e6) / 1e6)
	return string(b)
}

func kilometres(a, b, c, d float64) float64 {
	rad := func(x float64) float64 { return x * math.Pi / 180 }
	h := math.Pow(math.Sin(rad(c-a)/2), 2) + math.Cos(rad(a))*math.Cos(rad(c))*math.Pow(math.Sin(rad(d-b)/2), 2)
	return 12742 * math.Asin(math.Min(1, math.Sqrt(h)))
}

// ---------------------------------------------------------------- upkeep

// IndicatorInput is a sourced fact that platform staff record.
type IndicatorInput struct {
	Country     string          `json:"country_code"`
	Region      string          `json:"state_region"`
	City        string          `json:"city"`
	Area        string          `json:"area_label"`
	Indicator   string          `json:"indicator"`
	Value       string          `json:"value"`
	Places      json.RawMessage `json:"places"`
	Source      string          `json:"source_name"`
	Reference   string          `json:"source_reference"`
	ObservedOn  string          `json:"observed_on"`
	ValidUntil  *string         `json:"valid_until"`
	Coverage    string          `json:"coverage"`
	Confidence  string          `json:"confidence"`
	Limitations string          `json:"limitations"`
}

func (s *Service) recordIndicator(w http.ResponseWriter, r *http.Request) {
	var in IndicatorInput
	s.RT.Command(w, r, "market.area-indicator.record", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		staff := domainkit.ActorID(ctx)
		if staff.IsZero() {
			return domainkit.Change{}, apperrors.PermissionDenied("Name the member of staff.")
		}
		observed, err := time.Parse(time.DateOnly, in.ObservedOn)
		if err != nil || observed.After(s.RT.Now()) || len(in.Country) != 2 || !slices.Contains(Indicators, in.Indicator) || !slices.Contains([]string{"LOW", "MEDIUM", "HIGH"}, in.Confidence) ||
			len(in.Value) < 1 || len(in.Value) > 500 || len(in.Source) < 2 || len(in.Source) > 200 || len(in.Limitations) < 2 || len(in.Limitations) > 1000 || len(in.Coverage) < 2 || len(in.Coverage) > 200 || in.Area != "" && in.City == "" || in.City != "" && in.Region == "" {
			return domainkit.Change{}, apperrors.InvalidRequest("A fact needs its area, source, date, coverage, confidence and limitations.")
		}
		if len(in.Places) == 0 {
			in.Places = json.RawMessage(`[]`)
		}
		var places []struct {
			Name string  `json:"name"`
			KM   float64 `json:"distance_km"`
		}
		if json.Unmarshal(in.Places, &places) != nil || len(places) > 50 {
			return domainkit.Change{}, bad("places", "places is a list of up to 50 names with a distance.")
		}
		id := ids.New()
		_, err = tx.Exec(ctx, `INSERT INTO market_area_indicators(id,country_code,state_region,city,area_label,indicator,value,places,source_name,source_reference,observed_on,valid_until,coverage,confidence,limitations,recorded_by) VALUES($1,upper($2),$3,$4,$5,$6,$7,$8,$9,$10,$11::text::date,$12::text::date,$13,$14,$15,$16)`,
			id, in.Country, in.Region, in.City, in.Area, in.Indicator, in.Value, in.Places, in.Source, in.Reference, in.ObservedOn, in.ValidUntil, in.Coverage, in.Confidence, in.Limitations, staff)
		return domainkit.Change{Status: http.StatusCreated, Body: map[string]any{"id": id}, Audit: &audit.Event{Action: "market.area_indicator.recorded", TargetType: "area_indicator", TargetID: id, Metadata: map[string]any{"indicator": in.Indicator, "source": in.Source}}}, err
	})
}

// ReasonInput explains a decision.
type ReasonInput struct {
	Reason string `json:"reason" schema:"required,min=5,max=500"`
}

func (s *Service) withdrawIndicator(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in ReasonInput
	s.RT.Command(w, r, "market.area-indicator.withdraw", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if len(in.Reason) < 5 || len(in.Reason) > 500 {
			return domainkit.Change{}, apperrors.InvalidRequest("Say why the fact is withdrawn.")
		}
		tag, err := tx.Exec(ctx, `UPDATE market_area_indicators SET withdrawn_at=now() WHERE id=$1 AND withdrawn_at IS NULL`, id)
		if err == nil && tag.RowsAffected() == 0 {
			err = apperrors.NotFound("NOT_FOUND", "This does not exist.")
		}
		return domainkit.Change{Body: map[string]any{"id": id, "withdrawn": true}, Audit: &audit.Event{Action: "market.area_indicator.withdrawn", TargetType: "area_indicator", TargetID: id, Metadata: map[string]any{"reason": in.Reason}}}, err
	})
}

func (s *Service) listIndicators(w http.ResponseWriter, r *http.Request) {
	rows, err := s.RT.Pool.Query(r.Context(), `SELECT to_jsonb(x) FROM market_area_indicators x WHERE ($1='' OR lower(city)=lower($1)) ORDER BY id DESC LIMIT 200`, r.URL.Query().Get("city"))
	out := []json.RawMessage{}
	if err == nil {
		out, err = pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	}
	if out == nil {
		out = []json.RawMessage{}
	}
	s.reply(w, r, map[string]any{"items": out}, err)
}
