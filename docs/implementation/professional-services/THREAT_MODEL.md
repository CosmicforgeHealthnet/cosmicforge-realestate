# Professional Services: threat model

Assets: licence and firm evidence, client data rooms, signed reports, mandate
terms, payment instructions, and the reputation of real professionals.

| Threat | Control |
|---|---|
| Account takeover by stolen password | TOTP with single-use codes, recovery codes stored as hashes, throttling per address and per network, a notice on each new device |
| Stolen refresh token | Rotation; replay of a consumed token ends the session |
| Registration used to find who has an account | Registration, recovery and email change answer the same for known and unknown addresses |
| Stolen session used for lasting harm | A recent step-up is required for evidence, roles, closure and signing, and does not follow the user to another workspace |
| Removed or suspended staff keep access | Membership, session and device are read on every request, on old routes too |
| Staff raise their own rights | Nobody grants a role that contains a permission they lack; the proprietor changes only through a verified succession |
| Unlicensed person does restricted work | One gate checks service, jurisdiction, expiry, cover and restrictions at the time of the act |
| Two accounts claim one licence | The later claim is quarantined; an unverified claim cannot block the real holder |
| Verification answer swapped between subjects | A decision counts only for the exact case, type, subject and reference that was submitted |
| Other tenants' records | Every query carries the workspace; a foreign id answers "not found" |
| A client names a property, sale or project of somebody else | The service that owns the record proves the person's right to it before the call, and states only what it proved; Marketplace may not claim an owner's role |
| Forged caller, actor or audience | Signed service tokens with one audience; actor headers are ignored |
| Evidence leaks through events, logs or notices | Events carry ids and states; notices never carry evidence, amounts or parties |
| Duplicate or raced commands | Idempotency keys, row locks, optimistic versions, database state guards |

Limits: tokens are bearer tokens for their 15-minute life, checked against the
session on each request here. An operator with database access is outside this
model, as for every service of the platform.
