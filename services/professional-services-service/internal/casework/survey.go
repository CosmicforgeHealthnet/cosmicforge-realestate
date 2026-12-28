package casework

import (
	"math/big"
	"regexp"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
)

// SurveyData names the parcel and its coordinate system.
type SurveyData struct {
	ParcelRef    string `json:"parcel_ref" schema:"required,min=2,max=200"`
	PlanNumber   string `json:"plan_number" schema:"max=100"`
	Block        string `json:"block" schema:"max=100"`
	Scheme       string `json:"scheme" schema:"max=200"`
	CRS          string `json:"crs" schema:"required,min=6,max=12"` // a projected system in metres
	DocumentArea string `json:"document_area" schema:"format=decimal"`
	AreaUnit     string `json:"area_unit" schema:"required,enum=SQM|HECTARE|ACRE|SQFT"`
	ToleranceBPS int64  `json:"tolerance_bps" schema:"min=0,max=2000"`
	Confidential bool   `json:"confidential"`
}

// Point is one corner in metres of the case's coordinate system.
type Point struct {
	X      string `json:"x" schema:"required,format=decimal"`
	Y      string `json:"y" schema:"required,format=decimal"`
	Beacon string `json:"beacon" schema:"max=50"`
}

// Geometry is one measured version of the boundary.
type Geometry struct {
	ParcelRef  string  `json:"parcel_ref" schema:"required,min=2,max=200"`
	Points     []Point `json:"points" schema:"required,items=2000"`
	Instrument string  `json:"instrument" schema:"required,enum=RTK_GNSS|TOTAL_STATION|STATIC_GNSS|DEED_PLOT|HANDHELD_GPS"`
	AccuracyMM int     `json:"accuracy_mm" schema:"required,min=1,max=100000"`
	MeasuredAt string  `json:"measured_on" schema:"required,format=date"`
	Source     string  `json:"source" schema:"required,enum=FIELD|PLAN|REGISTRY"`
}

// Feature is an easement, encroachment, overlap or access problem.
type Feature struct {
	Kind       string  `json:"kind" schema:"required,enum=EASEMENT|RIGHT_OF_WAY|ENCROACHMENT|OVERLAP|ACCESS|DISPUTED_BEACON|ACQUISITION"`
	Points     []Point `json:"points" schema:"items=2000"`
	Neighbour  string  `json:"neighbour" schema:"max=200"`
	Severity   string  `json:"severity" schema:"required,enum=LOW|MEDIUM|HIGH|CRITICAL"`
	Detail     string  `json:"detail" schema:"required,min=3,max=2000"`
	Correction string  `json:"correction" schema:"max=2000"`
}

var projected = regexp.MustCompile(`^EPSG:(326(0[1-9]|[1-5][0-9]|60)|327(0[1-9]|[1-5][0-9]|60)|2639[1-3]|2633[1-3]|3857|25832|27700)$`)

type xy struct{ x, y *big.Rat }

func points(list []Point) ([]xy, error) {
	out := make([]xy, 0, len(list))
	limit := core.Whole(20_100_000)
	for _, p := range list {
		x, err := core.Rat(p.X)
		if err != nil {
			return nil, err
		}
		y, err := core.Rat(p.Y)
		if err != nil {
			return nil, err
		}
		if new(big.Rat).Abs(x).Cmp(limit) > 0 || new(big.Rat).Abs(y).Cmp(limit) > 0 {
			return nil, core.Bad("INVALID_GEOMETRY", "A coordinate is outside the coordinate system.")
		}
		out = append(out, xy{x, y})
	}
	if n := len(out); n > 1 && out[0].x.Cmp(out[n-1].x) == 0 && out[0].y.Cmp(out[n-1].y) == 0 {
		out = out[:n-1] // a closed ring repeats its first corner
	}
	return out, nil
}

func cross(a, b, c xy) int {
	l := new(big.Rat).Mul(new(big.Rat).Sub(b.x, a.x), new(big.Rat).Sub(c.y, a.y))
	r := new(big.Rat).Mul(new(big.Rat).Sub(b.y, a.y), new(big.Rat).Sub(c.x, a.x))
	return l.Cmp(r)
}

func within(a, b, p xy) bool {
	between := func(a, b, p *big.Rat) bool {
		if a.Cmp(b) > 0 {
			a, b = b, a
		}
		return a.Cmp(p) <= 0 && p.Cmp(b) <= 0
	}
	return between(a.x, b.x, p.x) && between(a.y, b.y, p.y)
}

func meets(a, b, c, d xy) bool {
	d1, d2, d3, d4 := cross(a, b, c), cross(a, b, d), cross(c, d, a), cross(c, d, b)
	if d1*d2 < 0 && d3*d4 < 0 {
		return true
	}
	return d1 == 0 && within(a, b, c) || d2 == 0 && within(a, b, d) || d3 == 0 && within(c, d, a) || d4 == 0 && within(c, d, b)
}

