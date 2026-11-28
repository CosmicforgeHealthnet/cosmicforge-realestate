# Property Manager — implementation progress

Plan: `property-manager-workstream-plan.md` · Matrix: `property-manager-requirements-matrix.md` (JSON source of truth)
Start SHA: `b79a7d8` (staging)

| Date | Workstream | Step | SHA | Tests run | Result / open items |
|---|---|---|---|---|---|
| 2026-11-28 | PM-01 | Spec (with Amendment A1: passwordless email + code), plan, 154-row requirements matrix and renderer | `658830c` | `render_pm_requirements_matrix.py --check` | Documentation only; no code change |
| 2026-11-28 | PM-01 | Restructure into `internal/{app,api,identity,delegation,apidoc}`; Go route registry and contract generator replace the Python generator for PM | (this commit) | PM integration + apidoc tests; Owner apidoc test; all contract generator checks; OpenAPI/JSON Schema validation; staticcheck; architecture check | No behaviour change. Contract meaning unchanged except documentation fixes: authorization `capability` query param, accept/decline request bodies, internal status schema, `_Internal` Postman folder |
