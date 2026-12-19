# Manager supply requests and maintenance payment readback

## Manager authority

Use the authenticated prefix `/api/v1/property-manager`. Discovery and commands require an active Owner or Business mandate. Firm members also need the maintenance permission for that mandate. Use the existing approval request flow and recent step-up authentication. The manager cannot act as the supplier, release funds or create property access with these routes.

GET `/vendors`, `/artisans` and `/supply-offers` take `mandate_source` (OWNER or BUSINESS) and `mandate_id`. Supply offers support GOODS, SERVICE and RENTAL in `kind`. Take the source version from the response and use the exact listing ID and version. The vendor directory groups published goods by opaque vendor reference. No manager or occupant contact fields are shared.

| Action | POST path under `/mandates/{id}` | Additional payload fields |
| --- | --- | --- |
| SUPPLY_PURCHASE | `/purchase-requests` | `variant_id`, decimal string `quantity`, `unit` |
| SUPPLY_SERVICE | `/service-bookings` | `region`, `property_type`, `scope` |
| SUPPLY_RENTAL | `/rental-requests` | `starts_at` after the request deadline, integer `duration_units`, `rental_tax_minor` and `rental_deposit_minor` |
| SUPPLY_RETURN | `/returns` | `original_command_id`, `scope` describing the reason, zero amount, original listing ID and the reservation version in `listing_version` |

Every payload includes `source_version`, `listing_id`, `listing_version`, `amount_minor`, `currency` (NGN) and a future `deadline` within 30 days and within the mandate. A supplied `unit_id` must belong to the property. Purchase amounts use the exact subtotal and rental amounts include the deposit. Service amounts are ceilings.

1. POST `/approval-requests` with the mandate source and ID, action, summary, full payload, and the same amount and currency at the top level. The owner or organisation reviews the exact request and approves via its existing `/manager-approval-requests/{id}/decision` endpoint.
2. POST the matching path in the table with `mandate_source`, `approval_request_id`, the identical `payload` and a new Idempotency-Key header. The source checks the permission version and live authority in its own transaction, consumes the approval once and saves the command receipt. Owner requires `maintenance.approve` and checks both the per-job limit and any monthly cap alongside maintenance approvals. Business requires `maintenance:write` and a positive `supply_limit_minor` in the manager assignment attributes. The Business cap is cumulative for that assignment. Missing limits deny spending. An unused hold stops counting against these limits after the source reads a signed CANCELLED or EXPIRED result bound to its exact command and approval digest. A missing supplier response or expiry after partial delivery, a booking, an invoice or payment approval keeps the commitment in place.
3. GET `/mandates/{id}/supply-commands/{command_id}` to distinguish a committed source command from supplier acceptance. Signed Provider calls fetch the source receipt from `/internal/v1/owner/managed-supply/{id}` or `/internal/v1/business-supply/managed-supply/{id}` before reserving. Unknown outcomes remain pending. The existing PM worker retries delivery with a stable key and checks actor and staff authority again. A new read of an accepted command refreshes supplier status.
4. GET `/orders`, `/rentals` and `/warranties` with the mandate query parameters for the actor's recent requests and observation times. Suppliers see their own workspace projections under `/api/v1/vendor-artisan/vendor/managed-supply`.

## Owner and Business orders

Set `VENDOR_ARTISAN_SERVICE_URL` on Owner and Business to the Provider internal origin. Both also accept `ARTISAN_SERVICE_URL` for compatibility. Service signatures and the configured destination audience are required in each direction. Apply Owner migrations 32–34, Business migrations 50–52 and Provider migrations 71 and 76 before enabling these routes. The down migrations refuse to erase existing order or invoice evidence.

Use the prefix `/api/v1/owner/supply` or `/api/v1/business/supply`. Direct and delegated orders share the same source records. Each source stores the grant, an append-only version history and the last signed supplier projection. Only the matching source can retrieve the full supplier status. The manager can read their own status while authorized.

