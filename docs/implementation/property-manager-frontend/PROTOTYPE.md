# Review the Property Manager prototype

This is an isolated design preview with original building illustrations, five workspace choices, eight example properties and 105 sample records. It uses 198 staged actions in the example records. A preview transition is not evidence that the underlying service accepted a request. No sample transfer, message, signature, permission or approval has an external effect.

## Web

For a visual index, select a section in `Ownesto-Screens.html`. Each section pairs the desktop and phone layouts. More layouts includes the narrow phone, tablet, dark theme, visit details and sign-in. Keep the two HTML files in the same folder so the interactive link works. To regenerate the index, run `node preview/check.mjs` with the preview server running, then `node preview/gallery.mjs` in the web project.

In `apps/property-manager/web` install locked dependencies with `npm ci`. Run `npm run build:preview`, then `npm run prototype` and open [the local preview](http://127.0.0.1:4366). Run `node preview/offline.mjs` after building to package `dist-preview/Ownesto-Manager.html`. This single file includes the fonts, logo, sample data and styles. The preview has no session server. The content security policy blocks network connections. Its entry point is separate from the deployed site.

The responsive preview uses the workspace selector, side navigation on desktop and a bottom bar with More on small screens. Select the avatar to try a different role, sign out, switch theme or reset. Changes last only in the current preview session. Use only sample information. The code shown on the sample sign-in form works only in the preview.

## Flutter

From the repository root run `python apps/property-manager/preview/generate.py --check`. The generator without the check flag updates the Dart data file after edits to `apps/property-manager/preview/scenarios.json`. In `apps/property-manager/mobile`, run `flutter pub get` and `flutter test test/preview_test.dart`. The default production entry point is unchanged.

- Android debug builds use `flutter build apk --debug -t preview/main.dart`. Set the environment variable `PM_PREVIEW_BUILD=1` for this command only. Verify the app ID ends in .preview and the application label is Ownesto Preview before installing.
- On macOS, use `flutter build ios --simulator --debug -t preview/main.dart` for an isolated simulator. Do not install the simulator build over a live login. This is a simulator review package, not an App Store distribution build.

## Suggested review

1. From Overview open the authority notice for Harbour House. Refresh its sample authority, check history, and return to the portfolio.
2. Open a visit in Work. Save it, switch offline, make a local change, then reconnect and review the queued visit.
3. Create a task, inspect its detail, review the proposed change and check the new status. Switch to Company lead to see Team, then Field officer to check navigation restrictions.
4. Review the agreement, quote, service packages, management fees and handover. Review the sample identity and privacy controls. Use the guide to revisit any section.
5. For screenshots of the connected client and its separate fixtures, see [Screen review](SCREEN_REVIEW.html). For actual workflow acceptance see [Journey checkpoint](JOURNEY_CHECKPOINT.md).

## Evidence and limits

The offline HTML opened in Chromium without network access and navigated to Palm Court and its mandate. Chromium checked 23 widths, all 15 sections at desktop and compact sizes, and the task, role and login paths. Automated accessibility scans covered home in both modes and the light portfolio. Flutter widget tests opened the modules at 320, 390 and 820 logical pixels and exercised visit creation, start and role changes.

The prototype uses local illustrative records, simplified decisions and example histories. It does not collect identity evidence, submit a signature, execute a payment or establish live permissions. Live integrations, platform-specific screens and failure paths must retain their own acceptance evidence. The design review and native runtime checks are tracked separately.

All three desktop browser engines passed 23 viewport checks and the navigation and interaction sweep. Firefox stalled during the first rapid sequence of resizes. Waiting for the previous frame before resizing and checking the actual inner width fixed the run. The Android emulator cold-launched the standalone debug application with the preview ID and opened Portfolio. That run caught a Lagos date-label bug. The updated widget test checks the literal city and passed. Flutter analysis was clean.

[Desktop](evidence/prototype-overview-1440.png) · [Tablet](evidence/prototype-overview-820.png) · [Phone](evidence/prototype-overview-390.png) · [Dark](evidence/prototype-overview-dark.png) · [Portfolio](evidence/prototype-portfolio-390.png) · [Sample visit](evidence/prototype-sample-visit.png) · [Finance](evidence/prototype-finance-390.png) · [Practice](evidence/prototype-practice-1440.png)

[Android overview](evidence/prototype-android-home.png) · [Android portfolio](evidence/prototype-android-portfolio.png)

The prototype has a shared set of sample choices for 140 action labels. Some actions share fields and the remaining actions use their checklist and notes. Twelve creation paths use staged transitions. The next-day task test, rejection of an appointment without exposing a signature, and moving sample earnings into pending approval passed on all three engines. No live balances change. The gallery and interactive site both opened offline in Chromium.

Limits include sample-only amounts, sample evidence, an in-memory queue, simulated identity checks, preset calendar dates and a manual guide checklist. A receipt, consent, file upload or role change in this preview has no standing in the connected product. The Android overview and portfolio captures precede the expanded form controls. The [updated Android task editor](evidence/prototype-android-create-task.png) shows the additional controls and vertical spacing after the layout correction. The test APK was signed with a local debug key and verified with apksigner. SHA-256 `98DD2D3A9EB80F48A4F4F208AB7406D973969EDB0BA1091BAE4A801400057B13`.

[iPhone simulator dashboard](evidence/prototype-ios-home.png)

The [first iOS preview run](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53137164241/job/164546528384) passed the simulator preview dashboard and the separate connected sign-in screen recognition step. The [archive](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53137164241/artifacts/18401290569) is a simulator build of the earlier form design. [Updated web gallery build](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53138213808/artifacts/18401760047). GitHub retains these review artifacts for seven days.
