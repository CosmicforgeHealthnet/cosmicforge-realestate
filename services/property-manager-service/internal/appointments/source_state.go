package appointments

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/firms"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// sourceEnded are source assignment states that end the manager's authority
// for that property.
var sourceEnded = map[string]bool{"REVOKED": true, "TERMINATED": true, "EXPIRED": true}

// SourceStateChanged applies a source assignment's lifecycle to the agreement
// it is bound to (called by the Owner and Business delegation consumers
// inside their transaction; the source is authoritative for authority).
//
//   - SUSPENDED on any bound property suspends an ACTIVE agreement and
//     appointment; they resume once no bound property is suspended.
//   - REVOKED, TERMINATED or EXPIRED on every bound property ends the
//     agreement (TERMINATED, or EXPIRED when every property expired) and the
//     appointment (REVOKED when any source revoked, otherwise TERMINATED),
//     and releases the confirmed manager capacity.
//   - Ending only some properties of a multi-property agreement leaves it
//     ACTIVE for the rest (fees follow the amendment flow).
//
// An assignment that is not bound to a PM agreement changes nothing.
func SourceStateChanged(ctx context.Context, tx pgx.Tx, rt *domainkit.Runtime, source string, assignment ids.ID, state string) error {
	var bindingID, agreementID ids.ID
	var status string
	err := tx.QueryRow(ctx, `SELECT id,agreement_id,status FROM source_assignment_bindings WHERE source=$1 AND source_assignment_id=$2 FOR UPDATE`, source, assignment).Scan(&bindingID, &agreementID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	next := status
	switch {
	case sourceEnded[status]:
		return nil // final
	case sourceEnded[state] || state == "SUSPENDED":
		next = state
	case status == "SUSPENDED" && (state == "ACTIVE" || state == "EXPIRING" || state == "ACCEPTED"):
		next = "ACTIVE"
	}
	if next == status {
		return nil
	}
	if _, err = tx.Exec(ctx, `UPDATE source_assignment_bindings SET status=$2,last_readback_at=now() WHERE id=$1`, bindingID, next); err != nil {
		return err
	}
	m := &Module{rt: rt}
	g, err := m.loadAgreement(ctx, tx, agreementID, true)
	if err != nil {
		return err
	}
	if g.State != "ACTIVE" && g.State != "SUSPENDED" {
		return nil // not yet active: activation counts only live bindings
	}
	a, err := scanAppt(tx.QueryRow(ctx, `SELECT `+apptCols+apptFrom+`WHERE a.id=$1 FOR UPDATE OF a`, g.AppointmentID))
	if err == nil {
		a, err = m.withQuote(ctx, tx, a)
	}
	if err != nil {
		return err
	}
	var total, ended, expired, revoked, suspended int
	if err = tx.QueryRow(ctx, `SELECT count(DISTINCT property_id),
		count(DISTINCT property_id) FILTER (WHERE status IN ('REVOKED','TERMINATED','EXPIRED')),
		count(DISTINCT property_id) FILTER (WHERE status='EXPIRED'),
		count(DISTINCT property_id) FILTER (WHERE status='REVOKED'),
		count(DISTINCT property_id) FILTER (WHERE status='SUSPENDED')
		FROM source_assignment_bindings WHERE agreement_id=$1`, g.ID).Scan(&total, &ended, &expired, &revoked, &suspended); err != nil {
		return err
	}
	var agreementTo, apptTo, reason string
	switch {
	case total > 0 && ended == total && total >= a.Quote.PropertyCount:
		agreementTo, apptTo, reason = "TERMINATED", "TERMINATED", "SOURCE_ASSIGNMENT_ENDED"
		if expired == total {
			agreementTo = "EXPIRED"
		}
		if revoked > 0 {
			apptTo, reason = "REVOKED", "SOURCE_ASSIGNMENT_REVOKED"
		}
	case suspended > 0:
		agreementTo, apptTo, reason = "SUSPENDED", "SUSPENDED", "SOURCE_ASSIGNMENT_SUSPENDED"
	default:
		agreementTo, apptTo, reason = "ACTIVE", "ACTIVE", "SOURCE_ASSIGNMENT_RESUMED"
	}
	var evs []events.Envelope
	if agreementTo != g.State {
		if _, err = tx.Exec(ctx, `UPDATE management_agreements SET state=$2,version=version+1,updated_at=now() WHERE id=$1`, g.ID, agreementTo); err != nil {
			return err
		}
		if g, err = m.loadAgreement(ctx, tx, g.ID, false); err != nil {
			return err
		}
		ev, err := m.agreementEvent(ctx, g)
		if err != nil {
			return err
		}
		evs = append(evs, ev)
	}
	if apptTo != a.State && (a.State == "ACTIVE" || a.State == "SUSPENDED") {
		if apptTo == "TERMINATED" || apptTo == "REVOKED" {
			if a.reservation != nil {
				if err = firms.Release(ctx, tx, *a.reservation); err != nil {
					return err
				}
			}
		}
		if err = m.move(ctx, tx, &a, apptTo, reason, "", ids.Nil); err != nil {
			return err
		}
		ev, err := m.apptEvent(ctx, a)
		if err != nil {
			return err
		}
		evs = append(evs, ev)
	}
	for _, ev := range evs {
		if err = rt.Outbox.Add(ctx, tx, ev); err != nil {
			return err
		}
	}
	return nil
}
