# Accessibility checks

Playwright runs axe-core WCAG A and AA tags including 2.2 on the dark home fixture in Chromium. The scoped scan passed. Focus outlines, labelled controls, text summaries, keyboard-operable actions and reduced-motion styles are present. Agreement consent is required before confirmation.

Pending coverage includes keyboard-only traversal of all modules, 200 and 400 percent zoom, high contrast, Switch Control, TalkBack, VoiceOver and enlarged Flutter text. No whole-product conformance claim.

A Flutter widget test uncovered a progress semantics failure on the mandate chart. Counts are now in the accessible label, while the value retains Flutter's numeric progress semantics. Verified opening the chart with three series. Physical screen-reader testing is pending.

The activity panel provides keyboard day selection, a solid and a dashed series, accessible counts, period and date labels, and a table with per-day task links. The Chromium dark Home fixture passed the automated axe checks. Other modules and native assistive technology still need separate verification.

The dashboard widget test checks semantic labels, 48 logical pixel targets, enlarged text, adaptive layout, light and dark colour schemes and the four navigation destinations. The web guide waits for a mounted visible target before offering focus transfer. Full assistive technology testing remains outstanding.

Help uses a modal browser dialog, scoped keyboard Escape handling, labelled search and filter controls and a live count. WebKit failed the return-focus assertion before explicit opener focus. The corrected test passed on all three engines. Flutter uses a full screen with a close button and scrolling controls. A 320px widget check passed. A screen reader audit is still needed.
