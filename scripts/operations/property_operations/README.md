# Property Operations local verification

Run from the repository root using Python 3.10+, PostgreSQL 18 with `btree_gist`, the repository Go toolchain and its pinned modules. PostgreSQL tools must be on PATH or in the supplied directory. The process fixture uses Python's `cryptography` package for fresh Ed25519 test keys. Local verification uses version 46.0.3. No Docker daemon or persistent database is required for these checks.

```powershell
python -m unittest discover -s scripts/operations/property_operations -v
python -X utf8 scripts/operations/property_operations/offline.py check --pg-bin "C:\Program Files\PostgreSQL\18\bin"
python -X utf8 scripts/operations/property_operations/offline.py rehearse --pg-bin "C:\Program Files\PostgreSQL\18\bin"
python -X utf8 scripts/operations/property_operations/process_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

With the PostgreSQL 18 binaries already on PATH, the executable check is simply

```sh
python3 scripts/operations/property_operations/process_fixture.py
```

Each invocation creates and stops its own password-protected loopback PostgreSQL cluster. An optional `--port` selects a free port for that new cluster. The [mapping and recovery notes](../../../docs/implementation/property-operations-consolidation/source-to-target-database-map.md) cover snapshot input, replay and failure injection.

For the optional POJ-43 paid-order migration, run `python -X utf8 scripts/operations/property_operations/offline.py rehearse --paid-supply`. The test generates a synthetic Owner order with the shared supply types. It compares all six order versions, the supplier invoice, the original checkout receipt, the payment intent and the protected allocation before and after import, replay, canonical migration and backup restoration. Funding is confirmed while settlement remains pending. The eight extra Owner rows are isolated from the default rehearsal. This checks preservation of recorded source evidence. It does not call Provider or Payment, authorize a new order or verify a live payment.

The process check builds `migrate`, `api` and `worker` serially. It builds the NATS server version pinned by `shared/go` unless `--nats-bin` specifies a local executable. It runs preflight and applies all three Goose histories twice to an empty `property_operations_db`. The API and worker use an ephemeral non-superuser database role. They share the canonical DSN and use independent Owner and Business search paths. User-token, MFA, service-signing and broker secrets are generated separately in this run.

The fixture starts a real local JetStream server, supplies empty upstream streams, and probes the API and worker through `/ready` and the executable `healthcheck`. It also checks named durable consumers, the Owner verification key and the signed gateway boundary. All service URLs are loopback addresses. The fixture never contacts a deployed provider or publishes a customer event. This startup check does not exercise user journeys, production broker policies or failover.

To build the additive candidate image from the same root on a Docker host, use

```sh
docker build -f services/property-operations-service/Dockerfile -t property-operations-service:local .
```

The three entry commands are `/app/migrate up`, `/app/api` and `/app/worker`. The default is `/app/api`. The image build has no deployment step.

For the isolated one-writer drill, run `python scripts/operations/property_operations/recovery_fixture.py`. The [handover notes](../../../docs/implementation/property-operations-consolidation/cutover-and-rollback.md) explain the frozen sources, simulated interruption and forward recovery checks.

The [topology review](../../../docs/implementation/property-operations-consolidation/staging-topology-review.md) uses PyYAML. Run `python scripts/operations/property_operations/topology.py` to validate the disabled candidate projection. It performs no deployment and reads no service credentials.
