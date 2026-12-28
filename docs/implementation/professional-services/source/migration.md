# Migration and reconciliation

The nine original migrations are unchanged; `baseline-inventory.json` holds their
SHA-256. Migrations 00010 to 00023 add to them.

| Original record | Becomes | Rule |
|---|---|---|
| `domain_accounts` | The same row, plus one personal workspace and a proprietor membership | Id, email and status unchanged; the password hash is removed (00024) and the account signs in with a code to its email address |
| `auth_sessions`, `auth_refresh_tokens` | The same rows | Sessions work until they expire; new columns are empty |
| `professional_profiles` | The same row, plus one credential with the same id | `UNVERIFIED` becomes `DRAFT`, `PENDING` becomes `UNDER_REVIEW`; other states keep their name. A trigger keeps both in step |
| Two accounts with one licence | A row in `credential_conflicts` | The newer credential is quarantined. Nothing is merged |
| `professional_contractor_companies` | The same row, plus one firm | Never verified by assumption; registration number and address are marked as not stated |
| `appointments`, `findings`, `certification_requests`, `owner_engagements` and their updates | The same rows | Served by the original operations |
| `professional_supply_*`, `professional_project_defects`, tenders and history | The same rows | Served by the original operations |
| `outbox_events`, `processed_events` | The same rows | Waiting events are still sent once |
| Payment references | None existed | The original service never called Payment |

## Running it

- **Order:** backup, stop writers, `migrate up`, start the worker, start the API.
  The upgrade runs in transactions; a failed migration leaves the version before it.
- **Repeat:** running `migrate up` again changes nothing. A backfill that was
  interrupted continues from the last finished migration.
- **Two versions at once.** Original routes and columns stay. A process of the
  version before can still write accounts and profiles; the new tables follow
  through triggers. It does not know firms, restrictions or step-up, so stop it
  before staff are invited or a restriction is recorded.
- **Going back:** the down migrations refuse as soon as new records exist, so no
  data is lost silently. Restore the backup, or repair forward.

`TestPSMigrationPopulatedUpgrade` runs the upgrade on a populated version 9
database with every profile state, a duplicate licence and two contractor
companies, goes back, and repeats. `TestPSMigrationInterruptionAndRestore` adds old
appointments, findings, engagements, a construction contract, a suspended account
and a waiting event. It stops half way, continues, compares a digest of every
original row, writes the way the old version did, and then restores a `pg_dump` and
compares every table. No production data was used.

## Listing gate: existing records

The publication gate is in Property Operations (migration 00008). It ships without
a policy, so no existing listing changes. An administrator adds a policy with two
dates: when new publications need proof, and when listings that are already live
need it. An existing record is never marked verified: until a professional's
signed report is accepted, the listing answers what is missing. To roll back, the
administrator adds a policy without requirements; the history stays. A category
without a policy is excluded.
