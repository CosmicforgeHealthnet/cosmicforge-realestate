# Staging topology and evidence review

**Repository configuration only. No deployment has run.** The staging Compose source, ownership table and CI matrices describe one consolidated host. The [candidate overlay](staging-candidate.v1.json) records the source fingerprint with both routing switches disabled in memory for review. It cannot be applied as Compose.

The checked-in staging example leaves `PROPERTY_OPERATIONS_CUTOVER_CONFIRMATION` empty. Compose requires a nonempty external reference before interpolation succeeds. This input is an interlock, not proof of approval. Operators must separately complete the [one-writer freeze and recovery checks](cutover-and-rollback.md), reconcile origin state, supply the approved immutable artifact, and remove former writer access before any switch. The source selects both origin runtimes on that single host. CI builds and tests the source without applying Compose.

| Scope | Application images including Gateway | Database owners | Worker processes | Backend log sets with the current two process shards |
|---|---:|---:|---:|---:|
| Original staging and legacy Provider evidence | 12 | 11 | 11 | 13 module and 2 process |
| Superseded mixed build | 13 | Unchanged in active Compose | Unchanged in active Compose | 14 module and 2 process |
| Consolidated staging source | 11 | 10 | 10 | 12 module and 2 process |

The mixed 13-image artifact cannot certify either the original 12-image set or the final 11-image set. Keep the existing rejection. Never trim a mixed artifact to manufacture a release manifest. Production's checked-in Compose file lists only Gateway, Verification, Media and Notification plus infrastructure. Its pending Owner template does not demonstrate production rollout.

## Review and reproduction

Run from the root using Python 3.10+ and PyYAML. The evaluator reads checked-in examples, ownership documentation and workflow definitions. It has no endpoint or service-launch option.

```powershell
python scripts/ci/check-provider-staging.py --property-operations-source
python scripts/operations/property_operations/topology.py
python -m unittest discover -s scripts/operations/property_operations -v
```

The first command verifies the active staging inputs. The second verifies an in-memory projection and checks the reviewed JSON for drift. Use `--write` only when deliberately refreshing the review file. `--manifest <path> --sha <full-lowercase-sha>` additionally checks a proposed local artifact's header, exact component keys and digest syntax. That input cannot establish workflow provenance.

Six topology tests checked positive and negative cases, including same-count component replacement, duplicate and absent workers, unknown endpoints, invalid SHA and digests, mixed old origins, accidental live provider switches and changed Provider aliases. Five separate data bundle tests also passed. No image was pushed or deployed as part of this verification.

The synthetic artifact check accepted an exact eleven-key manifest and rejected a different SHA, a retired replacement key, a duplicate, an extra retired key and an omitted key. The local JetStream test exercised the checked-in broker permissions. Shell and embedded Python syntax were checked locally. Docker was unavailable locally. Both container smoke runs still require hosted CI.

## Runtime graph and configuration

Project the two source API, worker and migrate groups onto three internal Property Operations commands from one digest. Remove only `business-operations-service` and `individual-owner-service` from the eventual image manifest. The nine other database owners and Gateway retain their images. Redis, NATS and ClamAV are infrastructure. The Provider catalogue is a command in the existing Provider image. Retain the single `vendor-artisan-service` image and the `artisan-service` runtime, issuer and broker identity, the `artisan_db` boundary, both API prefixes and the mandatory catalogue readiness dependency.

- **Database.** Keep one `property_operations_db` DSN per process with separate migration and restricted runtime identities. Pin the canonical pool and the private `po_owner` and `po_business` search paths. Never forward the old databases' credentials into the new service. Retain old backups and their read-only recovery identities separately.
- **Gateway.** The target key is `GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL`. Keep `GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS=false` and `PROPERTY_OPERATIONS_RUN_ORIGINS=false` in the review. Do not mix the two old explicit Gateway upstream keys with enabled alias routing. At an authorized handover, preserve typed issuer verification in `GATEWAY_TRUSTED_ISSUERS` and the business-channel callback audience. The retained Owner JWKS endpoint is `/api/v1/owner/.well-known/jwks.json` on the candidate upstream. Business and canonical key sets remain explicitly pinned. Each handler retains its signed caller and scope checks.
- **Signed dependencies.** The overlay lists the affected Admin, Marketplace, Professional Services, PM and Provider processes separately. Their `INDIVIDUAL_OWNER_SERVICE_URL` and `BUSINESS_OPERATIONS_SERVICE_URL` inputs are semantic aliases under the candidate. Keep the old audiences and verify caller, operation, grant and source IDs. Validate the real authority readbacks on every affected service. Do not enable a second writer.
- **Private environment.** Review the `private_input_names` and `historical_key_ring_inputs` entries for each proposed unit. Supply only the command-specific files under `$SECRETS_DIR/property-operations/{api,worker,migrate}`. Each directory is mounted read-only at `/run/secrets/property-operations` for its own command. Use restricted ownership and mode readable by the non-root runtime. Keep DDL credentials out of both runtime directories. Existing signing keys, key IDs, verifier registries and retired key rings must be provisioned from the authorized store before cutover. No values are inherited from a retired process. Each origin retains its service-signing key and peer registry, access signing keys, peppers and MFA keys. `PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS_FILE` pins the two public issuer key sets. The canonical and scoped origin broker URLs support secret-file references. No provider credentials are included. Keep collection, custody, transfer, email, push and SMS adapters disabled.
- **Broker.** The review pins the new staging ACL checksum and names all twelve broker password references. Retain the Owner and Business broker identities and durable subjects for their respective connections within the same worker. Revoke former client access before transferring the broker credentials. The canonical account has its own reply inbox and stream permissions. It cannot publish for either origin. Validate against the exact release broker separately. A shared unrestricted account is not part of this design.

