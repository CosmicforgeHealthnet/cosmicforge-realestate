package businesshttp

import (
	"context"
	"errors"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// applyOrganisationChange applies a verified, independently approved Annex
// D.25 business change and appends the record-continuity fact. External legal
// or registry operations are never claimed: Business applies only what it
// owns (registered name, primary representative) and records the rest
// (beneficial owner, registered address, merger/acquisition) as verified
// continuity history referencing Verification's case.
func (h *Handler) applyOrganisationChange(ctx context.Context, tx pgx.Tx, t tenant, rec *OpsRecord, cmd *OpsRecordTransition, value string) error {
	m := attr(rec)
	previous := ""
	continuity := map[string]any{}
	switch rec.Kind {
	case "NAME_CHANGE":
		if e := tx.QueryRow(ctx, `SELECT registered_name FROM organisations WHERE id=$1 FOR UPDATE`, t.Organisation).Scan(&previous); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `UPDATE organisations SET registered_name=$2 WHERE id=$1`, t.Organisation, value); e != nil {
			return e
		}
		setCmdAttr(cmd, "previous_registered_name", previous)
	case "REPRESENTATIVE_CHANGE":
		// Applied for real, through the same Verification representative
		// authority assertion as the direct representative handover.
		successor, okA := attrID(m, "new_representative_account_id")
		verificationCase, okV := attrID(m, "verification_case_id")
		if !okA || !okV {
			return apperrors.InvalidRequest("new_representative_account_id and verification_case_id are required to apply a representative change.")
		}
		if h.RepresentativeAuthority == nil {
			return apperrors.Unavailable("Verification Service does not yet expose legal representative authority assertions.")
		}
		assertion, e := h.RepresentativeAuthority.Representative(ctx, t.Organisation, successor, verificationCase)
		if e != nil {
			return apperrors.Unavailable("Representative authority is unavailable.")
		}
		if !assertion.Verified || assertion.OrganisationID != t.Organisation || assertion.AccountID != successor || assertion.CaseID != verificationCase || !h.Auth.Service.Now().Before(assertion.ExpiresAt) {
			return apperrors.PermissionDenied("Current representative authority required.")
		}
		var current ids.ID
		if e = tx.QueryRow(ctx, `SELECT representative_account_id FROM organisations WHERE id=$1 FOR UPDATE`, t.Organisation).Scan(&current); e != nil {
			return e
		}
		if current == successor {
			return apperrors.Conflict("REPRESENTATIVE_UNCHANGED", "The successor is already the representative.")
		}
		var active bool
		if e = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_memberships m JOIN business_accounts a ON a.id=m.account_id WHERE m.organisation_id=$1 AND m.account_id=$2 AND m.status='ACTIVE' AND a.status='ACTIVE' AND m.effective_at<=now() AND (m.expires_at IS NULL OR m.expires_at>now()))`, t.Organisation, successor).Scan(&active); e != nil {
			return e
		}
		if !active {
			return apperrors.PermissionDenied("The successor must have an active membership.")
		}
		if _, e = tx.Exec(ctx, `UPDATE organisations SET representative_account_id=$2,version=version+1,authorization_version=authorization_version+1,updated_at=now() WHERE id=$1`, t.Organisation, successor); e != nil {
			return e
		}
		previous, value = current.String(), successor.String()
		setCmdAttr(cmd, "previous_representative_account_id", current)
		if e = h.queueNotice(ctx, tx, successor, "Representative change applied", "You are now the verified primary representative. Your explicit permissions are unchanged.", true); e != nil {
			return e
		}
	case "MERGER", "ACQUISITION":
		// Record continuity: every record stays under this organisation's
		// identifier; the counterparty organisation is referenced and the
		// open commitments at the effective moment are snapshotted.
		var tenancies, reservationsOpen, obligations int
		if e := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM tenancies WHERE organisation_id=$1 AND state IN ('ACTIVE','NOTICE_GIVEN')),(SELECT count(*) FROM reservations WHERE organisation_id=$1 AND state IN ('HOLD','PENDING_PAYMENT','PENDING_APPROVAL','CONFIRMED','CHECKED_IN')),(SELECT count(*) FROM financial_obligations WHERE organisation_id=$1 AND state IN ('APPROVED','PAYMENT_REQUESTED','UNKNOWN_PENDING_READBACK','DISPUTED'))`, t.Organisation).Scan(&tenancies, &reservationsOpen, &obligations); e != nil {
			return e
		}
		role := attrString(m, "continuity_role")
		if role == "" {
			role = "SURVIVING_ENTITY"
		}
		if role != "SURVIVING_ENTITY" && role != "ACQUIRER" && role != "ACQUIRED_ENTITY" && role != "MERGED_INTO_SUCCESSOR" {
			return apperrors.InvalidRequest("continuity_role must be SURVIVING_ENTITY, ACQUIRER, ACQUIRED_ENTITY or MERGED_INTO_SUCCESSOR.")
		}
		continuity = map[string]any{"continuity_role": role, "records_retained_under_organisation_id": t.Organisation, "open_tenancies": tenancies, "open_reservations": reservationsOpen, "open_financial_obligations": obligations,
			"cross_tenant_transfer": "NOT_PERFORMED: transfer of records to another organisation requires that organisation's own authorised operations"}
	}
	if previous == "" {
		e := tx.QueryRow(ctx, `SELECT new_value FROM organisation_identity_history WHERE organisation_id=$1 AND kind=$2 ORDER BY applied_at DESC,id DESC LIMIT 1`, t.Organisation, rec.Kind).Scan(&previous)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
	}
	counterparty := ""
	if rec.Kind == "MERGER" || rec.Kind == "ACQUISITION" {
		counterparty = value
	}
	_, e := tx.Exec(ctx, `INSERT INTO organisation_identity_history(id,organisation_id,change_case_id,kind,previous_value,new_value,counterparty_organisation_reference,continuity,verification_reference,approval_id,applied_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		ids.New(), t.Organisation, rec.ID, rec.Kind, truncate(previous, 300), truncate(value, 300), truncate(counterparty, 300), marshalCommercial(continuity), rec.ExternalReference, *rec.ApprovalID, t.Account)
	return e
}
