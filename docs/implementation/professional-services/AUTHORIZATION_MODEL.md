<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Authorization model

## Who acts

| Actor | How the service knows them | What bounds them |
|---|---|---|
| Professional | Access token of this service (Ed25519, one audience), checked against the account, session, device, workspace and membership on every request | Role in the current workspace, own credential, part in the mandate |
| Client from another service | A signed service token of Property Operations, Property Manager or Marketplace that names the acting person | The party of the request or mandate: domain, person and company must match |
| Client without an account | A link token of one client record, stored as a hash, with an expiry | That client's records only |
| Institution's system | An API key, stored as a hash, with scopes, portfolios and a quota | The portfolios the key was granted |
| Service | A signed token with this service as audience | The callers listed on the operation; an unlisted service gets 403 |
| Administrator | The Admin service with the named administrator | Oversight reads and recorded decisions; no operation signs, edits a report or verifies a licence |

One account has one sign-in. Several licences, personal work and any number of
firms are workspaces of that account; `POST /workspaces/{id}/select` changes the
session, never the identity. Headers and body fields cannot choose an account, a
workspace or a party.

## What every restricted act needs

1. An active account, session and device.
2. A current membership of the workspace.
3. The permission below. Nothing is allowed by default.
4. For regulated work, a verified and unexpired credential for the service and
   jurisdiction, valid cover where policy asks for it, and no restriction.
5. A part in the mandate, or `engagement.view_all` for reading.
6. The client's authority over the property, sale or project, proved by the
   service that owns it before the request arrives here.
7. The current state and version.
8. A recent sign-in for lasting effects, and a second factor for signatures.

A proprietor manages the firm and does not gain a licence: signing always checks
the signer's own credential. A certificate is not a payment approval, and an
appointment is not permission to spend. An administrator's restriction never
creates a credential, and a professional cannot approve a title, a transfer or a
publication.

`PROPRIETOR` holds every permission; it moves only through a
verified succession. `ASSISTANT` is the role of a delegate for assisted work and cannot sign,
accept, approve or share.

## Property, sale and project claims

A request or tender that names a property, sale or project is proved at the
service that owns it before it reaches this service: Property Operations checks
the acting person's authority over the property and that the sale or project
belongs to it. Marketplace customers name a property only as buyer, tenant or
other, never as its owner, and never a project. A buyer without a record sends
`property_label`.

## One Property Operations sign-in

A person with a personal and a company workspace uses one canonical session. For
every request Property Operations proves the selected workspace, a live origin
session for exactly that person or company membership, and each property,
appointment, project or sale the request names. It then calls this service as the
original domain and party: `individual-owner` for the person, or
`business-operations` with the company. This service therefore keeps two separate
clients, contracts and payers, even when both origins use the same record ID. A
second factor of one identity never confirms a commitment of the other. Ending a
membership, a property grant or a session ends the access at the next request.

Professionals do not sign in there. Their accounts, sessions, second factors and
workspaces belong to this service alone.

## Account and workspace migration

An original account keeps its id and sessions. Its stored password hash is removed; the
person signs in with a code to the same email address. It receives one personal
workspace. Its original profile becomes one credential with the same id. A
contractor company becomes a firm that is unverified or under review. Two accounts
that claim one licence are not merged: the newer claim is quarantined until an
administrator decides.

## Roles

A cell is filled when the role holds the permission. A personal workspace has
the permissions of its owner without the `firm.*` ones.

