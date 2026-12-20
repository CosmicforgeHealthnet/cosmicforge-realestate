# Property Manager source binding

Both `cmd/api` and `cmd/worker` select the source clients before composing their modules. Leaving `PROPERTY_OPERATIONS_SERVICE_URL` unset retains the separate `INDIVIDUAL_OWNER_SERVICE_URL` and `BUSINESS_OPERATIONS_SERVICE_URL` clients, prefixes and audiences.

Setting `PROPERTY_OPERATIONS_SERVICE_URL` to an HTTP(S) origin selects one upstream with the `property-operations-service` audience. Any configured old URL must match that origin, allowing a single trailing slash. Invalid, credential-bearing, split or path-bearing origins fail startup. Both clients require the Property Manager signer. The selection applies to all routes below and has no legacy fallback. A deployment needs the canonical receiver to trust the Property Manager signing key before opting in.

| Source in the PM mandate | Legacy internal prefix | Canonical internal prefix | Signed delegation |
| --- | --- | --- | --- |
| `OWNER` | `/internal/v1/owner` | `/internal/v1/property-operations/personal` | Property Manager actor and account ID, no organization |
| `BUSINESS` | `/internal/v1/business-supply` | `/internal/v1/property-operations/business` | Organization ID, no delegated personal actor. The source contract identifies the manager in a body or query where required. |

The assignment, property, manager, permission version, organization, source, digest, command ID and idempotency key retain their original meaning. Readbacks and scheduled retries use the same source. An unavailable source or a receipt identifying a different command leaves the outcome pending. The existing readback protocol can resend a command on receipt absence, to that source with the original identity. Incoming producer identities, events and receiver allowlists are unchanged.

## Outbound client inventory

The suffixes below are relative to the selected source prefix. The allowlist in `internal/app/property_operations.go` covers 21 personal and 11 business operations. Only the manager-assignment domain is used on the generic partner-records route.

| PM code under `internal` | Source | Operation |
| --- | --- | --- |
| `commands/commands.go` and `fieldwork/portfolio.go` | Personal | `GET /manager-authorizations/{assignment}` |
| `delegation/business.go` and `fieldwork/portfolio.go` | Business | `GET /manager-authorizations/{assignment}` |
| `commands/commands.go` | Both | `POST /delegated-commands` and `GET /delegated-commands/{command}` |
| `commands/commands.go` | Both | `POST /manager-approval-requests`, `GET /manager-approval-requests/{request}` and `POST /manager-approval-requests/{request}/withdraw` |
| `fees/collection.go` | Both | `GET /manager-agreements/{agreement}/verified-revenue` |
| `commands/commands.go` | Personal | `GET /managed/properties/{property}/{kind}` for applications, commercial, deposit-obligations, land, listings, maintenance, professional-appointments, rent-obligations, sales, supply-handovers, tenancies and viewings |
| `providers/providers.go` | Personal | `GET /managed/maintenance/{request}` |
| `commands/commands.go` and `providers/providers.go` | Business | `GET /manager-records/{assignment}` |
| `reports/hospitality.go` | Personal | `GET /manager-assignments/{assignment}/hospitality-kpis` |
| `reports/hospitality.go` | Business | `GET /manager-kpis/{assignment}` |
| `delegation/business.go` | Business | `GET /partner-records/manager_assignment/{assignment}` and `POST /manager-assignments/{assignment}/maintenance-requests` |

`TestPropertyOperationsBinding`, `TestPropertyOperationsRejectsScopeConfusion` and `TestPropertyOperationsSignedRoutes` cover configuration, signed delegation and the route set. `TestPropertyOperationsMandates` uses gateway-signed sessions, a migrated test database and a loopback source double to exercise both mandate types, including lost responses, mismatched receipts and replay. It does not exercise a running gateway or the consolidated source database. `TestDelegatedCommandsAgainstOwnerSource` and `TestDelegatedCommandsAgainstBusinessSource` remain the default-mode checks.
