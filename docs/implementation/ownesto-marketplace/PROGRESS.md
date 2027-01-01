# Progress

Baseline: `ed700c3d193c36700dd87d6d9a4df7debf3a7102` (staging, 30 December 2026). The certified
system baseline before it is `53653bd`.

| Milestone | State |
|---|---|
| 1. Ownesto ID and linked accounts in five applications | Done |
| 2. Discovery, dashboard, trust, viewings, applications, tenancies, commercial | Done |
| 3. Sales, land, off-plan, acquisitions, claims, continuity, construction | Done |
| 4. Hospitality, commerce, payments, disputes, privacy, closure, partner products | Done |
| 5. Register, documents, monitoring, load | Done; the figures come from the recorded run |
| 6. Complete regression, all workflows on one commit, recorded results | Done on `fbe245d`, see [28](28-FINAL-ACCEPTANCE.md) |
| 7. Every operation succeeds through the gateway, contract and answers agree, retests | See [39](39-FINAL-API-CERTIFICATION.md) |

Requirements and their state: [02](02-REQUIREMENTS-REGISTER.md). What waits for others:
[24](24-EXTERNAL-ACTIVATION-REGISTER.md) and [27](27-REMAINING-GAPS.md).

To continue after an interruption: read the state of the workflows on the head of `staging`,
repair what fails, record the results with `scripts/professional_services/acceptance.py` and
`scripts/ci/provider-evidence.py`, then run `scripts/closure/register.py` and
`scripts/closure/marketplace_documents.py`.