| Permission | Client Support | Finance Approver | Finance Maker | Independent Inspector | Practice Lead | Practitioner | Principal Contractor | Proprietor | Records Admin | Scheduler | Trainee | Meaning |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `account.close` |  |  |  |  |  |  |  | yes |  |  |  | Close the workspace. |
| `ai.assist` |  |  |  |  | yes | yes |  | yes |  |  |  | Request AI assistance. |
| `ai.manage` |  |  |  |  |  |  |  | yes |  |  |  | Allow AI assistance and set its retention. |
| `ai.review` |  |  |  |  | yes | yes |  | yes |  |  |  | Accept or reject AI suggestions. |
| `analytics.view` |  | yes |  |  | yes |  |  | yes |  |  |  | Read workspace analytics. |
| `batch.run` |  |  |  |  | yes |  |  | yes |  |  |  | Import and run portfolio batches. |
| `calendar.manage` |  |  |  | yes | yes | yes | yes | yes |  | yes |  | Manage availability, bookings and visits. |
| `calendar.view` | yes |  |  | yes | yes | yes | yes | yes |  | yes | yes | See bookings. |
| `case.edit` |  |  |  | yes | yes | yes |  | yes |  |  | yes | Record specialist work. |
| `case.view` |  |  |  | yes | yes | yes | yes | yes |  |  | yes | Read specialist case files. |
| `certification.issue` |  |  |  | yes |  | yes |  | yes |  |  |  | Issue an independent certificate. |
| `client.manage` | yes |  |  |  | yes |  |  | yes |  |  |  | Create and change clients, leads and opportunities. |
| `client.view` | yes |  | yes |  | yes | yes | yes | yes |  | yes |  | See clients and leads. |
| `communication.manage` | yes |  |  |  | yes | yes | yes | yes |  |  |  | Open and revoke communication contexts. |
| `complaint.manage` |  |  |  |  | yes |  |  | yes |  |  |  | Handle complaints and protected reports. |
| `conflict.declare` |  |  |  | yes | yes | yes | yes | yes |  |  |  | Record conflict checks. |
| `credential.submit` |  |  |  | yes |  | yes | yes | yes |  |  | yes | Submit own credentials for verification. |
| `credential.view` |  |  |  | yes | yes | yes | yes | yes |  |  | yes | See credentials. |
| `engagement.manage` |  |  |  |  | yes |  |  | yes |  |  |  | Create engagements, team and scope. |
| `engagement.quote` |  |  |  |  | yes | yes | yes | yes |  |  |  | Draft and issue quotes. |
| `engagement.view` |  | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | See assigned engagements. |
| `engagement.view_all` |  | yes | yes |  | yes |  |  | yes | yes | yes |  | See every engagement of the workspace. |
| `evidence.contribute` |  |  |  | yes | yes | yes | yes | yes |  |  | yes | Upload and request evidence. |
| `evidence.hold` |  |  |  |  |  |  |  | yes | yes |  |  | Apply and release legal holds. |
| `evidence.share` |  |  |  |  | yes | yes |  | yes |  |  |  | Grant and revoke evidence access. |
| `evidence.view` |  |  |  | yes | yes | yes | yes | yes |  |  | yes | Read shared assignment evidence. |
| `export.create` |  |  |  |  | yes |  |  | yes | yes |  |  | Export workspace records. |
| `finance.approve` |  | yes |  |  |  |  |  | yes |  |  |  | Approve firm payments, expenses and external records. |
| `finance.view` |  | yes | yes |  |  |  |  | yes |  |  |  | Read invoices and statements. |
| `firm.manage` |  |  |  |  |  |  |  | yes |  |  |  | Change firm details, branches, departments and policy. |
| `firm.members.invite` |  |  |  |  | yes |  |  | yes |  |  |  | Invite staff. |
| `firm.members.manage` |  |  |  |  |  |  |  | yes |  |  |  | Change roles, suspend or remove staff, transfer work. |
| `firm.succession` |  |  |  |  |  |  |  | yes |  |  |  | Start or complete a change of firm representative. |
| `firm.verify` |  |  |  |  |  |  |  | yes |  |  |  | Submit firm registration and signatory evidence. |
| `institution.manage` |  |  |  |  | yes |  |  | yes |  |  |  | Manage institutional clients, portfolios and API access. |
| `invoice.draft` |  |  | yes |  |  |  |  | yes |  |  |  | Prepare invoices and credit notes. |
| `invoice.issue` |  |  | yes |  |  |  |  | yes |  |  |  | Issue invoices. |
| `learning.manage` |  |  |  |  |  |  |  | yes |  |  |  | Publish programmes and record completion. |
| `learning.view` | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | See learning and CPD records. |
| `mandate.accept` |  |  |  |  | yes |  |  | yes |  |  |  | Accept and terminate mandates for the workspace. |
| `offering.manage` |  |  |  |  | yes |  |  | yes |  |  |  | Create, publish and withdraw services and rate cards. |
| `passport.publish` |  |  |  |  | yes | yes |  | yes |  |  |  | Contribute records to a property passport. |
| `payout.manage` |  | yes |  |  |  |  |  | yes |  |  |  | Choose the payout destination. |
| `project.approve` |  |  |  |  | yes |  |  | yes |  |  |  | Approve baselines and change orders for the workspace. |
| `project.edit` |  |  |  |  | yes | yes | yes | yes |  |  |  | Maintain schedules, diaries, RFIs and risks. |
| `project.view` |  |  |  | yes | yes | yes | yes | yes |  |  | yes | Read project workbenches. |
| `report.deliver` |  |  |  | yes | yes | yes |  | yes |  |  |  | Deliver signed reports. |
| `report.draft` |  |  |  | yes | yes | yes |  | yes |  |  | yes | Draft reports and case findings. |
| `report.review` |  |  |  | yes | yes | yes |  | yes |  |  |  | Review drafts. |
| `report.sign` |  |  |  | yes |  | yes |  | yes |  |  |  | Sign own reports with a current credential. |
| `report.view` |  |  |  | yes | yes | yes | yes | yes | yes |  | yes | Read reports. |
| `report.withdraw` |  |  |  | yes |  | yes |  | yes |  |  |  | Withdraw a signed report. |
| `review.respond` |  |  |  |  | yes | yes |  | yes |  |  |  | Respond to and appeal reviews. |
| `subscription.manage` |  |  |  |  |  |  |  | yes |  |  |  | Manage subscriptions. |
| `tender.award` |  |  |  |  |  |  |  | yes |  |  |  | Award a tender. |
| `tender.bid` |  |  |  |  | yes | yes | yes | yes |  |  |  | Prepare and submit bids. |
| `tender.evaluate` |  |  |  |  | yes |  |  | yes |  |  |  | Score sealed bids. |
| `tender.manage` |  |  |  |  | yes |  |  | yes |  |  |  | Publish and administer tenders. |
| `tender.view` |  |  |  |  | yes | yes | yes | yes |  |  |  | See tenders. |
| `time.approve` |  | yes |  |  | yes |  |  | yes |  |  |  | Approve time and expenses of others. |
| `time.record` | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | Record own time and expenses. |
| `workspace.view` | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | yes | See the workspace, its members and its policy. |

