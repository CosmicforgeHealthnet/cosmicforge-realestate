# Ownesto mobile

The normal Flutter entry point supports Android and iOS, using the canonical Property Operations account and workspace APIs. Run from this directory using Flutter 3.44.2 and Dart 3.12.2.

```sh
flutter pub get
flutter analyze --no-pub
flutter test --no-pub
flutter run --dart-define=PO_GATEWAY_URL=https://gateway.example.invalid
```

Replace the example origin with the approved gateway. Supply only the scheme, host and optional port. Release builds require HTTPS. Loopback HTTP is supported for local debug rehearsals when device networking permits it. The APK uses the same define when a gateway is available.

`lib/main_review.dart` remains a separate debug-only reference with fictional owner data. It is not the normal app entry.

```sh
flutter run --debug -t lib/main_review.dart
```

For a signed local Gateway and backend rehearsal, start from the repository root with `scripts/operations/property_operations/sign_in_fixture.py`. It can hold the environment open using `--hold`. Use a Unix-compatible local environment for the Notification development capture file. See the [startup runbook](../../../front-end/docs/property-operations/20-FRONTEND-DEPLOYMENT-RUNBOOK.md) and [verification evidence](../../../front-end/docs/property-operations/19-TEST-EVIDENCE.md).
