-- +goose Up
-- Annex D.36 outbound partner webhook delivery. Additive only: no existing
-- table, row or migration is modified. A delivery is one stable logical
-- message per (subscription, source event); its payload is the authorized
-- projection captured at fan-out. Attempts and replays are append-only
-- evidence. Signing secrets are never stored: subscriptions hold
-- secret-manager reference names only (webhook_subscriptions.attributes).

-- Delivery status machine, identity immutability and lease fencing. A worker
-- claim (entering IN_FLIGHT or changing lease owner) advances fencing_token; a stale worker can never overwrite a newer
-- claim because every finalisation compares its token under a row lock and
-- the token can never move backwards.
-- +goose StatementBegin
CREATE FUNCTION business_partner_webhook_delivery_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE edges text := ',PENDING>IN_FLIGHT,RETRY>IN_FLIGHT,IN_FLIGHT>IN_FLIGHT,IN_FLIGHT>DELIVERED,IN_FLIGHT>RETRY,IN_FLIGHT>QUARANTINED,IN_FLIGHT>CANCELLED,PENDING>CANCELLED,RETRY>CANCELLED,PENDING>QUARANTINED,RETRY>QUARANTINED,DELIVERED>PENDING,QUARANTINED>PENDING,';
BEGIN
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'partner webhook deliveries are retained' USING ERRCODE='23514'; END IF;
 IF NEW.id<>OLD.id OR NEW.organisation_id<>OLD.organisation_id OR NEW.subscription_id<>OLD.subscription_id OR NEW.integration_client_id<>OLD.integration_client_id
  OR NEW.subscription_version<>OLD.subscription_version OR NEW.source_event_id<>OLD.source_event_id OR NEW.source_event_type<>OLD.source_event_type
  OR NEW.schema_version<>OLD.schema_version OR NEW.payload<>OLD.payload OR NEW.occurred_at<>OLD.occurred_at OR NEW.created_at<>OLD.created_at THEN
  RAISE EXCEPTION 'partner webhook delivery identity and payload are immutable' USING ERRCODE='23514';
 END IF;
 IF NEW.version<>OLD.version+1 THEN RAISE EXCEPTION 'partner webhook delivery version must advance by one' USING ERRCODE='23514'; END IF;
 IF NEW.fencing_token<OLD.fencing_token THEN RAISE EXCEPTION 'partner webhook delivery fencing token cannot move backwards' USING ERRCODE='23514'; END IF;
 IF NEW.replay_chain<OLD.replay_chain THEN RAISE EXCEPTION 'partner webhook replay chain cannot move backwards' USING ERRCODE='23514'; END IF;
 IF NEW.status<>OLD.status AND position(','||OLD.status||'>'||NEW.status||',' IN edges)=0 THEN
  RAISE EXCEPTION 'Invalid partner webhook delivery transition % -> %', OLD.status, NEW.status USING ERRCODE='23514';
 END IF;
 IF NEW.status='IN_FLIGHT' AND (OLD.status<>'IN_FLIGHT' OR NEW.lease_owner IS DISTINCT FROM OLD.lease_owner) AND NEW.fencing_token<=OLD.fencing_token THEN
  RAISE EXCEPTION 'every partner webhook claim must advance the fencing token' USING ERRCODE='23514';
 END IF;
 IF OLD.status IN ('DELIVERED','QUARANTINED') AND NEW.status='PENDING' AND NEW.replay_chain<>OLD.replay_chain+1 THEN
  RAISE EXCEPTION 'a partner webhook replay must open a new attempt chain' USING ERRCODE='23514';
 END IF;
 RETURN NEW;
END $$;
-- +goose StatementEnd

