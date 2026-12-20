# Provider evidence for the Property Operations candidate

## Which revision can pass

This is an opt-in evidence profile. The default collector and promotion workflow keep the existing staging rules. The deployed topology has not changed. The reviewed staging source now selects eleven images and ten database owners. Mixed discovery and the disabled topology proposal both fail the candidate profile. A successful offline source check alone cannot certify a build or authorize handover.

After a reviewed final staging push exists, use a checkout with that exact revision and its full Git history. The following read-only collection command requires access to the matching staging push runs. No hosted collection was performed for this local rehearsal.

```sh
python scripts/ci/provider-evidence.py "$STAGING_SHA" "$OUTPUT" --profile property-operations
```

The collector always requires complete evidence in this mode. It writes under `$OUTPUT/property-operations/`, separately from the legacy report. A failed manifest or topology check aborts collection. Never pass a candidate report to promotion. These controls do not establish deployment approval or live provider readiness.

## Source and artifact checks

* All five runs must be successful staging push runs for one full lowercase SHA in the configured repository. The Images manifest and Backend logs come from the corresponding run IDs. The digest artifact must begin with the exact staging SHA. No code from the reviewed archive executes. The local collector, candidate rules and staging checker must match the reviewed Git blobs.
* Only the committed Compose file, ownership document, environment examples, broker configuration and workflow matrices count. The proposal JSON has no role in release validation. The checker requires the exact eleven component names, ten database owners, ten matching workers, no residual Owner or Business runtime and active combined origin routing. Separate historical broker principals remain necessary. Gateway aliases, catalogue dependency and digest, staging isolation, internal endpoints and disabled payment and notification providers remain mandatory.
* The Backend test matrix must contain the Gateway, `shared/go` and all ten service modules exactly once. Its ordering on that SHA determines artifact numbers 0 through 11. Both `backend-tests-e2e-platform` and `backend-tests-e2e-provider` must contain the complete matching process inventory and the correct disjoint subset of passing results. The collector records hashes for all 14 result logs and both inventories. It rejects missing logs, unexpected artifacts, package substitutions, duplicate tests, named skips, failed or incomplete runs and unmatched observations. A Go package containing no test files can never satisfy a required passing test.
* Both main process jobs must select the consolidated fixture via `CF_E2E_PROPERTY_OPERATIONS: "1"` at job level without step overrides. An extra `property-operations-candidate.jsonl` containing three rehearsed cases alongside ordinary legacy results fails this profile. A future change to make consolidated startup unconditional will require equivalent evidence in the reviewed checker. The sole permitted repeated package invocation is Vendor's tagged `TestCarrierFixtureIsolation` after the untagged suite. It has to pass exactly once.
* The pre-consolidation revision `12ede77a2df4c784309bd038a1b513e91fbe387f` fixes the original 428 requirements, 43 journeys, 133 V5.0 row IDs and 34 mapped test declarations. The pinned fingerprints hash sorted identifiers with an LF separator and no terminal LF. Declaration identities use the mapped source path followed by `#` and the test name. Matrix status, source hash, named checks, stock, crew, rental and role-pause contention and outbox observations remain mandatory.

## Retained tests

Both packages must be under the **one** `services/property-operations-service` result artifact. The relative test file path and declaration name are preserved.

| Original path prefix | Retained prefix | Mapped declarations | Intact files |
| --- | --- | ---: | ---: |
| `services/individual-owner-service/tests/integration/` | `services/property-operations-service/origins/owner/tests/integration/` | 19 | 12 |
| `services/business-operations-service/tests/integration/` | `services/property-operations-service/origins/business/tests/integration/` | 15 | 6 |

The collector reads the original mapping at the reviewed SHA, looks for the named declaration in the retained Go file on that revision, and requires a passing result from the corresponding Go package. Same-name passes in a legacy module or another package cannot substitute. The JSON preserves original and retained paths.

The two `verify_port.py` checks invoke [the pinned verifier](../../../services/property-operations-service/origins/verify_provider_tests.py). It reads the baseline archive and [fixture selection](../../../services/property-operations-service/origins/provider-tests.v1.json). All 18 original files retain their complete tests, including three extra tests beyond the 34 mapped declarations. Only package import paths and the additional two directory levels for repository contract reads change in the intact files. Separate fixtures extract named helpers with required imports and preserve their source bodies except for the database setup and Owner pool binding.