| Operation | Owner | Business |
| --- | --- | --- |
| Browse | GET `/catalogue?property_id=…&kind=products` | Same |
| Request | POST `/orders` | POST `/purchase-requests` |
| Review history | GET `/orders?property_id=…` and GET `/orders/{id}` | Same |
| Record a decision | POST `/orders/{id}/authorize` | POST `/orders/{id}/approve` |
| Give a successor read access | POST `/orders/{id}/handover` | Same |
| Submit an approved decision and refresh | POST `/orders/{id}/reconcile` | Same |

Catalogue kinds are `products`, `services`, `equipment` and `vendors`. Business can also read public `wholesale` terms for a property and pin the selected book to a directly approved purchase. Pass `property_id`, `action` and `terms` in a request. Terms use the fields in the manager table, with the current primary ownership record version for Owner and current PROPERTY inventory node version for Business. Business also takes `budget_id` and `budget_line_no`. The cost centre must match this property and the active period must cover the deadline. Committed amounts count against the same budget as expenses and project commitments.

Each decision takes the local order `version`, `action`, `digest` and optional `reason`. Direct requests start PENDING. Use AUTHORIZE with the exact order digest to grant authority. Owner checks identity, primary ownership, co-owner consent and recent authentication. Business checks finance and property permissions and recent MFA. Business AUTHORIZE, PAY and ACCEPT_QUOTE also take an independent `approval_id` for COMMERCIAL_EXPENSE_APPROVAL at company scope. The operation includes `supply_order_id`, `version`, `decision` and `digest`, with the exact authorized amount or quotation total in NGN.

Reconcile with the latest local `version` after recording a decision and to fetch subsequent supplier changes. The source sends a stable command key and reads the provider outcome even when an earlier submission response was lost. Reuse the original client idempotency key when retrying the same request. The supplier version, source version and local order version have separate meanings. Check `observed_at` for freshness. For delegated orders the PM worker opens the reservation, and the source can then reconcile it.

- Purchases reserve an eligible lot. The workspace owner dispatches with POST `/api/v1/vendor-artisan/vendor/managed-supply/{id}/dispatch`, supplier `version`, decimal string `quantity` and a traceable `reference`. The supplier must still have a current approval, sale eligibility and an unexpired hold. The inventory movement, physical quantity and delivery record commit together. The source reviews the latest delivery in `provider.deliveries` and records ACCEPT or DISPUTE with that delivery digest. A dispute requires a reason. The next partial dispatch waits for acceptance of the previous one.
- Service requests open a quotation on a current offering. ACCEPT_QUOTE binds the latest unexpired quotation digest and amount within the source ceiling. Acceptance runs the existing eligibility, calendar, worker and crew checks. The resulting booking reference is visible to the source. It grants no property entry. Managed jobs and rentals confer no Marketplace messaging authority.
- CANCEL uses the order digest and a reason before goods dispatch or rental invoicing. SUPPLY_RETURN remains available to a manager with fresh approval to cancel an unfulfilled hold.

## Source inspection of booked work

After the source accepts a service quote and reconciles the booking, visit commands stay with Owner or Business. They do not inherit a manager's spending rights or expose a property buyer through Marketplace. All visit calls require recent authentication. Owner checks current verified ownership, unit status and applicable co-owner consent. Business checks current company finance write and property maintenance write access. Acceptance and rework also require maintenance approval.

Under the relevant source prefix, use `GET /supply/orders/{id}/visit` for live work status, exact booking version, scheduled window, report digest, submission details and evidence counts. Use `POST /supply/orders/{id}/visit` with an idempotency key and the live visit `version`.

* `AUTHORIZE` issues temporary entry during the visit window using a single-use `code`. `REVOKE` invalidates an unused code. `NO_SHOW` after the window requires a `detail`.
* The assigned Artisan redeems the code, records scanned before photos and submits work with after photos. A managed job cannot accept unapproved price changes or return visits through the ordinary buyer flow.
* Use `POST /supply/orders/{id}/visit/evidence` with `report_digest`, `phase` (`BEFORE` or `AFTER`) and zero-based `index`. It returns a short-lived URL for the selected photograph. A new submission invalidates the old report for new photo requests.
* `ACCEPT` and `REWORK` require the exact `report_digest` and inspection `detail`. The provider records the source domain and delegated actor. The source order retains the latest decision receipt in `last_visit_decision`. Use the live visit read for subsequent supplier progress. A service inspection never initiates a payment.

