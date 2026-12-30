# Authentication and onboarding

The normal entry points offer one registration and email or phone sign-in. Both follow canonical OTP, supported MFA methods, required email and authenticator setup, a previous-company consent step, fresh sign-in and authenticated states. Recovery codes are offered on first authenticator setup. The entry points use the canonical session for company creation, invitation acceptance and workspace discovery.

Both clients provide account contact changes with TOTP or recovery-code step-up, contact readback and notification preferences. Web also provides identity evidence filing and lost-contact recovery. Recovery proceeds through proof, file transfer, scan completion, submission, manual status checks and cancellation. The recovery token lives in the page session. Closing the page currently ends the browser's ability to resume that request. A separate cancellation code path is available.

First-time identity review and company verification are genuine gates. Personal identity review has web and Flutter entry points from the workspace picker or settings. Full company verification and cross-device onboarding resumption are open. Mobile lost-contact recovery, external push and prior-identity attachment outside the initial setup flow are also open.

Recovery uses the new contact challenge, two private documents, a separate review submission and server status. Native resumption is opt-in and stores only the recovery handle, requested types and upload receipts in secure storage. The files, names and codes stay out of preferences. The server alone can approve and apply a change. Cancellation accepts either a recovery handle or the notice code.

The unverified company origin is usable for representative onboarding only. Save the versioned profile, confirm recent sign-in, open a review, upload and attach the incorporation certificate, submit and refresh. Return to workspace discovery to check membership again. Renewal requires the previous case identifier.
