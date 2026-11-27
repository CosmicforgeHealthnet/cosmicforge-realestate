# Individual Owner — consumed event compatibility matrix

This matrix covers the seven event families that individual-owner-service
consumes (§10.1). It states which producer is authoritative, which contract
version each consumer accepts, and what evidence exists at each level. Fake
adapters and in-process fixtures never count as live integration.

Levels: **LOCAL** = in-process against real PostgreSQL; **CONTRACT** = fixture
validated against the producer's published JSON Schema; **REAL-PROCESS** =
the real producer binary publishes over JetStream and the owner worker
consumes it (tests/e2e). Staging and production are not certified.

## Matrix

| # | Family (durable consumer) | Producer | Accepted types (v1 only) | Producer schema | Consumer contract | Status |
|---|---|---|---|---|---|---|
| 1 | `verification.*` (`individual-owner-service--verification`) | verification-service (implemented) | `submitted`, `processing`, `manual_review_required`, `verified`, `rejected`, `expired` | `contracts/events/verification/*.v1.schema.json` | `verificationPayload` | LOCAL PASS · CONTRACT PASS · REAL-PROCESS PASS (`verified`) |
| 2 | `media.*` (`individual-owner-service--media`) | media-document-service (implemented) | `ready`, `rejected`, `deleted` | `contracts/events/media/*.v1.schema.json` | `ApplyMediaEvent` payload | LOCAL PASS · CONTRACT PASS · REAL-PROCESS PASS (`deleted`) |
| 3 | canonical `finance.*`, historical `payment.*` (`individual-owner-service--payment`) | payment-service (implemented Financial Core) | 17 supported canonical v1 types; legacy `intent.updated`/`refund.updated` only for historical bindings | `contracts/events/payments/*.v1.schema.json` (34 published schemas) | Signed Core truth readback, original binding/aggregate, lease/retry, immutable resource IDs; no legacy updates to Core-bound intents | LOCAL / CONTRACT; actual process + JetStream collection/allocation/recovery evidence; provider/production gates remain |
| 4 | `manager.mandate.*`, `manager.activity.*` (`individual-owner-service--property-manager`) | property-manager-service (stream `property_manager`, which owns `manager.mandate.>` and `manager.activity.>` in addition to `property_manager.>`) | `mandate.responded`, `activity.recorded` | `contracts/events/property-managers/manager.{mandate.responded,activity.recorded}.v1.schema.json` | `ManagerResponseEvent`, `ManagerActivityEvent` | LOCAL PASS · CONTRACT PASS · REAL-PROCESS PASS |
| 5 | `artisan.quote.*`, `artisan.job.*` (`individual-owner-service--artisan`) | artisan-service (stream `artisan`) | `quote.submitted`, `job.event_recorded` | `contracts/events/artisans/artisan.{quote.submitted,job.event_recorded}.v1.schema.json` | `ArtisanQuoteEvent`, `ArtisanJobEvent` | LOCAL PASS · CONTRACT PASS · REAL-PROCESS PASS |
| 6 | `professional.engagement.*` (`individual-owner-service--professional-services`) | professional-services-service (stream `professional`; was wrongly `professional_services`) | `engagement.updated` | `contracts/events/professionals/professional.engagement.updated.v1.schema.json` | `ProfessionalUpdateEvent` | LOCAL PASS · CONTRACT PASS · REAL-PROCESS PASS |
| 7 | `marketplace.listing.*` (`individual-owner-service--marketplace`) | marketplace-service (stream `marketplace`) | `listing.reported` | `contracts/events/marketplace/marketplace.listing.reported.v1.schema.json` | `ListingReportedEvent` | LOCAL PASS · CONTRACT PASS · REAL-PROCESS PASS |

The current payment consumer accepts only the canonical types documented in
[the consolidated integration closure](SECTIONS_12_13_INTEGRATION_CLOSURE.md).
Collection is a hint for signed original Core readback, never a paid/settled
business outcome. Customer wallet spend adopts its existing Core intent.
Reconciliation exceptions support both published aggregates: custody pool and
payment intent. Payout results retain original wallet/provider/pool correlation.
Duplicate and stale events use fresh truth; confirmed refund IDs are recomputed,
not incremented, and expired observation claims recover through the existing worker.

Families 4–7 are now published by their producers, which consume the owner
inputs they need from the owner stream (`REALESTATE_OWNER`; producers never
create or alter it and retry until it exists):

