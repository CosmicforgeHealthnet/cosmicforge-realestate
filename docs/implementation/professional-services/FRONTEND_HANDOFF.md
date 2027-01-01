<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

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

## Operations by screen area

The OpenAPI document `contracts/public/openapi/professional-services.yaml` and the
Postman collection hold every request, answer and example. `key` means that the
`Idempotency-Key` header is required; `fresh` means a recent sign-in; `second factor`
means that a second factor is needed.

### Administration

Tests: TestPS32ScaleRecoveryAndConsistency, TestPS32OperationsShowAndRetry, TestPS32AlertRules, TestBreakerRestsAndRecovers.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /professionals/learning/courses` | internal |  |  | Courses that claim CPD credit |
| `POST /professionals/learning/courses/{id}/accreditation` | internal |  | key | Decide whether a course may give CPD credit |
| `GET /professionals/learning/cpd-claims` | internal |  |  | Claims to decide |
| `POST /professionals/learning/cpd-claims/{id}/decide` | internal |  | key | Decide a claim on its proof |
| `POST /professionals/learning/cpd-rules` | internal |  | key | Record a documented CPD rule or its next revision |
| `GET /professionals/quality/challenges` | internal |  |  | Challenges to decide |
| `GET /professionals/quality/complaints` | internal |  |  | Escalated and decided complaints |
| `POST /professionals/quality/decisions` | internal |  | key | Decide one exact version of a challenge, complaint or protected report |
| `GET /professionals/quality/protected-reports` | internal |  |  | Protected reports |
| `GET /professionals/quality/protected-reports/{id}` | internal |  |  | One protected report with its messages |

### Architecture and engineering

Tests: TestPS22DesignEngineeringRevisionControl, TestDrawingContentIsChecked, TestResumableDrawing.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/calculations` | actor | case.edit | key | Record an engineering calculation |
| `PUT /cases/{id}/calculations/{entry_id}` | actor | case.edit | key | Change an engineering calculation |
| `PUT /cases/{id}/design` | actor | case.edit | key | Change the design case details |
| `POST /cases/{id}/drawings` | actor | case.edit | key | Record a drawing or model revision |
| `PUT /cases/{id}/drawings/{entry_id}` | actor | case.edit | key | Change a drawing or model revision |
| `POST /cases/{id}/markups` | actor | case.edit | key | Record a remark, question or clash on a drawing |
| `PUT /cases/{id}/markups/{entry_id}` | actor | case.edit | key | Change a remark, question or clash on a drawing |
| `POST /cases/{id}/records/{entry_id}/approve` | actor | case.edit | key | Approve a drawing or calculation of a colleague; an approved drawing replaces its earlier revision |
| `POST /cases/{id}/records/{entry_id}/submit` | actor | case.edit | key | Ask the client to approve one exact drawing revision |
| `POST /mandates/{id}/cases/design` | actor | case.edit | key | Open a design case |

### Assistance

Tests: TestPS26AIConsentAndHumanApproval, TestPS26OffByDefault, TestPS26SearchKeepsToPermittedWork.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /ai` | actor | ai.assist |  | Whether assistance is connected and allowed |
| `GET /ai/jobs/{id}` | actor | ai.assist |  | A request and its suggestions, if every right still holds |
| `POST /ai/jobs/{id}/delete` | actor | ai.assist | key | Delete a request's content here and at the central service |
| `POST /ai/jobs/{id}/review` | actor | ai.review | key | Accept, rewrite or reject a suggestion; only a draft report can take it |
| `PUT /ai/policy` | actor | ai.manage | key, fresh | Allow assistance for named uses; off by default |
| `GET /commissions/mandates/{id}/ai-consent` | actor | institution.manage |  | Whether the client agrees to assistance (as a commissioning firm) |
| `POST /commissions/mandates/{id}/ai-consent` | actor | institution.manage | key | Agree to assistance on this mandate, or end it and delete what was made (as a commissioning firm) |
| `GET /mandates/{id}/ai-jobs` | actor | ai.assist |  | Your requests on a mandate, without content |
| `POST /mandates/{id}/ai-jobs` | actor | ai.assist | key | Ask for a suggestion from chosen, permitted sources |
| `GET /professionals/mandates/{id}/ai-consent` | internal |  |  | Whether the client agrees to assistance |
| `POST /professionals/mandates/{id}/ai-consent` | internal |  | key | Agree to assistance on this mandate, or end it and delete what was made |
| `POST /client-access/mandates/{id}/ai-consent` | public |  |  | Agree to assistance on this mandate, or end it and delete what was made (private link) |
| `POST /client-access/mandates/{id}/ai-consent/read` | public |  |  | Whether the client agrees to assistance (private link) |

### Assistance and closing

Tests: TestPS20AccessibleAssistedClosure.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /account/closure` | actor |  |  | What stands in the way of closing my account |
| `GET /account/data/{section}` | actor |  |  | A copy of my own data |
| `GET /assistance` | actor |  |  | People I may help |
| `POST /assistance/{id}/accept` | actor |  | key | Accept to help; I act under my own name |
| `POST /assistance/{id}/decline` | actor |  | key | Decline to help |
| `GET /assistants` | actor |  |  | People who may help me |
| `POST /assistants` | actor | workspace.view | key, fresh | Invite a helper for a purpose and a time |
| `POST /assistants/{id}/end` | actor |  | key | End the help, as the professional or as the helper |
| `POST /exports` | actor | export.create | key, fresh | Prepare an export of records I may read |
| `GET /exports/{id}/{section}` | actor | export.create |  | Read one section of an export |
| `GET /firm/closure` | actor | account.close |  | What stands in the way of closing the firm |
| `POST /sync/status` | actor | workspace.view | key | Which offline drafts reached the server |

### Authority decisions

Tests: TestPS19PrivacyDisputeAndFraudControls, TestPS19QuarantineDecisions.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /professionals/holds` | internal |  | key | Place a hold by decision |
| `POST /professionals/holds/{id}/release` | internal |  | key | Release a hold by decision |

### Calendar and visits

Tests: TestPS15CalendarConcurrencyAndVisit, TestPS15ClockChanges.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /availability` | actor | calendar.view |  | My working hours in this workspace |
| `PUT /availability` | actor | calendar.manage | key | Replace my working hours |
| `GET /bookings` | actor | calendar.view |  | The calendar of a period |
| `POST /bookings` | actor | calendar.manage | key | Propose a time, or block it for leave or internal work |
| `GET /bookings/busy` | actor | calendar.view |  | Committed time of colleagues and resources, without details |
| `GET /bookings/{id}` | actor | calendar.view |  | One booking with access and visit history |
| `POST /bookings/{id}/confirm` | actor | calendar.manage | key | Confirm a time that no client has to confirm |
| `POST /bookings/{id}/finish` | actor | calendar.manage | key | Cancel, complete or mark as missed |
| `POST /bookings/{id}/no-show-fee` | actor | calendar.manage | key | Ask the client to accept the agreed fee for a missed appointment |
| `POST /bookings/{id}/reschedule` | actor | calendar.manage | key | Propose another time; earlier access permission ends |
| `POST /bookings/{id}/visit` | actor | calendar.manage | key | Check in or out, or record a delay, lack of access or a safety problem |
| `GET /resources` | actor | calendar.view |  | Rooms, vehicles and instruments |
| `POST /resources` | actor | calendar.manage | key | Add a resource |

### Client timeline

Tests: TestPS28RemoteAcquisitionToManagement, TestProfessionalRemoteOwnerRealProcess.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /commissions/timeline` | actor | institution.manage |  | Follow all your professional work for a property or project (as a commissioning firm) |
| `GET /professionals/timeline` | internal |  |  | Follow all your professional work for a property or project |
| `POST /client-access/timeline/read` | public |  |  | Follow all your professional work for a property or project (private link) |

### Clients and leads

Tests: TestPS21FirmCRMERPAndIsolation, TestPS21OffPlatformClient.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /clients` | actor | client.view |  | List clients |
| `POST /clients` | actor | client.manage | key | Add an off-platform client; no platform identity is created |
| `GET /clients/{id}` | actor | client.view |  | One client |
| `PUT /clients/{id}` | actor | client.manage | key | Change a client |
| `DELETE /clients/{id}/access` | actor | client.manage | key | Withdraw the private access link |
| `POST /clients/{id}/access` | actor | client.manage |  | Create a private access link; the previous one stops working |
| `POST /clients/{id}/state` | actor | client.manage | key | Activate, deactivate or archive a client |
| `GET /leads` | actor | client.view |  | List leads |
| `POST /leads` | actor | client.manage | key | Add a lead |
| `PUT /leads/{id}` | actor | client.manage | key | Change a lead |
| `POST /leads/{id}/state` | actor | client.manage | key | Move a lead through the pipeline |

### Clients of professionals

