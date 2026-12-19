# Project supply handover

This extends [project authority](project-supply-authority.md) and [material orders and trade packages](project-supply.md). The existing property, budget, principal contractor, independent inspector, approved schedule and acceptance chain remain authoritative. There is no new land registry, construction permit, design certification, title transfer or project master.

Apply Provider migration 87, Professional Services 6, Owner 36 and Business 54 after their preceding migrations. Keep the signed service URLs and authorization setup from the earlier project workflows. Each service uses its own database. The source and Professional Services must still be able to read current authority, the approved schedule and live credentials during handover. Use a fresh Idempotency-Key for each new action. Retry an ambiguous command with its original key and unchanged body.

## Cleaning and preventive care

Apply Owner migration 37 and Business migration 55 before starting the updated APIs and workers. With the existing source API prefix, `POST /project-authorizations/{id}/handover/aftercare` links the accepted report to new local work. Submit `acceptance_id` from the saved receipt, its handover `digest`, `cleaning_id` and `schedule_id` with step-up and an idempotency key. Each record must have been created after acceptance for that same property. The link is retained once per project, cleaning record and schedule. It creates no payment, appointment or renewed project authority.

* Owner uses a non-cancelled, undisputed `CLEANING` maintenance request and an active preventive schedule. The primary owner still needs the verified ownership record used for the project, plus maintenance and asset access.
* Business uses a `DEEP_CLEAN` housekeeping task and an active preventive maintenance plan. Company finance read access and property write access for projects, maintenance and housekeeping are required. The cleaner submits evidence for a separate room inspector to review. A plan with no interval defaults to 30 days. Explicit intervals are integers from 1 to 3650.

`GET` at the same path requires current read access. It returns live cleaning and schedule states, interval, next due date and the latest generated occurrence if any. Planned cleaning is distinct from inspected completion. An active plan can have no generated work yet. Pausing a plan retains prior evidence. Owner reads system-generated maintenance requests. Business joins the worker's immutable `preventive_occurrences` rows to work orders, so a client-provided reference cannot establish a recurring job. Each due date is unique within a plan. The new Business ledger begins with the upgraded worker and does not infer older entries from editable attributes.

## Physical evidence

The Professional service retrieves `GET /internal/v1/vendor-artisan/project-supply/contracts/{id}/completion?digest=...` with the approved schedule digest. Provider asks Professional Services to check the schedule with the source. It evaluates every line in approved order and reports a stable digest over the resulting evidence. A caller cannot provide its own price, quantity, evidence or authority in this read.

* For a material line, awarded quantities must fill the approved line, including split orders. Each contributing order must be dispatched and fully received. The site must account for the entire quantity and record actual consumption. Consumption, waste, loss and returns appear separately. A digest covers the supporting order, offer and site entries. A residual hold, undelivered award, missing receipt or unexplained balance prevents completion.
* For a trade, the assigned Artisan or crew must complete the booked visit and submit the report through the visit workflow. The named independent inspector accepts the report. Provider checks the inspector's recorded action and exact matching report digest. The result exposes the booking reference and digest. Worker names and raw photos stay within their scoped evidence workflows.

A completed line contributes the agreed material or trade price. The total is in minor units. No payment, tax, platform revenue or principal contract settlement is inferred from this report.

## Contractor and inspection

Use `/api/v1/professional-services/project-contracts/{id}/handover`. Only the verified contractor and separate inspector named in the current grant can read this view. The service rechecks the approved source schedule, live professional credentials and matching Provider evidence before acting.

1. GET returns the current contract `version`, `outcome` and the latest handover decision when present. Review the project supply records and the evidence referenced by each line.
2. The contractor sends POST with the current `version`, the `outcome.digest` as `digest` and a `reason` summarizing completion. Professional Services assigns a handover identifier and binds the report to the immutable approved schedule.
3. The inspector sends POST to `/review` below this endpoint. Use the proposed handover's `version` and `digest`, a `decision` of APPROVED or RETURNED and the `reason` containing the independent finding. The contractor cannot sign this decision. A returned report permits a new proposal and inspection. Old proposal digests cannot authorize a revised report.
4. Approval enables the matching property source to read the report through the signed `/internal/v1/professionals/project-contracts/{id}/handover` endpoint. It rechecks current authority and outcomes. Professional Services preserves each version, actor and decision and emits `professional.project_handover.changed.v1` without report content.

## Trade photography

The assigned inspector can POST to `/api/v1/professional-services/project-supply/evidence` while the trade visit is submitted or completed. The contractor cannot read photographs through this endpoint. For a completed package with independent handover approval pending source acceptance, the authorized primary Owner or Business property reviewer can POST to `/api/v1/owner/project-authorizations/{id}/handover/evidence` or `/api/v1/business/project-authorizations/{id}/handover/evidence`. Business requires both finance and property project read access.

Use the trade line's `request_id`, `booking_id` and `evidence_digest` from the outcome. Send the latter as `report_digest`. Choose `phase` of BEFORE or AFTER and a zero-based `index` from 0 to 7. The inspector can also obtain the booking ID and report digest from the trade request's visit before accepting it. Only the latest submitted work and its associated start qualify, excluding earlier rework photographs.