| Producer | Consumes from the owner (durable) | Projection (migration) | Producer routes | Publishes |
|---|---|---|---|---|
| property-manager-service | `manager.assignment.created/updated/revoked.v1` (`property-manager-service-owner-mandates`); producer must be individual-owner-service, `manager_domain` `property-manager` (Business managers ignored), `manager_ref_id` an ACTIVE local manager account; stale `assignment_version` ignored | `owner_mandates`, `owner_mandate_activities` (00003) | `GET /owner-mandates[/{id}]`, `POST /owner-mandates/{id}/accept|decline` (PROPOSED only, `version`-checked, final, idempotent), `POST /owner-mandates/{id}/activities` (ACTIVE/EXPIRING and within term) | `manager.mandate.responded.v1`, `manager.activity.recorded.v1` |
| artisan-service | `maintenance.request.created/updated.v1` (`artisan-service-owner-work`); stale `request_version` ignored | `owner_work_requests`, `owner_work_quotes`, `owner_job_events` (00003) | `GET /owner-work-requests[/{id}]` (open platform requests for every artisan; assigned requests and warranty claims for the named provider only), `POST /owner-work-requests/{id}/quotes` (one per artisan; rejected when cancelled or assigned elsewhere), `POST /owner-work-requests/{id}/job-events` (assigned provider only) | `artisan.quote.submitted.v1` (`external_quote_ref` = local quote id), `artisan.job.event_recorded.v1` (`event_id` = local record id) |
| professional-services-service | `owner.professional_appointment.updated.v1` (`professional-services-service-owner-engagements`); `professional_ref` = profile id or account id of an ACTIVE professional; stale `appointment_version` ignored | `owner_engagements`, `owner_engagement_updates` (00003) | `GET /owner-engagements[/{id}]`, `POST /owner-engagements/{id}/updates` (owner state rules mirrored; `licence_ref` only from the Verification credential; REPORT needs a current credential) | `professional.engagement.updated.v1` |
| marketplace-service | `listing.published/updated/paused/withdrawn.v1` (`marketplace-service-owner-listings`); ordered by `version_no` then `occurred_at` | `owner_listings`, `owner_listing_reports` (00005) | `POST /listings/{id}/reports` (customer; PUBLISHED owner listings only; same customer+listing+type within 24h returns the original report, no event) | `marketplace.listing.reported.v1` |

Every producer commits state, audit and outbox in one transaction, applies
consumed events exactly once (`processed_events` in the handler
transaction) and terminates a wrong producer, an unknown type or an invalid
payload (`events.Permanent`). `TestUpstreamFixturesMatchProducerSchemas`
validates producer-shaped fixtures of all six consumed types against the
producers' schemas and delivers them to the consumer.

### Subject layout decisions

- property-manager-service's stream owns `manager.mandate.>` and
  `manager.activity.>` (`domainkit.ExtraSubjects`), because the owner contract
  fixed those event names; the owner stream keeps `manager.assignment.>`.
- The owner's professional appointment event moved to the owner namespace as
  `owner.professional_appointment.updated.v1` (same payload): two JetStream
  streams cannot share subjects, and professional-services-service owns
  `professional.>` (it publishes its own `professional.appointment.updated.v1`
  for Business appointments). No consumer of the old owner subject existed.
- JetStream also rejects overlapping subjects inside one stream, so owner
  `owner.*` families are covered by `owner.>` only.
- `TestOwnerStreamDisjointFromProducerStreams` checks the owner stream
  against itself and against business (`business.>`, `business_operations.>`),
  payment (`finance.>`), verification, media, notification and every
  domainkit stream (`property_manager.>` + `manager.mandate.>` +
  `manager.activity.>`, `artisan.>`, `professional.>`, `admin.>`,
  `marketplace.>`). The real-JetStream producer tests create both streams on
  one broker.
- Fixed (2026-11-27, commit `b02697a`): the payment consumer named stream
  `payment`, which no service creates (payment-service owns `finance`), so
  with a Payment URL configured the owner worker never became ready and
  family 3 could not start in a real deployment. It now binds to `finance`
  and subscribes only to the published `finance.*` subjects; legacy
  `payment.*` types stay accepted by the handler for historical bindings but
  are never published, so they are not subscribed.
  `TestConsumersBindToProducerOwnedStreams` (fails on the old binding) checks
  every owner consumer's stream and filter subjects against the producer's
  real stream.

### Evidence

