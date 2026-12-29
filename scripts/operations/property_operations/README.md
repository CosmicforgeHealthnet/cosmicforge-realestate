# Property Operations local verification

Run from the repository root using Python 3.10+, PostgreSQL 18 with `btree_gist`, the repository Go toolchain and its pinned modules. PostgreSQL tools must be on PATH or in the supplied directory. The process fixture uses Python's `cryptography` package for fresh Ed25519 test keys. Local verification uses version 46.0.3. No Docker daemon or persistent database is required for these checks.

```powershell
python -m unittest discover -s scripts/operations/property_operations -v
python -X utf8 scripts/operations/property_operations/offline.py check --pg-bin "C:\Program Files\PostgreSQL\18\bin"
python -X utf8 scripts/operations/property_operations/offline.py rehearse --pg-bin "C:\Program Files\PostgreSQL\18\bin"
python -X utf8 scripts/operations/property_operations/process_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

The whole move from the two old databases to one-time codes is described in [Moving the two old databases to one-time codes](../../../docs/implementation/property-operations-consolidation/passwordless-cutover.md). `sign_in_fixture.py` runs it to the end: import, change, then real sign-in with the second factors people already had.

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

## Database permissions

The process and recovery fixtures both apply [the Business policy renderer](runtime_grants.py) to their disposable runtime logins. Its source is the [historical Business grant script](../../database/business-operations-runtime-grants.sql), checked against its LF-normalized SHA-256. A changed policy requires review. The only migration reads available to each login are `version_id` and `is_applied` in the three Goose histories. The migration sequences are unavailable.

Run the isolated regression with PostgreSQL 18 tools on PATH.

```sh
python3 scripts/operations/property_operations/privilege_fixture.py
```

The test accepts `--pg-bin` and always uses a new private loopback cluster. It exercises four synthetic logins, readiness, Business account and session writes, an audit append and a worker lease and acknowledgement. It checks denials on protected history, channel configuration, models, schema creation and migration metadata. A missing login, an owner, a privileged login, another database or excessive PUBLIC rights aborts provisioning. Missing worker readiness access rolls back both roles' changes.

### Offline rendering and staging review

1. Select the distinct, already provisioned API and worker login names from the approved release configuration. Use dedicated non-owner logins with no role memberships, elevated attributes or database or schema creation rights. Names must begin with a lowercase ASCII letter, contain only lowercase letters, digits and underscores, and use at most 63 characters. The migration identity remains separate.
2. From the repository root, render to a local review file using a UTF-8 preserving shell. Replace both example identifiers with the intended login names. This step only writes SQL.

   ```sh
   python3 scripts/operations/property_operations/runtime_grants.py \
     --api-role cf_property_operations_api \
     --worker-role cf_property_operations_worker > runtime-grants.review.sql
   ```

3. Review the rendered transaction and its source pin. For an approved release, complete the three migration histories first. Provision database CONNECT and separately reviewed non-Business permissions, including schema USAGE on `public` and `po_owner`, before this transaction. It grants the Business policy in `po_business` and limits Goose access in `public`, `po_owner` and `po_business`. The process fixture's synthetic non-Business table grants are excluded from the staging output.
4. Only the authorized operator may apply the approved SQL to `property_operations_db` with the schema owner or migration identity. Use a fresh PostgreSQL 18 `psql` session with `-X -v ON_ERROR_STOP=1 -f runtime-grants.review.sql` before starting either runtime. The transaction checks both logins before any grant. On error, stop the handover and resolve the failed check. Regenerate and review after any migration or policy change.
5. Verify the API and worker independently through their approved DSNs. For each of the three schemas, confirm `SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied` returns the expected head through its exact search path. Confirm full-table Goose reads and sequence use are denied, and that both runtime readiness probes pass before releasing the writer fence. Keep secrets and connection strings out of logs.