## Replacement manager

The principal retains the order after the original assignment expires or is revoked. For a delegated purchase, rental or service request, the principal may grant a replacement manager access to order status. Use POST `/orders/{id}/handover` with the current order `version`, its original `digest`, `action` set to GRANT and a `target` containing `assignment_id`, `manager_id`, `permission_version` and `expires_at`. Use the replacement Owner permission version or Business assignment version. The replacement manager and assignment must both differ from the original. The replacement must have current maintenance approval rights on this property. The grant expires within 90 days and by the end of the new appointment. A fresh authentication is required. Business staff also need finance approval and maintenance write permissions.

The replacement reads GET `/api/v1/property-manager/supply-handovers?mandate_source=OWNER&mandate_id=...` or its BUSINESS equivalent. PM checks the acting account and any staff scope before asking the source to verify the current appointment, permissions and expiry. Each source returns at most 100 records with order and listing references, state, version, expiry and observation times. Prices, approvals, evidence, account identifiers and payment data remain private. The replacement has no command authority over the old order. The original source grant and commitment remain unchanged. A source user can remove read access with REVOKE, the exact same `target` and current order version, even if the manager is no longer active.

## Invoice collection after acceptance

The approved purchase `amount_minor` includes the optional `goods_tax_minor`. This field defaults to zero. The difference must match the current listing subtotal. Configure the signed Payment origin through `PAYMENT_WALLET_SERVICE_URL` for Owner and `PAYMENT_SERVICE_URL` for Business and Provider. Provider also needs `VERIFICATION_SERVICE_URL` and an approved NGN VENDOR_GOODS policy for READY_STOCK and GOODS.

1. After full acceptance the seller verifies their session and sends POST `/api/v1/vendor-artisan/vendor/managed-supply/{id}/invoice` with the current supplier version. Provider checks the accepted delivery, approved tax, policy and current eligibility. It provisions the seller earnings wallet, verifies the attestation and registers a beneficiary authority limited to the goods subtotal less the seller fee. It stores one immutable invoice per request. The invoice expires within a day of final receipt, capped by policy and verification validity.
2. The source reconciles again to read `provider.invoice`. Use PAY with that invoice digest and the current source order version. Business requires a separate COMMERCIAL_EXPENSE_APPROVAL bound to this decision and gross amount. An earlier purchase authorization alone cannot initiate payment. The PM has no checkout authority.
3. POST `/orders/{id}/checkout` with the new source version, invoice `digest` and payer `email`. The source uses its own wallet and locks the delivered goods, fee and tax components in Payment. Stable keys bind retries to the same order and charge. Company orders require both the staff actor and a signed organisation delegation matching the CORPORATE_OWNER wallet. This authority applies only within the approved commerce collection path.
4. Read GET `/orders/{id}/payment` for current collection, funding, allocation, settlement, refund and reversal facts. The read never requests an allocation. Reconcile again to refresh the stored projection.
5. The source worker and explicit reconciliation request a protected seller allocation only when Payment confirms both a verified charge and independent funding. A pending refund, completed refund, reversal or open remedy blocks a new allocation. The source submits the exact goods entitlement after tax and platform fee. Payment owns the tax and platform lines. A stable key based on the intent serializes retries. The source reads the signed receipt again even after a timeout and validates the intent, quote, policy, allocation version, exact seller authority, components, currency and amounts. GET exposes the seller amount and released amount separately. This workflow performs no release or payout.

## Background reconciliation

The Owner supply reconciliation task and the Business finance worker claim at most eight due orders at a time. They issue signed GET requests for supplier status and existing Payment receipts. They cannot open reservations, accept a delivery, charge a wallet or assume the original employee's session. A changed projection records the service as the actor. Repeated observations of identical facts leave the order version and history unchanged. A concurrent human action invalidates an older worker observation.

The initial check is due after two minutes. Inspect `property_supply_orders.last_checked_at`, `sync_after` and `sync_failures` in the owning source database when diagnosing delayed refreshes. Unavailable participants back off to an hour. Unobserved authorizations stop polling one day after the deadline and accepted purchases and closed hires stop after thirty days without updates. Manual reconciliation remains available. A direct order or source decision still requires the authenticated reconciliation command to forward it.

