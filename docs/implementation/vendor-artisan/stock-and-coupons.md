# Warehouse handling and coupon controls

These commands run in the existing Provider service and database. Both public prefixes reach the same records. Use a fresh idempotency key for each new action and repeat the original key on transport failure.

## Preparing an order

1. Read the paid order version and agreed pickup window. The owner or a worker assigned to that warehouse sends the order ID, version, line ID, window ID and exact quantity to `POST /vendor/pick-lists`. An active pick blocks a second allocation.
2. Send the shipment ID, current order version and actual number of packages to `POST /vendor/packings`. The branch grant is checked again. A revoked worker cannot finish the order. The owner can take over.
3. The owner reads `GET /vendor/shipments/{id}` for immutable pick and pack records with the actor, warehouse, time, order version and exact lot allocation. A missing package count on the older pack endpoint means it was never supplied. Pre-migration shipments have no invented handling history.
4. Pickup proof, delivery evidence and buyer inspection remain separate. Neither picking nor packing consumes a reservation or releases payment.

## Restricted stock

Record damage or quarantine using `POST /vendor/inventory/conditions` with lot ID, lot version, condition, unit, quantity and reason. Only uncommitted Vendor goods at the assigned warehouse qualify. The same locked ledger protects checkout, transfer and manufacturing allocations. A condition hold has no automatic expiry.

The inventory read reports physical units, total reserved units and the damaged and quarantine subsets. Subtract the reserved total once. Goods in transit and received returns awaiting inspection are outside source on-hand stock. A quarantined return stays outside the sellable balance. A clearance for on-hand goods cannot clear a returned shipment.

The owner reviews `GET /vendor/inventory/conditions` and supplies inspection findings and the current lot version to `POST /vendor/inventory/conditions/{id}/clear` after session verification. The original hold and inspection remain available for reconciliation. The ordinary reservation release endpoint refuses this operation. An active recall, expired lot or archived listing blocks clearance.

## Promotions and price history

The primary coupon shares its identifier with its promotion. A verified owner can issue additional codes using `POST /vendor/coupons`. All codes share the promotion's product revision, validity, per-buyer cap, total uses and financial budget. The seller's coupon list exposes opaque identifiers, usage and retirement times. The plaintext code and digest are excluded.

A quote pins the selected coupon. Retiring it invalidates a pending quote, even if another code is active for that campaign. Accepted holds retain their negotiated discount. Cancellation and expiry restore capacity. Codes cannot be recycled for another campaign on the same variant. Keep the original price book ID to retrieve prior terms from `GET /vendor/price-books/{id}`.

## Related listings

The owner can replace the set of connections at `PUT /vendor/products/{id}/links`. Use the source product version and current link revision, starting at zero. Each of up to twelve distinct targets identifies a published product or installation service in the same workspace and its precise version. Send an empty array to remove all links.

Marketplace reads `GET /catalogue/products/{id}/related`. It rechecks publication on the source and each target. Paused and obsolete links disappear from customer results. Selecting a related listing never changes the customer's cart, price or service booking automatically.
