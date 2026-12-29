# Architecture and service dependencies

One gateway, ten services with one database each, and one web of signed calls and
events. The rules behind it are in [FINAL_ARCHITECTURE.md](../../architecture/FINAL_ARCHITECTURE.md)
and the [decisions](../../adr/). The addresses below are those of the
[staging stack](../../../infrastructure/docker/staging/docker-compose.yml).

```mermaid
flowchart TB
  C[Clients] --> G[api-gateway]
  G --> PO[property-operations]
  G --> PM[property-manager]
  G --> MP[marketplace]
  G --> VA[vendor-artisan]
  G --> PS[professional-services]
  G --> AD[admin]
  G --> PAY[payment]
  G --> V[verification]
  G --> M[media-document]
  G --> N[notification]
  PO & PM & MP & VA & PS <-->|signed calls, events| B[(NATS JetStream)]
  AD -->|owners' own routes| PO & PM & MP & VA & PS
```

| Service | Database | Users | Owns |
|---|---|---|---|
| property-operations-service | `property_operations_db` (canonical, `po_owner`, `po_business`) | Owners, companies and their staff | Property records, ownership, listings, tenancies, reservations, projects, company finance |
| property-manager-service | `property_manager_db` | Property managers | Firms, mandates, delegated commands, fees, reports |
| marketplace-service | `marketplace_db` | Customers | Search, inquiries, bookings, checkout, orders, reviews |
| vendor-artisan-service (runtime name `artisan-service`) | `artisan_db` | Vendors, artisans | Approval of trades, stock, orders, hire, jobs, field teams |
| professional-services-service | `professional_services_db` | Professionals, institutions | Licences, mandates, cases, signed reports, tenders, training |
| admin-service | `admin_db` | Platform staff | Staff permissions, cases, two-person money decisions, audit |
| payment-service | `payment_db` | none of its own | Accounts, journals, collections, refunds, payouts, provider adapters |
| verification-service | `verification_db` | none | Checks of people, companies, property, licences |
| media-document-service | `media_document_db` | none | Files, scanning, access |
| notification-service | `notification_db` | none | Messages, preferences, delivery |
| api-gateway | none (Redis for limits) | everybody | Tokens, routing, limits |

## Who calls whom

Calls are signed with the caller's own key; the receiver names which callers it
accepts and checks the acting person again ([standard](../../architecture/SERVICE_AUTH_STANDARD.md)).

| Caller | Receivers |
|---|---|
| Property Operations | Professional, Property Manager, Verification, Media, Notification, Payment, Marketplace, Vendor and Artisan |
| Property Manager | Property Operations, Verification, Media, Notification, Payment, Professional, Vendor and Artisan |
| Marketplace | Property Operations, Property Manager, Vendor and Artisan, Professional, Payment, Verification, Media, Notification |
| Vendor and Artisan | Property Operations, Professional, Admin, Payment, Verification, Media, Notification |
| Professional | Verification, Media, Notification, Payment, Marketplace, Property Manager, Vendor and Artisan, Property Operations |
| Admin | all of them |
| Verification | Media, Payment |
| Payment | Property Operations (source of an obligation) |
| Media, Notification | none |

Everything that has already happened travels as an event from the sender's outbox
([catalogue](../../architecture/EVENT_CATALOG.md), `contracts/events`). Broker
permissions per service are in `infrastructure/docker/staging/broker.conf`.

Start order: databases and their migrations, broker, cache, scanner; the services;
the gateway last. A service starts while others are away and says so in `/ready`.
