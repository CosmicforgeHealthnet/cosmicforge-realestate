package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/repositories/db"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// ResidentIssue creates an unassigned issue under the property authority.
// No caller-provided property, supplier, liability or budget is accepted.
func (s *Service) ResidentIssue(ctx context.Context, subj authz.Subject, occupancy ids.ID, in domainkit.ResidentIssue) (domainkit.ResidentIssueReceipt, error) {
	var out domainkit.ResidentIssueReceipt
	actor, e := s.requireCustomer(ctx, subj)
	if e != nil {
		return out, e
	}
	if !in.Valid() {
		return out, apperrors.InvalidRequest("Choose a current tenancy or checked-in stay and describe the repair.")
	}
	out.Reference = in.Reference
	out.Receipt = in.Fingerprint(actor, occupancy)
	out.Status = "RECEIVED"
	e = s.InTx(ctx, func(ctx context.Context) error {
		tx, now := mustTx(ctx), s.now()
		var property, owner ids.ID
		var unit, tenancy, booking *ids.ID
		query := `SELECT p.id,t.unit_id,p.owner_account_id FROM tenancies t JOIN properties p ON p.id=t.property_id
 WHERE t.id=$1 AND t.customer_ref_id=$2 AND p.status<>'ARCHIVED' AND t.status IN ('ACTIVE','RENEWAL_PENDING','TERMINATION_PENDING','MOVE_OUT_PENDING')
 AND t.move_in_at<=$3 AND t.ended_at IS NULL AND (t.start_date::timestamp AT TIME ZONE p.timezone)<=$3
 AND (t.end_date IS NULL OR ((t.end_date+1)::timestamp AT TIME ZONE p.timezone)>$3)
 AND (t.termination_effective_date IS NULL OR ((t.termination_effective_date+1)::timestamp AT TIME ZONE p.timezone)>$3)
 AND (t.unit_id IS NULL OR EXISTS(SELECT FROM property_units u WHERE u.id=t.unit_id AND u.property_id=p.id))
 FOR SHARE OF t,p`
		if in.Relationship == "GUEST" {
			booking = &occupancy
			query = `SELECT p.id,l.unit_id,p.owner_account_id FROM shortlet_bookings b
 JOIN properties p ON p.id=b.property_id JOIN listings l ON l.id=b.listing_id AND l.property_id=b.property_id
 JOIN shortlet_settings s ON s.listing_id=l.id AND s.property_id=p.id
 WHERE b.id=$1 AND b.customer_ref_id=$2 AND b.status='CHECKED_IN' AND b.checked_in_at<=$3
 AND b.checked_out_at IS NULL AND p.status<>'ARCHIVED' AND ((b.check_out+s.check_out_time::time) AT TIME ZONE p.timezone)>$3
 AND (l.unit_id IS NULL OR EXISTS(SELECT FROM property_units u WHERE u.id=l.unit_id AND u.property_id=p.id))
 FOR SHARE OF b,l,s,p`
		} else {
			tenancy = &occupancy
		}
		err := tx.QueryRow(ctx, query, occupancy, actor, now).Scan(&property, &unit, &owner)
		if isNoRows(err) {
			return notFound("occupancy")
		}
		if err != nil {
			return err
		}
		// Keep a durable customer reference across lost or expired HTTP receipts.
		if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", "resident-issue:"+actor.String()+":"+in.Reference.String()); err != nil {
			return err
		}
		var prior string
		err = tx.QueryRow(ctx, "SELECT request_id,receipt_digest FROM maintenance_resident_reports WHERE actor_ref=$1 AND issue_ref=$2", actor, in.Reference).Scan(&out.ID, &prior)
		if err == nil {
			if prior != out.Receipt {
				return conflict("RESIDENT_ISSUE_CHANGED", "Use the original report or a new reference.")
			}
			return nil
		}
		if !isNoRows(err) {
			return err
		}
		title := "Resident maintenance report"
		m, err := s.q.InsertMaintenanceRequest(ctx, tx, db.InsertMaintenanceRequestParams{ID: ids.New(), PropertyID: property, UnitID: unit, TenancyID: tenancy, Title: title, Description: in.Description, Category: in.Category, Priority: in.Priority, Responsibility: "PENDING_REVIEW", ReportedByType: in.Relationship, ReportedByRef: &occupancy, EvidenceMediaIds: []ids.ID{}, Currency: s.Policy.Domain.DefaultCurrency, CreatedAt: now})
		if err != nil {
			return err
		}
		out.ID = m.ID
		if _, err = tx.Exec(ctx, `INSERT INTO maintenance_resident_reports(request_id,actor_ref,issue_ref,tenancy_id,booking_id,receipt_digest)
 VALUES($1,$2,$3,$4,$5,$6)`, m.ID, actor, in.Reference, tenancy, booking, out.Receipt); err != nil {
			return err
		}
		if err = domain.Maintenance.RecordCreation(ctx, tx, m.ID, &property, "OPEN", now); err != nil {
			return err
		}
		if err = s.propertyHistory(ctx, property, "MAINTENANCE_REPORTED", title, AggMaintenance, m.ID); err != nil {
			return err
		}
		if err = s.notifyOwner(ctx, owner, TemplateMaintenanceUpdate, map[string]string{"request_title": title, "status": "reported"}); err != nil {
			return err
		}
		return s.record(ctx, "maintenance.request.resident", AggMaintenance, m.ID, map[string]any{"priority": in.Priority, "category": in.Category, "relationship": in.Relationship}, nil)
	})
	return out, e
}
