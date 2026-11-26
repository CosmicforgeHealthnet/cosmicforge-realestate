# Business Operations — Annex D.36 outbound partner webhook delivery

Status: implemented in `services/business-operations-service` (migration `00040_partner_webhook_delivery.sql`).
Scope: outbound delivery of authorized Business events to partner endpoints registered as `webhook_subscriptions`
(migration 00038) under an ACTIVE `integration_client`. Partner API (inbound, 00039) is unchanged.

## 1. Design

```
owning command tx ──► outbox_events ──relay──► JetStream (Business stream, realestate.business.<type>)
                                                   │ durable consumer business-operations-partner-webhooks-v1
                                                   ▼
                          FanOut (one tx with processed_events): authoritative outbox row → authorized
                          projection → one partner_webhook_deliveries row per ACTIVE matching subscription
                                                   │
                                                   ▼
                          Dispatcher (worker goroutine): FOR UPDATE SKIP LOCKED claim + lease + fencing token
                          → signed HTTPS POST via SSRF-safe client → append-only attempt → status / health
```

* **Event-type registry** (`internal/integrations/webhooks/registry.go`) maps each subscription kind to concrete
  Business event types from `contracts/events/business`:

  | Kind | Event types | Authorized snapshot fields (scalars only) |
  |---|---|---|
  | RESERVATION_EVENTS | reservation.created/modified/cancelled/checked_in/checked_out/completed.v1 | reservation_id, state, source, channel, version, financial_state, amount_minor, currency, allocation_state, date_from, date_to |
  | INVENTORY_EVENTS | inventory.changed.v1, room.status.changed.v1, rate_plan.changed.v1 | pool_id, product_id, room_id, state, status, kind, version, date_from, date_to, quantity |
  | FOLIO_EVENTS | hospitality.folio.updated.v1 | state, stay_id, item_id |
  | GUEST_EVENTS | hospitality.stay.checked_in/checked_out.v1, guest.profile.updated.v1 | guest_id, reservation_id, stay_id, room_id, state (identifiers only — no names, contact, documents) |
  | FINANCE_EVENTS | finance.obligation.updated.v1, finance.settlement.updated.v1 | state, direction, category, amount_minor, settled_minor, expected_net_minor, currency, source_type, settled |

  Every other field — free text (reasons, titles), counterparty references, nested objects (guest lists, rooms),
  risk/security records, payment references — is dropped. `event_types` is validated against the registry for
  the subscription kind at create time (unknown or cross-kind types → 400).
* **Endpoint ownership** (`VERIFY`): outside the database transaction the API POSTs a signed challenge
  (`X-CF-Event-Type: cf.webhook.verification`, random 32-byte hex) through the same SSRF-safe client; the endpoint
  must answer 2xx with `{"challenge": "<same value>"}`. The in-transaction rule accepts VERIFY only with that proof
  for the same subscription, URL and signing reference, and stores `verified_at`, `verified_url` and the SHA-256 of
  the challenge. `RESUME` requires `verified_url == url`. PENDING_VERIFICATION subscriptions receive nothing.
  URL, signing references, event types and verification evidence cannot be changed through generic transitions.
* **Fan-out** reads `organisation_id` and the payload from the Business-committed `outbox_events` row (never the
  broker message), so forged or cross-tenant messages are refused permanently. In one transaction with
  `processed_events` it inserts a delivery for each ACTIVE subscription of that organisation whose kind and
  `event_types` match. `UNIQUE(subscription_id, source_event_id)` + `ON CONFLICT DO NOTHING` gives one stable
  logical delivery id (UUIDv7) per (subscription, event) even if the dedupe record is lost.
* **Delivery body** (stored once, sent byte-for-byte on every attempt and replay):
  `{"id","type","schema_version","event_id","occurred_at","organisation_id","subscription_id","data":{resource_id,property_id,operation,state,version,attributes}}`.
