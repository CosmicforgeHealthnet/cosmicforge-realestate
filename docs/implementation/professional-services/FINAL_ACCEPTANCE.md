<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Final acceptance

**INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Evidence was recorded at commit `10e36b14f6c2fdacfad152a318969b710e5a6802`.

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

Commit `10e36b14f6c2fdacfad152a318969b710e5a6802` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [53189093590](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093590) | 1 | 35 | success |
| contracts | [53189093601](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093601) | 1 | 2 | success |
| security | [53189093612](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093612) | 1 | 15 | success |
| images | [53189093585](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093585) | 1 | 12 | success |
| structure | [53189093544](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093544) | 1 | 1 | success |

Repeated after a failure on this commit: none.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-manager | 56 | 60 | 0 | 0 |
| e2e-ownesto | 2 | 2 | 0 | 0 |
| e2e-platform | 32 | 98 | 0 | 0 |
| e2e-professional | 6 | 12 | 0 | 0 |
| e2e-provider | 10 | 10 | 0 | 0 |
| gateway/api-gateway | 36 | 36 | 0 | 0 |
| services/admin-service | 26 | 27 | 0 | 0 |
| services/marketplace-service | 98 | 106 | 0 | 0 |
| services/media-document-service | 36 | 36 | 0 | 0 |
| services/notification-service | 60 | 70 | 0 | 0 |
| services/payment-service | 140 | 251 | 0 | 0 |
| services/professional-services-service | 83 | 103 | 0 | 0 |
| services/property-manager-service | 98 | 107 | 0 | 0 |
| services/property-operations-service | 634 | 797 | 0 | 0 |
| services/vendor-artisan-service | 159 | 204 | 0 | 0 |
| services/verification-service | 54 | 56 | 0 | 0 |
| shared/go | 182 | 207 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:4d71f64dedeefaee8443e219952176083bd94762f5b8a04ea5ad1deb7977da67`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:fb8d19f40f369017faea010003933d4f3a96ac752ec081d96088fdfa4970e488`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:1361e681fbbfcb777f8cbfdf1bee8122d9a7cee84b43e037d535e4474a18ab27`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:4f039aef3d1f0a861373514a840c039cbc862476aec0df26cbab72123b996a6b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:95d1951dc4f081e71720fb093786893fdeab46750dd99e507c88412f288c8827`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:65829b96449901325344159dcd97e3fe0d8f710717a96776dde6c97c2179fbce`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:aa8d507e5b60c9c8d3e0a3bfa7a9b9de85017cc03fa937a67990e4ea448e9955`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:c8343795bda7dc97a2b9f4aff8b7ab1c0cda1592bd1b0c1fb2e1c66c30dd6a74`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:a06c2e4eeb17d4ca8ca33cbc1717a4c8cefad65e9933f0a7ee40a557fab0ee4d`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:6eae802245487e1a950eee2e81e6e5840cb57b0af3ebccea651d4bab774c0a95`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:15a61d4bf62bedb83cd2cd2b25884550ebd05b28c97592b6bcb30bf07df0022c`

Problems: none.
