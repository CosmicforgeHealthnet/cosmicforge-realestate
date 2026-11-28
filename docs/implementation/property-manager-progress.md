# Property Manager — implementation progress

Plan: `property-manager-workstream-plan.md` · Matrix: `property-manager-requirements-matrix.md` (JSON source of truth)
Start SHA: `b79a7d8` (staging)

| Date | Workstream | Step | SHA | Tests run | Result / open items |
|---|---|---|---|---|---|
| 2026-11-28 | PM-01 | Spec (with Amendment A1: passwordless email + code), plan, 154-row requirements matrix and renderer | `658830c` | `render_pm_requirements_matrix.py --check` | Documentation only; no code change |
| 2026-11-28 | PM-01 | Restructure into `internal/{app,api,identity,delegation,apidoc}`; Go route registry and contract generator replace the Python generator for PM | `4af53e0` | PM integration + apidoc tests; Owner apidoc test; all contract generator checks; OpenAPI/JSON Schema validation; staticcheck; architecture check | No behaviour change. CI: Architecture, Contracts, Security, Images green. Contract meaning unchanged except documentation fixes: authorization `capability` query param, accept/decline request bodies, internal status schema, `_Internal` Postman folder |
| 2026-11-28 | PM-01 | Passwordless sign-in (email + code), sessions/devices/step-up/email change, security log (00004); Notification delivery; Verification licence + new INSURANCE_COVER type; PM verification references (00005); domainkit `ExternalRoutes` opt-out; e2e PM sign-up through real notification-service | (this commit) | PM: 11 integration tests + apidoc; verification-service suite; domainkit + artisan/professional/admin/marketplace suites; e2e `TestOwnerConsumedFamiliesLiveAcrossRealProducers` (local, non-race) | `TestCrossServiceCertificationFlows` cannot start locally (one of ~20 processes not ready in 30 s); the untouched baseline `b79a7d8` fails identically on this machine, so it is a local environment limit; certified by the CI e2e job. Open: KYB/staff (PM-02), capacity policy (PM-02/03) |
