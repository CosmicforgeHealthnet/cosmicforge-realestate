<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `229c981080d2d2be2f67bc640e36576459b710c2`.

| Status | Requirements |
|---|---:|
| EQUIVALENT_IMPLEMENTATION_VERIFIED | 3 |
| PASS_VERIFIED | 255 |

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

Commit `229c981080d2d2be2f67bc640e36576459b710c2` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52336869686](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52336869686) | 2 | 31 | success |
| contracts | [52336869597](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52336869597) | 1 | 1 | success |
| security | [52336869737](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52336869737) | 1 | 15 | success |
| images | [52336869602](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52336869602) | 1 | 12 | success |
| structure | [52336869713](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52336869713) | 1 | 1 | success |

Repeated after a failure on this commit: backend: end-to-end (all foundation components as processes), attempt 1, failure; backend: test (gateway/api-gateway), attempt 1, failure.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-platform | 42 | 78 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 34 | 34 | 0 | 0 |
| services/admin-service | 11 | 12 | 0 | 0 |
| services/marketplace-service | 54 | 55 | 0 | 0 |
| services/media-document-service | 29 | 29 | 0 | 0 |
| services/notification-service | 51 | 61 | 0 | 0 |
| services/payment-service | 131 | 242 | 0 | 0 |
| services/professional-services-service | 76 | 93 | 0 | 0 |
| services/property-manager-service | 67 | 67 | 0 | 0 |
| services/property-operations-service | 584 | 762 | 0 | 0 |
| services/vendor-artisan-service | 152 | 197 | 0 | 0 |
| services/verification-service | 37 | 39 | 0 | 0 |
| shared/go | 167 | 170 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:6e377a02d414ae9d8b3bc62db65ad408fe16fa352dcd241b4aee697b8a795385`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:3b8d441b3811fae5786a25981d2bd472016078a9c3e8959cd9ff0b7363c8b291`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:9463dfd51b725077bf76c565179a89136da56af2c846b7119a4d5aaa8adc887a`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:18da30aacb70e902d5fd29cd295856ab57220918333d3b0bf376463962ad7c54`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:ad9c606647ff896a84f140bec280c38cbb8a7569f7d0644bd3100570ff7d6d4c`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:e6ee13cdbb3072e7f271fd98e5633ef4599106c96e1e94784dae8b41bcd92c0b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:f7bd1f88075610e83f0e5ef71a970d5e8820f44f03d9bab0ac5f1c9e4df779df`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:9faed979f4b5fba6784dd9dae76e497ce5f3b3480f9cd260e27593c422ec217b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:4fe8810abd3966cd12bf7634249c1418c80aa3817c54202caa564e82dca06d81`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:597730aa0dea9692d97c44228d55672ddcd0ab2e5d5c4a53740f37cede7ae393`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:c8f9f85aaba4dd7cd66edcfdd9bb90448c7393ed1d4747d633f0ff9c84ed299a`

Problems: none.
