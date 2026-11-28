# Property Manager — requirements matrix

Generated from `docs/implementation/property-manager-requirements-matrix.json` by `scripts/contracts/render_pm_requirements_matrix.py`. Do not edit by hand.

Specification: `docs/specifications/CosmicForge_Property_Manager_Full_Backend_Implementation_Spec_v1.0.md` · Baseline `b79a7d8`

## Status summary

| Status | Meaning | Rows |
|---|---|---|
| OPEN | not implemented | 122 |
| IN_PROGRESS | work started | 7 |
| BASELINE_PRESENT | existed before this programme; re-verify | 6 |
| DONE | implemented and tested at stated level | 19 |
| EXTERNAL_PENDING | internal code done; provider activation deferred | 0 |
| **Total** | | **154** |

## Requirements

| id | section | workstream | owning_service | behavior | code | table | api | event | worker | security | named_test | test_level | status | dependency |
|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|
| S01-01 | §1 | PM-01 | property-manager-service | Preserve migrations 00001–00003 unchanged; new migrations from 00004 |  |  |  |  |  |  | migration up/down from empty and from 00003 |  | BASELINE_PRESENT |  |
| S01-02 | §1 | PM-01 | property-manager-service | Preserve Business mandate projection, accept/decline, live authorization, maintenance request (mandates.go) | internal/delegation/business.go |  |  |  |  |  | TestMandateAcceptanceLiveAuthorizationDelegatedActionAndRevocation | integration (real PostgreSQL) | BASELINE_PRESENT |  |
| S01-03 | §1 | PM-01 | property-manager-service | Preserve Owner assignment consumer, accept/decline, activity (owner.go) | internal/delegation/owner.go |  |  |  |  |  | tests/integration/owner_mandates_test.go | integration (real PostgreSQL) | BASELINE_PRESENT |  |
| S01-04 | §1 | PM-01 | property-manager-service | Do not change shared domainkit semantics used by Admin/Artisan/Marketplace/Professional | shared/go/domainkit Accounts.ExternalRoutes (additive; zero value keeps shared routes) |  |  |  |  | other domainkit services unchanged | shared/go/domainkit tests; artisan, professional-services, admin, marketplace integration suites | unit + integration | DONE |  |
| S01-05 | §1,§3,§26 | PM-01/PM-13 | scripts | Contract generator covers PM routes after package restructure; OpenAPI/Postman parity | internal/api (registry), internal/apidoc, cmd/apidocgen |  |  |  |  |  | TestGeneratedFilesAreCurrent, TestRoutesAreUniqueAndServed, TestEmittedEventsAreCatalogued | unit + contract | DONE |  |
| S02-01 | §2 | all | all | No cross-service DB access; each service only its own DB |  |  |  |  |  |  | check-architecture.sh |  | OPEN |  |
| S02-02 | §2 | all | property-manager-service | Every property reference carries source domain/service, property ID, owner/org; UUIDv7 for new records |  |  |  |  |  |  |  |  | OPEN |  |
| S03-01 | §3 | PM-01 | property-manager-service | Bounded-context package layout; API/worker/migrator binaries retained | internal/{app,api,identity,delegation,apidoc} |  |  |  |  |  |  |  | IN_PROGRESS | further modules added per workstream |
| S03-02 | §3 | PM-03 | api-gateway | Discovery routes explicitly classified at Gateway; foreign tokens not accepted on PM account routes |  |  |  |  |  |  | gateway negative tests |  | OPEN |  |
| S04-01 | §4,A1 | PM-01 | property-manager-service | Account types INDEPENDENT_MANAGER, COMPANY_REPRESENTATIVE, STAFF (staff only via invitation) | internal/identity/auth.go register (STAFF only with invitation_token); internal/firms/staff.go | account_profiles | POST /auth/register |  |  |  | TestPasswordlessRegistrationAndEnumerationSafety, TestFirmKYBStaffInvitationAndNoSelfEscalation | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | DONE |  |
| S04-02 | §4,A1 | PM-01 | property-manager-service | Passwordless registration: email + display name + account type → emailed one-time code | internal/identity/auth.go register, verifyCode | domain_accounts, account_profiles, email_otp_challenges | POST /auth/register, POST /auth/otp/verify | property_manager.account.registered.v1 |  |  | TestPasswordlessRegistrationAndEnumerationSafety | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-03 | §4,A1 | PM-01 | property-manager-service | Passwordless sign-in: email one-time code request/verify; enumeration-safe responses | internal/identity/auth.go requestCode, verifyCode | email_otp_challenges | POST /auth/otp/request, POST /auth/otp/verify |  |  | identical responses for registered/unknown/new addresses; background delivery | TestPasswordlessRegistrationAndEnumerationSafety | integration (real PostgreSQL, capture mailer at notification boundary); e2e sign-in via real notification-service in TestOwnerConsumedFamiliesLiveAcrossRealProducers | DONE |  |
| S04-04 | §4,A1 | PM-01 | property-manager-service | Code security: hashed, single-use, 10-min expiry, attempt lockout, resend cooldown, rate limit per email/IP | internal/identity/challenges.go | email_otp_challenges, auth_rate_events |  |  |  | HMAC-stored 6-digit codes; 10 min; 5 attempts; 60 s cooldown; per-account and per-IP limits | TestCodeLockoutExpiryCooldownAndSupersession, TestIPRateLimitAndSuspendedAccounts | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-05 | §4,A1 | PM-01 | property-manager-service | Step-up (recent MFA) by fresh email code for sensitive actions | internal/identity stepUpChallenge/stepUpVerify, RequireStepUp | auth_sessions.step_up_at | POST /auth/step-up/challenge, /auth/step-up/verify |  |  |  | TestStepUpAndEmailChange | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-06 | §4 | PM-01 | property-manager-service | Rotating refresh tokens with reuse detection revoking the session | internal/identity/sessions.go sessionStore | auth_sessions, auth_refresh_tokens | POST /auth/refresh |  |  |  | TestSessionsDevicesRefreshReuseAndImmediateRevocation | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-07 | §4 | PM-01 | property-manager-service | Session and device listing and revocation; logout-all | internal/identity/sessions.go Authenticate, list/revoke | auth_sessions, auth_devices | GET/DELETE /sessions, GET/DELETE /devices, POST /auth/logout, /auth/logout-all |  |  | own access token re-verified against live session and device on every actor request | TestSessionsDevicesRefreshReuseAndImmediateRevocation | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-08 | §4 | PM-01 | property-manager-service | Security events recorded (sign-in, new device, revocation, step-up, email change) | internal/identity securityEvent | security_events (append-only trigger) | GET /security-events |  |  |  | TestSessionsDevicesRefreshReuseAndImmediateRevocation | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-09 | §4 | PM-01 | property-manager-service | Email change with code to new address and notice to old; sessions revoked | internal/identity emailChangeRequest/Confirm |  | POST /auth/email-change/request, /auth/email-change/confirm |  |  |  | TestStepUpAndEmailChange | integration (real PostgreSQL, capture mailer at notification boundary) | DONE |  |
| S04-10 | §4 | PM-01 | property-manager-service | Onboarding state separate from technical status; status gains RESTRICTED, CLOSURE_PENDING, CLOSED | migration 00004 | domain_accounts.status, account_profiles.onboarding_state |  |  |  |  | TestPopulatedMigrationFrom00003 | migration (real PostgreSQL) | DONE | closure lifecycle: S04-16 (PM-12) |
| S04-11 | §4 | PM-01 | notification-service | Email channel unavailable → PENDING_CHANNEL, no fake delivery, no tokens | internal/identity/mail.go, challenges.go deliver/Sweep | email_otp_challenges.delivery_state |  |  |  | PENDING_CHANNEL; no tokens without a delivered code; 503 when unconfigured | TestMailOutagePendingChannelAndRedelivery; TestOwnerConsumedFamiliesLiveAcrossRealProducers (real notification-service) | integration (real PostgreSQL, capture mailer at notification boundary) + e2e | DONE |  |
| S04-12 | §4 | PM-01 | verification-service | PM case types: manager identity, KYB, licence, insurance; caller/subject binding | verification-service INSURANCE_COVER + PM PROFESSIONAL_CREDENTIAL; PM firm KYB via BUSINESS (firm subject) |  |  |  |  |  | TestPropertyManagerLicenceAndInsuranceCover (verification-service), TestCallerAllowList | integration (real PostgreSQL) | IN_PROGRESS | PM operating-capacity verification policy: decided with publication in PM-03 |
| S04-13 | §4 | PM-01 | property-manager-service | Typed verification refs with status/version/expiry; expiry worker restricts affected capabilities | internal/verification | verification_refs (00005) | GET/POST /verification-cases, GET /verification-cases/{id}, POST /{id}/evidence, POST /{id}/submit | property_manager.verification.changed.v1 | verification read-back sweep |  | TestVerificationCasesReferenceOnlyAndOnboarding | integration (real PostgreSQL; verification-service HTTP double) | IN_PROGRESS | capability restriction on expiry applies to publication/acceptance: PM-03/PM-04; real-process verification in J01 |
| S04-14 | §4 | PM-03 | property-manager-service | Profile fields (name, media logo, bio, experience, certifications, languages, areas, specialisations, capacity, availability, emergency hours, insurance, contact masking); badge provenance |  |  |  |  |  |  |  |  | OPEN |  |
| S04-15 | §4 | PM-03 | property-manager-service | Profile lifecycle DRAFT→REVIEW→PUBLISHED→PAUSED/RESTRICTED; publish requires verification + valid catalogue |  |  |  |  |  |  |  |  | OPEN |  |
| S04-16 | §4 | PM-12 | property-manager-service | Account closure CLOSURE_PENDING→CLOSED with mandates/fees/handover/retention checks |  |  |  |  |  |  |  |  | OPEN |  |
| S04-17 | §4 | PM-02 | property-manager-service | Company: legal entity, representatives, branches, KYB, authorised signatory, financial identity | internal/firms (firms, branches, signatory memberships, KYB via internal/verification BUSINESS) | manager_firms, firm_branches, staff_memberships.is_signatory, verification_refs.firm_id | GET/POST /firms, GET/PATCH /firms/{firm_id}, /branches, POST /verification-cases (BUSINESS, firm_id) | property_manager.firm.updated.v1 |  |  | TestFirmKYBStaffInvitationAndNoSelfEscalation | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | DONE | firm financial identity: PM-11 (Payment) |
| S04-18 | §4 | PM-02 | property-manager-service | Staff invitation cannot self-escalate | internal/firms/staff.go invite/accept/patchMember |  |  |  |  | actor may only grant capabilities they hold; own role unchangeable; recent step-up; last admin protected | TestFirmKYBStaffInvitationAndNoSelfEscalation | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | DONE |  |
| S05-01 | §5 | PM-03 | property-manager-service | Price model FIXED_PER_UNIT |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-02 | §5 | PM-03 | property-manager-service | Price model VOLUME ALL_UNITS |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-03 | §5 | PM-03 | property-manager-service | Price model VOLUME MARGINAL |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-04 | §5 | PM-03 | property-manager-service | Price model PORTFOLIO_BUNDLE (+overflow or reject) |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-05 | §5 | PM-03 | property-manager-service | Price model WHOLE_PROPERTY |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-06 | §5 | PM-03 | property-manager-service | Price model PERCENTAGE (basis points, min/cap, verified base) |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-07 | §5 | PM-03 | property-manager-service | Price model ONE_OFF |  |  |  |  |  |  | pricing engine table tests |  | OPEN |  |
| S05-08 | §5 | PM-03 | property-manager-service | Zones/property category variants; packages for long-let, short-let, commercial, land, inspection |  |  |  |  |  |  |  |  | OPEN |  |
| S05-09 | §5 | PM-03 | property-manager-service | Distinct canonical unit IDs counted once; no double billing for overlapping coverage |  |  |  |  |  |  |  |  | OPEN |  |
| S05-10 | §5 | PM-03 | property-manager-service | Mixed currencies never summed; per-currency totals |  |  |  |  |  |  |  |  | OPEN |  |
| S05-11 | §5 | PM-03 | property-manager-service | Immutable catalogue/price-rule versions, effective dates, integer minor units, exact rounding |  |  |  |  |  |  |  |  | OPEN |  |
| S05-12 | §5 | PM-03 | property-manager-service | Validation: no overlapping brackets, uncovered quantities, conflicting active versions, negative totals |  |  |  |  |  |  |  |  | OPEN |  |
| S05-13 | §5 | PM-03 | property-manager-service | Boundary preview; non-monotonic total warning requires explicit confirmation |  |  |  |  |  |  |  |  | OPEN |  |
| S05-14 | §5 | PM-03 | property-manager-service | Add-ons/commissions itemized; no preselected hidden fee |  |  |  |  |  |  |  |  | OPEN |  |
| S06-01 | §6 | PM-03 | property-manager-service | Spec example: 12 units MARGINAL = NGN 248,000; ALL_UNITS = NGN 210,000 |  |  |  |  |  |  | pricing fixtures |  | OPEN |  |
| S06-02 | §6 | PM-04 | property-manager-service | Locked quote: scope digest, unit count, tier breakdown, totals, currency, interval, formula, parties, version, expiry |  |  |  |  |  |  |  |  | OPEN |  |
| S06-03 | §6 | PM-04 | property-manager-service | Quote idempotency binds payload digest; same key different scope fails |  |  |  |  |  |  |  |  | OPEN |  |
| S06-04 | §6 | PM-04 | property-manager-service | Quote FSM DRAFT→LOCKED→ACCEPTED/EXPIRED/CANCELLED; accepted quote becomes agreement snapshot |  |  |  |  |  |  |  |  | OPEN |  |
| S06-05 | §6 | PM-04 | property-manager-service | Price edits never affect signed terms; expired version requires new quote |  |  |  |  |  |  |  |  | OPEN |  |
| S06-06 | §6 | PM-04 | property-manager-service | Amendment quote for unit/coverage/term/package change with effective date and proration |  |  |  |  |  |  | J06 |  | OPEN |  |
| S06-07 | §6 | PM-04 | property-manager-service | Legacy mandates flagged LEGACY_TERMS_UNCONFIRMED; no fee until valid agreement |  |  |  |  |  |  |  |  | OPEN |  |
| S07-01 | §7 | PM-03 | property-manager-service | Public directory search (region, property type, service, fee range, rating, capacity, language, emergency); rate limited, paginated, safe fields |  |  |  |  |  |  |  |  | OPEN |  |
| S07-02 | §7 | PM-04 | individual-owner-service | Owner manager search/detail/compare/shortlist in Owner app |  |  |  |  |  |  | J01/J03 |  | OPEN |  |
| S07-03 | §7 | PM-04 | business-operations-service | Business manager search/detail in Business app with org RBAC |  |  |  |  |  |  | J01/J04 |  | OPEN |  |
| S07-04 | §7 | PM-03 | marketplace-service | Marketplace public-safe manager profile projection and search |  |  |  |  |  |  | J01 |  | OPEN |  |
| S07-05 | §7 | PM-04 | individual-owner-service | Signed scope validation of selected property/unit refs by source |  |  |  |  |  |  |  |  | OPEN |  |
| S07-06 | §7 | PM-04 | property-manager-service | Priced appointment request; capacity reserved at request with expiry; manager accept/decline cannot change amount; REQUOTE_REQUIRED on scope mismatch |  |  |  |  |  |  | J03/J05 |  | OPEN |  |
| S07-07 | §7 | PM-04 | property-manager-service | Digital agreement versions, both-party acceptance with actor/time/digest; simple consent not labelled qualified signature; e-signature adapter interface |  |  |  |  |  |  |  |  | OPEN |  |
| S07-08 | §7 | PM-04 | individual-owner-service | Source assignment created after acceptance, bound to agreement; PM ACTIVE only after readback; outbox saga |  |  |  |  |  |  | J03 |  | OPEN |  |
| S07-09 | §7 | PM-04 | business-operations-service | Business source assignments bound to agreement, multi-property |  |  |  |  |  |  | J04 |  | OPEN |  |
| S07-10 | §7 | PM-04 | property-manager-service | Appointment FSM incl. DECLINED/EXPIRED/CANCELLED releasing capacity and SUSPENDED/REVOKED/TERMINATED |  |  |  |  |  |  |  |  | OPEN |  |
| S07-11 | §7 | PM-04 | individual-owner-service | Legacy proposal/assignment APIs preserved |  |  |  |  |  |  |  |  | OPEN |  |
| S08-01 | §8 | PM-05 | property-manager-service | Authorization decision contract binding actor, firm, owner, assignment, resource, capability, version, amount, approval, idempotency |  |  |  |  |  |  |  |  | OPEN |  |
| S08-02 | §8 | PM-05 | individual-owner-service | Owner live assignment authorization endpoint; commit-time re-check |  |  |  |  |  |  | J20 |  | OPEN |  |
| S08-03 | §8 | PM-05 | business-operations-service | Business live authorization generalized to all actions (exists for maintenance) |  |  |  |  |  |  | J20 |  | BASELINE_PRESENT |  |
| S08-04 | §8 | PM-05 | all sources | Source-side spend reserve/commit/release with per-action and cumulative caps |  |  |  |  |  |  | J10 |  | OPEN |  |
| S08-05 | §8 | PM-05 | property-manager-service | Assignment types PRIMARY/BACKUP/TEMPORARY/INSPECTION_ONLY/VIEWING_ONLY/EMERGENCY; overlap warning; exclusive conflict denied |  |  |  |  |  |  |  |  | OPEN |  |
| S08-06 | §8 | PM-05 | property-manager-service | Time-limited pre-authorised emergency rules with reason, audit, notification |  |  |  |  |  |  |  |  | OPEN |  |
| S08-07 | §8 | PM-02 | property-manager-service | Effective scope = mandate ∩ firm role ∩ staff grant ∩ verification ∩ source policy | internal/firms/scope.go Authorize | staff_memberships, firm_roles, staff_scope_grants, mandates.firm_id, owner_mandates.firm_id | GET /internal/v1/manager-staff-authorizations/{account_id} |  |  |  | TestStaffScopeGrantsAndImmediateRevocation | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | DONE | source policy ∩ applied by sources in PM-05 |
| S08-08 | §8 | PM-05 | property-manager-service | Immediate revocation invalidates tasks, links, access, CF Meet participants; source enforces before event |  |  |  |  |  |  | J20 |  | OPEN |  |
| S08-09 | §8 | PM-05 | property-manager-service | Forged events cannot widen privileges; PM token not usable as Owner/Business token |  |  |  |  |  |  | J22 |  | OPEN |  |
| S09-01 | §9 | PM-02 | property-manager-service | Firms, branches, teams, staff invitations, roles (8 named), scoped capabilities, effective dates, approval limits | internal/firms | manager_firms, firm_branches, firm_teams, firm_roles (8 system roles), staff_invitations, staff_memberships |  | property_manager.staff.scope.changed.v1 |  |  | TestFirmKYBStaffInvitationAndNoSelfEscalation | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | DONE |  |
| S09-02 | §9 | PM-02 | property-manager-service | Staff removal revokes access immediately; assignments stay with firm; closure cannot orphan tasks/keys | internal/firms revokeMember (grants revoked, future shifts cancelled), history append-only |  |  |  |  |  | TestStaffScopeGrantsAndImmediateRevocation | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | IN_PROGRESS | task/key reassignment on removal: PM-06/PM-12 |
| S09-03 | §9 | PM-02 | property-manager-service | Capacity rules by service/property type/geography/units/staff; reservation, release; no double counting | internal/firms/capacity.go (Reserve/Confirm/Release, rule row lock) | capacity_rules, capacity_reservations | GET/POST /capacity-rules, PATCH /capacity-rules/{rule_id} | property_manager.capacity.changed.v1 | hold expiry sweep |  | TestCapacityRulesAndLastUnitRace | integration (real PostgreSQL; verification-service HTTP double; capture mailer) with 10-way concurrency | DONE |  |
| S09-04 | §9 | PM-06 | property-manager-service | Scheduling: duration, timezone, shifts, coverage, backup; optional maps adapter; manual scheduling | internal/firms shifts | staff_shifts | GET/POST /shifts |  |  |  | TestShiftsRefuseOverlap | integration (real PostgreSQL; verification-service HTTP double; capture mailer) | IN_PROGRESS | task duration/route hints/maps adapter: PM-06 |
| S09-05 | §9 | PM-06 | property-manager-service | Portfolio views with source ID/version/last-sync/freshness; per owner/property/unit/region/service/mandate |  |  |  |  |  |  |  |  | OPEN |  |
| S09-06 | §9 | PM-06 | property-manager-service | Dashboard/calendar/workload; quick actions return capabilities + reason codes; no mutation on stale state |  |  |  |  |  |  |  |  | OPEN |  |
| S10-LIST | §10 | PM-07 | individual-owner-service + business-operations-service | Listing draft/edit/publish/pause/availability via source |  |  |  |  |  |  | J07/J08 |  | OPEN |  |
| S10-VIEW | §10 | PM-07 | individual-owner-service + business-operations-service | Viewing slots, confirm/reschedule/cancel, hashed single-use code, attendance, CF Meet virtual |  |  |  |  |  |  | J07/J08 |  | OPEN |  |
| S10-APPL | §10 | PM-07 | individual-owner-service + business-operations-service | Application queue/review/recommend/decide if authorised |  |  |  |  |  |  | J07/J08 |  | OPEN |  |
| S10-AGRE | §10 | PM-07 | individual-owner-service + business-operations-service | Rental agreement prepare/sign where legally authorised |  |  |  |  |  |  | J07/J08 |  | OPEN |  |
| S10-TENA | §10 | PM-07 | individual-owner-service + business-operations-service | Tenancy move-in/renew/notice/move-out; rent status from Payment only |  |  |  |  |  |  | J07/J08 |  | OPEN |  |
| S10-MKT | §10 | PM-07 | marketplace-service | Marketplace projection reflects source changes only |  |  |  |  |  |  | J07 |  | OPEN |  |
| S11-01 | §11 | PM-06 | property-manager-service | Inspections: checklist version, schedule, actual time, actor, consented location, Media evidence, severity |  |  |  |  |  |  | J09 |  | OPEN |  |
| S11-02 | §11 | PM-06 | property-manager-service | Task FSM PLANNED→…→COMPLETED/REWORK; CANCELLED/BLOCKED |  |  |  |  |  |  |  |  | OPEN |  |
| S11-03 | §11 | PM-08 | artisan-service | Verified artisan discovery, multiple quotes comparison, immutable accepted amount |  |  |  |  |  |  | J10 |  | OPEN |  |
| S11-04 | §11 | PM-08 | individual-owner-service + business-operations-service | Maintenance approve within limit or owner approval; change order, completion, rework, warranty |  |  |  |  |  |  | J10 |  | OPEN |  |
| S11-05 | §11 | PM-08 | property-manager-service | Deterministic provider matching + model adapter interface; suggestions never auto-commit |  |  |  |  |  |  |  |  | OPEN |  |
| S12-01 | §12 | PM-08 | business-operations-service + individual-owner-service | Commercial inspect/fit-out/service charge/renewal actions |  |  |  |  |  |  | J11 |  | OPEN |  |
| S12-02 | §12 | PM-08 | business-operations-service + individual-owner-service | Land inspect/issue report actions |  |  |  |  |  |  | J11 |  | OPEN |  |
| S12-03 | §12 | PM-08 | business-operations-service + individual-owner-service | Sale offer/condition/handover; no unapproved sale/title change |  |  |  |  |  |  | J12 |  | OPEN |  |
| S12-04 | §12 | PM-08 | professional-services-service | Professional search, scoped appointment, report linkage |  |  |  |  |  |  | J11/J12 |  | OPEN |  |
| S12-05 | §12 | PM-08 | media-document-service | Data-room grant/revoke, purpose and time bound |  |  |  |  |  |  | J12 |  | OPEN |  |
| S13-01 | §13 | PM-09 | individual-owner-service | Short-let rate/booking change/check-in/out/turnover via Owner |  |  |  |  |  |  | J13 |  | OPEN |  |
| S13-02 | §13 | PM-09 | business-operations-service | Hotel room assign/status/guest request/folio recommend/night audit action via Business PMS |  |  |  |  |  |  | J14 |  | OPEN |  |
| S13-03 | §13 | PM-09 | property-manager-service | Owner hospitality KPIs from source definitions; stale/estimated labelled |  |  |  |  |  |  |  |  | OPEN |  |
| S14-01 | §14 | PM-05 | property-manager-service | Approval requests to source bound to action digest + amount; PM cannot self-approve |  |  |  |  |  |  | J16 |  | OPEN |  |
| S14-02 | §14 | PM-10 | property-manager-service | Report jobs (daily/weekly/monthly/incident/...) with Media download; owner comments; end-of-assignment report |  |  |  |  |  |  | J16 |  | OPEN |  |
| S14-03 | §14 | PM-10 | property-manager-service | Performance metrics per §14 table with denominator/period/freshness |  |  |  |  |  |  |  |  | OPEN |  |
| S14-04 | §14 | PM-10 | marketplace-service | Verified relationship ratings only; approved metrics on profile |  |  |  |  |  |  |  |  | OPEN |  |
| S14-05 | §14 | PM-10 | admin-service | Complaints, corrective action, restriction, appeal through Admin with PM effect |  |  |  |  |  |  | J16 |  | OPEN |  |
| S15-01 | §15 | PM-11 | payment-service | PM management-fee policy family; Admin maker-checker authoring |  |  |  |  |  |  | J15 |  | OPEN |  |
| S15-02 | §15 | PM-11 | property-manager-service | Fee obligation once per agreement+period+charge; stable idempotency |  |  |  |  |  |  |  |  | OPEN |  |
| S15-03 | §15 | PM-11 | payment-service | Manager financial identity/beneficiary verified, separate from owner funds |  |  |  |  |  |  |  |  | OPEN |  |
| S15-04 | §15 | PM-11 | payment-service | Collection/allocation, percentage on verified settled base only, refunds/reversals |  |  |  |  |  |  | J15 |  | OPEN |  |
| S15-05 | §15 | PM-11 | property-manager-service | Fee FSM; unknown → PENDING_READBACK; reconciliation worker |  |  |  |  |  |  |  |  | OPEN |  |
| S15-06 | §15 | PM-11 | property-manager-service | Manager statements, owner invoices/receipts |  |  |  |  |  |  |  |  | OPEN |  |
| S16-01 | §16 | PM-12 | property-manager-service | CF Meet contexts and participant grant/revoke; fail-closed pending (contract test) |  |  |  |  |  |  | J17 |  | OPEN |  |
| S16-02 | §16 | PM-12 | notification-service | PM notification templates/preferences/consent; delivery readback |  |  |  |  |  |  | J17 |  | OPEN |  |
| S16-03 | §16 | PM-12 | property-manager-service | Privacy requests, consent, retention, legal hold |  |  |  |  |  |  | J21 |  | OPEN |  |
| S16-04 | §16 | PM-06 | property-manager-service | Offline sync receipts; stale/revoked → reconciliation task; high-risk requires live |  |  |  |  |  |  | J09 |  | OPEN |  |
| S16-05 | §16 | PM-12 | property-manager-service | Preferences, locale/timezone, accessible error codes |  |  |  |  |  |  |  |  | OPEN |  |
| S16-06 | §16 | PM-12 | property-manager-service | Insurance refs, incident, claim evidence/readback, no fabricated settlement |  |  |  |  |  |  | J19 |  | OPEN |  |
| S16-07 | §16 | PM-12 | property-manager-service | Key custody, time-limited access grants, compromised key, no raw secrets |  |  |  |  |  |  | J18 |  | OPEN |  |
| S16-08 | §16 | PM-12 | property-manager-service | Termination handover cases |  |  |  |  |  |  | J21 |  | OPEN |  |
| S17-01 | §17 | PM-03 | api-gateway | Public directory allowlist; tampered headers, wrong issuer, internal paths blocked; rate limits |  |  |  |  |  |  | gateway tests |  | OPEN |  |
| S17-02 | §17 | PM-05 | property-manager-service | Cross-service command protocol: signed envelope, readback by command ID on timeout |  |  |  |  |  |  |  |  | OPEN |  |
| S18-01 | §18 | PM-06 | media-document-service | PM evidence grant validation, cross-client deny, revocation |  |  |  |  |  |  |  |  | OPEN |  |
| S19-01 | §19 | PM-13 | property-manager-service | Database catalogue with table mapping and counts; partial uniques; immutable history; runtime grants |  |  |  |  |  |  |  |  | OPEN |  |
| S20-01 | §20 | PM-13 | property-manager-service | API catalogue A implemented with parity |  |  |  |  |  |  |  |  | OPEN |  |
| S21-01 | §21 | PM-13 | property-manager-service | API catalogue B implemented with parity |  |  |  |  |  |  |  |  | OPEN |  |
| S22-01 | §22 | PM-05 | property-manager-service | Typed delegated action registry (full list); unsupported actions rejected explicitly |  |  |  |  |  |  |  |  | OPEN |  |
| S23-01 | §23 | PM-13 | property-manager-service | Preserve 5 existing event types and consumers |  |  |  |  |  |  |  |  | BASELINE_PRESENT |  |
| S23-02 | §23 | PM-13 | property-manager-service | New event families with schemas under contracts/events/property-managers/; stream subjects without overlap |  |  |  |  |  |  |  |  | OPEN |  |
| S23-03 | §23 | PM-13 | property-manager-service | Workers: outbox, verification expiry, quote/appointment/capacity expiry, mandate/staff/access expiry, command reconciliation, SLA scheduler, billing reconciliation, reports/privacy; leases under multiple replicas |  |  |  |  |  |  |  |  | OPEN |  |
| S24-01 | §24 | PM-02..PM-11 | property-manager-service | State machines per §24 table with guards |  |  |  |  |  |  |  |  | OPEN |  |
| S24-02 | §24 | PM-05 | property-manager-service | High-risk permission matrix enforced; TOCTOU protection; standard reason codes |  |  |  |  |  |  |  |  | OPEN |  |
| J01 | §25 | PM-01/03 | tests/e2e | Journey J01 real-process certification |  |  |  |  |  |  | TestPMJ01 |  | IN_PROGRESS | registration + verification done; profile/price book/search: PM-03 |
| J02 | §25 | PM-02 | tests/e2e | Journey J02 real-process certification |  |  |  |  |  |  | TestPMJ02 |  | IN_PROGRESS | firm KYB, staff invitation, replacement and capacity done; price catalogue PM-03 |
| J03 | §25 | PM-04 | tests/e2e | Journey J03 real-process certification |  |  |  |  |  |  | TestPMJ03 |  | OPEN |  |
| J04 | §25 | PM-04 | tests/e2e | Journey J04 real-process certification |  |  |  |  |  |  | TestPMJ04 |  | OPEN |  |
| J05 | §25 | PM-04 | tests/e2e | Journey J05 real-process certification |  |  |  |  |  |  | TestPMJ05 |  | OPEN |  |
| J06 | §25 | PM-04 | tests/e2e | Journey J06 real-process certification |  |  |  |  |  |  | TestPMJ06 |  | OPEN |  |
| J07 | §25 | PM-07 | tests/e2e | Journey J07 real-process certification |  |  |  |  |  |  | TestPMJ07 |  | OPEN |  |
| J08 | §25 | PM-07 | tests/e2e | Journey J08 real-process certification |  |  |  |  |  |  | TestPMJ08 |  | OPEN |  |
| J09 | §25 | PM-06 | tests/e2e | Journey J09 real-process certification |  |  |  |  |  |  | TestPMJ09 |  | OPEN |  |
| J10 | §25 | PM-08 | tests/e2e | Journey J10 real-process certification |  |  |  |  |  |  | TestPMJ10 |  | OPEN |  |
| J11 | §25 | PM-08 | tests/e2e | Journey J11 real-process certification |  |  |  |  |  |  | TestPMJ11 |  | OPEN |  |
| J12 | §25 | PM-08 | tests/e2e | Journey J12 real-process certification |  |  |  |  |  |  | TestPMJ12 |  | OPEN |  |
| J13 | §25 | PM-09 | tests/e2e | Journey J13 real-process certification |  |  |  |  |  |  | TestPMJ13 |  | OPEN |  |
| J14 | §25 | PM-09 | tests/e2e | Journey J14 real-process certification |  |  |  |  |  |  | TestPMJ14 |  | OPEN |  |
| J15 | §25 | PM-11 | tests/e2e | Journey J15 real-process certification |  |  |  |  |  |  | TestPMJ15 |  | OPEN |  |
| J16 | §25 | PM-10 | tests/e2e | Journey J16 real-process certification |  |  |  |  |  |  | TestPMJ16 |  | OPEN |  |
| J17 | §25 | PM-12 | tests/e2e | Journey J17 real-process certification |  |  |  |  |  |  | TestPMJ17 |  | OPEN |  |
| J18 | §25 | PM-12 | tests/e2e | Journey J18 real-process certification |  |  |  |  |  |  | TestPMJ18 |  | OPEN |  |
| J19 | §25 | PM-12 | tests/e2e | Journey J19 real-process certification |  |  |  |  |  |  | TestPMJ19 |  | OPEN |  |
| J20 | §25 | PM-05 | tests/e2e | Journey J20 real-process certification |  |  |  |  |  |  | TestPMJ20 |  | OPEN |  |
| J21 | §25 | PM-12 | tests/e2e | Journey J21 real-process certification |  |  |  |  |  |  | TestPMJ21 |  | OPEN |  |
| J22 | §25 | PM-12 | tests/e2e | Journey J22 real-process certification |  |  |  |  |  |  | TestPMJ22 |  | OPEN |  |
| REG-01 | §25 | PM-14 | tests/e2e | Prior regressions: TestCrossServiceCertificationFlows, TestOwnerConsumedFamiliesLiveAcrossRealProducers, TestCrossServiceTenantIsolationAndConcurrentInventory, TestAdminFinancialPolicyAuthoringAcrossServices |  |  |  |  |  |  |  |  | BASELINE_PRESENT |  |
| S26-01 | §26 | all | property-manager-service | OWASP authorization negative tests (foreign owner, other firm, wrong mandate, stale version, revoked, forged producer, duplicate) |  |  |  |  |  |  |  |  | OPEN |  |
| S26-02 | §26 | PM-14 | property-manager-service | Observability: health/readiness/version, outbox lag, freshness, denials, quote expiry, capacity, delivery, fee reconciliation, overdue handovers; no PII in metrics |  |  |  |  |  |  |  |  | OPEN |  |
| S26-03 | §26 | PM-14 | property-manager-service | Load tests: directory search, 100+ unit quote, dashboard, concurrent last-capacity acceptance; measured results |  |  |  |  |  |  |  |  | OPEN |  |
| S26-04 | §26 | PM-13 | postman | Postman 04 Property Manager folders 00–21 + _Internal/_Webhooks/_Admin |  |  |  |  |  |  |  |  | OPEN |  |
| AB-01 | Annex B | PM-14 | ci | All five workflows green on final staging SHA; image digests recorded |  |  |  |  |  |  |  |  | OPEN |  |
| AB-02 | Annex B | PM-13/14 | docs | Deliverable docs: final certification, matrix, database catalogue, cross-service certification, pricing & agreements, API/event/worker inventory, staging readiness |  |  |  |  |  |  |  |  | OPEN |  |
| AB-03 | Annex B | PM-01 | docs | Spec copied to docs/specifications/ |  |  |  |  |  |  |  |  | DONE |  |