Tests: covered with the area that offers the operation.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /commissions/approvals/{id}/decide` | actor | institution.manage | key | Approve or decline one exact request; this does not authorise a payment (as a commissioning firm) |
| `GET /commissions/bookings` | actor | institution.manage |  | My appointments with professionals (as a commissioning firm) |
| `POST /commissions/bookings/{id}/answer` | actor | institution.manage | key | Confirm or cancel a time, and permit entry for a visit (as a commissioning firm) |
| `GET /commissions/charges/{id}` | actor | institution.manage |  | One exact charge of an issued invoice (as a commissioning firm) |
| `POST /commissions/charges/{id}/answer` | actor | institution.manage | key | Approve or decline one exact charge; approval pays nothing (as a commissioning firm) |
| `POST /commissions/charges/{id}/dispute` | actor | institution.manage | key | Dispute a charge, or withdraw the dispute (as a commissioning firm) |
| `GET /commissions/complaints` | actor | institution.manage |  | My complaints (as a commissioning firm) |
| `POST /commissions/complaints/{id}/appeal` | actor | institution.manage | key | Appeal a dismissed complaint once (as a commissioning firm) |
| `POST /commissions/complaints/{id}/settle` | actor | institution.manage | key | Accept the proposal, withdraw or escalate (as a commissioning firm) |
| `POST /commissions/conversations` | actor | institution.manage | key | Open the conversation of a matter and say how I may be reached (as a commissioning firm) |
| `GET /commissions/conversations/{id}` | actor | institution.manage |  | My access to a conversation and how to join in CF Meet (as a commissioning firm) |
| `POST /commissions/conversations/{id}/consent` | actor | institution.manage | key | Change how I may be reached (as a commissioning firm) |
| `POST /commissions/conversations/{id}/leave` | actor | institution.manage | key | Leave a conversation (as a commissioning firm) |
| `POST /commissions/escalations/{id}/acknowledge` | actor | institution.manage | key | Confirm that I read a safety warning (as a commissioning firm) |
| `POST /commissions/evidence/{id}/file` | actor | institution.manage | key | Provide a requested document from my own files (as a commissioning firm) |
| `POST /commissions/external-payments/{id}/confirm` | actor | institution.manage | key | Confirm or reject a payment recorded as made elsewhere (as a commissioning firm) |
| `POST /commissions/files` | actor | institution.manage | key | Start to upload a file for professional work (as a commissioning firm) |
| `GET /commissions/files/{media_id}` | actor | institution.manage |  | Whether my uploaded file has been scanned (as a commissioning firm) |
| `POST /commissions/files/{media_id}/complete` | actor | institution.manage | key | Say that all parts of my file were sent (as a commissioning firm) |
| `GET /commissions/files/{media_id}/parts` | actor | institution.manage |  | Parts of my upload that are still missing, with links (as a commissioning firm) |
| `GET /commissions/invoices/{id}` | actor | institution.manage |  | One issued invoice with its charges (as a commissioning firm) |
| `GET /commissions/mandates` | actor | institution.manage |  | List my mandates (as a commissioning firm) |
| `GET /commissions/mandates/{id}` | actor | institution.manage |  | One mandate with its team and changes (as a commissioning firm) |
| `GET /commissions/mandates/{id}/approvals` | actor | institution.manage |  | What I am asked to approve (as a commissioning firm) |
| `POST /commissions/mandates/{id}/changes/{change_id}/answer` | actor | institution.manage | key | Accept or decline one exact change (as a commissioning firm) |
| `POST /commissions/mandates/{id}/complaints` | actor | institution.manage | key | Complain about a mandate; its records are then kept (as a commissioning firm) |
| `GET /commissions/mandates/{id}/escalations` | actor | institution.manage |  | Safety warnings about my property (as a commissioning firm) |
| `GET /commissions/mandates/{id}/evidence` | actor | institution.manage |  | Documents shared with me or requested from me (as a commissioning firm) |
| `POST /commissions/mandates/{id}/handover` | actor | institution.manage | key | Give my file to the professional who takes over (as a commissioning firm) |
| `GET /commissions/mandates/{id}/invoices` | actor | institution.manage |  | Issued invoices of a mandate (as a commissioning firm) |
| `GET /commissions/mandates/{id}/questions` | actor | institution.manage |  | Questions in the data room (as a commissioning firm) |
| `POST /commissions/mandates/{id}/questions` | actor | institution.manage | key | Ask the professional (as a commissioning firm) |
| `POST /commissions/mandates/{id}/questions/{question_id}/answer` | actor | institution.manage | key | Answer the professional (as a commissioning firm) |
| `POST /commissions/mandates/{id}/review` | actor | institution.manage | key | Review finished work, or change the review (as a commissioning firm) |
| `POST /commissions/mandates/{id}/review/object` | actor | institution.manage | key | Object to the hiding of my review (as a commissioning firm) |
| `POST /commissions/mandates/{id}/review/withdraw` | actor | institution.manage | key | Withdraw my review (as a commissioning firm) |
| `POST /commissions/mandates/{id}/terminate` | actor | institution.manage | key | End a mandate (as a commissioning firm) |
| `GET /commissions/my-data/{section}` | actor | institution.manage |  | A copy of my own data as a client (as a commissioning firm) |
| `GET /commissions/portfolio-requests/{id}` | actor | institution.manage |  | The exact text a professional wants to show (as a commissioning firm) |
| `POST /commissions/portfolio-requests/{id}/answer` | actor | institution.manage | key | Permit or refuse it, or take the permission back (as a commissioning firm) |
| `POST /commissions/quotes/{id}/accept` | actor | institution.manage | key | Accept one exact quote; this does not authorise a payment (as a commissioning firm) |
| `POST /commissions/quotes/{id}/decline` | actor | institution.manage | key | Decline a quote (as a commissioning firm) |
| `GET /commissions/reports` | actor | institution.manage |  | Reports delivered to me (as a commissioning firm) |
| `GET /commissions/reports/{id}` | actor | institution.manage |  | A delivered report with its proof; the reading is recorded (as a commissioning firm) |
| `POST /commissions/reports/{id}/acknowledge` | actor | institution.manage | key | Confirm receipt of exact bytes (as a commissioning firm) |
| `POST /commissions/reports/{id}/query` | actor | institution.manage | key | Ask for a clarification or correction (as a commissioning firm) |
| `GET /commissions/requests` | actor | institution.manage |  | List my requests (as a commissioning firm) |
| `POST /commissions/requests` | actor | institution.manage | key | Ask a listed professional or firm for a quote (as a commissioning firm) |
| `GET /commissions/requests/{id}` | actor | institution.manage |  | One request with its issued quotes (as a commissioning firm) |
| `GET /commissions/requests/{id}/conflict` | actor | institution.manage |  | The conflict disclosure of a request (as a commissioning firm) |
| `POST /commissions/requests/{id}/conflict/waive` | actor | institution.manage | key | Consent to a disclosed conflict that may be waived (as a commissioning firm) |
| `POST /commissions/requests/{id}/messages` | actor | institution.manage | key | Ask or answer a clarification (as a commissioning firm) |
| `POST /commissions/requests/{id}/withdraw` | actor | institution.manage | key | Withdraw a request (as a commissioning firm) |
| `POST /professionals/approvals/{id}/decide` | internal |  | key | Approve or decline one exact request; this does not authorise a payment |
| `GET /professionals/bookings` | internal |  |  | My appointments with professionals |
| `POST /professionals/bookings/{id}/answer` | internal |  | key | Confirm or cancel a time, and permit entry for a visit |
| `GET /professionals/charges/{id}` | internal |  |  | One exact charge of an issued invoice |
| `POST /professionals/charges/{id}/answer` | internal |  | key | Approve or decline one exact charge; approval pays nothing |
| `POST /professionals/charges/{id}/dispute` | internal |  | key | Dispute a charge, or withdraw the dispute |
| `POST /professionals/charges/{id}/payment` | internal |  | key | Report the collection; amounts are read from Payment |
| `POST /professionals/charges/{id}/payment-terms` | internal |  | key | Exact terms to collect an approved charge |
| `GET /professionals/complaints` | internal |  |  | My complaints |
| `POST /professionals/complaints/{id}/appeal` | internal |  | key | Appeal a dismissed complaint once |
| `POST /professionals/complaints/{id}/settle` | internal |  | key | Accept the proposal, withdraw or escalate |
| `POST /professionals/conversations` | internal |  | key | Open the conversation of a matter and say how I may be reached |
| `GET /professionals/conversations/{id}` | internal |  |  | My access to a conversation and how to join in CF Meet |
| `POST /professionals/conversations/{id}/consent` | internal |  | key | Change how I may be reached |
| `POST /professionals/conversations/{id}/leave` | internal |  | key | Leave a conversation |
| `POST /professionals/escalations/{id}/acknowledge` | internal |  | key | Confirm that I read a safety warning |
| `POST /professionals/evidence/{id}/download` | internal |  |  | Open a shared document; the access is recorded |
| `POST /professionals/evidence/{id}/file` | internal |  | key | Provide a requested document from my own files |
| `POST /professionals/external-payments/{id}/confirm` | internal |  | key | Confirm or reject a payment recorded as made elsewhere |
| `POST /professionals/files` | internal |  | key | Start to upload a file for professional work |
| `GET /professionals/files/{media_id}` | internal |  |  | Whether my uploaded file has been scanned |
| `POST /professionals/files/{media_id}/complete` | internal |  | key | Say that all parts of my file were sent |
| `GET /professionals/files/{media_id}/parts` | internal |  |  | Parts of my upload that are still missing, with links |
| `GET /professionals/invoices/{id}` | internal |  |  | One issued invoice with its charges |
| `GET /professionals/mandates` | internal |  |  | List my mandates |
| `GET /professionals/mandates/{id}` | internal |  |  | One mandate with its team and changes |
| `GET /professionals/mandates/{id}/approvals` | internal |  |  | What I am asked to approve |
| `POST /professionals/mandates/{id}/changes/{change_id}/answer` | internal |  | key | Accept or decline one exact change |
| `POST /professionals/mandates/{id}/complaints` | internal |  | key | Complain about a mandate; its records are then kept |
| `GET /professionals/mandates/{id}/escalations` | internal |  |  | Safety warnings about my property |
| `GET /professionals/mandates/{id}/evidence` | internal |  |  | Documents shared with me or requested from me |
| `POST /professionals/mandates/{id}/handover` | internal |  | key | Give my file to the professional who takes over |
| `GET /professionals/mandates/{id}/invoices` | internal |  |  | Issued invoices of a mandate |
| `GET /professionals/mandates/{id}/questions` | internal |  |  | Questions in the data room |
| `POST /professionals/mandates/{id}/questions` | internal |  | key | Ask the professional |
| `POST /professionals/mandates/{id}/questions/{question_id}/answer` | internal |  | key | Answer the professional |
| `POST /professionals/mandates/{id}/review` | internal |  | key | Review finished work, or change the review |
| `POST /professionals/mandates/{id}/review/object` | internal |  | key | Object to the hiding of my review |
| `POST /professionals/mandates/{id}/review/withdraw` | internal |  | key | Withdraw my review |
| `POST /professionals/mandates/{id}/terminate` | internal |  | key | End a mandate |
| `GET /professionals/my-data/{section}` | internal |  |  | A copy of my own data as a client |
| `GET /professionals/portfolio-requests/{id}` | internal |  |  | The exact text a professional wants to show |
| `POST /professionals/portfolio-requests/{id}/answer` | internal |  | key | Permit or refuse it, or take the permission back |
| `POST /professionals/quotes/{id}/accept` | internal |  | key | Accept one exact quote; this does not authorise a payment |
| `POST /professionals/quotes/{id}/decline` | internal |  | key | Decline a quote |
| `GET /professionals/reports` | internal |  |  | Reports delivered to me |
| `GET /professionals/reports/{id}` | internal |  |  | A delivered report with its proof; the reading is recorded |
| `POST /professionals/reports/{id}/acknowledge` | internal |  | key | Confirm receipt of exact bytes |
| `POST /professionals/reports/{id}/files/{evidence_id}/download` | internal |  |  | Open an attachment of a delivered report |
| `POST /professionals/reports/{id}/query` | internal |  | key | Ask for a clarification or correction |
| `GET /professionals/requests` | internal |  |  | List my requests |
| `POST /professionals/requests` | internal |  | key | Ask a listed professional or firm for a quote |
| `GET /professionals/requests/{id}` | internal |  |  | One request with its issued quotes |
| `GET /professionals/requests/{id}/conflict` | internal |  |  | The conflict disclosure of a request |
| `POST /professionals/requests/{id}/conflict/waive` | internal |  | key | Consent to a disclosed conflict that may be waived |
| `POST /professionals/requests/{id}/messages` | internal |  | key | Ask or answer a clarification |
| `POST /professionals/requests/{id}/withdraw` | internal |  | key | Withdraw a request |
| `POST /client-access/approvals/{id}/decide` | public |  |  | Approve or decline one exact request; this does not authorise a payment (private link) |
| `POST /client-access/bookings/read` | public |  |  | My appointments with professionals (private link) |
| `POST /client-access/bookings/{id}/answer` | public |  |  | Confirm or cancel a time, and permit entry for a visit (private link) |
| `POST /client-access/charges/{id}/answer` | public |  |  | Approve or decline one exact charge; approval pays nothing (private link) |
| `POST /client-access/charges/{id}/dispute` | public |  |  | Dispute a charge, or withdraw the dispute (private link) |
| `POST /client-access/charges/{id}/read` | public |  |  | One exact charge of an issued invoice (private link) |
| `POST /client-access/complaints/read` | public |  |  | My complaints (private link) |
| `POST /client-access/complaints/{id}/appeal` | public |  |  | Appeal a dismissed complaint once (private link) |
| `POST /client-access/complaints/{id}/settle` | public |  |  | Accept the proposal, withdraw or escalate (private link) |
| `POST /client-access/escalations/{id}/acknowledge` | public |  |  | Confirm that I read a safety warning (private link) |
| `POST /client-access/evidence/uploads/complete` | public |  |  | Say that the upload is complete (private link) |
| `POST /client-access/evidence/{id}/download` | public |  |  | Open a shared document; the access is recorded (private link) |
| `POST /client-access/evidence/{id}/file` | public |  |  | Provide a requested document from my own files (private link) |
| `POST /client-access/evidence/{id}/upload` | public |  |  | Get an address to upload a requested document (private link) |
| `POST /client-access/external-payments/{id}/confirm` | public |  |  | Confirm or reject a payment recorded as made elsewhere (private link) |
| `POST /client-access/files` | public |  |  | Start to upload a file for professional work (private link) |
| `POST /client-access/files/{media_id}/complete` | public |  |  | Say that all parts of my file were sent (private link) |
| `POST /client-access/files/{media_id}/parts/read` | public |  |  | Parts of my upload that are still missing, with links (private link) |
| `POST /client-access/files/{media_id}/read` | public |  |  | Whether my uploaded file has been scanned (private link) |
| `POST /client-access/invoices/{id}/read` | public |  |  | One issued invoice with its charges (private link) |
| `POST /client-access/mandates/read` | public |  |  | List my mandates (private link) |
| `POST /client-access/mandates/{id}/approvals/read` | public |  |  | What I am asked to approve (private link) |
| `POST /client-access/mandates/{id}/changes/{change_id}/answer` | public |  |  | Accept or decline one exact change (private link) |
| `POST /client-access/mandates/{id}/complaints` | public |  |  | Complain about a mandate; its records are then kept (private link) |
| `POST /client-access/mandates/{id}/escalations/read` | public |  |  | Safety warnings about my property (private link) |
| `POST /client-access/mandates/{id}/evidence/read` | public |  |  | Documents shared with me or requested from me (private link) |
| `POST /client-access/mandates/{id}/handover` | public |  |  | Give my file to the professional who takes over (private link) |
| `POST /client-access/mandates/{id}/invoices/read` | public |  |  | Issued invoices of a mandate (private link) |
| `POST /client-access/mandates/{id}/questions` | public |  |  | Ask the professional (private link) |
| `POST /client-access/mandates/{id}/questions/read` | public |  |  | Questions in the data room (private link) |
| `POST /client-access/mandates/{id}/questions/{question_id}/answer` | public |  |  | Answer the professional (private link) |
| `POST /client-access/mandates/{id}/read` | public |  |  | One mandate with its team and changes (private link) |
| `POST /client-access/mandates/{id}/review` | public |  |  | Review finished work, or change the review (private link) |
| `POST /client-access/mandates/{id}/review/object` | public |  |  | Object to the hiding of my review (private link) |
| `POST /client-access/mandates/{id}/review/withdraw` | public |  |  | Withdraw my review (private link) |
| `POST /client-access/mandates/{id}/terminate` | public |  |  | End a mandate (private link) |
| `POST /client-access/my-data/{section}/read` | public |  |  | A copy of my own data as a client (private link) |
| `POST /client-access/portfolio-requests/{id}/answer` | public |  |  | Permit or refuse it, or take the permission back (private link) |
| `POST /client-access/portfolio-requests/{id}/read` | public |  |  | The exact text a professional wants to show (private link) |
| `POST /client-access/quotes/{id}/accept` | public |  |  | Accept one exact quote; this does not authorise a payment (private link) |
| `POST /client-access/quotes/{id}/decline` | public |  |  | Decline a quote (private link) |
| `POST /client-access/reports/read` | public |  |  | Reports delivered to me (private link) |
| `POST /client-access/reports/{id}/acknowledge` | public |  |  | Confirm receipt of exact bytes (private link) |
| `POST /client-access/reports/{id}/files/{evidence_id}/download` | public |  |  | Open an attachment of a delivered report (private link) |
| `POST /client-access/reports/{id}/query` | public |  |  | Ask for a clarification or correction (private link) |
| `POST /client-access/reports/{id}/read` | public |  |  | A delivered report with its proof; the reading is recorded (private link) |
| `POST /client-access/requests/read` | public |  |  | List my requests (private link) |
| `POST /client-access/requests/{id}/conflict/read` | public |  |  | The conflict disclosure of a request (private link) |
| `POST /client-access/requests/{id}/conflict/waive` | public |  |  | Consent to a disclosed conflict that may be waived (private link) |
| `POST /client-access/requests/{id}/messages` | public |  |  | Ask or answer a clarification (private link) |
| `POST /client-access/requests/{id}/read` | public |  |  | One request with its issued quotes (private link) |
| `POST /client-access/requests/{id}/withdraw` | public |  |  | Withdraw a request (private link) |

### Commercial

Tests: TestPS31CommercialPolicyEntitlementsAndAnalytics, TestPS31AnalyticsKeepFirmsApart.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /analytics/benchmark-consent` | actor | subscription.manage | key | Agree to be counted in benchmarks, or stop |
| `GET /analytics/benchmarks` | actor | analytics.view |  | Market figures of practices that agreed, never fewer than five |
| `GET /analytics/outcomes` | actor | analytics.view |  | Outcomes of the workspace, each with its definition |
| `GET /commercial/commission` | actor | finance.view |  | The platform's share, read from Payment |
| `GET /commercial/plans` | actor |  |  | Plans on sale for this workspace; empty while none is enabled |
| `GET /subscription` | actor |  |  | Plan, open bill and this month's usage |
| `POST /subscription` | actor | subscription.manage | key, fresh | Start a plan on its exact terms; nothing is charged |
| `GET /subscription/bills` | actor | subscription.manage |  | Bills of the workspace's plans |
| `POST /subscription/bills/{id}/pay` | actor | subscription.manage | fresh | Approve one exact bill and open Payment's checkout |
| `POST /subscription/bills/{id}/settle` | actor | subscription.manage |  | Read from Payment whether a bill was paid |
| `POST /subscription/cancel` | actor | subscription.manage | key | Stop the next renewal, or take that back; records stay |
| `GET /professionals/analytics` | internal |  |  | Counts for administrators; small groups are not shown |
| `GET /professionals/commercial/gates` | internal |  |  | Limited features |
| `POST /professionals/commercial/gates` | internal |  | key | Limit a feature without a plan, or free it |
| `GET /professionals/commercial/plans` | internal |  |  | Every plan revision |
| `POST /professionals/commercial/plans` | internal |  | key | Publish a plan or its next revision; it starts disabled |
| `POST /professionals/commercial/plans/{id}/switch` | internal |  | key | Put a plan on sale or take it off |

