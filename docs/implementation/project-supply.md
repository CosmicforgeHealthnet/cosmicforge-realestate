# Project material orders and trade packages

## Boundaries and rollout

Apply Owner 31 and Business 48, Professional Services 5 and Provider 62 after their preceding migrations. Keep the four databases separate. Apply the Provider catalogue and approve the relevant listing policies. Configure Professional Services with the source URLs and `VENDOR_ARTISAN_SERVICE_URL` (legacy fallback `ARTISAN_SERVICE_URL`). Configure Provider and both sources with `PROFESSIONAL_SERVICES_SERVICE_URL`. Keep audience `artisan-service` on signed Provider requests. No money changes hands through these endpoints.

Use the [source authorization procedure](project-supply-authority.md). An approved property grant binds a project, property, contractor, inspector, contract, budget, scope and expiration. All changes need an idempotency key. A timeout is an unknown outcome. Retry the identical body and key. Never generate a new order to resolve an ambiguous response.

## Contract and inspection

1. A verified principal contractor accepts the grant with `POST /api/v1/professional-services/project-contracts` using the source domain, grant ID and approved digest. The inspector must have a separate verified profile.
2. Submit `/{contract_id}/boq` under that path with the current version and 1–100 lines. Each has a unique ID, canonical product or service type, MATERIAL or TRADE kind, specification, decimal quantity string, unit and NGN ceiling in minor units. All ceilings combined must fit within the grant.
3. The inspector reads the contract list and posts APPROVED or RETURNED to `/{contract_id}/review` with version, digest and reason. A revision requires fresh review. The source must then approve the same schedule. Provider reads the current schedule through the signed Professional Services API, which checks current credentials and source approval. No digest supplied by the contractor grants authority alone.

## Stock and field work

Use `/api/v1/professional-services/project-supply` for the contractor and inspector and `/api/v1/vendor-artisan` for the invited businesses.

- POST to `/requests` for materials, naming the contract, approved digest, line, listing IDs and deadline. Only the invited Vendor sees its invitation under `/vendor/project-supply`. An offer binds product revision, variant, lot, quantity, total amount, terms and expiry. A contractor may split the line across Vendors. Each `/{request_id}/awards` command supplies the current request version, offer ID and exact amount. Each award reserves physical stock and part of the ceiling in one transaction.
- Dispatch under `/vendor/project-supply/{request_id}/dispatch` with order ID and order version. Undispatched holds expire at the request deadline. The stock worker releases that allocation exactly once. Dispatched quantity remains in the physical stock reconciliation. A site return does not automatically replenish a Vendor warehouse.
- Record partial receipts under `/{request_id}/receipts` and CONSUME, WASTE, LOSS or RETURN under `/{request_id}/usage`. Supply order ID, order version, action, positive quantity in the approved unit, a unique UUIDv7 reference and reason. Receipts cannot exceed dispatch. Usage cannot exceed receipts. GET `/{request_id}` returns the ledger.
- For a trade, POST to `/work-packages` with one service listing and site region, property type and access details. The provider assesses and quotes through the existing Artisan job workflow. Scope, labour quantity, unit, spending limit, deadline, crew availability and eligibility are enforced. The contractor accepts an exact quote digest. The contractor controls access via `/{booking_id}/visit/authorize` and `revoke`. Only the inspector can `accept` a report or request `rework`. The Artisan cannot certify the project.

## Evidence and recovery

`TestOwnerProjectAuthority`, `TestBusinessProjectAuthority`, `TestIndependentProjectApproval`, `TestProjectSupply` and `TestCompanyFieldTeams` exercise separate services with disposable PostgreSQL and HTTP doubles. The Professional Services test retries a failed signed request. The Provider tests cover 600 and 400 bags, partial receipts, consumption, waste, expiry, substituted terms, a 20-person trade and role separation. A full multi-process handover, source reconciliation of final spend, tendering and project equipment rentals remain open. On rollback retain all records. The migration refuses to discard project requests. Reconcile open awards and source commitments before restoring any older database backup.
