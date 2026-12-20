package usecases

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A Business subject is shared by many records. For this recipient, bind
// the event to its exact source record and the allowed source transition.
func validateBusinessWork(e events.Envelope, b domainkit.BusinessEvent) error {
	if e.Producer != string(platform.BusinessOperationsService) || e.AggregateID != b.TargetID ||
		e.AggregateType != b.Snapshot.Domain || b.TargetID.ValidateV7() != nil || b.OrganisationID.ValidateV7() != nil ||
		b.PropertyID == nil || b.PropertyID.ValidateV7() != nil || b.Snapshot.ParentID == nil || b.Snapshot.ParentID.ValidateV7() != nil ||
		(!b.Snapshot.ScopeID.IsZero() && b.Snapshot.ScopeID != *b.PropertyID) {
		return events.Permanent(errors.New("invalid Business work identity"))
	}
	var valid bool
	switch {
	case b.Snapshot.Domain == "provider_assignment" && e.EventType == "maintenance.assignment.updated.v1":
		switch b.Operation {
		case "CREATED":
			valid = b.State == "REQUESTED" && b.Version == 1
		case "RECORD_ACCEPTANCE":
			valid = b.State == "ACCEPTED" && b.Version == 2
		case "RECORD_DECLINE":
			valid = b.State == "DECLINED" && b.Version == 2
		case "CANCEL":
			valid = b.State == "CANCELLED" && (b.Version == 2 || b.Version == 3)
		case "RECORD_ARRIVAL":
			valid = b.State == "ON_SITE" && b.Version == 3
		case "RECORD_COMPLETION":
			valid = b.State == "COMPLETED" && b.Version == 4
		}
	case b.Snapshot.Domain == "vendor_quote" && e.EventType == "maintenance.quote.updated.v1":
		switch b.Operation {
		case "CREATED":
			valid = b.State == "REQUESTED" && b.Version == 1
		case "WITHDRAW":
			valid = b.State == "WITHDRAWN" && (b.Version == 2 || b.Version == 3)
		case "RECORD_QUOTE":
			valid = b.State == "RECEIVED" && b.Version == 2
		case "ACCEPT":
			valid = b.State == "ACCEPTED" && b.Version == 3
		case "REJECT":
			valid = b.State == "REJECTED" && b.Version == 3
		}
	}
	if b.Snapshot.Domain == "vendor_quote" && b.Version == 3 && (b.Snapshot.AmountMinor == nil || *b.Snapshot.AmountMinor <= 0 || b.Snapshot.Currency == nil || len(*b.Snapshot.Currency) != 3 || b.Snapshot.ExternalReference == "") {
		return events.Permanent(errors.New("missing submitted Business quote terms"))
	}
	if !valid || b.Operation == "CREATED" && strings.TrimSpace(b.Snapshot.Title) == "" {
		return events.Permanent(errors.New("invalid Business work transition"))
	}
	return nil
}

// A delivery that overtakes creation or local quote submission must roll
// back its inbox claim. JetStream retries the same event with bounded backoff.
func businessProjection(err error, scoped bool) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("missing Business work creation event")
	}
	if err != nil {
		return err
	}
	if !scoped {
		return events.Permanent(errors.New("inconsistent Business work scope"))
	}
	return nil
}

func updateBusinessAssignment(ctx context.Context, tx pgx.Tx, b domainkit.BusinessEvent, account ids.ID) error {
	var id ids.ID
	var state string
	var version, source int64
	var scoped bool
	err := tx.QueryRow(ctx, `SELECT id,state,version,business_version,
        organisation_id=$2 AND property_id=$3 AND work_order_id=$4 AND artisan_account_id=$5
        FROM work_requests WHERE business_assignment_id=$1 FOR UPDATE`, b.TargetID, b.OrganisationID, *b.PropertyID, *b.Snapshot.ParentID, account).Scan(&id, &state, &version, &source, &scoped)
	if err = businessProjection(err, scoped); err != nil || b.Version <= source {
		return err
	}
	if b.State == "CANCELLED" && slices.Contains([]string{"OFFERED", "ACCEPTED", "ON_SITE"}, state) {
		if _, err = domainkit.Move(ctx, tx, "work_requests", id, version, []string{state}, "CANCELLED"); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE work_requests SET business_state=$2,business_version=$3,version=version+1,updated_at=now() WHERE id=$1 AND business_version<$3`, id, b.State, b.Version)
	return err
}

func (s *svc) updateBusinessQuote(ctx context.Context, tx pgx.Tx, b domainkit.BusinessEvent, account ids.ID) error {
	// Only the signed submit command establishes the price and evidence.
	if b.State == "RECEIVED" {
		return nil
	}
	var id ids.ID
	var state string
	var version int64
	var scoped, terms bool
	err := tx.QueryRow(ctx, `SELECT id,state,version,
        organisation_id=$2 AND property_id=$3 AND work_order_id=$4 AND artisan_account_id=$5,
        coalesce(amount_minor=$6 AND currency=$7 AND $8='artisan-quote:'||id::text,false)
        FROM quote_requests WHERE business_quote_id=$1 FOR UPDATE`, b.TargetID, b.OrganisationID, *b.PropertyID, *b.Snapshot.ParentID, account,
		b.Snapshot.AmountMinor, b.Snapshot.Currency, b.Snapshot.ExternalReference).Scan(&id, &state, &version, &scoped, &terms)
	if err = businessProjection(err, scoped); err != nil || state == b.State {
		return err
	}
	if state == "REQUESTED" && (b.State != "WITHDRAWN" || b.Version > 2) {
		return errors.New("signed quote submission has not committed")
	}
	if state == "SUBMITTED" && (!terms || b.Version < 3) {
		return events.Permanent(errors.New("received a Business outcome that disagrees with the submitted quote"))
	}
	if state != "REQUESTED" && state != "SUBMITTED" {
		return events.Permanent(errors.New("conflicting terminal Business quote outcome"))
	}
	if _, err = domainkit.Move(ctx, tx, "quote_requests", id, version, []string{state}, b.State); err != nil {
		return err
	}
	return s.emit(ctx, tx, "artisan.quote.updated.v1", "quote_request", id, map[string]any{"quote_request_id": id, "business_quote_id": b.TargetID, "organisation_id": b.OrganisationID, "state": b.State})
}
