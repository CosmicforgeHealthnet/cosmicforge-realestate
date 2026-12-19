# Commercial policy and fee previews

Admin controls the versioned policy lifecycle. The existing `/api/v1/admin/financial-policies` commands submit, approve and activate policies and handle revocation through the independent maker and checker flow. Payment supplies the effective policy for the requested family, product, contract, currency, jurisdiction and time. Only Payment can lock terms against a collection.

## Preview

Use the authenticated `/api/v1/vendor-artisan` prefix or the existing Artisan prefix. GET `/finance/fee-preview` accepts `preview_id` and an optional `kind`.

| Kind | Identifier | Selected policy |
| --- | --- | --- |
| VENDOR_GOODS, the default | Seller's unexpired price preview from the current product and SKU price book | VENDOR_GOODS, READY_STOCK, GOODS |
| VENDOR_WHOLESALE | Unexpired preview of an authorized wholesale price book with a minimum quantity | VENDOR_WHOLESALE, WHOLESALE, GOODS |
| ARTISAN_SERVICE | Latest unexpired quote on the seller's quoted service request | ARTISAN_SERVICE, VISIT, SERVICE |
| ARTISAN_RECURRING | Ready payment for a customer-accepted recurring visit | ARTISAN_RECURRING, SERVICE_PERIOD, SERVICE |
| ARTISAN_MANPOWER | Ready payment for an accepted staffed shift with attendance | ARTISAN_MANPOWER, STAFFED_SHIFT, SERVICE |

The NGN display uses the stored subtotal or validated labour, material and call-out lines. Payment must return an active approved one-time policy including explicit tax terms for the displayed components. Unsupported service lines and project schedule quotes are outside this preview. A zero tax requires an explicit approved zero rate. An absent beneficiary charge for a component leaves the full component amount with the seller.

`lines` shows gross minor units, fee and tax rates including rounding and any cap, bearer and base, deductions, tax and remaining seller amount. `payer_total_minor` includes the displayed tax. It excludes any separately quoted logistics or other services. The seller's `after_fee_minor` and the shown fee are estimates. Gross sales volume, recognized platform revenue and net earnings require separate accounting. A display creates no collection, release, ledger posting or payout.

The stable `fee_preview_id` identifies a stored observation. The response includes policy ID, version, effective date, expiry and cancellation and refund policy references. A revised quote, expired offer or changed price book requires a fresh identifier. An unavailable or unapproved policy returns 503. Each request resolves Payment again and checks the original quote or price book a second time before saving. Payment must still approve the exact version at lock time.

## Wholesale checkout

Provider migration 178 adds `wholesale` to versioned SKU price books. The owner selects `wholesale=true` and a positive `minimum_qty` when saving a book. Its product must have the active Vendor grant and approved publication for the same application that selected the wholesale merchant model. The same merchant authorization must still apply at quote and reservation. A volume discount by itself leaves a retail book unchanged.

A wholesale book applies to the whole SKU revision. Use a separate SKU or price revision for independent retail offers. The commercial order cannot mix retail and wholesale families in one quote. A wholesale-only book cannot supply a cash register or a combined installation package. Existing retail and package quotes keep their original interpretation.

Marketplace resolves the wholesale policy and confirms the payer's exact terms. A signed Provider commitment must include the wholesale designation and seller amounts. Payment checks them against the locked policy before collection and allocation. The tax and beneficiary fee use the approved goods component rules and remain distinct from the seller's earnings.

## Activation and revocation

Apply Provider migration 85. The `artisan-service-financial-policy` durable listens to `admin.financial_policy.updated.v1` on the Admin stream. The staging broker permits this durable to register only the exact policy event subject. Confirmed ACTIVATED, SUPERSEDED and REVOKED operations advance `provider_commercial_policy_refs` by Admin version and invalidate affected `provider_fee_previews`. An older delivery cannot roll back a reference. A concurrent change during a preview requires a fresh read. Outbox events carry no executable prices. Activation and revocation do not change prior Payment locks. A scheduled revocation takes effect according to Payment's effective-time check.

## Optional feature register

