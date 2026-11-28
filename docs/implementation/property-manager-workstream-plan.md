# Property Manager — Workstream Execution Plan (PM-01 → PM-14)

Spec: `CosmicForge_Property_Manager_Full_Backend_Implementation_Spec_v1.0` · Branch: `staging` only
Start SHA: `b79a7d8` (local `staging` == `origin/staging`, clean tree, verified 2026-11-27)

## 0. Baseline facts that shape the plan

| Fact (verified in repo) | Consequence |
|---|---|
| PM = 2 usecase files (`mandates.go` 445 lines, `owner.go` 350 lines), 3 migrations, 2 integration tests | Almost everything is greenfield; PM-01 must first create a real package layout |
| PM boots via `domainkit.Main`; `domainkit` is also used by Admin, Artisan, Marketplace and Professional Services | **Never change domainkit semantics.** PM-specific auth (passwordless email codes, step-up, devices, account type) lives in PM packages; only extract purely additive helpers into `shared/go` |
| `domainkit` accounts provide register/login/refresh/logout/me only | Passwordless email-code sign-in, step-up, verification and sessions/devices are PM-local work, reusing `shared/go/{sessions,security,idempotency}` |
| Owner service already has full package layout (`internal/{app,http,authz,...}`) and 23 migrations including `00004_manager_delegation` | Use Owner as the layout template; Owner-side manager routes extend existing delegation code |
| Contract generator scans `services/property-manager-service/internal/usecases/*.go` | **Resolved in PM-01:** PM now has a Go route registry (`internal/api`) and its own generator (`cmd/apidocgen`, as Owner does); PM was removed from `generate_domain_services.py` |
| Gateway maps `/api/v1/property-manager/` in `gateway/api-gateway/internal/routing/routes.go` | Public directory routes need explicit anonymous allowlist; Owner/Business discovery stays under their own prefixes |
| E2E harness in `tests/e2e/` already boots real binaries (Owner, platform, cross-flows) | New PM suites go in `tests/e2e/pm_*_test.go`, reusing the existing harness |

## 1. Working rules (every workstream)

1. Start from `git pull --ff-only origin staging`; stop if it is not a fast-forward.
2. Audit → implement → test → update `property-manager-requirements-matrix.{md,json}` → commit → push → watch CI for that SHA.
3. Migrations only additive, PM from `00004`; other services from their current head. Each migration test covers empty→head and populated previous-head→head.
4. Every cross-service call: signed client in caller + real receiver, tests, contracts and Postman in owner. No client to an unimplemented endpoint.
5. Regression gate before every push: `go test ./...` across the workspace + existing e2e (`TestCrossServiceCertificationFlows`, `TestOwnerConsumedFamiliesLiveAcrossRealProducers`, `TestCrossServiceTenantIsolationAndConcurrentInventory`, `TestAdminFinancialPolicyAuthoringAcrossServices`).
6. Commits are small and scoped (`feat(pm): …`, `feat(owner): …`), several per workstream. Never push red; never weaken tests.
7. Each workstream ends with a short entry in `property-manager-progress.md`: status, SHA, tests, open items.

## 2. Dependency order

```
PM-01 ─► PM-02 ─► PM-03 ─► PM-04 ─► PM-05 ─┬─► PM-06 ─► PM-07
                                            ├─► PM-08
                                            ├─► PM-09
                                            └─► PM-10 ─► PM-11 ─► PM-12
PM-13 runs continuously (contracts/events per workstream), closed formally at the end
PM-14 last
```

PM-05 (source authorization + delegated-command registry) is the critical gate: no operational workstream exposes endpoints before it.

## 3. Workstreams

