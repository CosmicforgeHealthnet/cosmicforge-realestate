# Catalogue approval and field validation

The imported catalogue has 1,089 canonical product and service types. Its two review labels, `STANDARD_REVIEW` and `REVIEW_REQUIRED`, describe the initial queue. Both require verified roles, category approval, draft review and disabled paid publication. A malformed policy prevents import. The seed contains no permission to trade.

## Approved revisions

Admin authors the immutable draft. A separate reviewer approves its digest. The Provider validates it again when applying the signed command. All optional fields below are covered by the same digest. The effective revision is selected using database time. A forward retirement removes the display overrides and prevents new sales while retaining the historical snapshot.

| Field | Effect |
| --- | --- |
| `display` | Positive order, localized labels and a short local icon identifier. URLs and markup are rejected. Ties use seed order. |
| `allowed_regions` | Every advertised service area or the product's listing region must be covered. |
| `sale_units` | A subset of the canonical unit options. Product-only. |
| `allowed_grades` | Explicit grade values for a product type whose schema defines a grade. |
| `risk_tier` | The default keeps the approved evidence requirements. ELEVATED requires safety or certification. RESTRICTED requires both. Legal and category proof always apply. |
| `conditions` | The reviewer explicitly selects each permitted product condition. No generic permission for used or refurbished stock follows from a risk label. |

The category directory accepts a locale such as `fr` or `en-NG`. Untranslated nodes keep the canonical English name. The role, type ID, canonical link and SKU identity remain stable when a translation changes. Public results omit evidence documents, category requests and moderation records.

## Draft validation

A seller can prepare a draft before a publication decision. The type schema includes the current approval separately from the original draft policy. For validation against a selected approval, supply its `policy_version` along with the canonical schema version. The server rejects stale or retired revisions and checks the product field restrictions. Draft-only validation does not establish eligibility to publish. The publication endpoint still checks identity, category rights, permitted listing mode, exact evidence, region, review and current policy.

The units endpoint retains the original list of codes and adds dimensions, decimal precision and base factors. Only values with compatible dimensions share a conversion basis. A calendar month has no fixed day length. Pack sizes come from the versioned item. The conversion service rejects results that require rounding.

## Condition inspections

A Vendor policy can explicitly require INSPECTION for any product. Non-new goods in an ELEVATED or RESTRICTED tier also need a selected inspection certificate. Select a restricted document already attached in `certification_refs` using `inspection_certificate_id`. Submit and publish check the workspace, purpose, classification and scan status. The selected ID contributes to the product revision digest. An Artisan service cannot request this product permission.

An assigned reviewer can request a private document by version, purpose and zero-based position through `POST /api/v1/admin/vendor-artisan/listings/{id}/document`. INSPECTION uses position zero. The server verifies the open assignment before and after the signed Provider request. Provider matches the active product revision, moderation scope and document owner, then records the case, reviewer, media, revision, digest and deadline. It never writes the returned URL to a case or command log. Revocation stops new requests. A previously signed URL may remain usable until its Media deadline.

`TestConditionInspectionEvidence`, `TestAssignedModerationEvidence` and `TestProviderGovernanceQueuesAndReceipts` cover these decisions.

## Variant characteristics

Read `variant_fields` on the selected product type before collecting SKU options. When supplying `characteristics`, send the same keys for each SKU and a distinct combination of values. The effective leaf determines which physical properties apply, their types and permitted values. Dimensions use positive millimetres. Equivalent decimal spellings and case-only label variations cannot distinguish options. Price and inventory remain separate from these labels.

The first accepted definition binds those properties to that SKU, including after removal and reintroduction. Use a new SKU for changed characteristics. Existing untyped SKUs retain empty characteristics. A variant cannot override a product's evidence, condition, grade, sale unit or safety classification. Services advertise no SKU fields.

## Policy changes and listing review

A successful Provider write records `artisan.taxonomy.applied.v1`. Only after checking the matching signed receipt does Admin record `admin.taxonomy.decision.v1`. The two records share the policy ID, type, schema version, revision, effective time, retirement flag and digest. An applied policy can still be scheduled. The activation worker emits `artisan.taxonomy.effective.v1` when due.

Directory results use the latest effective policy and the reviewed version on each read. This keeps future or retired changes from reappearing through a search alias. Each activation sweep also checks up to 50 affected products and 50 affected services, skipping locked rows. It pauses a published or pending version when the review covers an older policy, records both policy IDs and emits the corresponding product change or service withdrawal. This scan runs even without new activations to catch concurrent review submissions. Save a new version and submit it for review under the current policy when permitted. Existing transaction snapshots stay unchanged.

## Searching by type

Select a canonical leaf and read its `filter_fields`. For products send `category_type_id`, and for services send `service_type_id`. Include one URL-encoded `attribute_filter` JSON object with one to eight distinct fields, up to 2,048 bytes before encoding. A cement search can include `{"unit_of_sale":"BAG"}`. A service search can require `{"recurring_available":true}`. Keep numbers and booleans in their native JSON types.

Every selected property must match the listing. For an enum set the listing must contain all requested values. The same filters apply to the result count, facets and ranked pages. Missing attributes do not match. Unknown keys, duplicate keys, private document references, access instructions and batch references are rejected. Only the listed text properties are searchable. A matching attribute does not bypass the policy revision, eligibility or publication checks.

## Trade licences and repeat appointments

Only an approved policy for the selected trade, exact schema revision and offered regions can authorize publication. A certification requirement needs private qualification files. A safety requirement needs safety files. Restricted work requires both. Individual and employee credentials remain subject to the live Verification checks for the exact category. Employee shift eligibility must cover the shift end and the assignment. Required employer and worker insurance is checked independently. The approved risk and region settings determine the applicable evidence. The draft seed conveys no permission to operate a regulated trade.

Select `RECURRING` on the approved policy for any repeat series. A fixed-price `BOOKING` that also offers repeat appointments needs both modes. The offering must opt in with `recurring_available` set to true. A one-time booking does not confer repeat permission. Each slot creation checks the current reviewed policy and the worker calendar. A policy change does not rewrite an accepted contract, a completed visit or the associated invoice.

The test `TestTradePublicationAndRecurrence` applies a synthetic restricted policy to every canonical service type. It tests region and type mismatches, stale schemas, missing proof and absent permission for recurrence. These fixtures do not set trade-specific licence rules in staging.
