# POJ-08 property match review

The Admin service records a review decision about a specific pair of Owner and Business properties. The case separates submission, proposal and supervisor decision and binds them to the same evidence.

## Submit a review

Use the [internal Admin API](../../../contracts/internal/openapi/admin-service-domain.yaml). Submission and readback require an undelegated `property-operations-service` token for `admin-service`.

Send `POST /internal/v1/cases` with an idempotency key and these fields.

| Field | Required value |
| --- | --- |
| `kind` | `PROPERTY_MATCH` |
| `source_reference` | `property-match:<review UUIDv7>` |
| `title` | `Property match review` |
| `attributes` | The eleven fields below and `digest` |

Omit summary, account, subject, amount and currency. All attributes are strings. Compute `digest` as lowercase hex SHA-256 over UTF-8 lines separated by one LF, without a trailing LF. The first line is `property-match-v1`. The second is the complete `source_reference`. Append the **values** of these fields in order.

1. `owner_property_id`
2. `owner_source_property_id`
3. `owner_workspace_id`
4. `owner_title_case_id`
5. `business_property_id`
6. `business_source_property_id`
7. `business_workspace_id`
8. `business_title_case_id`
9. `match_evidence_id`
10. `owner_version`
11. `business_version`

The first nine values use canonical lowercase UUIDv7 text. The property IDs identify two distinct canonical records. Source IDs remain qualified by origin and may collide. The workspaces and title cases must be distinct across origins. The evidence ID must point to separate comparison evidence. Versions are positive decimal int64 strings without leading zeros. The digest binds the submitted references and versions. Independently verified comparison evidence establishes whether the records describe the same property.

A repeated reference with different evidence fails with `409 PROPERTY_MATCH_CHANGED`. Following any uncertain result, read `GET /internal/v1/cases/by-source?kind=PROPERTY_MATCH&reference=property-match%3A<review UUIDv7>`. Use the same signed caller and exactly one value for each parameter.

## Decide a case

The [Admin API](../../../contracts/public/openapi/admin.yaml) uses `/api/v1/admin/cases/{id}` as the base path.

1. A reviewer claims an open case through `POST /claim` and reads the case detail. Unassigned staff cannot inspect the evidence. Queue and staff command receipts omit the attributes and rationales.
2. The assigned reviewer submits `POST /propose` with the current `version`, `evidence_digest` copied from `data.case.attributes.digest`, `outcome` and `rationale`. The outcomes are `VERIFIED` and `REJECTED`.
3. A different supervisor reads the proposal and sends `POST /decide` with the proposed case's current `version`, the same `evidence_digest`, a rationale and a fresh `X-MFA-Code`. A stale version or digest leaves the proposal unchanged. Use `POST /return` for rework.

The source reads the decision by reference. It must compare the exact case and evidence, confirm `DECIDED` with matching proposed and final outcomes, distinct proposer and decider IDs and a decision time. Use the signed case record for this check. Account restrictions and appeals have separate case types and permissions.

## Remaining integration

The Admin fixture `TestAdminPropertyMatchIsReviewOnly` exercises signed intake, reviewer access, proposal and supervisor checks, replay, decision readback and enforcement refusal against disposable PostgreSQL. As implemented here, Property Operations still needs a source of authenticated comparison evidence, checks of both live title grants before submission and application, and an audited link between that result and `property_match_reviews`. A future mapping change requires that complete evidence and application path.
