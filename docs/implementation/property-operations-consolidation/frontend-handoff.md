# Property Operations mobile handoff

For David and the design team · PO-12 · implementation review

The [Flutter application](../../../apps/property-operations/mobile) provides one entry point for verified individual and business memberships. The working screens cover source sign-in and registration, secondary authentication, account linking, workspace selection, property search and details, verification information, the signed-in member’s role and appearance. Both origin apps keep their existing APIs. No real account data is bundled.

## Local client checks

On 20 December 2026, the app passed static analysis and all 41 tests on Windows with Flutter 3.44.2. Run these commands from `apps/property-operations/mobile` after offline dependency resolution.

```powershell
flutter --no-version-check analyze --no-pub
flutter --no-version-check test --no-pub --concurrency=1 --reporter=expanded
```

| Suite | Passing tests | Test boundary |
|---|---:|---|
| [App](../../../apps/property-operations/mobile/test/app_test.dart) | 6 | Phone-size widgets, simulated memberships, recovery, consent, cancellation and the original Owner review |
| [Gateway](../../../apps/property-operations/mobile/test/gateway_test.dart) | 14 | Real HTTP client with scripted loopback replies, including both source credential formats and revoked or misbound responses |
| [Session controller](../../../apps/property-operations/mobile/test/session_controller_test.dart) | 21 | In-memory API substitute, state transitions, conflicts, revocation, expired tokens and isolation |

The signed process rehearsal below is a separate test target. Its result is excluded from the count of 41.

## Signed gateway rehearsal

The initial `disposable signed Gateway login, selection, rotation and revocation` rehearsal passed on Windows on 20 December 2026 using the runner captured in `565e820`, Flutter 3.44.2, PostgreSQL 18 and all six canonical migrations. Run it at the repository root after offline dependency resolution, with Flutter, Redis, NATS and Go on the path.

```powershell
python -B -X utf8 scripts/operations/property_operations/mobile_gateway_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

The [runner](../../../scripts/operations/property_operations/mobile_gateway_fixture.py) starts a disposable cluster, API, worker, broker, Redis and signed Gateway. It registers a temporary Business account in the local origin, enrolls a TOTP method and gives the [Flutter test](../../../apps/property-operations/mobile/tool/local_gateway_test.dart) one issued recovery code. The app client completed a fresh login challenge, selected an organisation, exchanged the origin proof, read the canonical account and workspace, switched scope, listed properties, rotated its refresh token, reselected the workspace and read the authorized property. Logout prevented the same bearer from reading workspaces again.

The test seeds a synthetic account link, verified legal party, workspace, membership, property and grant directly in the disposable database. It creates no session, password, MFA method or token through SQL. This run proves the Business client contract for a previously authorized portfolio. Verification-provider adoption, Owner MFA delivery, actual customer grants, physical devices, release packaging and design signoff remain outside this check.

## What to open

- [Screen, API and permission matrix](screen-api-permission-matrix.md) covers the request sequence, response fields and access conditions. Its [operation index](screen-api-permission-index.csv) includes all 430 Owner and 1,082 Business public operations in the pinned source inventory.
- [Device and account migration](device-account-mapping.md) describes the two sign-in proofs, workspace isolation and behavior after conflicting or expired authority.
- [Postman examples](mobile-examples.postman_collection.json) contain individual public requests for disposable local fixtures. All variables start empty. They supplement the [repository collection](../../../postman/CosmicForge_RealEstate.postman_collection.json).
- [Original Owner web and mobile screen coverage](../../../apps/individual-owner/docs/SCREEN_COVERAGE.csv), [Owner API mapping](../../../apps/individual-owner/docs/API_MAPPING.md) and [implementation report](../../../apps/individual-owner/docs/IMPLEMENTATION_REPORT.md) retain their original scope. The existing web reference and mock workflows remain unchanged.
- [Run the targets and checks](../../../apps/property-operations/mobile/README.md).

## Review sequence

1. Start the regular build with no configured endpoint. Entering credentials should surface the configuration message. No sign-in method silently selects the other account source.
2. With a disposable source fixture, choose Individual Owner or Business Operations. A challenge must be completed before exchange. The unchecked account-creation option allows first-time creation only after source verification. Complete two-step enrollment with the original service first. The app handles login challenges and Owner email confirmation. It does not enroll authenticators. A pending email or draft organisation is displayed separately from workspace authorization.
3. Choose a listed workspace. On an individual membership, open Properties and filter by ID or status. Open one record to request fresh canonical state. The separate detail action requests only the corresponding personal or business feature. Compare the canonical revision to the source revision without treating them as one counter.
4. Switch to a business membership. The previous record list, text query, detail selection, drafts and upload references disappear. Organisation displays the current role and membership revision. It cannot change staffing permissions.
5. On the picker, choose **Link my other sign-in**. Complete the other sign-in and review the unchecked consent. Cancel once, then use an authorized fixture to confirm. Only a confirmed response starts a new membership read. An empty list is a valid result.
6. In a separate debug run, open the original Owner review target, visit Properties, open a fictional record, go back and search for Insurance. The review entry is visibly marked DEMO. Its fixture IDs never enter the gateway client.

## Remaining design and product decisions

The shared theme reuses the Owner typography, light and dark palettes and components. Approve visual hierarchy for mixed portfolios, long names, verification states, consent, denied actions, empty workspaces and partial connectivity. Check actual device text scale, screen-reader focus, app-switcher privacy and launcher branding before release.

Verified workspace import requires a proof bound to this session. Invitation acceptance remains an informational screen until its canonical write contract is connected. It cannot submit data or display success. The operation index records intended destinations for future work. Finance, reports, staff administration, maintenance, hospitality, evidence upload and other indexed business workflows still need scoped interactive clients. Existing fictional Owner workflows remain available for design review only.

No native push transport, external sign-on, verification provider, payment rail, document upload or production entitlement has been activated. The authenticated push stream is injectable. Real device registration, message authenticity and revocation delivery still need platform integration. Property Manager remains independently authenticated through a verified mandate. No new PM sign-in or cross-domain role is implied by these screens.
