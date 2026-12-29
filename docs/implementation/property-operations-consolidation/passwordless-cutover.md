# Moving the two old databases to one-time codes

The old Individual Owner and Business Operations databases stored password hashes. The consolidated service has none ([ADR-0016](../../adr/0016-one-passwordless-identity.md)). This page is the current procedure for import, change, sign-in and rollback. Older pages in this folder describe the steps around it.

No staging or customer data has been migrated. All results here use synthetic people in a disposable PostgreSQL 18 cluster.

## What changes and what does not

| Data | Result |
|---|---|
| Accounts, contacts, second factors, recovery codes, sessions | Kept, with their original IDs |
| Companies, staff memberships, roles, scopes | Kept |
| Properties, ownership records and shares | Kept |
| Financial records, orders, receipts, audit history, events | Kept |
| Owner password hash and its date | Removed (`owner_accounts`, two columns) |
| Company password hashes | Removed (`business_credentials`, whole table) |
| Unfinished password resets and password sign-ins | Ended. They cannot be completed. |

Nothing else may differ. The rehearsal compares every table, sequence, financial total and schema object with a copy taken just before the change, and stops at any other difference.

## Order of work

1. Freeze both writers and take the source backups, as in the [handover runbook](cutover-and-rollback.md).
2. Create an empty PostgreSQL 18 target. Set `max_locks_per_transaction` to 512 for a single-transaction restore: the combined database has about 650 tables, and the default of 64 is not enough.
3. Import both sources. An interrupted import continues at the first batch without a receipt.
4. Back up the imported target **before** running the new migrations. Restore this copy and compare it with the sources. It is the only way back.
5. Run `/app/migrate up`. It applies Owner 42 and 43, Business 59 and 60, then the canonical migrations. If it stops, remove the cause and run it again. Finished migrations are not repeated.
6. Compare the result with the copy from step 4.
7. Carry over these secrets unchanged. Without them nobody's authenticator or recovery code works:
   - `OWNER_CODE_PEPPER`, `OWNER_MFA_ENCRYPTION_KEY_ID`, `OWNER_MFA_ENCRYPTION_KEY`
   - `BUSINESS_CODE_PEPPER`, `BUSINESS_MFA_KEY_ID`, `BUSINESS_MFA_KEY`
8. Start the API and worker. Check sign-in with an approved fixture account before opening the gateway.

E-mail delivery must work before step 8. Without it nobody can sign in.

## How people sign in afterwards

- **Personal account.** The person enters the known address or verified number, then the code, then the second factor they already had.
- **Company account only.** The person enters the company address and the code, and adds a second factor. They are then asked about the earlier company account. They prove its own second factor, if it had one, and attach it. Memberships and limits stay the same.
- **Both, with the same address.** The two accounts are not joined during the migration. The person proves the address and both second factors and decides.
- **Held for an operator.** An account ID that both databases use, or an address used twice in one database, stays `QUARANTINED` and cannot sign in until somebody has reviewed it.

The shared-address rule changed with this procedure. Before, such accounts were held as well. That would have locked out everybody who used one address for personal and company work, although the sign-in itself now asks for proof.

## Going back

| Moment | Way back |
|---|---|
| Before step 5 | Reopen the old writers, as in the handover runbook |
| After step 5, before the first new write | Restore the copy from step 4, or reopen the old databases. The down migrations refuse to run once accounts exist, because password hashes cannot be recreated. |
| After the first new write | No simple rollback. Fence both sides and repair forward from the latest backup. |

## Run the rehearsal

Needs PostgreSQL 18, Redis, Go and Python with `cryptography`. Every command creates and removes its own cluster.

```sh
cd scripts/operations/property_operations
python3 offline.py check                    # both archived histories match the reviewed catalogue
python3 offline.py rehearse --paid-supply   # import, interruption, change, comparison, restore
python3 offline.py rehearse --empty         # the same with migration seeds only
python3 recovery_fixture.py                 # frozen writers, clean rollback, broker outage, blocked rollback
python3 privilege_fixture.py                # runtime permissions
python3 sign_in_fixture.py                  # cutover, then real sign-in through the signed gateway
```

Add `--pg-bin <directory>` if the PostgreSQL 18 tools are not on the path. Running as root is supported; the server then runs as `postgres`. The Backend workflow runs all six on every push.

## Result

Run on 29 December 2026 with PostgreSQL 18.7 on Linux. Every command passed.

| Check | Result |
|---|---|
| Archived sources | Owner 41 migrations and 166 tables, Business 58 and 429. Both match the catalogue. |
| Import | 818 rows in 16 batches. Two injected failures, both resumed. A second import copied nothing. |
| Copy before the change | Identical to both sources, password hashes included |
| Interrupted change | Stopped once inside Owner and once inside Business. Canonical migrations had not started. The next run finished. |
| Records after the change | Owner 81 and Business 731 rows compared, no unexpected difference. The six rows that disappeared from Business are the password hashes. |
| Restored backup | 875 rows in all schemas, identical to the migrated database |
| Altered record | One changed financial record in the restored copy was detected |
| Rollback before the first write | Both sources reopened, frozen again and unchanged |
| After the first write | Rollback refused, both writers fenced, latest backup restored |
| Sign-in | A person with a personal and a company account, a company representative and an employee signed in by code with their earlier second factors. Property, company, three memberships and the employee's limits were there. |
| Passwords | Refused on every earlier route |
| Totals after sign-in | Three earlier company accounts linked to three people. Two held accounts untouched. Financial total and verified ownership unchanged. |

## Replaced scripts

`sign_in_fixture.py` replaces the four `*_mobile_fixture.py` runners. Those registered people with passwords, which the service has refused since migration 42, so they could no longer run. The new script covers the same backend journeys: sign-in, company selection, invitation, two employers, isolation, suspension, account conflict, refresh replay and logout.

The Flutter targets in `apps/property-operations/mobile/tool` still expect a password and need the app's own update. Until then `sign_in_fixture.py --hold` keeps a migrated local gateway and its message file running for a client.
