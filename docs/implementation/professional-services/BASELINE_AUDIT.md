# Professional Services: baseline audit

Taken before any change, at `staging` = `9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b`
(fetched; equal to the specification's reference commit). The machine-readable
inventory is [`baseline-inventory.json`](baseline-inventory.json); it is
produced from that commit by `scripts/professional_services/inventory.py`.

## What exists

| Item | Count | Where |
|---|---:|---|
| Goose migrations (head `00009_project_defects`) | 9 | `services/professional-services-service/migrations`; SHA-256 of each in the inventory |
| Tables | 24 | same |
| Public operations | 62 | `contracts/public/openapi/professional-services.yaml` |
| Internal operations | 8 | `contracts/internal/openapi/professional-services-service-domain.yaml` |
| Event schemas | 10 | `contracts/events/professionals` |
| Top-level tests in the service | 12 | listed by name in the inventory |

The service has `api`, `worker` and `migrate` commands. The migrate command's
comment names the database `professionals_db`; no database is renamed.

**Consumers.** `professional-services-service-business-practice` (Business
appointments and development progress) and
`professional-services-service-owner-engagements`
(`owner.professional_appointment.updated.v1`). The service returns
`professional.engagement.updated.v1` and project supply events.

**Outbound calls at baseline.** Verification, Media, Business and Owner (both
hosted by Property Operations) and Vendor & Artisan. There is no call to
Payment, Notification or Marketplace; the call sites are in the inventory.

## Delta against the specification

| Area | Baseline | Status |
|---|---|---|
| Native register, login, refresh, logout | Works through `domainkit`; the email address is never confirmed, and there is no second factor, recovery, device list, step-up or per-session revocation | Partial |
| Credentials | One profession and licence per account, locked after the first save | Partial |
| Workspaces, firms, staff | Contractor-company dossiers only; no membership, roles or switching | Absent |
| Directory | Verified and listed profiles, found by Property Operations | Partial; Marketplace has no professional discovery |
| Source engagements (Owner, Business) | Appointment, quote, start, report, conflict declarations | Supported; must be preserved |
| Independent mandates, clients, calendar | None | Absent |
| Reports | A reference and a `report_signed` flag; no manifest or signature check | Partial |
| Specialist cases (legal, title, survey, valuation, inspection, cost, design, planning) | Generic findings | Absent |
| Construction supply, tenders, handover, defects | Bills of quantities, awards, receipts, inspections, handover, defects | Supported; must be preserved |
| Professional finance | Payment knows the roles and a `PROFESSIONAL_SERVICE` policy; this service never calls it | Absent here |
| Reviews, complaints, notifications, enterprise, learning, AI, subscriptions, passport | None | Absent |

## Facts in other services that bound this work

- **Property Operations has no native registration or login at this commit.**
  Its public authentication routes are `exchange`, `link`, `refresh` and
  `logout`; an exchange still needs an Owner or Business session. Unified
  Property Operations sign-in was therefore missing at the baseline. This
  implementation added it: `internal/app/sign_in.go`, migration 00009 and journey PS-J11.
- Verification keeps one open case per type and subject. It has no revoked
  status, and it refused `INSURANCE_COVER` for this domain.
- Payment requires the acting person to be the wallet owner, except for
  artisan companies. A firm wallet needs the same treatment.

## Baseline test evidence

Run on a clean clone of the reference commit with real PostgreSQL and Redis.

| Suite | Result |
|---|---|
| professional-services-service, shared/go, api-gateway, verification, notification, payment, marketplace, property-manager, admin, media-document, vendor-artisan | pass |
| property-operations `full_regression.py` | pass |
| `tests/e2e`, all in one run | 81 passed, none failed. The 60 minute limit cut off `TestProviderPrivacyClosureRealProcess`, and the tests after it did not run. The workflow runs this suite in parts, so this is not a defect |

Tests that pass show that the current behaviour is stable. They do not show
that any requirement of the specification is met.
