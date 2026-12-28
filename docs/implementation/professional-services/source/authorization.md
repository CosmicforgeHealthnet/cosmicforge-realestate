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
