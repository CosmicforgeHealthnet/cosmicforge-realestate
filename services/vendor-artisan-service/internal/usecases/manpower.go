package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func manpowerPath(r *http.Request) bool { return strings.Contains(r.URL.Path, "/artisan/manpower/") }

// A labour offer is the current trade listing, never a second version that can
// bypass publication review. Preserve both the legacy and current field names.
const manpowerListing = `coalesce((v.payload->'attributes'->>'headcount')::int,(v.payload->'attributes'->>'crew_size')::int,0) BETWEEN 1 AND 20`

func workforceOffer(in offeringDraft) bool {
	for _, k := range []string{"headcount", "crew_size"} {
		var n int
		if json.Unmarshal(in.Attributes[k], &n) == nil && n >= 1 && n <= 20 {
			return true
		}
	}
	return false
}

// Only the supervising owner can plan a named roster. This read is advisory.
// Reservation must recheck the shift, identity and licence under the writer's locks.
func (s *svc) workforceAvailability(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	workspace, err := ids.ParseV7(q.Get("workspace_id"))
	from, a := time.Parse(time.RFC3339, q.Get("from"))
	until, b := time.Parse(time.RFC3339, q.Get("until"))
	category, region := q.Get("category_key"), q.Get("region")
	if err != nil || a != nil || b != nil || !from.Before(until) || until.Sub(from) > 24*time.Hour || !until.After(s.rt.Now()) || !regionRE.MatchString(region) || category == "" || len(category) > 250 {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Specify a workspace, trade, region and an upcoming shift window of up to 24 hours."))
		return
	}
	actor := domainkit.ActorID(ctx)
	if err = businessOwner(ctx, s.rt.Pool, workspace, actor); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	rows, err := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('shift_id',sh.id,'worker_name',q.worker_name,'starts_at',sh.starts_at,'ends_at',sh.ends_at)`+shiftFrom+`
 WHERE g.workspace_id=$1 AND g.invited_by=$2 AND sh.region=$3 AND q.category_key=$4
 AND sh.starts_at<=$5 AND sh.ends_at>=$6 AND v.expires_at>$6
 AND NOT EXISTS(SELECT FROM artisan_crew_assignments ca JOIN artisan_service_bookings b ON b.id=ca.booking_id AND b.slot_id=ca.slot_id AND (b.state='CONFIRMED' OR b.state='HELD' AND b.expires_at>clock_timestamp())
 JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE ca.shift_id=sh.id AND ca.released_at IS NULL AND t.starts_at<$6 AND t.ends_at>$5)
 ORDER BY sh.starts_at,sh.id LIMIT 201`, workspace, actor, region, category, from, until)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, 200, map[string]any{"items": list[:min(len(list), 200)], "truncated": len(list) > 200})
}

// A replacement identifies an existing active assignment. Require all other
// positions to remain staffed and the outgoing member to leave the roster.
func checkReplacement(ctx context.Context, tx pgx.Tx, id, slot, outgoing ids.ID, shifts []ids.ID) error {
	var ok bool
	err := tx.QueryRow(ctx, `SELECT count(*)=cardinality($4::uuid[]) AND
 count(*) FILTER(WHERE ca.id=$3 AND ca.shift_id<>ALL($4::uuid[]))=1 AND
 count(*) FILTER(WHERE ca.id<>$3 AND ca.shift_id<>ALL($4::uuid[]))=0
 FROM artisan_crew_assignments ca WHERE ca.booking_id=$1 AND ca.slot_id=$2 AND ca.released_at IS NULL`, id, slot, outgoing, shifts).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return visitChanged()
	}
	return nil
}
