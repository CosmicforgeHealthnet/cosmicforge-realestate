# CI/CD workflows

| Workflow | Trigger | Gates |
|---|---|---|
| `structure.yml` | PR, push | Locked service roots exist; no identity service; Postman artifacts are valid JSON |
| `backend.yml` | PR, push | Lint across 14 Go modules, architecture checks, SQL generation parity, the move of the former property databases on PostgreSQL 18, module race tests and three real-process suites, one of which starts the production settings. Each suite has isolated databases and a complete selection check. The required end-to-end status includes every preceding check. |
| `contracts.yml` | PR, push | OpenAPI 3.1 documents valid; JSON Schemas valid against draft 2020-12; Postman JSON valid; production files match staging; monitoring rules match the services and pass their tests |
| `security.yml` | PR, push, weekly | `govulncheck` per module; gitleaks over full git history and working tree; Trivy IaC/Dockerfile misconfiguration scan (HIGH/CRITICAL) |
| `images.yml` | PR, push | Build all eleven components. Pushes publish immutable digests to GHCR; on staging the production settings are checked with them. Verify the `image-digests` artifact against its staging commit before any separately authorized deployment. |
| `acceptance.yml` | Push to staging | Waits for the five workflows above on the same commit, then judges every Professional Services requirement by their logs and digests. Read-only; keeps the answer as an artifact. |
| `promote.yml` | Manual only, production environment approval | **Closed.** It still asks for the twelve images of the old layout and refuses the eleven of today. Opening it is a release decision of the owner. `scripts/ci/production_release.py` prepares the production settings without it. |

Branch model: `development` → `staging` → `main`. Images are tagged by commit SHA and branch;
deployments (`infrastructure/docker/{staging,production}`) reference digests only.

Toolchain pins: Go 1.26.12, staticcheck 2026.2.1, sqlc 1.31.1, govulncheck 1.8.0,
gitleaks 8.28.0, Trivy 0.57.0 (container pinned by digest; no third-party scan action).

Reviewed false positives for secret scanning are listed in `/.gitleaksignore`.
