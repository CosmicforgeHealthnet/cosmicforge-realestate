# Local and staging runbook

Use the repository Go toolchain, Node 24, Python 3.12, Flutter 3.44.2 and Java 21. From the repository root regenerate the API with `go run ./cmd/apidocgen` inside services/property-manager-service. Return to the root and run `python apps/property-manager/generate.py` and `python docs/implementation/property-manager-frontend/coverage.py`. Check the generated diff.

Web lives in apps/property-manager/web. Run `npm ci`, `npm run build`, `npm run lint`, `npx playwright install` and `npm test`. Export values from .env.example in the process environment. Use `npm start` for the production bundle at http://127.0.0.1:4180. For staging use approved HTTPS origins in PM_GATEWAY and PM_ORIGIN. Keep the node process private behind the ingress. Sessions currently live in one process.

Mobile lives in apps/property-manager/mobile. Run `flutter pub get --enforce-lockfile`, `flutter analyze`, `flutter test`, then `flutter build apk --debug` or `flutter build ios --simulator --debug` on macOS. Supply `--dart-define=PM_GATEWAY=https://<approved-host>` for connected staging builds. Debug emulator traffic uses 10.0.2.2 port 8080. Release credentials must come from the organisation's signing service. Never distribute a debug-key build.

The signed browser suite requires a disposable PostgreSQL cluster in CF_TEST_POSTGRES_URL, CF_E2E_PROPERTY_OPERATIONS=1, CF_E2E_PM_BROWSER=1, local Chromium and a built web app. Run `go test -count=1 -timeout 15m ./tests/e2e -run ^TestPropertyManagerBrowserRealProcess$`. The wider process suite uses `go test -count=1 -timeout 60m ./tests/e2e -run ^TestPMJ`.

Keep releases blocked until all register rows and device evidence are reviewed. Apply migration 00029 before enabling guide writes. Monitor gateway errors, OTP delivery, stale mandate counts, reconciliation age and unknown commands without logging sensitive payloads. Roll back clients first, retain the additive guide schema, then revert service changes through reviewed commits. Preserve command and payment receipts. Do not replay uncertain writes or drop data.

Set PM_MEDIA_ORIGIN on the web server and use --dart-define=PM_MEDIA_ORIGIN=https://your-trusted-upload-host in Flutter. Supply the precise origin used in signed PUT URLs, with no trailing slash. The storage origin must allow the web origin, PUT and required signed headers. Keep service keys server-side.