## Managed equipment hires

1. Obtain a live approved `SUPPLY_RENTAL` for one inspected serial with no mandatory operator. The approved total is rent for the full duration plus rental tax and the refundable deposit. Older requests without a deposit breakdown may still reserve equipment. A seller cannot invoice those requests if the actual deposit is positive.
2. Before the hold deadline, the stepped-up workspace owner posts the exact agreement version and digest to `/vendor/rentals/{id}/earnings`. Provider checks the issuing source, current credential, serial, inspection and eligibility, resolves the active `VENDOR_RENTAL` policy and registers only rent less the seller fee. It stores the immutable invoice and moves the reservation to `PAYMENT_PENDING`. The source can cancel a HELD reservation before invoicing.
3. Reconcile from Owner or Business. Approve PAY against the returned invoice digest and collect using the existing checkout route. Payment retains the deposit as a separate liability. A signed readback checks the payer, invoice, equipment agreement, order, tax, fee and exact allocation. A collection attempt alone gives no authority to hand over the machine.
4. Before the hire starts, approve `CONFIRM_RENTAL` with that digest and reconcile. Provider verifies the current consent reference, intent and allocation against Payment. At pickup, the stepped-up seller submits the usual `handover` with the current version, agreement digest, scanned photograph and note. Both source authority and protected funding must still match.
5. The property source submits `RETURN_RENTAL` using the invoice digest, a reason and nonnegative `usage_minutes` bounded by elapsed hire time. Reconcile again to record physical return. The seller inspects the equipment with independent evidence. A clean inspection with a positive deposit remains `REFUND_DUE` until Payment confirms the appropriate refund. A return grants no new access or spending authority.

The signed source is the sole buyer for these decisions. A delegated manager can view the state allowed by the mandate. The seller and Marketplace cannot use an equipment reservation identifier as a customer credential. Provider migration 148 keeps private invoice and decision evidence separate from public and manager reads.

`TestVendorRentalAndVerifiedReviewRealProcess` passed with race detection in 586.16 seconds on the isolated snapshot through Provider migration 189. The Owner used an approved property to reserve inspected equipment, accepted the invoice, funded the hire, collected and returned the equipment, and received confirmation of inspection. The seller could not close the hire while the segregated deposit remained unsettled.

## Remaining boundaries

Equipment requests reserve inspected, operator-free equipment. Goods dispatch and service acceptance record contractual obligations. The source retains authority after a manager transfer. Additional work includes supplier release after collection, invoice reissue on expiry, operator-bound and site-delivered property hires, managed damage dispute intake, managed service invoice collection, post-return shipping and partial invoice refunds. Unresolved financial obligations remain protected. Legacy maintenance collection is a separate workflow.

## Business maintenance collections

The verified work order and its one completed Artisan assignment determine amount, currency and recipient. Below `/api/v1/business/provider-assignments/{id}`, POST `/payment-approval` with `work_order_version`, `policy_id` and `reason`. Staff need recent MFA, company finance approval and maintenance approval at the property. The unique work-order binding creates a server-generated quote ID. POST `/checkout` with that `quote_id` and payer email as authorised Business finance staff. The service uses the Business organisation's wallet, a current MAINTENANCE policy for PROPERTY_MAINTENANCE and stable Payment keys. GET `/payment` reads the exact Payment receipt and verifies the quote, wallet, assignment, policy, amount, version, intent and components.

The assigned Artisan reads `/api/v1/vendor-artisan/work-requests/{id}/payment`. The legacy Artisan prefix is also supported. This response exposes collection and settlement facts without checkout links, legal party information or wallet identifiers. The equivalent existing Owner route is `/owner-work-requests/{id}/payment`. Collection settlement does not establish beneficiary payout or release. No live payment provider is activated by these tests.

## Maintenance refunds

The two assigned Artisan payment routes report `refund_pending`, `confirmed_refund_minor` and the optional `refund_observed_at`. Payment reads the original intent, funding, open refund reservations, confirmed amounts and reversals in one transaction. A reservation, submission or uncertain provider outcome leaves the confirmed amount unchanged. A reversed refund drops out of that amount. The original verified collection remains visible, including settlement and any reversal of the charge itself.

