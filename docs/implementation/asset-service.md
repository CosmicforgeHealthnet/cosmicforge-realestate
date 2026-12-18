# Asset maintenance and workmanship

VA30 and J32 cover work assigned to the Artisan on a source property and workmanship obligations on Marketplace bookings. This staging change preserves Owner and Business asset ownership. It requires Provider migrations 81 and 88, Individual Owner migration 35, Business Operations migration 53 and signed internal service clients. Apply the source migrations and handlers first. During rollback retain all three tables of service records and Provider revisit evidence. Down migrations reject deletion of populated tables.

## Source assets

Use the assigned Provider work request ID from `/owner-work-requests` or `/work-requests` at `GET /artisan/assets/{id}/service-history`. That ID is the assignment reference. A guessed asset ID or a quote with no assignment does not authorize access. Provider checks the locally assigned account, then calls the source with the delegated Owner provider or Business organisation and counterparty. The source checks the actual job, property and current provider. Business also verifies the physical asset belongs to that property through its containment tree. The response includes the source asset ID, job ID, request ID, job version, model, serial, installation and warranty facts where recorded, and up to 25 recent technical reports.

After Owner accepts the completion or Business verifies the work order, use `POST /artisan/jobs/{id}/asset-record` with that work request ID. Include `asset_id`, source job `version`, `fault`, `service` and `checklist`. A replaced `part` needs a `part_serial` or `batch`. Optional `recommendation`, `estimated_minor` and `next_due` support preventive service. The estimate uses the returned currency. A recommendation creates no invoice or new authorization.

The source retains one report per job with the original completion evidence. Exact retries read it back, while a changed report conflicts. The reporting Artisan sees a repeated fault flag when another report recorded the same case-insensitive fault description. Provider stores a reference, report digest and due time only after checking the matching receipt. Its sweep emits a redacted `artisan.asset.serviced.v1` event once when due. Source preventive schedules remain authoritative. The source can inspect the report at `GET /maintenance/{request_id}/asset-service` on Owner or `GET /provider-assignments/{id}/asset-service` on Business with property maintenance access.

## Warranties

Owner's existing maintenance claim creates linked work for the original provider. The service history exposes that claim's state. Business exposes the original Artisan warranty reference, plus independently recorded workmanship coverage and claim action matched to the same asset, work order, property and counterparty. Neither source grants coverage from the technician's report.

`GET /artisan/warranties` lists the signed-in workspace owner's Marketplace workmanship warranties and their claim histories. Legacy Business references remain available at `GET /warranties`. For a timely workmanship claim a provider can diagnose, record a completed revisit at `POST /artisan/claims/{id}/revisit`, reject with a reason or propose rework, repair, replacement or revisit. Supply current version, `occurred_at`, `detail` and an owned ready `media_id` for the revisit. Buyer acceptance or appeal remains a separate signed Marketplace action. Expiry prevents new claims, preserving claims submitted in time.

## Supplemental service coverage

An active Artisan workspace owner can offer coverage at `POST /artisan/jobs/{id}/service-warranties` with the Marketplace booking ID. The signed acceptance history must match the booking buyer and completion report. Supply `scope` as `PART` with the installed part name and its serial or batch, or `WORKMANSHIP` for additional labour coverage. Include `terms`, `exclusions`, `days`, `response_hours` and an explicit `transferable` flag if transfer is permitted. The service derives the issuer and starts the term at acceptance of the job. A repeated serial for the same booking cannot create another obligation.

The workspace reads these records at `GET /artisan/service-warranties`. A later `ends_at` can be offered at `POST /artisan/service-warranties/{id}/extend` with the current version. The original agreement stays effective during review.

The signed Marketplace customer reads `GET /service-warranties` and posts an `action` with the displayed warranty `version` to `/service-warranties/{id}/actions`.

- `approve` or `decline` decides the initial grant or later extension. Only a beneficiary decision activates the issuer offer. The original job warranty remains independent.
- `transfer` with `recipient_id` invites another Marketplace account when permitted. Only the named account may approve or decline. The beneficiary can `cancel_transfer`. Open claims block transfer and a new claim cancels an outstanding invitation. Previous claims and media stay private to their author and issuer.
- `submit` requires `detail` and a private, clean `media_id` owned by the customer. Marketplace checks Media before forwarding. The issuer uses the same diagnosis, revisit, rejection and resolution routes as the original workmanship claim. The customer uses `appeal` or `accept_claim` with `claim_id`, `claim_version` and `detail`.

The response deadline starts again on appeal. The sweep records an overdue submission or appeal once per claim version. `artisan.service_warranty.changed.v1` prompts a private warranty notice. The workspace sees recurrence and escalation counts at `GET /quality/metrics`. Elapsed coverage prevents new claims, leaving current claims visible and actionable. Closure waits for unexpired obligations and unresolved claims. The Marketplace beneficiary can still read historical coverage after Provider closure. The service assigns no implied response deadline to legacy agreements.

## Verification and limits

- Provider `TestAssignedAssetHistoryAndMaintenance` covers cross-account access, both source clients, mismatched digest, duplicate receipt and one due event per service.
- Provider `TestTimelyWorkmanshipClaim` covers expiry, duplicate rejection, diagnosis, rejection, appeal, revisit, rework and buyer acceptance.
- Provider `TestInstalledPartCoverage` covers the accepted job requirement, serial duplicates, delayed activation, extension approval, transfer permissions, private history, revisits, appeal, recurrence, overdue notices, closure blockers and timely claims after expiry.
- Marketplace `TestServiceWarrantyEvidenceAndResponse` covers signed forwarding, media ownership, mismatched receipts and idempotent replay.
- Owner `TestMaintenancePlatformQuotesManagerLimitsCompletionAndWarranty` covers delegated approval, completion, wrong provider denial, serial history, replay, conflict and claim readback.
- Business `TestPartnerArtisanAssetHistory` covers the canonical asset, assignment counterparty, verified work, part history and signed warranty readback.

These are service integration tests with signed counterpart doubles. Process assertions are also registered in `TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess` for Owner, `TestPMJ10BusinessMaintenanceArtisanRealProcess` for Business and `TestVendorArtisanPublicRouteCompatibility` for Marketplace. They require the updated Provider and source binaries plus a real Media test service. Their current run status must be checked on the final revision. Expiry is exercised at service level by advancing the contractual deadline in a disposable database. Gateway tests never change stored deadlines or wait out a warranty period.

The evidence readback exposes an evidence identifier. It does not create cross-account Media access grants. Only independently authorized Media readers may open a file. The local assertions rely on the repository's existing test clients and sandbox credentials.

 Source asset reports record one replaced part or batch per accepted source job. Supplemental coverage is available on accepted Marketplace jobs only. Owner and Business remain responsible for their own claims and records. Vendor product warranty and Professional defect routes remain separate. No trade approval, insurer decision or payment follows from recording work.
