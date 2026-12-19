package usecases

import (
	"context"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// A quote digest still authenticates the complete buyer snapshot. The
// Provider inbox and historical booking views omit its private instructions.
func omitJobAccess(j *domainkit.JobRequest) {
	j.Demand.Access = ""
	for i := range j.Quotes {
		j.Quotes[i].Demand.Access = ""
	}
}

type privateJobAccess struct {
	ContactRole string   `json:"contact_role,omitempty"`
	Booking     ids.ID   `json:"booking_id"`
	Version     int64    `json:"version"`
	Access      string   `json:"access_requirements"`
	Serial      string   `json:"asset_serial,omitempty"`
	Buyer       ids.ID   `json:"-"`
	Media       []ids.ID `json:"-"`
}

// Never cache access instructions on a command receipt. Revalidate the
// current assignment, signed qualification and customer access grant.
func (s *svc) jobAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	out, e := s.currentJobAccess(r.Context(), id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}

func (s *svc) currentJobAccess(ctx context.Context, id ids.ID) (privateJobAccess, error) {
	var out privateJobAccess
	proof, e := s.fieldProof(ctx, id)
	if e != nil {
		return out, e
	}
	e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		f, e := proof.lock(ctx, tx, id)
		if e != nil {
			return e
		}
		if !f.Lead {
			return missingBooking()
		}
		e = tx.QueryRow(ctx, `SELECT b.id,b.version,coalesce(live.entry_directions,j.demand->>'access_requirements'),coalesce(live.contact_role,''),b.buyer_ref,coalesce(vt.asset_serial,''),
 ARRAY(SELECT vf.media_id FROM artisan_job_triage_files vf WHERE vf.request_id=vt.request_id ORDER BY vf.file_index)
 FROM artisan_service_bookings b JOIN artisan_job_requests j ON j.booking_id=b.id AND j.state='ACCEPTED'
 JOIN artisan_service_slots t ON t.id=b.slot_id
 LEFT JOIN artisan_visit_codes live ON live.booking_id=b.id AND b.visit_state='SCHEDULED'
 AND live.used_at IS NULL AND live.revoked_at IS NULL AND live.expires_at>clock_timestamp()
 LEFT JOIN artisan_job_triage vt ON vt.request_id=j.id AND vt.share_with_lead AND vt.digest=j.demand->'triage_summary'->>'digest' AND b.buyer_ref=j.buyer_ref
 WHERE b.id=$1 AND b.state='CONFIRMED' AND b.accepted_at IS NOT NULL AND t.starts_at<=clock_timestamp()
 AND t.ends_at>clock_timestamp() AND t.closed_at IS NULL AND j.demand ? 'access_requirements'
 AND (b.visit_state IN ('CHECKED_IN','WORKING') OR live.booking_id IS NOT NULL)`, id).Scan(&out.Booking, &out.Version, &out.Access, &out.ContactRole, &out.Buyer, &out.Serial, &out.Media)
		if errors.Is(e, pgx.ErrNoRows) {
			return missingBooking()
		}
		return e
	})
	return out, e
}

// Reads stop at expiry even if this bounded cleanup batch is delayed.
func (s *svc) expireEntryDirections(ctx context.Context) error {
	_, e := s.rt.Pool.Exec(ctx, `WITH due AS (SELECT digest FROM artisan_visit_codes
 WHERE entry_directions IS NOT NULL AND expires_at<=now() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED)
 UPDATE artisan_visit_codes c SET entry_directions=NULL,contact_role=NULL FROM due WHERE c.digest=due.digest`)
	return e
}