Owner and Business check the signed quote and amount before returning any refund facts. Owner uses its previously verified resource links for compatibility when a valid legacy Payment receipt carries no refund observations. A failed or mismatched Payment response stops the request. The manager cannot submit a refund by citing a maintenance mandate. Admin retains decision and execution authority, and the payer receives the refund on the original instrument.

`TestPMJ10MaintenanceArtisanCollectionRealProcess` and `TestPMJ10BusinessMaintenanceArtisanRealProcess` use a local charge and refund double. The fixture signs the verification, beneficiary and Admin inputs. Owner uses its public case and refund-link endpoints. The Business fixture supplies the signed allocation on the approved assignment. Both check manager denial, the pending reservation, independent confirmation and the assigned Artisan's redacted receipt. The double is enabled only for these scenarios and the protected purchase fixture.

The two J10 refund processes passed with race detection in 30.03 seconds for Owner and 76.02 seconds for Business on the isolated migration 189 snapshot with the four updated APIs. `TestRefundConfirmedThenReversedAndCollectionOverlap` verified that a later refund reversal removes the confirmed amount while keeping the original charge history. `TestPartnerArtisanQuoteAssignmentEvidenceAndBinding` rejected an excessive or negative amount, invalid observation time, quote mismatch and unrelated provider.

## Manager cancellation scope

A manager return command for a reservation is a pre-dispatch cancellation. It must reference the original managed command, mandate assignment, source, organisation, version and listing. The supplier checks the exact product or equipment against the saved reservation. Direct source orders and any delivery already dispatched are excluded. This cancellation does not grant a post-sale refund or warranty remedy.

## After a completed goods delivery

A buyer can now open a full-order return or warranty case separately from the cancellation above. The original property order must be `ACCEPTED` with its final signed delivery receipt. Refresh it before preparing a claim. Use `SUPPLY_RETURN` on Owner's `POST /supply/orders` or Business's `POST /supply/purchase-requests`. Business retains the current property version, budget line and independent approval workflow. A manager uses the same zero-amount terms on an approval request and `POST /mandates/{id}/returns`. Review the manager's receipt through `GET /mandates/{id}/supply-commands/{command_id}` and the mandate-scoped `GET /warranties` list.

| Term | Required binding |
| --- | --- |
| `original_command_id`, `listing_id` | Original accepted order and exact product |
| `listing_version`, `delivery_digest` | Current supplier order version and digest of the final accepted dispatch |
| `claim_kind` | `RETURN` or `WARRANTY` |
| `amount_minor`, `currency` | Zero and `NGN` |
| `source_version`, `unit_id`, `deadline`, `scope` | Current property or mandate authority, same optional unit, future filing deadline and reason |

The source checks the original principal, property, unit and order under lock. A delegated filing also requires the same active assignment and manager. Approval binds the exact provider order, assignment and source digest. Provider reads this proof from the signed source service and checks the seller, order version, delivery and original return or warranty window at filing. A second claim against that order is rejected.

The seller reads `claim_history` under `GET /vendor/managed-supply` and uses `POST /vendor/managed-supply/{id}/claim` with recent step-up, the current `version`, event `digest`, `action`, `reason` and a traceable `reference`. First use `AUTHORIZE` or `DECLINE`. After authorization, `RECEIVED` records a physical return. Warranty outcomes are `REPAIRED` and `REPLACED`. These are seller reports. The source must acknowledge or dispute the exact latest event digest through its existing order review and reconciliation commands. The history includes the reason, reference and timestamp for each decision. Each digest includes the prior event digest, starting with the signed delivery receipt. Older history cannot be altered or dropped.

After a dispute, keep the claim and underlying invoice for investigation. The case itself never grants property access, refunds funds, revises an invoice, restocks an item or creates a new sale. A refund or reversal requires the separate Payment workflow. Partial claims, multiple cases against one order, return shipping, further repairs after a dispute and automatic inventory or accounting corrections are outside this command.

## Regression evidence

