# Mobile screen, API and permission matrix

The selected source governs the credential exchange. The selected workspace governs the feature path. They can differ after explicit linking. `P` below means `/api/v1/property-operations`, `O` means `/api/v1/owner` and `B` means `/api/v1/business`. Use only a configured public gateway. Responses are JSON under `data` except successful actions marked 204.

| Screen or action | Request | Required authority and returned state |
|---|---|---|
| Create a personal sign-in | `POST O/auth/register` | Public registration. Email, password and display name. Hold the returned access proof in memory while the account is pending. |
| Confirm the Owner email | `POST O/me/email/verification` and `POST O/me/email/verification/confirm` | Original bearer. Request a challenge with `{}` if absent, then supply `challenge_id` and `code`. Require active status before exchange. |
| Create a Business sign-in | `POST B/auth/register` | Public registration with a fresh idempotency key and `organisation_name`. Show the returned organisation state. A draft grants no membership. |
| Existing sign-in | `POST O/auth/login` or `POST B/auth/login` | Send `email` and `password` only to the selected source. Owner requires authenticated account status or MFA. Business returns `mfa_required` with either tokens or a challenge. |
| Owner MFA | `POST O/auth/mfa/send` then `POST O/auth/mfa/verify` | Send is available only for offered SMS or email. Supply challenge token, offered method and verification code. TOTP and recovery skip delivery. |
| Business MFA | `POST B/auth/mfa/verify` | Supply challenge token, code and boolean `recovery`. A challenged login cannot reach the workspace list before proof. |
| Business organisation selection | `GET B/memberships` then `POST B/auth/organisation` | Source bearer. Filter active, effective, unexpired membership candidates, select one organisation explicitly and use the newly bound source proof. The server checks current access again. |
| Exchange or explicitly request first account | `POST P/auth/exchange` | Source access proof and declared origin. Only the unchecked-by-default creation control adds `create_account`. Receive an account-level session. Missing proof or conflicting identity blocks access. |
| Link my other sign-in | `POST P/auth/link` | Active primary bearer, independent second proof, different origin and positive consent. A 204 triggers a fresh list. No automatic replay. |
| Choose, switch or resume | `GET P/workspaces` | Canonical bearer. Active account, session, membership and workspace with verified legal party. Show workspace name, kind and role. An empty list remains empty. |
| Confirm selected workspace | `POST P/workspaces/{id}/switch` | Canonical bearer and freshly listed ID. Validate session, kind, role, ID and membership revision. Use the returned scoped bearer. |
| Overview | No separate request | Use the confirmed membership. `INDIVIDUAL` shows My portfolio. `BUSINESS` shows Business operations and Organisation. |
| Verification | No separate request | Display the verified party condition guaranteed by the membership query. Property verification and legal-party verification are separate. |
| Organisation | No separate request | Only a verified business membership. Read the caller’s role and revision from the switch result. No implied staff write permission. |
| Properties and search | `GET P/workspaces/{id}/properties` | Scoped bearer must match the path. Explicit active grants allow only draft or verified records. Search filters this list locally by status or canonical ID. |
| Property record | `GET P/properties/{id}` | Scoped bearer and an ID from the selected list. Require a matching ID and positive version from a fresh read. |
| Personal detail | `GET P/personal/properties/{id}` | Selected individual workspace and approved source mapping, with Owner resource authority. Display title, status, time zone, category, type and source revision. |
| Business detail | `GET P/business/properties/{id}` | Selected business workspace and approved source mapping, with `property:read` at the proper inventory scope. Require `kind=PROPERTY`. Display name, state, time zone, verification and source revision. |
| Business inventory | `GET P/business/inventory-nodes/{id}/hierarchy?offset={offset}` | Selected Business property and current inventory grant. Require the exact canonical ID header and matching source root from property detail. Read up to 50 authorized nodes per page and show links only for visible items. |
| Settings | `GET P/account` and local appearance | Require the current account ID and active state. Display linked origins and revision without revealing the account ID. A link alone grants no workspace access. |
| Renew session | `POST P/auth/refresh` | Single-use refresh token. Verify account and rotation, then switch to reacquire the scoped bearer and compare membership revision before replaying a read. |
| Sign out | `POST P/auth/logout` | Current canonical bearer. Clear local state first. Only 204 confirms revocation. Failed confirmation is disclosed. |
| Add an existing verified workspace | `POST P/workspaces/import-origin` | Send `origin` for a source bound to this session. A returned workspace must appear in a fresh membership list before it can be selected. Source identity, KYB and legal authority remain server decisions. |
| Import a property | `POST P/workspaces/{id}/properties/import-origin` | Send `origin` and a supplied `source_property_id` after explicit confirmation. Re-read the scoped grant list and matching canonical property before display. |
| Accept as new staff | `POST B/staff/invitations/accept` | Signed gateway with no user bearer. Enter `invitation_token`, `password` and `display_name` for a provisional account. Only an explicit confirmation submits. |
| Accept with a Business account | `POST B/staff/invitations/accept` | After the source login challenge, before organisation selection. Send the original Business bearer and only `invitation_token`. Both flows require HTTP 200, active status, valid source IDs and `login_required: true`. No automatic exchange. |
| Set up Business MFA | `POST B/auth/mfa/enrol` then `POST B/auth/mfa/confirm` | Original Business password-only session. Enroll `TOTP` with the current password. Check method ID, expiry and secret before display. Confirm a six-digit code. Show the issued one-time recovery codes, then start fresh sign-in. |
| Join an existing Business workspace | `POST P/workspaces/import-origin` then `GET P/workspaces` | After fresh Business proof, organisation selection and canonical exchange, the service checks KYB, membership, dates and role. Staff cannot establish the first workspace or import a property. A changed role or membership revision stops the flow. |

