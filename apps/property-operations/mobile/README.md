# CosmicForge Property Operations mobile

Run Flutter from this directory. The checked-in Android and iOS targets use the Owner package by relative path for the shared design tokens, typefaces and separate visual review. The mobile app needs the existing repository layout. Leave the Owner app unchanged.

## Configure and check

Use Flutter 3.44.2 with Dart 3.12.2 and the locked dependencies. If the required Flutter packages are cached locally, the following commands resolve and check the app without contacting a backend.

```sh
flutter --no-version-check pub get --offline
dart format --output=none --set-exit-if-changed lib test tool
flutter --no-version-check analyze --no-pub
flutter --no-version-check test --no-pub --concurrency=1
python -X utf8 tool/map_screens.py --check
```

`tool/map_screens.py` rebuilds the public screen index from the pinned contract ledger in the repository. It fails on new presentation groups, ambiguous routes and missing mapped operations. Regenerate without `--check` only after reviewing a ledger change.

## Entry points

The normal entry point requires a public gateway origin. Supply a test origin without an API suffix, fragment, credentials or query. The placeholder below is deliberately unreachable.

```sh
flutter run --dart-define=PO_GATEWAY_URL=https://gateway.example.invalid
```

The regular target never falls back to fixtures. Omitting the origin displays a configuration error on submission. Release mode requires HTTPS. Debug clients permit HTTP loopback for local rehearsals. Device network policy may still require HTTPS. Never package tokens or credentials as Dart defines.

For the fictional Owner design review, use a separate debug run.

```sh
flutter run --debug -t lib/main_review.dart
```

This entry has a DEMO banner and rejects non-debug builds. The regular entry does not load the review repository. Keep source proof, canonical bearer and mock record identifiers separate.

## Isolated signed gateway rehearsal

From the repository root, an optional process test builds and launches the local API, worker, gateway, PostgreSQL, Redis and NATS fixture. Install Go, Python with `cryptography`, PostgreSQL 18 tools, `redis-server` and Flutter first. Use a disposable machine-local environment with sufficient memory for serial toolchain runs. The runner resolves no Flutter dependencies and requires the offline setup above.

```sh
python -B -X utf8 scripts/operations/property_operations/mobile_gateway_fixture.py --pg-bin "<PostgreSQL 18 bin directory>"
```

The script generates private test credentials, registers a Business account on the loopback gateway, enrolls TOTP and supplies a recovery code to the Flutter test. It prepares synthetic canonical account, workspace and property grants and a distinct Business inventory node in the disposable database. To check authorization, the fixture suspends and restores one generated staff membership while the same Flutter session requests the mapped property. The test target `tool/local_gateway_test.dart` consumes only disposable inputs and refuses non-loopback hosts. The script does not use external Verification, notifications, customer data or registered devices. UI review and independent proof of verification-provider integration are separate.

## Optional Owner rehearsal

Run separately from the Business fixture. This target adds the repository Notification migrations, API and worker, a second private broker and an in-memory SMTP recipient bound to loopback. It accepts a single reserved test address and cannot relay email. No live credentials are needed. It follows the Windows capture strategy used in `tests/e2e/smtp_capture_test.go`.

```sh
python -B -X utf8 scripts/operations/property_operations/owner_mobile_fixture.py --pg-bin "<PostgreSQL 18 bin directory>"
```

The runner verifies an email challenge through the local recipient, steps up with the temporary password and enrolls TOTP through the original Owner routes. The Flutter client must complete a fresh MFA challenge with an issued recovery code, explicitly create a canonical account, receive zero workspace memberships, rotate the token and lose access on logout. The Owner fixture makes no direct inserts of accounts or grants. This target exercises local delivery only. It cannot certify external email, phone delivery, identity verification or ownership.

## Optional invited staff rehearsal

Run this target separately after the same offline setup. It adds a local Verification API and its own temporary database to the Business and Notification processes. Allow several minutes for serial builds and Gateway request pacing.

```sh
python -B -X utf8 scripts/operations/property_operations/staff_mobile_fixture.py --pg-bin "<PostgreSQL 18 bin directory>"
```

An organisation representative invites a new employee. The private SMTP recipient accepts only that fixture’s address. The Flutter test uses the real invitation, enrolls an authenticator and signs in with an issued recovery code. Staff cannot establish the organisation workspace. Admission as staff requires the representative to create it first. Suspension must immediately block the active session’s property requests and workspace selection.

Pass `--multiple-companies` to extend this rehearsal with a second representative, an existing-account invitation and a branch reader. Both representatives establish their own verified workspaces. Independent employee logins check sibling and foreign branch denials, denied branch creation, company-bound lists and selection, isolated suspension and logout. Allow time for the Gateway’s shared loopback authentication limit.

The only injected decision is a temporary verified status on the matching Business verification case. Both Business and Property Operations still require the signed Verification API. The fixture does not test external delivery, evidence review or approval by a real verification provider.

## Optional linked-account rehearsal

```sh
python -B -X utf8 scripts/operations/property_operations/linked_mobile_fixture.py --pg-bin "<PostgreSQL 18 bin directory>"
```

This separate target registers an Owner and a Business representative. It uses a local SMTP recipient, a submitted identity fixture and two temporary verification decisions. The Flutter test exercises fresh login, consent, proof replay denial, explicit personal and Business workspace adoption, role-specific switching, refresh and logout. It checks that both origins use a single account without automatic property authority.

See the [handoff](../../../docs/implementation/property-operations-consolidation/frontend-handoff.md) and [request map](../../../docs/implementation/property-operations-consolidation/screen-api-permission-matrix.md) for role, origin, verification and error handling details.