### Construction projects

Tests: TestPS24ConstructionProjectIntelligence, TestIndependentProjectApproval, TestProjectSupply.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/acceptances` | actor | case.edit | key | Record independent acceptance of an activity |
| `PUT /cases/{id}/acceptances/{entry_id}` | actor | case.edit | key | Change independent acceptance of an activity |
| `POST /cases/{id}/activities` | actor | case.edit | key | Record an activity of the program |
| `PUT /cases/{id}/activities/{entry_id}` | actor | case.edit | key | Change an activity of the program |
| `POST /cases/{id}/change-orders` | actor | case.edit | key | Record a change order; it takes effect when the client approves it |
| `PUT /cases/{id}/change-orders/{entry_id}` | actor | case.edit | key | Change a change order; it takes effect when the client approves it |
| `POST /cases/{id}/diary` | actor | case.edit | key | Record a site diary day |
| `PUT /cases/{id}/diary/{entry_id}` | actor | case.edit | key | Change a site diary day |
| `POST /cases/{id}/incidents` | actor | case.edit | key | Record a safety incident or near miss |
| `PUT /cases/{id}/incidents/{entry_id}` | actor | case.edit | key | Change a safety incident or near miss |
| `POST /cases/{id}/progress` | actor | case.edit | key | Record measured progress of an activity |
| `PUT /cases/{id}/progress/{entry_id}` | actor | case.edit | key | Change measured progress of an activity |
| `PUT /cases/{id}/project` | actor | case.edit | key | Change the project case details |
| `POST /cases/{id}/project/baseline` | actor | case.edit | key | Ask the client to approve this exact program |
| `POST /cases/{id}/project/handover` | actor | case.edit | key | Offer the finished project to the client |
| `POST /cases/{id}/questions` | actor | case.edit | key | Record a request for information or a submittal |
| `PUT /cases/{id}/questions/{entry_id}` | actor | case.edit | key | Change a request for information or a submittal |
| `POST /cases/{id}/risks` | actor | case.edit | key | Record a risk |
| `PUT /cases/{id}/risks/{entry_id}` | actor | case.edit | key | Change a risk |
| `POST /cases/{id}/supplies` | actor | case.edit | key | Record a material, crew or equipment need and its fulfilment |
| `PUT /cases/{id}/supplies/{entry_id}` | actor | case.edit | key | Change a material, crew or equipment need and its fulfilment |
| `POST /cases/{id}/warranties` | actor | case.edit | key | Record a warranty or defect-liability period |
| `PUT /cases/{id}/warranties/{entry_id}` | actor | case.edit | key | Change a warranty or defect-liability period |
| `POST /mandates/{id}/cases/project` | actor | case.edit | key | Open a project case |
| `GET /projects` | actor | case.view |  | Construction and monitoring projects with their current figures |

### Conversations

Tests: TestPS18ContextConsentAndNotifications.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /conversations` | actor | communication.manage | key | Open the conversation of a matter and say how I may be reached |
| `GET /conversations/{id}` | actor | communication.manage |  | My access to a conversation and how to join in CF Meet |
| `POST /conversations/{id}/consent` | actor | communication.manage | key | Change how I may be reached |
| `POST /conversations/{id}/leave` | actor | communication.manage | key | Leave a conversation |

