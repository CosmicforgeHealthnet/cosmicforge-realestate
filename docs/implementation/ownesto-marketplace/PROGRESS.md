# Ownesto Marketplace backend: progress

Baseline: `ed700c3d193c36700dd87d6d9a4df7debf3a7102` (staging, 30 December 2026). The certified system baseline before it is `53653bd`.

| Milestone | State | Evidence |
|---|---|---|
| 1. Ownesto ID and linked accounts in five applications | Implemented; on staging from `936a499` | `tests/e2e/account_links_test.go`, `tests/integration/account_links_test.go` in each application, ADR-0019 |
| 2. Discovery, dashboard, trust, viewings, applications, tenancies, commercial | In progress | |
| 3. Sales, land, off-plan, acquisitions, claims, continuity, construction | Not started | |
| 4. Hospitality, commerce, payments, disputes, privacy, closure, partner products | Not started | |
| 5. Monitoring, registers, documents, complete regression | Not started | |

## Design decisions in force

1. The source of a property decides. Marketplace keeps a search index, the customer's decisions and one *case* for each transaction. Every command goes to Property Operations as a signed call and the answer updates the case. Events update it too.
2. Private owners: the customer operations under `/internal/v1/property-operations/personal` exist already. They are used as they are.
3. Companies: `market_offer` is a new governed record of the company record engine (sale, lease and off-plan offers). Customers act through signed `customer-records` operations with an allow-list, like the other partner services.
4. Ownesto ID and links live in `verification-service` (ADR-0019).
5. Money moves only through `payment-service`. A case never says "paid" without its readback.

## Next steps

See the milestone table. The exact next step is always the first unfinished one.
