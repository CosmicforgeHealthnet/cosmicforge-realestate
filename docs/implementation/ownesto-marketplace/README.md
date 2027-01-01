# Ownesto Marketplace backend

The customer side of the platform: finding, renting, leasing, buying, booking,
building, paying and living in a place.

| Read | For |
|---|---|
| [25-FRONTEND-HANDOFF](25-FRONTEND-HANDOFF.md), [18-API-COVERAGE.csv](18-API-COVERAGE.csv), [error-codes.csv](error-codes.csv) | Building the customer app |
| [03-ARCHITECTURE](03-ARCHITECTURE.md), [17-CROSS-SERVICE-INTEGRATIONS](17-CROSS-SERVICE-INTEGRATIONS.md), [19-DATABASE-AND-MIGRATIONS](19-DATABASE-AND-MIGRATIONS.md) | Changing the services |
| [26-STAGING-DEPLOYMENT-RUNBOOK](26-STAGING-DEPLOYMENT-RUNBOOK.md), [24-EXTERNAL-ACTIVATION-REGISTER](24-EXTERNAL-ACTIVATION-REGISTER.md) | Running it |
| [02-REQUIREMENTS-REGISTER](02-REQUIREMENTS-REGISTER.md), [21-END-TO-END-JOURNEYS](21-END-TO-END-JOURNEYS.md), [22-TEST-EVIDENCE](22-TEST-EVIDENCE.md), [27-REMAINING-GAPS](27-REMAINING-GAPS.md), [28-FINAL-ACCEPTANCE](28-FINAL-ACCEPTANCE.md) | Checking what was done by 31 December 2026 |
| [39-FINAL-API-CERTIFICATION](39-FINAL-API-CERTIFICATION.md), [30-API-EXECUTION-COVERAGE.csv](30-API-EXECUTION-COVERAGE.csv), 29 and 31 to 38 | The certification of every operation, January 2027 |

Documents 02, 18, 19, 21, 22, 27, 30 and 31 and the error codes are written by
`python scripts/closure/marketplace_documents.py`; the Contracts workflow fails when
they differ from the code.
