# Asset maintenance and workmanship

VA30 and J32 cover work assigned to the Artisan on a source property and workmanship obligations on Marketplace bookings. This staging change preserves Owner and Business asset ownership. It requires Provider migration 81, Individual Owner migration 35, Business Operations migration 53 and signed internal service clients. Apply the source migrations and handlers first. During rollback retain all three tables of service records and Provider revisit evidence. Down migrations reject deletion of populated tables.

## Source assets

Use the assigned Provider work request ID from `/owner-work-requests` or `/work-requests` at `GET /artisan/assets/{id}/service-history`. That ID is the assignment reference. A guessed asset ID or a quote with no assignment does not authorize access. Provider checks the locally assigned account, then calls the source with the delegated Owner provider or Business organisation and counterparty. The source checks the actual job, property and current provider. Business also verifies the physical asset belongs to that property through its containment tree. The response includes the source asset ID, job ID, request ID, job version, model, serial, installation and warranty facts where recorded, and up to 25 recent technical reports.

After Owner accepts the completion or Business verifies the work order, use `POST /artisan/jobs/{id}/asset-record` with that work request ID. Include `asset_id`, source job `version`, `fault`, `service` and `checklist`. A replaced `part` needs a `part_serial` or `batch`. Optional `recommendation`, `estimated_minor` and `next_due` support preventive service. The estimate uses the returned currency. A recommendation creates no invoice or new authorization.

The source retains one report per job with the original completion evidence. Exact retries read it back, while a changed report conflicts. The reporting Artisan sees a repeated fault flag when another report recorded the same case-insensitive fault description. Provider stores a reference, report digest and due time only after checking the matching receipt. Its sweep emits a redacted `artisan.asset.serviced.v1` event once when due. Source preventive schedules remain authoritative. The source can inspect the report at `GET /maintenance/{request_id}/asset-service` on Owner or `GET /provider-assignments/{id}/asset-service` on Business with property maintenance access.

## Warranties

Owner's existing maintenance claim creates linked work for the original provider. The service history exposes that claim's state. Business exposes the original Artisan warranty reference, plus independently recorded workmanship coverage and claim action matched to the same asset, work order, property and counterparty. Neither source grants coverage from the technician's report.

`GET /artisan/warranties` lists the signed-in workspace owner's Marketplace workmanship warranties and their claim histories. Legacy Business references remain available at `GET /warranties`. For a timely workmanship claim a provider can diagnose, record a completed revisit at `POST /artisan/claims/{id}/revisit`, reject with a reason or propose rework, repair, replacement or revisit. Supply current version, `occurred_at`, `detail` and an owned ready `media_id` for the revisit. Buyer acceptance or appeal remains a separate signed Marketplace action. Expiry prevents new claims, preserving claims submitted in time.

## Verification and limits

- Provider `TestAssignedAssetHistoryAndMaintenance` covers cross-account access, both source clients, mismatched digest, duplicate receipt and one due event per service.
- Provider `TestTimelyWorkmanshipClaim` covers expiry, duplicate rejection, diagnosis, rejection, appeal, revisit, rework and buyer acceptance.
- Owner `TestMaintenancePlatformQuotesManagerLimitsCompletionAndWarranty` covers delegated approval, completion, wrong provider denial, serial history, replay, conflict and claim readback.
- Business `TestPartnerArtisanAssetHistory` covers the canonical asset, assignment counterparty, verified work, part history and signed warranty readback.

These are service integration tests with signed counterpart doubles. A real-process J32 run remains outstanding. The initial workflow records one replaced part or batch per accepted job. Separate installed-part coverage, approved coverage extensions and transfers, claim SLA escalation and insurer decisions require their own authorities. No new coverage, trade approval, insurance result or payment follows from recording work.
