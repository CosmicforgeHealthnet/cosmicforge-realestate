# Candidate property read API

Use the [canonical API definition](../../../contracts/public/openapi/property-operations.v1.yaml) through the configured gateway. The [mobile permission index](screen-api-permission-index.csv) records actual client coverage separately. Its `REFERENCE_ONLY` designation does not authorize a call or attest that a client implements it.


## Professional work and canonical sign-in

The API also serves sign-in, set-up, step-up, identity linking, the lists of legal contexts and property references, and the whole of each origin's work with professionals. [Identity and authorization](identity-linking-and-authz-model.md) states the order of checks. [The frontend handoff](frontend-handoff.md) gives the sequence for a client. Migration 00009 must be applied before this version starts, and the API reports not ready without it.

## Selecting a property

1. Use the current Property Operations session to select an authorized workspace with `POST /api/v1/property-operations/workspaces/{id}/switch`.
2. With the resulting workspace token, get `/api/v1/property-operations/workspaces/{id}/properties`. Use a canonical property ID returned for that workspace. A matching name or street address gives no authority.
3. Use the appropriate feature path below. Every entry in this property-view section is `GET` only. The gateway signs the account, session and selected workspace. The service checks the live account session, linked source account, legal workspace, membership, property grant and source session. A source-backed grant also requires matching current verification evidence. The checked alias must resolve to exactly one property for the selected origin. For an imported grant, the current case must match its recorded authority reference, account, origin, legal workspace and original property alias. A reassigned alias or replaced authority reference invalidates that evidence for both the canonical list and the detail. A separately issued grant without imported title evidence still needs an active membership, an unexpired grant and the original source permission for feature reads.
4. Verify `X-Canonical-Property-ID` equals the requested canonical ID on success. A source `id`, `property_id` or utility account ID in the body retains its original meaning. Never substitute it for the canonical path ID. Success responses carry `Cache-Control: no-store`. Discard state on a workspace change or loss of access.

## Renewing an imported grant

After a verified change of title case or company representative, select the same workspace and call `POST /api/v1/property-operations/workspaces/{id}/properties/import-origin` with the original `origin` and `source_property_id`. The current owner or representative needs a live source session and membership. The service obtains the current case from Verification, checks the local title again and preserves the canonical property ID. A change of representative requires the same legal company. The former representative loses access through that grant.

A different verified case can replace expired title evidence. For the same case, a newly observed deadline may shorten the grant. It cannot extend the prior deadline, even when the response has no expiry. Each change records one `ORIGIN_PROPERTY_REFRESHED` audit event. Identical retries add none. A restricted property, a revoked grant or a mismatch in the original evidence stops the refresh. Independent grants keep their existing authority and deadline. Refresh the property list after success.

## Personal property reads

Append the suffix to `/api/v1/property-operations/personal/properties/{id}`. The original Owner service checks the active relationship to that exact source property. An owner or co-owner can read by role. An authorized representative needs the indicated source capability while their relationship is current. A role on the canonical workspace cannot give the representative additional rights. A Property Manager mandate still requires the separate service path and its own authority.

| Suffix | Optional single-value parameters | Original Owner permission |
| --- | --- | --- |
| Base detail | None | `property.view` |
| `/history` | `cursor`, `limit` | `property.view` |
| `/ownership` | None | Ownership read for an owner, co-owner or representative with `property.view` |
| `/parcels` | None | `property.view` |
| `/units` | `include_archived` | `property.view` |
| `/observations` | `kind` | `property.view` |
| `/assets` | `include_retired` | `assets.manage` |
| `/preventive-schedules` | None | `assets.manage` |
| `/utilities` | None | `utilities.manage` |
| `/meter-readings` | `utility_account_id` | `utilities.manage` |
| `/utility-bills` | `utility_account_id` | `utilities.manage` |

Use `/utilities` to obtain a source utility account ID. On readings and bills, omitting the selector returns the property collection. Supplying it requires a canonical lower-case UUIDv7. The database matches both the source property and account, so an account belonging to a second property selects no rows even if the same person owns both. For observations, use `LAND_INSPECTION`, `LAND_ISSUE`, `COMMERCIAL_INSPECTION` or `FIT_OUT_REQUEST`. Omit `kind` for all observation types. The source caps results at 500 readings, 500 bills or 200 observations. Preventive schedules omit retired schedules.

