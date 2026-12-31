<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `fbe245d7f87d557e2de95f17177797cee52f8ba9`.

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

Commit `fbe245d7f87d557e2de95f17177797cee52f8ba9` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52940210448](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210448) | 1 | 34 | success |
| contracts | [52940210411](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210411) | 1 | 1 | success |
| security | [52940210472](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210472) | 1 | 15 | success |
| images | [52940210425](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210425) | 2 | 12 | success |
| structure | [52940210435](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210435) | 1 | 1 | success |

Repeated after a failure on this commit: images: image (admin-service), attempt 1, failure; images: image digests (deployment input), attempt 1, skipped.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-manager | 50 | 52 | 0 | 0 |
| e2e-ownesto | 2 | 2 | 0 | 0 |
| e2e-platform | 31 | 87 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 35 | 35 | 0 | 0 |
| services/admin-service | 26 | 27 | 0 | 0 |
| services/marketplace-service | 94 | 95 | 0 | 0 |
| services/media-document-service | 36 | 36 | 0 | 0 |
| services/notification-service | 60 | 70 | 0 | 0 |
| services/payment-service | 140 | 251 | 0 | 0 |
| services/professional-services-service | 81 | 101 | 0 | 0 |
| services/property-manager-service | 91 | 100 | 0 | 0 |
| services/property-operations-service | 630 | 793 | 0 | 0 |
| services/vendor-artisan-service | 158 | 203 | 0 | 0 |
| services/verification-service | 54 | 56 | 0 | 0 |
| shared/go | 177 | 200 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:bc2d0e75b93353ec8454a6841ca12c36b5597502a2510c33fbc94c45e7affe9b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:645fe0186bd72032996ca905b925dbbf1847755dbe7693fd6a3c621fe3987768`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:fbaf71a89248d00e35e2e2dd336eb430f8f28ffead38e80d812329cef6435c38`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:82b6eb7d669a18fcc87f6e31400bb1adc3f449cbac4bc7e9282b7ebf4ce370b2`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:699982aa10110aca27776bc747d4a7e5b3d2fafca1a171545de203bbd76c6dd6`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:5861b3436b5b3e09f70cd7b7d5c70a47ce9d746c2e9c6d4cb397df005119956c`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:a92b2a84cd862ee6d6600b80556394a863ece5be62d185f4cf907f49b77027cc`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:21151d5cb92ca20e646b84d26c480142554f142f8a1b392a3a86ca9de697c959`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:fea53f6e704151e6e8889429b7f4ce3fa3a47961775dd54027425fff96cd1a9b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:53e173163a1010316c5e04509749cbdb93a83c4794e4f7871c44fb41a5bf4ac1`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:85f71c8f8433aff8c86bb6f8c764e18ef6e7d4b5b99848d35c9bba6d994b58f9`

Problems: none.
