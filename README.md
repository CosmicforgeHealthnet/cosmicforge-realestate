# CosmicForge Real Estate

CosmicForge Real Estate is a microservice-based real-estate platform built around six domain services and four shared platform services.

## Locked backend architecture

### Six user-domain services
1. `marketplace-service`
2. [`property-operations-service`](services/property-operations-service) hosts both Owner and Business Operations
3. `property-manager-service`
4. `vendor-artisan-service` (runtime identity `artisan-service`)
5. `professional-services-service`
6. `admin-service`

Each user-domain service owns its own accounts, credentials, sessions, roles and permissions inside its own database. There is **no central identity service**.

### Four shared platform services
7. `verification-service`
8. `payment-service`
9. `notification-service`
10. `media-document-service`

### Edge
- `api-gateway` — no business database.

The staging topology has **10 database-owning services and one API gateway**. The original Owner and Business source trees are [archived for migration and regression tests](archive/README.md).

## Core rules

- Every service owns its own PostgreSQL database and credentials.
- No service may read or write another service's database.
- Each user-domain service owns its account and authentication data.
- Shared Go packages provide reusable auth/security primitives without creating shared identity persistence.
- UUIDv7 is the canonical persistent entity ID.
- Synchronous cross-service communication uses authenticated internal REST APIs.
- Durable asynchronous propagation uses NATS JetStream and transactional outbox patterns.
- Marketplace aggregates searchable/public projections from originating domains; it never becomes the source of truth for those records.
- CF Meet owns human-to-human messaging, voice, video, virtual viewing and privacy relay.
- CosmicForge Pay, the payment gateway, is reachable only through `payment-service`. The Paystack adapter there is optional.
- Firebase is used for FCM, Crashlytics, Analytics and App Distribution.
- Docker is used for deployment, not required for local development.
- Terraform provisions infrastructure; Docker Compose deploys application containers initially.
- Kubernetes is intentionally not part of the initial architecture.

## Technology stack

**Backend:** Go, Chi, pgx, sqlc, Goose, OpenAPI 3.1  
**Mobile:** Flutter/Dart, Riverpod, GoRouter, Dio  
**Web:** Next.js/React/TypeScript, TanStack Query, React Hook Form, Zod, Tailwind CSS  
**Data:** PostgreSQL, Redis  
**Events:** NATS JetStream + transactional outbox  
**Communications:** CF Meet  
**Payments:** CosmicForge Pay through Payment Service  
**Notifications/mobile platform:** Firebase  
**Files:** S3-compatible object storage through Media & Document Service  
**Deployment:** Docker, Docker Compose, GHCR, Nginx  
**Infrastructure:** Terraform, Cloudflare  
**CI/CD:** GitHub Actions  
**Observability:** OpenTelemetry, Prometheus, Grafana, Loki

## Backend readiness

The accepted pre-coding architecture and implementation rules are indexed in `docs/architecture/README.md`. The master baseline is `docs/architecture/BACKEND_FOUNDATION_BLUEPRINT.md`.

## Branch flow

`feature/* -> development -> staging -> main`
