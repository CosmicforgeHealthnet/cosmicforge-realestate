# Return and replacement traceability

A signed Marketplace buyer selects the shipment, batch, quantity and reason from an accepted order. A serial is required exactly when the original lot was serialized. A wrong serial is indistinguishable from an unrelated item. The request reserves only the remaining eligible quantity for that shipment, lot and order line. The return retains the original product version, region, listing terms, collection time, review window result and serial. An elapsed window routes the request for review. It does not erase the buyer's right to file.

The workspace owner authorizes receipt and verifies the returned batch, quantity and serial through `/vendor/returns/{id}/receive`. At inspection the owner records findings and chooses restock, quarantine or disposal. Only restock restores availability, once, to the original unexpired vendor lot at an open warehouse. The service refuses a second active copy of a serial.

A replacement requires another batch of the same SKU and unit at the original open warehouse. A serialized return requires a different serialized replacement. The seller supplies its serial and a short-lived handover code at `/vendor/returns/{id}/replace`. The signed buyer submits the current version, replacement batch, serial and code through `/commerce-checkouts/{id}/replacements`. Only a matching unexpired hold can be consumed. A collected replacement cannot be refunded.

Migration 98 freezes the original serial, batch and recorded unit cost on the lot. The private owner return read shows the original and replacement costs and currencies independently. The buyer order carries accepted batch and replacement identifiers, without supplier cost or warehouse location. Keep stock and returns migrations together during rollback.

Migration 100 schedules a 24-hour operational reminder for each unresolved return version, including failed or pending Payment cases. The worker locks the current return, skips concurrent work and emits `artisan.return.overdue.v1` once without changing the return version, financial decision or physical stock. The buyer and owner can read the current follow-up and escalation timestamps. The owner history preserves past escalations after closure. The Vendor dashboard distinguishes current overdue returns from those that have ever needed escalation. This reminder is not a consumer deadline.

## Cancelling an unpicked paid order line

The original buyer uses `POST /commerce-checkouts/{id}/line-cancellations` with `order_id`, `line_id`, `order_version`, `amount_minor` and a cancellation `reason`. The amount must match the entire line subtotal plus its tax. The order and its payment stay intact. Provider locks the seller order against concurrent picking, checks the signed checkout, and requires the original held quantity. Already dispatched, partly collected and installation-package lines are excluded. The ordinary returns process applies after collection.

The seller reads `GET /vendor/orders/{id}`. Each line shows progress, accepted and returned quantities and the cancellation decision, if any. The seller owner responds after step-up at `POST /vendor/orders/{id}/line-cancellations` with the latest `order_version`, `cancellation_id`, `amount_minor`, `decision` and `reason`. A decline requires `FULFILMENT_REQUIRED` or `TERMS_EXCLUDE_CANCELLATION` and permits picking again. A referral uses `REFER` and `BUYER_REQUEST`. The financial review identifies the unpicked quantity, allocation and original intent. It does not assert that a return was inspected.

Payment validates the original allocation and caps relief to the affected product and its tax. Admin approval and Payment confirmation remain separate. Provider reconciles the signed result against the request, checks the original quote, intent, checkout, hold, currency, total and allocation again, then releases only the affected reserved lots. Failed or partial refunds retain the hold. A reversal after release opens a review and blocks closure without a second stock movement. Credit notes and invoice reconciliation continue against the original price. The order-line event uses the seller order version and contains no buyer identity, address or payment details.

`TestPaidLineCancellation` exercises partial dispatch, invalid ownership, stale amounts, partial refund, an unapproved result, a superseded allocation, confirmation, duplicate observation and reversal using isolated authority doubles. `TestBuyerLineCancellation` checks the Marketplace identity binding, response checks and idempotent retry.

## Confirmed refund recovery

Payment checks the confirmed result for every original-instrument attempt. A negative provider reply without confirmation that no debit occurred remains unresolved. A confirmed failed attempt changes the projected return to `FAILED` while that amount is unpaid. When later, confirmed refunds for the same financial case cover the failed amount, that old attempt no longer holds the return in failure. An unrelated component cannot clear it. Reversals are excluded from received value.

`TestMarketplacePackageAllocation` covers an inspected goods return of 6060 minor units, including the seller, platform and tax shares. It simulates an inconclusive failure, a confirmed failure, retry, partial progress and final refund, with each duplicate charge blocked. All payments use an isolated financial rail double. The installer remains separately credited with 3960.

## Earnings after inspection

Buyer-confirmed goods release requires an accepted shipment under the original order, a settled payment, a matching beneficiary allocation, and no open product claim, recall or returned quantities on that shipment. The evidence binds the accepted amount, line, inspection and physical goods. Informational changes to warranty or delivery status are excluded from new fingerprints. A timeout preserves the existing proof identity. An expired proof can be replaced only after Payment reports a stale or absent financial record. A generic permission error cannot authorize a new proof.

