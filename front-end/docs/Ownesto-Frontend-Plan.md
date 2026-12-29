# Ownesto frontend implementation guide

**General settings first, then individual and business owners**  
Edition 1 · 29 December 2026 · Engineering brief for Codex, design and QA  
Inspected staging baseline [37501541](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/tree/375015416fa3829daafb41c4522d7f1f1450a7b4)

## Start here

This document replaces the earlier marketplace-first prompt. Work in the existing real estate repository on staging. **The current assignment is Phase 1 only.** Deliver an interactive web and Flutter build of shared settings, passwordless account access and a minimal workspace shell. End with a review of those screens and evidence. Phase 2 below is the implementation plan for the next assignment.

The first demonstration should let someone change the theme before signing in, use a code, adjust notification preferences, switch from personal to company work without seeing stale data, then sign out. A returning user should find their device preferences intact and their protected records hidden until authorised.

Do not build the public homepage, marketplace, owner dashboards, manager, artisan, professional or admin applications in Phase 1. Do not start Centralized Admin or CosmicForge AI integration. Keep production, main, live messaging, payments and provider credentials untouched.

## 1. Reconcile staging before editing

| Evidence at the inspected revision | Engineering decision |
|---|---|
| [Shared Flutter gateway](../../apps/property-operations/mobile/lib/src/gateway.dart) still passes passwords and asks for an origin. | Upgrade this client in place. Replace obsolete calls, models, validation, fixtures and tests together. Preserve working property and workspace functionality. |
| [Individual owner references](../../apps/individual-owner/README.md) include mock applications and an offline design gallery. | Inventory routes, state, assets and tests. Preserve the reference archive. Separate fixture-only flows from working integrations. |
| [Owner web package](../../apps/individual-owner/web/package.json) already uses Next.js, TypeScript and Playwright. | Check for a newer unified app at implementation time. Prefer extending one existing web entry point. Record route compatibility and migration decisions before moving anything. |
| [Shared app entry](../../apps/property-operations/mobile/lib/main.dart) reads PO_GATEWAY_URL. | Reuse environment configuration, Flutter and Dio. Inspect current state management and navigation before adding dependencies. |
| [Brand kit](../branding/Ownesto-v2/) includes the guide, fonts, SVGs, CSS, JSON and contrast data. | Use these assets on both platforms. Never ship the full PDF or print files inside a client bundle. |

Check the current SHA, working tree and applicable repository instructions. Preserve unrelated work. Compare the current OpenAPI contracts, running gateway and handoffs. Record discrepancies with file paths and example responses stripped of personal data. Historical password instructions and older screenshots are obsolete.

