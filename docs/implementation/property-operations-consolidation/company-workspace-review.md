# POJ-26 company workspace review

The Admin service can record a review requested by a company's primary representative. The "SUPPORTED" and "DECLINED" decisions describe the submitted request. Both carry `review_only: true` and record evidence for the original company. The Business lifecycle remains the authority for company state.

## Submit a request

Use [Admin internal operations](../../../contracts/internal/openapi/admin-service-domain.yaml). The request and subsequent readback require `business-operations-service` credentials for the `admin-service` audience. The signed delegation must contain the Business actor domain, original representative account and exact organisation. Admin checks both IDs against the evidence. The source must authenticate the current representative and verify the active membership, business workspace, legal party and KYB before sending.

Send `POST /internal/v1/cases` with an idempotency key and the following fields.

| Field | Required value |
| --- | --- |
| `kind` | `COMPANY_WORKSPACE` |
| `title` | `Company workspace review` |
| `source_reference` | `company-workspace:<review UUIDv7>` |
| `attributes` | The nine string fields below and `digest` |

Omit the summary, account target, subject service, amount and currency. Use each of the following fields exactly once.

1. `organisation_id` identifies the existing Business organisation.
2. `workspace_id` identifies its canonical company workspace.
3. `party_id` identifies that workspace's corporate legal party.
4. `representative_account_id` identifies the Business account requesting the review.
5. `membership_id` identifies its current membership in this organisation.
6. `kyb_case_id` references the company's current Verification case.
7. `evidence_id` references the separate source record supporting this specific request.
8. `source_version` is the organisation version as a positive decimal int64 string with no leading zeros.
9. `reason_code` is `PROTECTIVE_REVIEW_REQUEST`.

The first seven fields and the review ID use distinct lowercase UUIDv7 values. Compute `digest` as lowercase hexadecimal SHA-256 over `company-workspace-v1`, the full source reference and each field value above, in order, as UTF-8 lines separated by one LF with no trailing LF. It binds the evidence to a specific review. Document and representative authority come from the originating service’s active evidence checks.

## Decide and read back

The assigned reviewer claims the case and reads the private case detail using the [Admin case API](../../../contracts/public/openapi/admin.yaml). Proposal and decision require the exact current `version` and `evidence_digest` copied from `data.case.attributes.digest`. A different supervisor supplies a fresh `X-MFA-Code` and decides the proposal. The queue and staff command receipts omit evidence and rationales. The decided case and its original binding are immutable.

For a retry or uncertain result, send `GET /internal/v1/cases/by-source?kind=COMPANY_WORKSPACE&reference=company-workspace%3A<review UUIDv7>` with the original signed delegation and exactly those two query parameters. Reusing the reference with different evidence fails. The source can compare the returned case ID, origin, organisation, attributes, version, proposal, outcome, two distinct staff IDs and decision time without private notes. Service authentication covers the caller and delegation. The source verifies readback through its authenticated Admin client.

## Voluntary suspension with a cited review

This optional path uses the retained Business identity and the existing primary representative. The candidate API example points `PROPERTY_OPERATIONS_BUSINESS_ADMIN_SERVICE_URL` at the private Admin API. Omitting that URL disables review intake and citation. The candidate runtime switch remains off by default.

1. Use `GET /api/v1/business/organisation` to obtain the current `version`. Choose a new review UUIDv7. Under the existing Business approvals workflow, request an independent `ORGANISATION_STATE_CHANGE` approval at company scope. The operation must contain `state` set to `SUSPENDED`, the current organisation `version`, a `reason` and a `company_review` object containing only `review_id`. Business resolves the representative's active workspace and legal party during approval preview, approval creation, review and suspension. Their IDs are part of the approval digest. Clients that supply both `workspace_id` and `party_id` must match that exact mapping. Approval requires an independent Business decision. Retain the approved request ID as the evidence ID.
2. Send that same operation with `approval_id` to `POST /api/v1/business/organisation/lifecycle/reviews`. The current representative needs a fresh Business MFA session and `organisation:read`. The source checks the active company, membership, canonical account and legal party mapping, local KYB and authoritative Verification case. It verifies the approved request without consuming it. The Admin intake key is the full `company-workspace:<review UUIDv7>` reference. Retry the identical operation after an outage or to retrieve the latest decision. A fresh signed lookup confirms the result before the source returns its limited receipt.
3. To cite a `DECIDED`, `SUPPORTED` review, copy the returned `company_review` object into that same operation. It adds `case_id`, `case_version` and `evidence_digest`. Submit with the approved request ID and a fresh idempotency key to the existing `POST /api/v1/business/organisation/lifecycle`. The source rechecks the exact case, two distinct Admin decision makers, evidence and delegated identity. The locked source transaction rechecks the approval and company mapping, consumes the approval once and records `VOLUNTARY_SUSPENSION_REVIEW_CITED` in append-only Business audit alongside the state change. The historical restriction category is preserved. The audit identifies the action as voluntary and the review as advisory.

An open or declined case cannot be cited as support. Neither the review nor any of its outcomes grants Admin enforcement privileges. The original uncited representative suspension path remains available under its existing checks. See the [candidate intake, receipt and cited command schemas](../../../contracts/schemas/property-operations-company-review.schema.json).

## Scope of verification

`TestAdminCompanyWorkspaceIsReviewOnly` uses a local signed Business fixture. It covers actor and organisation isolation, altered evidence, private access, stale decisions, replay, supervisor checks and rejection of generic restrictions and appeals. The Admin integration package passed nine top-level cases and one nested case on disposable PostgreSQL. Raw log SHA-256 `94aa2feabcf96ab9bb72ca3bbc5792111e16181ae5d53816f65673a713370c9f`. Enforcement and appeals of an actual hold remain outside this voluntary workflow.

`TestBusinessVoluntaryCompanyReview` and `TestBusinessUncitedSelfSuspension` passed on a disposable PostgreSQL 18 instance with Business and canonical migrations. `TestBusinessDurableMultiLevelApprovalsAndPolicyVersion` also passed. The fixture used the actual Business signer with an isolated Admin HTTP double and a local Verification double. It checked the independent request, matching preview and stored approval digests for a server-resolved workspace and party, rejection of partial IDs, source and case drift, stale and altered proof, decision separation, committed replay and one audit citation. `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman` verified the one candidate addition alongside all 1,114 original method and path pairs. Raw log SHA-256 `0e66b8c1d078a55c6e00deaf14cfb57ab57f846052198d6035f75696611f6d14`.

The Admin migration executable rehearsed version 15 in a separate disposable database. It rolled back to version 14 while empty, preserved the exact prior case through a populated upgrade, then refused downgrade with a company review present. Both cases remained readable at version 15. Raw log SHA-256 `3a8f718e3d51a379cd242e505c51fffd1f8445ebd029d4b97cfcc27409d6a124`.

The consolidated `TestPOJ26CompanyWorkspaceReviewRealProcess` then passed through the real Gateway, Business, Verification and Admin processes in 47.75 seconds. It used the existing Admin reviewers for an optional cited case and used the company’s existing approval policy for voluntary suspension. A stale case and the wrong representative or company were denied. Repeating the accepted suspension reused the same result. The linked personal workspace and unrelated company kept access. Raw log SHA-256 `8adead1817cf2df435d37a6cc8f2a934f5127de8bf23fbd59b09ccb48f0077d7`.
