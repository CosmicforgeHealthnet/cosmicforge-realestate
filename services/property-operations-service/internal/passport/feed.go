package passport

import (
	"context"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Durable is the consumer of component changes.
const Durable = "property-operations-service--professional-passport"

// Changed is the event that Professional Services sends.
const Changed = "professional.passport.component_changed.v1"

// Handle applies a change at once and asks for a full reading. Only the
// standing of a known component changes here; a new one is read first.
func Handle(ctx context.Context, tx pgx.Tx, e events.Envelope) error {
	var in struct {
		ID       ids.ID `json:"component_id"`
		Version  int64  `json:"component_version"`
		Source   string `json:"source"`
		Property ids.ID `json:"property_ref"`
		State    string `json:"state"`
		Standing string `json:"standing"`
	}
	if err := e.DecodePayload(&in); err != nil {
		return events.Permanent(err)
	}
	if in.ID.ValidateV7() != nil || in.Property.ValidateV7() != nil || in.Version < 1 || in.State == "" || in.Standing == "" ||
		platform.Domain(in.Source) != platform.DomainIndividualOwner && platform.Domain(in.Source) != platform.DomainBusinessOperations {
		return events.Permanent(errors.New("invalid passport component event"))
	}
	if _, err := tx.Exec(ctx, `UPDATE property_operations.passport_components SET state=$4,standing=$5,component_version=$6 WHERE id=$1 AND source_domain=$2 AND property_id=$3 AND component_version<$6`, in.ID, in.Source, in.Property, in.State, in.Standing, in.Version); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO property_operations.passport_syncs AS s VALUES($1,$2,true,NULL) ON CONFLICT (source_domain,property_id) DO UPDATE SET dirty=true`, in.Source, in.Property)
	return err
}

// Reconcile reads changed passports again, and every passport once an hour
// in case an event was lost.
func Reconcile(ctx context.Context, pool *pgxpool.Pool, client *httpx.Client, limit int) error {
	rows, err := pool.Query(ctx, `SELECT source_domain,property_id FROM property_operations.passport_syncs WHERE dirty OR synced_at IS NULL OR synced_at<$1 ORDER BY dirty DESC,synced_at NULLS FIRST LIMIT $2`, time.Now().Add(-time.Hour), limit)
	if err != nil {
		return err
	}
	due, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Property])
	if err != nil {
		return err
	}
	for _, p := range due {
		if err = Sync(ctx, pool, client, p); err != nil {
			return err
		}
	}
	return nil
}
