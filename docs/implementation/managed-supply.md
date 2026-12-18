# Manager supply requests and maintenance payment readback

## Manager authority

Use the authenticated prefix `/api/v1/property-manager`. Discovery and commands require an active Owner or Business mandate. Firm members also need the maintenance permission for that mandate. Use the existing approval request flow and recent step-up authentication. The manager cannot act as the supplier, release funds or create property access with these routes.

GET `/vendors`, `/artisans` and `/supply-offers` take `mandate_source` (OWNER or BUSINESS) and `mandate_id`. Supply offers support GOODS, SERVICE and RENTAL in `kind`. Take the source version from the response and use the exact listing ID and version. The vendor directory groups published goods by opaque vendor reference. No manager or occupant contact fields are shared.

| Action | POST path under `/mandates/{id}` | Additional payload fields |
| --- | --- | --- |
| SUPPLY_PURCHASE | `/purchase-requests` | `variant_id`, decimal string `quantity`, `unit` |
| SUPPLY_SERVICE | `/service-bookings` | `region`, `property_type`, `scope` |
| SUPPLY_RENTAL | `/rental-requests` | `starts_at` after the request deadline and integer `duration_units` |
| SUPPLY_RETURN | `/returns` | `original_command_id`, `scope` describing the reason, zero amount, original listing ID and the reservation version in `listing_version` |

Every payload includes `source_version`, `listing_id`, `listing_version`, `amount_minor`, `currency` (NGN) and a future `deadline` within 30 days and within the mandate. A supplied `unit_id` must belong to the property. Purchase amounts use the exact subtotal and rental amounts include the deposit. Service amounts are ceilings.

1. POST `/approval-requests` with the mandate source and ID, action, summary, full payload, and the same amount and currency at the top level. The owner or organisation reviews the exact request and approves via its existing `/manager-approval-requests/{id}/decision` endpoint.
2. POST the matching path in the table with `mandate_source`, `approval_request_id`, the identical `payload` and a new Idempotency-Key header. The source checks the permission version and live authority in its own transaction, consumes the approval once and saves the command receipt. Owner requires `maintenance.approve` and checks both the per-job limit and any monthly cap alongside maintenance approvals. Business requires `maintenance:write` and a positive `supply_limit_minor` in the manager assignment attributes. The Business cap is cumulative for that assignment. Missing limits deny spending.
3. GET `/mandates/{id}/supply-commands/{command_id}` to distinguish a committed source command from supplier acceptance. Signed Provider calls fetch the source receipt from `/internal/v1/owner/managed-supply/{id}` or `/internal/v1/business-supply/managed-supply/{id}` before reserving. Unknown outcomes remain pending. The existing PM worker retries delivery with a stable key and checks actor and staff authority again. A new read of an accepted command refreshes supplier status.
4. GET `/orders`, `/rentals` and `/warranties` with the mandate query parameters for the actor's recent requests and observation times. Suppliers see their own workspace projections under `/api/v1/vendor-artisan/vendor/managed-supply`.

## Owner and Business orders

Set `VENDOR_ARTISAN_SERVICE_URL` on Owner and Business to the Provider internal origin. Both also accept `ARTISAN_SERVICE_URL` for compatibility. Service signatures and the configured destination audience are required in each direction. Apply Owner migration 32, Business migration 50 and Provider migration 71 before enabling these routes. All three down migrations refuse to erase existing order evidence.

Use the prefix `/api/v1/owner/supply` or `/api/v1/business/supply`. Direct and delegated orders share the same source records. Each source stores the grant, an append-only version history and the last signed supplier projection. Only the matching source can retrieve the full supplier status. The manager can read their own status while authorized.

| Operation | Owner | Business |
| --- | --- | --- |
| Browse | GET `/catalogue?property_id=…&kind=products` | Same |
| Request | POST `/orders` | POST `/purchase-requests` |
| Review history | GET `/orders?property_id=…` and GET `/orders/{id}` | Same |
| Record a decision | POST `/orders/{id}/authorize` | POST `/orders/{id}/approve` |
| Submit an approved decision and refresh | POST `/orders/{id}/reconcile` | Same |

Catalogue kinds are `products`, `services`, `equipment` and `vendors`. Pass `property_id`, `action` and `terms` in a request. Terms use the fields in the manager table, with the current primary ownership record version for Owner and current PROPERTY inventory node version for Business. Business also takes `budget_id` and `budget_line_no`. The cost centre must match this property and the active period must cover the deadline. Committed amounts count against the same budget as expenses and project commitments.