`TestServiceAppointments` also exercises the managed source booking with an isolated media service double. It checks wrong organisation, unsigned actor and Marketplace isolation, access revocation, photo review, rework, stale evidence and audited completion. `TestOwnerSupplyVisit` and `TestBusinessSupplyVisit` cover the source contracts using a supplier service double. The three tests are separate from the legacy maintenance collection process runs.

An isolated local race-enabled run of `TestVendorArtisanPublicRouteCompatibility` passed in 687.20 seconds using real services and a disposable external rail. It exercised the Business mandate, approval, manager's supplier selection, reservation, dispatch, Business acceptance and manager's refreshed status. The same run completed [signed project handover and aftercare](project-handover.md), electronic register review and invoice collection. The invoice fixture checked that charge verification alone did not fund a purchase. After independent settlement of 858,500 NGN minor units, Payment protected 833,000 for the supplier, retained a 17,000 fee and 8,500 in tax, and released zero. This isolated build preceded the stricter receipt checks below.

`TestOwnerSupplyInvoice` and `TestSupplyReceiptQuantity` passed with the race detector. Source reconciliation rejects changed invoice identifiers, replacement policies, duplicate dispatches, altered delivery records and mismatched totals before requesting allocation. The signed receipt must retain the approved invoice and account for every accepted dispatch in the approved unit. The Owner test also checks unsuccessful verification, refunds and reversals, a lost allocation response, stale source versions, settlement still pending and repeated reads.

The manager tests are `TestManagerManagedSupply`, `TestOwnerManagedSupply`, `TestBusinessManagedSupply` and `TestManagedSupply`. The three manager and source tests also cover the replacement mandate read, redaction and revocation. `TestOwnerSupplyOrder` and `TestBusinessSupplyOrder` exercise direct authority and commitments. `TestManagedDelivery` checks partial and final handovers, source decisions, stale submissions and stock reconciliation. These tests run against PostgreSQL with service doubles. `TestPartnerArtisanQuoteAssignmentEvidenceAndBinding` checks Business payment binding and a mismatched receipt. The real-process maintenance journeys are `TestPMJ10BusinessMaintenanceArtisanRealProcess`, `TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess` and `TestPMJ10MaintenanceArtisanCollectionRealProcess`. The collection tests use the actual Payment service and a disposable external rail double.

The invoice checks cover three boundaries. Provider `TestManagedDelivery` verifies the session, seller wallet, financial attestation and net earnings authority using signed test doubles. Owner `TestOwnerSupplyInvoice` verifies the independent PAY decision, signed locked quote and collection status using a Payment double. Payment `TestBusinessSupplyInvoice` exercises real policy and wallet checks, cross-organisation denials, the test rail, allocation and receipt. These service tests complement the complete isolated process above.

`TestManagedWarrantyClaim` and `TestManagedReturnClaim` passed against PostgreSQL using signed source doubles. They reject mismatched delivery and original grant digests, stale versions, missing step-up, another company, duplicate submissions and unauthorized closure. They preserve the original invoice and immutable event history. `TestSupplyClaimHistory` checks altered history, stale decisions and decline or dispute handling. `TestManagerManagedSupply` verifies that the approved remedy cannot be substituted, that the manager can review a submitted warranty, and that revocation removes access. `TestOwnerSupplyInvoice` and `TestBusinessSupplyOrder` check source authority, including independent company approval for a zero-amount return. A manager must obtain the live source version before asking for a warranty remedy. Business automatically changes an active assignment to `EXPIRING` inside its final seven days. The source continues to recognize the original accepted delivery, while a new approval carrying the previous mandate version is denied. `TestBusinessManagerWarranty` covers this transition. The isolated `TestVendorArtisanPublicRouteCompatibility` passed in 659.46 seconds against Provider migration 127. It exercised an approved manager warranty through verified funding, seller replacement, Business acceptance and an unchanged protected allocation.

## Owner supply figures

Owner portfolio reports and financial exports use the signed receipts already reconciled to each approved property supply invoice. The report checks current property access and the paying principal. It assigns verified funding to its first observed UTC date, shows refundable rental deposits within that funding, and reports only increases in cumulative refunds and reversals. Repeating a receipt or observing a later allocation does not increase the funded amount.