`TestMixedCheckout` simulates an unknown goods release result followed by a temporary authorization failure, a changed delivery readback and replay of the original journal. `TestGoodsEvidenceRenewal` and `TestGoodsEvidenceBindsInspection` check renewal decisions and immutable acceptance details.

## Product warranty after an exchange

Migration 105 links a product claim to a covered reservation. Claims require the accepted batch, plus the exact serial for serialized goods. A confirmed refund or exchange removes only the returned quantity from new claims. Submitted claims and their appeals remain actionable after expiry and role withdrawal.

A seller that can honor the existing terms on a replacement includes the original `warranty_id` in the offer. Provider checks the accepted shipment and active term at offer and collection. Only the collected replacement becomes eligible, for the remaining original period. The issuer, buyer, start and end dates do not change. An offer without the warranty reference confers no replacement coverage through this workflow. The buyer's original order and the seller's warranty list expose the covered batches, quantities and serials. The seller's other obligations remain separate.

The worker flags an unanswered product submission or appeal after 24 hours. An owner notice and per-version history accompany the overdue marker. This operational target never decides a claim or changes its version. The closure check stops counting a replaced return only when handover and the corresponding inventory movement agree. Outstanding warranty, financial and dispute checks continue independently. Schema rollback preserves historical claims and replacement evidence.

`TestMultiSellerCommitments` exercises incorrect and missing serials, quantities above the returned line, wrong recipients, duplicate requests and collections, one restoration, immutable costs and lot reconciliation. It checks a seller-confirmed warranty on the replacement, claim submission after role withdrawal, appeal notices and resolution after expiry. `TestCombinedCheckoutRealProcess` uses an isolated rail to exercise a one-kit refund while preserving installer earnings. A separate sale tests rejection of the wrong serial, quarantine of the original kit, one-time replacement handover and denial of a subsequent refund. The replacement keeps its original expiry. During closure review, the buyer cannot open a new claim on the returned serial, and a different buyer cannot file on the replacement. The original buyer can submit a claim on the new serial and accept the seller's remedy. Serial checks do not certify a physical inspection or authorize a refund. The separate Admin and Payment decisions are still required.

## Warranty servicing after closure

A Vendor can include `allow_warranty_handover: true` with a dated warranty at publication. The accepted quote and order line record that choice. Prior purchases without this permission retain their original servicing arrangements. The issuer, buyer, covered items, expiry and payment obligations do not change during a handover.

1. An owner with a closure or withdrawal blocked on open commitments uses `POST /privacy/requests/{id}/handovers` with kind `WARRANTY` and the intended successor workspace. An invitation alone cannot discharge coverage.
2. The successor reads `GET /privacy/handovers`. Eligible invitations show the title, retained quantity, issuer, terms, dates and terms digest. Acceptance at `POST /privacy/handovers/{id}/decide` requires that digest. Both owner actions require step-up.
3. The buyer reviews the servicing name and proposal in the original purchase at `GET /commerce-checkouts/{id}/orders`. The buyer explicitly authorizes `POST /commerce-checkouts/{id}/warranty-handover` with `warranty_id`, `handover_id`, `terms_digest` and `accept` set to true. A pending return or claim blocks this operation. The signed Provider command checks the buyer, quote, order, owner approval, legal holds, active successor, current matching category, verification and required cover. Retries reuse the original idempotency key.
4. Approval moves the servicing obligation and future claim alerts to the successor. Their `GET /vendor/warranties` shows covered items and subsequent claim details. The successor receives neither earlier messages nor the original order price or buyer identity. Previous conversation grants cannot transfer. The buyer retains their purchase and complete claim history.
5. The original owner must still pass the ordinary closure checks, including renewed successor eligibility, Admin decision, legal and financial clearance and unrelated commitments. A timely claim remains actionable after expiry. Only one servicing handover per warranty is supported.

For a supply and installation purchase, `POST /commerce-checkouts/{id}/claims` defaults to product coverage. Use `coverage_type` of `WORKMANSHIP` to send a labour claim to the exact installation booking with its own warranty ID. Product serial and batch fields are forbidden for that route.

`TestRecallReview` checks precautionary withdrawal, rejection of a mismatched scope or a single decision-maker, clearance and a subsequent confirmed recall.

`TestWarrantyServicing` follows the original and exchanged kits through a claim during the invitation, a full closure and a new claim handled by the successor. It uses signed Admin, Payment and Verification doubles at the Provider boundary. `TestMixedCheckout` checks Marketplace routing, wrong buyer denial, refusal of mismatched acknowledgments and replay.
