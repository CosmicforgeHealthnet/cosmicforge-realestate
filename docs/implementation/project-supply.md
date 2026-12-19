# Project material orders and trade packages

## Boundaries and rollout

Apply Owner 31 and Business 48, Professional Services 5 and Provider 62 after their preceding migrations. Keep the four databases separate. Apply the Provider catalogue and approve the relevant listing policies. Configure Professional Services with the source URLs and `VENDOR_ARTISAN_SERVICE_URL` (legacy fallback `ARTISAN_SERVICE_URL`). Configure Provider and both sources with `PROFESSIONAL_SERVICES_SERVICE_URL`. Keep audience `artisan-service` on signed Provider requests. No money changes hands through these endpoints.

Use the [source authorization procedure](project-supply-authority.md). An approved property grant binds a project, property, contractor, inspector, contract, budget, scope and expiration. All changes need an idempotency key. A timeout is an unknown outcome. Retry the identical body and key. Never generate a new order to resolve an ambiguous response.

## Contract and inspection

1. A verified principal contractor accepts the grant with `POST /api/v1/professional-services/project-contracts` using the source domain, grant ID and approved digest. The inspector must have a separate verified profile.
2. Submit `/{contract_id}/boq` under that path with the current version and 1–100 lines. Each has a unique ID, canonical product or service type, MATERIAL or TRADE kind, specification, decimal quantity string, unit and NGN ceiling in minor units. All ceilings combined must fit within the grant.
3. The inspector reads the contract list and posts APPROVED or RETURNED to `/{contract_id}/review` with version, digest and reason. A revision requires fresh review. The source must then approve the same schedule. Provider reads the current schedule through the signed Professional Services API, which checks current credentials and source approval. No digest supplied by the contractor grants authority alone.

## Substitutions before the first invitation

Apply Provider 139, Owner 39 and Business 57 with their preceding migrations. The contractor can propose a replacement material or trade specification on an approved schedule before any material invitation or trade request. The source property, grant, budget, line IDs and order, units, quantities, ceilings and invoice rules must be identical. A retained line can change specification or type. At least one such change is required.

1. Post the current contract version and complete revised lines to `/{contract_id}/boq`. Include `variation.previous_digest` for the last approved schedule and `variation.reason` for the change. The signed Provider seal verifies the contractor and both prior authorities. The same contract lock serializes the seal with the first request. If an invitation already exists, use the existing supply and reconciliation process. A submitted quote, award or accepted line cannot be rewritten.
2. Retry an ambiguous seal with the exact proposal and original request key. The remote key is stable across retries. A successful seal stops older schedules from creating invitations even when a caller already fetched the old approval. A lost response or returned revision leaves the old schedule blocked. Resubmit a corrected revision against the same approved baseline and obtain another independent review.
3. The inspector must review the new version and digest. A contractor cannot approve the variation. The source reviews that schedule at `/project-authorizations/{id}/schedule?digest={new_digest}` and posts the new version and digest to `/project-authorizations/{id}/schedule`. Business needs a fresh matching commercial approval. The previous schedule and its authorization remain in the source history. The original spending commitment is retained once.
4. Approval replaces the active digest. Professional Services rechecks the exact signed source response before Provider accepts a new request. An old digest, changed quantity or previous inspection is insufficient.

Tests cover these boundaries separately. `TestIndependentProjectVariation` exercises a failed and an inconsistent signed seal, fresh inspector review, correction after return and source approval. `TestProjectVariation` checks actor isolation, seal replay and invitation conflicts. `TestOwnerProjectAuthority` and `TestBusinessProjectAuthority` check immutable approval history, unchanged quantities and digest replacement.

## Stock and field work

Use `/api/v1/professional-services/project-supply` for the contractor and inspector and `/api/v1/vendor-artisan` for the invited businesses.

- POST to `/requests` for materials, naming the contract, approved digest, line, listing IDs and deadline. Only the invited Vendor sees its invitation under `/vendor/project-supply`. An offer binds product revision, variant, lot, quantity, total amount, terms and expiry. A contractor may split the line across Vendors. Each `/{request_id}/awards` command supplies the current request version, offer ID and exact amount. Each award reserves physical stock and part of the ceiling in one transaction.
- Dispatch under `/vendor/project-supply/{request_id}/dispatch` with order ID and order version. Undispatched holds expire at the request deadline. The stock worker releases that allocation exactly once. Dispatched quantity remains in the physical stock reconciliation. A site return does not automatically replenish a Vendor warehouse.
- Record partial receipts under `/{request_id}/receipts` and CONSUME, WASTE, LOSS or RETURN under `/{request_id}/usage`. Supply order ID, order version, action, positive quantity in the approved unit, a unique UUIDv7 reference and reason. Receipts cannot exceed dispatch. Usage cannot exceed receipts. GET `/{request_id}` returns the ledger.
- For a trade, POST to `/work-packages` with one service listing and site region, property type and access details. The provider assesses and quotes through the existing Artisan job workflow. Scope, labour quantity, unit, spending limit, deadline, crew availability and eligibility are enforced. The contractor accepts an exact quote digest. The contractor controls access via `/{booking_id}/visit/authorize` and `revoke`. Only the inspector can `accept` a report or request `rework`. The Artisan cannot certify the project.