### PM-01 — Baseline, account security, verification (J01–J02 partial)
- **Restructure** PM into `internal/{app,http,authz,identity,firms,catalogue,appointments,delegation,operations,finance,trust,integrations,workers,repositories}`, keeping `usecases/mandates.go` and `owner.go` behaviour byte-compatible. Update generator glob; prove OpenAPI/Postman parity unchanged.
- **Registration and roles (in `property_manager_db` only — every domain keeps its own users and roles):**
  - **Passwordless: email + one-time code only** (product decision 2026-11-28; see §6). No passwords, no phone/SMS, no social login.
  - Keep `domain_accounts` IDs, emails, roles and live sessions unchanged; existing accounts are backfilled as `INDEPENDENT_MANAGER`, keep their roles, and from now on sign in with an email code to the same account. 00004 makes `password_hash` nullable and clears/ignores it (additive `ALTER`, applied migrations untouched).
  - `POST /auth/register` takes `email`, `display_name`, `account_type`: `INDEPENDENT_MANAGER` or `COMPANY_REPRESENTATIVE`. `STAFF` accounts can only be created by accepting a firm invitation (PM-02); nobody can self-register into a firm role.
  - Role model: base role `PROPERTY_MANAGER` for all; firm roles (FIRM_ADMIN, OPERATIONS_LEAD, FIELD_INSPECTOR, VIEWING_COORDINATOR, SHORTLET_STAFF, FINANCE_VIEWER, DISPATCHER, BACKUP_MANAGER) live in firm membership tables, not in the token's flat role list, so removing a member revokes them immediately.
  - Onboarding state (REGISTERED → CONTACT_VERIFIED → PROFILE_DRAFT → VERIFICATION_PENDING → VERIFIED) is separate from technical status, which gains `RESTRICTED`, `CLOSURE_PENDING` and `CLOSED`.
  - Users of other domains (Owner, Business, Marketplace…) never get PM accounts; they reach managers only through their own service's discovery and appointment routes, which call PM over signed internal APIs.
  - Done without changing `domainkit` (Admin, Artisan, Marketplace and Professional keep their current password auth): PM mounts its own auth routes instead of domainkit's register/login, reusing the shared session, refresh-token and idempotency packages.
  - The shared e2e helper `crossEnv.domainUser` (`tests/e2e/cross_flows_test.go`) gains a PM branch that registers and signs in through the email code, reading it from the existing SMTP capture fixture via the real Notification service. Other domains' path is unchanged.
- **Migration 00004_account_security:** account_profiles (account_type, onboarding state), password_hash nullable, email_otp_challenges (hashed code, purpose, attempts, expiry, consumed_at, ip/user-agent hash), auth_devices, security_events, closure_cases.
- **APIs:** register, otp request/verify, step-up challenge/verify, refresh, logout, logout-all, PATCH /me, email change (code to new address), sessions/devices list/revoke. Refresh reuse detection = revoke the whole session.
- **Verification Service:** add PM case types (MANAGER_IDENTITY, MANAGER_KYB, MANAGER_LICENCE, MANAGER_INSURANCE) + caller/subject binding; PM `/verification-cases` with typed refs, expiry worker hook.
- **Notification:** PM caller/recipient/template scope for sign-in and step-up codes (email only); unavailable channel → challenge `PENDING_CHANNEL`, no tokens issued.
- **Exit:** integration tests for code expiry, wrong code, attempt lockout, replay, resend cooldown, enumeration-safe responses, step-up, token reuse, session revoke; e2e sign-in through real Notification + SMTP capture; real Verification create→submit→process→VERIFIED/REJECTED/EXPIRED.

### PM-02 — Firms, staff, scoped authority, capacity (J02, J20 staff part)
- **Migration 00005_firms:** manager_firms, representatives, branches, teams, staff_memberships, roles, capabilities, staff_scope_grants, shifts, staff_assignment_history, capacity_rules, capacity_reservations.
- Invitation → accept, member PATCH/revoke, no self-escalation (actor cannot grant a capability they do not hold; privileged role requires firm admin + recent MFA).
- Effective-scope function: `mandate ∩ firm role ∩ staff grant ∩ verification ∩ term`, used by every later authz check. Internal `GET /internal/v1/manager-staff-authorizations/{id}` for sources.
- Capacity: published per service/geography; reservation table with expiry and a `SELECT … FOR UPDATE` race test on the last slot.
- **Exit:** staff replacement keeps the firm's assignments; revoke immediately denies; concurrent last-capacity test.

### PM-03 — Profile, catalogue, pricing, discovery (J01, J03–J05 pricing)
- **Migration 00006_catalogue_pricing:** manager_profiles + profile_versions, service_areas, specialisations, packages + package_versions, price_books, price_rule_versions, quantity_tiers, bundle_rules, addons, publication_history.
- **Pricing engine** (pure Go package, table-driven tests): FIXED_PER_UNIT, VOLUME ALL_UNITS / MARGINAL, BUNDLE (+ overflow or reject), WHOLE_PROPERTY, PERCENTAGE (basis points, min/cap, formula only), ONE_OFF. Integer minor units, explicit rounding, per-currency split, bracket validation, non-monotonic warning (default policy: **require confirmation**). Spec examples become fixtures (12 units → NGN 248,000 MARGINAL / 210,000 ALL_UNITS).
- Profile FSM DRAFT→REVIEW→PUBLISHED→PAUSED/RESTRICTED; publish requires current verification + valid catalogue.
- Public `GET /directory…` (anonymous, rate-limited, safe projection) with gateway allowlist; events `property_manager.profile.*`, `catalogue.published`.
- Marketplace consumer: manager profile projection + search (no pricing authority).
- **Exit:** pricing tests, concurrent publish, expired-verification removes from directory, gateway negative tests.