Each decision takes the local order `version`, `action`, `digest` and optional `reason`. Direct requests start PENDING. Use AUTHORIZE with the exact order digest to grant authority. Owner checks identity, primary ownership, co-owner consent and recent authentication. Business checks finance and property permissions and recent MFA. Business AUTHORIZE and ACCEPT_QUOTE also take an independent `approval_id` for COMMERCIAL_EXPENSE_APPROVAL at company scope. The operation includes `supply_order_id`, `version`, `decision` and `digest`, with the exact authorized amount or quotation total in NGN.

Reconcile with the latest local `version` after recording a decision and to fetch subsequent supplier changes. The source sends a stable command key and reads the provider outcome even when an earlier submission response was lost. Reuse the original client idempotency key when retrying the same request. The supplier version, source version and local order version have separate meanings. Check `observed_at` for freshness. For delegated orders the PM worker opens the reservation, and the source can then reconcile it.

- Purchases reserve an eligible lot. The workspace owner dispatches with POST `/api/v1/vendor-artisan/vendor/managed-supply/{id}/dispatch`, supplier `version`, decimal string `quantity` and a traceable `reference`. The supplier must still have a current approval, sale eligibility and an unexpired hold. The inventory movement, physical quantity and delivery record commit together. The source reviews the latest delivery in `provider.deliveries` and records ACCEPT or DISPUTE with that delivery digest. A dispute requires a reason. The next partial dispatch waits for acceptance of the previous one.
- Service requests open a quotation on a current offering. ACCEPT_QUOTE binds the latest unexpired quotation digest and amount within the source ceiling. Acceptance runs the existing eligibility, calendar, worker and crew checks. The resulting booking reference is visible to the source. It grants no property entry. Managed jobs and rentals confer no Marketplace messaging authority.
- CANCEL uses the order digest and a reason before goods dispatch or rental collection. SUPPLY_RETURN remains available to a manager with fresh approval to cancel an unfulfilled hold.

## Remaining boundaries

Equipment requests reserve inspected, operator-free equipment. Goods dispatch and service acceptance record contractual obligations. These supply routes do not establish payment or settlement. Further work includes funding rentals, service entry and completion, post-delivery returns and warranty adjudication, release of residual manager commitments after supplier refusal, manager transfer and automatic refresh of direct orders. Direct reconciliation is caller initiated. Legacy maintenance collection is a separate workflow.

## Business maintenance collections

The verified work order and its one completed Artisan assignment determine amount, currency and recipient. Below `/api/v1/business/provider-assignments/{id}`, POST `/payment-approval` with `work_order_version`, `policy_id` and `reason`. Staff need recent MFA, company finance approval and maintenance approval at the property. The unique work-order binding creates a server-generated quote ID. POST `/checkout` with that `quote_id` and payer email as authorised Business finance staff. The service uses the Business organisation's wallet, a current MAINTENANCE policy for PROPERTY_MAINTENANCE and stable Payment keys. GET `/payment` reads the exact Payment receipt and verifies the quote, wallet, assignment, policy, amount, version, intent and components.

The assigned Artisan reads `/api/v1/vendor-artisan/work-requests/{id}/payment`. The legacy Artisan prefix is also supported. This response exposes collection and settlement facts without checkout links, legal party information or wallet identifiers. The equivalent existing Owner route is `/owner-work-requests/{id}/payment`. Collection settlement does not establish beneficiary payout or release. No live payment provider is activated by these tests.

## Regression evidence

The manager tests are `TestManagerManagedSupply`, `TestOwnerManagedSupply`, `TestBusinessManagedSupply` and `TestManagedSupply`. `TestOwnerSupplyOrder` and `TestBusinessSupplyOrder` exercise direct authority and commitments. `TestManagedDelivery` checks partial and final handovers, source decisions, stale submissions and stock reconciliation. These tests run against PostgreSQL with service doubles. `TestPartnerArtisanQuoteAssignmentEvidenceAndBinding` checks Business payment binding and a mismatched receipt. The real-process maintenance journeys are `TestPMJ10BusinessMaintenanceArtisanRealProcess`, `TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess` and `TestPMJ10MaintenanceArtisanCollectionRealProcess`. The collection tests use the actual Payment service and a disposable external rail double.