GET `/finance/commercial-features` reports SUBSCRIPTIONS and SPONSORED_PLACEMENTS as disabled. No purchase, renewal or entitlement is available. Neither item is required for baseline operation. The register cannot change seller eligibility, moderation or ranking. Future activation requires an approved commercial model and functioning lifecycle, cancellation and payment controls.

## Policy revenue readback

A financial policy author or approver can call GET `/financial-policies/{id}/revenue` under the Admin prefix after Payment activation, including after supersession or revocation. The Admin service checks the returned ID, policy key, version and currency against its own approved record, rejects inconsistent aggregates and sends a private response with caching disabled. A missing Payment response fails the read. A successful response with no allocations has an empty `items` list.

Payment serves the signed internal request only to Admin. Each observation groups the latest allocation for each payment intent by legal entity within the policy currency. There are no customer, wallet or order references. All monetary values use minor units.

- `allocated_gross_minor` includes the full allocated amount. `gmv_minor` includes the beneficiary entitlements and allocated platform fees, excluding separate tax, refundable deposits and other reserves or processing amounts.
- `beneficiary_net_minor` is the amount allocated after platform fees. Holds, disputes, refunds and withdrawals can affect how much a beneficiary receives.
- `commission_allocated_minor` records the platform component. `commission_released_minor` and `commission_posted_minor` show release and the net credits less debits observed in the Payment revenue account specific to that line. A beneficiary payout or release alone contributes no platform posting.
- `settled_allocations` requires verified collection, settlement and the funding record. `review_allocations` flags affected intents once each, including disputes, reversals, unresolved or confirmed refunds, and posting exceptions. `commission_posted_under_review_minor` is a subset of posted fees. Confirmed refunds exclude reversed refund attempts. Collection reversals are separate.

These are operational observations over Payment records, with no ledger writes or accounting recognition decision. Each response covers a single policy version as of `observed_at`. An external carrier quote or payable without a Payment allocation leaves these totals unchanged.

## Category rates for Marketplace checkouts

A maker can include `category_rates` on an approved component fee or payer tax. Each entry contains an exact catalogue `category_key` and a complete `rate` with basis points, rounding and an optional cap. The same contract reference, component basis and payer or beneficiary rule apply. Only Marketplace retail goods, wholesale goods, and the goods and labour in a mixed installation or maintenance policy support this selector. A goods key starts with `vendor/` and a labour key with `artisan/`. Wildcards and duplicate keys are refused.

The default rate applies to reviewed categories without a matching entry. A matching entry replaces the entire rate and may explicitly waive a fee or tax. The cap applies once to its component. Neither the customer nor seller supplies a category for a purchase. Provider derives it from the approved product or trade and pins the keys by variant and labour booking in `component_categories`. A seller can inspect the resolved rule on a current price preview. A differentiated preview requires a published and reviewed category.

Marketplace computes fees on the agreed line after any accepted discount. The buyer's digest includes the policy and Provider quote. Payment independently resolves the rate and compares the resulting fee and tax against the locked terms. A signed Provider commitment must match the categories for that quote before Payment permits collection. Previous quotes without category keys may continue with their original undifferentiated policy. A new differentiated policy requires a fresh quote if those keys are missing.

## Verification

Provider `TestVendorProductDraftHistoryAndSKUOwnership` exercises current goods pricing, duplicate observations, out-of-order events, invalidation, disabled features and denial on a refused Payment read. `TestServiceAppointments` checks separate labour and materials deductions, payer tax and stale quote denial. Both use a signed Payment client with a test double. Shared `TestStagingBrokerPermissions` exercises the real embedded broker configuration using disposable credentials. These checks do not activate any external providers.

Admin `TestFinancialPolicyAuthoringMakerCheckerActivationAndRevocation` covers draft, role, outage and inconsistent readback failures. Payment `TestWholesaleCollection` compares an unfunded allocation, funded allocation and replayed commission release before a confirmed chargeback reverses the platform credit. `TestPartnerPackageAllocation` and `TestRentalBackingDepositRefund` distinguish refunded goods and refundable security deposits from platform amounts.
