# Warehouse custody and stock reconciliation

Provider migrations 96 and 97 extend the existing location, lot, reservation, movement and transfer histories in artisan_db. Both gateway prefixes use the same commands and idempotency records. [The operation list](api-event-worker-inventory.md) identifies handlers and caller requirements.

## Receiving and valuation

The owner receives a product variant in its current unit of sale. Each lot is identified by warehouse, SKU, batch and ownership. Expiry, custody reference and unit cost must agree for receipts into that lot. Use a new batch for a different cost basis. The optional serial identifies one indivisible unit in a distinct batch. Case-insensitive uniqueness within the workspace protects the original receipt even after the batch leaves stock. A second index prevents two positive balances for one serial. A transfer carries the serial and basis to the receiving lot.

Vendor stock alone can be offered for sale. A consignment or project receipt requires a custody reference. Customer, consigned and project material stays out of availability, reservations, cashier sales and the employee count queue. Expired and reserved quantities remain distinct from physically present stock.

Valuation uses specific identification per lot at the time of the inventory query. Multiply physical quantity by the recorded unit cost in the product currency, then round the nonnegative result once to the nearest minor unit, rounding a tie upwards. The API returns value_minor as decimal text and valued_at as the query timestamp. Unknown costs and values remain null. Transfers never change cost. These figures measure stock on hand, including reserved units. They exclude in-transit units and do not recognize revenue or aggregate currencies. This is an operational valuation, without a period-close accounting posting.

## Counts and corrections

1. An active VENDOR_WAREHOUSE employee lists counting-lots for their assigned branch. The response omits reference balances, customer records and financial data.
2. The employee submits a nonnegative observed quantity, reason, unit and lot version. A serialized unit may be confirmed or reported missing. Positive serial creation requires a receipt.
3. The owner reads the count queue and uses a recent step-up to approve or decline. The service locks the lot and rechecks the employment, branch, version, original quantity, Vendor role and live holds. Lowering stock below a live reservation fails atomically. A stale record can be declined. A second decision fails.
4. Approval writes a signed quantity difference and updates the physical lot in one transaction. Reconciliation rebuilds the balance from receipts, transfers, recorded adjustments, consumption, order collection, replacement, project dispatch, manufactured deliveries and net till sales. A mismatch remains visible for investigation. The reconciliation read never repairs the lot.

## Layout, transfers and closure

An owner with a current step-up can set a location type, opening hours, service regions and active bin capacity. Public pickup capacity uses separately managed appointment windows. Put-away moves one complete batch at its current version within the warehouse. It creates an immutable movement without changing the quantity. An occupied bin cannot be retired. Retiring an empty bin clears its assignment on empty batches and preserves its history.

Transfer dispatch subtracts available source stock. Receipt credits only the actual amount received. The receiving owner must name the correct destination and record a reason for shortages. An optional arrival deadline lets the worker flag a late transfer once. The receiver can still use the original dispatch version. The verified loss review retains the actual receipt and leaves both balances unchanged.

Closure takes an exclusive location lock before checking dependencies. New receipts, transfer requests, register use, production, procurement, equipment registration, pickup windows and staff assignments check the location under a conflicting lock. Transfer or settle stock, close open shifts, resolve shortages and cases, retire scoped staff templates and end membership assignments first. A depot with registered rental equipment remains blocked. Equipment reassignment needs a separate lifecycle. Retain the additive schema after operational use. The rollback guards reject loss of audit records.

## Verification

Run the Provider integration tests with an isolated PostgreSQL database and Redis. TestVendorProductDraftHistoryAndSKUOwnership checks configured capacity, bin use, branch closure, buyer-independent stock, transfer shortages and movement reconstruction. TestWarehouseInventoryControls checks serialized intake, fixed cost basis, external custody, blind counts, reserved stock, employee revocation, stale decisions and reconciliation. TestCompanyStaffAccess checks closure while a staff invitation or pickup window remains. TestMultiSellerCommitments exercises 100 competing requests. TestVendorArtisanPublicRouteCompatibility also contains a real gateway exercise. Its full run must pass separately.