// polygon checks a simple ring and returns its exact area in square metres.
func polygon(list []Point) (*big.Rat, error) {
	p, err := points(list)
	if err != nil {
		return nil, err
	}
	n := len(p)
	if n < 3 {
		return nil, core.Bad("INVALID_GEOMETRY", "A parcel needs at least three corners.")
	}
	for i := range n {
		for j := i + 1; j < n; j++ {
			if p[i].x.Cmp(p[j].x) == 0 && p[i].y.Cmp(p[j].y) == 0 {
				return nil, core.Bad("INVALID_GEOMETRY", "Corners %d and %d are the same point.", i+1, j+1)
			}
			if j == i+1 || i == 0 && j == n-1 {
				continue
			}
			if meets(p[i], p[i+1], p[j], p[(j+1)%n]) {
				return nil, core.Bad("INVALID_GEOMETRY", "The boundary crosses itself between corners %d and %d.", i+1, j+1)
			}
		}
	}
	sum := new(big.Rat)
	for i := range n {
		q := p[(i+1)%n]
		sum.Add(sum, new(big.Rat).Sub(new(big.Rat).Mul(p[i].x, q.y), new(big.Rat).Mul(q.x, p[i].y)))
	}
	sum.Abs(sum).Quo(sum, core.Whole(2))
	if sum.Sign() == 0 {
		return nil, core.Bad("INVALID_GEOMETRY", "The boundary has no area.")
	}
	return sum, nil
}

// sqm converts an area to square metres with the exact unit definitions.
func sqm(v *big.Rat, unit string) *big.Rat {
	f := map[string]string{"SQM": "1", "HECTARE": "10000", "ACRE": "4046.8564224", "SQFT": "0.09290304"}[unit]
	r, _ := new(big.Rat).SetString(f)
	return r.Mul(r, v)
}

func init() {
	register(discipline{kind: "SURVEY", tag: "Land surveys", reports: []string{"SURVEY_REPORT", "GENERAL_REPORT"}, assess: assessSurvey, routes: func(m *Module) []core.Route {
		return slices.Concat(
			header("SURVEY", "survey", func(_ *core.C, _ engagements.Mandate, d *SurveyData) error {
				if !projected.MatchString(d.CRS) {
					return core.Bad("UNSUPPORTED_CRS", "Use a projected coordinate system in metres, such as EPSG:32631. Latitude and longitude do not give an area.")
				}
				return nil
			}),
			kindOf[Geometry]{kase: "SURVEY", path: "geometry", kind: "GEOMETRY", summary: "a measured boundary", check: func(c *core.C, k Case, g *Geometry) error {
				if g.ParcelRef != into[SurveyData](k.Data).ParcelRef {
					return core.Bad("WRONG_PARCEL", "These coordinates are for another parcel.")
				}
				if _, err := polygon(g.Points); err != nil {
					return err
				}
				return past(c, g.MeasuredAt)
			}}.routes(m),
			kindOf[Feature]{kase: "SURVEY", path: "features", kind: "FEATURE", summary: "an easement, encroachment or access problem", severity: func(v Feature) string { return v.Severity }, check: func(_ *core.C, _ Case, v *Feature) error {
				if len(v.Points) < 3 {
					_, err := points(v.Points)
					return err
				}
				_, err := polygon(v.Points)
				return err
			}}.routes(m),
		)
	}})
}

func assessSurvey(f File) (r Result) {
	d := into[SurveyData](f.Data)
	list, meta := records[Geometry](f, "GEOMETRY")
	out := map[string]any{"crs": d.CRS, "note": "Coordinates show what was measured. They do not prove title."}
	field := -1
	for i, g := range list {
		if g.Source == "FIELD" && g.Instrument != "HANDHELD_GPS" && g.Instrument != "DEED_PLOT" {
			field = i
		}
	}
	if field < 0 {
		r.missing(nil, "FIELD_MEASUREMENT", "Add a boundary measured in the field with a survey instrument.")
	} else {
		id := &meta[field].ID
		if len(meta[field].EvidenceIDs) == 0 {
			r.missing(id, "FIELD_EVIDENCE", "Attach the field book or raw observations.")
		}
		area, err := polygon(list[field].Points)
		if err != nil {
			r.missing(id, "INVALID_GEOMETRY", "The measured boundary is not valid.")
		} else {
			out["area_sqm"], out["corners"], out["geometry_id"] = area.FloatString(3), len(list[field].Points), id
			if stated, err := core.Rat(d.DocumentArea); err == nil && stated.Sign() > 0 {
				want := sqm(stated, d.AreaUnit)
				diff := new(big.Rat).Sub(area, want)
				bps := new(big.Rat).Quo(new(big.Rat).Mul(new(big.Rat).Abs(diff), core.Whole(10000)), want)
				out["document_area_sqm"], out["difference_sqm"], out["difference_bps"] = want.FloatString(3), diff.FloatString(3), bps.FloatString(1)
				if bps.Cmp(core.Whole(d.ToleranceBPS)) > 0 {
					r.adverse(id, "BOUNDARY_DISCREPANCY", "The measured area differs from the document by %s m².", diff.FloatString(1))
				}
			}
		}
	}
	features, meta := records[Feature](f, "FEATURE")
	for i, x := range features {
		if meta[i].State == "OPEN" && x.Kind != "EASEMENT" && x.Kind != "RIGHT_OF_WAY" {
			r.adverse(&meta[i].ID, x.Kind, "%s", x.Detail)
		}
	}
	r.Computed = out
	r.judge("BOUNDARY_CONFIRMED", "BOUNDARY_PROBLEM")
	return r
}
