# Review status

No platform credentials or provider keys are embedded. Web checks origin and a custom request header, restricts the route registry to public PM methods, prevents redirects and keeps tokens behind a strict HttpOnly cookie. TLS is required outside loopback. Native transport disallows insecure release endpoints. Backup is disabled on Android. Field visits are scoped to user and gateway in OS secure storage.

Outstanding checks include multi-replica session storage, rotation and recovery races, local retention after logout, scope revocation, strict validation of dynamic records, file scanning and delivery receipts. Avoid analytics payloads containing contact data, OTPs, tokens, legal documents or command bodies. No external penetration test or complete independent review has been performed.

Account requests use the product allowlist and explicit scopes. Approval posts the observed version and consent hash. Contact confirmation is bound to the session. Link screens never change the selected workspace or grant a mandate. High-risk changes require backend confirmation. The shared link service owns expiry, notification and suspension.

Financial write retries in the browser use a persisted opaque key scoped to the signed-in actor, workspace and intent, coordinated across tabs. Payment allocation readback precedes an eligible payout request. The backend checks the exact amount, line, destination and currency submitted by the web client. Test evidence is in pm-payout and chromium-finance.png.