### PM-04 — Quotes, appointments, agreements, amendments, source binding (J03–J06)
- **Migration 00007_appointments:** fee_quotes, quote_lines, scope_items, appointment_requests + history, management_agreements, agreement_versions, agreement_acceptances, amendments, conflict_declarations, source_assignment_bindings.
- PM internal: manager-directory, manager-profiles, manager-quotes, manager-appointments, manager-agreements accept.
- **Owner service** (new migration): `/managers/search`, `/managers/{id}`, `/manager-quotes`, `/manager-appointments`, agreement accept/amend/terminate; scope-validation readback; assignment created only after both acceptances, carries `agreement_id` + quote digest. Legacy manual-ID path kept and flagged `LEGACY_TERMS_UNCONFIRMED`.
- **Business service:** the same family under org RBAC + approvals; multi-property scope; `manager.assignment.updated.v1` carries agreement binding (additive field or v2).
- Saga: PM appointment ACCEPTED → PENDING_SIGNATURE → PENDING_AUTHORITY → ACTIVE only after source readback; outbox + reconciliation worker; capacity reserved at request time, released on expiry/decline.
- **Exit e2e:** `TestPMJ03OwnerSingleUnitAppointment`, `TestPMJ04BusinessPortfolioAppointment`, `TestPMJ05PriceChangeExpiryCapacityRace`, `TestPMJ06AmendmentQuote`.

### PM-05 — Dual-source authorization + delegated-command registry (J20 core)
- **Migration 00008_delegation:** mandate_scope_items, mandate_permission_projections, delegated_commands, command_attempts, source_resource_projections, source_approval_refs.
- Typed action registry (Section 22 list) as Go enum + JSON schema per action: capability, required fields, allowed states, MFA/approval, amount rule. Unsupported → `ACTION_NOT_SUPPORTED_BY_SOURCE`.
- Command protocol: signed envelope (actor, firm membership version, assignment/permission version, digest, idempotency key) → source re-authorises at commit → returns ref/version; timeout → readback by command ID. States RECEIVED→…→COMMITTED/DENIED/CONFLICT/UNKNOWN_PENDING_READBACK.
- Owner + Business: generic signed receiver `POST /internal/v1/{owner|business}/delegated-commands` that dispatches to existing domain handlers, plus live authorization endpoint generalized for Owner (Business already has it).
- Approval requests (source-owned, digest-bound) shared by all later workstreams.
- **Exit:** revoke-while-in-flight e2e on both sources; forged event cannot widen scope; cross-owner isolation.

### PM-06 — Portfolio, dashboard, tasks, inspections, offline (J09, J21 part)
- **Migration 00009_fieldwork:** tasks + history, task_assignments, inspection_templates, checklist_versions, inspections, checklist_responses, evidence_refs, attendance, utility_observations, offline_operation_receipts, reconciliation_tasks.
- Portfolio/dashboard/calendar/workload read models with freshness; quick actions return capabilities + reason codes.
- Media: PM purpose-scoped evidence grants. Offline sync: client op ID + expected version; revoked/stale → reconciliation task.
- **Exit:** `TestPMJ09InspectionEvidenceOffline`, stale projection blocks mutation.

### PM-07 — Listing, viewing, tenant lifecycle (J07–J08)
- Registry actions LISTING_*, VIEWING_*, APPLICATION_*, AGREEMENT_*, TENANCY_* wired to real Owner handlers (extend existing `managed/listings` routes) and Business equivalents.
- Viewing code: hashed, single-use, time-bound (source-owned). Rent/deposit status from Payment readback only.
- **Exit:** J07 and J08 on **both** sources + Marketplace projection reflects source change.

### PM-08 — Maintenance/Artisan, commercial, land, sales, professionals (J10–J12)
- Extend existing maintenance delegation; Artisan provider search/quotes/compare; change orders, rework, warranty refs. Deterministic provider matching (no AI claim); model adapter interface only.
- Professional search + scoped appointment + data-room grant/revoke via Media.
- Commercial/land/sale actions to source handlers; no PM duplicate tables.
- **Exit:** J10, J11, J12 real-process.

### PM-09 — Short-let and hotel (J13–J14)
- SHORTLET_* to Owner short-let flows; HOTEL_* / NIGHT_AUDIT_ACTION / FOLIO_RECOMMEND to Business PMS commands. PM only rosters, turnover evidence, recommendations.
- **Exit:** J13 (Owner), J14 (Business); existing booking tests unchanged.