### Data room

Tests: TestPS05DataRoomIsolationAndEvidence, TestPS05ClientUploads, TestPS05OffPlatformUpload.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /access-history` | actor | analytics.view |  | Access to files and reports of the workspace |
| `GET /evidence/{id}` | actor | evidence.view |  | One document with its versions |
| `POST /evidence/{id}/assess` | actor | evidence.contribute | key | Accept or reject a document, or record that it cannot be had |
| `POST /evidence/{id}/download` | actor | evidence.view |  | Open a document; the access is recorded |
| `POST /evidence/{id}/file` | actor | evidence.contribute | key | Provide a requested document or a new version |
| `POST /evidence/{id}/grants` | actor | evidence.share | key | Give a colleague on the mandate access for a limited time |
| `DELETE /evidence/{id}/grants/{grant_id}` | actor | evidence.share | key | Withdraw access |
| `GET /evidence/{id}/history` | actor | evidence.view |  | Who opened a document |
| `GET /holds` | actor | evidence.hold |  | Legal holds of the workspace |
| `POST /holds` | actor | evidence.hold | key, fresh | Keep all records of a mandate |
| `POST /holds/{id}/release` | actor | evidence.hold | key, fresh | Release a hold this workspace placed |
| `GET /mandates/{id}/evidence` | actor | evidence.view |  | Documents of a mandate that I may see |
| `POST /mandates/{id}/evidence` | actor | evidence.contribute | key | Add one of my scanned files |
| `POST /mandates/{id}/evidence/requests` | actor | evidence.contribute | key | Ask the client or the team for documents |
| `GET /mandates/{id}/notes` | actor | case.view |  | My private notes |
| `POST /mandates/{id}/notes` | actor | case.edit | key | Write a private note |
| `GET /mandates/{id}/questions` | actor | evidence.view |  | Questions in the data room |
| `POST /mandates/{id}/questions` | actor | evidence.contribute | key | Ask the client |
| `POST /mandates/{id}/questions/{question_id}/answer` | actor | evidence.contribute | key | Answer the client |

### Development monitoring

Tests: TestPS12ProgressCertificationAndHandover, TestBusinessProjectCertifiedMilestone.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `PUT /cases/{id}/monitoring` | actor | case.edit | key | Change the monitoring case details |
| `POST /cases/{id}/observations` | actor | case.edit | key | Record observed progress |
| `PUT /cases/{id}/observations/{entry_id}` | actor | case.edit | key | Change observed progress |
| `POST /cases/{id}/releases` | actor | case.edit | key | Record a recommendation on a stage payment |
| `PUT /cases/{id}/releases/{entry_id}` | actor | case.edit | key | Change a recommendation on a stage payment |
| `POST /cases/{id}/stages` | actor | case.edit | key | Record a stage of the approved program |
| `PUT /cases/{id}/stages/{entry_id}` | actor | case.edit | key | Change a stage of the approved program |
| `POST /mandates/{id}/cases/monitoring` | actor | case.edit | key | Open a monitoring case |

### Directory for other services

Tests: TestPS03VerifiedDirectoryAndDiscovery, TestCustomersReachProfessionals.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /professionals/offerings` | internal |  |  | Signed directory search |
| `GET /professionals/offerings/{id}` | internal |  |  | Signed readback of a listed service; not found once it is no longer eligible |

### Identity

Tests: TestPS02NativeAuthLifecycle, TestPS02CredentialAndFirmVerification, TestPS02WorkspacesFirmsAndSuccession, TestPS02ExpiryRevocation.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /account-links` | actor |  |  | List your accounts in the other Ownesto applications that are linked with this one |
| `GET /account-links/history` | actor |  |  | Read the history of your consent: every request, approval, refusal, suspension and end |
| `GET /account-links/notices` | actor |  |  | Read the messages about your linked accounts |
| `POST /account-links/{id}/report` | actor |  | key | Report a link that you did not approve; it is suspended and looked into |
| `POST /account-links/{id}/restore` | actor |  | key | Restore a link that you reported, once it was looked into; needs a recent confirmation that it is you |
| `POST /account-links/{id}/revoke` | actor |  | key | End a link; sharing stops at once and both accounts are told |
| `POST /account/close` | actor |  | key, fresh | Close the account; records that must be kept stay |
| `POST /auth/contact` | actor |  | fresh | Send a code to a new email address or phone number |
| `POST /auth/contact/verify` | actor |  |  | Confirm the email address or phone number and end other sessions |
| `GET /auth/devices` | actor |  |  | List known devices |
| `DELETE /auth/devices/{id}` | actor |  |  | Revoke a device and its sessions |
| `POST /auth/logout` | actor |  |  | End every session of the account |
| `POST /auth/mfa/confirm` | actor |  |  | Confirm the authenticator app and receive recovery codes |
| `POST /auth/mfa/disable` | actor |  | fresh, second factor | Remove the second factor |
| `POST /auth/mfa/enrol` | actor |  | fresh | Start enrolling an authenticator app |
| `POST /auth/mfa/recovery-codes` | actor |  | fresh, second factor | Replace the recovery codes |
| `GET /auth/security-events` | actor |  |  | List security events |
| `GET /auth/sessions` | actor |  |  | List live sessions |
| `DELETE /auth/sessions/{id}` | actor |  |  | End one session |
| `POST /auth/step-up` | actor |  |  | Confirm it is you before sensitive work |
| `POST /auth/step-up/request` | actor |  |  | Send a code for the step-up of an account without a second factor |
| `GET /link-requests` | actor |  |  | List the requests to link that you sent or received |
| `POST /link-requests` | actor |  | key | Ask to link your account in another Ownesto application, found by its Ownesto ID, email address or phone number. The answer never says whether that account exists; it has ten minutes to approve. |
| `POST /link-requests/contact-codes` | actor |  |  | Send a code to an email address or phone number that you want to search by, to show that it is yours |
| `POST /link-requests/contact-codes/verify` | actor |  |  | Confirm that contact with the code |
| `POST /link-requests/{id}/approve` | actor |  | key | Approve a request exactly as it was shown; needs a recent confirmation that it is you |
| `POST /link-requests/{id}/cancel` | actor |  | key | Withdraw a request that you sent |
| `POST /link-requests/{id}/reject` | actor |  | key | Refuse a request |
| `POST /link-requests/{id}/report` | actor |  | key | Refuse and report a request; that account cannot ask you again |
| `GET /me` | actor |  |  | The signed-in account, its workspaces and permissions |
| `POST /me` | actor |  | key | Change the display name, language or timezone |
| `GET /me/ownesto-id` | actor |  |  | Read your permanent Ownesto ID. It is public, is never a credential, and may be PENDING for a moment after you register. |
| `POST /auth/identity-recovery` | public |  |  | Recover an account after losing its email address, phone number or second factor; a code goes to the contact that replaces it |
| `POST /auth/identity-recovery/cancel` | public |  |  | Stop a recovery with its token or with the code from the notice |
| `POST /auth/identity-recovery/evidence` | public |  |  | Prepare the upload of the identity document or of the photo with it |
| `POST /auth/identity-recovery/evidence/complete` | public |  |  | Say that a file was uploaded, which starts its scan |
| `POST /auth/identity-recovery/status` | public |  |  | Read where the recovery is |
| `POST /auth/identity-recovery/submit` | public |  |  | Hand the evidence in for the identity check; the account's own contacts are told and can stop it |
| `POST /auth/identity-recovery/verify` | public |  |  | Confirm the new contact and receive the token for the remaining steps |
| `POST /auth/login` | public |  |  | Ask for a sign-in code by email address or confirmed phone number |
| `POST /auth/mfa/verify` | public |  |  | Finish signing in with the second factor |
| `POST /auth/otp/verify` | public |  |  | Sign in with the code |
| `POST /auth/refresh` | public |  |  | Rotate the refresh token |
| `POST /auth/register` | public |  |  | Open a professional account; a code is emailed to confirm the address |

### Inspections

Tests: TestPS10InspectionDefectAndDanger.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/checks` | actor | case.edit | key | Record a checklist answer |
| `PUT /cases/{id}/checks/{entry_id}` | actor | case.edit | key | Change a checklist answer |
| `PUT /cases/{id}/inspection` | actor | case.edit | key | Change the inspection case details |
| `POST /cases/{id}/readings` | actor | case.edit | key | Record a meter reading |
| `PUT /cases/{id}/readings/{entry_id}` | actor | case.edit | key | Change a meter reading |
| `POST /mandates/{id}/cases/inspection` | actor | case.edit | key | Open a inspection case |

### Institutions

