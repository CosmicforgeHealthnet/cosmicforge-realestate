# Startup and deployment runbook

## Web

Run in `apps/property-operations/web`. Set `PO_GATEWAY_URL` to an approved gateway origin. Set `OWNESTO_WEB_ORIGIN` to the public frontend origin when a reverse proxy terminates TLS. Use `npm ci`, then `npm run dev -- --port 3105`. For local verification, run `npm run typecheck`, `npm run lint`, `npm run build`, `npx playwright install chromium` and `npm run test:e2e`.

The test command launches a loopback-only fake gateway with fictional records. The normal Next.js entry waits for an approved gateway. Production requires OWNESTO_WEB_ORIGIN, PO_GATEWAY_URL and dedicated PostgreSQL session storage. Provision a separate database through approved infrastructure and apply apps/property-operations/web/db/001_browser_sessions.sql with a migration role. Give the app role SELECT, INSERT, UPDATE and DELETE on ownesto_browser_sessions. Set OWNESTO_SESSION_DATABASE_URL to its server-side PostgreSQL URI. Use verified TLS outside loopback and supply OWNESTO_SESSION_CA as PEM for a private trust root. Provide OWNESTO_SESSION_KEY as 32 random bytes encoded in 64 hex digits through the server secret manager. All workers must share the same secret and table. Never place either credential in a public environment variable or in the client. A coordinated key rotation requires invalidating the old sessions. Expired records cannot be read and are pruned on creation. Check cleanup independently for an idle deployment. The local development command can run without shared storage.

For the signed-gateway browser smoke test, build the web application and provision a disposable PostgreSQL 18 instance as required by the existing process harness. Set `CF_TEST_POSTGRES_URL` to that instance, and set `CF_E2E_PROPERTY_OPERATIONS=1` and `CF_E2E_OWNESTO_BROWSER=1`. Run `go test ./tests/e2e -run '^TestOwnestoBrowserRegistrationRealProcess$' -v -count=1 -timeout=10m` from the repository root. Chromium must already be installed through Playwright. The test starts its own gateway and SMTP or development capture. Use isolated local service configurations and databases.

## Flutter

Run in `apps/property-operations/mobile`. Use Flutter 3.44.2 and `flutter pub get`. Launch using `flutter run --dart-define=PO_GATEWAY_URL=https://gateway.example.invalid` with the approved endpoint substituted. Local tests use `flutter analyze` and `flutter test`. Build a test APK using `flutter build apk --debug` with the same gateway define if available. The existing document picker requires iOS 14.0, which is the configured minimum. The iOS simulator build uses `flutter build ios --simulator --debug` on macOS. No live credentials belong in the repository or a build flag.

For the Android signed-gateway rehearsal, use a dedicated emulator with no user accounts. Build a debug APK with `--target-platform android-x64 --dart-define=PO_GATEWAY_URL=http://127.0.0.1:38091`, set `OWNESTO_ANDROID_TEST_APK` to that file and `OWNESTO_ANDROID_TEST_SERIAL` to the emulator's ADB serial. With the same isolated PostgreSQL harness and consolidated feature settings as the browser rehearsal, run `go test ./tests/e2e -run '^TestOwnestoAndroidSignInRealProcess$' -v -count=1 -timeout=10m`. The test installs the APK, uses ADB reverse to reach its disposable gateway and removes the forwarding rule on teardown.

Browser recovery uses the same server secret across workers with distinct authenticated data. A key rotation invalidates active recovery cookies. Test the trusted-device choice separately from the default session-only option. Loopback OTP fixtures are limited to Go test processes. They must never be enabled in a deployed environment.

## Local interactive review

In apps/property-operations/web run `npm ci` then `npm run review:local`. Open http://127.0.0.1:3105 on the same machine. The development banner identifies the isolated fixture gateway on port 3108. Sign in with ada@example.test and the sample code 123456. Choose Personal, Iroko Estates or Lagoon Homes. The fixture server only models selected actions and responses. Never enter private details or upload real documents. Close with Ctrl+C. The production signed test uses a separate build, PostgreSQL and the real service stack.

For native screenshots from the review widget, set OWNESTO_FLUTTER_EVIDENCE to an existing local directory and run `flutter test test/rental_widget_test.dart` in apps/property-operations/mobile. These renders are independent of simulator evidence.

Use the same screenshot command with test/agreement_widget_test.dart for the pending lease in both themes. The demo tenant Tomi Adebayo is available under Personal → Agreements. The development server returns fixtures only. The Android arm64 and iOS simulator artefacts in the frontend workflow are launch builds. For a connected native test, use an approved PO_GATEWAY_URL build configuration and isolated test account.

Provide approved OWNESTO_PRIVACY_VERSION (up to 40 characters) and OWNESTO_PRIVACY_NOTICE (plain text up to 50,000 characters) to Next runtime and Flutter builds via Dart defines. Keep versions aligned. Missing or invalid settings disable new consent grants. Do not copy test values into deployment.