A personal collection response has the original Owner array and page fields. For example, a valid selector that matches no readings yields

```json
{"data":[],"page":{"next_cursor":null,"has_more":false}}
```

Only history accepts a continuation cursor here. The other personal lists preserve the underlying bounded collection behavior. Base detail and ownership each return one object under `data`.

## Business property reads

Use `/api/v1/property-operations/business/properties/{id}` for an authorized Business property with `property:read`. The nested `/facilities`, `/room-types`, `/rooms` and `/units` collections require `structure:read`. The source session must bind to the exact organisation for the selected workspace. Inventory authorization checks the parent and each returned node. Optional `limit`, `offset`, `state`, `q` and `branch_id` narrow results within that organisation and parent. A page may contain fewer authorized items than the limit. The object under `data` contains `items`, `limit` and `offset`. These are separate from personal array pages and the canonical workspace list cursor.

### Property inventory graph

Use the canonical property ID from the selected Business workspace as `{id}` for both graph requests. The two endpoints share a property boundary and direct permission checks. Each request uses its own consistent, read-only snapshot of the Business inventory and membership. The result uses source node IDs inside `data` and the canonical ID in `X-Canonical-Property-ID`.

| Request under `/api/v1/property-operations/business` | Response |
| --- | --- |
| `GET /inventory-nodes/{id}/hierarchy` | `root_id`, visible `items` sorted by source ID, `active_counts_on_page`, `limit` and `offset`. The limit defaults to 50 and ranges from 1 to 100. Offset defaults to zero and ranges from 0 to 100000. Filtering by permission precedes paging. |
| `GET /inventory-nodes/{id}/summary` | `root_id`, `visible_count`, `counts_by_kind`, `active_counts_by_kind` and `counts_by_state` over the complete visible graph. No query parameters. |

The root must be a property in the bound organisation. Its physical descendants may include buildings, floors, units, room types, rooms, facilities and equipment. A `PORTFOLIO` item means this property is a direct member. The graph never follows that portfolio to its other properties. The interactive limit is 10,000 candidates. A source portfolio, room, asset or property ID does not substitute for the canonical ID.

A direct, current Business membership needs `structure:read` on every included node and `property:read` on the root. Portfolios additionally require `portfolio:read` and assets require `assets:read`. The source resolves the branch, department, team and inventory ancestors for each decision. Explicit denials still apply. Property Manager mandates, temporary delegations and emergency elevation cannot supply missing permissions for these two reads. The original Business endpoints retain their existing policy.

Each visible item supplies only the source ID, kind, name, state, version and visible physical parent or room type links. A visible link can reference another results page. Hidden nodes do not contribute to counts or appear as link targets. The graph has no reservation, guest, payment or media fields. A separate [signed fixture](../../../services/property-operations-service/internal/app/graph_fixture_test.go) checks the property boundary, sibling isolation, branch mismatch, department denial, room classifications, asset scope, revocation and paging.

## Failure handling and checks

Reject unknown or duplicate filters. Empty utility selectors and empty observation kinds are invalid. A malformed filter returns 400. A missing or expired canonical session requires authentication. A missing capability can return 403. An unavailable property, workspace, source grant or relationship can return 404. Treat these denials as a stop. Do not retry the same action under another workspace, source URL or service identity.

The [route tests](../../../services/property-operations-service/internal/app/property_operations_reads_test.go) cover path translation, callers and permitted filters. [TestCanonicalMaintenanceOriginFixture](../../../services/property-operations-service/internal/app/maintenance_fixture_test.go) checks the Owner representative boundary, property isolation, selector handling, project payment scope, mismatched verification, ambiguous or reassigned aliases and revocation. Both this test and `TestCanonicalBusinessPropertyGraphFixture` send signed gateway requests to retained handlers through the in-process canonical router.

From `services/property-operations-service`, configure `CF_TEST_POSTGRES_URL` for a disposable PostgreSQL instance with database creation rights and set `CF_REQUIRE_INTEGRATION=1`. Run `go test -count=1 -run '^TestCanonical(MaintenanceOrigin|BusinessPropertyGraph)Fixture$' ./internal/app`. Each test creates and drops a unique database with the selected private origin schema and the canonical migrations. The ordinary package suite and the CI regression overlay include both tests. The real-process suite separately checks startup with the required database name. Device, deployment and write operations require separate evidence.
