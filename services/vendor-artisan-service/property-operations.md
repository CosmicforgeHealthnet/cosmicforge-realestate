# Vendor & Artisan property source binding

Both `cmd/api` and `cmd/worker` select the source clients before composing their modules. Leaving `PROPERTY_OPERATIONS_SERVICE_URL` unset retains the separate `INDIVIDUAL_OWNER_SERVICE_URL` and `BUSINESS_OPERATIONS_SERVICE_URL` clients, prefixes and audiences.

Setting `PROPERTY_OPERATIONS_SERVICE_URL` to an HTTP(S) origin selects one upstream with the `property-operations-service` audience. Any configured old URL must match that origin, allowing a single trailing slash. Invalid, credential-bearing, split or path-bearing origins fail startup. Both clients require the `artisan-service` signer and `artisan` semantic domain. The selection applies to all routes below and has no legacy fallback. A deployment needs the canonical receiver to trust the existing Artisan signing key before opting in.

## Outbound client inventory

The suffixes below are relative to the selected source prefix. The allowlist in `internal/usecases/property_operations.go` covers six personal and eight business operations. The exact partner record domains are part of the allowlist. Business requests carry the signed organization and no actor claim. Where needed the provider account is supplied in the query or body. Personal requests carry no organization. Their signed actor depends on the individual operation.

| Code in `internal/usecases` | Origin | Operation | Authority |
| --- | --- | --- | --- |
| `owner.go` | Personal | `GET /maintenance-jobs/{job}/provider-payment` | Assigned Artisan |
| `asset_service.go` | Personal | `GET` and `POST /maintenance-jobs/{job}/asset-service` | Assigned Artisan |
| `resident_visits.go` | Personal | `GET /resident-visits/{occupancy}/authority` | Original Marketplace resident |
| `managed_supply.go` | Both | `GET /managed-supply/{command}` | Personal service-only or Business organization, source verifies the command grant |
| `business_procurement.go` | Both | `GET /procurement/requests/{request}` | Personal service-only or Business organization, source verifies request and approval |
| `business_payment.go` | Business | `GET /provider-assignments/{assignment}/payment` | Assignment account |
| `asset_service.go` | Business | `GET` and `POST /provider-assignments/{assignment}/asset-service` | Assignment account |
| `partner_work_reports.go` | Business | `GET /partner-records/provider_assignment/{assignment}` and `POST /partner-records/provider_assignment/{assignment}/transitions` | Assignment account and explicit work report |
| `artisan.go` | Business | `POST /partner-records/vendor_quote/{quote}/transitions` | Quote counterparty, work order, property and evidence |

The personal prefix changes from `/internal/v1/owner` to `/internal/v1/property-operations/personal`. The business prefix changes from `/internal/v1/business-supply` to `/internal/v1/property-operations/business`. The caller, producer identities and existing `artisan-service:account:` references do not change. Owner job events and personal quotes still use the transactional outbox. The HTTP binding creates no new caller grants or payment authority.

Uncertain Business assignment reports retain their stored attempt, action and evidence. The worker asks the same authority for the assignment before applying any deferred result. A mismatched Business quote receipt leaves the quote open. A retry uses the same `artisan-quote:` key and requires the source to confirm the amount, currency, evidence and exact origin references. A timeout does not trigger a retry against another origin. There is no separate quote reconciliation worker.

## Reverse requests and source events

Origin modules calling Vendor & Artisan currently retain their own `individual-owner-service` or `business-operations-service` signing identity and the `artisan-service` audience. The opt-in changes outbound destinations only. A raw `property-operations-service` caller has no inbound privilege under this contract. The two origin signing keys remain separate until a successor origin-proof contract is accepted. Do not satisfy a missing origin key by trusting an unqualified new sender.

The following operations under `/internal/v1` accept the indicated source signers, subject to the existing action, participant and organization checks. Some also accept unrelated named counterparts through independent contracts.

| Origin signer | Method and path |
| --- | --- |
| Both | `GET /artisans/search` |
| Both | `POST /vendor-artisan/project-supply/evidence` |
| Both | `GET /vendor-artisan/managed-supply/{products,services,equipment,vendors}` |
| Both | `POST /vendor-artisan/procurement/requests`, `GET /vendor-artisan/procurement/requests/{id}`, `POST /vendor-artisan/procurement/awards` |
| Both | `POST /vendor-artisan/managed-supply` |
| Both | `GET /vendor-artisan/managed-supply/{id}/status` and `POST` to `decision` or `accept` under the same ID |
| Both | `GET /vendor-artisan/managed-supply/{id}/visit`, `GET` and `POST` on `visit/feedback`, `POST` on `visit/{evidence,authorize,revoke,no-show,accept,rework}` |
| Business | `GET /vendor-artisan/managed-supply/wholesale`, `GET /work-requests/by-assignment/{id}` and `POST /accounts/{id}/status` |

The durable `artisan-service-owner-work` consumes `maintenance.request.created.v1` and `maintenance.request.updated.v1` from the Owner producer. `artisan-service-business-work` consumes `maintenance.assignment.updated.v1` and `maintenance.quote.updated.v1` from Business. Broker filters, expected producer IDs, source versions and database keys stay as before. No dual publication or second consumer is enabled here.

## Verification scope

`TestPropertyOperationsBinding`, `TestPropertyOperationsIdentityIsolation`, `TestPropertyOperationsRejectsUnqualifiedInbound` and `TestPropertyOperationsSignedRoutes` cover URL selection, route-level delegation and audience isolation. `TestPropertyOperationsProviderAuthority` uses gateway-signed requests, projection events with identical source job IDs, a migrated test database and a verifying HTTP double. It exercises assigned payment readbacks and recovery after an unknown Business write. `TestArtisanWorkLifecycleReportsToBusinessBeforeLocalCommit` also checks rejection of mismatched quote receipts in the legacy mode. These tests do not replace a full gateway and consolidated service rehearsal.
