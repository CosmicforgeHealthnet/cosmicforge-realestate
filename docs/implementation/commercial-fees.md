# Commercial policy and fee previews

Admin controls the versioned policy lifecycle. The existing `/api/v1/admin/financial-policies` commands submit, approve and activate policies and handle revocation through the independent maker and checker flow. Payment supplies the effective policy for the requested family, product, contract, currency, jurisdiction and time. Only Payment can lock terms against a collection.

## Preview

Use the authenticated `/api/v1/vendor-artisan` prefix or the existing Artisan prefix. GET `/finance/fee-preview` accepts `preview_id` and an optional `kind`.

| Kind | Identifier | Selected policy |
| --- | --- | --- |
| VENDOR_GOODS, the default | Seller's unexpired price preview from the current product and SKU price book | VENDOR_GOODS, READY_STOCK, GOODS |
| ARTISAN_SERVICE | Latest unexpired quote on the seller's quoted service request | ARTISAN_SERVICE, VISIT, SERVICE |

The NGN display uses the stored subtotal or validated labour, material and call-out lines. Payment must return an active approved one-time policy including explicit tax terms for the displayed components. Unsupported service lines and project schedule quotes are outside this preview. A zero tax requires an explicit approved zero rate. An absent beneficiary charge for a component leaves the full component amount with the seller.

`lines` shows gross minor units, fee and tax rates including rounding and any cap, bearer and base, deductions, tax and remaining seller amount. `payer_total_minor` includes the displayed tax. It excludes any separately quoted logistics or other services. The seller's `after_fee_minor` and the shown fee are estimates. Gross sales volume, recognized platform revenue and net earnings require separate accounting. A display creates no collection, release, ledger posting or payout.

The stable `fee_preview_id` identifies a stored observation. The response includes policy ID, version, effective date, expiry and cancellation and refund policy references. A revised quote, expired offer or changed price book requires a fresh identifier. An unavailable or unapproved policy returns 503. Each request resolves Payment again and checks the original quote or price book a second time before saving. Payment must still approve the exact version at lock time.

## Activation and revocation

Apply Provider migration 85. The `artisan-service-financial-policy` durable listens to `admin.financial_policy.updated.v1` on the Admin stream. The staging broker permits this durable to register only the exact policy event subject. Confirmed ACTIVATED, SUPERSEDED and REVOKED operations advance `provider_commercial_policy_refs` by Admin version and invalidate affected `provider_fee_previews`. An older delivery cannot roll back a reference. A concurrent change during a preview requires a fresh read. Outbox events carry no executable prices. Activation and revocation do not change prior Payment locks. A scheduled revocation takes effect according to Payment's effective-time check.

## Optional feature register

GET `/finance/commercial-features` reports SUBSCRIPTIONS and SPONSORED_PLACEMENTS as disabled. No purchase, renewal or entitlement is available. Neither item is required for baseline operation. The register cannot change seller eligibility, moderation or ranking. Future activation requires an approved commercial model and functioning lifecycle, cancellation and payment controls.

## Verification

Provider `TestVendorProductDraftHistoryAndSKUOwnership` exercises current goods pricing, duplicate observations, out-of-order events, invalidation, disabled features and denial on a refused Payment read. `TestServiceAppointments` checks separate labour and materials deductions, payer tax and stale quote denial. Both use a signed Payment client with a test double. Shared `TestStagingBrokerPermissions` exercises the real embedded broker configuration using disposable credentials. These checks do not activate any external providers.