Tests: TestPS30InstitutionalBatchAndIsolation, TestPS30ClientAPIAndWebhooks, TestProfessionalRemoteOwnerRealProcess.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /batch-rows/{id}/assign` | actor |  | key | Choose the professional within the same rules |
| `POST /batch-rows/{id}/retry` | actor |  | key | Queue an assignment again |
| `POST /batches/{id}/adopt` | actor |  | key | Answer for a batch whose credential was revoked |
| `POST /batches/{id}/approve` | actor |  | key, fresh | Start one exact batch; a second person does this |
| `POST /batches/{id}/cancel` | actor |  | key | Stop what has not been assigned |
| `GET /institution` | actor |  |  | The organisation's institutional access |
| `POST /institution` | actor | institution.manage | key, fresh | Ask for institutional access for a verified organisation |
| `GET /institution/api-clients` | actor | institution.manage |  | API credentials without their secrets |
| `POST /institution/api-clients` | actor | institution.manage | fresh | Create an API credential; its secret is shown once |
| `POST /institution/api-clients/{id}/revoke` | actor | institution.manage | key | End a credential now and hold its batches |
| `POST /institution/api-clients/{id}/rotate` | actor | institution.manage | fresh | Replace a secret; the old one works for one more day |
| `POST /institution/webhook-deliveries/{id}/replay` | actor | institution.manage | key | Send a finished callback again |
| `GET /institution/webhooks` | actor | institution.manage |  | Callback addresses |
| `POST /institution/webhooks` | actor | institution.manage | fresh | Add a callback address; its signing secret is shown once |
| `GET /institution/webhooks/{id}/deliveries` | actor | institution.manage |  | Callbacks and their attempts |
| `POST /institution/webhooks/{id}/revoke` | actor | institution.manage | key | Stop a callback address |
| `POST /institution/webhooks/{id}/rotate` | actor | institution.manage | fresh | Replace the signing secret; both sign for one more day |
| `POST /institution/webhooks/{id}/verify` | actor | institution.manage |  | Ask the address to return a challenge |
| `GET /portfolio-exports/{id}` | actor |  |  | One signed export |
| `POST /portfolio-exports/{id}/revoke` | actor |  | key | Stop an export from being read |
| `GET /portfolio-statements/{id}` | actor |  |  | One statement with a reference for each assignment |
| `POST /portfolio-statements/{id}/approve` | actor | finance.approve | key, fresh | Approve every charge of one exact statement; each is paid on its own |
| `GET /portfolios` | actor |  |  | Portfolios the caller may see |
| `POST /portfolios` | actor | institution.manage | key, fresh | Open a portfolio with a budget |
| `GET /portfolios/{id}` | actor |  |  | Progress, deadlines, evidence and practices of a portfolio |
| `PUT /portfolios/{id}` | actor | institution.manage | key, fresh | Change a portfolio's budget or service level |
| `GET /portfolios/{id}/access` | actor |  |  | People on a portfolio |
| `POST /portfolios/{id}/access` | actor | institution.manage | key, fresh | Give or remove a person's place on a portfolio |
| `GET /portfolios/{id}/batches` | actor |  |  | Batches of a portfolio |
| `POST /portfolios/{id}/batches` | actor |  | key | Check and import up to 1,000 assignments; dry_run stores nothing |
| `POST /portfolios/{id}/close` | actor | institution.manage | key | Close a portfolio without open work |
| `GET /portfolios/{id}/exports` | actor |  |  | Exports of a portfolio |
| `POST /portfolios/{id}/exports` | actor | export.create | key | Sign a list of delivered reports |
| `GET /portfolios/{id}/rows` | actor |  |  | Assignments of a portfolio |
| `GET /portfolios/{id}/statements` | actor |  |  | Statements of a portfolio |
| `POST /portfolios/{id}/statements` | actor |  | key | Gather the new charges of a portfolio |
| `GET /standing-agreements` | actor |  |  | Agreements of the workspace, on either side |
| `POST /standing-agreements` | actor | institution.manage | key, fresh | Propose prices and terms to a practice |
| `GET /standing-agreements/{id}` | actor |  |  | One agreement |
| `POST /standing-agreements/{id}/answer` | actor | mandate.accept | key, fresh | Sign or decline the exact terms for the practice |
| `POST /standing-agreements/{id}/end` | actor | mandate.accept | key | End an agreement; signed mandates go on |
| `GET /partner/v1/batches/{id}` | client | portfolio.read |  | One batch and its invalid rows |
| `GET /partner/v1/exports/{id}` | client | export.read |  | One signed export |
| `POST /partner/v1/portfolios/{id}/batches` | client | batch.submit | key | Send a batch; people of the institution approve it |
| `GET /partner/v1/portfolios/{id}/rows` | client | portfolio.read |  | Progress of assignments, without people or prices |
| `GET /professionals/institutions` | internal |  |  | Institutions for the administrator |
| `POST /professionals/institutions/{id}/decision` | internal |  | key | Admit, reject or suspend an institution |

### Invoices and payments

Tests: TestPS16FinancialLifecycleAndIsolation, TestPS16ExternalPaymentConflict, TestPS16FirmPaysAnotherPractice, TestCollectAndAllocateOnce.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /charges/{id}/external-payments` | actor | invoice.draft | key | Record a payment made outside the platform, with evidence |
| `POST /charges/{id}/propose` | actor | invoice.issue | key | Propose a declined or failed charge again |
| `POST /commissions/charges/{id}/pay` | actor | finance.approve | fresh | Pay a charge the firm approved, through Payment's own checkout |
| `POST /commissions/charges/{id}/settle` | actor | finance.view |  | Read from Payment whether the firm's payment arrived |
| `POST /credit-notes/{id}/issue` | actor | finance.approve | key | Issue a credit note; a refund is decided and made by Payment |
| `POST /external-payments/{id}/decide` | actor | finance.approve | key | Confirm or reject an external payment another person recorded |
| `POST /finance/identity` | actor | payout.manage | key, fresh | Submit an identity document for personal earnings |
| `GET /finance/payees` | actor | finance.view |  | Where earnings go |
| `POST /finance/payees` | actor | payout.manage | key, fresh | Register or refresh the earnings wallet and payout destination |
| `GET /finance/statement` | actor | finance.view |  | Money position by currency |
| `GET /finance/taxes` | actor | finance.view |  | Tax rates with their dates |
| `POST /finance/taxes` | actor | finance.approve | key | Set a tax rate from a date |
| `GET /invoices` | actor | finance.view |  | Invoices |
| `GET /invoices/{id}` | actor | finance.view |  | An invoice with charges, credits, external payments and refunds |
| `PUT /invoices/{id}` | actor | invoice.draft | key | Change a draft invoice |
| `POST /invoices/{id}/credit-notes` | actor | invoice.draft | key | Draft a credit note |
| `POST /invoices/{id}/issue` | actor | invoice.issue | key | Issue an invoice; every charge still needs the client's approval |
| `POST /invoices/{id}/refresh` | actor | finance.view |  | Read the invoice's payments again from Payment |
| `POST /invoices/{id}/void` | actor | invoice.issue | key | Withdraw an invoice nobody has approved |
| `POST /mandates/{id}/invoices` | actor | invoice.draft | key | Draft an invoice from accepted terms and approved work |
| `GET /payouts` | actor | finance.view |  | Payouts |
| `POST /payouts` | actor | payout.manage | key, fresh | Ask to withdraw released earnings |
| `POST /payouts/{id}/decide` | actor | finance.approve | key, fresh | Approve or reject a payout another person asked for |
| `POST /payouts/{id}/submit` | actor | payout.manage | key, fresh | Send an approved payout to Payment with its withdrawal approval |
| `GET /professionals/charges/{id}/collection` | internal |  |  | One started payment of the caller's user |
| `POST /professionals/charges/{id}/refunds` | internal |  | key | Tell a professional about a refund; its facts are read from Payment |
| `GET /professionals/collections` | internal |  |  | Started payments that the calling service has to finish |
| `GET /professionals/payouts` | internal |  |  | Approved payouts that wait for a withdrawal approval |
| `GET /professionals/payouts/{id}` | internal |  |  | The approved payout, for Payment's withdrawal approval |
| `POST /professionals/payouts/{id}/approval` | internal |  | key | Record the withdrawal approval that Payment holds, or refuse the payout |

### Land surveys

Tests: TestPS08ParcelSurveyBoundaryAndEvidence.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/features` | actor | case.edit | key | Record an easement, encroachment or access problem |
| `PUT /cases/{id}/features/{entry_id}` | actor | case.edit | key | Change an easement, encroachment or access problem |
| `POST /cases/{id}/geometry` | actor | case.edit | key | Record a measured boundary |
| `PUT /cases/{id}/geometry/{entry_id}` | actor | case.edit | key | Change a measured boundary |
| `PUT /cases/{id}/survey` | actor | case.edit | key | Change the survey case details |
| `POST /mandates/{id}/cases/survey` | actor | case.edit | key | Open a survey case |

### Legal and conveyancing cases

Tests: TestPS06ConveyancingClosingAndNotice.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/conditions` | actor | case.edit | key | Record a closing condition |
| `PUT /cases/{id}/conditions/{entry_id}` | actor | case.edit | key | Change a closing condition |
| `PUT /cases/{id}/legal` | actor | case.edit | key | Change the legal case details |
| `POST /cases/{id}/notices` | actor | case.edit | key | Record a served legal notice |
| `PUT /cases/{id}/notices/{entry_id}` | actor | case.edit | key | Change a served legal notice |
| `POST /cases/{id}/parties` | actor | case.edit | key | Record a party and its authority |
| `PUT /cases/{id}/parties/{entry_id}` | actor | case.edit | key | Change a party and its authority |
| `POST /cases/{id}/reviews` | actor | case.edit | key | Record a document review |
| `PUT /cases/{id}/reviews/{entry_id}` | actor | case.edit | key | Change a document review |
| `POST /mandates/{id}/cases/legal` | actor | case.edit | key | Open a legal case |

### Mandates

Tests: TestPS04QuoteConflictMandateLifecycle, TestPS04IndependenceAcrossWorkspaces, TestPS04FeeBasesDeclineAndExpiry.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /mandates` | actor | engagement.view |  | List mandates I work on, or all with the right role |
| `POST /mandates/from-source` | actor | mandate.accept | key | Work on an accepted Owner or Business appointment here |
| `GET /mandates/{id}` | actor | engagement.view |  | One mandate with its team and changes |
| `POST /mandates/{id}/accept` | actor | mandate.accept | key, fresh | Accept the exact terms the client agreed to |
| `POST /mandates/{id}/changes` | actor | engagement.quote | key | Propose more scope, fee, expenses or time |
| `POST /mandates/{id}/changes/{change_id}/withdraw` | actor | engagement.quote | key | Withdraw a proposal |
| `POST /mandates/{id}/end` | actor | mandate.accept | key | Complete or terminate a mandate |
| `POST /mandates/{id}/members` | actor | engagement.manage | key | Add a professional, change their part or name another lead |
| `DELETE /mandates/{id}/members/{account_id}` | actor | engagement.manage | key | Remove a professional; their access ends at once |
| `POST /mandates/{id}/refuse` | actor | mandate.accept | key | Refuse a mandate that nobody has signed |
| `POST /mandates/{id}/resume` | actor | engagement.manage | key | Resume a paused mandate once authority is current |

### Mentorship and portfolio

Tests: TestPS29EducationCPDAndCredentialBoundary, TestPS29PaidTrainingFollowsPayment, TestPS29PortfolioNeedsRealWorkAndPermission.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /learning/mentorships` | actor |  |  | My mentorships |
| `POST /learning/mentorships` | actor |  | key | Ask a qualified professional to be a mentor |
| `GET /learning/mentorships/{id}` | actor |  |  | A mentorship with its notes |
| `POST /learning/mentorships/{id}/notes` | actor |  | key | Note a meeting |
| `POST /learning/mentorships/{id}/state` | actor |  | key | Accept, decline or end a mentorship |
| `GET /learning/portfolio` | actor |  |  | My portfolio |
| `POST /learning/portfolio` | actor |  | key | Ask a client to permit a finished assignment in my portfolio |
| `POST /learning/portfolio/{id}/publish` | actor |  | key | Show, hide or withdraw a permitted item |

