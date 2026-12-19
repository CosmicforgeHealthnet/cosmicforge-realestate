# Vendor and Artisan backend certification

**Verdict  PARTIAL**

The recorded evidence covers development checkpoints. A release must have a single staging SHA with all internal requirements and journeys accepted and all five gates successful. No release, host change or activation is recorded here.

## Pre-cutover checkpoint 113a917

The [evidence record](checkpoint-113a917.json) covers [113a917](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/113a9179ca63a4601b479d9666f3cdc0f34153c4). All five workflows passed. GitHub reported 1,262 passing top-level tests, including 45 process tests. The fifteen log hashes, twelve image digests, load measurements and per-service outbox observations are recorded with their workflow URLs. No skipped or failed tests or outstanding observed deliveries were reported.

The compatibility gate covered the populated version 4 to 204 upgrade, database restore, replay, original issuer, both gateway aliases and signed cross-service reads. This revision still used the original Provider module and image. The source and image replacement needs separate validation on its own commit.

## Staging checkpoint 33e340a

The [checkpoint record](checkpoint-33e340a.json) binds the twelve image digests and fifteen test log hashes to [33e340a](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/33e340a475f67950d0f62b86d75c09f672c9da3e). All 1,167 top-level tests passed, including 44 process tests. The hosted Provider suite covered populated upgrade, restore and replay, Owner event consumption, routing through both prefixes and downstream work. Architecture, Backend, Security and Images passed.

Contracts failed because the generated Property Manager API inventory was stale. Commit 0f52f13 regenerated it. The [Contracts run for 566dee4](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50437872041) passed. This does not change the result for 33e340a. Rental and role-pause contention were added after this checkpoint.

## Staging checkpoint 8a66df0

All five workflows succeeded on [8a66df0](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/8a66df09eb62d5fc571a3f3b4b95f2cd744e9f5e). The [checkpoint record](checkpoint-8a66df0.json) covers all 12 immutable image references and 15 test artifact hashes. The 1,136 passing top-level tests include 44 process tests and the separately tagged carrier isolation test. Every test mapped in that revision had a matching result in its package. The reported outbox observations showed no pending or dead entries.

The reviewed matrix at that revision accepted 241 of 428 groups and 29 of 43 journeys. The remaining 201 rows still needed implementation or acceptance work. These results apply only to that revision.

## Staging checkpoint ce45664

All five workflows succeeded on [ce45664](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/ce45664af9fc18f1cf8e1c66e93c876947bf1629). The [checkpoint record](checkpoint-ce45664.json) contains the five run URLs, 12 image digests, the manifest checksum, 15 test artifact hashes, 44 process results, reported queue counts and contention measurements. The two process suites ran complementary groups of 7 and 37 tests. Across all packages 1,115 top-level tests passed. No top-level result was skipped or failed.

The reviewed matrix at that revision accepted 187 of 428 groups and 24 of 43 journeys. The carrier isolation test required a separate build tag. Four transport groups had no CI result for that specific test. The next workflow retains the ordinary build and runs the isolated transport test separately. The six deployment checks use the staging configuration checker with the matching commit and manifest. They do not represent six additional Go tests.

## Review evidence

- The [specification](../../specifications/vendor-artisan-master-backend-v1.1.md) defines 56 sections. The [working matrix](../vendor-artisan-requirements-matrix.json) and [clause index](acceptance-clauses.json) record source text, mapped files and tests. The [current counts](../vendor-artisan-inventory.json) are regenerated with the implementation.
- The [process record](cross-service-certification.md) distinguishes joined tests, earlier isolated runs and checks with signed doubles. The [load report](load-results.md) lists measured contention. The [migration guide](migration-and-rollback.md) identifies the restored records. Review incomplete journeys in the [human report](../vendor-artisan-requirements-matrix.md).
- [Service ownership](../../adr/0014-vendor-artisan-service-boundary.md), [transferred responsibilities](transfer-register.md), [compatibility](../../architecture/VENDOR_ARTISAN_COMPATIBILITY.md), [database definitions](database-catalogue.md), [interfaces](api-event-worker-inventory.md), [transitions](state-machines.md), [privacy](security-and-privacy.md) and [money](financial-policies.md) define the operating boundary.
- The [staging review](staging-readiness.md) separates external decisions from internal tests. Live credentials, commercial values, deployment and production promotion remain outside this build.

## Reproducible candidate report

From a clean checkout with a read-only GitHub CLI session, run the following against the intended staging commit. Choose a protected evidence directory outside the checkout.

```sh
sha=$(git rev-parse HEAD)
python scripts/ci/provider-evidence.py "$sha" "$EVIDENCE_DIRECTORY" --require-complete
```

The [collector](../../../scripts/ci/provider-evidence.py) checks push runs for Backend, Contracts, Security, Images and Architecture structure. It verifies the manifest header, compares the digest names with the committed Compose configuration and checks the catalogue checksum. It records run URLs, attempts and conclusions, the manifest checksum, twelve immutable digests and package-specific named test results from Backend artifacts when available. Preserve the resulting SHA-named Markdown summary, JSON and digest manifest with the release record. Generating evidence outside the checkout keeps the revision unchanged.

## Conditions still open

Review each incomplete group and journey, including source authority, disputed financial outcomes, branch and role isolation, field access during outages and complete project handover. Reconcile all unexpected queue entries and failures. Verify every required scenario on the final revision. Confirm alias and issuer compatibility before any service rename. No test outcome from a different SHA can replace a final failure or missing result. A green build by itself leaves open requirements unresolved.