The network adapter is [gateway.dart](../../../apps/property-operations/mobile/lib/src/gateway.dart). [session_controller.dart](../../../apps/property-operations/mobile/lib/src/session_controller.dart) applies lifecycle, replay and navigation guards. [property_list.go](../../../services/property-operations-service/internal/authority/property_list.go) checks scope and grants together. A 401 on a read can rotate once. A denied resource clears the workspace. A revoked session, unsafe rotation or inconsistent response clears authentication. Service outages retain a retry control. Further rules appear in the [device map](device-account-mapping.md).

## Reading and validating the index

[screen-api-permission-index.csv](screen-api-permission-index.csv) maps all 1,512 public source operations from the [pinned inventory](legacy-origin-operations.json). Each row preserves method, primary path, aliases, source security review, operation ID and OpenAPI file. The 1,082 Business aliases share their primary row. The 30 Owner screen groups map to original review routes. The 21 Business groups are proposed presentation groupings. Internal service, callback and discovery paths do not belong in this client.

| Label | Count | Interpretation |
|---|---:|---|
| `ORIGIN_CLIENT` | 14 | Owner and Business account operations called through their existing public paths |
| `CANONICAL_DETAIL` | 3 | One property detail per origin and the scoped Business inventory hierarchy |
| `REFERENCE_ONLY` | 1,495 | Handoff and workflow coverage awaiting interactive integration |

Canonical account, membership and basic property reads are independent of this legacy index. A legacy security label is a review pointer. The source handler still enforces the current resource relationship, role, step-up, approval, grant scope and segregation of duties. Routes with no declared bearer do not automatically become anonymous actions. Finance, reports, staff administration, partner credentials and write operations have no generic mobile dispatcher.

## Supplemental reference operations

The [project payment and company safeguard supplement](mobile-workspace-actions.md) maps nine project operations for each workspace type and three Business governance examples. The cited suspension reuses the existing lifecycle route. Keep these `REFERENCE_ONLY` examples outside the pinned counts above. The [supplemental collection](mobile-workspace-actions.postman_collection.json) separates the scoped personal and Business payment bearers from the original Business representative and staff sessions.

## Example wire shapes

The [local Postman requests](mobile-examples.postman_collection.json) use separate variables for each bearer. Set values only in an isolated local environment. Send one request at a time. Leave `create_account` and `consent` unset unless exercising the corresponding optional action with explicit authorization. Both take JSON boolean `true`. Avoid collection-wide runs, exports of populated values and logging request bodies.

A normal Owner exchange request uses the access proof returned after any required challenge.

```json
{"origin":"OWNER","access_token":"<origin-access>"}
```

An independent Business proof can be linked with a current canonical account bearer and consent.

```json
{"origin":"BUSINESS","access_token":"<fresh-secondary-access>","consent":true}
```

A membership page can contain the following synthetic item.

```json
{"data":{"items":[{"id":"019a5fb0-0000-7000-8000-000000000002","name":"Personal portfolio","kind":"INDIVIDUAL","role":"OWNER","membership_version":1}]}}
```

Workspace and property pages use at most 50 records. Only a supplied `next_cursor` may continue the page with `?after=<cursor>`. An empty list is represented by `{"data":{"items":[]}}`. A granted canonical property read returns a minimal record.

```json
{"data":{"id":"019a5fb0-0000-7000-8000-000000000004","state":"VERIFIED","version":2}}
```

An origin-specific detail may have its own identifier. If `data.id` differs, a single matching `X-Canonical-Property-ID` response header from the verified gateway is mandatory. Any conflicting header fails closed. The app retains the canonical ID, discards unneeded source fields and never displays owner contact information, raw verification evidence, account identifiers or financial data.

Business hierarchy uses offsets `0`, `50`, and later multiples of 50. The header must identify the selected canonical property. In the envelope, `data.root_id` identifies the same property in Business, and `offset` and `limit` identify the requested page.

```json
{"data":{"root_id":"019a5fb0-0000-7000-8000-000000000005","items":[],"limit":50,"offset":0}}
```

## Fixture checks

| Scenario | Expected behavior | Test source |
|---|---|---|
| MFA, consent, explicit bootstrap, session rotation and delayed response after logout | No bypass, replay or older session restored | [Controller](../../../apps/property-operations/mobile/test/session_controller_test.dart) |
| Conflicting ID, unexpected property kind, cursor drift, redirect or secret in an error | Reject the result without sending data to another host | [HTTP](../../../apps/property-operations/mobile/test/gateway_test.dart) |
| 390 × 844 phone, offline read, backgrounding, switched workspace and original review route | Fresh selection, isolated search and distinct demo | [Widgets](../../../apps/property-operations/mobile/test/app_test.dart) |
| Expired or revoked property grant, revoked account, wrong workspace or cursor | No unauthorized inventory | [Backend](../../../services/property-operations-service/tests/integration/property_list_test.go) |
