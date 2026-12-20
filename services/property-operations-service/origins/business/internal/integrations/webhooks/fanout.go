package webhooks

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/observability"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// FanOutConsumer is the durable JetStream consumer on the Business stream.
const FanOutConsumer = "business-operations-partner-webhooks-v1"

// FilterSubjects are the Business stream subjects of every registry type.
func FilterSubjects(prefix string) []string {
	out := []string{}
	for _, t := range EventTypes() {
		out = append(out, events.Subject(prefix, "business."+t))
	}
	return out
}

// Body is the signed delivery document. It is captured once at fan-out and
// sent byte-for-byte on every attempt and replay.
type Body struct {
	ID             ids.ID         `json:"id"`
	Type           string         `json:"type"`
	SchemaVersion  int            `json:"schema_version"`
	EventID        ids.ID         `json:"event_id"`
	OccurredAt     time.Time      `json:"occurred_at"`
	OrganisationID ids.ID         `json:"organisation_id"`
	SubscriptionID ids.ID         `json:"subscription_id"`
	Data           map[string]any `json:"data"`
}

// FanOut turns committed Business events into delivery rows.
type FanOut struct {
	Pool        *pgxpool.Pool
	MaxAttempts int
}

var deliveriesCreated = observability.NewCounter("business-operations-webhooks", "partner_webhook_deliveries_created_total", "Partner webhook deliveries created by fan-out")

// Handle creates, in ONE transaction with processed_events, one delivery per
// ACTIVE subscription of the event's organisation whose kind and event-type
// filter match. The organisation and payload are read from the authoritative
// outbox row Business itself committed, never from the broker message, so a
// forged or cross-tenant message cannot reach a partner.
func (f *FanOut) Handle(ctx context.Context, d events.Delivery) error {
	ev := d.Envelope
	if ev.Validate() != nil || ev.Producer != string(platform.BusinessOperationsService) {
		return events.Permanent(errors.New("partner webhook source is not a valid Business event"))
	}
	spec, ok := Lookup(ev.EventType)
	if !ok {
		return events.Permanent(ErrUnsupportedEvent)
	}
	maxAttempts := f.MaxAttempts
	if maxAttempts < 1 || maxAttempts > 50 {
		maxAttempts = 8
	}
	return database.WithTx(ctx, f.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var producer, eventType string
		var stored json.RawMessage
		var occurred time.Time
		err := tx.QueryRow(ctx, `SELECT producer,event_type,payload,occurred_at FROM outbox_events WHERE event_id=$1`, ev.EventID).Scan(&producer, &eventType, &stored, &occurred)
		if errors.Is(err, pgx.ErrNoRows) {
			return events.Permanent(errors.New("partner webhook source was not committed by Business"))
		}
		if err != nil {
			return err
		}
		if producer != string(platform.BusinessOperationsService) || eventType != ev.EventType {
			return events.Permanent(errors.New("partner webhook source does not match the committed event"))
		}
		var owner struct {
			OrganisationID ids.ID `json:"organisation_id"`
		}
		if json.Unmarshal(stored, &owner) != nil || owner.OrganisationID.ValidateV7() != nil {
			return events.Permanent(errors.New("partner webhook source has no organisation"))
		}
		fresh, err := events.MarkProcessed(ctx, tx, FanOutConsumer, ev)
		if err != nil || !fresh {
			return err
		}
		data, err := Project(ev.EventType, stored)
		if err != nil {
			return events.Permanent(err)
		}
		rows, err := tx.Query(ctx, `SELECT id,parent_id,version FROM webhook_subscriptions WHERE organisation_id=$1 AND state='ACTIVE' AND kind=$2 AND attributes->'event_types' ? $3 ORDER BY id FOR SHARE`, owner.OrganisationID, spec.Kind, ev.EventType)
		if err != nil {
			return err
		}
		type target struct {
			id, client ids.ID
			version    int64
		}
		targets := []target{}
		for rows.Next() {
			var t target
			if err = rows.Scan(&t.id, &t.client, &t.version); err != nil {
				rows.Close()
				return err
			}
			targets = append(targets, t)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		version := SchemaVersion(ev.EventType)
		for _, t := range targets {
			id := ids.New()
			body, err := json.Marshal(Body{ID: id, Type: ev.EventType, SchemaVersion: version, EventID: ev.EventID, OccurredAt: occurred.UTC(), OrganisationID: owner.OrganisationID, SubscriptionID: t.id, Data: data})
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `INSERT INTO partner_webhook_deliveries(id,organisation_id,subscription_id,integration_client_id,subscription_version,source_event_id,source_event_type,schema_version,occurred_at,payload,max_attempts)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT (subscription_id,source_event_id) DO NOTHING`, id, owner.OrganisationID, t.id, t.client, t.version, ev.EventID, ev.EventType, version, occurred, body, maxAttempts)
			if err != nil {
				return err
			}
			deliveriesCreated.Add(ctx, tag.RowsAffected())
		}
		return nil
	})
}
