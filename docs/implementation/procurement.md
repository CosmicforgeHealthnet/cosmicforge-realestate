# Material procurement

Migration 54 adds workspace-owned requests, direct supplier profiles, invitations, versioned offers, clarifications, purchase orders, phased delivery agreements, receipts and invoice matches. Apply it after 53. Keep the records during binary rollback. The down migration refuses to discard purchase or supplier history.

## Buyer and seller workflow

Use the authenticated `/api/v1/vendor-artisan/vendor/procurement` routes. Every write takes an idempotency key. Amounts are NGN minor units. Quantities are decimal strings in the stated catalogue unit. Each line references a canonical product type. The tender is for goods only.

1. A Vendor workspace owner verifies their session and publishes a warehouse RFQ with an approved ceiling and dated lines. OPEN is visible to eligible Vendors. LIMITED requires multiple invitees and PRIVATE requires one. DIRECT stays inside the warehouse team. A replenishment line pins the warehouse rule revision, product type and unit. The owner chooses the quantity within the configured target.
2. A seller submits one offer per line with expected version zero, then uses the returned version for revisions. Published products must support RFQ or contract supply under the effective policy. The signed legal and category checks run on submission and award. An offer promises future production or scheduled supply. It never indicates immediate stock. Buyer and bidder may clarify an offer privately. Competing offers and the buyer's budget remain private.
3. For a direct supplier the owner first registers an unverified profile. A holder of the warehouse grant submits its terms through `POST /purchase-orders`. The owner separately approves the purchase through the award route. Staff cannot award their own request.
4. An award binds one bid version and a quantity. Multiply the sum of price, tax and shipping per unit by the quantity and round once per order to the nearest minor unit, ties up. The API checks that exact total. Each award creates a purchase order with immutable terms and increments the request version. Repeat against other offers to split the award. The parent row serializes all line and budget changes. Cancelling an unreceived order restores the budget and line balance and requires a fresh bid for reuse.
5. A platform order may be divided into dated phases with `POST /supply-agreements`. Phases must total the entire order and fit within its deadline. The seller accepts or declines. Accepting a replacement supersedes the earlier schedule. A schedule cannot change the approved spend.
6. Warehouse staff or the owner record accepted and rejected quantities against unique receipt references. Returns reduce accepted goods before matching. The owner confirms exact invoice amount and quantity after full receipt. The match recalculates net goods from the receipt ledger and records one payable. Payment remains the sole funds authority.

The existing Provider sweep expires outstanding RFQs and flags late deliveries in batches. Commands check deadlines independently. Transactional outbox events identify request, bid, order or agreement state without revealing prices, names, notes or documents. The owner performance view groups actual outcomes per supplier.

## Stock-backed supplier offers

A platform seller can set `offer.basis` to `STOCK` when one unexpired, vendor-owned lot can cover the offered quantity through the requested delivery date. A bid by itself reserves nothing. Award rechecks stock after locking the lot and creates a PO-specific hold for the awarded quantity. The generic reservation release operation cannot free it. The buyer can cancel before dispatch to release it.

The submitting seller posts `version` and a unique `reference` to `/vendor/procurement/purchase-orders/{id}/dispatch` after award. Current seller and product eligibility still apply. The transaction records a single inventory handover. The buyer can receive the dispatch in parts. Accepted and rejected quantities cannot exceed what the seller dispatched. Before the delivery deadline the seller can dispatch replacements for exactly the rejected and returned quantities. A supplier return creates no automatic saleable inventory. Purchase order reads include shipment quantity, reference, status and dispatch time without disclosing the seller's inventory identifiers.

## Purchase changes and reorders

The original warehouse proposer can submit `POST /vendor/procurement/purchase-orders/{id}/changes` for a direct purchase before a delivery. Send the original order version, smaller quantity, exact revised amount and a reason. The organization owner decides through `/changes/decide` with step-up, the same version, change ID, quantity, amount, approval flag and reason. A change cannot increase the spend, rewrite a price, supersede an agreement, bypass a dispute or remap a supplier. The original bid remains intact. Approval reduces the order, awarded line quantity and tender commitment together. The purchase list includes proposals, decisions and stale proposals.

`POST /vendor/procurement/purchase-orders/{id}/reorder` creates a fresh direct RFQ from a matched purchase. It keeps the supplier, depot, approved material specification and existing replenishment rule while taking a new quantity, ceiling, closing date and delivery deadline. The source order can seed a single repeat. The result has zero committed amount. Staff must obtain current pricing and an independent award.

## Delivery and invoice recovery

The worker compares cumulative agreed phases with accepted units. On a shortage, it records one observation per agreement and due date and emits `artisan.supply_phase.overdue.v1`. The schedule shows the original overdue timestamp even when a later delivery catches up. Superseded schedules and cancelled orders are excluded.

The existing immediate `/match-invoice` action still requires full net receipts. An owner may instead authorize a deferred three-way match using `POST /vendor/procurement/purchase-orders/{id}/invoice-requests` with the current version, invoice reference, exact full quantity and amount, and an expiry within 30 days. Before match, the owner can withdraw the instruction through `/invoice-requests/cancel` with the request ID and current order version.

A pending instruction reserves its reference and order against competing invoice matches. The worker locks both, checks the active owner and vendor eligibility, denies unresolved disputes, and recomputes receipts less returns. A rejected or partial delivery leaves the instruction pending. An expired instruction, changed authority, cancelled order or inconsistent ledger cannot produce a payable. Processing a full match and closing the instruction share a transaction. The internal payable records no collection, transfer or bank debit.

## Evidence and limits

`TestProcurement` passed with PostgreSQL and the race detector. Coverage includes two confidential bids, eight concurrent award attempts, stale offer and rule versions, revoked proof, split quantities, spending caps, duplicate receipts, returns, three-way matching, schedule revisions, independent staff purchasing, expiry and overdue processing.

`TestProcurementStock` also passed with the race detector. Two concurrent requests for the same five-unit lot yielded one award. The test rejected manual release and receipt before dispatch, exercised cancellation and a new award, rejected stale proof, recorded two partial receipts and a return, and verified a two-unit replacement dispatch. Seven units moved from stock for one five-unit payable. No post-return inventory was created.

VA14 and J16 remain in progress. Direct corporate buyers use the [Business invitation, award and recovery workflow](business-procurement.md). Provider-owned purchases use their own stock and budget controls. For Owner or Business approved BOQs, use the [project procurement and invoice workflow](project-supply.md) through Professional Services. Individual owners use the [Owner tender and consent workflow](owner-procurement.md). Owner and Business can pin an active replacement asset by ID and version. Scheduled logistics, physical receiving into a second warehouse, post-match credit notes and live supplier payment require further integration. Never treat a free-text specification as source approval.
