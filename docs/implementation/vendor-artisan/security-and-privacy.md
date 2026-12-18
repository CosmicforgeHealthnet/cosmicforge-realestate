# Access, evidence and privacy

## Entry points

The [routing decision](../../architecture/VENDOR_ARTISAN_COMPATIBILITY.md) binds both public prefixes to the same issuer, audience and session authority. The gateway checks the token, removes untrusted caller context and delegates a signed actor and session to the service. Authorization is resolved against current database records. Internal operations have a separate caller policy documented in [the operation index](api-event-worker-inventory.md). A public path must never forward an arbitrary internal method.

An access challenge expires after ten minutes, with a one-minute resend delay and five code attempts. Keep VENDOR_ARTISAN_OTP_KEY behind a protected secret reference shared by the API and worker. Use the same mailbox challenge for the specified purpose only. Recovery revokes prior sessions. Address changes require current step-up and proof of access to the replacement mailbox. An unknown recovery address must not reveal account existence. Never include a code, session token or signing material in a test report.

## Authorization checks

| Action | Required scope | Negative check |
| --- | --- | --- |
| Submit legal or trade evidence | Owner, exact workspace, subject and requirement, ready restricted document | Reject foreign uploads, duplicate registration and expired or superseded proof. TestRejectedEvidenceReapplication |
| Grant a new role or category | Independent approval tied to current legal and category verification | One trade approval must not unlock an unrelated category. TestEvidenceSignalsPreserveOtherGrant |
| Invite a worker | Authorized company owner with recent step-up, active role and exact branch where applicable | Reject a stale template, extra permissions and revoked employment. TestCompanyStaffAccess |
| Record a shift or attendance | Named employee, current qualification, assignment, appointment and permitted device | Stop work on a hazard. Recheck the roster after offline submission. TestCompanyFieldTeams |
| Record customer information | Verified owner in the relevant role, attested purpose, retention and channel | Deny foreign contact, role mismatch, export replay after withdrawal and identity linking. TestContactPrivacy |
| Decide or replay an exception | Scoped Admin operator and a separate authorized reviewer where required | Preserve the original target, version and command key. TestBoundedOutboxReplay |
| Close a role or workspace | Owner, fresh step-up, approved case, clear holds and current Payment response | Block unresolved work, missing clearance and revoked sessions. TestProviderPrivacyAndClosure |

## Information boundaries

- [Customer records](../crm.md) keep walk-ins apart from platform history. An order reference can select prior-customer pricing without revealing a buyer account. Withdrawn permissions and expired exports stop access immediately.
- [Field communications](../field-access.md) use resource-bound participation. Losing an assignment prevents local re-entry while remote removal is retried. CF Meet owns membership confirmation and messages.
- [Notification delivery](../provider-notifications.md) checks current recipients and channel policy. Outbox publication and a queued notification are different from delivery. Preserve the message reference when retrying.
- [Insurance and incidents](../insurance-governance.md) keep policy identifiers, incident details and original proof restricted. An unavailable insurer cannot produce an accepted claim.
- [Privacy and closure](../privacy-closure.md) explains preservation holds, assisted access and pseudonymization. A hold prevents destructive action. A closed role does not remove another workspace or erase an obligation.

For an access incident, preserve the actor, command ID, evidence IDs and timestamps. Revoke the relevant session, role, device or membership through its owning service. Inspect the audit trail without printing private documents or signed download URLs. Verify a fresh request through each affected prefix and a signed caller after revocation. Route a correction through the original review and appeal process. Never restore access by editing a projection or replaying a positive proof event.
