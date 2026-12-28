# Frontend handoff

This describes behaviour. It is not a visual design, and no app or device was
certified.

## Base paths

| Client | Prefix |
|---|---|
| Professional app | `/api/v1/professional-services` |
| Marketplace customer | `/api/v1/marketplace/professional-services/offerings` and `/client/…` |
| Property owner | `/api/v1/owner/professional-services/…` |
| Company staff | `/api/v1/business/professional-services/…` |
| Property manager | `/api/v1/property-manager/professional-services/{OWNER\|BUSINESS}/{mandate_id}/…` |
| Client with a link | `/api/v1/professional-services/client-access/…` with `access_token` in the body |
| Institution's system | `/api/v1/professional-services/partner/v1/…` with `X-Institution-Key` |
| Property passport | `/api/v1/owner/properties/{id}/passport`, `/api/v1/business/properties/{id}/passport`, `/api/v1/marketplace/passports/{grant_id}` |

## Every request

- `Authorization: Bearer <access token>` of the domain that owns the prefix.
- `Idempotency-Key` on every operation marked `key`. Repeat a request with the same
  key after a timeout; a different body with the same key is refused.
- Send the `version` you read. A `409` with a version code means that somebody else
  changed the record: load it again and show the difference.
- Lists have `limit` and `cursor`; follow `next_cursor` until it is null.

## States of a screen

| State | What the server says | What to show |
|---|---|---|
| Loading | nothing yet | Skeleton; keep typed input |
| Empty | `items: []` | What the user can do next, if they have the permission |
| Wrong input | `400 INVALID_REQUEST` or `422`, with `details[].field` | The message beside the field |
| Signed out | `401` | Refresh once, then sign in |
| Fresh sign-in needed | `403 STEP_UP_REQUIRED` | `POST /auth/step-up` with the second factor (or, before one is set up, the code of `POST /auth/step-up/request`), then repeat with the same key. `MFA_REQUIRED` means that a second factor must be set up first |
| Not allowed | `403` | Who can do it; do not hide that the action exists |
| Not eligible | `403 NOT_ELIGIBLE` | The licence, region or expiry that is missing |
| Not found | `404` | Also used for records of others; do not say that it exists |
| Changed or not possible now | `409` | The message; reload |
| Another service is silent | `503` | "Not known yet", with a retry. Never show failure or success |
| Payment outcome unknown | charge state `UNKNOWN` | "We are checking"; do not offer to pay again |

## Screens

| Screen | Area below | Key states |
|---|---|---|
| Sign up, confirm, sign in, second factor, recovery, devices | Identity | `mfa_required`; account restricted; closed |
| Workspace switcher | Workspaces and firms | Personal, each firm; membership `ACTIVE`, `SUSPENDED`, `REVOKED`, `LEFT` |
| Firm, staff, branches, succession | Workspaces and firms | Firm `UNVERIFIED` to `VERIFIED` |
| Licences and cover | Qualifications | `DRAFT`, `SUBMITTED`, `UNDER_REVIEW`, `VERIFIED`, `REJECTED`, `EXPIRED`, `SUSPENDED` |
| Services and public card | Services and directory | Draft, published, hidden |
| Direct clients, leads | Clients and leads | Consent; link active or revoked |
| Requests, conflict check, quotes, negotiation | Requests and quotes | `OPEN`, `QUOTED`, `DECLINED`, `REFERRED` |
| Appointment terms and changes | Mandates | Waiting for signature, active, paused, ended |
| Calendar and visits | Calendar and visits | Proposed, confirmed, no-show; entry permission is separate |
| Data room | Data room | Requested, provided, unavailable, quarantined |
| Legal, title, survey, valuation, inspection, cost, monitoring, assessment, design, planning | the area of that name, and Specialist cases | Missing items; adverse findings |
| Report editor, signing, correction, withdrawal | Reports | Draft, final, signed, superseded, withdrawn, expired, quarantined |
| Construction workbench | Construction projects | Cycle refused; stale source version |
| Tenders and bids | Tenders, Tender issuers | Sealed until closing; late; awarded |
| Invoices, charges, statement | Invoices and payments | Approval waiting; collecting; unknown; paid; refunded |
| Time, tasks, rates, exports | Practice operations | Submitted, approved |
| Reviews, complaints | Reputation and complaints | Answer due; decision; appeal |
| Messages and calls | Conversations | Waiting for CF Meet; available; ended |
| Notices, language, accessibility | Notices and preferences | Channel not activated |
| Property passport | Property passports | Offered, accepted, withdrawn, expired |
| Remote client's timeline | Client timeline | One line per event, with its source |
| Courses, learning record, mentoring | Training, My learning, Mentorship and portfolio | Waiting for payment; attended; certificate revoked |
| Institution portfolios and batches | Institutions | Dry run; row errors; assigned |
| Plans, usage, figures | Commercial | Trial, active, past due, cancelled; figure unavailable |
| Assistance | Assistance | Off; waiting; ready for review; refused |
| Protected report | Protected reports | Keep the receipt; it cannot be recovered |
| Delegates, export, closure | Assistance and closing | What still blocks closing |
| Restrictions and decisions (staff) | Administration, Oversight, Authority decisions | through the Admin service |

