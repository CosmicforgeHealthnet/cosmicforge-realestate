# Financial policy and reconciliation

[ADR-0004](../../adr/0004-shared-payment-authority.md) establishes Payment as the financial authority. Commercial rates, tax decisions, operating licences and live rails require separate approval. No test amount in this repository is a commercial default.

## Terms and consent

1. Admin uses a maker and a different checker to approve and activate a policy. Payment resolves the family, product, contract, jurisdiction, currency and effective time. [Commercial previews](../commercial-fees.md) describe the two read-only previews and invalidation on policy change.
2. The seller supplies versioned retail or volume terms. An all-units tier prices every unit at the selected tier. A marginal tier prices only the units within that interval. Compute using decimal quantities and exact rational arithmetic. Sum the line before rounding positive fractional minor units half up once. Reject unsupported currency, invalid precision, non-increasing thresholds and unsupported bounds.
3. Marketplace presents the buyer with the exact terms, tax and charge lines. Payment locks the selected version. Recheck the digest and source record on acceptance. A change to a preview or a later policy does not rewrite a prior agreement.
4. An earnings instruction identifies the intended beneficiary, verified subject, wallet and scope. The buyer authorizes payment separately. A pending attempt requires readback with its original reference. Never start a second collection to resolve an uncertain outcome.

## SKU and branch pricing

Use [the pricing handler](../../../services/vendor-artisan-service/internal/usecases/prices.go) for a revision and [audience checks](../../../services/vendor-artisan-service/internal/usecases/price_audiences.go) for its eligibility. Specify inclusive through_qty limits in ascending order. An omitted last limit is unbounded. The minimum applies to every audience. The latest book replaces the prior book immediately. A future start or elapsed end makes the current book unavailable. The register reads its assigned warehouse's tiers. For Marketplace, a specific prior collected order for the same seller takes precedence over the highest matching completed-order threshold. The seller does not receive the buyer's account ID.

The seller preview is a subtotal. It expires after at most fifteen minutes. Checkout pricing must cover the proposed commitment. Each original hold emits a quote lock. Unheld expiries run in batches of fifty, and held expiries follow the stock and installation release transaction. The quote event contains the checkout reference, state and expiry only. A discount uses the promotion budget under a row lock. Cancellation frees its use. Withdrawal preserves the terms already allocated to a held order.

## Allocation and reconciliation

| Source | Check before accepting the result | Exception handling |
| --- | --- | --- |
| [Multi-seller and installed products](../combined.md) | Match the intent and quote. For each item and installation compare the beneficiary, platform charge and applicable tax to the locked breakdown. The sum must equal the actual collected amount. | Preserve unresolved reservations. A partial product refund cannot settle or cancel the installation. |
| [Artisan visit](../booking-payments.md) | Match accepted report, payer, visit, labour, material and call-out breakdown and capped authority. A recurring date has its own acceptance. | Block duplicate billing of managed work or a mixed booking. Unsupported line mappings require amended terms. |
| [Manufacturing](../manufacturing.md) | Match the accepted specification, deposit and balance separately. Check net receipts and reversals. | A finished unit or a delivery alone cannot release funds. |
| [Rental](../rentals.md) | Reconcile hire, extensions and deposit separately. Determine equipment condition and approved remedies before release. | Preserve the disputed amount while review or a credit is outstanding. |
| [Point of sale](../point-of-sale.md) | Cash reconciles to the device and shift. An electronic receipt requires Payment confirmation. For drawer variance exclude electronic receipts. | Preserve offline conflicts and use an independent supervisor. A credit note alone cannot refund a collection. |
| [Invoicing](../invoices.md) | Match the original amount, tax, receipts, credits, reversals and outstanding balance to the correct source. | Surface unapplied credits, unmatched references and conflicting payment facts for review. |
| [Reporting](../reporting.md) | Filter by authorized role, branch and period. Count a combined payment once in All and allocate only the corresponding component in each role. | Retain freshness and exception indicators. Resolve differences against the source before exporting a replacement. |

## Refund and payout review

Use the original line and authority reference. Check the inspected quantity, decision, approved destination, prior attempts and remaining amount. Re-read the Payment outcome before recording a credit. Keep evidence, approval, adjustment and ledger references distinct. Repeating a callback or command must preserve the cumulative result. A reported cash refund, approved case, bank instruction, carrier delivery or worker retry alone cannot prove settlement.

Focused cases include TestPromotionReservations, TestSolarPackage, TestCommercialInvoices, TestElectronicPOS and TestReferredPartialRentalRefund. [The acceptance report](../vendor-artisan-requirements-matrix.md) records the current real-process evidence for J19, J21, J23 and J38. The external activation register is in [the staging handoff](../vendor-artisan-staging.md).

## Inventory valuation

An owner with a current step-up can capture a workspace inventory statement. Each capture records the database statement time and UTC calendar month. It describes stock physically present at that instant. It cannot be backdated. It excludes dispatched stock until receipt, and retains held quantities separately within on-hand stock.

The method is specific lot cost. Multiply the exact decimal quantity by the recorded unit cost in minor units. Round each nonnegative lot value once to the nearest minor unit, rounding half units up. Sum the results separately by currency. API totals use decimal strings to avoid precision loss. An explicit zero cost contributes zero. Positive lots without a cost are counted as uncosted. Customer, project and consigned lots are counted separately and excluded from vendor value. An expired lot remains visible for physical review. This statement does not post an accounting entry, calculate impairment or authorize a sale.

Use the capture ID to retrieve the frozen lot quantities, units, ownership, expiry flag and cost basis. Later adjustments affect the next statement. TestWarehouseInventoryControls verifies owner isolation, idempotent capture, frozen details and an approved adjustment.
