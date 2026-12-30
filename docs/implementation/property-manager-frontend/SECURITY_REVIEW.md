# Review status

No platform credentials or provider keys are embedded. Web checks origin and a custom request header, restricts the route registry to public PM methods, prevents redirects and keeps tokens behind a strict HttpOnly cookie. TLS is required outside loopback. Native transport disallows insecure release endpoints. Backup is disabled on Android. Field visits are scoped to user and gateway in OS secure storage.

Outstanding checks include multi-replica session storage, rotation and recovery races, local retention after logout, scope revocation, strict validation of dynamic records, file scanning and delivery receipts. Avoid analytics payloads containing contact data, OTPs, tokens, legal documents or command bodies. No external penetration test or complete independent review has been performed.

Account requests use the product allowlist and explicit scopes. Approval posts the observed version and consent hash. Contact confirmation is bound to the session. Link screens never change the selected workspace or grant a mandate. High-risk changes require backend confirmation. The shared link service owns expiry, notification and suspension.

Financial write retries in the browser use a persisted opaque key scoped to the signed-in actor, workspace and intent, coordinated across tabs. Payment allocation readback precedes an eligible payout request. The backend checks the exact amount, line, destination and currency submitted by the web client. Test evidence is in pm-payout and chromium-finance.png.

Recovery uses an independent opaque HttpOnly handle on web with the underlying token in the single-process store. Flutter stores recovery credentials separately in secure storage. Both reject redirecting storage transfers. Web checks ticket origin, media ID, method and expiry for account documents and reports. The applicant can cancel, and the original account can use a cancellation notice. The signed test covers the applicant route. Device contact updates, closure, private PDF and positive recovery after review still require device verification.

PM evidence checks now demand a matching object ID, actor and domain, READY and CLEAN. The existing VerifyEvidence path for other consumers is unchanged. Field and incident uploads use ordinary media objects separate from identity evidence. Key mutation requires current custody and scoped authority. Inactive mandates cannot transfer custody or append incident evidence. Backend tests include missing scan verdict, wrong object, former custodian and self-transfer.
