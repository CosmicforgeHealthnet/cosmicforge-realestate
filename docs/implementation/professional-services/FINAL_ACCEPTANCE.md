<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `4fd53f81be7641ecc2b0c2e4ec461d45f41eaafa`.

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

Commit `4fd53f81be7641ecc2b0c2e4ec461d45f41eaafa` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52430729308](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729308) | 1 | 31 | success |
| contracts | [52430729257](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729257) | 1 | 1 | success |
| security | [52430729242](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729242) | 1 | 15 | success |
| images | [52430729302](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729302) | 1 | 12 | success |
| structure | [52430729272](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729272) | 1 | 1 | success |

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
| services/property-operations-service | 596 | 776 | 0 | 0 |
| services/vendor-artisan-service | 156 | 201 | 0 | 0 |
| services/verification-service | 39 | 41 | 0 | 0 |
| shared/go | 173 | 176 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:5b34ca863c23b30741a50c518d8446f0f98a491e5070623b36c9bab174d2646a`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:a239e0f324071f059d45ee323365c9e47080e42aa28fd99dedfe219b63844376`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:1b33f7d15489aea5fb59d43017bc86c4a4b6d8b3152980628aa6bf23d0d4e020`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:6d255272bb23d8e5afb6c46f6deb28ec537b70b9f62035c68f4a683a53bcfc8a`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:e17d4d7eb5c73e16def4ef4284e1724cdc88baed8f67256641e1afd724f46518`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:846a0d56115bdcf3f82eb7e1f1204111ef5135cdf50baa7a23962473ad416ddd`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:84d11ac86366f6269f1927c0f4b4aceae439136e1c89f3a71dfbc167b8f35dfb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:76a8731f9f85421693948df0be48a1fde8d238ad18993b40ff4abf17c2f5425d`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:5a5bc3b6462c28c894e929bc2bbf62922794a9a315cd18a51119c720223b0325`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:eb82e5755dcb9cfc004828537a88c3a2c7a1467c62ccdc088d8f6b6c04827582`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:00db941aed93d96226b1b3cbd5626150a9834527ce313376e03a6194c565f162`

Problems: none.
