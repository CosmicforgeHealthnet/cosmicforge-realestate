# Device evidence

Flutter 3.44.2, Dart 3.12.2, Windows host. Debug APK installed on Android API 35 emulator. ADB accessibility tree confirmed sign-in and registration controls. See evidence/android-api35-login.png. No physical device or authenticated native session is certified.

[CI build ee94a5d3](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52730464028) built a debug APK and iOS simulator app and ran shared tests. The simulator binary was compiled on macOS, with no simulator launch evidence. Newer commits require separate validation. Local tests include registry privacy, staff invitation, OTP and logout, user isolation and lost-reply recovery. No distribution signing is claimed.

The upload increment passed flutter analyze and 12 local Flutter tests. Seven used a simulated media service covering trusted PUT, rejected host, rejected headers, mismatched readback, quarantine, redirect and sign-out. No camera device or native signed scan journey was exercised.
