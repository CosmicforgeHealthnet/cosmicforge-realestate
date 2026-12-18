# Field access and communications

## Conversation authority

Provider migration 67 derives eligibility from the current transaction. Under the Provider, Marketplace and Professional Services API prefixes, POST to `/communications/contexts` with `resource_type` and `resource_id`. Each member requests their own grant. A customer needs the matching buyer reference. Staff need their exact active assignment and credentials. A principal contractor needs a current approved schedule. No request can nominate another participant.

Use ORDER, DELIVERY, WARRANTY, DISPUTE (an appealed or rejected product claim), RENTAL, QUOTE (an open service request), JOB, TRADE (a project booking) or WORKMANSHIP. GET `/communications/contexts/{id}` returns the requesting member's current status. POST `/{id}/participants/revoke` under that collection with the member's `grant_id` to leave. Grants last at most 24 hours. An absent, revoked or replaced assignment prevents further access. The worker checks current access, expiration, participant identity and remote availability. Recovery after an ambiguous admission retains the original principal for removal.

CF Meet owns all conversations and messages. The shared transport targets the [pinned Messaging contract](../../contracts/external/cf-meet/messaging-v1.subset.json). No messages or join links are generated here. Unconfigured or unmapped participants remain PENDING_AUTHORITY. An ACTIVE response requires a confirmed remote membership. REVOKING means local access is closed and removal at the authority is pending. With the worker running normally the next reconciliation becomes eligible after one minute. Outages can delay external removal.

Keep `PROVIDER_CFMEET_API_BASE_URL`, `PROVIDER_CFMEET_API_CREDENTIAL`, `PROVIDER_CFMEET_ACTING_PRINCIPAL_ID` and `PROVIDER_CFMEET_PRINCIPALS` unset for this build. A future activation requires an independent Platform Access mapping per domain and account, delivered through protected configuration on the API and worker. The mapping is a JSON object keyed by domain, colon and account ID, with distinct CF Meet UUIDs. No request can create an identity. The Business adapter retains its namespace and idempotency keys.

## On-site safety and disconnected work

Provider migration 70 adds records under `/artisan/jobs/{id}`. The following operations apply to the assigned visit.

- Read `/field-status` for current version, safety requirements, open stops and scoped records. Report a hazard at `/stop-work` immediately. An old booking version never prevents a stop. Unsafe-work, accident or injury incident reports also open a stop on an active booking. Existing visit codes and device grants are revoked.
- The owner uses a fresh step-up to record the mitigation and stop ID at `/clear-stop`. The current lead must confirm PPE, hazard controls and permits on the current version at `/safety-check` before starting or resuming work subject to a safety requirement. The checklist records attestations. It does not issue permits.
- POST `/offline-grants` with device ID and current booking version while online. The grant is bound to the account, device, booking, slot and assignment and lasts at most two hours. Store only the granted details using device encryption and erase the cache on logout, revocation or expiry. Keep occupant details, approval controls and access codes out of the cache.
- Send one observation at a time to `/offline-sync` with grant ID, device ID, operation UUIDv7, grant version, observation time, kind and detail. EVIDENCE also requires a private scanned upload belonging to this visit. PROGRESS, TIME and CHECKLIST are observations only. The server requires fresh credentials. A version conflict returns a reviewable record. Changing an already submitted operation is rejected.
- Use `/offline-review` with a fresh owner session, record ID, ACKNOWLEDGED or DISMISSED decision and reason. Acknowledging a record does not change visit status, grant access, alter payroll or approve a charge.

The local HTTP test `TestCompanyFieldTeams` exercises the CF Meet outage, retry, unmapped worker, member receipt and failed external removal. The same fixture covers offline observations, altered operations, revoked grants and safety stops. Deployment, real principal issuance and device-side encryption implementation are outside this backend build.
