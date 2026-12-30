# Delivery checkpoint

Baseline ed700c3d193c36700dd87d6d9a4df7debf3a7102. Work runs from an isolated checkout on pm-delivery tracking staging. Commits 77d5a8a9, 81ad0507, c3280257 and e4c7c7ec added the audit, handler and contract changes, guide service and inventory sync respectively.

First application increment includes a browser session server, React web client, Flutter native clients and contract generators. Run coverage.py and apps/property-manager/generate.py from the root after contract changes. "Referenced" in CSV files only means an operation appears in the application source. No complete workflow credit is inferred. The signed gateway browser test requires CF_E2E_PM_BROWSER=1 and consolidated Property Operations. The screenshot folder contains Chromium fixture data and an Android emulator sign-in screen.

Outstanding work is tracked in REQUIREMENTS_REGISTER.md, API_COVERAGE_MATRIX.csv and DELEGATED_ACTION_COVERAGE.csv. Prioritise gateway registration, source authority transitions, agreement terms, published setup, scoped dashboards, staff grants, offline evidence and readback. Do not release.
