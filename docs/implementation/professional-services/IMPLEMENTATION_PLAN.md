# Professional Services: implementation plan

One service, one database, one release. New code lives in packages beside the
original `internal/usecases`, which keeps every baseline route.

Built means that the code is there. Whether a requirement is proved is decided per
line in `REQUIREMENTS_TRACEABILITY.md`, from recorded test results.

| Workstream | Content | State | Evidence |
|---|---|---|---|
| PS-W00 | Audit, plan, threat model | Built | `BASELINE_AUDIT.md`, `REQUIREMENTS_TRACEABILITY.json` |
| PS-W01 | Accounts, workspaces, firms, credentials, restrictions | Built | PS-J01 to J06 |
| PS-W02 | Directory, clients, requests, quotes, conflicts, mandates, calendar | Built | PS-J07 to J10, J13, J14, J25 |
| PS-W03 | Data room, reports, signatures | Built | PS-J15, J23, J24 |
| PS-W04 | Legal, title, survey, valuation | Built | PS-J16 to J19 |
| PS-W05 | Inspection, quantity surveying, construction, assessments | Built | PS-J20 to J22, J30 to J35 |
| PS-W06 | Firm operations, time, expenses, continuity | Built | PS-J08, J26, J44, J45 |
| PS-W07 | Design, engineering, planning | Built | PS-J27, J28 |
| PS-W08 | Project workbench, tenders | Built | PS-J29, J36, J37 |
| PS-W09 | Finance, subscriptions | Built | PS-J38 to J40, J53, J54 |
| PS-W10 | Reviews, complaints, communication | Built | PS-J41 to J43 |
| PS-W11 | Property passport, remote lifecycle | Built | PS-J46 to J48 |
| PS-W12 | Learning, institutions | Built | PS-J50 to J52 |
| PS-W13 | AI assistance | Built | PS-J49 |
| PS-W14 | Counterpart services | Built, with one Property Operations sign-in for owners and companies | PS-J09 to J12, J55, J56 |
| PS-W15 | Scale, recovery, certification | Built; certified by the staging workflows | PS-J56 to J60 |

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