[The test database helper](../../../services/property-operations-service/internal/originfixture/database.go) creates a disposable database for every test. It migrates the retained chain in its sole configured search path, checks the effective schema and origin-local Goose history and rejects a public history. Owner uses the hosted pool constructor. The Business harness uses the original domain HTTP setup against its own fixture pool. The migration and process rehearsals remain responsible for combined host startup, other schema coexistence and canonical workspace checks.

## Reproduction

Run these checks at repository root with the pre-consolidation commit available locally. The first three commands require no database or hosted API.

```sh
python scripts/ci/test_provider_evidence.py
python services/property-operations-service/origins/owner/verify_port.py
python services/property-operations-service/origins/business/verify_port.py
cd services/property-operations-service
export CF_REQUIRE_INTEGRATION=1 GOWORK=off GOMAXPROCS=1 GOFLAGS=-p=1 GOMEMLIMIT=320MiB
go test -count=1 -timeout=180s -v ./origins/owner/tests/integration
go test -count=1 -timeout=180s -v ./origins/business/tests/integration
```

Use a dedicated local PostgreSQL administrator test URL in `CF_TEST_POSTGRES_URL` for the final command. The fixtures use synthetic events and service doubles. The offline evidence unit tests create synthetic log records and never publish them.

## Retained assignment lock and local regression results

The retained Owner command and maintenance spend guards lock the assignment by its unchanged ID. Both use `FOR NO KEY UPDATE` on that row. The two guards still exclude competing assignment writers and each other. Approval consumption still takes its independent row lock. While a rejected command's outer transaction unwinds, the independent denial receipt can now acquire its foreign-key reference lock. The old stronger assignment lock could block the independent insert while the outer transaction was waiting for it. The Owner verifier accepts exactly one such substitution in each of `manager_commands.go` and `maintenance.go`. Neither legacy runtime was modified.

On 20 December 2026 the Windows working tree passed both commands above in order against a single disposable PostgreSQL 18 instance from [the sandbox](../../../scripts/operations/property_operations/sandbox.py). It ran on loopback port 55492 with an ephemeral SCRAM secret, 24 connections, 24 MB shared buffers, JIT and parallel gather disabled, UTC and isolated databases per test. The test URL was `postgres://po_rehearsal@127.0.0.1:55492/postgres?sslmode=disable` with the password supplied only by the sandbox environment. The Owner test pool used its original 20-connection limit. The sandbox stopped and the port was closed after the tests.

* Owner passed 21 top-level tests, including `TestOwnerManagedSupply` (1.99 s) and the additional `TestOriginSupplyAtomicity` (1.91 s). The latter submitted and replayed the same over-limit command. Both attempts returned 403 with a readable denial and an unused approval. Two concurrent purchases of 70,000 minor units under a 110,000 period cap produced one 201 and one 403. The database held one committed order with its used approval, two denied commands and two still-approved requests.
* Business passed 17 top-level tests in 102.427 s. The combined 38 include the 34 mapped names, three other original tests in the same files and the new atomicity regression. The run required both processes to exit successfully with those exact counts and no skipped tests or subtests.

These local checks ran without the race detector. The runner streamed verbose output and did not retain the raw logs, so no original log SHA-256 is available. The final gate still needs the complete race-enabled Property Operations module log on the exact staging revision and its associated digest. Local checks supply no release authorization.

## Provider upgrade and recovery rehearsal

Five Provider service tests passed against disposable PostgreSQL and JetStream in 40.416 seconds. `TestProviderDatabaseCatalogue` counted 319 application tables, 71 views, 871 indexes, 653 foreign keys and 912 check constraints at migration 208. `TestProviderUpgradePreservesLegacyArtisanIdentity` passed upgrade, refresh with the original identity, restore and replay. The other passing checks recovered Owner work over JetStream, verified the Provider route authentication boundary and reconciled bounded outbox replay. The capture has SHA-256 `d644d939acabd1cbaea5156dba66299be38c1f7ec0c4e0264032eabbf20457a4`. These package tests complement the consolidated real-process checks.