- LOCAL/CONTRACT (real PostgreSQL): owner `TestUpstreamFixturesMatchProducerSchemas`,
  `TestUpstreamEventsCannotCorruptState`, `TestEventConsumersApplyOnceThroughUseCases`;
  producers `TestOwnerMandateProjectionResponseActivityAndRevocation`,
  `TestOwnerWorkOpenQuotingAssignmentAndJobEvents`,
  `TestOwnerEngagementProjectionAndProviderUpdates`,
  `TestOwnerListingProjectionAndCustomerReports` (every produced event is
  validated against its published schema).
- Real JetStream (embedded broker): `TestOwnerMandatesOverRealJetStream`
  (consumer waits for the owner stream, forged producer rejected, duplicate
  publish applied once, broker restart), `TestOwnerWorkOverRealJetStream`,
  `TestOwnerEngagementsOverRealJetStream`, `TestOwnerListingsOverRealJetStream`.
- REAL-PROCESS: `tests/e2e` `TestOwnerConsumedFamiliesLiveAcrossRealProducers`
  (all four producers + owner + verification/media/notification + gateway +
  JetStream): mandate → accept → owner ACTIVE; activity → owner history;
  maintenance → quote → owner; approval → job events → owner job status;
  appointment → quote → owner; customer report → owner listing report;
  duplicate redelivery, forged producer, wrong manager/provider references,
  broker outage plus owner worker crash applied once; owner revocation
  blocks the manager. PASS locally (`go test -race`, Windows host, notification via
  the harness SMTP capture), 396 s.

The signed simulators and payloads certify local boundary behavior only. Real
notification/verification/media evidence is retained at its original source SHA.
Historical generic `payment.*` payloads remain reserved; Core is not asked to
publish invented legacy events. Unknown references retry until their source binding
is committed; wrong source, aggregate or version is rejected.

## Safety rules (all families)

| Threat | Guard | Evidence |
|---|---|---|
| Invalid producer identity | Envelope `producer` must equal the authoritative service. Verification and media also check `aggregate_type`. Violations are terminated as poison and never applied. | `TestUpstreamEventsCannotCorruptState`, `TestEventConsumersApplyOnceThroughUseCases` |
| Unknown schema version | Each consumer has a type allowlist (v1 only); an unknown type or `.vN` is terminated. A payload `schema_version` other than 1 is terminated. A payload status that disagrees with its type (verification, media) is terminated. | `TestUpstreamEventsCannotCorruptState` |
| Duplicate delivery | `processed_events (consumer, event_id)` is written in the same transaction as the effect. | All consumer tests, plus real-process `processed_events` = 1 |
| Out-of-order delivery | Verification: status rank, never backwards; `EXPIRED` only after `VERIFIED`. Media: `DELETED` is terminal and `REJECTED` never becomes `READY` (SQL guard). Payment: per-intent `updated_at` watermark (`payment_intent_watermarks`, migration 00016) on events and read-backs; `updated_at` is required. Unknown references are retried, never dropped. | `TestUpstreamEventsCannotCorruptState` (mutation-checked: removing the media guard or the payment watermark makes it fail) |
| Business rejection | 4xx outcomes other than 404/503 are terminated and logged. 404 is retried as possibly not yet committed. | `consumerOutcome` |

## Defect found by the real-process run

The owner service checks that identity evidence belongs to the caller by
reading the file's metadata from media-document-service. Media classifies
`VERIFICATION_DOCUMENT` as `ADMIN_RESTRICTED` by default, which hides it from
the owner service, so the real stack returned `422 MEDIA_NOT_FOUND`. The fake
media adapter had masked this. verification-service only checks the owner
*domain*, so removing the owner-side check would let one owner submit another
owner's document. The client contract is now documented on
`POST /verification`: upload identity evidence with
`access_classification: DOMAIN_RESTRICTED`, which media policy lets only the
owning domain's service, admins and verification-service read. The E2E
exercises this path.

## Remaining to certify

- Families 4–7 in staging (stream provisioning, consumer lag alerts).
- Manager discovery (`/managers/search`) is still unavailable: the owner
  types the manager's account id (`manager_ref_id`) into the proposal.
- Real-process coverage of the other verification and media types, such as
  `rejected` and `expired`. These have CONTRACT PASS (schema plus consumer) but
  not REAL-PROCESS evidence.
- Staging: JetStream stream and consumer provisioning, redelivery limits, and a
  dead-letter alert on terminated messages.
