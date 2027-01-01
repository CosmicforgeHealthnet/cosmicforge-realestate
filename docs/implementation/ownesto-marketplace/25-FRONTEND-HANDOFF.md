# Frontend handoff

Contract: `contracts/public/openapi/marketplace.yaml` (bodies, answers, enums), examples in
`postman/`. [18-API-COVERAGE.csv](18-API-COVERAGE.csv) lists all operations with fields and
rules, [error-codes.csv](error-codes.csv) the refusals. General rules for sign-in, tokens and
errors: [system handoff](../system-closure/FRONTEND_HANDOFF.md). What is proved and what is new:
[38](38-FRONTEND-READINESS.md). Clients for TypeScript and Dart:
`scripts/contracts/clients.sh <folder>`. The apps of owners, companies
and managers are built by others; everything here was added to their contracts, nothing changed.

## Rules for every screen

1. Send `Idempotency-Key` with every command; the same key when repeating it. Send `{}` when a
   command has no fields.
2. Show `next_actions`; do not work out from a state what is possible.
3. Send the `version` you read. On `VERSION_CONFLICT` read again and ask the person again.
4. Amounts are integers in minor units with a currency. Never add different currencies.
5. Show `notice`, `note` and `limits` where they stand; they are part of the promise.
6. A state or reason is a stable code and the key of its translation. Unknown codes: show the
   server's `message`.
7. Lists go on with `cursor=<next_cursor>`; an empty value ends them. An empty list is `[]`, never
   `null`. A choice the person left open is empty text.

| Answer | Do |
|---|---|
| `401` | Refresh once, then sign in |
| `403 STEP_UP_REQUIRED` | Ask for a code (`/auth/step-up`), then repeat with the same key. One code a minute: collect steps |
| `404` | Not there, or not for this person. Do not say which |
| `409` | Something changed or is not possible now; the code says what |
| `422` | The content is not accepted; `details` names the field |
| `429` | Wait `Retry-After` |
| `503` | Nothing happened. Keep what was typed and offer to repeat |

## Screens

| Screen | Operations |
|---|---|
| Home | `GET /home`, `/tasks`, `/calendar`, `/activity`, `/alerts` |
| Search, place | `/properties/categories`, `/properties/search`, `/properties/{id}` with `/cost`, `/area`, `/passport`, `/similar`, `/price-history` |
| Saved | `/saved-properties`, `/saved-searches`, `/property-comparisons`, `/property-preferences` |
| My deals | `/transactions`, `/transactions/{id}`, `/transactions/{id}/actions`, `/transactions/{id}/payment`, `/transactions/{id}/progress` |
| Start a deal | `/inquiries`, `/viewings`, `/applications`, `/letters-of-intent`, `/purchase-offers`, `/joint-ventures`, `/reservations`, `/checkouts` |
| My places | `/acquisitions`, `/projects`, `/stays`, `/utilities`, `/access`, `/resident-issues`, `/works-permissions`, `/occupancy-changes` |
| People | `/groups`, `/conversations`, `/place-reviews`, `/professional-services/client/…`, `/service-requests` |
| Money | `/payments/statement`, `/finance/products`, `/insurance/products`, `/partner-requests`, `/rewards` |
| Devices | `GET /auth/sessions`, `DELETE /auth/sessions/{id}`, `/auth/logout` (this device), `/auth/logout-all` |
| Me | `/me`, `/trust-passport`, `/me/ownesto-id`, `/account-links`, `/link-requests`, `/settings`, `/privacy`, `/account-closure-requests` |
| Help | `/help-requests`, `/protection-requests`, `/cases`, `/safety-shares` |

## Files

Upload at `/api/v1/media/uploads`, send the bytes to the address in the answer, then complete.
Use a file only when its state is `READY`.

| Purpose | Send |
|---|---|
| Identity or company paper | purpose `VERIFICATION_DOCUMENT` with `access_classification: DOMAIN_RESTRICTED` |
| Any other document | purpose `DOCUMENT` with a `document_type` in capitals |
| Picture | purpose `IMAGE` |

Links live for minutes; ask for a new one instead of storing it. Pictures of places take
`?size=THUMBNAIL`, `SMALL` or `LARGE`. When `marked` is `false`, show the given reference over the
document.

## Payment

`GET` the bill, show its parts, `POST` with the amount shown, open `checkout_url`. When the
customer comes back, or not, read the bill again until it says `RECEIVED` or a failure. Never
show success because the page closed.

## Property Operations: a purchase arrives

`GET /property-claims/candidates`, `POST /property-claims`, `GET /property-claims/{id}`,
`POST /property-claims/{id}/{confirm, correct, withdraw, contest}`; candidates appear only after a
link and the customer's consent at Marketplace. Received places stand in the usual property lists
of the owner or company. Owners and staff answer customers under
`/api/v1/property-operations/workspaces/{id}/…`: conversations, reviews, works permissions, access,
shared files, construction files and remedies. Their lists take `property_id`, either the number
the workspace shows or the one of the owner or company record; answers name the latter. The listing screen must show `legal_review` and the
reasons `PROOF_REQUIRED` and `PROOF_ENDED`; only the holder resumes a paused listing.

## To replace

`apps/marketplace/web/src/Buyer.jsx` asks for a password. There are none: `register`, `login` and
`otp/verify` under `/auth`.

## Left to the app

Biometric unlock, voice input (send the words), offline drafts, hiding the last screen, screen
reader order, contrast and text size, translations.