### Provider origin recovery and event ordering

`TestProviderOriginRecoveryAcrossRestore` ran the Provider worker and consumer logic over real PostgreSQL and JetStream. It upgraded a populated V4 fixture through migration 208, performed a PostgreSQL dump and restore, and restarted the broker with its stored streams and durable consumers. Both origin consumers retained one pending message and acknowledgement floor 1 before restart. The run published the three original pending outbox IDs once each, then delivered late and duplicate messages beyond the broker deduplication window. Each consumer reached acknowledgement floor 5. Six unique receipts accounted for ten deliveries, with no pending or dead records.

`TestBusinessWorkOutcomeBeforeCreation` delivered a Business assignment cancellation and quote withdrawal before their creation events. The consumer requested redelivery without committing premature inbox receipts, then applied the transitions after the original requests arrived. The same test checked stale cancellation, crossed authority and signed quote acceptance and rejection. Existing scope and payment readback gates continued to apply.

Six focused checks passed together on PostgreSQL 18 and JetStream. The four others were `TestPropertyOperationsProviderAuthority`, `TestArtisanWorkLifecycleReportsToBusinessBeforeLocalCommit`, `TestAssignmentReportTimeoutReadback` and `TestProviderConsumerQuarantine`. The raw JSONL SHA-256 is `09c872d76b284e9db578ba6455b276084379da1fb4b15f83d4146d3334cbbfc4`. The earlier recovery and retained identity upgrade run has raw SHA-256 `ae90d1fca9e584a7e53f0bf6873e4fc2776a6748e4a31b3abb59e198e6cca394`. The signed creation and outcome checks use synthetic source messages. The consolidated owning-process crash and replay evidence remains in the [compatibility rehearsal](process-compatibility-rehearsal.md).

### Provider account identity after restore

`TestProviderUpgradePreservesLegacyArtisanIdentity` passed in 16.94 seconds, including the 5.88-second restore and replay subtest. It verified the original V4 access token and the restored refresh token's new access JWT against the pre-upgrade signing key. Issuer `artisan-service`, actor domain `artisan`, original Provider account ID and original session ID matched. The access token ID rotated and the original session still read back through the signed `/me` route. The test retained all 1,455 mapped nodes. The raw log SHA-256 is `ee1ed22fd1250d267b6d711e904e92cd2e2eecc442b9b7c4dbc25d02ba9a9fe7`.

`TestVendorArtisanAliasDelegation` passed for both current and compatibility prefixes. The gateway retained the exact Provider actor, account, session and organisation. Raw log SHA-256 `7602476818a387c202e32e01159c69b0c2ddd26cc32192a804a7c5f18370abd4`. Existing real-process runs verify independent Vendor and Artisan grants on both prefixes and signed source operations. The combined fixture retains `artisan_db` as a separate database owner, and the restore test above preserves the original outbox IDs.

### Provider return replay and paid source order recovery

`TestElectronicPOS` exercised the same sale and return keys through both signed Provider route prefixes. Original and replay receipts matched in both directions. The original fixture covered duplicate POS import, credit, one independently approved protected refund allocation, one restock and later reversal, with the original refund references. `TestMultiSellerCommitments` confirmed that withdrawal keeps existing warranty obligations and protected replacements available. Both passed on disposable PostgreSQL without skips. The local JSONL SHA-256 is `67cd8da8f19a821ba700b79407a1b61e2d05b7e78532edba9efc2b34aa8f63ee`.

The opt-in `offline.py rehearse --paid-supply` checked a 413-row disposable migration with two resolved interrupted batches and no repeated data copies. The original Owner order, checkout receipt, six history versions, Provider invoice, payment intent, 10,100 NGN minor units funded and 9,800 minor units in the protected seller allocation survived import, replay, canonical migration and backup restore. No release, refund or reversal was added by migration. The paid source evidence is synthetic. Raw log SHA-256 `1170ac34ae1e5fac78ef684831548305c3db156c1ac26de767546c023ea551c8`.