### PM-10 — Approvals, reports, performance, trust (J16)
- **Migration 00010_reports_trust:** report_jobs, report_snapshots (Media-backed), performance_observations, verified_rating_refs, complaint_refs, dispute_refs, corrective_actions, owner_comments.
- Metric definitions per §14 with denominator/freshness. Admin: PM complaint/moderation/restriction/appeal cases and effect readback.
- **Exit:** J16 including restrict → reinstate profile via Admin decision.

### PM-11 — Fees, invoices, Payment/Admin policy (J15)
- **Migration 00011_finance:** fee_obligations, fee_calculation_lines, billing_periods, payment_refs, payout_refs, invoice_refs, fee_adjustments, financial_readback_jobs, fee_dispute_refs.
- Payment: new `PROPERTY_MANAGEMENT_FEE` policy family (Admin maker-checker authoring, Payment enforcement), manager financial identity/beneficiary, fee collection/allocation, refund, readback. Percentage fees only on verified settled base.
- Billing worker: one obligation per agreement+period+charge, stable idempotency, `PENDING_READBACK` on unknown.
- **Exit:** J15 end to end with loopback provider; duplicate/currency/outage negatives.

### PM-12 — Communications, access, insurance, privacy, handover (J17–J19, J21–J22)
- **Migration 00012_comms_access_privacy:** communication_context_refs, notification_refs, preferences, consent_refs, key_custody, access_refs, incident_refs, insurance_refs, handover_cases + items, retention_jobs, legal_hold_refs, privacy requests.
- CF Meet client (pinned Messaging contract as Business uses), fail-closed `PENDING_AUTHORITY`; contract test only (separate repo).
- Termination → handover; account closure checks; legal hold.
- **Exit:** J17 (contract-level), J18, J19, J21, J22 (duplicate/poison/outage/restart).

### PM-13 — Contracts, events, workers, migrations closure
- Ongoing per workstream; final: generator coverage, OpenAPI/internal contracts for PM and every touched service, event schemas under `contracts/events/property-managers/`, NATS stream subjects/ACLs (no overlap with Owner/Business), Postman `04 Property Manager` folders 00–21 + `_Internal/_Webhooks/_Admin`, worker leases under multi-replica test, database catalogue doc.

### PM-14 — Certification
- Full workspace tests, all J01–J22 + prior regressions, gitleaks/govulncheck/Trivy, images, all five workflows green on final SHA; deliverable docs in Annex B; truthful verdict.

## 4. Spec coverage map (every section has a home)

The first commit of PM-01 also copies the spec to `docs/specifications/` and expands this map into `property-manager-requirements-matrix.{md,json}`, with **one row per spec bullet**. That matrix, not this summary, is the completeness checklist.

| Spec section | Workstream(s) | Items called out so they are not lost |
|---|---|---|
| §1 Baseline / anchors | PM-01 | Preserve 00001–00003, mandates.go/owner.go behaviour, generator parity |
| §2 Ownership | all | No cross-DB access; UUIDv7; source owns authority |
| §3 Layout / rules | PM-01, PM-13 | Package restructure; generator glob; staging only |
| §4 Identity, registration, verification | PM-01, PM-02, PM-03 | Registration options (§6 below); closure lifecycle; badge provenance |
| §5–6 Pricing, quotes | PM-03, PM-04 | All 6 price models; ALL_UNITS/MARGINAL; currency split; amendment/proration; `LEGACY_TERMS_UNCONFIRMED` |
| §7 Discovery, appointments, agreements | PM-03, PM-04 | Shortlist/compare; legacy proposal/assignment APIs kept; e-signature adapter interface |
| §8 Mandates, authorization | PM-05 | Assignment types PRIMARY/BACKUP/TEMPORARY/INSPECTION_ONLY/VIEWING_ONLY/EMERGENCY; source-side spend reserve/commit/release with per-action + cumulative caps; time-limited emergency rules |
| §9 Firm, workload, dashboard | PM-02, PM-06 | Shift conflicts; optional maps adapter + manual scheduling |
| §10 Listing / viewing / tenant | PM-07 | Viewing code; Marketplace projection from source only |
| §11 Inspections / maintenance | PM-06, PM-08 | Keys handled in PM-12; deterministic matching + model adapter interface |
| §12 Commercial, land, sale, professional | PM-08 | Data-room grants; no PM duplicate tables |
| §13 Short-let, hotel | PM-09 | Owner KPIs with source definitions; no OTA calls |
| §14 Reports, approvals, performance | PM-05 (approvals), PM-10 | Metric denominators; verified ratings only |
| §15 Fees / Payment | PM-11 | New Payment policy family + Admin maker-checker |
| §16 Comms, privacy, offline, insurance, access | PM-06 (offline), PM-12 | Preferences/locale/accessible error codes; legal hold; key custody |
| §17 Owner / Business / Marketplace / Gateway | PM-03, PM-04, PM-05, PM-07 | Marketplace assigned-manager summary + relationship reviews (PM-10); gateway negative tests |
| §18 Artisan, Professional, Verification, Payment, Media, Notification, Admin, CF Meet | PM-01, 06, 08, 10, 11, 12 | CF Meet contract-only |
| §19 Database | every workstream | Runtime role grants (no schema ownership); immutable-evidence protection; catalogue doc in PM-13 |
| §20–22 APIs | every workstream, PM-13 | Full route list tracked per row in matrix |
| §23 Events / workers | every workstream, PM-13 | Multi-replica lease tests |
| §24 State machines, permission matrix | PM-02, 04, 05, 11 | Standard reason codes |
| §25 J01–J22 | listed per workstream | Both Owner and Business where applicable |
| §26 Security, resilience, observability | every workstream, PM-14 | Metrics (outbox lag, freshness, denials, quote expiry, capacity); **load tests**: directory search, 100+ unit quote, dashboard, last-capacity race |
| §27 Workstreams | this plan | — |
| Annex A matrix | PM-01 (created), all (updated) | — |
| Annex B gates and 8 deliverable docs | PM-13, PM-14 | Including `property-manager-staging-readiness.md` |
| Annex C activation boundary | PM-14 | Listed as deferred, not as missing code |

