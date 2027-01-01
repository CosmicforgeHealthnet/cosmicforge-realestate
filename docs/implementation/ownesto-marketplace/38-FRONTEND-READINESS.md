# Ready for the customer app

The app can be built against `contracts/public/openapi/marketplace.yaml`. How to work with it is in
the [handoff](25-FRONTEND-HANDOFF.md); this page says what is proved and what is not.

| | |
|---|---|
| Operations | 551, each answered successfully by the real services in a test ([30](30-API-EXECUTION-COVERAGE.csv)) |
| Answers | Every one described and held against its description |
| Clients | TypeScript (strict) and Dart are generated, compiled and started in the Contracts workflow |
| Refusals | [error-codes.csv](error-codes.csv) |
| Examples | `postman/` |

`scripts/contracts/clients.sh <folder>` writes both clients.

## New since the last handoff

- `GET /auth/sessions`, `DELETE /auth/sessions/{id}`, `POST /auth/logout-all`. Show the devices under
  *Settings*.
- `POST /auth/logout` answers `204` and ends this device only. Say so on the button.
- After a sign-in on a new kind of device the customer gets an email. The app needs to do nothing.
- Binding steps with professionals (award, sign, pay) can answer `STEP_UP_REQUIRED`.
- `GET /professional-services/client/my-data/{section}` takes the section in capitals.
- The refund of a project payment has `state`, `amount_minor`, `currency` and a `receipt`; internal
  parts are gone.
- A scheduled payment of visits offers the pools to choose from in `GET …/payment`, and can answer
  `IDENTITY_CHECK_REQUIRED`: lead to the trust passport.
- Lists are never `null`.

## What a screen must expect

- What a list of the professional passport, the collected personal data and the reviews of a report contain depends
  on the section or profession; the contract leaves those entries open. Show them by their names.
- `next_actions` decides what can be done. A refusal with `409` says what has changed.
- Payment pages, emails, SMS, insurers and lenders were doubles in the tests. Their screens work
  against the sandbox as soon as the accounts exist ([24](24-EXTERNAL-ACTIVATION-REGISTER.md)).

## Not part of this

The Marketplace app itself, the frontend of the Centralized Admin and CosmicForge AI are separate assignments.
