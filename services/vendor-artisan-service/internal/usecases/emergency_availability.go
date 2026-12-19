package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type dispatchWindow struct {
	Centre   *domainkit.DispatchArea `json:"centre,omitempty"`
	Radius   int                     `json:"radius_km,omitempty"`
	Service  ids.ID                  `json:"service_id"`
	Revision int64                   `json:"service_version"`
	Expected *int64                  `json:"expected_version"`
	State    string                  `json:"state"`
	Regions  []string                `json:"regions,omitempty"`
	Start    *time.Time              `json:"starts_at,omitempty"`
	End      *time.Time              `json:"ends_at,omitempty"`
}

func (d dispatchWindow) valid(o offering, now time.Time) bool {
	if d.Expected == nil || *d.Expected < 0 || d.Revision != o.Version {
		return false
	}
	if d.Centre != nil || d.Radius != 0 {
		if d.State != "AVAILABLE" || !d.Centre.Valid() || d.Radius < 1 || d.Radius > 500 {
			return false
		}
	}
	if d.State == "PAUSED" {
		return len(d.Regions) == 0 && d.Start == nil && d.End == nil
	}
	if d.State != "AVAILABLE" || o.State != "PUBLISHED" || len(d.Regions) == 0 || len(d.Regions) > 50 || d.Start == nil || d.End == nil ||
		!d.End.After(now) || !d.End.After(*d.Start) || d.End.Sub(*d.Start) > 7*24*time.Hour || d.Start.After(now.Add(7*24*time.Hour)) {
		return false
	}
	for i, area := range d.Regions {
		if !slices.Contains(o.Areas, area) || slices.Contains(d.Regions[:i], area) {
			return false
		}
	}
	return true
}

func dispatchStatus(ctx context.Context, db querier, id ids.ID) (json.RawMessage, error) {
	var result json.RawMessage
	e := db.QueryRow(ctx, `SELECT jsonb_build_object('service_id',s.id,'service_version',s.version,
 'version',coalesce(d.version,0),'state',CASE WHEN d.version IS NULL THEN 'LISTING'
 WHEN d.service_version<>s.version THEN 'STALE' WHEN d.state='PAUSED' THEN 'PAUSED'
 WHEN d.starts_at>now() THEN 'SCHEDULED' WHEN d.ends_at<=now() THEN 'EXPIRED' ELSE 'AVAILABLE' END,
 'centre',CASE WHEN d.radius_km IS NOT NULL THEN jsonb_build_object('lat_e1',d.centre_lat_e1,'lon_e1',d.centre_lon_e1) END,
 'radius_km',d.radius_km,'regions',d.regions,'starts_at',d.starts_at,'ends_at',d.ends_at,'publication_state',s.state)
 FROM artisan_services s LEFT JOIN artisan_dispatch_current d ON d.service_id=s.id WHERE s.id=$1`, id).Scan(&result)
	return result, e
}

func dispatchOffering(ctx context.Context, db querier, id ids.ID, lock bool) (offering, error) {
	query := ownOffering + " AND s.id=$2"
	if lock {
		query += " FOR UPDATE OF s FOR SHARE OF m"
	}
	o, e := scanOffering(db.QueryRow(ctx, query, domainkit.ActorID(ctx), id))
	if e == nil && (o.Mode != "EMERGENCY" || o.Model != "CALLOUT" || string(o.Attributes["emergency_available"]) != "true") {
		return o, missingService()
	}
	return o, e
}

func (s *svc) readDispatch(w http.ResponseWriter, r *http.Request) {
	id, e := ids.ParseV7(r.URL.Query().Get("service_id"))
	if e != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose an emergency service."))
		return
	}
	ctx := r.Context()
	if _, e = dispatchOffering(ctx, s.rt.Pool, id, false); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	status, e := dispatchStatus(ctx, s.rt.Pool, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, status)
}

func (s *svc) setDispatch(w http.ResponseWriter, r *http.Request) {
	var d dispatchWindow
	s.rt.Command(w, r, "service.dispatch", &d, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		o, e := dispatchOffering(ctx, tx, d.Service, true)
		if e != nil {
			return domainkit.Change{}, e
		}
		if d.Revision != o.Version {
			return domainkit.Change{}, changedService()
		}
		if !d.valid(o, s.rt.Now()) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose PAUSED or a window of up to seven days within the approved service areas.")
		}
		next := *d.Expected + 1
		var lat, lon *int
		if d.Centre != nil {
			lat, lon = d.Centre.Latitude, d.Centre.Longitude
		}
		tag, e := tx.Exec(ctx, `INSERT INTO artisan_dispatch_windows(service_id,service_version,version,created_by,state,regions,starts_at,ends_at,centre_lat_e1,centre_lon_e1,radius_km)
 SELECT $1,$2,$3,$4,$5,coalesce($6::text[],'{}'),$7,$8,$10,$11,nullif($12::integer,0) WHERE $9::bigint=coalesce((SELECT version FROM artisan_dispatch_current WHERE service_id=$1),0)`,
			d.Service, d.Revision, next, domainkit.ActorID(ctx), d.State, d.Regions, d.Start, d.End, *d.Expected, lat, lon, d.Radius)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, changedService()
		}
		status, e := dispatchStatus(ctx, tx, d.Service)
		if e != nil {
			return domainkit.Change{}, e
		}
		e = s.emit(ctx, tx, "artisan.emergency.availability.v1", "service_offering", d.Service, map[string]any{"id": d.Service, "version": next, "state": d.State})
		return domainkit.Change{Body: status, Audit: &audit.Event{Action: "service.dispatch", TargetType: "service", TargetID: d.Service}}, e
	})
}

// Call only after locking the listing. An explicit timed control supersedes
// the original listing opt-in, even after expiry or a new listing revision.
func requireDispatch(ctx context.Context, tx pgx.Tx, d domainkit.JobDemand, through *time.Time) error {
	if d.Urgent == nil {
		return nil
	}
	var lat, lon *int
	if area := d.Urgent.Area; area != nil {
		if !area.Valid() {
			return changedService()
		}
		lat, lon = area.Latitude, area.Longitude
	}
	var open bool
	e := tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM artisan_dispatch_current WHERE service_id=$1 AND
 (service_version<>$2 OR state<>'AVAILABLE' OR NOT ($3=ANY(regions)) OR starts_at>clock_timestamp() OR ends_at<=clock_timestamp() OR ends_at<$4::timestamptz
 OR (radius_km IS NOT NULL AND ($5::integer IS NULL OR artisan_area_metres(centre_lat_e1,centre_lon_e1,$5,$6)>radius_km*1000))))`,
		d.Service, d.Revision, d.Region, through, lat, lon).Scan(&open)
	if e == nil && !open {
		return changedService()
	}
	return e
}