## Files

- A client uploads through this service: `POST /files` answers where to send the
  bytes. Large drawings use `resumable: true`; `GET /files/{media_id}/parts` says which
  parts are missing after a break. Then `POST /files/{media_id}/complete` and wait for
  `READY`. A file that is not scanned cannot be used.
- Identity, licence and company files that go to Media directly need
  `access_classification: DOMAIN_RESTRICTED`; the default is for administrators only
  and answers `MEDIA_NOT_FOUND` here.
- Opening a file always asks for a purpose, records it, and gives a link that works
  for minutes. Never store the link.

## Rules worth a sentence on the screen

- **Paying.** Accepting an appointment, a report or a certificate never pays. The
  professional asks for a charge and the client approves that charge. For a company,
  the company path `/charges/{id}/company-approval` shows who approved and who may pay.
- **Paid elsewhere.** `external-payments` need `amount_minor` and `currency` equal to
  the charge. The other side confirms. After a client's rejection the firm cannot
  confirm it for them.
- **Who may name a property.** The server proves the client's right to a property,
  sale or project. A buyer without a record sends `property_label`.
- **Vendor work in a project.** The workbench shows supply contracts that Vendor and
  Artisan owns; ordering happens there.
- **Notices** contain no names, amounts or titles. Open the linked record:
  `link_type` and `link_id` give the screen.
- **One sign-in for owners and companies.** A person signs in once at
  `/api/v1/property-operations/auth/login`, selects a workspace and uses
  `/api/v1/property-operations/personal/professional-services/*` for their own
  property or `/api/v1/property-operations/business/professional-services/*` for the
  company. Each workspace has its own token. Send canonical property IDs. Accepting
  and paying need a recent second factor of the identity behind that workspace
  (`/auth/step-up`), and the company also needs its independent approval. The
  Owner and Business paths keep working. The full sequence is in
  `docs/implementation/property-operations-consolidation/frontend-handoff.md`.
- **Professionals keep their own sign-in.** A Property Operations token never opens
  `/api/v1/professional-services`, nor the reverse, even for the same email address.

## Institutions: partner API and callbacks

A key works for its scopes and portfolios only: `POST /partner/v1/portfolios/{id}/batches`,
`GET /partner/v1/batches/{id}`, `GET /partner/v1/portfolios/{id}/rows` and
`GET /partner/v1/exports/{id}`. A key has a quota; `429` says when to return. The same
batch reference is one batch, and people of the institution still approve it.

A callback is a `POST` with `CF-Webhook-Id`, `CF-Webhook-Timestamp`, `CF-Webhook-Version` and
`CF-Webhook-Signature`. The signature is `v1=` and the hex HMAC-SHA256 of
`<id>.<timestamp>.<body>` with the secret that is shown once. For a day after a rotation
the header has two signatures separated by a comma; one must match. Refuse old
timestamps, answer `2xx`, and treat a repeated id as the same event. The callback has
ids and states; read the record for the rest.