### My learning

Tests: TestPS29EducationCPDAndCredentialBoundary, TestPS29PaidTrainingFollowsPayment, TestPS29PortfolioNeedsRealWorkAndPermission.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /directory/courses/{id}/enrol` | actor |  | key | Take a place on the published terms, or wait for one |
| `GET /learning/certificates` | actor |  |  | My certificates |
| `POST /learning/certificates/{id}/badge` | actor |  | key | Show or hide a certificate on my public profile |
| `GET /learning/cpd` | actor |  |  | My CPD periods and credit |
| `GET /learning/cpd-rules` | actor |  |  | CPD rules that administrators recorded |
| `POST /learning/cpd/claims` | actor |  | key | Claim training done elsewhere, with proof |
| `POST /learning/cpd/plans` | actor |  | key | Follow a CPD rule for a period |
| `GET /learning/enrolments` | actor |  |  | My places |
| `GET /learning/enrolments/{id}` | actor |  |  | My place, records and result |
| `POST /learning/enrolments/{id}/cancel` | actor |  | key | Give my place back |
| `POST /learning/enrolments/{id}/evidence` | actor |  | key | Hand in work |
| `POST /learning/enrolments/{id}/materials/{media_id}/download` | actor |  |  | Open course material |
| `POST /learning/enrolments/{id}/pay` | actor |  | fresh | Pay for my place through Payment's checkout |
| `POST /learning/enrolments/{id}/settle` | actor |  |  | Read from Payment whether my payment arrived |

### Notices and preferences

Tests: TestPS18ContextConsentAndNotifications.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /me/preferences` | actor |  |  | My contact, accessibility and notice settings |
| `POST /me/preferences` | actor |  | key | Change my settings; safety and licence notices always arrive |
| `GET /notices` | actor |  |  | My notices and whether they were delivered |
| `POST /notices/read` | actor |  | key | Mark notices as read |

### Operations

Tests: TestPS32ScaleRecoveryAndConsistency, TestPS32OperationsShowAndRetry, TestPS32AlertRules, TestBreakerRestsAndRecovers.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /professionals/operations` | internal |  |  | Queues, background tasks and missing connections |
| `POST /professionals/operations/retry` | internal |  | key | Try a stuck item again, or read money from Payment again |
| `GET /professionals/operations/stuck` | internal |  |  | Events and notices that are no longer tried |

### Oversight

Tests: TestPS19PrivacyDisputeAndFraudControls, TestPS19QuarantineDecisions.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /professionals/catalogue/services` | internal |  | key | Publish a new version of a service type |
| `GET /professionals/credential-conflicts` | internal |  |  | Open licence conflicts found by migration or verification |
| `POST /professionals/credential-conflicts/{id}/resolve` | internal |  | key | Record the evidenced decision on a licence conflict |
| `POST /professionals/restrictions` | internal |  | key | Apply a decided restriction to an account, credential, firm or listing |
| `POST /professionals/restrictions/lift` | internal |  | key | Lift a restriction by a later decision |
| `GET /professionals/{id}/eligibility` | internal |  |  | Eligibility of a professional for a service in a jurisdiction |

### Planning and permits

Tests: TestPS23PlanningPermitLifecycle.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/permit-conditions` | actor | case.edit | key | Record a condition of a permit |
| `PUT /cases/{id}/permit-conditions/{entry_id}` | actor | case.edit | key | Change a condition of a permit |
| `POST /cases/{id}/permits` | actor | case.edit | key | Record the authority's decision |
| `PUT /cases/{id}/permits/{entry_id}` | actor | case.edit | key | Change the authority's decision |
| `PUT /cases/{id}/planning` | actor | case.edit | key | Change the planning case details |
| `POST /cases/{id}/submissions` | actor | case.edit | key | Record a submission or query with its receipt |
| `PUT /cases/{id}/submissions/{entry_id}` | actor | case.edit | key | Change a submission or query with its receipt |
| `POST /mandates/{id}/cases/planning` | actor | case.edit | key | Open a planning case |

### Practice operations

Tests: TestPS16FinancialLifecycleAndIsolation, TestPS16ExternalPaymentConflict, TestPS16FirmPaysAnotherPractice, TestCollectAndAllocateOnce, TestPS21FirmCRMERPAndIsolation, TestPS21OffPlatformClient.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /accounting/codes` | actor | finance.view |  | Chart-of-account codes |
| `PUT /accounting/codes` | actor | invoice.draft | key | Map categories to account codes |
| `GET /accounting/exports` | actor | finance.view |  | Accounting exports |
| `POST /accounting/exports` | actor | export.create | key | Export a period; an unchanged period returns the same export |
| `POST /accounting/exports/{id}/result` | actor | export.create | key | Record what the accounting system answered |
| `GET /analytics/practice` | actor | analytics.view |  | Practice figures, each with its source |
| `GET /leave` | actor | time.record |  | Leave: mine, or all for an approver |
| `POST /leave` | actor | time.record | key | Ask for leave |
| `POST /leave/{id}/cancel` | actor | time.record | key | Cancel my leave |
| `POST /leave/{id}/decide` | actor | time.approve | key | Approve or decline leave; approved leave blocks the calendar |
| `GET /rates` | actor | workspace.view |  | Hourly rates with their dates |
| `POST /rates` | actor | offering.manage | key | Set an hourly rate from a date |
| `GET /tasks` | actor | workspace.view |  | Tasks I made or have, or all with the right role |
| `POST /tasks` | actor | time.record | key | Create a task |
| `PUT /tasks/{id}` | actor | time.record | key | Change a task |
| `POST /tasks/{id}/state` | actor | time.record | key | Move a task |
| `GET /work-entries` | actor | time.record |  | Time and expenses: mine, or all for an approver |
| `POST /work-entries` | actor | time.record | key | Record time or an expense |
| `DELETE /work-entries/{id}` | actor | time.record | key | Discard a draft or rejected entry |
| `PUT /work-entries/{id}` | actor | time.record | key | Change a draft or rejected entry |
| `POST /work-entries/{id}/decide` | actor | time.approve | key | Approve or reject an entry; approval pays nobody |
| `POST /work-entries/{id}/recall` | actor | time.record | key | Take a submitted entry back |
| `POST /work-entries/{id}/submit` | actor | time.record | key | Submit an entry for approval |

### Principal decisions

Tests: covered with the area that offers the operation.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /managed-professional-requests/{assignment_id}/{property_id}/quotes/{id}/accept` | internal |  | key | Principal accepts one exact manager quote after step-up. No payment is authorised. |
| `GET /managed-professional-requests/{assignment_id}/{property_id}/requests` | internal |  |  | Manager requests for the verified assignment and property |
| `GET /managed-professional-requests/{assignment_id}/{property_id}/requests/{id}` | internal |  |  | One manager request with issued quotes for principal review |

### Property passports

Tests: TestPS25PassportAndPublicationTrustGate, TestPS25SharedPassportAndPolicyAuthority, TestPS25PublicationProofAndPassportAccess, TestPS25CompanyPublicationProof, TestCustomersReadPassports.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /commissions/passport-consents` | actor | institution.manage |  | Reports about my property that ask to join its passport (as a commissioning firm) |
| `POST /commissions/passport-consents/{id}` | actor | institution.manage | key | Allow or refuse that my report joins a passport (as a commissioning firm) |
| `GET /passport` | actor | passport.publish |  | Reports offered to property passports |
| `POST /passport/{id}/withdraw` | actor | passport.publish | key | Take a report out of a passport and tell the property's service |
| `POST /reports/{id}/passport` | actor | passport.publish | key | Offer a signed report to the passport of the property it is about |
| `GET /professionals/passport-consents` | internal |  |  | Reports about my property that ask to join its passport |
| `POST /professionals/passport-consents/{id}` | internal |  | key | Allow or refuse that my report joins a passport |
| `GET /professionals/property-passports/{property_id}/components` | internal |  |  | Accepted components and their live standing; no report content |
| `POST /professionals/property-passports/{property_id}/components/{id}/decide` | internal |  | key | Accept, reject or revoke a component as the property's holder |
| `POST /professionals/property-passports/{property_id}/components/{id}/report` | internal |  |  | Open the signed report behind a component; the access is recorded |
| `GET /professionals/property-passports/{property_id}/offers` | internal |  |  | Components that wait for the property holder |
| `POST /client-access/passport-consents/read` | public |  |  | Reports about my property that ask to join its passport (private link) |
| `POST /client-access/passport-consents/{id}` | public |  |  | Allow or refuse that my report joins a passport (private link) |

### Protected reports

Tests: TestPS19PrivacyDisputeAndFraudControls, TestPS19QuarantineDecisions.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /protected-reports` | public |  |  | Report a serious concern without a name |
| `POST /protected-reports/follow` | public |  |  | Follow a report with its receipt |

### Qualifications

Tests: TestPS01ProfessionEligibilityAndScope, TestPSVocabulary, TestPS02NativeAuthLifecycle, TestPS02CredentialAndFirmVerification, TestPS02WorkspacesFirmsAndSuccession, TestPS02ExpiryRevocation.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /credentials` | actor |  |  | List my qualifications |
| `POST /credentials` | actor |  | key | Add a qualification in one jurisdiction |
| `GET /credentials/{id}` | actor |  |  | One qualification with evidence versions and proofs |
| `PUT /credentials/{id}` | actor |  | key | Correct a qualification that is not under review or verified |
| `POST /credentials/{id}/proofs` | actor |  | key, fresh | Submit professional indemnity or disciplinary evidence |
| `POST /credentials/{id}/proofs/{proof_id}/refresh` | actor |  | key | Read the decision on insurance or disciplinary evidence |
| `POST /credentials/{id}/refresh` | actor |  | key | Read the verification decision back |
| `POST /credentials/{id}/submit` | actor |  | key, fresh | Submit evidence, or renew a verified qualification |
| `GET /eligibility` | actor |  |  | Whether I may do a service in a jurisdiction now, and why not |
| `GET /catalogue/professions` | public |  |  | Professions this platform supports; not a statement about any regulator |
| `GET /catalogue/services` | public |  |  | Service types, the professions they need and whether sign-off is regulated |