These payment figures are separate from operating income and maintenance spend. An invoice draft, a tenant report and an unconfirmed charge carry no funding value. The dates represent local receipt observations, so a delayed reconciliation can fall into a later period than the bank transfer.

## Protected property returns

A paid return starts from the original fully accepted property purchase, including every delivery. Owner or Business binds the protected allocation while reviewing the return. The approval amount remains zero. The seller receives no new entitlement and cannot select a wallet or enter a refund amount. An unpaid physical claim carries no protected allocation. A pending, contested, partially released, refunded or reversed payment cannot supply fresh return authority.

The Provider queues a financial review only after the seller records receipt of the goods and the original source accepts that specific event. A dispute, warranty repair, exchange or accepted decline does not start a financial review. The return is for the full paid invoice. The queue retains the approved invoice amount, final delivery digest, exact allocation and inspected variant. A source acknowledgement never restocks a returned item or moves money.

Payment checks the signed Provider request against the Owner or Business locked quote, goods beneficiary, tax lines, actual funding, remaining protection and unique return per property invoice. Admin uses its existing independent financial remedy review. Each share still requires the separate Payment evidence and refund decision. The worker retries with stable keys, checks the returned identifiers and amount, and records changes only. A later reversal can replace an earlier funded outcome. The seller sees only the status and amounts on the managed request. The payer sees the signed refund changes on the original invoice and its own reconciliation history.

A closed warranty resolution no longer blocks seller closure. A protected return continues to block closure through partial, failed or reversed refunds until Payment resolves the outstanding amount. Provider migration 176 and Payment migration 13 retain evidence on downgrade. The latter preserves the original Marketplace checkout foreign key for every variant-based review. The first targeted race run passed the disputed, warranty and acknowledged return paths in `TestManagedReturnClaim`, `TestManagedWarrantyClaim` and `TestManagedSupplyRefund`. `TestBusinessSupplyInvoice` exercised independently funded supplier and tax shares, failed attempts, signed decisions and complete recovery through the disposable Payment adapter.

`TestVendorArtisanPublicRouteCompatibility` passed with race detection in 779.08 seconds on the isolated snapshot through Provider migration 189. The Owner accepted two deliveries, funded the purchase, obtained review of a return and received a complete refund on the original test instrument. A separate hotel purchase used wholesale pricing, budget and payment approvals, physical receipt and a verified supplier allocation. The PM warranty journey retained its original allocation after replacement.

## Unobserved source commands

A grant past its submission deadline gives no authority for a new purchase. When a signed outcome is unavailable, the source records `GRANT_EXPIRED` while keeping the original approval, amount and budget exposure. It checks again every six hours for a delayed receipt. A confirmed earlier purchase still takes effect. Only an authoritative unused terminal hold can free its original commitment. Provider outages never represent cancellation.

For accepted and closed paid orders older than 30 days, source workers refresh financial and provider projections daily. This catches late refunds and reversals without putting historical orders on the normal two-minute poll. Exact projection replays create no additional observation. The source continues to enforce property and assignment access independently.

## Manager changes and occupancy limits

The source checks the exact active mandate again when a manager commits an approved purchase. Revoking the manager between approval and commit prevents the order. The property source can reconcile earlier accepted work by signed supplier readback. A replacement manager needs a new, dated handover for the permitted property. They can see status, observation time and last check, without the prior manager identity, payment, approval, decision authority or proof of entry. A later revocation of that assignment also revokes the handover.

A new visit requires its own access decision. Resident visit history uses the occupant's actual unit, arrival and departure. Historic visit references remain available for service complaints after a tenant termination or guest checkout. Later calls on the property remain private.

## Deferred integrations

| Area | Staging boundary |
| --- | --- |
| Delegated rent and PM fees | The existing rent and management fee workflows retain their authorities and limits. Material funding and Artisan maintenance collection do not activate any deferred rent integrations. |
| Live payment rails | The local J10 and procurement processes use the real Payment service with a loopback provider double. Original-instrument refunds require an approved provider with refund support and separate confirmation. Owner and Business returns cannot credit a Marketplace customer wallet. |
| External verification, messaging and insurance | Staging evidence exercises test providers only. External production credentials, subscriptions, claims and settlement execution remain disabled. |
