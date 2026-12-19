# Access, evidence and privacy

## Entry points

The [routing decision](../../architecture/VENDOR_ARTISAN_COMPATIBILITY.md) binds both public prefixes to the same issuer, audience and session authority. The gateway checks the token, removes untrusted caller context and delegates a signed actor and session to the service. Authorization is resolved against current database records. Internal operations have a separate caller policy documented in [the operation index](api-event-worker-inventory.md). A public path must never forward an arbitrary internal method.

An access challenge expires after ten minutes, with a one-minute resend delay and five code attempts. Keep VENDOR_ARTISAN_OTP_KEY behind a protected secret reference shared by the API and worker. Use the same mailbox challenge for the specified purpose only. Recovery revokes prior sessions. Address changes require current step-up and proof of access to the replacement mailbox. An unknown recovery address must not reveal account existence. Never include a code, session token or signing material in a test report.

## Recovery assistance

A caller can include `request_review: true` in the mailbox recovery request. Known and unknown addresses receive the same challenge response. Within the resend cooldown, the caller can add a request to an existing challenge. The queue accepts one referral per matching active account in 24 hours and suppresses duplicates while pending. It sends a separate opaque case reference and subject to Admin, excluding the address, challenge ID and code. Check the source, subject and request binding on the signed receipt. A failure retries with the same case key. After six unsuccessful attempts the referral enters EXHAUSTED for operational review.

A referral is an unverified request for support. Independently establish identity before providing assistance. A decision cannot issue a token, set a password, transfer an account, change an address or release a payment. Successful mailbox verification remains a separate command.

## Withdrawal and outstanding obligations

The affected capability and active category show WITHDRAWING while the closure review is open. The original signed authority and terms remain available for servicing. New business checks lock the workspace and read pending intake restrictions again before committing. Other roles stay available unless closure covers the workspace. A pending point-of-sale shift blocks completion. Clerks can still count an existing till, and variance approval requires a distinct authorized reviewer. Recheck active obligations, payment clearance, legal holds and the current Admin decision at completion. TestProviderPrivacyAndClosure and TestMultiSellerCommitments exercise these boundaries.

## Directory and evidence

An owner uploads a logo or gallery item specifically as `PROFILE_IMAGE` for Vendor or `SERVICE_PROFILE_IMAGE` for Artisan. The owner includes `logo_media_id` and up to twelve distinct `gallery_media_ids` in the profile details. The service checks upload ownership, purpose, workspace and scan state before moderation and again before publication. Showroom labels are public names. Customer locations, personal phone numbers and private access instructions do not belong in them. Contact choices are IN_APP, BOOKING or REQUEST_QUOTE. A company can set `link_other_role` on both revisions. Only two independently eligible and published profiles in the same company may reference each other.

Marketplace reads GET `/api/v1/marketplace/catalogue/storefronts/{id}/image?version=1&position=0` for a logo and positions 1 through 12 for gallery images. It forwards only the revision and position under its own signed identity. An expired, replaced, suspended or paused publication cannot issue another link. Already issued links remain subject to the Media expiry. Buyer visit evidence and verification documents are ineligible. Profile results return the image count and availability without raw Media identifiers. The image response is private and has a no-store policy.

On product and service searches, `min_price_minor` and `max_price_minor` are inclusive NGN list-price bounds. A stock filter must match the same product variant as the price range. Negotiated rates still need an authorized quotation. A quote-only service does not have a zero selling price. Services support `skill` and `min_capacity`. Capacity represents the published limit. Use `available=true` to check availability. A `min_rating` of 1 through 5 filters the average across independently approved reviews for that exact role and listing, with equal weight per review. A reviewer's dimensions are averaged before combining reviews. An unrated listing cannot pass a minimum rating filter. Search results do not reserve inventory.

## Challenges to a rejection

Use POST `/verification-cases/{id}/appeal` after step-up with the original verification ID and grounds. GET on the same path returns only the owner's pending or decided challenge. The worker matches a category appeal to its rejected Admin parent. A challenge to a document rejection goes to independent review in the Admin high-risk queue. Both paths check the evidence digest, case identity, source service, version and distinct reviewers. A mismatch keeps the challenge unresolved. The local grounds are removed on decision. Admin holds the review record.

Overturning a category decision permits fresh evidence under `/verification-cases/{id}/reapply`. A new attempt retains the previous decision and requires new Verification evidence and a separate category approval. The same replacement endpoint handles expiry and rejected documents. Verification remains authoritative for the document outcome. A successful challenge alone grants no permission or financial authority.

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

## Company authority and quotation privacy

Branch, department and team changes require an owner session with recent step-up. A team placement checks the active membership, permission grants, branch region and current placement version. It leaves access scopes unchanged. Move employees before retiring a team. Revoke a membership to close its assignment immediately. History remains in the workspace. A company changing its representatives must submit both new authority documents and a complete business dossier. A delayed review cannot extend the prior proof.

Customer quotation requests identify eligible sellers by published product and revision. Provider resolves private workspace identifiers. The buyer's budget, account and other invitations stay out of supplier lists and outbox payloads. A supplier must own the invited revision. Buyer reads use a signed Marketplace delegation and verify request and offer scope. The quotation is indicative. Ordinary checkout still requires a current quote, stock hold and payment consent.

## Broker and recovery boundaries

The Provider worker subscribes to Payment through thirteen single-filter durables. Each create permission specifies one exact subject. The worker may inspect, pull and acknowledge its own consumers. It cannot publish a finance event or create an unfiltered Payment feed. [The inventory check](../../../scripts/contracts/render_provider_inventory.py) compares the declared subjects, Payment schemas and staging broker permissions.

A Payment event can schedule a fresh read of a matching source record. The consumer checks the issuer, event type and aggregate before advancing the local readback generation. A delayed or duplicate notification cannot settle a charge. Read Payment under the original reference before retrying an ambiguous action. Marketplace uses a separate durable for appointment, recall and restriction notices. Delivery requires a current recipient check, and the event cannot supply a message destination.

Reviewers can inspect `GET /api/v1/admin/vendor-artisan/worker-observations`. Compare consecutive failures, attempt counts, duration and timestamps with the underlying workflow queue. This endpoint excludes payloads and exception text. A completed sweep can leave individual items awaiting retry. Missing observations mean no completed sweep was recorded for the step.

See [service matching](service-matching.md) for coarse dispatch location handling.
