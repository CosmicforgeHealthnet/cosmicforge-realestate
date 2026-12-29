# Property Operations process readiness evidence

> **Passwordless change.** The current procedure, with the backup that must exist before it and the latest results, is in [Moving the two old databases to one-time codes](passwordless-cutover.md). Dated results below come from before that change.

This report was captured at 2026-12-20T03:49:27.2654756Z after a successful Windows amd64 run. The working tree began at `12ede77a2df4c784309bd038a1b513e91fbe387f` and included uncommitted consolidation changes through canonical migration 00005. The timing identifies the evidence capture. A final release needs a fresh result bound to its exact candidate SHA.

## Local result

The [fixture](../../../scripts/operations/property_operations/process_fixture.py) used the same `binaries` and `exercise` functions as the CLI in a disposable `isolated(port=55492)` context. Go 1.26.12 built the three service executables with CGO disabled and built NATS Server from the existing `shared/go` dependency on v2.15.0. Python 3.12.2 with `cryptography` 46.0.3 generated temporary credentials. PostgreSQL 18.4 used 24 MB of shared buffers and 24 connections. All application endpoints and the real JetStream broker bound to loopback.

Exit code 0 produced the following output.

```text
Building migrate
Building api
Building worker
Building nats-server
api ready
worker ready
Verified migration replay, scoped credentials, origin routes, streams and consumers.
```

| Check | Observed outcome |
|---|---|
| Empty target migration | Preflight and two consecutive `up` executions passed on `property_operations_db`. The current applied sets were 1–41 in `po_owner`, 1–58 in `po_business` and 1–5 in `public`. |
| Credentials | A temporary runtime login was independent of the migration administrator. Three token issuers, three worker broker logins and gateway and service signing key pairs were generated in memory for the fixture. |
| API and worker | Each binary answered `/ready` with its service identity and ready state, passed the binary `healthcheck` and remained ready after dependency checks. |
| JetStream | The worker created its three streams alongside seven empty dependency streams. Monitoring showed all 11 named durables, seven Owner and four Business. |
| HTTP scope | Owner JWKS returned the configured key identifier. Direct unsigned Business login and Property Operations workspace calls were denied. |

A previous migration attempt exposed invalid syntax in the new workspace constraint. The corrected `ADD CONSTRAINT` was used for this passing run. Reproduce the checks using the [fixture commands](../../../scripts/operations/property_operations/README.md). The principal harness inputs at capture had the following SHA-256 values with LF line endings.

| File under `scripts/operations/property_operations/` | SHA-256 |
|---|---|
| `process_fixture.py` | `440441421262fa1a4faa2eb80856268f3de77ae135e6b60edba62aedb67a4d73` |
| `broker.py` | `2968fa684539aff9d31b8a2278ff840b9dfb43636deb6473a1efe3d15281a283` |
| `sandbox.py` | `d4cf311eab2810d52abd053ef8655829797e3ab897d8edf9ca70b2f84f83fdbb` |

## Build boundaries

The candidate Dockerfile follows the existing repository-root, multistage layout and uses the shared runtime's `healthcheck` command. The backend lint and test matrices, structure root list, security scan and image build include the additive service. All four workflow documents parsed locally with the expected new references. No Docker daemon was available for a local image build. Hosted workflows, container execution, deployment, production credentials, live upstream events and external provider interactions are outside this result. The separate [database rehearsal](source-to-target-database-map.md) covers preservation and restore of synthetic populated sources.
