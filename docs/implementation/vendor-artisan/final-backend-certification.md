# Vendor and Artisan backend certification

## Current candidate

The [requirements matrix](../vendor-artisan-requirements-matrix.md) records 428 reviewed groups across 56 sections, 1,531 source clauses and 43 journeys. The [original V5.0 crosswalk](legacy-v5.md) adds 133 paragraph checks. The release verdict is CI_PENDING until the strict report below passes for this exact revision. That SHA-named report supplies the final verdict, run URLs, artifact hashes and immutable digests without changing the commit under review. No deployment, production promotion or live activation is included.

The candidate uses Provider migrations 1 through 208, Marketplace through 20 and Notification through 17. The [inventory](../vendor-artisan-inventory.json) lists all eleven database owners. Provider exposes 526 public operations on each of its two prefixes and 206 internal operations. There are 98 Provider event schemas, 18 durable consumers and 55 scheduled calls. See the [interface register](api-event-worker-inventory.md) for the exact handlers.

## Original Artisan review

The approved Word source was read locally. Document and paragraph checksums identify the reviewed revision. No copy of the private file is required on a runner. The [fieldwork record](fieldwork-and-renewals.md) covers expiry notices, offline synchronization and inspector findings. The [visit and insurance record](../artisan-daily-planning-and-insurance.md) covers route planning, urgent safety and evidenced work on claims. [Communication and financial scope](../artisan-consent-and-earnings.md) defines mutual consent, response ratings and frozen and disputed amounts. The [notification record](../provider-notifications.md) describes opt-in and retry tests. Live approval and activation remain in the [external register](staging-readiness.md).

## Replacement build cff365a

[The verified revision](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/commit/cff365af2f98a20c48071101e747af94718dc561) built a single `vendor-artisan-service` image and kept the `artisan-service` runtime identity. [Its evidence record](checkpoint-cff365a.json) includes the five workflow URLs, twelve immutable digests, fifteen test log hashes, queue observations and load measurements. All 1,266 top-level tests passed. The 46 process tests matched the complete committed inventory. There were no skipped, failed or duplicate results.

All 43 journeys have passing package-specific checks. The review accepted the rename, original route behavior, unchanged database authority, four contention scenarios and recovery tests. The status in the checkpoint reflects the original review before these results arrived.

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

## Release decision

The strict collector requires every group, journey and V5.0 paragraph to be reviewed and verified. It also checks all five workflows, exactly twelve matching image digests, fifteen passing log sets, four contention scenarios, empty observed backlogs and no skipped, duplicate or failed tests. The evidence report is valid only for the reviewed SHA. A later source or documentation commit needs a fresh report. Keep artifacts outside the checkout.
