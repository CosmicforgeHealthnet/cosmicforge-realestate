# Startup and deployment runbook

## Web

Run in `apps/property-operations/web`. Set `PO_GATEWAY_URL` to an approved gateway origin. Set `OWNESTO_WEB_ORIGIN` to the public frontend origin when a reverse proxy terminates TLS. Use `npm ci`, then `npm run dev -- --port 3105`. For local verification, run `npm run typecheck`, `npm run lint`, `npm run build`, `npx playwright install chromium` and `npm run test:e2e`.

The test command launches a loopback-only fake gateway with fictional records. The normal Next.js entry waits for an approved gateway. Browser sessions are process-local. Shared staging deployment requires an approved gateway, HTTPS and a deployment-grade session store.

## Flutter

Run in `apps/property-operations/mobile`. Use Flutter 3.44.2 and `flutter pub get`. Launch using `flutter run --dart-define=PO_GATEWAY_URL=https://gateway.example.invalid` with the approved endpoint substituted. Local tests use `flutter analyze` and `flutter test`. Build a test APK using `flutter build apk --debug` with the same gateway define if available. The iOS simulator build uses `flutter build ios --simulator --debug` on macOS. No live credentials belong in the repository or a build flag.
