# Ownesto Property Manager
Use Flutter 3.44.2 and Dart 3.12.2. Run `flutter pub get --enforce-lockfile`, `flutter analyze` and `flutter test`. Use `flutter run --dart-define=PM_GATEWAY=https://<approved-gateway-host>` for a connected run. The Android emulator debug build defaults to host loopback port 8080. Release builds require HTTPS. No signing material belongs in this project.

See [the runbook](../../../docs/implementation/property-manager-frontend/DEPLOYMENT_RUNBOOK.md) for environments and verification gaps.
