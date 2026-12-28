# Professional Services: implementation plan

One service, one database, one release. New code lives in packages beside the
original `internal/usecases`, which keeps every baseline route.

| Workstream | Content | Status |
|---|---|---|
| PS-W00 | Audit, plan, threat model | IN_PROGRESS |
| PS-W01 | Accounts, workspaces, firms, credentials, restrictions | IN_PROGRESS |
| PS-W02 | Directory, clients, requests, quotes, conflicts, mandates, calendar | NOT_STARTED |
| PS-W03 | Data room, reports, signatures | NOT_STARTED |
| PS-W04 | Legal, title, survey, valuation | NOT_STARTED |
| PS-W05 | Inspection, quantity surveying, construction, assessments | NOT_STARTED |
| PS-W06 | Firm operations, time, expenses, continuity | NOT_STARTED |
| PS-W07 | Design, engineering, planning | NOT_STARTED |
| PS-W08 | Project workbench, tenders | NOT_STARTED |
| PS-W09 | Finance, subscriptions | NOT_STARTED |
| PS-W10 | Reviews, complaints, communication | NOT_STARTED |
| PS-W11 | Property passport, remote lifecycle | NOT_STARTED |
| PS-W12 | Learning, institutions | NOT_STARTED |
| PS-W13 | AI assistance | NOT_STARTED |
| PS-W14 | Counterpart services | IN_PROGRESS |
| PS-W15 | Scale, recovery, certification | NOT_STARTED |

## Decisions

- **Old and new clients see the same facts.** The original profile stays, and
  the first credential of an account has the same id. A trigger mirrors one to
  the other.
- **`RESTRICTED` is not an account status.** Restrictions are separate, scoped
  decisions with an authority and a reference; `/me` shows the combined state.
- **Firms come from verification.** Migrated contractor companies become firms
  that are unverified or under review, never verified by assumption.
- **State rules exist twice on purpose**: in the code for a clear answer and
  in the database so that no other path can break them.
- **Contracts are exported from the code.** `scripts/professional_services/contracts.sh`
  writes the registry, OpenAPI, event schemas and Postman collection.