* **Dispatcher** (`webhooks.Dispatcher`, started by `cmd/worker` via `Runtime.RunWebhooks`): claims due
  PENDING/RETRY rows and expired IN_FLIGHT leases with `FOR UPDATE SKIP LOCKED`, increments `attempt_count` and
  `fencing_token`, sends with bounded concurrency (`WEBHOOK_DELIVERY_CONCURRENCY`, default 8), and finalises under a
  row lock only if status, token and lease owner still match; otherwise it records a `FENCED` attempt and changes
  nothing. Classification: 2xx ⇒ DELIVERED (the only acknowledgement); 408/429 and 5xx, timeouts, network and TLS
  errors ⇒ RETRY with exponential backoff and jitter in [d/2, d] (10 s base, 1 h cap); other 4xx ⇒ QUARANTINED
  (`HTTP_4XX_PERMANENT`); 3xx ⇒ QUARANTINED (`REDIRECT_REFUSED`, never followed); unsafe destination / invalid URL /
  oversized payload ⇒ QUARANTINED; retries exhausting `max_attempts` (`WEBHOOK_DELIVERY_MAX_ATTEMPTS`, default 8)
  ⇒ QUARANTINED (`MAX_ATTEMPTS_EXCEEDED`). A delivery whose subscription is no longer ACTIVE is CANCELLED without a
  request. Shutdown stops new claims; in-flight attempts finish (bounded by the client timeout) and are recorded.
  A crashed worker's lease expires and any replica reclaims it with a newer token.
* **Pause / suspend / revoke**: `PAUSE`/`REVOKE` on a subscription and `SUSPEND`/`REVOKE` on its integration
  client cancel PENDING and RETRY deliveries in the same transaction.
* **Health**: after each finalised attempt the worker derives integration delivery health from the ten newest
  attempts (FAILING if the newest was quarantined or the three newest failed; DEGRADED if any failed; else
  HEALTHY), stores it in `partner_webhook_health` and emits `integration.health.changed.v1` through the outbox only
  when it changes. `GET /integrations/{id}/health` now includes `webhook_delivery` and reports the delivery status
  for an ACTIVE integration that is not HEALTHY.

### Tables (00040, additive)

* `partner_webhook_deliveries` — status machine `PENDING|IN_FLIGHT|DELIVERED|RETRY|QUARANTINED|CANCELLED` enforced
  by `business_partner_webhook_delivery_guard` (immutable identity/payload, version +1, fencing token and replay
  chain never move backwards, every claim advances the token, replays open a new chain, no deletes). CHECKs:
  DELIVERED requires a 2xx `ack_status`, `ack_at`, `delivered_at`; IN_FLIGHT requires a lease. Indexes for the due
  scan, lease recovery, per-subscription listing and per-integration counts.
* `partner_webhook_delivery_attempts` — append-only (statement trigger), one row per attempt incl. FENCED;
  status code, failure class, redacted detail, fencing token, signature count, duration. No secrets, signatures
  or response bodies.
* `partner_webhook_replays` — append-only replay records (requester, reason, prior status, chain).
* `partner_webhook_health` — derived, versioned delivery health per integration client.
* Runtime role (`scripts/database/business-operations-runtime-grants.sql`): no UPDATE/DELETE/TRUNCATE on attempts
  and replays; no DELETE/TRUNCATE on deliveries and health (asserted by the script and by
  `TestPartnerWebhookRuntimeGrantsKeepEvidenceImmutable`).

### APIs (company scoped, `/api/v1/business`)

| Method | Path | Capability | Notes |
|---|---|---|---|
| GET | `/integrations/{id}/webhooks/{record_id}/health` | integrations:read | 24 h success rate (bps), last success/failure + class, backlog, quarantined/delivered/cancelled |
| GET | `/integrations/{id}/webhooks/{record_id}/deliveries` | integrations:read | filters `status`, `event_type`; `limit` 1-100, `offset` |
| GET | `/integrations/{id}/webhooks/{record_id}/deliveries/{delivery_id}` | integrations:read | payload snapshot, attempts across chains, replays |
| POST | `/integrations/{id}/webhooks/{record_id}/deliveries/{delivery_id}/replay` | integrations:replay + recent MFA | DELIVERED/QUARANTINED only, ACTIVE subscription, version + reason + Idempotency-Key; same id, new chain; audited |
| POST | `/integrations/{id}/webhooks/{record_id}/signing-secret-rotation` | integrations:write + recent MFA | START (resolvable successor ref) / COMPLETE (`previous_valid_hours` 1-168, default 24) / CANCEL |

