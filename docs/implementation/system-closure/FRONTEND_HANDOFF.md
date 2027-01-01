# Front-end handoff

How any client works with this backend. It describes behaviour, not design. The exact
body, permission and answer of every operation is in the OpenAPI file of the service;
this page says which file, in which order, and what the answers mean.

## Where things are

One address for everything: the API gateway. Paths begin with `/api/v1/`.

| App for | Paths | Contract (`contracts/public/openapi/`) | Operations |
|---|---|---|---|
| Owners and companies: sign-in, workspaces, joint work | `/property-operations` | `property-operations.v1.yaml`, `property-operations-professional-services.yaml` | 236 + 318 |
| Owners: their properties | `/owner` | `individual-owner-domain.yaml`, `individual-owner.yaml` | 387 + 43 |
| Companies: their portfolio | `/business` | `business-operations.yaml` | 1,114 |
| Property managers | `/property-manager` | `property-manager.yaml` | 290 |
| Vendors and artisans | `/vendor-artisan` (`/artisan` is the same) | `artisan.yaml` | 1,104, each path counted twice |
| Professionals and institutions | `/professional-services` | `professional-services.yaml` | 681 |
| Customers: buyers, tenants, guests | `/marketplace` | `marketplace.yaml` | 551, see the [Marketplace handoff](../ownesto-marketplace/25-FRONTEND-HANDOFF.md) |
| Platform staff | `/admin` | `admin.yaml` | 257 |
| Everybody, with their own token | `/media`, `/notifications`, `/payments`, `/verification` | the file of that name | 5, 5, 29, 2 |