## Operations by permission

Audiences: `actor` is a signed-in professional; `client` is a customer whose own
service vouches for them, or a holder of a client link; `internal` is a named
service; `public` needs no account.

| Audience | Permission | Operations | Second factor or fresh sign-in |
|---|---|---:|---:|
| actor | own record or party check | 102 | 9 |
| actor | `account.close` | 2 | 1 |
| actor | `ai.assist` | 5 | 0 |
| actor | `ai.manage` | 1 | 1 |
| actor | `ai.review` | 1 | 0 |
| actor | `analytics.view` | 5 | 0 |
| actor | `calendar.manage` | 8 | 0 |
| actor | `calendar.view` | 5 | 0 |
| actor | `case.edit` | 117 | 0 |
| actor | `case.view` | 9 | 0 |
| actor | `client.manage` | 8 | 0 |
| actor | `client.view` | 3 | 0 |
| actor | `communication.manage` | 4 | 0 |
| actor | `complaint.manage` | 3 | 0 |
| actor | `conflict.declare` | 1 | 0 |
| actor | `engagement.manage` | 6 | 0 |
| actor | `engagement.quote` | 7 | 0 |
| actor | `engagement.view` | 6 | 0 |
| actor | `evidence.contribute` | 6 | 0 |
| actor | `evidence.hold` | 3 | 2 |
| actor | `evidence.share` | 2 | 0 |
| actor | `evidence.view` | 5 | 0 |
| actor | `export.create` | 7 | 2 |
| actor | `finance.approve` | 6 | 3 |
| actor | `finance.view` | 11 | 0 |
| actor | `firm.manage` | 7 | 1 |
| actor | `firm.members.invite` | 3 | 0 |
| actor | `firm.members.manage` | 4 | 1 |
| actor | `firm.succession` | 1 | 1 |
| actor | `firm.verify` | 2 | 1 |
| actor | `institution.manage` | 75 | 9 |
| actor | `invoice.draft` | 5 | 0 |
| actor | `invoice.issue` | 3 | 0 |
| actor | `learning.manage` | 4 | 1 |
| actor | `learning.view` | 7 | 3 |
| actor | `mandate.accept` | 6 | 2 |
| actor | `offering.manage` | 6 | 0 |
| actor | `passport.publish` | 3 | 0 |
| actor | `payout.manage` | 4 | 4 |
| actor | `report.deliver` | 1 | 0 |
| actor | `report.draft` | 5 | 0 |
| actor | `report.review` | 1 | 0 |
| actor | `report.sign` | 1 | 1 |
| actor | `report.view` | 5 | 0 |
| actor | `report.withdraw` | 1 | 1 |
| actor | `review.respond` | 2 | 0 |
| actor | `subscription.manage` | 6 | 2 |
| actor | `tender.award` | 1 | 1 |
| actor | `tender.bid` | 10 | 1 |
| actor | `tender.evaluate` | 2 | 0 |
| actor | `tender.manage` | 10 | 0 |
| actor | `tender.view` | 5 | 0 |
| actor | `time.approve` | 2 | 0 |
| actor | `time.record` | 12 | 0 |
| actor | `workspace.view` | 9 | 1 |
| client | `batch.submit` | 1 | 0 |
| client | `export.read` | 1 | 0 |
| client | `portfolio.read` | 2 | 0 |
| internal | own record or party check | 118 | 0 |
| public | own record or party check | 81 | 0 |