### Quantity surveying

Tests: TestPS11BOQCostPlanAndVariation.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/actuals` | actor | case.edit | key | Record a committed, certified, invoiced or paid amount with its source |
| `PUT /cases/{id}/actuals/{entry_id}` | actor | case.edit | key | Change a committed, certified, invoiced or paid amount with its source |
| `PUT /cases/{id}/cost` | actor | case.edit | key | Change the cost case details |
| `POST /cases/{id}/cost/submit` | actor | case.edit | key | Ask the client to approve this exact bill as the baseline |
| `POST /cases/{id}/lines` | actor | case.edit | key | Record a bill of quantities line |
| `PUT /cases/{id}/lines/{entry_id}` | actor | case.edit | key | Change a bill of quantities line |
| `POST /cases/{id}/tenders` | actor | case.edit | key | Record a tender for comparison |
| `PUT /cases/{id}/tenders/{entry_id}` | actor | case.edit | key | Change a tender for comparison |
| `POST /cases/{id}/variations` | actor | case.edit | key | Record a variation; it counts after the client approves it |
| `PUT /cases/{id}/variations/{entry_id}` | actor | case.edit | key | Change a variation; it counts after the client approves it |
| `POST /mandates/{id}/cases/cost` | actor | case.edit | key | Open a cost case |

### Reports

Tests: TestPS14SignedReportIntegrityAndLifecycle, TestPS14WithdrawalReassessmentAndRepresentative, TestPS19QuarantineDecisions.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /mandates/{id}/prior-reports/{report_id}` | actor | report.view |  | A report that the client handed over from another professional |
| `POST /mandates/{id}/reports` | actor | report.draft | key | Draft a report |
| `GET /reports` | actor | report.view |  | Reports of mandates I work on |
| `GET /reports/legacy` | actor | report.view |  | Reports from before verifiable signatures |
| `GET /reports/{id}` | actor | report.view |  | One report with signatures, reviews and integrity |
| `PUT /reports/{id}` | actor | report.draft | key | Change a draft |
| `POST /reports/{id}/corrections` | actor | report.draft | key | Start a corrected revision; the old one stays in force until the new one is signed |
| `POST /reports/{id}/deliver` | actor | report.deliver | key | Deliver a signed report to the client |
| `GET /reports/{id}/exports` | actor | export.create |  | Exports of a report |
| `POST /reports/{id}/exports` | actor | export.create | key, fresh | Export the signed bytes, a marked redacted copy or accessible text |
| `POST /reports/{id}/files/{evidence_id}/download` | actor | report.view |  | Open an attachment; the access is recorded |
| `POST /reports/{id}/reopen` | actor | report.draft | key | Return an unsigned report to draft |
| `POST /reports/{id}/review` | actor | report.review | key | Approve the frozen report or ask for changes |
| `POST /reports/{id}/sign` | actor | report.sign | key, fresh, second factor | Sign the exact manifest with a current qualification and a second factor |
| `POST /reports/{id}/submit` | actor | report.draft | key | Freeze the exact bytes and send them for review |
| `POST /reports/{id}/withdraw` | actor | report.withdraw | key, fresh | Withdraw a report and tell those who rely on it |
| `POST /professionals/integrity-decisions` | internal |  | key | Lock or restore a file or report by decision |
| `POST /reports/verify` | public |  |  | Check a report by its reference and digest |

### Reputation and complaints

Tests: TestPS17ReputationComplaintsAndRestriction.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /complaints` | actor | complaint.manage |  | Complaints about this practice |
| `POST /complaints/{id}/appeal` | actor | complaint.manage | key | Appeal an upheld complaint once |
| `POST /complaints/{id}/respond` | actor | complaint.manage | key | Answer a complaint and propose a solution |
| `GET /performance` | actor | analytics.view |  | Measured performance with its period and sources |
| `GET /reviews` | actor | engagement.view |  | Reviews of this practice |
| `POST /reviews/{id}/challenge` | actor | review.respond | key | Ask for an independent check; the review stays visible meanwhile |
| `POST /reviews/{id}/reply` | actor | review.respond | key | Reply once to a review in public |
| `GET /professionals/practices/{id}/reviews` | internal |  |  | Signed read of published reviews |
| `GET /directory/practices/{id}/reviews` | public |  |  | Published reviews without client details |

### Requests and quotes

Tests: TestPS04QuoteConflictMandateLifecycle, TestPS04IndependenceAcrossWorkspaces, TestPS04FeeBasesDeclineAndExpiry.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /quotes/{id}/issue` | actor | engagement.quote | key | Issue a quote; the terms are then fixed |
| `POST /quotes/{id}/withdraw` | actor | engagement.quote | key | Withdraw a quote |
| `GET /requests` | actor | engagement.view |  | List requests |
| `POST /requests` | actor | engagement.manage | key | Record an instruction from one of your clients |
| `GET /requests/{id}` | actor | engagement.view |  | A request with quotes, messages and conflict outcome |
| `POST /requests/{id}/answer` | actor | engagement.quote | key | Decline a request or refer it to another profession |
| `POST /requests/{id}/assign` | actor | engagement.manage | key | Name the professional who handles a request |
| `GET /requests/{id}/conflicts` | actor | engagement.view |  | Conflict checks of a request |
| `POST /requests/{id}/conflicts` | actor | conflict.declare | key | Declare interests; existing work is searched as well |
| `POST /requests/{id}/messages` | actor | engagement.quote | key | Ask or answer a clarification |
| `POST /requests/{id}/quotes` | actor | engagement.quote | key | Draft a quote revision |

### Services and directory

Tests: TestPS01ProfessionEligibilityAndScope, TestPSVocabulary, TestPS03VerifiedDirectoryAndDiscovery, TestCustomersReachProfessionals.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /offerings` | actor | workspace.view |  | List the workspace's services |
| `POST /offerings` | actor | offering.manage | key | Draft a service |
| `PUT /offerings/{id}` | actor | offering.manage | key | Change a service; a published one is checked and versioned again |
| `POST /offerings/{id}/pause` | actor | offering.manage | key | Hide a service for now |
| `POST /offerings/{id}/publish` | actor | offering.manage | key | Publish a service backed by current qualifications |
| `POST /offerings/{id}/withdraw` | actor | offering.manage | key | Withdraw a service for good |
| `GET /directory` | public |  |  | Search verified professionals and firms |
| `GET /directory/{id}` | public |  |  | One listed service |

### Specialist assessments

Tests: TestPS13SpecialistAssessmentAndEscalation, TestPS14WithdrawalReassessmentAndRepresentative.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `PUT /cases/{id}/assessment` | actor | case.edit | key | Change the assessment case details |
| `POST /cases/{id}/hazards` | actor | case.edit | key | Record a hazard |
| `PUT /cases/{id}/hazards/{entry_id}` | actor | case.edit | key | Change a hazard |
| `POST /cases/{id}/measurements` | actor | case.edit | key | Record a measurement |
| `PUT /cases/{id}/measurements/{entry_id}` | actor | case.edit | key | Change a measurement |
| `POST /mandates/{id}/cases/assessment` | actor | case.edit | key | Open a assessment case |

### Specialist cases

Tests: TestPS06ConveyancingClosingAndNotice, TestPS07TitleChainEncumbranceAndExpiry, TestPS08ParcelSurveyBoundaryAndEvidence, TestPS09ValuationTraceabilityAndValidity, TestPS10InspectionDefectAndDanger, TestPS11BOQCostPlanAndVariation, TestPS12ProgressCertificationAndHandover, TestBusinessProjectCertifiedMilestone, TestPS13SpecialistAssessmentAndEscalation, TestPS14WithdrawalReassessmentAndRepresentative.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /case-templates` | actor | case.view |  | Checklists and methods |
| `POST /case-templates` | actor | engagement.manage | key | Publish a checklist or method; the previous revision retires |
| `GET /cases/{id}` | actor | case.view |  | One case with what is missing and what follows from its records |
| `POST /cases/{id}/close` | actor | case.edit | key | Close a case |
| `POST /cases/{id}/conclusion` | actor | case.edit | key | Record the professional conclusion |
| `POST /cases/{id}/defects` | actor | case.edit | key | Record a defect |
| `PUT /cases/{id}/defects/{entry_id}` | actor | case.edit | key | Change a defect |
| `POST /cases/{id}/issues` | actor | case.edit | key | Record an issue or risk |
| `PUT /cases/{id}/issues/{entry_id}` | actor | case.edit | key | Change an issue or risk |
| `GET /cases/{id}/records` | actor | case.view |  | Records of a case |
| `GET /cases/{id}/records/{entry_id}/history` | actor | case.view |  | Every earlier version of a record |
| `POST /cases/{id}/records/{entry_id}/state` | actor | case.edit | key | Complete, waive, reopen or remove a record |
| `POST /cases/{id}/referrals` | actor | case.edit | key | Record a referral to someone who can act |
| `PUT /cases/{id}/referrals/{entry_id}` | actor | case.edit | key | Change a referral to someone who can act |
| `POST /cases/{id}/reopen` | actor | case.edit | key | Reopen a case |
| `GET /escalations` | actor | case.view |  | Safety warnings of my mandates |
| `POST /escalations/{id}/resolve` | actor | case.edit | key | Resolve a safety warning with evidence |
| `GET /mandates/{id}/approvals` | actor | case.view |  | What the client was asked to approve |
| `GET /mandates/{id}/cases` | actor | case.view |  | Cases of a mandate |

### Tender issuers

