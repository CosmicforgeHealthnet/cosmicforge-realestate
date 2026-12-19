# Provider delivery and recovery

The [operations inventory](operations-controls.md) lists the published contracts, subscriptions and scheduled work. Rebuild that file with `python scripts/ci/provider_operations.py` after a registration change. Run the same command with `--check` after updating the generated Provider inventory. The checker compares subscription fixtures, broker grants, legacy fingerprints, generated schemas and SQL selection limits. The [route inventory](api-event-worker-inventory.md) identifies each handler and its permitted caller.

## What commits

A successful Provider HTTP command using the shared idempotency store creates one `provider.command_committed` audit record and one `artisan.command.committed.v1` receipt in the same PostgreSQL transaction as the claimed response. The aggregate is the server-generated claim UUID. The public key, raw path, command body and response stay out of the receipt. An identical retry serves the stored response. A different request with the same key is rejected. Reads, rejected commands and replayed responses create no new receipt. Domain events continue to describe the actual state changes. A command receipt never establishes a payment, entitlement or release.

Provider migration 202 counts outbox insertions by aggregate type and aggregate ID. The first publication after cutover has position 1. The string `metadata.aggregate_version` is the publication position. The entity version in the payload can be different. A rollback restores the old position, and republishing an existing outbox row preserves the assigned position. Compare positions only within one aggregate and account for filtered subjects before diagnosing a gap. Existing events stay readable without this metadata.

The runtime propagates an upstream event's UUIDv7 as `causation_id`. It reuses a valid upstream `correlation_id` or starts with the upstream event UUID. A direct operation uses its UUIDv7 request ID when available. An operation with no usable request reference gets a fresh UUIDv7. A validated workspace UUID already present in a payload is copied to metadata. All additions use the shared envelope's string-valued metadata map. Existing subject and payload identities remain unchanged. Other domains opt in separately.

## Check availability and the commit boundary

1. Read `/health` for process liveness and `/ready` on each API and worker. The worker checks PostgreSQL and NATS. An API readiness response alone cannot certify a downstream authorization or payment.
2. Use the owning service's command or order readback with the original identity. If the partner accepted a mutation before the caller crashed, preserve the original command and reconcile it. Retry only with the same authority, request and idempotency key. A missing proof, expired grant or unavailable authority keeps an irreversible action blocked.
3. Inspect the producer's published state separately. The outbox relay claims up to 50 records with a 30-second lease. It uses acknowledged publication and stable event IDs. Defaults are 12 attempts with exponential backoff from one second, capped at five minutes. A dead row needs review. A timeout alone does not establish failure.
4. Consult [staging and rollback](../vendor-artisan-staging.md) before changing any running component. Keep external providers disabled.

## Dead outbound event

Only the signed Admin service can call the Provider's `/internal/v1/vendor-artisan/reconciliation/{id}` and `/commands/{id}` readbacks. Operators use the corresponding Admin routes through the gateway. Take the exact event ID, dead timestamp and attempt count from the readback. Confirm that the publication issue is resolved and record `BROKER_RECOVERED`, `ACL_RESTORED` or `CONTRACT_REPAIRED`. One authorized operator proposes the single event and a different operator approves that command. Check the original command receipt before retrying an interrupted decision. A receipt means the event was requeued. Verify subsequent publication separately.

A changed failure, active lease, already published row or repeated approval cannot reset another event. Never clear a lease by hand or publish an altered historical payload. Access to the worker or event readback grants no blanket replay permission.

## Failed incoming delivery

Consumers use explicit acknowledgement with a 30-second acknowledgement deadline and a 20-second handler timeout. A valid delivery commits the processed event marker with its local effects. Handler errors roll back both. Redeliveries back off by one second per attempt up to 30 seconds. At attempt 20, or immediately for malformed and permanently rejected input, JetStream invokes the Provider review callback before termination.

Use an authorized read-only connection to the affected Provider database. Keep stream coordinates inside the incident review.

```sql
SELECT consumer, stream, stream_sequence, failure_class, attempts,
       first_observed_at, last_observed_at,
       EXISTS (
         SELECT FROM processed_events p
         WHERE p.consumer = f.consumer AND p.event_id = f.event_id
       ) AS subsequently_processed
FROM provider_event_failures f
ORDER BY last_observed_at DESC, id DESC
LIMIT 50
```

* For `MALFORMED` or `PERMANENT`, confirm the publisher, exact subject, schema and source authority before requesting correction. A foreign publisher or unauthorized projection must stay rejected. Do not copy the failed payload to a ticket or logs.
* For `EXHAUSTED`, restore the failing dependency. Compare the authoritative object's current state with the projection before requesting source reconciliation. If the broker sequence is still retained, authorized broker support can verify the recorded SHA-256 digest and request redelivery through the original subscriber. Preserve the original event ID and publisher for an unchanged event. A publisher correction representing a new state needs its own event. The Provider outbound replay endpoint cannot redrive another producer's stream.
* If the source sequence is unavailable or recorded as zero, use the canonical source readback and incident procedure. Never guess a financial result or recreate source data locally. Keep the failed review for evidence. A repeated failure at the same stream coordinate and digest updates the existing review.
* Alert on `event_terminal_failures_total` and `event_review_persistence_failures_total`. If persistence fails, the consumer asks for delayed redelivery. A final failed attempt may require recovering from the original stream. Do not rely on the review table alone in a database outage.

## Scheduled work and rollback

The shared worker tries the named PostgreSQL session advisory lock at startup and every 15 seconds. A second replica skips a held lease. PostgreSQL releases it when the session ends. Each step owns its business conditions, transactions and row-level retry rules. Cleanup queries skip locked rows for a later pass. Failed steps do not suppress later steps. The signed Admin worker-observations readback exposes attempts, failures, consecutive failures, duration and last success or failure time. Investigate sustained failures and overdue work at the owning workflow. Retry only through its authorized operation. A successful sweep is not proof of an external action.

Use [the migration procedure](migration-and-rollback.md) for a pre-cutover rollback. Once a publication position or terminal review exists, migration 202 refuses to discard it. Retain the additive tables and trigger when rolling back binaries. Preserve the original database, outbox, broker stream, legacy IDs and review evidence before any recovery.

## Consumer shutdown

The shared JetStream consumer registers the subscription completion channel before returning control to the worker. Stop requests are idempotent and all callers wait on that same channel. A cancelled pull cannot release the database or tracing dependencies while a callback is still executing. Unprocessed deliveries stay on the durable for the next worker.

`TestConsumerShutdownDuringDelivery` holds an active handler, calls Stop concurrently, publishes more work and restarts the durable. `TestConsumerStopAtFirstDelivery` closes 32 consumers as they pull an existing message. Both run under the race detector. The property maintenance process test also checks graceful worker shutdown after refund readback.

## Stream creation and lost replies

A worker must confirm its configured JetStream stream before it reports ready. For a timeout during the idempotent create-or-update request, the shared client retries the identical configuration at most twice. Each attempt has a five-second limit. The two delays are 200 and 400 milliseconds. Caller cancellation or a shorter deadline takes precedence. Configuration errors stop startup immediately. Unconfirmed startup fails after the final attempt.

`TestStreamStartupReconcilesLostResponse` uses a real broker and reconciles a deliberately lost acknowledgement without losing the retained event. `TestStreamStartupFailureBoundaries` checks bounded retries, refusal, cancellation and timeout. The cleaning-agency process test starts the Notification worker with the other services and still requires its readiness response.
