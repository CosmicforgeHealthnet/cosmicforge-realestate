# Review status

No platform credentials or provider keys are embedded. Web checks origin and a custom request header, restricts the route registry to public PM methods, prevents redirects and keeps tokens behind a strict HttpOnly cookie. TLS is required outside loopback. Native transport disallows insecure release endpoints. Backup is disabled on Android. Field visits are scoped to user and gateway in OS secure storage.

Outstanding checks include multi-replica session storage, rotation and recovery races, local retention after logout, scope revocation, strict validation of dynamic records, file scanning and delivery receipts. Avoid analytics payloads containing contact data, OTPs, tokens, legal documents or command bodies. No external penetration test or complete independent review has been performed.

Account requests use the product allowlist and explicit scopes. Approval posts the observed version and consent hash. Contact confirmation is bound to the session. Link screens never change the selected workspace or grant a mandate. High-risk changes require backend confirmation. The shared link service owns expiry, notification and suspension.

Financial write retries in the browser use a persisted opaque key scoped to the signed-in actor, workspace and intent, coordinated across tabs. Payment allocation readback precedes an eligible payout request. The backend checks the exact amount, line, destination and currency submitted by the web client. Test evidence is in pm-payout and chromium-finance.png.

Recovery uses an independent opaque HttpOnly handle on web with the underlying token in the single-process store. Flutter stores recovery credentials separately in secure storage. Both reject redirecting storage transfers. Web checks ticket origin, media ID, method and expiry for account documents and reports. The applicant can cancel, and the original account can use a cancellation notice. The signed test covers the applicant route. Device contact updates, closure, private PDF and positive recovery after review still require device verification.

PM evidence checks now demand a matching object ID, actor and domain, READY and CLEAN. The existing VerifyEvidence path for other consumers is unchanged. Field and incident uploads use ordinary media objects separate from identity evidence. Key mutation requires current custody and scoped authority. Inactive mandates cannot transfer custody or append incident evidence. Backend tests include missing scan verdict, wrong object, former custodian and self-transfer.

Offline camera evidence is encrypted per photo using AES-GCM with a fresh 256-bit key. Only the OS-secured queue holds the decryption key. Authenticated data binds the gateway, user, visit and operation. Temporary camera files are removed by the capture helper. Photos are decrypted for upload after matching a live assigned task and version. Local photo deletion follows durable persistence of the scanned media reference. Tests reject altered ciphertext and mismatched account context.

Offline visits are limited to the assigned account and workspace. Browser IndexedDB entries use non-extractable per-scope AES-GCM keys, task-bound authenticated data and a new IV per write. Keys live on the same origin. This protects against casual inspection, not compromised origin scripts or a compromised browser profile. Offline editing expires after 12 hours. Expired pending changes remain encrypted for recovery. The gateway session account is checked for queued writes and photo upload. Cold starts require a connection. Local storage can be evicted by the browser. Background sync requires an open session.

pm-target tested a manager authorised on two properties. The first mandate was denied a listing edit for the second property. The same edit with that property's mandate succeeded. Repair mismatches and period limits also passed. pm-workorders rejected a mismatched Business property in vendor-quote readback.

An unavailable approval source now yields UNKNOWN_PENDING_READBACK, even with an older APPROVED snapshot. Wrong approval IDs, inconsistent assignment, property or digest, and unknown states cannot produce an approval. USED, REJECTED, WITHDRAWN and EXPIRED remain terminal. Recovery after a missing source reference rechecks the live mandate, capability, freshness and assignment and repeats the stored body with the same key.

A pending local sign-out sets an opaque browser marker, locks the visible account in all listening tabs and retries through the session server on reconnect or reload. The marker contains no credential and cannot revoke a remote session until the server is reached. The two-tab offline and reload test passed in Chromium, Firefox and WebKit. Signed calls bind the selected account to the BFF session. P081 accepts a one-time position with explicit consent and rejects incomplete or out-of-range coordinates. The task readback omits the coordinates. No location is needed to inspect a property.

P076 returns firm_id from the saved source authority. The browser and Flutter require a matching workspace to save or display a visit. Older unlabelled downloads require online revalidation. A foreground membership check runs every 12 seconds in a company workspace. Server access checks remain authoritative. Previously authorised disconnected records may remain readable within their local 12-hour window until a connection or a known term expiry. There is no claim of immediate remote wiping.

pm-scoped-history checked personal and firm filters, invalid selectors, pagination, a pending command and the staff grant boundary against PostgreSQL. Revoking a grant through the real handler removed the source result and payload from the actor’s list, detail and original-key retry. The command stayed committed. The source in this test was a signed test double. A different actor received 404. This does not certify every other use of mandate history or every external integration.

pm-viewing-receipts ran 108 Go tests and subtests with PostgreSQL and the gateway. Public visitor receipts omit codes and the short-code digest. This earlier check predated encrypted delivery. See the later visitor code review below.

P018, P020 and P021 now re-evaluate the live assignment, scoped capability and freshness before revealing approval terms. A signed committed command that consumes a mandatory approval also updates the local state in the same transaction. The state cannot regress to an actionable approval after a late source reply.

pm-survey-go2 checked denial before directory search without professional authority. The PostgreSQL grant projection test covers an active grant, expiry, cancellation, wrong recipient, closed room and mismatched appointment. pm-survey3 separately verifies no sale access to the land survey or confidential findings.

## Visitor code review

New code-bearing arrivals use the shared authenticated sealer with a dedicated PM key ring. The persistent fingerprint is keyed per command. The source receives the original terms and canonical digest. Public receipts omit the code, key reference and digest. An authenticated ciphertext cannot move to another command. The settlement update accepts only unresolved states. The fixture verifies delayed timeouts cannot undo a worker decision. The independent database and device tests are recorded in the evidence log. This protects the PM command record, not backups, other services or operator-managed infrastructure.

pm-visitor-go passed 110 checks and subtests on a migrated PostgreSQL instance. Includes legacy pending row upgrade and resend with original key and digest, key rotation, wrong-key rejection, substitution between two commands and terminal-state protection. Older backup copies require separate retention controls.

Supplier readback checks actor, mandate, membership term, assignment, property and supplier command. P139 now rechecks scope after the provider round trip before returning a fresh proposal type and permission revision. Both clients require separately approved terms and refuse the original catalogue version as an implicit return authority.