Tests: TestPS27TenderCompetitionAndConsortium, TestPS27FirmIssuerTwoEnvelopesAndSubcontract.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /commissions/bids/{id}/score` | actor | tender.evaluate | key | Score one exact bid (as a commissioning firm) |
| `GET /commissions/tenders` | actor | tender.manage |  | My tenders (as a commissioning firm) |
| `POST /commissions/tenders` | actor | tender.manage | key | Draft a tender (as a commissioning firm) |
| `GET /commissions/tenders/{id}` | actor | tender.manage |  | One of my tenders; bids stay sealed until the deadline (as a commissioning firm) |
| `POST /commissions/tenders/{id}/award` | actor | tender.award | key, fresh | Award to one exact bid; the contract and any payment are decided separately (as a commissioning firm) |
| `GET /commissions/tenders/{id}/bids` | actor | tender.evaluate |  | Opened bids in order of merit (as a commissioning firm) |
| `POST /commissions/tenders/{id}/cancel` | actor | tender.manage | key | Cancel a tender with a reason (as a commissioning firm) |
| `POST /commissions/tenders/{id}/open` | actor | tender.manage | key | Open the bids after the deadline (as a commissioning firm) |
| `POST /commissions/tenders/{id}/prices` | actor | tender.manage | key | Open the price envelopes after every bid was scored (as a commissioning firm) |
| `POST /commissions/tenders/{id}/publish` | actor | tender.manage | key | Open a tender for bids (as a commissioning firm) |
| `POST /commissions/tenders/{id}/repeat` | actor | tender.manage | key | Draft the same tender again (as a commissioning firm) |
| `POST /commissions/tenders/{id}/reply` | actor | tender.manage | key | Answer a question for all bidders, or an appeal for its author (as a commissioning firm) |
| `POST /commissions/tenders/{id}/terms` | actor | tender.manage | key | Change a draft, or amend an open tender for all bidders (as a commissioning firm) |
| `POST /professionals/bids/{id}/score` | internal |  | key | Score one exact bid |
| `GET /professionals/tenders` | internal |  |  | My tenders |
| `POST /professionals/tenders` | internal |  | key | Draft a tender |
| `GET /professionals/tenders/{id}` | internal |  |  | One of my tenders; bids stay sealed until the deadline |
| `POST /professionals/tenders/{id}/award` | internal |  | key | Award to one exact bid; the contract and any payment are decided separately |
| `GET /professionals/tenders/{id}/bids` | internal |  |  | Opened bids in order of merit |
| `POST /professionals/tenders/{id}/cancel` | internal |  | key | Cancel a tender with a reason |
| `POST /professionals/tenders/{id}/open` | internal |  | key | Open the bids after the deadline |
| `POST /professionals/tenders/{id}/prices` | internal |  | key | Open the price envelopes after every bid was scored |
| `POST /professionals/tenders/{id}/publish` | internal |  | key | Open a tender for bids |
| `POST /professionals/tenders/{id}/repeat` | internal |  | key | Draft the same tender again |
| `POST /professionals/tenders/{id}/reply` | internal |  | key | Answer a question for all bidders, or an appeal for its author |
| `POST /professionals/tenders/{id}/terms` | internal |  | key | Change a draft, or amend an open tender for all bidders |

### Tenders

Tests: TestPS27TenderCompetitionAndConsortium, TestPS27FirmIssuerTwoEnvelopesAndSubcontract.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /bid-invitations` | actor | tender.view |  | Bids I am asked to join |
| `POST /bid-invitations/{id}/answer` | actor | tender.bid | key | Join or leave a bid with my exact part |
| `POST /bids/{id}/content` | actor | tender.bid | key | Write my bid |
| `POST /bids/{id}/partners` | actor | tender.bid | key | Ask another practice to join my bid |
| `POST /bids/{id}/partners/{partner_id}/remove` | actor | tender.bid | key | Remove a partner |
| `POST /bids/{id}/reopen` | actor | tender.bid | key | Take a submitted bid back before the deadline |
| `POST /bids/{id}/submit` | actor | tender.bid | key, fresh | Seal and submit my bid |
| `POST /bids/{id}/withdraw` | actor | tender.bid | key | Withdraw my bid |
| `GET /tenders` | actor | tender.view |  | Open, invited and own tenders |
| `GET /tenders/{id}` | actor | tender.view |  | One tender with my own bid |
| `POST /tenders/{id}/appeals` | actor | tender.bid | key | Appeal a decision about my bid |
| `POST /tenders/{id}/documents/{media_id}/download` | actor | tender.view |  | Download a tender document as a registered bidder |
| `GET /tenders/{id}/messages` | actor | tender.view |  | Answers, amendments and my own questions |
| `POST /tenders/{id}/questions` | actor | tender.bid | key | Ask the issuer; the answer goes to every bidder |
| `POST /tenders/{id}/register` | actor | tender.bid | key | Accept the confidentiality terms and start a bid |

### Title searches

Tests: TestPS07TitleChainEncumbranceAndExpiry.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/chain` | actor | case.edit | key | Record one link of the title chain |
| `PUT /cases/{id}/chain/{entry_id}` | actor | case.edit | key | Change one link of the title chain |
| `POST /cases/{id}/consistency` | actor | case.edit | key | Record an identity or description check |
| `PUT /cases/{id}/consistency/{entry_id}` | actor | case.edit | key | Change an identity or description check |
| `POST /cases/{id}/interests` | actor | case.edit | key | Record a recorded interest or claim |
| `PUT /cases/{id}/interests/{entry_id}` | actor | case.edit | key | Change a recorded interest or claim |
| `POST /cases/{id}/searches` | actor | case.edit | key | Record a registry search |
| `PUT /cases/{id}/searches/{entry_id}` | actor | case.edit | key | Change a registry search |
| `PUT /cases/{id}/title` | actor | case.edit | key | Change the title case details |
| `POST /mandates/{id}/cases/title` | actor | case.edit | key | Open a title case |

### Training

Tests: TestPS29EducationCPDAndCredentialBoundary, TestPS29PaidTrainingFollowsPayment, TestPS29PortfolioNeedsRealWorkAndPermission.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /course-certificates/{id}/correct` | actor | learning.view | key, fresh | Replace a certificate with a corrected one |
| `POST /course-certificates/{id}/revoke` | actor | learning.view | key, fresh | Revoke a certificate |
| `POST /course-enrolments/{id}/finish` | actor | learning.view | key, fresh | Give the result; a completion issues a signed certificate |
| `POST /course-enrolments/{id}/records` | actor | learning.view | key | Record attendance or a score |
| `GET /courses` | actor | learning.view |  | Courses of this workspace |
| `POST /courses` | actor | learning.manage | key | Draft a course |
| `GET /courses/{id}` | actor | learning.view |  | A course of this workspace |
| `PUT /courses/{id}` | actor | learning.manage | key | Change a draft course |
| `POST /courses/{id}/end` | actor | learning.manage | key | Close a finished course or cancel it with refunds |
| `GET /courses/{id}/enrolments` | actor | learning.view |  | Learners of a course, for its trainer and managers |
| `POST /courses/{id}/publish` | actor | learning.manage | key, fresh | Publish a course on fixed terms |
| `POST /directory/certificates/verify` | public |  |  | Check a certificate by its code |
| `GET /directory/courses` | public |  |  | Open courses, workshops and events |
| `GET /directory/courses/{id}` | public |  |  | One published course |
| `GET /directory/profiles/{id}` | public |  |  | Permitted experience and certificates a professional chose to show |

### Valuations

Tests: TestPS09ValuationTraceabilityAndValidity.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `POST /cases/{id}/comparables` | actor | case.edit | key | Record a comparable |
| `PUT /cases/{id}/comparables/{entry_id}` | actor | case.edit | key | Change a comparable |
| `POST /cases/{id}/methods` | actor | case.edit | key | Record a valuation method |
| `PUT /cases/{id}/methods/{entry_id}` | actor | case.edit | key | Change a valuation method |
| `PUT /cases/{id}/valuation` | actor | case.edit | key | Change the valuation case details |
| `POST /mandates/{id}/cases/valuation` | actor | case.edit | key | Open a valuation case |

### Workspaces and firms

Tests: TestPS02NativeAuthLifecycle, TestPS02CredentialAndFirmVerification, TestPS02WorkspacesFirmsAndSuccession, TestPS02ExpiryRevocation.

| Operation | Who | Permission | Needs | Purpose |
|---|---|---|---|---|
| `GET /firm` | actor | workspace.view |  | The firm of the current workspace |
| `PUT /firm` | actor | firm.manage | key | Change trading name, regions and workforce |
| `POST /firm/close` | actor | account.close | key, fresh | Close the firm; records that must be kept stay |
| `GET /firm/invitations` | actor | firm.members.invite |  | List invitations |
| `POST /firm/invitations` | actor | firm.members.invite | key | Invite a person by their confirmed email address |
| `DELETE /firm/invitations/{id}` | actor | firm.members.invite | key | Withdraw an invitation |
| `POST /firm/leave` | actor | workspace.view | key | Leave the current firm |
| `GET /firm/members` | actor | workspace.view |  | List members |
| `PUT /firm/members/{id}` | actor | firm.members.manage | key, fresh | Change a member's roles, unit, capacity or approval limit |
| `POST /firm/members/{id}/reactivate` | actor | firm.members.manage | key | Reactivate a suspended member |
| `POST /firm/members/{id}/remove` | actor | firm.members.manage | key | End a membership; the person keeps their own account and history |
| `POST /firm/members/{id}/suspend` | actor | firm.members.manage | key | Suspend a member at once |
| `GET /firm/people` | actor | firm.manage |  | List partners, directors, beneficial owners and signatories |
| `POST /firm/people` | actor | firm.manage | key | Declare a partner, director, beneficial owner or signatory |
| `DELETE /firm/people/{id}` | actor | firm.manage | key | End a declaration; history is kept |
| `PUT /firm/policy` | actor | firm.manage | key, fresh | Remove permissions from every role of the firm |
| `POST /firm/succession` | actor | firm.succession | key, fresh | Ask verification to approve a new representative |
| `GET /firm/units` | actor | workspace.view |  | List branches and departments |
| `POST /firm/units` | actor | firm.manage | key | Add a branch or department |
| `PUT /firm/units/{id}` | actor | firm.manage | key | Rename, move or deactivate a branch or department |
| `POST /firm/verification` | actor | firm.verify | key, fresh | Submit registration and signatory evidence for verification |
| `POST /firm/verification/refresh` | actor | firm.verify | key | Read the verification decision back |
| `POST /firms` | actor |  | key | Register a firm and its workspace |
| `GET /invitations` | actor |  |  | Invitations addressed to me |
| `POST /invitations/{id}/accept` | actor |  | key | Accept the offered roles and join the firm |
| `POST /invitations/{id}/decline` | actor |  | key | Decline an invitation |
| `GET /workspaces` | actor |  |  | List the workspaces this account may act in |
| `POST /workspaces/{id}/select` | actor |  | key | Switch this session to another workspace without signing in again |
