# property-manager-service

Type: **user-domain service**  
Database authority: **property_manager_db**

Property Manager.

## Account and authentication ownership

This service owns the accounts used by its product/domain, including the domain's user records, credentials, sessions, devices, roles and permissions. There is no central Real Estate identity microservice.

Reusable cryptographic/auth/session primitives live under `shared/go/`, but persistence and account authority stay inside this service and `property_manager_db`.

## Non-negotiable boundaries

- This service is the only application service allowed to read/write `property_manager_db`.
- It must never query another service's database.
- Immediate cross-service needs use authenticated `/internal/v1/*` APIs.
- Durable asynchronous propagation uses versioned events over NATS JetStream with an outbox where state and event publication must be atomic.
- Public/client routes and internal service routes remain separate.
- Service-to-service calls carry calling service identity, request ID, trace ID, and actor/domain context where applicable.
- Deployment packaging uses Docker; Docker is not required for local development.

## Code layout

| Package | Responsibility |
|---|---|
| `internal/app` | Composes the modules for the shared `domainkit` runtime; mounts every route from the registry |
| `internal/api` | Route registry (`Route`, `Audience`, `Mount`), JSON Schema from request types, event catalogue types |
| `internal/identity` | Manager accounts, sign-in and account status |
| `internal/delegation` | Business and Individual Owner mandate projections, acceptance and delegated actions |
| `internal/apidoc`, `cmd/apidocgen` | Generate the public/internal OpenAPI, event schemas and the `04 Property Manager` Postman folder from the registry |

Each module declares its routes (handler and documentation together) and the
events it produces. After changing a route or event, run from this directory:

    go run ./cmd/apidocgen

`internal/apidoc` tests fail when committed contracts drift from the registry,
when a route lacks a handler, or when the code emits an uncatalogued event.
