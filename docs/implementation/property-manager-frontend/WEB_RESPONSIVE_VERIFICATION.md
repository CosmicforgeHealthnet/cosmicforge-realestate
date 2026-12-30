# Browser evidence

Playwright runs a local production build with an HTTP gateway fixture. Each browser checks page width on Home at 320, 360, 375, 390, 414, 430, 479, 480, 481, 600, 767, 768, 769, 820, 1023, 1024, 1025, 1280, 1366, 1439, 1440, 1441, 1536, 1920 and 2560 CSS pixels. Chromium, Firefox and WebKit passed the layout check. The evidence folder contains illustrative fixture screenshots. The real gateway registration harness uses Chromium separately.

This does not establish coverage for every module, landscape, zoom, foldable hinges, real Safari or visual regression thresholds.