The API returns `url` and `expires_at` with private, no-store caching. New links require fresh grant, credential and schedule checks, the source must match the inspected trade, and the link must expire within grant validity. No raw media IDs are accepted and no link is stored in a replay record. Prior signed URLs remain subject to Media's expiry and revocation policy. Closing the grant prevents issuance of new links.

## Property acceptance

Use `/api/v1/owner/project-authorizations/{id}/handover` or `/api/v1/business/project-authorizations/{id}/handover` with the original grant ID. GET returns the independent report in `handover`. A stale grant, wrong inspector, changed schedule, incorrect amount, missing line or mismatch in evidence blocks acceptance.

POST the reviewed handover's `version` and `digest`. The primary Owner needs recent authentication and current ownership and consent. Business also requires `reason`, company finance approval, property project write access, current budget and authority, and a separate `approval_id`. The independent COMMERCIAL_EXPENSE_APPROVAL must use the exact NGN supply total and an operation with `project_authorization_id`, `digest`, `budget_id`, `budget_line_no` and `decision` set to handover.

A successful command records the final evidence, approver, `acceptance_id` and `accepted_at`. Re-read GET for the stored result. The accepted version is protected against rewriting and the source denies new delegated spending on this grant. The existing budget commitment remains held for financial reconciliation. No funds are released.

## Verification and remaining scope

`TestProjectSupply` and `TestProjectMaterialCompletion` cover partial receipt, expiry, full split-order reconciliation, usage, waste, changed schedule denial and delivery of a separately awarded furniture line. `TestIndependentProjectApproval` exercises return, resubmission, self-certification denial, fresh findings, wrong-source denial and stale credentials. `TestOwnerProjectHandover` and `TestBusinessProjectHandover` cover source acceptance, altered inspector denial, replay, restricted access and retained commitment. These are service-level integration tests with PostgreSQL and HTTP test doubles.

The `beginSupplyProject` and `exerciseProjectTrade` scenario in `tests/e2e/project_handover_test.go` extends `TestVendorArtisanPublicRouteCompatibility`. It reuses the verified Business property with a separate capital budget, an architect, a principal contractor and an independent inspector. The architect submits an appointment report and Business approves the exact design reference before authorizing procurement. The scenario covers signed grant and schedule approval, a private materials bid, award, dispatch, site receipt and consumption, three-way invoice matching, a site visit, signed photograph reads, independent inspection and Business acceptance. The visit fixture advances the accepted slot clock to exercise arrival. All approvals, photographs and decisions go through service APIs. It checks that an inspector cannot accept the contractor's role, a principal cannot certify their own work, and dispatched goods alone cannot support handover. An isolated race-enabled multi-process run reached Business acceptance with a signed gross total of 13,500,000 NGN minor units across a trade visit, cement and furniture. Both goods orders were separately received, consumed and matched to supplier invoices. The run rejected a foreign design reference, contractor self-certification, a premature invoice match and mismatched evidence. An independent inspector then recorded completed deep cleaning with evidence. A monthly maintenance plan produced one worker-generated occurrence before the plan was paused. The complete isolated compatibility scenario passed in 687.20 seconds, including the later Business invoice funding and protected allocation. This result applies to that local race-enabled snapshot.

The process starts from a verified Business property. Land acquisition, recurring contractor appointments, warranty work, budget release and milestone settlement require their own authority and are outside the handover command. The Provider integration test separately covers a three-seller split.

## General construction defects

After accepting handover, the property authority can submit a general construction defect at POST `/project-authorizations/{id}/handover/defects`. Send an idempotency key and the UUIDv7 `reference`, `acceptance_id`, `handover_digest` and an `issue` description of 3?1500 bytes. The Owner route requires current ownership and step-up. Business requires the current company, project write permission, valid approvals and recent MFA. GET on the same path lists up to 100 current reports. Pass the last reference in `before` to continue.

The source signs the request and Professional independently checks the accepted handover using `/project-authorizations/{id}/defect-authority`. This read exposes only the binding references and digests. Both the Professional principal and the independent inspector need current credentials. An expired or revoked approval, a changed inspector or a mismatched receipt blocks the operation. The historical acceptance stays available locally. Neither reporting nor repair can reopen a supply authorization, move assets or approve extra spend.

The two assigned professionals read GET `/project-contracts/{id}/defects`. The contractor records a remedy at POST `/project-contracts/{id}/defects/repair` with the exact reference, version, digest and detail. The inspector alone may POST `/project-contracts/{id}/defects/review` with those fields and a decision of RETURNED or RESOLVED. Returned work needs another repair and independent review. Previous reports remain immutable. The event carries identifiers, version and state and excludes the private report, work details and findings. Product warranty and trade workmanship disputes retain their existing separate routes.

Professional 9, Owner and Business handover integration suites passed under race instrumentation with isolated database fixtures and signed HTTP doubles. The checks include stale approval refusal, wrong caller, wrong acceptance, contractor self-review refusal, return and reinspection, duplicate commands and unchanged closure of supply authority.
