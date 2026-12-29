<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `cc5ff868aa6ffd89ce3eb2d94d8f4d7a79979b6c`.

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

Commit `cc5ff868aa6ffd89ce3eb2d94d8f4d7a79979b6c` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52448499036](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52448499036) | 1 | 31 | success |
| contracts | [52448499056](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52448499056) | 1 | 1 | success |
| security | [52448499039](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52448499039) | 1 | 15 | success |
| images | [52448499090](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52448499090) | 1 | 12 | success |
| structure | [52448499022](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52448499022) | 1 | 1 | success |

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

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:91ce9871a23007d9fa2c12d95aaa3892366d101174178a8e840b0181601b1c7c`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:d4be25efa465c2a0b53e02d7c3ae7cf6ba10f365d788a7b53f3e196af276181e`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:74c4b74b3601f2b0cb016612527e499801badb4d314fec13848c31d57f79d8b8`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:f82aecd3ec4a6f48dd47169999720995bbd2a0a538ed5a21271017a8491435e4`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:03ee5c4f6d1f0656629cc6be346af6cfb690231f02c61b28a20f4db1c6ea1e13`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:937a1d3da05a17cc86451e6ce29623e2272d813a310de8f74d697ef626aa0ccb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:d818edb722f8792a497fac3ef2914b12572b36d0146fe6270e3779774ce66bd0`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:c76054f093a64c0c665705a6493fe5b6552ad42e82e58498c01981a5e46fe65c`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:2ed49475c2056f79ae25a0f8163a299eb1fa6d0b773f3243dfe10fc2352f70e1`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:53b77457564246d8e8805ae790f66df37c82d3d78a6bdacafb573469a1c0fa62`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:dfaa11505dda1117c49e649e55029f9bbb1adfc240fcb18ed6f5ed1303f11b13`

Problems: none.
