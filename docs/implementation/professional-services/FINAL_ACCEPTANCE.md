<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `232aa7705e3697c1a0a040ed029f3ee322aec1cd`.

| Status | Requirements |
|---|---:|
| EQUIVALENT_IMPLEMENTATION_VERIFIED | 3 |
| PASS_VERIFIED | 330 |

## Open

Nothing inside this repository.

## What this verdict rests on

- The requirement lines in `REQUIREMENTS_TRACEABILITY.md`, each with named tests.
- The recorded results in `TEST_AND_CERTIFICATION_REPORT.md`.
- `MIGRATION_RECONCILIATION.md` for the original records and
  `LOAD_AND_SECURITY_REPORT.md` for load and refusals.

## What it does not say

- Nothing was deployed, and no external provider was activated or called.
  `EXTERNAL_ACTIVATION_REGISTER.md` names each decision that is still needed.
- A document cannot name its own commit. The commit below is the last one before this
  document was written; only documents and the scripts that
  write them changed after it. The answer for the newest
  staging commit is the artifact of the workflow *Professional Services acceptance* on
  that commit.
- Screens, mobile builds and device tests are outside this work.
  `FRONTEND_HANDOFF.md` is the hand-over.
- No legal, title, safety or licence effect is claimed for any record.


## Staging workflows

Commit `232aa7705e3697c1a0a040ed029f3ee322aec1cd` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52440144936](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52440144936) | 1 | 31 | success |
| contracts | [52440144970](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52440144970) | 1 | 1 | success |
| security | [52440144946](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52440144946) | 1 | 15 | success |
| images | [52440144996](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52440144996) | 1 | 12 | success |
| structure | [52440144926](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52440144926) | 1 | 1 | success |

Repeated after a failure on this commit: none.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-platform | 48 | 95 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 35 | 35 | 0 | 0 |
| services/admin-service | 25 | 26 | 0 | 0 |
| services/marketplace-service | 60 | 61 | 0 | 0 |
| services/media-document-service | 31 | 31 | 0 | 0 |
| services/notification-service | 55 | 65 | 0 | 0 |
| services/payment-service | 135 | 246 | 0 | 0 |
| services/professional-services-service | 79 | 96 | 0 | 0 |
| services/property-manager-service | 71 | 71 | 0 | 0 |
| services/property-operations-service | 601 | 781 | 0 | 0 |
| services/vendor-artisan-service | 156 | 201 | 0 | 0 |
| services/verification-service | 39 | 41 | 0 | 0 |
| shared/go | 173 | 176 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:b505101f3fcff18eaad10ef91640566f5af0e07f844f5c16799c98b737d8cf32`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:477e7bfb297dce7db60edaee7cf60cc69be9e9c0d64d9ff8a6feb5e0a4767d36`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:5031c91effc5d8d914c5f95488e704850d0a884a6f8a8a64f5160bc1eb116d0d`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:9097fbc049eddcb0b19b737f0b402e70156453d0c2f40417e1e71b784279507b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:ef3982da7f496688393dff38e26e73d906a8ef628704fc2fe49c2b3787226cf7`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:1c55dec4610dc6423b558b735f696861e196102d57071a87cc94776fac9fbfcd`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:f733f4b12dac5fc81bc00f67b2b878b66dbc5118456177a818fd975af69c377f`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:78e719fd8f8f9dbe98fe61a0e51247e724e2db7650ea70fa7328086167ff0f29`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:a1b01e82a06971302b0ed69bfc5aa3125c850b5176adef9b3b9a3d332337d245`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:69f01cc1d6e22397aa30ce7430abd1783252a1d2c4e326589f415bf8136d209a`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:9e04b88972a84ef45abe6a3f3745ccea39bd58d480bd054d05745f151720ac6b`

Problems: none.
