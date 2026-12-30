# Accessibility checks

Playwright runs axe-core WCAG A and AA tags including 2.2 on the dark home fixture in Chromium. The scoped scan passed. Focus outlines, labelled controls, text summaries, keyboard-operable actions and reduced-motion styles are present. Agreement consent is required before confirmation.

Pending coverage includes keyboard-only traversal of all modules, 200 and 400 percent zoom, high contrast, Switch Control, TalkBack, VoiceOver and enlarged Flutter text. No whole-product conformance claim.

A Flutter widget test uncovered a progress semantics failure on the mandate chart. Counts are now in the accessible label, while the value retains Flutter's numeric progress semantics. Verified opening the chart with three series. Physical screen-reader testing is pending.
