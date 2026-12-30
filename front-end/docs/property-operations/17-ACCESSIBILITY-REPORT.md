# Accessibility

Web includes semantic headings and navigation, skip-to-content, labelled native form controls, visible keyboard focus, stated status labels, chart values in a table, and device-level reduced motion. Flutter includes labelled Material controls, scrollable content, live regions and system text scaling. Runtime palettes use the brand's contrast-tested pairs.

Axe-core found zero violations in 12 scans of web sign-in, registration and device settings at 1,440 × 900 and 390 × 844 in light and dark mode. The local browser fixture also exercises theme persistence and responsive controls. Manual assistive-technology review, authenticated workflows, native text-scaling checks and full WCAG 2.2 AA verification remain open.

The authenticated Chromium quality fixture runs axe-core 4.14.1 against the personal dashboard, personal tool picker, staff dashboard and staff tool picker. Desktop and Pixel 7 emulation passed eight scans for WCAG A and AA rules through 2.2 and horizontal overflow. Separate tests exercised Ctrl K, Enter, Escape, heading focus, pinning and representative-to-staff switching. These checks cover one default appearance and isolated data. They do not certify every screen or native assistive technology.
