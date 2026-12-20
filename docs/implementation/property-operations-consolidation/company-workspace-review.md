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

## Scope of verification

`TestAdminCompanyWorkspaceIsReviewOnly` uses a local signed Business fixture. It covers actor and organisation isolation, altered evidence, private access, stale decisions, replay, supervisor checks and rejection of generic restrictions and appeals. The Admin integration package passed 10 top-level cases and one nested case on disposable PostgreSQL. Raw log SHA-256 `21e3544882cae9dbaaf52e60028e279c5bf319274acf06a34d1037bfa6a3b64e`. Source intake and evidence verification, enforcement and appeals of an actual hold remain open.

The Admin migration executable rehearsed version 16 in a separate disposable database. It rolled back to version 15 while empty, preserved the exact prior case through a populated upgrade, then refused downgrade with a company review present. Both cases remained readable at version 16. Raw log SHA-256 `dff90ce6a428f54968e4529b3c3881547545f88de9d74895b329404121b709db`.