## Matching project invoices

Apply Provider migration 93 after the [handover migrations](project-handover.md). For new material BOQ lines, the professional may set `invoice_required` to true before inspection and source approval. That flag is included in the schedule digest. It cannot be added to an already approved schedule, and trade lines reject it. Omitting it preserves earlier contracts and their digests.

1. After dispatch, the original active seller issues one invoice with `POST /api/v1/vendor-artisan/vendor/project-supply/{request_id}/invoices`. Send the exact `order_id`, order `version`, a unique seller `reference` UUIDv7, decimal `quantity` string and full `amount_minor`. A stale version, different price or quantity, overlapping invoice, reused reference or wrong seller cannot create a payable record. Refresh the order version after each receipt, usage entry, invoice or match.
2. The contractor reads `GET /api/v1/professional-services/project-supply/{request_id}`. The order's `invoice` includes the private invoice ID, digest, quantity and amount. Other bidders cannot see these or the seller reference. POST `/match-invoice` under the same request with `order_id`, current `version`, `invoice_id` and `digest`. The server checks the approved order, supplier terms and all accepted receipt entries under the order lock. Partial receipts do not match. Retries reuse the original key.
3. For an invoice-required material line, every split award must match before the independent handover. The signed outcome carries `invoice_matches` in order-ID order. Each record identifies its PO and supplier invoice, the approved amount and quantity, and digests for the issued invoice and immutable receipt entries. Professional Services and Owner or Business reject duplicate IDs, unbalanced totals and missing evidence. The matched amount is the gross supply price. A subsequent return needs separate commercial reconciliation and no settlement is released.

## Progress reconciliation

Apply Professional Services migration 7 before starting the updated API or worker. Each inspector-approved schedule receives one observation record. The worker claims at most six due schedules per sweep, one lease for 90 seconds, and a four-second deadline for each source and supplier check combined. It skips superseded revisions and approved handovers.

Before contacting Provider, the worker verifies the current signed property grant. Provider independently rereads the signed schedule, including the inspector and contractor credentials and source approval. Only Professional Services can call `GET /internal/v1/vendor-artisan/project-supply/contracts/{id}/progress?digest={digest}`. The response includes the contract, version, approved digest and ordered line statuses with order, complete receipt and matched invoice counts. It excludes vendor names, customers, contacts, prices, individual orders, bids, payment references and evidence URLs.

The contractor and independent inspector can read `supply_status` on their own `GET /api/v1/professional-services/project-contracts` list. A stale observation suppresses the line details after five minutes. A DOCUMENTED state reports evidence completeness. It grants no spending, handover, certification or release authority.

- REVIEW identifies an invalid projection or a discrepancy such as an unfilled quantity past the invitation deadline, consumption without usable material, or inconsistent allocation totals. Check the original approved lines and site ledger before resuming.
- AUTHORITY_CHANGED suppresses previously observed lines after a denied source or provider authority check. Confirm the current grant and signed schedule. An inspector decision alone cannot activate a revised schedule.
- UNAVAILABLE suppresses the prior counters on a transport or service fault. Retry delays start at one minute and rise to a maximum of 60 minutes. A fresh confirmed response restores normal two-minute checks.
- EXPIRED ends polling when the signed grant expires. Existing history is retained.

Observation changes append to `professional_progress_history` and emit `professional.project_progress.changed.v1` in the same transaction. An unchanged poll refreshes the timestamp without another event. Restrict operational review to the current revision via `professional_supply_observations` joined to the current approved contract. Preserve observation history during rollback. The migration refuses to discard recorded observations.

`TestIndependentProjectVariation` exercises a supplier outage, retry suppression, an out-of-scope line, a discrepancy, recovery, deduplicated observations, source revocation and stale status redaction. `TestProjectSupply` and `TestProjectMaterialCompletion` exercise private signed progress and reconciliation using the real stock, receipt, usage and invoice records.

## Evidence and recovery

`TestOwnerProjectAuthority`, `TestBusinessProjectAuthority`, `TestIndependentProjectApproval`, `TestProjectSupply` and `TestCompanyFieldTeams` exercise separate services with disposable PostgreSQL and HTTP doubles. The Professional Services test retries a failed signed request. The Provider tests cover 600 and 400 bags, partial receipts, consumption, waste, expiry, substituted terms, a 20-person trade and role separation. `TestProjectMaterialCompletion` also checks 600 and 400 bag invoice matching, duplicate suppression, private seller reads, stale approval and incomplete receipt rejection. A third supplier provides a display cabinet on the same approved schedule. The test rejects substituted listings and wrong sellers, receives stock through the inventory API, and blocks final handover until cabinet delivery, installation usage and invoice matching are recorded. See [handover](project-handover.md) for multi-process coverage. Source financial settlement, general construction tendering and project equipment rentals remain open. On rollback retain all records. The migration refuses to discard project requests. Reconcile open awards and source commitments before restoring any older database backup.
