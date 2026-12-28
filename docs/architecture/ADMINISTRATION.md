# Platform administration

The Admin Service administers all of Real Estate. Its public API is under
`/api/v1/admin` ([contract](../../contracts/public/openapi/admin.yaml)).

## How it is built

- **One catalogue.** `services/admin-service/internal/catalogue` lists every
  record list and every action, the permission each needs and the endpoint of
  the service that owns the record. Routes, permission checks, the API
  contract and the [Centralized Admin preparation](CENTRALIZED_ADMIN.md) are
  made from it. It is published as `contracts/registry/administration.json`.
- **Owners decide.** The Admin Service has no access to another service's
  database. It calls the owner's documented endpoint, and the owner applies
  its own rules, keeps its own history and may refuse.
- **Record lists.** Every service offers read-only lists to administration at
  `/internal/v1/oversight` (`shared/go/oversight`), including its audit history
  and its event deliveries.

## Who may do what

Staff sign in without a password, like everybody else. A role is a bundle of
permissions; a single permission can be allowed or refused to one person, for
a reason and for a time (`GET /roles` shows the current list).

| Role | For |
|---|---|
| `SUPPORT` | Helping customers; reads, assists owners, sends messages again |
| `VERIFICATION_OFFICER` | Deciding verification cases and opening their documents |
| `MODERATOR` | Listings, property restrictions, disputes |
| `FINANCE_OPERATOR` | Proposing, approving and reconciling money operations |
| `FRAUD_ANALYST` | Investigations; suspending accounts and companies |
| `COMPLIANCE_AUDITOR` | Reading everything, including audit histories |
| `PLATFORM_ADMIN` | Every permission, including staff |
| `REVIEWER`, `SUPERVISOR`, `FINANCE_POLICY_AUTHOR`, `FINANCE_POLICY_APPROVER` | The governance cases and commission policies, unchanged |

- Every action needs a fresh second factor (`X-MFA-Code`).
- Only money movements that Payment itself requires two people for need a
  second person: one proposes, another approves the exact content. No other
  second approver was added.
- Nobody changes their own staff account, and nobody gives or takes a
  permission they do not have.
- A suspended member of staff is signed out everywhere and refused at once.
- Every look at a record and every action is written to the audit history
  (`GET /audit-events`), and the owner writes its own.

## Tests

`tests/e2e/administration_test.go` runs against the real services: every list,
every action's endpoint, suspending a customer, a company and a member of
staff, refused attempts and the audit history. Finer rules are in
`services/admin-service/tests/integration`.
