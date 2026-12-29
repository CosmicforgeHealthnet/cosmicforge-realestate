# Startup and deployment runbook

## Web

Run in `apps/property-operations/web`. Set `PO_GATEWAY_URL` to an approved gateway origin. Set `OWNESTO_WEB_ORIGIN` to the public frontend origin when a reverse proxy terminates TLS. Use `npm ci`, then `npm run dev -- --port 3105`. For local verification, run `npm run typecheck`, `npm run lint`, `npm run build`, `npx playwright install chromium` and `npm run test:e2e`.

The test command launches a loopback-only fake gateway with fictional records. The normal Next.js entry waits for an approved gateway. Browser sessions are process-local. Shared staging deployment requires an approved gateway, HTTPS and a deployment-grade session store.

For the signed-gateway browser smoke test, build the web application and provision a disposable PostgreSQL 18 instance as required by the existing process harness. Set `CF_TEST_POSTGRES_URL` to that instance, and set `CF_E2E_PROPERTY_OPERATIONS=1` and `CF_E2E_OWNESTO_BROWSER=1`. Run `go test ./tests/e2e -run '^TestOwnestoBrowserRegistrationRealProcess$' -v -count=1 -timeout=10m` from the repository root. Chromium must already be installed through Playwright. The test starts its own gateway and SMTP or development capture. Use isolated local service configurations and databases.

## Flutter

Run in `apps/property-operations/mobile`. Use Flutter 3.44.2 and `flutter pub get`. Launch using `flutter run --dart-define=PO_GATEWAY_URL=https://gateway.example.invalid` with the approved endpoint substituted. Local tests use `flutter analyze` and `flutter test`. Build a test APK using `flutter build apk --debug` with the same gateway define if available. The existing document picker requires iOS 14.0, which is the configured minimum. The iOS simulator build uses `flutter build ios --simulator --debug` on macOS. No live credentials belong in the repository or a build flag.
