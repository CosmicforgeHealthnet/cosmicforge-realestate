# marketplace-service

Type: **user-domain service**  
Database authority: **marketplace_db**

Unified Property Marketplace.

## Account and authentication ownership

This service owns the accounts used by its product/domain, including the domain's user records, credentials, sessions, devices, roles and permissions. There is no central Real Estate identity microservice.

Reusable cryptographic/auth/session primitives live under `shared/go/`, but persistence and account authority stay inside this service and `marketplace_db`.

## Non-negotiable boundaries

- This service is the only application service allowed to read/write `marketplace_db`.
- It must never query another service's database.
- Immediate cross-service needs use authenticated `/internal/v1/*` APIs.
- Durable asynchronous propagation uses versioned events over NATS JetStream with an outbox where state and event publication must be atomic.
- Public/client routes and internal service routes remain separate.
- Service-to-service calls carry calling service identity, request ID, trace ID, and actor/domain context where applicable.
- Deployment packaging uses Docker; Docker is not required for local development.

## What it does

Everything a customer does on the platform: accounts and Ownesto ID, search, saved
places, trust passport, applications, leases, purchases, stays, building projects,
goods and services, payments, conversations, reports, privacy. The documents are in
[docs/implementation/ownesto-marketplace](../../docs/implementation/ownesto-marketplace/README.md).

| Folder | Holds |
|---|---|
| `internal/customer` | Accounts, goods, orders, equipment, jobs, private short stays |
| `internal/market` | Search, groups, deals, tenancies, acquisitions, projects, stays, trust, cases, settings, partners |
| `internal/supply` | Rooms, rates and stock that companies publish (`business-supply.v1`), with exactly-once commands and an event feed |
| `migrations` | `marketplace_db` |

Records of a deal belong to Property Operations, money to Payment. This service keeps
a dated copy for lists and sends each step to the owner of the record.

Contracts: `contracts/public/openapi/marketplace.yaml` and
`contracts/internal/openapi/marketplace-service.yaml`, both generated from the routes.

Tests: `GOWORK=off go test ./...` with PostgreSQL and NATS; complete journeys with real
processes are `TestCustomer…RealProcess` in `tests/e2e`.
