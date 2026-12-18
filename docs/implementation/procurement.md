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

## Evidence and limits

`TestProcurement` passed with PostgreSQL and the race detector. Coverage includes two confidential bids, eight concurrent award attempts, stale offer and rule versions, revoked proof, split quantities, spending caps, duplicate receipts, returns, three-way matching, schedule revisions, independent staff purchasing, expiry and overdue processing.

`TestProcurementStock` also passed with the race detector. Two concurrent requests for the same five-unit lot yielded one award. The test rejected manual release and receipt before dispatch, exercised cancellation and a new award, rejected stale proof, recorded two partial receipts and a return, and verified a two-unit replacement dispatch. Seven units moved from stock for one five-unit payable. No post-return inventory was created.

VA14 and J16 remain in progress. Direct corporate buyers use the [Business invitation, award and recovery workflow](business-procurement.md). Provider-owned purchases use their own stock and budget controls. For Owner or Business approved BOQs, use the [project procurement and invoice workflow](project-supply.md) through Professional Services. Asset replacement references, scheduled logistics, warehouse receiving, post-match credit notes and live supplier payment still require further integration. Never treat a free-text specification as source approval.
