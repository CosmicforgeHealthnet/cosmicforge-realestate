# Point of sale

Provider migration 57 adds registers, device-bound shifts, local receipts, supervisor grants, cart approvals, adjustments and stock movements. Keep the tables on rollback. Use authenticated routes beneath `/api/v1/vendor-artisan/vendor/pos`. Every mutation requires an idempotency key.

1. An owner with recent step-up creates a register for a warehouse. A cashier needs an active VENDOR_CASHIER membership for that warehouse. Open a shift with the register, device UUIDv7 and opening cash in minor units. Keep the returned shift ID. Query `/registers/{id}/stock?sku=...` for available lots.
2. Keep the immutable local receipt UUIDv7, occurrence time, items, amounts, shift and device together. Each line identifies the lot, product revision, variant, exact quantity and unit, and subtotal. For a discount or included tax, have the owner approve the exact cart at `/approve-cart`. A changed cart requires a new approval.
3. POST CASH to `/sales` or replay OFFLINE_CASH at `/sync`. An accepted sale deducts stock. A duplicate with the same device, local ID and contents returns the existing receipt. Changed content is rejected. An offline conflict in REVIEW requires resolution. Do not retry under a new ID to bypass it.
4. Review the shift's receipts, dismiss invalid conflicts, and record voids or returns against the original receipt. Close the shift against the counted balance. An authorized separate supervisor must approve a variance. Lot reconciliation includes sales less adjustments. Cash is externally reported and never counts as a verified platform collection.

`TestPointOfSale` uses temporary PostgreSQL, signed partner doubles and a real Provider HTTP server. Electronic collections and Payment reconciliation for POS remain outstanding.