The pending Compose fragment and API, worker and migrate environment examples are independently hashed and checked by the projection. The fragment exposes no host port and uses separate database secret files for each of the three commands. The pending fragment is review input only. The Compose health commands check liveness. Verify both processes separately through `/ready` before an authorized switch.

## Final collector and release dependencies

| Source | Current coupling and required final review |
|---|---|
| `.github/workflows/images.yml` | `build.strategy.matrix.include` produces one digest artifact per image. The combined `image-digests/image-digests.env` contains the exact staging header. Only the eleven release keys are emitted. The Property Operations job builds an unpublished Business image to retain its container regression and exercises the three exact candidate binaries with PG18 and NATS in an isolated non-root test container. |
| `.github/workflows/backend.yml`, `security.yml`, `structure.yml` | The build excludes the two retired roots from runtime matrices. The archived paths stay available for integrity verification. Both main process suites select the consolidated fixture. The projected job identifiers are listed under `evidence_plan`. Recompute the identifiers if module order or sharding changes. |
| `scripts/ci/check-provider-staging.py` | The historical profile requires 12 images and 11 workers. The opt-in final profile requires the exact 11 image identities, 10 unique database owners and worker identities. Keep the immutable digest inputs, Provider alias and catalogue checksum, ACL users, endpoint routing and disabled external-adapter checks. Contracts checks the source before digest publication. A real manifest also requires `--property-operations <exact SHA>` after its path. |
| `scripts/ci/provider-evidence.py` and `test_provider_evidence.py` | The default collector retains 12 image entries, 13 numbered logs and two process logs. The [opt-in candidate profile](provider-evidence.md) checks the exact final image, ownership, artifact and package sets and rejects any mixed topology. It requires the complete original review scope, contention scenarios and queue checks. |
| `scripts/ci/provider_operations.py`, boundary checks, contracts and generated matrices | The operational checker reads the retained Owner code. The inventory validates ten owners and both retained migration histories against their original sources. Preserve original authority proof, SQL generation parity, migration heads, 46 historical process gates and prior SHA-specific records. Refresh the new 46 consolidation journeys independently. |
| `.github/workflows/promote.yml` | The description and `-eq 12` guard still require the original set. Do not bypass these safeguards or invoke promotion. Review the final identities, four confirmation digests and complete manifest before any later change. |
| `infrastructure/docker/staging/`, `service-env/`, `production/` | The proposed staging Compose, digest template, broker ACL and separate service input templates form one reviewed deployment boundary. The production files and both pending Owner overlays require a separate release decision. Never apply this review JSON directly. |

For a final evidence run, select only push events in the expected repository on `staging` whose full head SHA and workflow path match Backend, Architecture structure, Contracts, Security and Images. Record the latest run number and attempt for each, run IDs and URLs, conclusions and timestamps. Retrieve the image artifact from that Images run and the package logs from the corresponding Backend run. Reject a stale header, missing or surplus component, wrong digest syntax, duplicate key, missing package or nonpassing test. Validate against the Compose, environment examples, broker configuration and taxonomy at that same revision. Compare the local checker with the reviewed checker and preserve its hash, artifact SHA-256, named tests and log hashes.

Only the strict collector on that final reviewed tree can generate a release record. Keep the SHA-named JSON, Markdown and digest manifest outside the checkout, retain older evidence unchanged and repeat after any revision. The isolated [readiness](readiness-rehearsal.md) and [recovery drills](cutover-and-rollback.md) provide development evidence only.
