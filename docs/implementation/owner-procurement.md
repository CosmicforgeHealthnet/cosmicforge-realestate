# Owner procurement and replacement assets

All public paths below are relative to the Owner service API. A verified primary owner with a current step-up can request competing offers for a property. A quote request grants no purchase, delivery, payout or debit authority.

1. Send `POST /supply/rfqs` with the current property ownership version, a budget ceiling in minor units, region, deadline, invited sellers and item specifications. The service assigns request and line IDs. For replacement work, include `replacement.asset_id` and `replacement.version` from the active property asset register. The approval digest binds both fields. The supplier service receives the signed authority, while seller views exclude the private asset reference.
2. Read `GET /supply/rfqs/{id}` to review the exact proposed terms. The owner can inspect the tender. A co-owner can inspect a pending consent and decide through the existing ownership consent API. The temporary view closes after the decision. Unrelated accounts cannot inspect bids.
3. Post the current version and digest to `/supply/rfqs/{id}/authorize` once the required consents have been recorded. The Owner service rechecks the primary record, property verification, current version and active asset. Only the signed Vendor & Artisan caller may read `GET /internal/v1/owner/procurement/requests/{id}`.
4. Send `POST /supply/rfqs/{id}/reconcile` with the current proposal version to publish or refresh the offers. Publication uses a stable request key. Background recovery retries the same publication and checks its signed result. The source checks the request, digest and scope and stores the supplier observation.
5. Copy the selected offer's award reference and matching commercial terms into `POST /supply/orders`. The observation must be current within ten minutes. A revised price, stale request or bid version, substituted item, retired asset or different owner cannot authorize a new purchase. The order needs independent consent and an explicit `POST /supply/orders/{id}/authorize` before the supplier can accept it.

Follow the [managed supply workflow](managed-supply.md) for dispatch, receipts, invoicing, payment verification and claims. Existing obligations keep their original approvals and history. The [Business workflow](business-procurement.md) uses company budget and finance authority.

## Verification

`TestOwnerRFQ` covers the source and ownership boundary using a signed supplier fixture. `TestOwnerProcurement` covers the supplier boundary using a signed source fixture. The tests use PostgreSQL. They do not establish an end-to-end Owner tender process result.
