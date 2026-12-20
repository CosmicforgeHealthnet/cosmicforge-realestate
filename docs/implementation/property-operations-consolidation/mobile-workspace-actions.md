# Project payments and company safeguards

All 21 requests here are `REFERENCE_ONLY`. They supplement the [screen and permission matrix](screen-api-permission-matrix.md) without changing its pinned 1,512-operation index. No new Flutter screen, background task or automatic financial action is enabled.

Use the [separate Postman collection](mobile-workspace-actions.postman_collection.json) with an isolated local gateway and disposable fixtures. Set `gateway` to the loopback origin without a trailing slash. Supply variables locally and select one request at a time. Never run this collection as a batch. All variables start empty. The examples have no response scripts or redirects. Never export populated credentials, payment references or identity evidence.

## Project screens

Each row below applies to **both** workspace paths, giving nine operations per workspace. The [canonical OpenAPI](../../../contracts/public/openapi/property-operations.v1.yaml) describes both surfaces, and the [charge schema](../../../contracts/schemas/property-operations-project-payment.schema.json) defines the request bodies. The [dispatch registry](../../../services/property-operations-service/internal/legacyview/routes.tsv) maps the canonical paths to the retained handlers. The API prefix determines which token to use.

| Workspace | Canonical base path | Required access |
| --- | --- | --- |
| Personal | `/api/v1/property-operations/personal/project-authorizations/{id}/payments` | `personal_workspace_access`. The current Owner must control the original property and project with applicable ownership consent. Each write needs fresh Owner authentication. |
| Business | `/api/v1/property-operations/business/project-authorizations/{id}/payments` | `business_workspace_access`. Company `finance:read` and property `projects:read` on reads. Writes need `finance:write`, `projects:write` and recent MFA. Continue an authorized charge as its original approving payer account. |

Use the scoped bearer from the workspace switch. The server verifies the current workspace, canonical property grant and source session. `{id}` is the original project authorization ID. A property, project or contract ID cannot replace it. Send no query selectors. The original source endpoints use the same suffix under `/api/v1/owner` or `/api/v1/business` with that source's own authentication. Never retry by changing workspace or prefix.

| Screen or confirmation | Method and suffix | Request body in the charge schema | Expected response and client action |
| --- | --- | --- | --- |
| Materials or trade payable | `GET /payables` | None | 200. Select the exact invoice order or trade booking in `data.items`. Preserve its `reference_id`, currency, seller and available evidence. |
| Charge review | `POST /preview` | `Proposal` | 200. Display amount, fee, tax, phase, payee, mode and expiry from `data.charge`. Preserve `approval_digest` and any Business approval operation. |
| Payer consent | `POST /authorize` | `OwnerAuthorization` or `BusinessAuthorization` | 201. Save the authorized charge ID and digest. Authorization reserves part of the project's spending limit. |
| Charge history | `GET /{charge}` | None | 200. Show `AUTHORIZED` separately from the Payment receipt in `data.payment`. Collection, verified funding, allocation and release are distinct. |
| In-app checkout | `POST /{charge}/checkout` | `Empty` | 201. Match intent, wallet, currency and amount to the charge. Read the receipt after return or timeout. |
| Protected allocation | `POST /{charge}/allocate` | `Empty` | 200. Verify the funded receipt and allocation lines. No release occurs here. |
| External reconciliation | `POST /{charge}/external` | `ExternalReference` | 200. Use only a separately authorized external charge. Payment verifies the statement. No second checkout or wallet credit. |
| Release confirmation | `POST /{charge}/release` | `Empty` | 200. Read the exact released amount from Payment. Requires accepted Provider evidence, settled in-app funding and the approved full net beneficiary allocation. |
| Original-instrument refund | `GET /{charge}/refunds/{refund}` | None | 200. Match refund, case, amount, currency, state and receipt. Admin and Payment control approval and execution. This is a read. |

### Sample instalment and failure paths

