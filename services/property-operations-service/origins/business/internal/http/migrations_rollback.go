package businesshttp

import (
	"context"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/reservations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/revenue"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// guestCommandFor binds an imported reservation to its imported guest via
// the legacy identity link, or records only an opaque legacy reference.
func guestCommandFor(guest *ids.ID, system, guestSource, fallback string) reservations.GuestCommand {
	if guest != nil {
		return reservations.GuestCommand{GuestID: guest, SourceKind: "LEGACY", SourceReference: system + ":" + guestSource, IsPrimary: true}
	}
	if len(fallback) > 300 {
		fallback = fallback[:300]
	}
	return reservations.GuestCommand{SourceKind: "LEGACY", SourceReference: fallback, IsPrimary: true}
}

// reservationsCreateForMigration builds the canonical reservation command for
// an active/future legacy booking: source LEGACY, CONFIRMED under the legacy
// guarantee responsibility (financial state APPROVED_GUARANTEE, never paid),
// holding exactly the quoted stock through the normal hold/commit path.
func reservationsCreateForMigration(j migrationJob, q revenue.QuoteSnapshot, guest reservations.GuestCommand, responsibility, source string, job *ids.ID) reservations.Create {
	reference := "legacy:" + j.system + ":" + source
	if len(reference) > 300 {
		reference = reference[:300]
	}
	return reservations.Create{PropertyID: j.property, Source: "LEGACY", Channel: "", SourceReference: reference, State: "CONFIRMED", PaymentResponsibility: responsibility,
		Rooms:          []reservations.RoomCommand{{ProductID: q.ProductID, QuoteID: q.QuoteID, ProductVersion: q.ProductVersion, PoolVersion: q.PoolVersion, DateFrom: q.DateFrom, DateTo: q.DateTo, Quantity: q.Quantity}},
		Guests:         []reservations.GuestCommand{guest},
		Reason:         "Assisted migration of legacy booking " + truncate(reference, 200),
		MigrationJobID: job}
}

// migrationRollback compensates a job's created records in reverse order.
// Every compensation is the safe inverse through the owning path; anything
// changed since import or still referenced is ROLLBACK_BLOCKED (audited)
// rather than forced.
func (h *Handler) migrationRollback(w http.ResponseWriter, r *http.Request) {
	var in MigrationControl
	if !decode(w, r, &in) {
		return
	}
	_, j, err := h.migrationTarget(r, "imports:write", true)
	if err != nil {
		reply(w, r, 0, nil, err)
		return
	}
	if in.Version < 1 || !validStaffReason(in.Reason) {
		reply(w, r, 0, nil, apperrors.InvalidRequest("Current job version and reason required."))
		return
	}
	h.execute(w, r, "migration:rollback:"+j.id.String(), in, "imports:write", "PROPERTY", j.property, true, func(ctx context.Context, tx pgx.Tx) (int, any, error) {
		t, _, err := h.authorize(ctx, tx, "imports:write", "PROPERTY", j.property, true)
		if err != nil {
			return 0, nil, err
		}
		capability := migrationCapability[j.family]
		if j.family == MigrationActiveReservations {
			capability = "reservations:cancel"
		}
		if _, _, err = h.authorize(ctx, tx, capability, "PROPERTY", j.property, true); err != nil {
			return 0, nil, err
		}
		current, err := loadMigration(ctx, tx, t.Organisation, j.id, true)
		if err != nil {
			return 0, nil, err
		}
		if current.version != in.Version {
			return 0, nil, apperrors.Conflict("VERSION_CONFLICT", "Migration job version changed.")
		}
		if current.status != "COMPLETED" && current.status != "COMPLETED_WITH_ERRORS" && current.status != "PAUSED" && current.status != "CANCELLED" {
			return 0, nil, apperrors.Conflict("MIGRATION_STATE_CONFLICT", "Pause or finish the migration before rolling it back.")
		}
		if _, err = tx.Exec(ctx, `SELECT set_config('business.migration_rollback','on',true)`); err != nil {
			return 0, nil, err
		}
		rows, err := tx.Query(ctx, `SELECT row_number,source_id,target_id,coalesce(target_version,0) FROM migration_records WHERE job_id=$1 AND status='ACCEPTED' ORDER BY row_number DESC`, j.id)
		if err != nil {
			return 0, nil, err
		}
		type accepted struct {
			number  int
			source  string
			target  ids.ID
			version int64
		}
		items := []accepted{}
		for rows.Next() {
			var a accepted
			if err = rows.Scan(&a.number, &a.source, &a.target, &a.version); err != nil {
				rows.Close()
				return 0, nil, err
			}
			items = append(items, a)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return 0, nil, err
		}
		reason := "Migration rollback " + j.id.String() + ": " + in.Reason
		rolled, blocked := 0, 0
		for _, a := range items {
			sp, e := tx.Begin(ctx)
			if e != nil {
				return 0, nil, e
			}
			code, e := h.compensateMigrationRow(ctx, sp, t, current, a.target, a.version, truncate(reason, 1000))
			if e != nil {
				code = migrationErrorCode(e)
			}
			if code != "" {
				if rb := sp.Rollback(ctx); rb != nil {
					return 0, nil, rb
				}
				blocked++
				if _, e = tx.Exec(ctx, `UPDATE migration_records SET status='ROLLBACK_BLOCKED',error_code=$3,updated_at=now() WHERE job_id=$1 AND row_number=$2`, j.id, a.number, code); e != nil {
					return 0, nil, e
				}
				if _, e = tx.Exec(ctx, `INSERT INTO migration_errors(id,organisation_id,job_id,row_number,phase,code) VALUES($1,$2,$3,$4,'ROLLBACK',$5)`, ids.New(), t.Organisation, j.id, a.number, code); e != nil {
					return 0, nil, e
				}
				continue
			}
			if _, e = sp.Exec(ctx, `UPDATE migration_source_keys SET rolled_back_at=now(),updated_at=now() WHERE organisation_id=$1 AND family=$2 AND source_system=$3 AND source_id=$4 AND job_id=$5`, t.Organisation, j.family, j.system, a.source, j.id); e != nil {
				_ = sp.Rollback(ctx)
				return 0, nil, e
			}
			if _, e = sp.Exec(ctx, `UPDATE migration_records SET status='ROLLED_BACK',updated_at=now() WHERE job_id=$1 AND row_number=$2`, j.id, a.number); e != nil {
				_ = sp.Rollback(ctx)
				return 0, nil, e
			}
			if e = sp.Commit(ctx); e != nil {
				return 0, nil, e
			}
			rolled++
		}
		if _, err = tx.Exec(ctx, `UPDATE migration_jobs SET status='ROLLED_BACK',lease_owner=NULL,lease_expires_at=NULL,version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, t.Organisation, j.id); err != nil {
			return 0, nil, err
		}
		if err = h.commercialCommit(ctx, tx, t, j.property, j.id, "migration_job", "MIGRATION_ROLLED_BACK", "", current.version+1, map[string]any{"reason": in.Reason, "rolled_back": rolled, "rollback_blocked": blocked}); err != nil {
			return 0, nil, err
		}
		current.status = "ROLLED_BACK"
		out, err := migrationReconciliation(ctx, tx, t.Organisation, current)
		return 200, out, err
	})
}

// compensateMigrationRow returns a blocking code (no error) when the safe
// inverse is not available.
func (h *Handler) compensateMigrationRow(ctx context.Context, tx pgx.Tx, t tenant, j migrationJob, target ids.ID, version int64, reason string) (string, error) {
	switch j.family {
	case MigrationGuestHistory:
		var state string
		var current int64
		var referenced bool
		if e := tx.QueryRow(ctx, `SELECT state,version FROM guest_profiles WHERE organisation_id=$1 AND id=$2 FOR UPDATE`, t.Organisation, target).Scan(&state, &current); e != nil {
			return "", e
		}
		if state != "ACTIVE" || current != version {
			return "GUEST_CHANGED_SINCE_IMPORT", nil
		}
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM reservation_guests WHERE organisation_id=$1 AND guest_id=$2) OR EXISTS(SELECT 1 FROM migration_history_records WHERE organisation_id=$1 AND guest_id=$2)`, t.Organisation, target).Scan(&referenced); e != nil {
			return "", e
		}
		if referenced {
			return "GUEST_REFERENCED", nil
		}
		if _, e := tx.Exec(ctx, `UPDATE guest_profiles SET state='ARCHIVED',version=version+1,updated_at=now() WHERE organisation_id=$1 AND id=$2`, t.Organisation, target); e != nil {
			return "", e
		}
		if _, e := tx.Exec(ctx, `UPDATE guest_identity_links SET state='REVOKED',version=version+1,updated_at=now() WHERE organisation_id=$1 AND guest_id=$2 AND source_kind='LEGACY' AND state='ACTIVE'`, t.Organisation, target); e != nil {
			return "", e
		}
		return "", h.crmGuestCommit(ctx, tx, t, j.property, target, target, "guest_profile", version+1, "GUEST_MIGRATION_ROLLED_BACK", map[string]any{"state": "ARCHIVED", "migration_job_id": j.id, "reason": reason})
	case MigrationActiveReservations:
		v, e := reservations.Get(ctx, tx, t.Organisation, target)
		if e != nil {
			return "", e
		}
		if v.Version != version || v.State != "CONFIRMED" || v.AllocationState != "ACTIVE" {
			return "RESERVATION_CHANGED_SINCE_IMPORT", nil
		}
		rooms, e := reservations.Rooms(ctx, tx, t.Organisation, v.ID, true)
		if e != nil {
			return "", e
		}
		zone := v.PolicySnapshot.AcceptanceTimezone
		loc, e := time.LoadLocation(zone)
		if e != nil {
			return "", e
		}
		now := h.Auth.Service.Now()
		for _, room := range rooms {
			arrival, e := time.ParseInLocation("2006-01-02 15:04", room.DateFrom+" "+v.PolicySnapshot.CheckInLocal, loc)
			if e != nil {
				return "", e
			}
			// Inside the penalty window a cancellation would assess a fee:
			// that is an operational decision, not a migration compensation.
			if v.PolicySnapshot.CancellationPenaltyBPS > 0 && !now.Before(arrival.Add(-time.Duration(v.PolicySnapshot.CancellationHours)*time.Hour)) {
				return "RESERVATION_IN_CANCELLATION_PENALTY_WINDOW", nil
			}
		}
		event, e := h.executeReservationRelease(ctx, tx, t, v, reservations.Command{Version: v.Version, Reason: reason}, "CANCELLED", false)
		if e != nil {
			return "", e
		}
		next, e := reservations.Get(ctx, tx, t.Organisation, v.ID)
		if e != nil {
			return "", e
		}
		return "", h.reservationCommit(ctx, tx, t, next, "CANCELLED", event, reason, map[string]any{"migration_job_id": j.id, "compensation": "MIGRATION_ROLLBACK"})
	}
	var referenced bool
	if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM migration_history_records WHERE organisation_id=$1 AND linked_record_id=$2)`, t.Organisation, target).Scan(&referenced); e != nil {
		return "", e
	}
	if referenced {
		return "HISTORY_RECORD_REFERENCED", nil
	}
	tag, e := tx.Exec(ctx, `DELETE FROM migration_history_records WHERE organisation_id=$1 AND id=$2 AND job_id=$3`, t.Organisation, target, j.id)
	if e != nil {
		return "", e
	}
	if tag.RowsAffected() != 1 {
		return "HISTORY_RECORD_MISSING", nil
	}
	return "", nil
}