`integrations:replay` is a new elevated capability, seeded for organisation owners at registration; other members
need an explicit grant. Existing organisations' owners must be granted it through the roles/grants APIs. All routes
are in OpenAPI and Postman (generated) and checked by `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman`.

## 2. Security

* **Secrets**: subscriptions store secret-manager reference names only (`signing_secret_reference`,
  `next_signing_secret_reference`, `previous_signing_secret_reference`). `webhooks.SecretResolver` resolves them;
  production uses `FileSecrets` over the explicitly configured `WEBHOOK_SIGNING_SECRETS_DIR` (a mounted
  secret-manager volume; traversal and symlink escapes refused, ≥ 32 bytes). Unset ⇒ every resolution fails closed
  (VERIFY 503, deliveries RETRY with `SECRET_UNAVAILABLE`). Secret values never reach the database, events, logs,
  API responses or error strings (errors are redacted).
* **SSRF-safe client** (`webhooks.Client`): https only, no credentials/fragments, port 443 or ≥ 1024; the host is
  resolved by the client and the URL is refused if *any* answer is loopback, RFC 1918, link-local, CGNAT, reserved,
  documentation, benchmark, multicast, unspecified, IPv6 ULA, IPv4-mapped/NAT64/6to4/Teredo or a cloud metadata
  address (169.254.169.254, fd00:ec2::254, 100.100.100.200). It dials only the vetted IP literal (the transport never
  re-resolves, so DNS rebinding cannot redirect a vetted connection) and a `net.Dialer.Control` hook re-checks the
  actual socket address at connect time. TLS uses SNI and certificate verification against the hostname (TLS ≥ 1.2).
  No proxy, no redirects, no keep-alive reuse across tenants, 5 s connect, 15 s total, 256 KiB request, 64 KiB
  response read. URLs (which may carry partner tokens) are omitted from errors.
* **Test-only loopback**: `ClientConfig.AllowLoopbackForTests` permits loopback (and nothing else) so httptest TLS
  receivers can be reached; `NewClient` rejects it unless `Environment == "test"`, and `LoadSender` (the only
  configuration path) never sets it.

## 3. Receiver verification guide

Each delivery is `POST` `application/json` with:

| Header | Meaning |
|---|---|
| `X-CF-Webhook-Id` | stable logical delivery id — identical on retries and replays; use it to deduplicate |
| `X-CF-Webhook-Timestamp` | Unix seconds when this attempt was signed |
| `X-CF-Webhook-Signature` | `v1=<hex>[,v1=<hex>]` — HMAC-SHA256(secret, timestamp + "." + raw body) |
| `X-CF-Event-Type` | e.g. `reservation.created.v1` |
| `X-CF-Schema-Version` | numeric `vN` of the event type |

Verify before parsing:

1. Read the raw body bytes (do not re-serialize).
2. Reject if `|now − X-CF-Webhook-Timestamp| > 300 s` (replay window).
3. Compute `hex(HMAC_SHA256(secret, timestamp + "." + body))` and accept if it equals **any** `v1=` value, using a
   constant-time comparison. During rotation two signatures are sent (current + successor, then new + predecessor
   for the grace window), so a receiver may switch secrets at any point.
4. Deduplicate on `X-CF-Webhook-Id`; answer 2xx only after durably accepting. Any non-2xx is not an
   acknowledgement; 4xx other than 408/429 quarantines the delivery (operators can replay after fixing).

Ownership challenge: answer `X-CF-Event-Type: cf.webhook.verification` requests (same signature scheme) with
`200 {"challenge": "<challenge from the body>"}`.

## 4. Tests and results (local, real PostgreSQL 127.0.0.1:55442, embedded JetStream, httptest TLS receivers)

Environment: `GOWORK=off`, `CF_REQUIRE_INTEGRATION=1`, `CF_TEST_POSTGRES_URL=postgres://postgres@127.0.0.1:55442/postgres`.