The collection uses separate `personal_` and `business_` variables. Use a fresh UUIDv7 for each logical charge and an individual Idempotency-Key per POST. Keep the same key and payload on retry. The `Empty` body is `{}`. Supply the payer wallet, authorised source grant, payable reference, active policy ID and version for that workspace. Choose a future UTC expiry within 24 hours and the grant's validity.

For the local `goods-test-v1` example, 50,000 NGN minor units of materials plus 500 tax make a 50,500 charge. A 1,000 beneficiary fee leaves 49,000 protected for the seller. The gross charge must fit all remaining limits. Use the actual effective policy for other fixtures. A seller confirms a separate earnings mandate for this charge through Provider. Never send seller wallet instructions from this client.

1. Preview an `INSTALLMENT` in `IN_APP` mode. Reuse its exact fields on authorization. Personal confirmation adds only the returned `approval_digest`. Business requires the returned `operation`, exact amount and currency approved independently under `COMMERCIAL_EXPENSE_APPROVAL`. Add that `approval_id` and the digest.
2. For a negative test, change the amount by one unit while retaining the digest. Expect 409 and require a fresh review. For a different workspace or a property UUID substituted for the grant, expect denial. A pending project without an approved schedule cannot start a charge.
3. For an external fixture, start a separate preview and authorization with a new charge ID, `EXTERNAL` mode and zero fee. Skip checkout, allocation and release. Supply the approved provider account and unique statement reference only to the external request.
4. A `DEPOSIT` has zero tax and fee and remains a protected refundable liability. `MILESTONE` requires an accepted receipt. `FINAL` also requires the accepted handover. Never infer payment from approval or a redirect. Pending refunds, unresolved remedies and partial release attempts prevent release.

See [project settlement and recovery](project-payments.md) and [supplier evidence](project-supplier-earnings.md). On lost access, clear all workspace-specific payment data and require fresh selection and readback. Do not retain authorization bodies in offline drafts.

## Business governance screens

Use the original Business session for the exact company with current membership, `organisation:read` and fresh MFA. These examples use retained Business URLs. Do not send a canonical workspace bearer to them. The [company review schema](../../../contracts/schemas/property-operations-company-review.schema.json) defines the intake at its root and the receipt and citation under `$defs`.

The voluntary review is available when a representative chooses to request an existing Admin case. Ordinary lifecycle and representative changes retain their own authorization workflows.

| Screen or confirmation | Method and path | Actor and request | Expected response |
| --- | --- | --- | --- |
| Voluntary review | `POST /api/v1/business/organisation/lifecycle/reviews` | Current primary representative with verified company authority and independent approval. Use the root request shape with `company_review.review_id`. | 200. Read `Receipt` from `data`. `review_only` is true. Repeating the identical operation retrieves the current decision. No suspension or approval consumption occurs. |
| Apply voluntary suspension | `POST /api/v1/business/organisation/lifecycle` | Same representative and approved request. Use `CitedSuspension` only after a separate confirmation. | 200. Recheck `SUSPENDED` and the incremented organisation version. This changes the selected company only. |
| Successor identity | `POST /api/v1/business/organisation/representative-verification` | The prospective successor signs in as active staff and submits only their own private `media_id` under the [successor schema](../../../contracts/schemas/property-operations-representative-verification.schema.json). | 200. Display `verification_id` and `status`. Only the separate approved representative-change command can appoint the successor. |

For the voluntary review example, use the version from `GET /api/v1/business/organisation` and a fresh review UUIDv7. Request company-scope `ORGANISATION_STATE_CHANGE` approval for the exact state, version, reason and review ID in the example. The server resolves the company workspace and party. The approver must differ from the requester. Use the returned approval ID in `state_approval_id` and the primary representative token in `business_representative_access`.

Keep the review and the state change separate. Only `DECIDED` with `SUPPORTED` permits citation. Copy the exact returned `company_review` object into the original approved body, including case ID, version and evidence digest. Use a new command key for suspension. Stale or declined reviews cannot be cited. For successor verification, use a different staff session in `business_successor_access`. A successful verification does not supply the current representative's `REPRESENTATIVE_CHANGE` approval.

See [company review](company-workspace-review.md) and [representative verification](representative-verification.md) for role separation and recovery.
