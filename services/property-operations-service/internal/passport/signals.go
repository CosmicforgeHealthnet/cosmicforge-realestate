package passport

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// Signals compares the property with everything both registries hold: the
// same parcel or title reference, the same address, a boundary that crosses
// another one, an open ownership conflict or dispute.
func Signals(ctx context.Context, q database.Querier, p Property) ([]Signal, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT code,other_source,other_property FROM property_operations.property_signals($1,$2) ORDER BY 1,2,3 LIMIT 50`, p.Source, p.ID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Signal])
	if err != nil {
		return nil, err
	}
	crossing, err := overlaps(ctx, q, p)
	return append(append([]Signal{}, out...), crossing...), err
}

type point [2]float64

// overlaps finds parcels whose drawn boundary shares ground with this one.
// Boxes are compared in the database, outlines here.
func overlaps(ctx context.Context, q database.Querier, p Property) ([]Signal, error) {
	var known bool
	if err := q.QueryRow(ctx, `SELECT to_regclass('po_owner.land_parcels') IS NOT NULL`).Scan(&known); err != nil || !known || p.Source != platform.DomainIndividualOwner {
		return nil, err
	}
	rows, err := q.Query(ctx, `WITH shape AS (
 SELECT l.property_id,l.boundary_geojson AS g,min(c.x) AS x0,max(c.x) AS x1,min(c.y) AS y0,max(c.y) AS y1 FROM po_owner.land_parcels l
 CROSS JOIN LATERAL (SELECT (v->>0)::float8 AS x,(v->>1)::float8 AS y FROM jsonb_path_query(l.boundary_geojson,'strict $.coordinates.**{1 to 4} ? (@.type()=="array" && @[0].type()=="number")') v) c
 WHERE l.status='ACTIVE' AND l.boundary_geojson IS NOT NULL GROUP BY l.id
) SELECT a.property_id=$1,a.property_id,a.g FROM shape a WHERE a.property_id=$1 OR EXISTS (SELECT 1 FROM shape b WHERE b.property_id=$1 AND a.x0<b.x1 AND a.x1>b.x0 AND a.y0<b.y1 AND a.y1>b.y0) ORDER BY 1 DESC,2 LIMIT 200`, p.ID)
	if err != nil {
		return nil, err
	}
	type shape struct {
		Own      bool
		Property ids.ID
		Outline  json.RawMessage
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[shape])
	if err != nil {
		return nil, err
	}
	var own [][]point
	var out []Signal
	seen := map[ids.ID]bool{}
	for _, s := range list {
		rings := outlines(s.Outline)
		if s.Own {
			own = append(own, rings...)
			continue
		}
		for _, a := range own {
			for _, b := range rings {
				if !seen[s.Property] && cross(a, b) {
					seen[s.Property] = true
					out = append(out, Signal{"BOUNDARY_OVERLAP", string(platform.DomainIndividualOwner), s.Property})
				}
			}
		}
	}
	return out, nil
}

// outlines reads the outer rings of a GeoJSON polygon or multipolygon.
func outlines(raw json.RawMessage) [][]point {
	var g struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}
	if json.Unmarshal(raw, &g) != nil {
		return nil
	}
	var many [][][]point
	if g.Type == "Polygon" {
		var one [][]point
		if json.Unmarshal(g.Coordinates, &one) != nil {
			return nil
		}
		many = [][][]point{one}
	} else if json.Unmarshal(g.Coordinates, &many) != nil {
		return nil
	}
	var out [][]point
	for _, polygon := range many {
		if len(polygon) > 0 && len(polygon[0]) >= 4 {
			out = append(out, polygon[0])
		}
	}
	return out
}

// cross reports whether two outlines share ground. Neighbours that only
// share an edge or a corner do not.
func cross(a, b []point) bool {
	side := func(p, q, r point) float64 { return (q[0]-p[0])*(r[1]-p[1]) - (q[1]-p[1])*(r[0]-p[0]) }
	const tiny = 1e-13 // well below a square centimetre in degrees
	for i := 0; i+1 < len(a); i++ {
		for j := 0; j+1 < len(b); j++ {
			d1, d2 := side(a[i], a[i+1], b[j]), side(a[i], a[i+1], b[j+1])
			d3, d4 := side(b[j], b[j+1], a[i]), side(b[j], b[j+1], a[i+1])
			if math.Min(math.Abs(d1), math.Abs(d2)) > tiny && math.Min(math.Abs(d3), math.Abs(d4)) > tiny && (d1 > 0) != (d2 > 0) && (d3 > 0) != (d4 > 0) {
				return true
			}
		}
	}
	return inside(middle(a), b) || inside(middle(b), a)
}

func middle(a []point) point {
	var m point
	for _, p := range a[:len(a)-1] {
		m[0] += p[0] / float64(len(a)-1)
		m[1] += p[1] / float64(len(a)-1)
	}
	return m
}

func inside(p point, ring []point) bool {
	in := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		if (ring[i][1] > p[1]) != (ring[j][1] > p[1]) && p[0] < (ring[j][0]-ring[i][0])*(p[1]-ring[i][1])/(ring[j][1]-ring[i][1])+ring[i][0] {
			in = !in
		}
	}
	return in
}

// findings opens one case per kind of match for the platform to look at. It
// holds nothing by itself: a false claim must not take a true listing down.
func findings(ctx context.Context, tx pgx.Tx, p Property, signals []Signal, now time.Time) error {
	kinds := map[string]string{"SAME_PARCEL": "DUPLICATE_PROPERTY", "SAME_ADDRESS": "DUPLICATE_PROPERTY", "BOUNDARY_OVERLAP": "BOUNDARY_OVERLAP", "OWNERSHIP_CONFLICT": "FALSE_OWNERSHIP"}
	found := map[string][]Signal{}
	for _, s := range signals {
		if k := kinds[s.Code]; k != "" {
			found[k] = append(found[k], s)
		}
	}
	for category, list := range found {
		if _, err := tx.Exec(ctx, `INSERT INTO property_operations.risk_cases(id,source_domain,property_id,category,state,opened_by,statement,detail,created_at,updated_at) VALUES($1,$2,$3,$4,'OPEN','SYSTEM','The registries of the platform hold a record that matches this property.',$5,$6,$6)
 ON CONFLICT (source_domain,property_id,category) WHERE opened_by='SYSTEM' AND state NOT IN ('CLEARED','CONFIRMED') DO UPDATE SET detail=excluded.detail,updated_at=excluded.updated_at`, ids.New(), p.Source, p.ID, category, map[string]any{"signals": list}, now); err != nil {
			return err
		}
	}
	return nil
}
