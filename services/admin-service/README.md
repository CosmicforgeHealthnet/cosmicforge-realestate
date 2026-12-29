# admin-service

Type: **user-domain service**  
Database authority: **admin_db**

Platform Administration & Operations.

## Account and authentication ownership

This service owns the accounts used by its product/domain, including the domain's user records, credentials, sessions, devices, roles and permissions. There is no central Real Estate identity microservice.

Reusable cryptographic/auth/session primitives live under `shared/go/`, but persistence and account authority stay inside this service and `admin_db`.

## The first administrator

Registration gives no role. On a new installation one person registers at
`/api/v1/admin/auth/register`, confirms the code, and an operator runs
`/app/migrate first-supervisor <email>` once with the `admin_db` settings. It is
recorded in `audit_events` and refuses when somebody active manages staff
already. Everybody else is appointed by a person through `/accounts/{id}/roles`.

## Non-negotiable boundaries

- This service is the only application service allowed to read/write `admin_db`.
- It must never query another service's database.
- Immediate cross-service needs use authenticated `/internal/v1/*` APIs.
- Durable asynchronous propagation uses versioned events over NATS JetStream with an outbox where state and event publication must be atomic.
- Public/client routes and internal service routes remain separate.
- Service-to-service calls carry calling service identity, request ID, trace ID, and actor/domain context where applicable.
- Deployment packaging uses Docker; Docker is not required for local development.
