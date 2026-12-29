# Test evidence

| Layer | Result |
|---|---|
| Historical owner prototype baseline | 30 web unit tests passed and one existing dashboard accessible-name assertion failed. Prototype code is preserved. |
| Flutter local baseline and new entry | 61 tests passed on Windows including two new passwordless widget tests and an account-settings loopback gateway test. These are desktop-hosted Flutter tests. |
| Browser | 16 Chromium fixture cases passed across desktop and Pixel 7 emulation, covering theme persistence, invalid OTP, restored session, workspace switching, chart-to-filtered records, property draft submission, blocked listing publication, professional directory and quote submission, maintenance, reservation readback and origin checks. |
| Service integration | Five targeted Go tests passed with isolated PostgreSQL 18 covering unified identity, companies/contact changes, recovery, restrictions and professional work through scoped permissions. |
| Full local Gateway rehearsal | Stopped during Notification startup. The configured development capture file is unsupported on Windows. |
| Android | Local debug packaging and APK signature verification succeeded. Platform installation and account journeys were unexercised. |
| iOS | Windows has no Xcode runtime. macOS CI is configured to compile a simulator build. Device scenarios require additional execution. |

Test fixtures remain isolated from the normal application. Passing service integration tests are not client-to-Gateway acceptance.
