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

// Never cache access instructions on a command receipt. Revalidate the
// current assignment, signed qualification and customer access grant.
func (s *svc) jobAccess(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	proof, e := s.fieldProof(ctx, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out struct {
		Booking ids.ID `json:"booking_id"`
		Version int64  `json:"version"`
		Access  string `json:"access_requirements"`
	}
	e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		f, e := proof.lock(ctx, tx, id)
		if e != nil {
			return e
		}
		if !f.Lead {
			return missingBooking()
		}
		e = tx.QueryRow(ctx, `SELECT b.id,b.version,j.demand->>'access_requirements'
 FROM artisan_service_bookings b JOIN artisan_job_requests j ON j.booking_id=b.id AND j.state='ACCEPTED'
 JOIN artisan_service_slots t ON t.id=b.slot_id
 WHERE b.id=$1 AND b.state='CONFIRMED' AND b.accepted_at IS NOT NULL AND t.starts_at<=clock_timestamp()
 AND t.ends_at>clock_timestamp() AND t.closed_at IS NULL AND j.demand ? 'access_requirements'
 AND (b.visit_state IN ('CHECKED_IN','WORKING') OR (b.visit_state='SCHEDULED' AND EXISTS(
 SELECT FROM artisan_visit_codes v WHERE v.booking_id=b.id AND v.used_at IS NULL AND v.revoked_at IS NULL AND v.expires_at>clock_timestamp())))`, id).Scan(&out.Booking, &out.Version, &out.Access)
		if errors.Is(e, pgx.ErrNoRows) {
			return missingBooking()
		}
		return e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, out)
}
