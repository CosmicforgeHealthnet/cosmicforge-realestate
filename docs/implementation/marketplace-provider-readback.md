# Marketplace commerce readback

## Authority and isolation

Marketplace uses the authenticated customer account for the saved-products wishlist, comparison list and cart. Each mutation includes the collection kind and account in its database predicate. The client supplies the public product revision and variant. Provider confirms the unit and current revision before a save. Checkout copies the selected cart lines and exact unit conversions. Later edits to the cart leave that snapshot unchanged. Commerce identifiers are separate from reservations for property stays.

Private quote requests, order lines, warranties, rentals and service requests use delegated calls to Provider. An order dispute requires the paid order version and line identifier. Provider sends it for an independent Admin decision. The buyer can challenge a rejection or acknowledge an accepted resolution. A decision alone cannot move money. See [return traceability](return-traceability.md).

Property work uses its issuing authority. Provider rechecks the signed Owner or Business command, property, assignment, approval and digest. A managed hire uses its own source identifier and is excluded from a private buyer's rental list and actions. Marketplace sends tenant or guest issues through the occupancy authority. The requester cannot supply an alternative recipient.

## Provider change notifications

Marketplace migration 19 records one counter and high-water timestamp per family. No customer, aggregate identifier or message body enters this table. The transaction that increments the counter also deduplicates the producer event in the standard inbox. A delayed unique message triggers refresh without moving the timestamp backwards.

The worker uses 15 separate JetStream durables with exact subject permissions. The subject prefix is configured by the service. In staging the subjects below start with `realestate.artisan.` and end in `.v1`.

| Source topics | Affected reads |
| --- | --- |
| `product.changed`, `inventory.changed`, `reservation.expired` | Product catalogue, related products, variant checks and packages |
| `service.published`, `service.withdrawn`, `slot.changed`, `booking.changed` | Service search, appointments, availability and packages |
| `package.published` | Packages |
| `job_request.changed` | Service requests |
| `rental.state_changed` | Hire availability, private list and payment mandate |
| `seller_order.updated`, `return.changed` | Buyer order tracking and pending checkout recovery for seller order changes |
| `product_warranty.changed`, `product_claim.changed`, `service_warranty.changed` | Product holder, order and service warranty reads |

Every affected read goes to the signed Provider source, including while the broker is disconnected. If the pertinent counter changes during a GET, Marketplace discards the original response and reads once more under the same actor. It decodes only the selected response, so a field removed on refresh cannot leak from the first reply. A failed refresh returns an error. Replaying a write from a notification is forbidden. The local counters carry no entitlement, price, stock quantity or payment status. Optional wishlist alerts are disabled.

The existing commerce-hold consumer and seller-order hints can advance a pending checkout's reconciliation time. A bounded worker verifies the reservation or retrieves a signed Payment receipt. Only these authorities can establish success or failure. A rental collection also requires the exact buyer, wallet, agreement, policy, line amounts and protected deposit. After authorizing a held hire Marketplace reads it again before using the receipt. An expired or closed rental cannot issue a new checkout URL. A settled receipt can still be read after return. See [rental terms](rentals.md).

## Verification and release

Apply migration 19 before starting the new Marketplace API and worker. Retain the broker filter permissions for the duration of the worker rollout. For rollback, stop new workers and restore the preceding application before removing the counters. They contain no financial or customer record. Subsequent reads always obtain live source facts.

- `TestMarketplaceProviderRefreshBroker` consumes all 15 queued subjects from a local JetStream server using the Marketplace worker. `TestStagingBrokerPermissions` exercises the separate staging ACL against a disposable broker, including refusal of a bare consumer create, an unrelated filter and a foreign pull.
- `TestMarketplaceProviderInvalidation` injects updates during a product selection and rental read, exercises duplicate and late delivery, and denies cross-account mutations. A seller message claiming payment only brings forward signed reconciliation.
- `TestRentalCheckoutPayment` and `TestOperatorRentalCheckoutPayment` check the original terms, operator, deposit, terminal readback and refusal of a changed deadline. `TestCommerceReconcilesLostResponse` exercises a broker restart and recovery after an unknown outcome.
- The gateway fixtures `TestCombinedCheckoutRealProcess` and `TestVendorRentalAndVerifiedReviewRealProcess` include a paid delivery dispute and mutual early return respectively. These additional steps require execution on the updated binaries.