| Test | What it proves | Result |
|---|---|---|
| `internal/integrations/webhooks` unit tests (7) | address policy incl. metadata/ULA/mapped/NAT64; URL policy; loopback option refused outside `test`; private, metadata and mixed DNS answers refused at dial; connect-time `Control` re-check; request size bound; HMAC + dual signatures + 5-minute window; projection allow-list; registry; backoff bounds; health derivation; file secret traversal/length; rotation key order | PASS |
| `TestPartnerWebhookSignedDeliveryFilteringTenantIsolationAndRotation` | registry validation at create; service-set fields refused; PENDING_VERIFICATION receives nothing; non-echoing endpoint fails VERIFY; protected attributes immutable via transitions; one signed delivery verified by an independent stdlib verifier; headers and body; no free text or counterparty data; event-type filtering; org B never receives org A's event and cannot read its deliveries; rotation START dual signature, COMPLETE new + predecessor; health/list/detail APIs | PASS |
| `TestPartnerWebhookUnsafeDestinationsRejectedAtCreateVerifyAndDial` | private/loopback/metadata/ULA/mapped/CGNAT literals and http refused at create; hostnames resolving to 127.0.0.1, 169.254.169.254 or a mixed answer refused at create; DNS rebinding (public at create, loopback at VERIFY) refused with `UNSAFE_DESTINATION`; dial-time refusal by a production-shaped dispatcher quarantines without contacting any listener | PASS |
| `TestPartnerWebhookRetryQuarantineMaxAttemptsNoAckAndReplay` | 503→200 retried then DELIVERED with attempt history and identical id/body; 429 retried; 400 quarantined with no retry; integration health FAILING and `integration.health.changed.v1` emitted; max attempts ⇒ `MAX_ATTEMPTS_EXCEEDED`; 302 quarantined (not followed); timeout retried with no ack; DB CHECK refuses DELIVERED without 2xx; replay refused for a member without `integrations:replay` (403), bad reason/version refused; owner replay keeps the id, opens chain 1, is recorded and audited; attempts immutable; deliveries undeletable | PASS |
| `TestPartnerWebhookConcurrencyFencingDuplicatesPauseRevokeAndRestart` | two concurrent dispatchers send each of 10 deliveries exactly once; stale worker past its lease is FENCED and cannot overwrite the newer attempt; fencing token cannot move backwards; duplicate source event (even after losing the dedupe record) ⇒ one delivery; forged envelope refused; crashed worker's expired lease recovered; graceful shutdown finishes and records the in-flight attempt; PAUSE cancels pending and nothing is sent; dispatcher cancels for a subscription that became inactive; REVOKE cancels pending | PASS |
| `TestPartnerWebhookRuntimeGrantsKeepEvidenceImmutable` | operator runtime-grants script privileges on the four new tables | PASS |
| `TestAnnexDPartnerCredentialsWebhooksRotationAndRevocation` (updated) | VERIFY now performs a real signed challenge against a TLS receiver | PASS |
| The six webhook tests above with `-race` | no data races | PASS |
| `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman`, `TestBusinessReservationRuntimeRoleCannotRewriteFinancialOrSourceHistory` | routes = OpenAPI = Postman (1011); existing runtime-grant assertions | PASS |
| `TestOutboxMigrationFromEmptyDatabase` | pins the latest migration version; updated 39 → 40 | PASS (after update) |
| Contract generators `--check` (operations `--validate`, events, database catalogue, ops domains, API inventory) | generated artifacts in sync | PASS |

Full module run `go test -count=1 -timeout 60m ./...`: every package passed except `tests/integration`, where the only
failure was `TestOutboxMigrationFromEmptyDatabase` (latest-version pin 39); after updating the pin it passes. See
the commit report for the confirming re-run.

## 5. What remains external

* Real partner endpoints and their TLS certificates (all receivers in tests are local httptest servers).
* The production secret manager and its mount at `WEBHOOK_SIGNING_SECRETS_DIR`; secret provisioning/rotation in
  the secret manager itself (Business only references and resolves).
* NATS operator permissions for the new durable consumer `business-operations-partner-webhooks-v1` on the existing
  Business stream (filter subjects `realestate.business.<registry type>`), applying migration 00040 and the updated
  runtime-grants script in staging/production, and granting `integrations:replay` to owners of existing
  organisations.
* Metrics (`partner_webhook_attempts_total`, `partner_webhook_attempt_duration_ms`, `partner_webhook_claims_total`,
  `partner_webhook_deliveries_created_total`) are emitted through the shared observability package; dashboards and
  alerts are operator work.