Examples: [`postman/`](../../../postman/README.md). More detail:
[owners and companies](../property-operations-consolidation/frontend-handoff.md#one-sign-in-for-personal-and-company-work),
[professionals](../professional-services/FRONTEND_HANDOFF.md) with every operation by
screen, [administration](../../architecture/ADMINISTRATION.md) with its permissions.

## Signing in

There are no passwords anywhere. Never show a password field, and call a lost contact
"prove who you are", never "reset".

**Owners and companies** use `/property-operations/auth/…`: one registration, whether
the person owns a flat or runs five companies.

1. `register` with `email`, `phone`, `display_name`, or `login` with an email or a phone.
   Both answer with a `challenge_id`, also for an unknown address.
2. `otp/verify` with the code. Follow `status`: `MFA_REQUIRED`, `SETUP_REQUIRED`,
   `SIGN_IN_REQUIRED` or `AUTHENTICATED`.
3. `GET /property-operations/workspaces/origins`, then
   `POST /property-operations/workspaces/{id}/switch` for the token of one workspace.
4. `POST /property-operations/companies` opens a company;
   `POST /property-operations/auth/invitations/accept` joins one. Nobody registers again.
5. For `/owner` and `/business` paths, ask `POST /property-operations/auth/origin-access`
   for their token.

Keep one token for the session and one for each open workspace. On a switch, drop
everything cached from the workspace before.

**Vendors, artisans, professionals, customers and staff** have the same steps under
their own prefix, for example `/marketplace/auth/`: `register`, `login`, `otp/verify`,
`refresh`, `logout`. **Property managers** use `otp/request` where the others use
`login`. A person who is both an owner and a professional has two accounts, on purpose:
a token of one app is refused by the others.

| Rule | Value |
|---|---|
| Code | Works once, for ten minutes; too many wrong tries end it |
| Access token | 15 minutes; on `401` call `refresh` once, then repeat the request |
| Refresh token | Changes on every use. Using an old one ends the session, so let only one refresh run at a time |
| Second factor or fresh code | On `403 STEP_UP_REQUIRED` ask for it, then repeat with the **same** `Idempotency-Key`. Admin takes it in the header `X-MFA-Code` |
| Lost email and phone | `…/auth/identity-recovery`: new contact, document and photo, then a person decides. It takes time; show the state |
| Old password routes | `410`; remove the screens |

## Every request

| Header | When |
|---|---|
| `Authorization: Bearer …` | Always, except public search. Do not send another app's token to public search either: it answers `403` |
| `Idempotency-Key` | On every operation where the contract lists it. Make one per press of the button and keep it for repeats. The same key with another body is refused |
| `If-Match` or `version` | Where the contract asks. Send what was read; a `409` means that somebody was faster: load again and show the difference |

Money is an integer in the smallest unit (`amount_minor`) with a `currency`. Times are
UTC in ISO 8601. Identifiers are opaque.

Lists come in two forms, so read the contract: `/owner` and the property lists of
`/property-operations` answer `{"data": […], "page": {"next_cursor", "has_more"}}`; most
others answer `{"data": {"items": […], "next_cursor"}}`. Send the cursor back unchanged
and stop when it is empty.

## Answers

Every error looks like this, and `request_id` is what support needs:

```json
{"error": {"code": "PROPERTY_NOT_FOUND", "message": "Property not found.", "request_id": "…", "details": []}}
```

| Status | Meaning | Show |
|---|---|---|
| `400`, `422` | Wrong input; `details` names the field | The message at the field |
| `401` | Signed out | Refresh once, then sign in |
| `403` | Not allowed, or a proof is missing | By `code`: `STEP_UP_REQUIRED`, `MFA_REQUIRED`, `NOT_ELIGIBLE`, `ARTISAN_APPROVAL_REQUIRED`; otherwise who can do it |
| `404` | Not there, or not yours | Offer another workspace; do not say that it exists |
| `409` | Changed meanwhile, or not possible in this state | The message, and load again |
| `410` | The route was retired | A client error: the app is old |
| `429` | Too fast; `Retry-After` in seconds | Wait, then repeat |
| `502`, `503` | A service or provider is silent | "Not known yet" with a retry. Never success, never failure |

Limits per minute, unless the operator changes them: 120 public, 600 signed in, 10 on
sign-in routes, 30 uploads.

## States

[states.csv](states.csv) lists every state that the databases allow, by service and
record. **Read the state from the answer; never work it out in the app**, and show an
unknown one as "in progress". Changes happen only through the named operation
(`/publish`, `/approve`, `/cancel`); an impossible one answers `409`. The ones that
most screens need:

| Record | States, in the usual order |
|---|---|
| Verification | `DRAFT` → `SUBMITTED` → `PROCESSING` → (`MANUAL_REVIEW`) → `VERIFIED` or `REJECTED`; later `EXPIRED` |
| File | `INITIATED` → `UPLOAD_PENDING` → `UPLOADED` → `SCANNING` → `READY` or `REJECTED` |
| Owner's listing | `DRAFT` → `READY_FOR_REVIEW` → `PUBLISHED` ↔ `PAUSED` → `WITHDRAWN`, `ARCHIVED` |
| Company's listing | `DRAFT` → `REVIEW` → `APPROVED` → `PUBLISHED` ↔ `PAUSED` → `WITHDRAWN`, `ARCHIVED` |
| Company's reservation | `INQUIRY`, `HOLD` → `PENDING_PAYMENT` or `PENDING_APPROVAL` → `CONFIRMED` → `CHECKED_IN` → `CHECKED_OUT` → `COMPLETED`; or `CANCELLED`, `NO_SHOW`, `REJECTED`, `EXPIRED`, `DISPUTED` |
| Owner's tenancy | `PENDING_MOVE_IN` → `ACTIVE` → (`RENEWAL_PENDING`) → `TERMINATION_PENDING` → `MOVE_OUT_PENDING` → `ENDED` |
| Owner's sale | `INQUIRY` → `OFFERING` → `OFFER_ACCEPTED` → `DUE_DILIGENCE` → `CONTRACTING` → `CONDITIONS_PENDING` → `CLOSING` → `COMPLETED`; or `CANCELLED`, `FAILED`, `DISPUTED` |
| Manager's mandate | `OFFERED` → `ACTIVE` or `DECLINED`; `SUSPENDED`, `REVOKED`, `EXPIRED` |
| Professional's mandate | `PENDING` → `ACTIVE` ↔ `PAUSED` → `COMPLETED` → `CLOSED`; or `TERMINATED`, `EXPIRED` |
| Customer's checkout | `QUOTED` → `HELD` → `PAYMENT_PENDING` → `CONFIRMED` → `COMPLETED`; or `PAYMENT_FAILED`, `EXPIRED`, `CANCELLED` |
| Payment | `INITIALIZED`, `PENDING`, `PROCESSING` → `VERIFIED_SUCCESS` or `VERIFIED_FAILURE`; `UNKNOWN_OUTCOME` and `RECONCILIATION_EXCEPTION` are neither |

## Work, step by step

Paths without `/api/v1`. Every step is also walked by a test in [JOURNEYS.md](JOURNEYS.md).

| Goal | Order |
|---|---|
| Prove a person, company or property | Upload the files, submit in the app's own area, then read `GET /verification/cases/{verification_id}` or the state on the record. Without a provider a person decides, so it may take days |
| Publish an owner's property | `POST /owner/properties`, proof of authority, `POST /owner/listings`, `PUT /owner/listings/{listing_id}/pricing`, `POST /owner/listings/{listing_id}/preview`, `POST /owner/listings/{listing_id}/publish`. Publication without verified authority is refused |
| Publish a company's property | `POST /business/listings`, `GET /business/listings/{id}/readiness` shows what is missing, `POST /business/listings/{id}/submit`, `…/submit-approval`, `…/publish` |
| Let a home | `POST /owner/applications/{application_id}/decision`, `…/offer`, `POST /owner/agreements`, `…/send-for-signature`, `…/activate`, `POST /owner/tenancies/{tenancy_id}/move-in` |
| Sell | `POST /owner/transactions/sales`, offers, data room, due diligence, `…/advance` for each stage, `…/ownership-transfer`. For companies `/business/sales` with `…/transitions` |
| Short stay, owner | Customer: `POST /marketplace/personal/shortlets/quote`, `POST /marketplace/personal/shortlets/bookings` |
| Hotel or company stay | `POST /business/reservations`, `…/confirm`, `…/check-in`, `…/check-out`; customers through a Marketplace checkout and `POST /marketplace/checkouts/{id}/pay` |
| Give a property to a manager | Owner or company offers an assignment; the manager answers with `POST /property-manager/owner-mandates/{id}/accept` or `POST /property-manager/mandates/{id}/accept`. The mandate lists what they may do and up to which amount |
| Hire a professional | Request, conflict check, quote, `POST /marketplace/professional-services/client/quotes/{id}/accept`, mandate, report. Owners and companies do the same under `/property-operations/personal/professional-services` and `/property-operations/business/professional-services` |
| Build or renovate | `POST /property-operations/personal/project-authorizations` fixes scope and ceiling, `…/approve`, then orders and jobs of vendors and artisans, `…/payments/authorize` for each instalment, `…/handover` |
| Sell goods or do trade work | Open a workspace (`POST /vendor-artisan/workspaces`), submit company and trade for approval. Before approval new work answers `403 ARTISAN_APPROVAL_REQUIRED` |
| Company approvals | `GET /business/approvals`, `POST /business/approvals/{id}/decision`. The person who asked cannot approve |

**Permissions.** The backend decides on each request. Use the permissions in the
session or workspace answer to hide or disable buttons, and still expect `403`.

## Files

1. `POST /media/uploads` (or the upload route of the app's own area, where the contract
   has one) with the class, size and type.
2. `PUT` the bytes to `upload.url` with exactly the headers in the answer. The link
   works for 15 minutes.
3. `POST /media/{media_id}/complete`, then poll `GET /media/{media_id}` until `READY`
   or `REJECTED`. Nothing can be attached before `READY`.
4. `POST /media/{media_id}/download-url` gives a link for 5 minutes. Never store it.

| Class | Largest file |
|---|---|
| `IMAGE` | 15 MiB |
| `VIDEO` | 200 MiB |
| `DOCUMENT` | 25 MiB |
| `VERIFICATION_DOCUMENT` | 15 MiB |
| `DESIGN_MODEL` | 500 MiB |

Large files: start with `resumable: true`, ask `POST /media/{media_id}/upload-parts` for
links to the missing 8 MiB parts, send them, and ask again after a broken connection.

## Paying

1. The app's own area creates the payment for one exact, accepted price. The price
   comes from the server; the app never sends its own.
2. Open the checkout address from the answer in the browser. No card data touches the app.
3. The return from that page proves nothing. Poll the record until `VERIFIED_SUCCESS`
   or `VERIFIED_FAILURE`.
4. While it is open or unknown say "We are checking" and do not offer to pay again.

Accepting work, a report or a delivery never pays for it: paying is its own button with
its own confirmation. Refunds have states of their own. A test provider answers today;
real money is refused by the code until finance approves it.

## Messages and updates

- `GET` and `PUT /notifications/preferences`; `POST /notifications/push-endpoints` after sign-in and
  `DELETE` before sign-out. Sign-in codes and safety notices cannot be turned off.
- Notices hold no names or amounts, only a link to the record.
- **There is no live connection** (no WebSocket, no server-sent events). Refresh when
  the screen opens and when a push arrives, and poll only what is changing: every 2 to
  5 seconds for a scan or payment, slower after a minute, then stop.

## Works only after activation

The screens can be built; until then the backend says so and never pretends.

| Feature | Today |
|---|---|
| Codes by SMS and email, push | Need Termii, a mail provider, Firebase |
| Real payments, payouts and refunds | Test mode only |
| Automatic identity checks | A person decides |
| Meetings and calls (CF Meet) | The work goes on; the conversation shows that it waits |
| WhatsApp, channel managers, door locks, electronic signature by a provider | No provider chosen |
| CosmicForge AI | Off; hide it |

Details: [EXTERNAL_ACTIVATION_REGISTER.md](EXTERNAL_ACTIVATION_REGISTER.md).
