# Authentication and onboarding

The normal entry points offer one registration and email or phone sign-in. Both follow canonical OTP, supported MFA methods, required email and authenticator setup, a previous-company consent step, fresh sign-in and authenticated states. Recovery codes are offered on first authenticator setup. The entry points use the canonical session for company creation, invitation acceptance and workspace discovery.

Both clients provide account contact changes with TOTP or recovery-code step-up, contact readback and notification preferences. Web also provides identity evidence filing and lost-contact recovery. Recovery proceeds through proof, file transfer, scan completion, submission, manual status checks and cancellation. Browser recovery can be resumed on a trusted device until the server proof expires. A separate cancellation code path is available.

First-time identity review and company verification are genuine gates. Personal identity review has web and Flutter entry points from the workspace picker or settings. Full company verification and cross-device onboarding resumption are open. Mobile lost-contact recovery, external push and prior-identity attachment outside the initial setup flow are also open.

Recovery uses the new contact challenge, two private documents, a separate review submission and server status. Native resumption is opt-in and stores only the recovery handle, requested types and upload receipts in secure storage. The files, names and codes stay out of preferences. The server alone can approve and apply a change. Cancellation accepts either a recovery handle or the notice code.

The unverified company origin is usable for representative onboarding only. Save the versioned profile, confirm recent sign-in, open a review, upload and attach the incorporation certificate, submit and refresh. Return to workspace discovery to check membership again. Renewal requires the previous case identifier.

Recovery access defaults to this session. A private-device checkbox before proof verification allows resumption from sign-in on web and Flutter. On web the server returns a separate request reference. It checks the reference against the protected cookie on each subsequent operation. Resume checks the current state before rendering upload tasks or a review decision. Forgetting the browser removes access without cancelling the request. Cancellation by notice remains independent.

### Account links and Ownesto ID

Settings → Manage linked accounts uses the current canonical session. The public ten-character ID can be pending. Each target application keeps its independent sign-in. Account links do not grant company membership or import former identities. Owners choose the other application, their verified email, phone or public ID, the purpose and the exact information they wish to share. Contact verification proves control of an address. Only the recipient can approve. Review the current request before confirming a decision. A fresh authentication check can be completed in the panel. Decisions are never retried automatically.

Personal account settings now include a verification history with case type filters, status, timestamps and decision basis. Only checks for the authenticated OWNER subject are requested. These checks do not certify legal title. The certificate picker holds an interrupted selection in memory and separates transfer retry from completion retry. A clean scan is required to attach the document.

Notification quiet hours now have an explicit enable switch, local time fields and an IANA zone. The account gateway validates the zone. Empty, local-only and equal boundaries are rejected. Saving triggers a fresh preferences read and compares the returned schedule and channels. SECURITY remains permanently enabled. This has no effect on a property or tenancy time zone.

### Additional security checks

Account settings, previous identity, account links, company verification, staff and device removal share ContactStepUp and SecurityProof. Only the canonical session requests and verifies a channel challenge. The server may reject a delivery method based on contact verification, policy or the sign-in channel. Requesting a replacement or switching methods discards the old code. TOTP and recovery proofs omit the challenge ID. Proof of recent authentication does not convey consent to link another identity.

The app gateway exposes canonical OTP login, registration and setup with per-operation field allowlists. It implements neither the separate origin sign-in interface nor the retired staff and registration interfaces. The older regression adapter only accepts a local HTTP server on 127.0.0.1 with an explicit port. Canonical workspace and origin-access requests continue through the existing gateway.

Workspace selection in the browser rechecks active memberships over the account cursor, including newly imported records. It compares role, kind and membership revision to the switch response. Missing or changed membership returns to the picker with a refresh prompt. The native session controller already makes the same checks.