CREATE TABLE partner_webhook_deliveries (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 subscription_id uuid NOT NULL,
 integration_client_id uuid NOT NULL,
 subscription_version bigint NOT NULL CHECK(subscription_version>0),
 source_event_id uuid NOT NULL,
 source_event_type text NOT NULL CHECK(source_event_type ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+\.v[1-9][0-9]*$'),
 schema_version integer NOT NULL CHECK(schema_version>0),
 occurred_at timestamptz NOT NULL,
 payload jsonb NOT NULL CHECK(jsonb_typeof(payload)='object' AND octet_length(payload::text)<=196608),
 status text NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','IN_FLIGHT','DELIVERED','RETRY','QUARANTINED','CANCELLED')),
 attempt_count integer NOT NULL DEFAULT 0 CHECK(attempt_count>=0),
 max_attempts integer NOT NULL DEFAULT 8 CHECK(max_attempts BETWEEN 1 AND 50),
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 lease_owner text CHECK(lease_owner IS NULL OR length(lease_owner) BETWEEN 1 AND 200),
 lease_expires_at timestamptz,
 fencing_token bigint NOT NULL DEFAULT 0 CHECK(fencing_token>=0),
 replay_chain integer NOT NULL DEFAULT 0 CHECK(replay_chain>=0),
 ack_status integer CHECK(ack_status IS NULL OR ack_status BETWEEN 100 AND 599),
 ack_at timestamptz,
 ack_metadata jsonb NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(ack_metadata)='object' AND octet_length(ack_metadata::text)<=4096),
 failure_class text NOT NULL DEFAULT '' CHECK(failure_class ~ '^[A-Z0-9_]{0,60}$'),
 failure_detail text NOT NULL DEFAULT '' CHECK(length(failure_detail)<=500),
 delivered_at timestamptz,
 quarantined_at timestamptz,
 cancelled_at timestamptz,
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 CHECK(status<>'IN_FLIGHT' OR (lease_owner IS NOT NULL AND lease_expires_at IS NOT NULL)),
 CHECK(status<>'DELIVERED' OR (ack_status BETWEEN 200 AND 299 AND ack_at IS NOT NULL AND delivered_at IS NOT NULL)),
 CHECK(status<>'QUARANTINED' OR (quarantined_at IS NOT NULL AND failure_class<>'')),
 CHECK(status<>'CANCELLED' OR cancelled_at IS NOT NULL),
 FOREIGN KEY(organisation_id,subscription_id) REFERENCES webhook_subscriptions(organisation_id,id),
 FOREIGN KEY(organisation_id,integration_client_id) REFERENCES integration_clients(organisation_id,id),
 UNIQUE(subscription_id,source_event_id),
 UNIQUE(organisation_id,id)
);
-- Dispatcher scans: due work and expired leases are separate partial indexes.
CREATE INDEX partner_webhook_deliveries_due ON partner_webhook_deliveries(next_attempt_at,id) WHERE status IN ('PENDING','RETRY');
CREATE INDEX partner_webhook_deliveries_leases ON partner_webhook_deliveries(lease_expires_at,id) WHERE status='IN_FLIGHT';
CREATE INDEX partner_webhook_deliveries_subscription ON partner_webhook_deliveries(organisation_id,subscription_id,status,created_at DESC,id);
CREATE INDEX partner_webhook_deliveries_integration ON partner_webhook_deliveries(organisation_id,integration_client_id,status);
CREATE TRIGGER partner_webhook_deliveries_guard BEFORE UPDATE OR DELETE ON partner_webhook_deliveries FOR EACH ROW EXECUTE FUNCTION business_partner_webhook_delivery_guard();

