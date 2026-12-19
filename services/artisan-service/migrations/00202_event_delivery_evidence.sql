-- +goose Up
-- An aggregate's publication sequence starts at cutover. It counts events,
-- not entity updates. Allocation and outbox insertion share one transaction.
CREATE TABLE provider_event_sequences (
 aggregate_type text NOT NULL,
 aggregate_id uuid NOT NULL,
 position bigint NOT NULL CHECK (position>0),
 PRIMARY KEY(aggregate_type,aggregate_id)
);

-- +goose StatementBegin
CREATE FUNCTION provider_stamp_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE sequence_number bigint;
BEGIN
 INSERT INTO provider_event_sequences AS p(aggregate_type,aggregate_id,position)
 VALUES(NEW.aggregate_type,NEW.aggregate_id,1)
 ON CONFLICT(aggregate_type,aggregate_id) DO UPDATE SET position=p.position+1
 RETURNING position INTO sequence_number;
 NEW.metadata := coalesce(NEW.metadata,'{}'::jsonb) ||
     jsonb_build_object('aggregate_version',sequence_number::text);
 IF NEW.payload->>'workspace_id' ~ '^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$' THEN
   NEW.metadata := NEW.metadata || jsonb_build_object('workspace_id',NEW.payload->>'workspace_id');
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER provider_stamp_event BEFORE INSERT ON outbox_events
 FOR EACH ROW WHEN (NEW.producer='artisan-service') EXECUTE FUNCTION provider_stamp_event();

-- Metadata only. The original delivery remains in the publisher's stream.
-- Reprocessing a failed acknowledgement updates the same review.
CREATE TABLE provider_event_failures (
 id uuid PRIMARY KEY,
 consumer text NOT NULL CHECK (length(consumer) BETWEEN 1 AND 128),
 stream text NOT NULL CHECK (length(stream) BETWEEN 1 AND 255),
 stream_sequence bigint NOT NULL CHECK (stream_sequence>=0),
 event_id uuid,
 digest text NOT NULL CHECK (digest ~ '^[0-9a-f]{64}$'),
 failure_class text NOT NULL CHECK (failure_class IN ('MALFORMED','PERMANENT','EXHAUSTED')),
 attempts bigint NOT NULL CHECK (attempts>0),
 first_observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 last_observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(consumer,stream,stream_sequence,digest)
);
CREATE INDEX provider_failure_time ON provider_event_failures(last_observed_at,id);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM provider_event_sequences) OR EXISTS(SELECT FROM provider_event_failures) THEN
   RAISE EXCEPTION 'retain provider publication sequence and delivery evidence';
 END IF;
END $$;
-- +goose StatementEnd
DROP TRIGGER provider_stamp_event ON outbox_events;
DROP FUNCTION provider_stamp_event();
DROP TABLE provider_event_sequences,provider_event_failures;