## 5. Risks and how they are handled

| Risk | Mitigation |
|---|---|
| Scope (~150 routes, ~100 tables, 10+ services) | Strict order; PM-05 gate; matrix updated per push so partial state is always visible |
| Breaking domainkit consumers | No domainkit semantic change; additive helpers only; Admin/Artisan/Marketplace/Professional tests in every regression |
| Breaking Owner/Business certification | Their full suites + existing e2e run before every push |
| CI time budget (90 min module tests) | PM e2e split into its own job/package if budget is exceeded |
| Percentage fee ownership across Business folio / Payment | Designed in PM-11 before code: base comes only from Payment settled allocations |
| CF Meet in separate repo | Contract + pending mode only; documented as external |

## 6. Registration options (PM-01 / PM-02)

Aligned with the Individual Owner service's existing auth routes so the apps behave the same across domains.

**Who can register**

| Account type | How it is created | What it gets |
|---|---|---|
| Independent manager | Self-registration | Own profile, catalogue and clients after verification |
| Company representative | Self-registration, then creates a firm and submits KYB | Firm admin of **their own** firm only after KYB + authorised-signatory verification |
| Staff member | Only by accepting a firm invitation (new or existing PM account) | Exactly the role/scope the firm granted; never self-assigned |
| Owner / Business / Marketplace users | Not PM accounts | Reach managers from their own app (search, quote, appoint) |

**How they sign in: passwordless, email + one-time code only** (decision 2026-11-28)

| Step | Behaviour |
|---|---|
| Register | `POST /auth/register` {email, display_name, account_type} → 202 with `challenge_id`; code emailed |
| Sign in | `POST /auth/otp/request` {email} → 202 with `challenge_id` (same response whether or not the account exists) |
| Verify | `POST /auth/otp/verify` {challenge_id, code} → access + refresh tokens; first verify also marks the email verified |
| Step-up | Sensitive actions (firm admin changes, price publishing, agreements, finance) need a fresh email code (`/auth/step-up/*`), valid ~10 min; this is the spec's "recent MFA" |
| Code rules | 6 digits, stored hashed, single use, 10-minute expiry, 5 attempts then challenge locked, 60 s resend cooldown, rate limited per email and IP |
| Email change | Code sent to the new address; old address notified |
| Sessions | Refresh rotation with reuse detection, logout, logout-all, device list/revoke |
| Not offered | Passwords, phone/SMS codes, authenticator apps, Google/Apple/social login. No password recovery is needed |
| Mail outage | Challenge stays `PENDING_CHANNEL`; nobody is signed in without a delivered code |

Note: account security now depends entirely on control of the email inbox. Mitigations: short code lifetime, attempt limits, step-up for sensitive actions, new-device sign-in alerts, and session revocation on email change.

## 7. Definition of done
Spec Annex B gates + every matrix row closed with code, test and level. Otherwise final verdict is `PROPERTY_MANAGER_BACKEND_PARTIAL — INTERNAL_BLOCKERS_REMAIN` with exact rows.