-- Append-only attempt evidence. FENCED records a stale worker's late result
-- without changing the delivery. No secret, signature or response body is
-- stored; only the HTTP status and a redacted classification.
CREATE TABLE partner_webhook_delivery_attempts (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 delivery_id uuid NOT NULL,
 subscription_id uuid NOT NULL,
 integration_client_id uuid NOT NULL,
 replay_chain integer NOT NULL CHECK(replay_chain>=0),
 attempt_no integer NOT NULL CHECK(attempt_no>0),
 fencing_token bigint NOT NULL CHECK(fencing_token>0),
 lease_owner text NOT NULL CHECK(length(lease_owner) BETWEEN 1 AND 200),
 outcome text NOT NULL CHECK(outcome IN ('DELIVERED','RETRY','QUARANTINED','CANCELLED','FENCED')),
 http_status integer CHECK(http_status IS NULL OR http_status BETWEEN 100 AND 599),
 failure_class text NOT NULL DEFAULT '' CHECK(failure_class ~ '^[A-Z0-9_]{0,60}$'),
 failure_detail text NOT NULL DEFAULT '' CHECK(length(failure_detail)<=500),
 signature_count smallint NOT NULL DEFAULT 0 CHECK(signature_count BETWEEN 0 AND 3),
 duration_ms integer NOT NULL DEFAULT 0 CHECK(duration_ms>=0),
 started_at timestamptz NOT NULL,
 finished_at timestamptz NOT NULL DEFAULT now(),
 CHECK(outcome<>'DELIVERED' OR http_status BETWEEN 200 AND 299),
 FOREIGN KEY(organisation_id,delivery_id) REFERENCES partner_webhook_deliveries(organisation_id,id),
 UNIQUE(delivery_id,replay_chain,attempt_no,fencing_token)
);
CREATE INDEX partner_webhook_delivery_attempts_delivery ON partner_webhook_delivery_attempts(organisation_id,delivery_id,finished_at,id);
CREATE INDEX partner_webhook_delivery_attempts_health ON partner_webhook_delivery_attempts(organisation_id,integration_client_id,finished_at DESC,id);
CREATE INDEX partner_webhook_delivery_attempts_subscription ON partner_webhook_delivery_attempts(organisation_id,subscription_id,finished_at DESC);
CREATE TRIGGER partner_webhook_delivery_attempts_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON partner_webhook_delivery_attempts FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- Authorized replays: same logical delivery id, a new attempt chain.
CREATE TABLE partner_webhook_replays (
 id uuid PRIMARY KEY CHECK(substring(id::text,15,1)='7'),
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 delivery_id uuid NOT NULL,
 replay_chain integer NOT NULL CHECK(replay_chain>0),
 prior_status text NOT NULL CHECK(prior_status IN ('DELIVERED','QUARANTINED')),
 requested_by uuid NOT NULL REFERENCES business_accounts(id),
 reason text NOT NULL CHECK(length(reason) BETWEEN 5 AND 1000),
 correlation_id text NOT NULL DEFAULT '' CHECK(length(correlation_id)<=128),
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(organisation_id,delivery_id) REFERENCES partner_webhook_deliveries(organisation_id,id),
 UNIQUE(delivery_id,replay_chain)
);
CREATE INDEX partner_webhook_replays_delivery ON partner_webhook_replays(organisation_id,delivery_id,replay_chain);
CREATE TRIGGER partner_webhook_replays_immutable BEFORE UPDATE OR DELETE OR TRUNCATE ON partner_webhook_replays FOR EACH STATEMENT EXECUTE FUNCTION business_immutable_history();

-- Derived delivery health per integration client. Each change is versioned
-- so integration.health.changed.v1 is emitted once per actual change.
CREATE TABLE partner_webhook_health (
 organisation_id uuid NOT NULL REFERENCES organisations(id),
 integration_client_id uuid NOT NULL,
 status text NOT NULL CHECK(status IN ('HEALTHY','DEGRADED','FAILING')),
 version bigint NOT NULL CHECK(version>0),
 reason text NOT NULL DEFAULT '' CHECK(length(reason)<=300),
 changed_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(organisation_id,integration_client_id),
 FOREIGN KEY(organisation_id,integration_client_id) REFERENCES integration_clients(organisation_id,id)
);

-- +goose Down
SELECT 1;
