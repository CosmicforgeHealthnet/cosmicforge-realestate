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
