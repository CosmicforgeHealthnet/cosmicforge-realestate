# Corporate procurement

Business owns the property, budget line, purchasing permissions and approvals. Provider owns invitations, confidential bids, awards, reservations and dispatch. Business migration 56 and Provider migration 118 preserve existing vendor and managed supply records.

## Publish an invitation

1. Call `POST /api/v1/business/supply/rfqs` with the current property and source version, an active NGN budget and line, a spending ceiling, delivery region, deadline, invited seller workspace IDs and item lines. Supply a taxonomy type, specification, quantity, unit, optional allowed brands or grades and a due date for each line. Business creates request and line IDs. It checks company finance access, property maintenance access, current KYB, open fiscal period, budget and step-up.
2. Use the independent Business approval workflow for `COMMERCIAL_EXPENSE_APPROVAL` at the ceiling. The operation must bind `supply_rfq_id`, `digest`, `decision=PUBLISH` and `version`. Submit the approval ID, digest and version to `POST /supply/rfqs/{id}/approve` under the Business prefix. Publishing creates no budget commitment.
3. Call `POST /supply/rfqs/{id}/reconcile` with the latest version. Business sends the organization and request IDs to the signed Provider endpoint `POST /internal/v1/vendor-artisan/procurement/requests`. Provider fetches the exact grant from `GET /internal/v1/business-supply/procurement/requests/{id}` with the Business organization delegation. The source checks the approval, budget and property before publication. One invite creates a private tender. Two through ten invites create a limited tender.
4. Invited sellers use `GET /vendor/procurement/rfqs` and `POST /vendor/procurement/rfqs/{id}/bids` under the Vendor & Artisan prefix. The seller sees their own bids, the specification and region. Other bids, the source property, budget and corporate approvals remain private. Corporate awards require stock-backed catalog offers. Direct suppliers and make-to-order quotes remain separate workflows.
5. Reconcile again to compare live offers. Business reads `GET /internal/v1/vendor-artisan/procurement/requests/{id}?organisation_id=…` and checks the signed response against the grant, invited sellers, line restrictions, request version and each offer digest. Read the stored projection with `GET /supply/rfqs/{id}`. Retry a publication timeout by reconciling the same request. The Business finance worker also retries approved requests with the original idempotency key and bounded backoff. The existing remote request is recovered from signed readback.

## Scope and history

`GET /supply/catalogue` applies the employee's inherited property access. Supply `property_id`, optional `branch_id` and `department_id`, the catalogue kind and search criteria. The service checks the optional selectors against canonical property ancestors and removes them before the supplier call. `GET /supply/rfqs`, `/supply/orders`, `/supply/rentals`, `/supply/service-bookings`, `/supply/returns` and `/supply/warranties` also require finance read authority. They filter by organization, property and kind before returning up to 50 entries. Continue with the last ID as `cursor`.

## Commit and receive material

Submit `POST /supply/purchase-requests` with `SUPPLY_PURCHASE` and the selected offer's `rfq` reference. Preserve the authorized product, revision, variant, unit, quantity and due date. Use the current property version, budget and line. The tax equals quantity times unit tax. The gross amount includes merchandise, tax and shipping. Business requires exact minor units and rejects stale observations older than ten minutes.

Authorize the resulting order through a separate `COMMERCIAL_EXPENSE_APPROVAL` for its exact gross amount. Bind `supply_order_id`, `digest`, `decision=AUTHORIZE` and `version` and submit to `POST /supply/orders/{id}/approve`. Business serializes updates under the organization lock, locks the request and reads the current budget line, checks remaining quantity and total commitments and records one approval per bid. The order is the purchase order.

`POST /supply/orders/{id}/reconcile` or the existing order reconciliation worker submits the command ID to `POST /internal/v1/vendor-artisan/procurement/awards`. Provider reads the current signed Business order, checks seller eligibility, bid version, expiry, line quantity and ceiling, and reserves stock at the agreed price in the award transaction. Any failure rolls back the supplier award and reservation. Refresh the RFQ before committing the next split. A missing supplier response cannot release a source commitment.

The approved order uses the existing managed supply dispatch, delivery acceptance, invoicing, payment verification and claim routes. A reservation alone cannot mark an invoice paid or authorize seller release.

## Asset replacement

An optional `replacement` object identifies the current `asset_id` and `version`. The asset must be active in the buying organisation and its containment chain must resolve to the requested property. The source binds this reference into the tender digest and checks it at publication and again before committing an award. Registrations with another organisation, property or version cannot authorize spending. Suppliers see the approved commercial specification. The source retains serial numbers and asset history.

[Individual owners](owner-procurement.md) follow their own property consent workflow.

## Verification

- `TestBusinessRFQ` exercises source creation, independent approval, wrong-service denial, forged seller rejection, refresh replay, modified price rejection, exact authorization and duplicate purchase prevention.
- `TestBusinessProcurement` exercises a changed source digest, invitation privacy, competing offers, wrong-organization denial, stale price and version rejection, two supplier orders totaling seven units and a single commitment per bid.
- `TestBusinessSupplyOrder` and `TestBusinessManagerWarranty` cover source authorization, signed delivery observations and return or warranty requests. The RFQ tests use signed counterpart fixtures. They do not establish an end-to-end corporate procurement process result.

## Wholesale orders

A Business buyer with property access can use `GET /supply/catalogue?kind=wholesale&property_id={property_id}`. Branch and department restrictions apply. The signed Provider catalogue lists current public wholesale price books from approved sellers, including the SKU, unit, tier prices, minimum quantity and validity window. Books with any restricted pricing audience are excluded. No customer list or private tier is returned.

Use `SUPPLY_PURCHASE` on the ordinary purchase request with the returned `wholesale_price_book_id`, listing version, SKU, quantity, unit, tax, gross amount and expiry. Each price book revision has a distinct immutable ID. The company approves that exact request using the existing budget, signatory and separation of duties checks. A project bid, Owner or manager command cannot claim the wholesale price by substituting a book ID.

At commitment, Provider compares the latest book with the approved ID, verifies wholesale eligibility and prices the exact quantity. Expired and superseded books require a fresh offer. A wholesale invoice includes the same book ID and uses the `VENDOR_WHOLESALE` financial policy. The protected company allocation, receipt and return controls follow the [managed supply workflow](managed-supply.md).
