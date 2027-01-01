# The contract and the real answers

`contracts/public/openapi/marketplace.yaml` describes 551 operations.

| Held against each other | By | Where it runs |
|---|---|---|
| The routes of the service and the contract | `TestPublicContractMatchesTheRoutes` | Backend |
| The routes of the gateway and the contract | `TestEveryMarketplaceOperationIsRegistered` | Backend |
| Every call of the process tests and the contract: request, status, answer, both ways | `scripts/closure/exercised.py --check` | Backend, job *every Marketplace operation succeeded* |
| The check itself: a missing success, a refusal taken for success, a wrong answer, an unknown route, a name used twice, a false exclusion, lost evidence | `scripts/closure/test_exercised.py`, 12 tests | the same job |
| Generated files and their source | `--check` of each generator | Contracts |
| Clients for TypeScript and Dart | `scripts/contracts/clients.sh` | Contracts, job *clients* |

## What an answer says now

- Nested fields with their types, limits and choices.
- `required`: the field is always there. `nullable`: it may be `null`. Neither: it may be left out.
- Something a person could leave empty is answered as empty text; the choices then contain `""`.
- An empty list is `[]`, never `null`.
- Lists that go on have `next_cursor`.
- Refusals have one shape: `code`, `message`, `details`, `request_id`. The codes are in
  [error-codes.csv](error-codes.csv).
- Where a fresh sign-in is needed the description says *step-up*. Where `Idempotency-Key` is
  required the parameter is required.

## Clients

The generator writes both clients outside the repository. TypeScript is compiled in its strict
mode. The Dart client is analysed without a remark, compiled and started; the small program
builds requests and reads answers. Nothing generated is committed; the applications can generate
the same with `scripts/contracts/clients.sh <folder>`.

Generators of today understand no `nullable` next to a reference and no answer that is one of
several shapes, so `client_view.py` writes an equal contract in the form that they know. The
published contract stays the one to read.

## Lists that no test ever filled

A list that was empty in every call has text as its content only where the services themselves
declare text. Where neither a test nor the code says what stands in it, the contract leaves it
open instead of guessing ([38](38-FRONTEND-READINESS.md)).
