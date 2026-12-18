package usecases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// One installation may be used on multiple visits. Serialize issuance and
// revocation across bookings without exposing the installation ID to a manager.
func lockFieldDevice(ctx context.Context, tx pgx.Tx, workspace, actor, device ids.ID) error {
	key := "field:" + workspace.String() + ":" + actor.String() + ":" + device.String()
	_, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", key)
	return err
}

func checkFieldDevice(ctx context.Context, db querier, workspace, actor, device ids.ID) error {
	var blocked bool
	err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM artisan_field_device_blocks
 WHERE workspace_id=$1 AND actor_id=$2 AND device_id=$3)`, workspace, actor, device).Scan(&blocked)
	if err == nil && blocked {
		return apperrors.Conflict("DEVICE_REVOKED", "Use a different installation to work offline.")
	}
	return err
}

// CommandWithPre returns stored receipts before running preflight. Check
// assignment and device first so a cached success never bypasses revocation.
// Both mutating paths also lock current authority inside their transaction.
func (s *svc) readFieldDevice(w http.ResponseWriter, r *http.Request, id ids.ID, in any, device *ids.ID) error {
	w.Header().Set("Cache-Control", "private, no-store")
	raw, err := httpx.ReadBody(w, r, 16384)
	if err != nil {
		return err
	}
	if err = httpx.DecodeJSONBytes(raw, in); err != nil {
		return err
	}
	if device.ValidateV7() != nil {
		return apperrors.InvalidRequest("Choose a device identifier.")
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	ctx := r.Context()
	f, err := fieldAccess(ctx, s.rt.Pool, id, false)
	if err != nil {
		return err
	}
	if !f.Lead && f.Assignment == nil {
		return missingBooking()
	}
	if f.Stopped {
		return safetyBlocked()
	}
	return checkFieldDevice(ctx, s.rt.Pool, f.Workspace, domainkit.ActorID(ctx), *device)
}

func (s *svc) revokeFieldDevice(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Grant  ids.ID `json:"grant_id"`
		Reason string `json:"reason"`
	}
	s.rt.Command(w, r, "field.device_revoke", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if input.Grant.ValidateV7() != nil || !slices.Contains([]string{"LOST", "STOLEN", "RETIRED"}, input.Reason) {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a grant and a device revocation reason.")
		}
		actor := domainkit.ActorID(ctx)
		var worker, device, workspace ids.ID
		// A grant's holder can report a lost device even after a visit ends.
		e := tx.QueryRow(ctx, `SELECT g.actor_id,g.device_id,s.workspace_id FROM artisan_field_grants g
 JOIN artisan_service_slots t ON t.id=g.slot_id JOIN artisan_services s ON s.id=t.service_id
 JOIN artisan_service_bookings b ON b.id=g.booking_id
 WHERE g.id=$1 AND g.booking_id=$2 AND (g.actor_id=$3 OR t.worker_id=$3) FOR UPDATE OF b`, input.Grant, id, actor).Scan(&worker, &device, &workspace)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, missingBooking()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if actor != worker {
			if e = requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
		}
		if e = lockFieldDevice(ctx, tx, workspace, worker, device); e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO artisan_field_device_blocks(workspace_id,actor_id,device_id,grant_id,blocked_by,reason)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, workspace, worker, device, input.Grant, actor, input.Reason)
		receipt := domainkit.Change{Status: 200, Body: map[string]any{"grant_id": input.Grant, "state": "REVOKED"}}
		if e != nil || tag.RowsAffected() == 0 {
			return receipt, e
		}
		if _, e = tx.Exec(ctx, `UPDATE artisan_field_grants g SET revoked_at=clock_timestamp()
 FROM artisan_service_slots t JOIN artisan_services s ON s.id=t.service_id
 WHERE g.slot_id=t.id AND s.workspace_id=$1 AND g.actor_id=$2 AND g.device_id=$3 AND g.revoked_at IS NULL`, workspace, worker, device); e != nil {
			return domainkit.Change{}, e
		}
		receipt.Audit = &audit.Event{Action: "field.device_revoked", TargetType: "field_grant", TargetID: input.Grant}
		return receipt, s.fieldEvent(ctx, tx, input.Grant, "DEVICE_REVOKED")
	})
}

// The offline subset omits customer identity, access codes, pricing and
// media links. Never store this read in a command replay cache.
func (s *svc) fieldContext(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Grant  ids.ID `json:"grant_id"`
		Device ids.ID `json:"device_id"`
	}
	if e = httpx.DecodeJSON(w, r, &input, 4096); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if input.Grant.ValidateV7() != nil || input.Device.ValidateV7() != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose an offline grant and installation."))
		return
	}
	ctx := r.Context()
	proof, e := s.fieldProof(ctx, id)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var raw json.RawMessage
	e = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		f, e := proof.lock(ctx, tx, id)
		if e != nil {
			return e
		}
		e = tx.QueryRow(ctx, `SELECT jsonb_build_object('booking_id',b.id,'version',b.version,'state',b.visit_state,
 'starts_at',t.starts_at,'ends_at',t.ends_at,'region',t.region,'time_zone',t.zone,
 'service_name',b.snapshot#>>'{service,name}','checklist',jsonb_build_array('PPE','HAZARDS','PERMITS'),
 'expires_at',g.expires_at,'encryption_required',true,
 'allowed_operations',jsonb_build_array('PROGRESS','TIME','CHECKLIST','EVIDENCE','CHECK_IN','CHECK_OUT'))
 FROM artisan_field_grants g JOIN artisan_service_bookings b ON b.id=g.booking_id AND b.slot_id=g.slot_id
 JOIN artisan_service_slots t ON t.id=g.slot_id
 WHERE g.id=$1 AND g.device_id=$2 AND g.actor_id=$3 AND g.booking_id=$4
 AND g.assignment_id IS NOT DISTINCT FROM $5::uuid AND g.version=b.version
 AND g.revoked_at IS NULL AND g.expires_at>clock_timestamp() FOR SHARE OF g`, input.Grant, input.Device, domainkit.ActorID(ctx), id, f.Assignment).Scan(&raw)
		if errors.Is(e, pgx.ErrNoRows) {
			return visitChanged()
		}
		return e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, raw)
}
