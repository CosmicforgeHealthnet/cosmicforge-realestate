# ADR-0016 One passwordless identity

Status: accepted. It replaces every earlier statement about passwords, and the parts of ADR-0006 and ADR-0015 that gave company work its own sign-in.

## Decision

CosmicForge Real Estate has no passwords. People register with an email address and a phone number and sign in with either one and a one-time code. This holds for Property Operations, Property Manager, Vendor and Artisan, Professional Services, Marketplace and Admin.

- A code expires, works once, allows a limited number of attempts and is stored as a hash. Requests are limited per contact and per client. Asking for a code never reveals whether an account exists.
- Property Operations has one identity for personal and company work. A signed-in person creates a company, accepts an invitation and switches workspaces without another registration.
- Professionals, vendors, property managers, buyers and staff of the platform keep the accounts of their own services. This decision does not join them.
- A lost contact or second factor is recovered by proving identity, never by resetting a secret ([ADR-0018](0018-account-recovery-by-identity-check.md)).

## Migration

The migrations are forward steps. Applied migrations were not edited.

| Service | Migration |
|---|---|
| Admin | `00016_passwordless.sql` |
| Marketplace | `00022_passwordless.sql` |
| Professional Services | `00024_passwordless.sql` |
| Property Manager | `00026_phone_sign_in.sql` |
| Vendor and Artisan | `00210_passwordless.sql` |
| Property Operations | canonical `00010_one_identity.sql`, Owner `00042_passwordless.sql`, Business `00059_one_identity.sql` |

They remove password hashes and unfinished password resets. Accounts, IDs, memberships, roles, ownership, second factors, sessions and history stay. An existing person signs in with the address they already have.

An earlier company sign-in is attached to a person only when they prove its address and its second factor and agree. Somebody who had only a company sign-in gets a personal identity at their first sign-in and then makes the same decision. Records with the same name, address or number are never joined automatically.

Password hashes cannot be restored by a down migration. Rolling back the software after these migrations therefore needs the database backup from before them; see the staging runbook.

## Earlier routes

Password routes answer 410 `PASSWORDS_NOT_USED`. Company registration, sign-in and second-factor routes answer 410 `ONE_SIGN_IN`. Clients can tell the difference between a removed step and a fault.
