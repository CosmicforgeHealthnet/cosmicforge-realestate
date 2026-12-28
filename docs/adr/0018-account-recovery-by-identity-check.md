# ADR-0018 Account recovery by identity check

Status: accepted. It carries out the recovery rule of [ADR-0016](0016-one-passwordless-identity.md).

## Problem

There is no password to reset. Somebody who still reads one confirmed contact signs in with it. Somebody who lost the contact, or the second factor and its recovery codes, needs another way that does not hand the account to whoever asks.

## Decision

Every service with sign-in for its users offers the same seven public steps under `/auth/identity-recovery`. The shared code is `shared/go/domainkit/identity_recovery.go`. Each service keeps the requests in its own database and changes only its own accounts. Staff of the platform do not use it: an administrator restores them.

1. The applicant names the account's confirmed contact and the contact to use from now on. A code proves the new one.
2. They upload an identity document and a photo of themselves with it. The Media & Document Service stores and scans both.
3. The account's own contacts are told at once and receive a code that stops the request.
4. The service opens an `ACCOUNT_RECOVERY` case at the Verification Service. That type has no automated provider. A member of staff with the `verification.decide` permission decides it in the review that exists already; there is no additional reviewer.
5. An approval is announced to the account's contacts with a new stop code. It takes effect after `ACCOUNT_RECOVERY_WAIT` (72 hours by default; at least one hour outside development and test).
6. Completion replaces the contact, removes the second factor, voids open codes and ends every session. The person signs in with a code and sets up a new second factor where the service requires one.

In Property Operations the person has one identity, so the company account that belongs to it gets the new address and loses its sessions too. Companies, memberships, properties and history stay.

## Rules

- No answer says whether an account exists. A request without an account passes the same steps and is declined one to three days later. Its files are deleted.
- A contact that signs in to another account is refused, before and at completion.
- A suspended or closed account cannot be recovered. A restricted owner can be; the restriction stays.
- A recovery is never an identity verification of the account: the types are separate.
- Codes, tokens and stop codes are stored as hashes. Attempts, uploads and open requests are limited.
- When Media, Verification or Notification is not configured, recovery answers 503. Nothing is approved without them.

## Where to look

Administration lists the requests of each service as `account-recoveries`, decides the cases under Verification and shows both histories. The audit actions are `account.recovery_requested`, `account.recovery_approved`, `account.recovery_refused` and `account.recovered`.

## Limit

Somebody whose only record is a company sign-in from before ADR-0016, and who has not signed in since, has no personal identity yet. They cannot use these steps when they also lost that address. The company's representative can invite their new address.
