# Provider state transitions

See the [operation index](api-event-worker-inventory.md) for action routes and the [schema catalogue](database-catalogue.md) for persistence. The paths below describe the normal sequence and the decisions that can interrupt it. A status name is never permission to write that status. Commands check the current actor, source, resource and expected revision. Reuse an idempotency key only with its original command and body.

## Eligibility and publication

| Record | Normal path | Stop, recovery and preserved facts |
| --- | --- | --- |
| Registration | Email challenge, verified session, legal workspace, independent role drafts, evidence submission | Replaying a verified challenge cannot mint another session. A pending role does not inherit the approved role. |
| Eligibility | Evidence required, review, approved category, active grant | A rejection or expiry requires valid current evidence. Reapplication links to its predecessor. Loss of the common proof affects all dependent categories. A positive event alone cannot restore access. |
| Staff | INVITED → ACTIVE → REVOKED | Declined or expired invitations grant nothing. Retiring a permission template blocks later acceptance. Removing an employee ends future access and preserves earlier work. |
| Publication | Draft, submitted version, moderation and approved publication | A changed version needs its own review. A pause, policy withdrawal, expiry or recall blocks new commitments. Keep accepted terms, warranty and return records. |
| Account closure | PENDING_ADMIN → READY → COMPLETED | A legal hold or unsettled obligation causes BLOCKED. Review can end in REJECTED. Confirmation rechecks current authority and clearance. A handover acknowledgement records coordination only. |

Use [the role exercise](../../../tests/e2e/vendor_role_grants_test.go), [reapplication](../../../services/vendor-artisan-service/internal/usecases/reapplication.go) and [closure](../privacy-closure.md) to trace these decisions.

## Goods and money

| Record | Normal path | Stop, recovery and preserved facts |
| --- | --- | --- |
| Stock | Receipt, available quantity, HELD reservation, physical consumption or collection | Expiry and release free the logical hold once. In-transit units are unavailable. A receiving shortage credits only the actual amount. Review cannot credit lost stock. [Inventory controls](inventory-and-warehouses.md) |
| Purchase request | Open RFQ, confidential bids, partial or full award, purchase order, receipt, invoice match | Revisions supersede prior offers. The remaining approved quantity limits further awards. Only matched source references can complete invoicing. [Procurement](../procurement.md) |
| Checkout | Quote, hold, pickup selection, accepted terms, seller order, confirmed collection of funds, fulfilment | Cancellation before payment releases stock. An unknown charge needs Payment readback. A failed package hold rolls back the visit and stock. Fresh terms require fresh acceptance. [Combined orders](../combined.md) |
| Shipment | Pick, pack, proof, recipient inspection | Shortage and damage preserve the disputed quantity. Delegate revocation denies inspection. A carrier timeout requires the same reference on retry. [Transport](../transport.md) |
| Return | REQUESTED → AUTHORIZED → RECEIVED → INSPECTED | A decline ends the request. Record restock, quarantine or disposal. Check replacement and refund exclusivity. Await the actual credit before REFUNDED. Keep inspection and original shipment IDs. |
| Manufacturing | Design approval, quoted terms, deposit, production, QC, finished unit, delivery | Rework returns to production. Material draw and finished stock are separate movements. The goods handover never confirms a separate installation. [Manufacturing](../manufacturing.md) |
| Equipment | QUOTED → HELD → PAYMENT_PENDING → CONFIRMED → OUT → RETURNED | Inspection, operator, calendar, breakdown, dispute and deposit review can prevent release or closure. No overlapping extension. [Rental evidence](../rentals.md) |
| Till | OPEN → CLOSED, or OPEN → VARIANCE → CLOSED | The cashier declares cash and a different authorized reviewer resolves a variance. A conflicting offline transaction enters review. Electronic approval never increases physical cash. [Register controls](../point-of-sale.md) |

## Work, service and inspection

| Record | Normal path | Stop, recovery and preserved facts |
| --- | --- | --- |
| Request | OPEN → ASSESSED → QUOTED → ACCEPTED where assessment is needed | Expired, declined, cancelled and withdrawn requests cannot accept an obsolete digest. The buyer must approve revisions. |
| Appointment | HELD → CONFIRMED | An expired or cancelled hold cannot be reused. A pending payment retains capacity until the authoritative outcome arrives. |
| Visit | SCHEDULED → CHECKED_IN → WORKING → SUBMITTED → COMPLETED | Completion requires the authorized decision. REWORK returns the work for correction. Record PAUSED, ACCESS_DENIED and NO_SHOW independently of commercial settlement. [Field access](../field-access.md) |
| Service contract | ACTIVE ↔ PAUSED, then TERMINATED | A recurring agreement does not itself collect future payments. Schedule changes and renewals require the appropriate consent. Each occurrence keeps its own history. |
| Trade package | Approved source grant, reviewed schedule, named trade work, independent inspection, source readback | Absence of the source, changed terms, an unrelated project or a principal attempting self-certification blocks progression. [Project handover](../project-handover.md) |
| Warranty | Covered product or completed work, active term, timely claim, inspection, remedy decision | Product and workmanship claims have different owners. Expiry stops new claims. Timely unresolved claims retain their history and review. [Asset service](../asset-service.md) |

The [requirements report](../vendor-artisan-requirements-matrix.md) separates focused test evidence from process acceptance. These transitions describe the implementation and do not certify every path.
