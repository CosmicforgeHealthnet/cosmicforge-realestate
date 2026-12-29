# Property Operations mobile handoff

For David and the design team · PO-12 · implementation review

The [Flutter application](../../../apps/property-operations/mobile) provides one entry point for verified individual and business memberships. The working screens cover source sign-in and registration, secondary authentication, account linking, workspace selection, property search and details, the scoped Business inventory, verification information, the signed-in member’s role and appearance. Both origin apps keep their existing APIs. No real account data is bundled.

**Start with [One sign-in for personal and company work](#one-sign-in-for-personal-and-company-work).** There are no passwords. Everything else on this page that mentions a password, a source chooser or a separate company sign-in describes the earlier app and is history. The `*_mobile_fixture.py` runners named below were removed because they registered people with passwords; [sign_in_fixture.py](../../../scripts/operations/property_operations/sign_in_fixture.py) covers the backend journeys and `--hold` keeps a local gateway running for the app.

## Local client checks

On 20 December 2026, the app passed static analysis and all 58 tests on Windows with Flutter 3.44.2. Run these commands from `apps/property-operations/mobile` after offline dependency resolution.

```powershell
flutter --no-version-check analyze --no-pub
flutter --no-version-check test --no-pub --concurrency=1 --reporter=expanded
```

| Suite | Passing tests | Test boundary |
|---|---:|---|
| [App](../../../apps/property-operations/mobile/test/app_test.dart) | 9 | Phone-size widgets, simulated memberships, recovery, consent, cancellation and the original Owner review |
| [Gateway](../../../apps/property-operations/mobile/test/gateway_test.dart) and [Business inventory](../../../apps/property-operations/mobile/test/business_inventory_test.dart) | 23 | Loopback HTTP client, exact inventory root and pagination, scope loss, late results and phone-size inventory navigation |
| [Session controller](../../../apps/property-operations/mobile/test/session_controller_test.dart) | 26 | In-memory API substitute, state transitions, conflicts, revocation, expired tokens and isolation |

The 11 staff-entry tests use synthetic sessions and loopback HTTP responses. They check separate invitation requests for new and existing members, rejected and stale receipts, fresh authentication, authenticator setup, one-time code handling, membership changes and refusal of representative-only property import. The separate signed journeys below exercise the Flutter API client with real invitations. They include both provisional account activation and acceptance by the same employee after the account became active.

The signed Business, Owner, invited staff and linked-account rehearsals below run separately. The count of 58 excludes these process checks. The expanded Flutter test log SHA-256 is `5f699e13c9c67807f82c26550f8f146cbd9f59d9cfcfd15d42be995aeafebb58`.

## Signed gateway rehearsal

The initial `disposable signed Gateway login, selection, rotation and revocation` rehearsal passed on Windows on 20 December 2026 using the runner captured in `565e820`, Flutter 3.44.2, PostgreSQL 18 and all six canonical migrations. Run it at the repository root after offline dependency resolution, with Flutter, Redis, NATS and Go on the path.

```powershell
python -B -X utf8 scripts/operations/property_operations/mobile_gateway_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

The runner (`mobile_gateway_fixture.py`, removed) starts a disposable cluster, API, worker, broker, Redis and signed Gateway. It registers a temporary Business account in the local origin, enrolls a TOTP method and gives the [Flutter test](../../../apps/property-operations/mobile/tool/local_gateway_test.dart) one issued recovery code. The app client completed a fresh login challenge, selected an organisation, exchanged the origin proof, read the canonical account and workspace, switched scope, listed properties, rotated its refresh token, reselected the workspace and read the authorized property. Logout prevented the same bearer from reading workspaces again.

The test seeds a synthetic account link, verified legal party, workspace, membership, property and grant directly in the disposable database. It creates no session, password, MFA method or token through SQL. This run proves the Business client contract for a previously authorized portfolio. Verification-provider adoption, Owner MFA delivery, actual customer grants, physical devices, release packaging and design signoff remain outside this check.

## Scope of the additional process checks

**Extended Business check passed on 20 December 2026.** The same command now checks two distinct UUIDs for one synthetic property. A disposable Business inventory node has status `DRAFT` and verification `UNVERIFIED`. The signed canonical feature read returned the original ID in the legacy body, a matching `X-Canonical-Property-ID` for the selected canonical record and `Cache-Control: no-store`. Suspending the generated staff membership denied the same account access to the Business feature, with no mapped ID or property name in the denial. Restoring the membership allowed the same session to read the feature again. The fixture held the seeded canonical grant unchanged. This check covers the translated feature alias only. A source-backed loss of canonical membership has a separate [PostgreSQL authority test](../../../services/property-operations-service/tests/integration/business_workspace_test.go).

**Signed inventory graph check passed on 20 December 2026.** The Flutter client loaded the hierarchy using the selected canonical ID and checked the same ID in the response header. The root matched the different source property ID read from the exact property detail. Staff suspension denied the hierarchy request. Reinstatement returned the same authorized root after a fresh read. The fixture used the original seeded grant and signed Gateway. Raw log SHA-256 `a4d0d2b60e71ea6da848e6d76d28c0f38195189feca0d70d7e51c8651a021ca7`.

**Owner check passed on 20 December 2026.** Run the separate Owner rehearsal (`owner_mobile_fixture.py`, removed) with the same tools. The Notification API and worker use an independent temporary database and private broker. The SMTP recipient accepts only the generated test address on loopback. Setup confirmed the actual email challenge, completed password step-up and enrolled TOTP. The [Flutter Owner test](../../../apps/property-operations/mobile/tool/local_owner_test.dart) used an issued recovery code in a fresh sign-in and explicitly requested first-time canonical enrollment. The test read only the Owner origin, saw no workspace memberships before or after rotation and confirmed denied account access after logout. The fixture seeded no Owner accounts, permissions, tokens or MFA records through SQL. This rehearsal covers local SMTP capture only.

```powershell
python -B -X utf8 scripts/operations/property_operations/owner_mobile_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

**Invited employee check passed on 20 December 2026.** Run the signed staff rehearsal (`staff_mobile_fixture.py`, removed) separately with the same tools.

```powershell
python -B -X utf8 scripts/operations/property_operations/staff_mobile_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

1. A Business representative authenticated with MFA and invited a new employee with one company grant for `maintenance:read`. The Notification API and worker delivered the invitation to the temporary local SMTP recipient.
2. The [Flutter staff client](../../../apps/property-operations/mobile/tool/local_staff_test.dart) activated the provisional account, rejected the same invitation on replay, enrolled an authenticator and completed fresh sign-in with an issued recovery code. A read-only count confirmed exactly one consumed recovery code on the employee account behind the active signed Business session. The fixture observed HTTP 429 after several authentication requests shared one loopback address. Each affected request waited and retried once. The representative’s exchange verified `RATE_LIMITED` and a bounded `Retry-After` value before retrying.
3. Before the representative established the organisation workspace, the employee’s import returned HTTP 403 `PERMISSION_DENIED` and the workspace list remained empty. The representative established it with role `REPRESENTATIVE`. The employee then joined the same workspace with role `STAFF`. The original role and grant matched the invitation. The selected session had no assigned properties.
4. The representative suspended the membership through Business. The employee’s previous property request and workspace selection immediately lost access.

**Verification fixture boundary.** Business created the original verification case through its API. The test assigned that matching disposable case a `VERIFIED` decision with a one-hour expiry in the local Verification database. Business refreshed the result through its signed API. Workspace adoption independently required the signed source identity and organisation on readback. The fixture inserted no accounts, sessions, invitations, MFA records, memberships or grants directly. It does not certify external delivery, real KYB review or a physical device.

**Two-company staff check passed on 20 December 2026.** This optional extension keeps the same fixture boundary. It issues separate invitations from two Business representatives to one employee. Each temporary Business case receives its own synthetic KYB decision. Run it at the repository root.

```powershell
python -B -X utf8 scripts/operations/property_operations/staff_mobile_fixture.py --multiple-companies --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

- Business refused selection of the second company while its invitation was pending. The employee accepted with an unscoped, MFA-verified Business sign-in and signed in again. Both active memberships appeared in the source chooser. The fixture used three one-time recovery codes for three fresh employee logins.
- The [branch checks](../../../apps/property-operations/mobile/tool/staff_scope_checks.dart) called the original Business routes with the second company’s bearer. The assigned `hierarchy:read` branch was the only listed branch. Its detail returned 200, a sibling returned 403, a branch in the first company returned 404 and creating a branch returned 403. These are signed authorization tests. Branch administration has no interactive mobile screen.
- Each company had its own selected Business session and canonical exchange for the same account. Each listed only its own workspace. In both directions an attempt to switch using the other company’s workspace returned 404. Reading the other company’s property list returned 403. The account held only `STAFF` memberships.
- The first representative’s suspension blocked that session immediately. The second remained usable until logout, then lost access to both properties and the workspace list.

**One account with personal and business workspaces passed on 20 December 2026.** The linked runner (`linked_mobile_fixture.py`, removed) reuses the same private Gateway, Notification and Verification services.

```powershell
python -B -X utf8 scripts/operations/property_operations/linked_mobile_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

The [Flutter test](../../../apps/property-operations/mobile/tool/local_linked_test.dart) authenticated two independently registered source accounts with fresh MFA. The canonical account had no workspaces. Owner import failed while identity verification was pending. The first signed Owner sync returned HTTP 200 and `VERIFIED`. The consolidated Owner handler now reads the updated projection through the command’s existing transaction. An explicit import established an individual workspace with role `OWNER`.

The Business workspace remained inaccessible before linking. Linking without consent failed. A confirmed link recorded both identities, rejected reuse of the same proof and left the workspace list unchanged. Only a separate Business import established the second workspace with role `REPRESENTATIVE`. Repeating both imports returned the same workspace IDs. The test switched between roles, rotated the session and confirmed logout denied both scoped bearers. Database counts showed one account, two linked origins, two recorded decisions, two legal parties, two memberships and zero property grants.

The fixture supplies a previously submitted identity case and matching pending Owner record in place of document submission. The original Business API creates its own KYB case. Both temporary decisions are synthetic. Owner, Business and Property Operations read the decisions through signed APIs. No account, password, MFA, workspace, role or grant was created by direct database writes. The check covers adoption after verification. Real document review, external delivery and provider approval remain outside this run.

**Conflicting legacy accounts and refresh reuse passed on 20 December 2026.** The same runner has a separate mode for POJ-05.

```powershell
python -B -X utf8 scripts/operations/property_operations/linked_mobile_fixture.py --conflict --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

The local Notification capture confirmed the Owner account. The test registered a Business account with the same email address and a second Business account with a different address. The runner used the account query from [review.sql](../../../scripts/operations/property_operations/review.sql) as fixture input for these three sign-ins. This step models the alias classification only. It does not import a customer database, resolve quarantined identities or grant authority.

This is the result of an earlier version. Since the passwordless change a shared email address no longer quarantines an account: the person signs in with a code to both and [decides to link them](passwordless-cutover.md).

Each source account used one recovery code. Both matching aliases stayed quarantined after separate account creation attempts. Only the independent Business login enrolled a canonical account. Reusing its proof and attempting to link the quarantined Owner with explicit consent both failed. No workspace, legal party, membership or property grant appeared. The first token rotation worked. Replaying the original refresh token revoked the session with `TOKEN_REUSE`. The replacement refresh token and both access tokens were then refused.

## What to open

- [Screen, API and permission matrix](screen-api-permission-matrix.md) covers the request sequence, response fields and access conditions. Its [operation index](screen-api-permission-index.csv) includes all 430 Owner and 1,082 Business public operations in the pinned source inventory.
- [Project payments and company safeguards](mobile-workspace-actions.md) maps 18 canonical project operations, voluntary company review, cited suspension and successor identity verification. Its [21 additional requests](mobile-workspace-actions.postman_collection.json) are `REFERENCE_ONLY` examples for disposable fixtures. They are separate from the pinned source inventory and current Flutter screens.
- [Device and account migration](device-account-mapping.md) describes the two sign-in proofs, workspace isolation and behavior after conflicting or expired authority.
- [Postman examples](mobile-examples.postman_collection.json) contain 32 individual public requests for disposable local fixtures. All variables start empty. They supplement the [repository collection](../../../postman/CosmicForge_RealEstate.postman_collection.json).
- [Original Owner web and mobile screen coverage](../../../apps/individual-owner/docs/SCREEN_COVERAGE.csv), [Owner API mapping](../../../apps/individual-owner/docs/API_MAPPING.md) and [implementation report](../../../apps/individual-owner/docs/IMPLEMENTATION_REPORT.md) retain their original scope. The existing web reference and mock workflows remain unchanged.
- [Run the targets and checks](../../../apps/property-operations/mobile/README.md).

## One sign-in for personal and company work

**The Flutter client needs this change before it can sign in again.** Passwords no longer exist, and neither do separate company registrations. The rehearsals above ran in December against the earlier password sign-in; they stay here as history and must be repeated once the sign-in, registration and staff-entry screens use the steps below. The [API definition](../../../contracts/public/openapi/property-operations.v1.yaml) holds every body and answer.

Registration: `POST /auth/register` with `email`, `phone` and `display_name`. There is one form for everybody; do not ask whether the account is personal or for a company. The answer is a `challenge_id`, the same as at sign-in.

1. `POST /auth/login` with an `email` or a `phone` sends a code. `POST /auth/otp/verify` with `challenge_id` and `code` answers with a `status`:
   - `MFA_REQUIRED`: ask for the second factor, then `POST /auth/mfa/verify` with the whole `mfa_token`. `POST /auth/mfa/send` sends a code when the person picks SMS or email.
   - `SETUP_REQUIRED`: walk through `required` in order with the `setup_token`, then `POST /auth/setup/complete`. `EMAIL_VERIFICATION` appears after a first sign-in by phone. `MFA_ENROLMENT` sets up the authenticator and shows the recovery codes once. `COMPANY_IDENTITY` appears for a person whose address had its own company sign-in before: explain it, then `POST /auth/setup/company/start` and `POST /auth/setup/company` with `ATTACH` or `KEEP_SEPARATE`. Never choose for them.
   - `SIGN_IN_REQUIRED`: set-up is done; sign in again with the second factor.
   - `AUTHENTICATED`: store `tokens`. Refresh with `/auth/refresh`.

   Companies: `POST /companies` with a `name` creates one; `POST /auth/invitations/accept` with the `invitation_token` joins one. Both use the signed-in session. Nobody registers or signs in again.
2. `GET /workspaces/origins` lists the person's own context and their companies. One without `workspace_id` still needs `POST /workspaces/import-origin`. A person in several companies sends `organisation_id`.
3. `POST /workspaces/{id}/switch` returns the access token of one workspace. Keep it beside the session token and use it for that workspace's screens only. Discard cached data of the previous workspace.
4. `GET /workspaces/{id}/properties/origins` maps the original property IDs in reports and passports to canonical ones. Always send the canonical ID.
5. Work with professionals is under `/personal/professional-services/*` and `/business/professional-services/*`; the [contract](../../../contracts/public/openapi/property-operations-professional-services.yaml) lists all of it. Appointments, project authorizations, sale data rooms and company approvals keep their paths under `/personal/*` and `/business/*`.
6. On 403 `STEP_UP_REQUIRED`, or when a commitment asks for a recent second factor, call `/auth/step-up` with the token of the same workspace and repeat the request with the same `Idempotency-Key`. One confirmation covers all the person's workspaces.
7. To attach an earlier company sign-in that used another address, use `/auth/identities/login` with that address and `/auth/identities/verify` with explicit consent.
8. Screens that still call the earlier `/api/v1/owner` or `/api/v1/business` paths get their access token from `POST /auth/origin-access`. Ask for a new one when it expires.
9. Change a contact with `/auth/phone/start|confirm` and `/auth/email/start|confirm`.
10. Somebody who lost both email and phone uses `POST /auth/identity-recovery` and `/auth/identity-recovery/verify` for the new contacts, `/evidence` and `/evidence/complete` for documents, then `/submit`. A person reviews it; poll `/status`, or call `/cancel`. Show it as a review that takes time, never as a reset. The [authentication model](../../architecture/AUTHENTICATION_MODEL.md) explains the rules.

404 on a record means that this workspace has no such record. Offer the workspace switch; do not say that it exists elsewhere. Any `/auth/password/*` route answers 410 `PASSWORDS_NOT_USED`, and the earlier company sign-in routes answer 410 `ONE_SIGN_IN`.

## Review sequence

1. Start the regular build with no configured endpoint. Entering credentials should surface the configuration message. No sign-in method silently selects the other account source.
2. With a disposable source fixture, choose Individual Owner or Business Operations. A challenge must be completed before exchange. The unchecked account-creation option allows first-time creation only after source verification. The app handles login challenges, Owner email confirmation and first-time Business authenticator setup. Enroll an Owner authenticator with the original service. A pending email or draft organisation is displayed separately from workspace authorization.
3. Choose a listed workspace. On an individual membership, open Properties and filter by ID or status. Open one record to request fresh canonical state. The separate detail action requests only the corresponding personal or business feature. Compare the canonical revision to the source revision without treating them as one counter.
4. Switch to a business membership. The previous record list, text query, detail selection, drafts and upload references disappear. Open **View inventory** on a scoped property record and use the paging controls. The app displays relationships between items on the current page. Organisation displays the current role and membership revision. It cannot change staffing permissions.
5. On the picker, choose **Link my other sign-in**. Complete the other sign-in and review the unchecked consent. Cancel once, then use an authorized fixture to confirm. Only a confirmed response starts a new membership read. An empty list is a valid result.
6. For a new Business staff account, choose **Accept an invitation** from sign-in. Existing members sign in to Business first and choose the same action before selecting an organisation. Explicit acceptance requires a new Business sign-in. If the account needs an authenticator, review the setup warning, confirm the authenticator code and securely record the recovery codes. Select the invited organisation after fresh authentication, then choose **Business workspace** to request admission. Verify a staff account cannot import property or open the first workspace.
7. In a separate debug run, open the original Owner review target, visit Properties, open a fictional record, go back and search for Insurance. The review entry is visibly marked DEMO. Its fixture IDs never enter the gateway client.

## Remaining design and product decisions

The shared theme reuses the Owner typography, light and dark palettes and components. Approve visual hierarchy for mixed portfolios, long names, verification states, consent, denied actions, empty workspaces and partial connectivity. Check actual device text scale, screen-reader focus, app-switcher privacy and launcher branding before release.

Verified workspace import requires a proof bound to this session. Business staff acceptance uses the original invitation endpoint. The app accepts the code beginning with `cfbi_` only. It never follows an invitation link, exchanges the acceptance receipt or grants a role locally. The operation index records intended destinations for future work. Finance, reports, staff administration, maintenance, hospitality, evidence upload and other indexed business workflows still need scoped interactive clients. Existing fictional Owner workflows remain available for design review only.

No native push transport, external sign-on, verification provider, payment rail, document upload or production entitlement has been activated. The authenticated push stream is injectable. Real device registration, message authenticity and revocation delivery still need platform integration. Property Manager remains independently authenticated through a verified mandate. No new PM sign-in or cross-domain role is implied by these screens.

## Android package verification

The refreshed ARM64 debug build passed on Windows using Flutter 3.44.2, Android SDK 36 and Java 21. The Android Gradle task completed in 74.4 seconds. Android build tools verified the APK signature and reported package `com.cosmicforge.property_operations`, version `0.1.0`, minimum SDK 24, target SDK 36 and `arm64-v8a` native code.

The local artifact is `apps/property-operations/mobile/build/app/outputs/flutter-apk/app-debug.apk` (84,287,220 bytes). SHA-256 `30fa962d6e19274931153822b6f53df70ddffbaab161401205f8ce59000c64d4`. The build log SHA-256 is `f32f450da64e93d9c7e8367c41a4563431ac4b03d983939a61cbb4291543ddad`. This package verifies the Android debug build with the gateway supplied at build time when needed. Physical-device and release-signed builds are tracked separately.