Read the [system handoff](../../docs/implementation/system-closure/FRONTEND_HANDOFF.md), [one sign-in section](../../docs/implementation/property-operations-consolidation/frontend-handoff.md#one-sign-in-for-personal-and-company-work), [state catalogue](../../docs/implementation/system-closure/states.csv), [activation register](../../docs/implementation/system-closure/EXTERNAL_ACTIVATION_REGISTER.md) and [public contracts](../../contracts/public/openapi/). Review the [brand standards](../branding/Ownesto-v2/Ownesto-Brand-Standards-v2.pdf) before styling screens.

## 2. Phase 1 build order

1. **Inventory and baseline.** Run existing web and mobile checks. List working, mocked, broken and missing routes. Record existing failures separately. Identify the shared shell and the minimum changes needed to host settings.
2. **Brand foundation.** Generate typed web and Dart theme values from the same versioned inputs. Build the component gallery, navigation and pre-login device settings.
3. **Account entry.** Replace password flows with the current gateway state machine, including account setup, contact changes, identity recovery and session expiry.
4. **Workspace shell.** Select the correct personal or company context. Demonstrate isolation with one read-only workspace summary. Preserve existing routes. No new portfolio dashboard in this phase.
5. **Account settings.** Wire supported preferences, push registration and sign-out. Verify server persistence with a fresh read and a second signed-in client where possible.
6. **Review build.** Exercise both themes and platform layouts. Supply screenshots, runnable instructions, actual test results and outstanding dependencies. Stop before Phase 2.

## 3. Settings screen register

Use a two-pane settings layout on wide screens and a list with drill-down pages on mobile. Show a back action, page title, current selection and a clear saved or pending state. Offer Appearance, Language and Accessibility before sign-in. Require authentication for account sections. Keep the active workspace name visible when a setting applies only there.

| ID and route suggestion | Behaviour and acceptance | Scope and persistence |
|---|---|---|
| G01 /settings | Group Device, Account, Workspaces and Help. Show current values and pending actions. Deep links return through sign-in to an authorised destination. | Derive visibility from session and permissions. |
| G02 /settings/appearance | System default, Light and Dark with live sample. React to OS changes only in System. Restore before first paint without a wrong-colour flash. | Local to the device or browser profile. |
| G03 /settings/region | Format a sample date, amount and area. Start with English, Nigerian conventions and ₦. Offer only shipped locales. Support device time zone and explicit supported overrides. | Local presentation. Never change stored UTC dates, transaction currency or legal jurisdiction. |
| G04 /settings/accessibility | Honour system text size, keyboard, screen reader and reduced motion. Provide an additional reduce-motion option. Demonstrate large text without truncating actions. | Local. The stricter reduced-motion preference wins. |
| G05 /settings/account | Show confirmed contact information masked where appropriate and verification state when supplied. Explain unavailable fields. Never infer identity from a company record. | Signed-in person. Only offer edits backed by a verified contract. |
| G06 /settings/contact | Separate change-email and change-phone journeys. Show existing masked contact, proposed contact, challenge, confirmation, expiry and cancellation. Refresh authoritative details after success. | Account. Keep old contact visible until confirmed. |
| G07 /settings/security | Explain code sign-in, handle required second-factor setup, show recovery entry and sign out. Show other devices or revoke actions only when an actual endpoint supports them. | Account and session. No password screens or invented toggles. |
| G08 /settings/notifications | Group by supported topic and channel. Distinguish OS permission, delivery availability and user preference. Mark mandatory safety messages and sign-in codes as required. | Use authenticated preferences API. Never copy preferences between identities. |
| G09 /settings/workspaces | List personal and company memberships, active state and role when available. Create or join a company through the existing account. Handle missing, pending and revoked access. | Membership from server. Revalidate remembered workspace before use. |
| G10 /settings/privacy | Explain notification, camera and file access at point of use. Link to available OS controls and approved policy pages. Distinguish clearing local cache from deleting an account. | Device permissions belong to the OS. Do not invent deletion, export or consent endpoints. |
| G11 /settings/help | Show app version, available support links and copyable request ID on errors. Provide a retry action where safe. | No tokens, personal documents or internal endpoints in diagnostics. |
| G12 /sign-out | Warn about unsaved edits, detach push endpoint when registered, log out, wipe session and workspace state, reset navigation. | Preserve device appearance. Prevent Back from revealing protected screens. |

### Save and failure behaviour

Apply local settings immediately. If persistence fails, explain that the change applies only for this session. Keep each preference versioned, validate stored values and fall back safely. Never put contact info, tokens or property records in the appearance store.

For server forms track the last confirmed state and the draft separately. Disable duplicate submission. On rejection keep the draft, explain the problem and offer retry or discard. On ambiguous results re-read state before resubmitting. A confirmation message requires a real acknowledgement. If leaving with changes, offer Stay or Discard. Clear the old draft on account or workspace change.

## 4. Passwordless account and workspace contract

Use the API gateway. The relative paths in this section follow `/api/v1/property-operations`. Inspect [property-operations.v1.yaml](../../contracts/public/openapi/property-operations.v1.yaml) for exact bodies, headers, response variants and permitted credentials. A listed retired operation is never a reason to expose it.

| Step | Gateway operation | Client responsibility |
|---|---|---|
| A01 Register | POST /auth/register | Collect email, phone and display_name once. No account-type question or separate company registration. |
| A02 Sign in | POST /auth/login | Send email or phone. Show a neutral challenge response even for unknown contacts. |
| A03 Confirm | POST /auth/otp/verify | Use challenge_id and code. Support paste, autofill, replacement challenge, expiry and a masked destination. Follow the returned status. |
| A04 MFA_REQUIRED | POST /auth/mfa/send and /auth/mfa/verify | Use the returned mfa_token and supported factors. Offer send only for applicable channels. |
| A05 SETUP_REQUIRED | /auth/setup/email/*, /auth/setup/mfa/*, /auth/setup/company/* and POST /auth/setup/complete | Process required steps in order using setup_token. Show recovery codes once. Explain ATTACH and KEEP_SEPARATE and require explicit choice. |
| A06 SIGN_IN_REQUIRED or AUTHENTICATED | Return to sign-in or accept session tokens | Only authenticated sessions enter protected navigation. Unknown states fail closed with help. |
| A07 Update contact | POST /auth/email/start and /confirm, or /auth/phone/start and /confirm under the matching prefix | Confirm the new destination with required proof. Do not treat a sent challenge as a verified change. |
| A08 Lost contact | /auth/identity-recovery and its verify, evidence, evidence/complete, submit, status and cancel operations | Support evidence upload, interrupted upload, pending review and final decision. Explain review time without promising approval. |
| A09 Create or join | POST /companies or /auth/invitations/accept | Use the signed-in session. Handle expired invitation, existing membership and wrong identity. Refresh memberships. |
| A10 Resolve workspaces | GET /workspaces/origins, POST /workspaces/import-origin if necessary | Use organisation_id for the intended company. Missing workspace_id may require import. Prevent repeated imports. |
| A11 Switch | POST /workspaces/{id}/switch | Use the resulting workspace token only for that context. Resolve legacy access via POST /auth/origin-access when needed. |
| A12 Property identity | GET /workspaces/{id}/properties/origins | Map legacy identifiers to canonical property IDs for unified calls. Preserve source-specific IDs where required. Keep uncertain matches separate. |
| A13 Earlier identity | /auth/identities/login and /auth/identities/verify | Attach an earlier identity only with explicit consent and proof. |
| A14 Refresh and exit | POST /auth/refresh and /auth/logout | Serialise refresh, rotate credentials atomically, clear local access on exit even if remote revocation cannot be confirmed. |

### Session rules across web and Flutter

- Keep session, workspace and origin credentials distinct. Use secure platform storage on mobile. On web prefer server-managed sessions with protected cookies and appropriate request protections. Keep bearer and refresh secrets out of browser local storage, URLs, crash reports, analytics and logs.
- On 401 allow a single coordinated refresh and one safe retry. Prevent competing tabs or concurrent requests from reusing a rotated refresh token. Failed refresh returns to sign-in without a loop.
- On 403 STEP_UP_REQUIRED use the active workspace proof flow and retry the same authorised action with its original Idempotency-Key. Other denials remain denied. Do not retry a cancelled challenge.
- On switch, block protected rendering, cancel pending reads, invalidate the old cache and ignore late responses using a context generation or equivalent. Recheck permissions before restoring navigation. Never replay a mutation in a different workspace. If switching fails, show the chooser or explicitly restore a still-valid previous context.
- Bind caches to account, workspace and resource. Clear sensitive previews, searches, downloaded temporary files and back-stack snapshots on logout. Revalidate on resume, membership change and protected deep links.

## 5. Shared controls and integration rules

**Design.** Use the architectural O once, with Primary.svg on light backgrounds and Reverse.svg on dark backgrounds. Use Fraunces for display headings and DM Sans for controls and body copy. Read [themes.json](../branding/Ownesto-v2/Digital/themes.json) and [ownesto.css](../branding/Ownesto-v2/Digital/ownesto.css). Use semantic roles for text, surface, action, focus, danger and disabled colours. Test actual rendered contrast, including overlays. Do not select gold for body copy solely because it is a brand colour.

**Component gallery.** Include shell, navigation, workspace selector, settings row, switch, radio group, segmented theme picker, email and phone fields, code input, file evidence field, confirmation sheet, button, status label, inline error, toast, skeleton and offline banner. Show relevant focus, hover, pressed, disabled, busy, error and selected states in both modes. Keep the gallery internal.

**Layout and accessibility.** Start with a single column on phones and add the second pane when content fits. Check at 320, 390, 768, 1024 and 1440 CSS pixels and equivalent Flutter widths. Use at least 44-point touch areas on iOS and 48 logical pixels on Android. Test 200% text, visible focus, logical tab order, keyboard dismissal, screen reader announcements, reduced motion and labelled status icons. Target WCAG 2.2 AA. Keep focus on the relevant error and restore it after a dialog closes.

**Notifications.** Use GET and PUT /api/v1/notifications/preferences. Preserve unedited server fields as required by the schema. Register an authorised push endpoint after sign-in and remove it before logout using the documented POST and DELETE /api/v1/notifications/push-endpoints operations. Permissions denied by the OS must remain visibly denied. A saved preference does not prove delivery. Refresh the relevant record on resume or push. Avoid exposing amounts and names on lock screens.

**Network and money.** Validate errors by code, render field-level 400/422 messages, conceal inaccessible records on 404, reload conflicting versions on 409, treat 410 as retired, honour Retry-After on 429 and show an unknown outcome on 502/503. Keep request_id for support. Carry version or If-Match and Idempotency-Key where required. Reuse a key only for the same intent and body. Preserve opaque cursors. Use integer minor units with currency, format only for display and retain UTC source timestamps.

**External dependencies.** Use documented local fixtures for development and distinct integration runs against a running gateway. The [sign-in fixture](../../scripts/operations/property_operations/sign_in_fixture.py) is a starting point for local rehearsal. Check its current usage first. Mark unavailable delivery, verification, payment and communication providers honestly. Do not substitute direct third-party SDKs for the existing services, bundle secrets, or simulate success outside a clearly labelled fixture environment.

## 6. Phase 1 acceptance and evidence

Run each applicable case on web and Flutter. Record build SHA, platform, test name, fixture or gateway environment, expected and actual outcome, evidence path and any dependency. Mark unexecuted cases explicitly.

| ID | Exercise | Required result |
|---|---|---|
| T01 | Cold start in System, change OS theme, select Dark, restart and sign out | System tracks OS. Manual selection survives restart and logout. Correct wordmark throughout. |
| T02 | Change locale display and enlarge text | No clipped controls, altered transaction amount or hidden required actions. |
| T03 | Register, then sign in separately by email and by phone | One person reaches the same entitled memberships. No password prompt or password request payload. |
| T04 | Invalid, expired, reused and throttled codes, then successful resend | Neutral guidance, one current challenge and no bypass. |
| T05 | Trigger MFA, ordered setup, explicit identity choice and sign-in again | Correct next screen for each status. No early session access. |
| T06 | Change contact, interrupt proof and exercise lost-contact review | Unconfirmed changes stay pending. Evidence remains private. Cancellation and resumption follow server state. |
| T07 | Change notifications, deny push permission, fail a save and reload | Server values reconcile, mandatory notices remain protected, delivery status stays honest. |
| T08 | Personal → company A → company B with slow responses and Back navigation | No stale names, balances, permissions, documents or actions. A revoked member sees no protected content. |
| T09 | Force simultaneous 401s, a step-up, duplicate tap and a 409 | Single refresh, no duplicate mutation, no cross-context retry and conflict explanation. |
| T10 | Sign out while offline, reopen a protected deep link and sign in as another person | No old data visible. Report unresolved remote logout when relevant. |
| T11 | Verify existing property screens after authentication migration | Previously working features still load with correct credentials. Legacy mock data cannot appear in real sessions. |
| T12 | Test keyboard, screen reader, large text, narrow layout, themes and unavailable providers | Capture screenshots and accessibility findings. Identify physical-device checks not run. |

Run web lint, type checks, unit tests, Playwright and production build using repository scripts. Run Flutter analysis, widget and integration tests and available platform builds. Add regression tests for each fixed failure. Preserve existing tests or replace obsolete password assertions with equivalent documented passwordless coverage. Record failures before and after the change.

Deliver a navigable preview, theme comparison screenshots, component gallery, screen-to-endpoint matrix, local run instructions, test summary and open issues. Separate passing gateway journeys from fixture demonstrations. Keep existing service approvals and deployment boundaries. A blocked provider or unavailable device remains an explicit limitation.

## 7. Phase 2 plan for personal and business ownership

**Begin after review of Phase 1.** Build a single Property Operations application on web and mobile. The same signed-in person may own property individually and manage several companies. Membership controls what they can see and do. A business workspace is never a second registration.

Before coding this phase, inventory the active operations in property-operations.v1.yaml, property-operations-professional-services.yaml, individual-owner-domain.yaml, individual-owner.yaml and business-operations.yaml plus the relevant shared contracts. Map each operation to a screen, background process, internal-only use, retired route or unresolved gap. Include actor, permission, method, path, source ID, status transitions, evidence and web/mobile coverage. This planning table does not certify endpoint coverage.

| Order | Personal workspace | Company workspace | Demonstrate before moving on |
|---|---|---|---|
| O01 Overview | My properties, outstanding tasks and personal totals | Portfolio, scoped inventory, assigned tasks and approval queue | New owner, established owner, company administrator and restricted employee see appropriate data. |
| O02 Property records | Add property, identify location, units, ownership and documents | Organisation ownership, project or branch allocation, staff scope and bulk actions where supported | Create draft, resume, submit, correct a rejection and inspect evidence status. |
| O03 Listings | Prepare media, price, terms, availability and enquiries | Assign staff, submit for approval and publish by permission | Enforce eligibility, track listing lifecycle and block publication when evidence is incomplete. |
| O04 Occupancy | Inspections, tenants, agreements, renewals and move-out | Unit-level occupancy and delegated lease operations | Complete a supported lease lifecycle, including a conflict and cancellation. |
| O05 Delegation | Appoint a manager and control delegated access | Teams, invitations, roles, approval limits, manager mandates and representative handover | Revoke access and verify the previous role cannot act. Use existing company authority and Verification Service. |
| O06 Maintenance | Request repair, compare quotes, assign work and inspect completion | Route work orders, vendors, materials, rentals and spending approvals | Complete evidence review, rejection and rework without automatically charging anyone. |
| O07 Projects | Engage professionals, review deliverables, milestones and handover | Procurement, project authority, company approvals, defects and aftercare | Use personal and business professional-service routes from the same owner sign-in. Test suspended and wrong-company access. |
| O08 Finance | Rent, receipts, outstanding balances, refunds and statements | Company collections, invoices, authorisation limits, settlements and reconciliation | Keep ledgers separate. Test deposit, instalment, partial payment, verified external recording and ambiguous payment outcomes. |
| O09 Reports and settings | Personal activity, records, exports and owner preferences | Company profile, audit history, scoped reports, permissions and company policies | Verify export scope and links after switching, revocation and logout. |

### Required cross-service scenarios for Phase 2

- **First property.** Sign in, select Personal, create a draft, upload through the existing Media Document Service, wait for the scan, submit evidence and display the Verification Service decision. Explain exactly what was checked. Publish only when the backend permits it.
- **Company entry.** Create a company or accept an invitation, finish required setup, switch workspace, assign permitted work and review the audit trail. Test pending verification, an expired invitation and a removed employee.
- **Shared physical asset.** Preserve original records. Follow canonical mappings only when provided. Keep ambiguous matches separate and never infer ownership from a matching address.
- **Construction to handover.** Choose a professional or artisan, review a quote, authorise work, inspect evidence and accept a milestone. Separately preview and authorise each charge through Payment Service using the configured CosmicForge Pay integration when available. Show fees, payer workspace, payee, amount, reference and settlement status. Verify restricted staff cannot pay. Confirm invoice matching and work acceptance alone never move funds.
- **Payment uncertainty.** Interrupt checkout, reconcile the original reference, then show pending, confirmed, failed or refunded state from the service. Never issue a second charge solely because a response was delayed.
- **Management delegation.** Grant a property manager limited scope, review a maintenance request, revoke the mandate and verify the next access fails. Keep the manager’s own app and credentials separate.

For every module include empty, populated, loading, offline, failed, forbidden, stale and provider-unavailable states. Show the workspace name on sensitive confirmations. Record unsupported flows as gaps rather than inventing actions. Future marketplace, professional, artisan, manager and admin clients remain separate assignments.
