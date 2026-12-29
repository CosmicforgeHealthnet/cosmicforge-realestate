<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `b2c8afd75856a8d68d273f4e2af210228f1f2a0a`.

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

Commit `b2c8afd75856a8d68d273f4e2af210228f1f2a0a` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52475090419](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090419) | 1 | 32 | success |
| contracts | [52475090443](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090443) | 1 | 1 | success |
| security | [52475090633](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090633) | 1 | 15 | success |
| images | [52475090448](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090448) | 1 | 12 | success |
| structure | [52475090445](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090445) | 1 | 1 | success |

Repeated after a failure on this commit: none.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-platform | 49 | 98 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 35 | 35 | 0 | 0 |
| services/admin-service | 26 | 27 | 0 | 0 |
| services/marketplace-service | 61 | 62 | 0 | 0 |
| services/media-document-service | 32 | 32 | 0 | 0 |
| services/notification-service | 60 | 70 | 0 | 0 |
| services/payment-service | 139 | 250 | 0 | 0 |
| services/professional-services-service | 79 | 96 | 0 | 0 |
| services/property-manager-service | 71 | 71 | 0 | 0 |
| services/property-operations-service | 602 | 784 | 0 | 0 |
| services/vendor-artisan-service | 157 | 202 | 0 | 0 |
| services/verification-service | 44 | 46 | 0 | 0 |
| shared/go | 174 | 177 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:4bb365d4172a310848865e758147e4ccfaad586712e74f671177c52a2249292e`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:ad3ed0acd4b032631c2c4807b0c26c9204c914ee11b2a583362b70434f053799`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:25fae4d1cd68aeb873af57192dca7575bd83bd524dee18a2983af5d2611a67eb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:ff8f9dafd3c83df70dcf217d3e708bd070318b46d2f8a05e521406b9f6939ea2`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:44c24acfadb76831f19f951ea043d6f9b26118c059669ed88ffd9ae404e906bb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:c30ae520d27821d567f17dae02de9d4f6c28b3392039e8df50253eecf4f02227`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:06c7b054b223794fc978f30e093db9490dc83e57a39e2e7980fec05763bb9f32`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:71df90930bfb8e6bcb49774a1b6a58d61c343fe62634aefde87e899c54f265aa`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:f556243491a9ca04413faab57bc0f5b1870c31e6d561467e1db4277187c38ec3`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:ba8b6802986589b532eeb7fb9700074251f2e07466711563f899020874107f45`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:b72fd7e12aa93d22e9f6516febd6f8f66484241bf68615018219a293caf7da53`

Problems: none.
