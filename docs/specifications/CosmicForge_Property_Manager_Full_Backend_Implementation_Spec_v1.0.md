# COSMICFORGE REAL ESTATE

# Property Manager Platform
## Full Backend Implementation Specification v1.0

> **Amendment A1 (product decision, 28 November 2026): passwordless authentication.**
> Property Manager accounts register and sign in with **email address + emailed one-time code only**.
> Passwords, password recovery, phone/SMS codes, authenticator-app (TOTP) MFA and social/OAuth login are
> **not** offered. Where this specification requires "recent MFA" or step-up, it is satisfied by a fresh
> emailed one-time code. All other wording in §4 and §20 about passwords, recovery and MFA enrolment is
> superseded by this amendment. Execution plan: `docs/implementation/property-manager-workstream-plan.md`.

**Product scope:** Property Manager V5.0, upgraded with published service pricing, portfolio pricing and a fully in-app appointment lifecycle (V6.0 design direction).

**Engineering baseline:** `b79a7d8daf7f2738093d6f35a43f799d4a5a0acf` · `staging` · 27 November 2026

| Document control | Value |
|---|---|
| Repository | CosmicforgeHealthnet/cosmicforge-realestate |
| Target service | services/property-manager-service |
| Database | property_manager_db |
| Scope | Backend only; required cross-service implementation, contracts and certification |
| Source product | 04_Property_Manager_Product_Feature_Document(2).docx, V5.0, 22 July 2026 |
| Superseding product decision | Published fees, flexible per-unit and multi-unit packages; no private price negotiation |
| Delivery branch | staging only; no main/production/VPS changes or deployment |
| Engineering verdict target | PROPERTY_MANAGER_BACKEND_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING |

**Implementation mandate.** Build the complete manager-side operational workspace, marketplace discovery and appointment experience. All appointments, prices, agreements, delegation, communications, tasks, financial requests, reporting, disputes and termination are handled inside CosmicForge. Property owners and their respective services retain canonical property and transaction authority. Payment Service alone executes financial movement. Managers act only within current owner-granted mandates.

This document is a normative implementation specification, not a claim that the listed capabilities already exist. Proposed route names and table names are contracts to implement or reconcile with proven equivalents. The agent must inspect current code before applying any migration or changing a public contract.

## Reading guide

- Part I: Baseline, boundaries, architecture and execution rules.
- Part II: Full coverage of original product Sections 1–24, with upgraded appointment and pricing model.
- Part III: API, data, events, workers, security and cross-service implementation.
- Part IV: Journeys (Section 25), ecosystem (Section 26), closure (Section 27) and certification annexes.

The requirements in this specification supersede negotiation-based pricing in V5.0. All other compatible product requirements remain mandatory. No frontend implementation is authorized.


# 1. Repository audit and baseline

The full recursive staging tree was retrieved at the pinned SHA (3,137 entries; not truncated). The audit reviewed the service inventory, PM source/route registration and three migrations, shared domainkit account/runtime/business interfaces, selected Owner delegation code, public/internal contracts of every connected service, gateway routing, architecture rules, contract generator and final cross-service certification. It is a targeted source audit, not a line-by-line review of every file or a fresh test run. Final certification and prior CI results are historical evidence; the implementing agent must re-run them.

| Baseline PM artifact | Observed status at SHA |
|---|---|
| Go source | 8 Go files including tests and migration embedding; API, worker, migrator entrypoints |
| Persistence | 3 Goose migrations; 11 tables; no independent business ledger |
| API | 16 public operations, 2 internal operations |
| Events | 5 published schemas; Business and Individual Owner consumers |
| Implemented | Domain accounts/session auth; Business mandates, acceptance/decline, live authorization readback, maintenance request; Owner mandate acceptance/decline and activity |
| Scaffolds | auth/config/domain/integrations/repositories/workers and SQL queries largely placeholders in PM directory; runtime reused via domainkit |
| Tests | mandates_test.go and owner_mandates_test.go; process evidence in final cross-service reports |
| Missing product scope | Verified public profile and search, fee catalogue, quotes, formal in-app appointment/agreement, company staff and capacity, broad delegated action matrix, dashboard/field work, fees, reports, protection, access, communication and lifecycle certification |

## Exact code anchors to preserve

- `services/property-manager-service/internal/usecases/mandates.go`: Business projection, `/mandates`, authorization and maintenance action; `domainkit.CallBusiness` uses signed organisation context.
- `internal/usecases/owner.go`: Owner assignment consumer, accept/decline, activity event; local projection is insufficient for immediate authoritative revocation checks across all future operations.
- `migrations/00001_platform.sql`, `00002_mandates.sql`, `00003_owner_mandates.sql`: preserve unchanged. Begin new additive migrations after actual current head (currently 00003).
- `shared/go/domainkit/{accounts,runtime,business,upstream,worker}.go`: shared primitives, NOT shared user database. Existing account implementation is minimal; extend safely or factor reusable primitives without changing other domains' semantics.
- `contracts/public/openapi/property-manager.yaml`, `contracts/internal/openapi/property-manager-service-domain.yaml`; `scripts/contracts/generate_domain_services.py`; official Postman `04 Property Manager`.
- Final certification explicitly notes Owner `/managers/search` unavailable; manual manager ID is not acceptable for final discovery journey. Keep legacy compatible until safely migrated.


# 2. Architecture and ownership

The existing architecture comprises seven user domains, four platform services and a gateway (11 independent PostgreSQL databases). There is no central Real Estate identity service. Reuse shared cryptographic, session, idempotency and event primitives, not cross-service persistence.

| Authority | Owns | PM role |
|---|---|---|
| Property Manager | Manager accounts, firms, staff, profiles, catalogue, fee quote, manager acceptance, work schedules, field evidence refs, activity, fee obligations, reports | Canonical manager workspace and service agreement commercial terms |
| Individual Owner | Individual property, listings, owner mandate, tenancy/sale/short-let/maintenance/owner decisions | Delegated requests; signed readback and event projections |
| Business Operations | Business property/inventory, reservation, PMS, commercial/land/sales/development, business approvals and mandates | Delegated requests; no duplicate inventory or PMS |
| Marketplace | Customer identity, discovery and customer transactions | Manager profile discovery projections; customer-facing assigned manager context |
| Artisan | Provider identity, quote and job execution | Coordinate authorised requests via source owner; verify completion evidence |
| Professional Services | Professional identity, appointment and finding/certification | Coordinate authorised source appointment and scoped access |
| Payment | Financial identity, policies, collections, allocations, refunds, payout, ledger | Request authorised fee and expense obligations; consume authoritative financial truth |
| Verification | Identity/KYB/credential/insurance evidence and validity | Request cases, enforce verification/expiry |
| Media & Document | Upload, bytes, document ACL, signed download, deletion | Purpose-limited references and evidence |
| Notification | System alerts and delivery truth | Approved notification requests |
| Admin | Review, moderation, restrictions, disputes, appeals and privileged finance policy | Cases, independent decisions, readback |
| CF Meet | Human conversations, calls, video/virtual viewing, participant access | Opaque context/reference; no message history stored locally |
| Gateway | Token issuer validation, routing and edge controls | PM actor routes, explicit discovery routes, internal routes never exposed |

## In-app system sequence

Owner (Individual or Business) → authorised property selection → manager catalogue/readback → PM locked fee quote → appointment request → manager capacity acceptance → in-app agreement and owner mandate → owner-authorised action → owning service commit → PM activity/readback → owner-visible reporting.

Every property reference includes source domain/service, property ID and owner/organisation identity where required. UUIDv7 for new canonical records. A manager can have many clients but must never cross their boundaries. A business operating its own supply is not automatically a property manager; a firm may hold separate accounts/roles under distinct domain authority.


# 3. Engineering approach and repository layout

Use Go, PostgreSQL, Goose, SQLC where suitable, existing pgx/domainkit, NATS JetStream, Ed25519 service auth, Argon2id, REST/JSON, OpenAPI/Postman and Docker. Retain the API, worker and migrator binaries. Do not create a new backend language or a separate scheduler. Extract cohesive modules incrementally and avoid destabilizing the existing runtime.

| Suggested bounded context | Responsibilities |
|---|---|
| internal/auth, identity, firms | Account, session, MFA, verification links, firm and membership |
| internal/catalogue, pricing, discovery | Profiles, packages, price book, coverage, capacity, quote |
| internal/appointments, agreements, delegation | Appointment intent, acceptance, agreement versions, owner mandates, scope |
| internal/portfolio, dashboard, workforce | Typed projections, tasks, schedules, teams and shifts |
| internal/operations, fieldwork, access | Source action orchestration, inspections, keys, viewing/access records |
| internal/maintenance, professionals, hospitality | Owner-authorised integrations and coordination, not duplicate domain authorities |
| internal/finance, reports, performance | Fee obligation, Payment refs, approval requests, metrics and reports |
| internal/communications, trust, privacy | CF Meet contexts, notifications, disputes, data access/retention |
| internal/integrations, events, workers | Signed clients, outbox, inbox, reconciliation, leases |
| internal/http, repositories; sql/queries | API contracts, explicit repositories, generated typed SQL queries |
| tests/unit, integration, contract; tests/e2e | Disposable PostgreSQL, JetStream and actual service binaries |

Use current package names and generators where equivalent. The contract generator currently scans `internal/usecases/*.go`; extend route discovery if routes move and keep exact handler/OpenAPI/Postman parity. Public/client path prefix `/api/v1/property-manager`; internal `/internal/v1/*`. Current owner-facing APIs remain under their own owner domain. New discovery routes must be deliberately classified at the Gateway; do not accept all foreign actor tokens on PM account routes.

## Agent operating rules

Work on latest staging only. Read the original source and this specification; inventory actual code and dependencies; then implement all gaps, not merely describe them. Preserve previous certified Business/Owner functionality. Add migrations only; do not amend applied migrations, delete history, write another DB, weaken tests, bypass approvals or invent external results. Independently extend any touched owning service when necessary, including DB, APIs, events, workers and tests. Do not expand unrelated product scope. No frontend, main, production or VPS work. No deployment. Push verified changes to staging and repair CI until exact-SHA gates are green. External activation may remain pending but internal implementations and fail-closed adapters must exist.


# 4. Manager identity, registration and verification (V5 §§1–3)

PM owns independent-manager, management-company, representative and staff accounts. Existing `domain_accounts` is the root; preserve its identifiers and session continuity. Add account type and governed onboarding state separately from technical account state as necessary. A self-registered user can create their own profile, not grant themselves privileged company/admin roles or bypass verification.

- Implement email/phone verification using approved channels, password recovery, rotating refresh tokens with reuse detection, session/device listing and revocation, recent MFA, security events and account restriction/closure. Use shared auth primitives; no duplicate central identity. Channel unavailable must return pending/unavailable, not fake delivery. *(Amended by A1: email one-time code only; no password, recovery, phone or TOTP.)*
- Profile: legal/display name, photo/logo media reference, biography, experience, references, certifications, languages, service areas, property specialisations, capacity, availability, emergency hours, insurance, public contact masking and preferences. Record verified credential sources, expiry and visible badge provenance. Never expose identity documents or home address publicly.
- Company: legal entity, representatives, branches, KYB, authorised signatory, business financial identity, staff relationships. Verification Service owns truth for people, firms, licences and evidence. Extend its case types, caller policy and evidence/readback if PM-specific cases are absent. Persist only typed verification references, status/version and expiry.
- Onboarding may draft catalogue and profile before verification; publication and assignment acceptance require verified active capacity for the selected service and geography. Recheck licence/insurance/capacity on renewal, changed scope and every sensitive action as applicable. Restrict only affected capabilities and alert owners.
- Discovery: public-safe profile and published service catalogue, service geography, verified badges, specialisations, price range/currency, capacity availability, response/service performance, verified ratings, complaints visibility under moderation policy. No arbitrary user-supplied badge or review score.

| Lifecycle | Mandatory behavior |
|---|---|
| Profile DRAFT → REVIEW → PUBLISHED | Verification, eligible services, valid catalogue and consent |
| PUBLISHED → PAUSED/RESTRICTED | Self pause, verification expiry, admin action, no new appointments |
| RESTRICTED → PUBLISHED | Authoritative remediation and current verification |
| Account CLOSURE_PENDING → CLOSED | Active mandates, fee cases, handover and retention checks |

**Acceptance:** independent and company onboarding, verification processing/readback, wrong account and forged evidence rejected, expired credential removes discovery/acceptance eligibility, recovery/MFA/session revocation, staff invitation cannot self-escalate. Public profile contains only approved fields. Test manager search from both owners and Marketplace, not just direct PM endpoint.


# 5. Published service catalogue and flexible pricing (supersedes V5 §§3, 4, 17)

The landlord must see the manager's fee BEFORE making an appointment. No privately negotiated fee, bespoke proposal/counteroffer or hidden charge. A manager configures and publishes service packages and prices. A manager can accept or decline a request at the displayed price; changing service scope produces a fresh system-calculated quote for owner consent, never an arbitrary replacement price.

## Price-book primitives

| Model | Required inputs and calculation |
|---|---|
| Fixed per unit | Currency, amount_minor, billing interval, property type/service coverage; quantity × unit amount |
| Volume per unit | Ordered non-overlapping unit-count brackets with published per-unit amount; explicit ALL_UNITS or MARGINAL mode |
| Portfolio bundle | Published fixed amount, included units/properties, eligible property types and limits; explicit excess-unit rule or reject |
| Whole property/building | Fixed price per eligible property; units covered and limits disclosed |
| Percentage-based | Published basis (e.g. verified collected rent or eligible settled booking revenue), basis points, interval, minimum/cap if configured; show formula and estimate before acceptance |
| One-off | Published fee per inspection/viewing/handover/approved add-on or service instance; quantity/eligibility disclosed |

Support independent fixed monthly/periodic packages, short-let/hospitality, commercial, land and inspection packages; prices may vary by verified location/service zone and property category. Never set mandatory universal fees or assume illustrative amounts are real tariffs. Unit-count is selected canonical manageable units, not owner-supplied unchecked counts. Count distinct typed unit IDs once. Building/common-area scope is explicit; never bill the same unit twice for overlapping package coverage. Portfolio pricing applies to units of the same customer/contract scope, not aggregated across unrelated owners. Multi-owner manager capacity is separate from pricing. Mixed currencies cannot be summed; split quotes by transaction currency and disclose totals separately. Percentage packages reference actual Payment verified settlement base, not projected revenue.

## Price rules and publication

Immutable `catalogue_version` and `price_rule_version`; effective dates, currency minor units, integer basis points, tax/fee policy source and exact rounding. Validate no overlapping brackets, ambiguity or negative totals. Reject uncovered quantities, conflicting active versions, unsupported scope or stale FX/tax policy; never infer an unpublished price. Define ALL_UNITS explicitly (one rate for all units) versus MARGINAL (each tier applies only to units in that tier). Preview boundary transitions; warn managers about non-monotonic total price and require explicit confirmation or block by configured policy. Managers set tiers, not the platform. Additional services and commissions must be independently itemized and disclosed; no preselected hidden fee.


# 6. Pricing examples, locked quotes and changes

The examples below are illustrative NGN tariffs, not prescribed commercial prices. A published price book might use MARGINAL tiers:

| Eligible quantity | Amount per unit/month |
|---|---|
| First unit | NGN 25,000 |
| Units 2–5 | NGN 22,000 |
| Units 6–10 | NGN 20,000 |
| Units 11–20 | NGN 17,500 |
| Units 21+ | NGN 15,000 |

For 12 units: 1 × 25,000 + 4 × 22,000 + 5 × 20,000 + 2 × 17,500 = NGN 248,000 per month. An ALL_UNITS rule with the same bracket prices would instead yield 12 × 17,500 = NGN 210,000. The mode and full calculation must be visible; no silent substitution. A bundle for 20 units might be NGN 300,000 plus a published overflow rate. The landlord selects eligible properties/units and package; the platform resolves rule versions, add-ons, taxes, platform fees if configured, and total deterministically.

## Quote contract

Quote request: owner domain and account/org context authenticated at its own service, manager/firm ref, package and price-book version, canonical scope refs, billing start/term, allowed optional services. PM verifies source property eligibility by signed readback. Quote response: UUIDv7, scope digest, unit count, tier breakdown, gross fee, taxes/fees, payable total, currency, interval, percent formula/basis, owner/manager parties, pricing version, expiry and validation reason. Persist immutable inputs and totals. Idempotency key binds payload digest; same key/different scope fails. Use Payment locked quote or financial receipt where required by the existing money model; PM's commercial quote is not a Payment authorization.

## Acceptance and billing changes

Quote states DRAFT → LOCKED → ACCEPTED / EXPIRED / CANCELLED; ACCEPTED quote becomes agreement snapshot. Manager price edits create a new version for new quotes, never retroactively affect signed terms. Expired/unpublished version requires explicit new quote, not silent substitution. Adding/removing units, changing coverage, term or package generates an amendment quote, affected effective date and disclosed proration. Explicit landlord approval and manager acceptance required before change. Renewal uses existing terms or the disclosed new version with owner consent. Existing legacy mandates without price snapshots continue only within their historical permissions; flag `LEGACY_TERMS_UNCONFIRMED`, no new fee deduction until owner accepts a valid agreement. Cancellation/proration/refunds use signed agreement terms and Payment authority.

**Acceptance:** tier boundaries, both modes, bundles, unsupported quantity, duplicate units, mixed property types, pricing changes during acceptance, concurrent publish, expiry, proration, percent rounding, no fee manipulation by either side, immutable accepted snapshot and statement parity.


# 7. Discovery, appointments and digital agreement (V5 §§3–4)

All discovery and appointment actions occur in-app. Owner and Business users must be able to search, compare, shortlist and appoint verified managers directly in their own application; Marketplace can project public-safe profiles. Managers need availability, scope review, workload/capacity and acceptance, not a fee proposal. An owner may contact the manager via CF Meet to clarify operational details, never as a prerequisite to discovering price.

## Required sequence

1. Owner/Business selects manager from indexed discovery; fetch live profile, package eligibility, published rates and availability. Search by region, property type, service, fee range, rating, capacity, language, emergency coverage. Public search is rate limited, paginated and safe-field only.
2. Owner selects canonical property/unit refs in its domain. PM requests signed scope validation and computes locked quote. Show service inclusion/exclusions, start/end, financial/spending limits, agreement obligations and fees.
3. Owner submits priced appointment request. PM persists applicant scope, quote and expiry. Reserve capacity transactionally or revalidate on accept to prevent over-assignment. Manager accepts or declines; no ability to overwrite quote amount. Scope mismatch triggers `REQUOTE_REQUIRED` with reason and a new owner-accepted quote.
4. Both sides accept the exact version of the digital management agreement. Capture actor identity, timestamp, version/digest, disclosed price, term, service package, permissions, owner responsibilities, reporting, conflicts, termination, cancellation, handover, fees and terms. External qualified e-signature can remain adapter-gated where legally required; ordinary in-app acceptance must work. Never call simple consent a legally qualified signature.
5. Source owner creates/updates its canonical assignment and permission version only after required signatures/approvals. PM stores manager agreement and assignment bindings; `ACTIVE` only after source readback and any required Payment activation condition. Atomic local outbox plus idempotent cross-service saga; no distributed DB transaction.
6. Owner may revoke, pause or amend in its own service; PM consumes event and performs live revalidation. Termination triggers handover and final settlement workflow; no operational access during handover except explicit time-bound residual tasks.

| Appointment state | Rule |
|---|---|
| REQUESTED / PENDING_MANAGER | Exact locked quote, valid scope, capacity |
| ACCEPTED / PENDING_SIGNATURE | Manager accepted unchanged price |
| PENDING_AUTHORITY | Await owner mandate, verification or payment prerequisite |
| ACTIVE | Source confirms mandate version and permission |
| DECLINED / EXPIRED / CANCELLED | Release held capacity; no authority |
| SUSPENDED / REVOKED / TERMINATED | Deny new operations immediately; reconcile pending effects |

Preserve existing legacy proposal/assignment APIs for compatibility, but replace new appointment path with price-book quote; no new free-form fee negotiation. Add explicit request-to-assignment correlation for Owner and Business, with one accepted commercial contract and one or more scoped source assignments.


# 8. Mandates, authorization and multi-client scope (V5 §§1, 5–6)

The property source owns mandate issuance, permissions, version, spend limit, term and revocation. PM owns manager acceptance, assignment projection and operational work. Do not make a PM-local projection the final authorization authority. Current Business path already uses live authorization; Owner path consumes source events and re-authorizes on Owner side. Generalize to both source domains for every actionable operation.

## Authorization decision contract

Each request binds manager account, firm/staff actor, owner/organisation, assignment ID, source property/unit, operation capability, source version, amount/currency if relevant, current time, approval ref and idempotency key. PM checks local account status, verification, active company membership, assignment scope and capacity. Source service independently checks current mandate, exact resource, scope/permission version, compliance hold, approval, term, financial limits and actor binding in the authoritative transaction. A preflight decision is advisory: re-check at commit. Deny if source unavailable or stale for mutations and sensitive reads. Owner cannot widen PM privileges by forged events. Manager cannot use its gateway token as a Business or Owner token.

## Capability classes

- Read property/listing/occupancy/tenant/guest status with purpose-minimized fields; edit listing/availability only if explicitly granted.
- Viewings, applications review/recommend; accept applicants or sign agreements only under explicit permitted legal authority. Prepare renewal/notices/move-in/out; no implicit authority to alter tenancy.
- Read financial status; submit spend request, approve under amount and cumulative period limits; above-limit approval by owner. No personal rent collection, payout destination changes or direct owner wallet withdrawal. Amounts in minor units and currency; reserve/commit/release spending against source-owned budget atomically.
- Maintenance/vendor and professional coordination, inspections, access, short-let/hospitality operations, sales/land/commercial tasks. High-risk sale, rate, rent, termination and ownership decisions require explicit source policy and approval; ownership/title transfer and payout destination remain reserved owner/authorised financial workflows.
- Primary, backup, temporary, inspection-only, viewing-only and emergency assignments. Overlap warning; disallow conflict of exclusive capability/shift. Work calendar by owner, unit, region, task and service. No blanket emergency escalation; time-limited pre-authorised rules, reason, audit and notification.

Company effective scope = owner mandate ∩ company role ∩ employee assignment ∩ verification/current term ∩ source policy. Immediate revocation on assignment end, staff removal, expiry or restriction; invalidate local tasks, links, access and CF Meet participants as appropriate. Source must enforce even before events arrive. Test cross-owner isolation and racing revocation versus operation, including company staff.


# 9. Manager firm, workforce, assignments and dashboard (V5 §§6–7, 18)

## Company operations

Create verified manager firm, branches, teams and staff invitations. Support roles for firm admin, operations lead, field inspector, viewing coordinator, short-let staff, finance viewer, dispatcher and backup manager; configurable scoped capabilities, effective dates and approval limits. Named employees use their own PM accounts. A firm representative may administer the firm only within membership and signatory policy. An employee cannot create/expand owner mandates or grant permissions beyond firm and source scope. Removing an employee immediately revokes their operational access; active assignments remain with firm pending reassignment and handover. Account/firm closure cannot orphan owner tasks or keys.

## Workload and capacity

Capacity is published by service/property type, geography, active unit count and staff availability. Reserve capacity when accepting a priced appointment, account for multi-unit and concurrent requests, and release capacity on decline, expiry or closure. Prevent double counting firm and staff capacities. Scheduling supports task duration, travel/route hints, timezone, shifts, coverage and backup. Conflicting mandatory attendance requires reassignment. Map/route provider adapter optional; location data stays scoped and retention-limited. Manual scheduling and geographic filters work without a maps provider.

## Manager workspace

PM portfolio views project owner-controlled resource state with source ID, version, last-sync and freshness; list per owner, property, unit, building, region, service and mandate. Include assigned properties, vacancies/availability, viewings, applications, agreements, tenancies, bookings, Payment status, inspections, maintenance, professionals, disputes, deadlines, approvals, expiring mandates and upcoming handovers. Include manager-specific tasks, SLA and staff workload. Distinguish source states (vacant/occupied/blocked/sold) from PM task states. Never infer physical vacancy from stale cache.

Read models use minimum safe fields, cursor pagination, scoped aggregate filters, and live detail readback for sensitive data. Dashboard quick actions return typed capabilities and reason codes; a visible button is not authorization. Stale projection must display freshness/unknown; no mutation against stale state. Owner dashboards receive PM reports/activity and assignment status through verified contracts.

**Acceptance:** multi-owner isolation, company branch/employee scoping, staff replacement, overlapping mandates, capacity race, projection replay and stale indicators, no unauthorized dashboard counts or tenant PII. All three user types (independent, company admin, staff) demonstrate full role journeys.


# 10. Listing, viewings and tenant operations (V5 §§8–9)

PM is a delegated operator, not a second listing, tenancy or reservation engine. Extend source service command contracts where absent. Preserve existing Owner `/internal/v1/owner/managed/listings/{listing_id}` and confirm-availability/pause routes; inspect their capability checks, adapt using typed current assignment/staff scope. Business needs analogous scoped command families. Marketplace shows published projection only; edits must commit at source before distribution.

| Workflow | Required backend behavior |
|---|---|
| Listing | Draft/create/edit/publish/pause only granted fields and source approval; media refs, rules, amenities, cost and availability; stale/mismatch report reconciliation; source version checks |
| Viewing | Slots, capacity, request/confirm/reschedule/cancel, one-time code, attendance, check-in/out, virtual viewing via CF Meet, no-show, feedback, safety/unsafe access escalation |
| Application | Scoped application queue, permitted information request, document grant, review/recommend/decision only if authorised; preserve original source history and applicant privacy |
| Agreement | Prepare rental offer, agreement version, payment schedule, inventory/move-in checklist; signature only where legally authorised and required owner approval exists |
| Tenancy | Tenant questions, approved announcements, rent/arrears status from Payment, renewals/rent review/notices, move-out and deposit evidence; never collect rent personally |
| Handover | Keys, meters, inventory, condition evidence and access grant; actual check-in/out facts only; owner retains decisions and records |

Viewing code is time-limited, hashed, single-use and bound to the authorised appointment; issuance and revocation are auditable. Do not reveal private access credentials or tenant contact details before authorised relationship. Virtual tour media uses Media; live communication uses CF Meet. Source service sends listing and availability changes to Marketplace, not PM publishing competing inventory. Prevent overlapping viewing slots, stale updates, duplicate tenant applications and unapproved applicant decisions.

**Acceptance:** real Owner and Business delegated listing/viewing/application/tenancy commands with source readback, wrong property/manager/staff rejected, revocation before operation blocks, media grant expiry, viewing code replay rejected, source approval required for high-risk action. Tenant payment status updated only from Payment authority. Marketplace projection reflects source changes without direct DB access.


# 11. Physical oversight, inspections and maintenance (V5 §§10–11)

Caretaker is not a separate public role. On-site personnel are assigned PM-company or property-business staff; access must be explicitly delegated. The PM workspace owns field tasks, attendance observations, inspection checklists and activity evidence. Source owns maintenance requests/work approvals and authoritative asset/property state. Artisan owns provider quote/job execution. Media owns evidence bytes.

- Routine property/common-area inspections, utility/meter observations, condition reports, waste/cleaning/security checks, move-in/out, opening property for an authorised viewing or provider. Record checklist version, assignment, schedule, actual time, actor, optional consented location, evidence references and exception severity. Timestamped photographs/video are Media refs; no location/evidence fabricated. Offline drafts remain unverified until synced and source-validated.
- Keys/access cards/lockbox/smart grants are controlled references. Record custody transfer, lost/compromised credential, incident and emergency notification. See Section 16 for access authority.
- Maintenance triage: emergency/owner/tenant/shared/warranty/insurance responsibility, severity, safety advice from approved procedures, SLA. Create source maintenance request via live authorization. Discover verified artisans by service, geography, skill, availability, rating and published fee/quote. Multiple quotations compare labour/material/time/fee/warranty; maintain immutable accepted quote amount.
- Manager recommends provider, approves within source-authorised spend limit or requests owner approval; schedule access, verify attendance, track work, change-order approval, evidence and completion. Source accepts completion only from appropriate actor/evidence; provider does not self-certify owner acceptance. Track rework, warranty and asset service history. Payment executes approved payout; manager only initiates within permitted scope.
- Predictive maintenance from asset age/service history and AI-assisted matching: explainable rules or configured model adapter, verified data, scored factors and provenance. Suggestions never auto-commit work, spend or access. Provide fallback deterministic matching and safe manual override. No claim of learned predictions without evidence.

## Task states

PLANNED → ASSIGNED → IN_PROGRESS → EVIDENCE_SUBMITTED → REVIEW → COMPLETED / REWORK; CANCELLED/BLOCKED side states. Source work order status is separate; PM task completion cannot mark provider paid or property safe without verified outcome. Escalation and rework preserve prior evidence.

**Acceptance:** owner maintenance request → provider quote → approval → access → work execution → independent review → Payment authorised collection/payout or pending status → source history/PM report. Test over-limit changes, quote mismatch, invalid evidence, provider retry, warranty/rework and emergency cap.


# 12. Commercial, land, sale and professional coordination (V5 §§12–13)

Commercial operations include assigned commercial listings, corporate inquiries, viewings, use/fit-out questions, lease obligations, service charge, inspections, compliance, renewals and notices. Land operations include scheduled checks, boundary/geometry references, permitted use, access, lease/restoration conditions, encroachment, unauthorised use, title/zone concern and survey appointment. PM reports observations; Verification and qualified professionals remain authoritative for title, licence and findings. Do not claim boundary or title validity from a manager report.

For property sales, PM may coordinate viewing, buyer inquiry and proof-of-funds evidence access when permitted; record offer/counteroffer/conditions/expiry and send owner decision through source. This sale negotiation is distinct from PM management-fee pricing and remains supported. Final sale acceptance requires legal authority and explicit source policy; title transfer, funds and payout destinations are not PM-owned. Track due diligence, payment milestone readback, closing appointments, inspection, handover and evidence in the source transaction.

Professional appointment request is created by authorised source owner/manager; Professional Services owns provider identity, acceptance, report and certification. Use existing professional credentials and Owner/Business appointment flows; extend read/search/command contracts as necessary. Media/data-room grants must be purpose-bound, time-bound and revoked on mandate expiry. PM stores professional ref, source appointment ref, status and approved evidence metadata. No copying entire legal records or professional findings beyond permitted projection.

| Source resource | Delegated action example | Authority outcome |
|---|---|---|
| Commercial lease | Recommend fit-out approval | Business/Owner approval, not PM final lease state |
| Land parcel | Submit inspection or boundary concern | Source incident, professional verification if needed |
| Sale transaction | Record buyer offer/condition evidence | Source owner decides and owns transaction |
| Development milestone | Coordinate site visit and professional evidence | Business certifies with independent professional proof |
| Data room | Request scoped access grant | Source authority and Media enforce purpose and expiry |

**Acceptance:** actual process tests for commercial lease inspection/approval, land inspection and professional request, sale offer/conditions, data-room grant and revocation, development evidence where applicable. Wrong source, unrelated property, unverified professional, expired grant and unauthorized final sale rejected. No new duplicate sale, land or development tables in PM; use typed projections and activity references.


# 13. Short-let, hotel and resort operations (V5 §§14–15)

Property Manager may operate short-let units and hotel/resort/serviced facilities only through owner-granted delegation. Business Operations already owns canonical enterprise rates, inventory, reservations, PMS, folios, housekeeping and business-day close; Individual Owner owns its short-let flows. Reuse these implementations rather than duplicating them. PM coordinates its own assignments, work roster and field evidence; source commands remain authoritative.

| Capability | Required source interaction |
|---|---|
| Availability/rates | Read canonical availability, set allowed rate/restriction with approval; publish through source Channel Manager |
| Reservation | Approve/modify/extend/cancel/no-show only within mandate; atomic source inventory and Payment readback |
| Guest operations | Check-in/out, room assignment/move, permitted identity checks, guest messages/requests, complaints and emergency |
| Turnover | Cleaning, linen, supplies, inspection and guest-ready evidence; source room-ready gate and maintenance block |
| Damage | Incident, evidence, repair quote, deposit/insurance claim and dispute; Payment/Admin source outcomes |
| Hotel/facilities | Branch/floor/room-type/room/facility scope, group bookings, events, front-desk and staff assignments |
| Folio | Suggest charge/adjustment with source approval; cannot alter ledger or mark settled |
| Night audit | Monitor tasks/exceptions and submit scoped actions; close only via Business policy and required approval |
| Channel | Monitor external-channel calendar/sync where authorised; no direct external OTA API from PM |

Owner reports: occupancy, revenue, ADR where applicable, cancellation/no-show, turnaround, cleaning cost and maintenance. Use source KPI definitions and verified data; label stale, estimated or unavailable values. Never mix multiple currencies or tenant clients in owner-visible totals. Source stock/hold concurrency remains unchanged. PM must not receive unrestricted guest PII or Payment credentials. Night audit and settlement remain canonical source operations.

**Acceptance:** Owner short-let and Business hotel flows using PM staff: availability → quote/reservation via source → check-in → cleaning/inspection → checkout → owner report. Demonstrate permission denial for unrelated room, unavailable source, duplicate command, expired manager access, rate outside policy, unverified Payment, conflicting inventory and blocked room. Existing Marketplace/Business booking tests must still pass.


# 14. Reporting, approvals and performance (V5 §§16, 19)

PM provides owner-specific daily/weekly/monthly, incident, inspection, maintenance, booking and financial summaries. Reports show exact scope, mandate version, reporting window, currency, source version/freshness, author and evidence references. Asynchronous report jobs with access-checked download via Media; no raw export bytes stored in PM database. Owner receives review/comment and escalation. End-of-assignment report covers keys, documents, open tasks, occupancy, approved balances and suppliers. Never show unrelated client performance or income.

## Approval workflow

PM submits typed request to source owner for maintenance quote, tenant/application decision, agreement, refund, booking exception, rate/price change, emergency expense or property action. Source policy evaluates owner/business actor, scope, amount, risk, version and MFA. PM approval projection tracks PENDING, APPROVED, REJECTED, EXPIRED or CANCELLED, deadline and readback; PM cannot grant itself approval. Approval binds exact action digest and amount/currency. Source commit consumes approval atomically if required. If request changes, require new approval. Manager company internal approval may narrow permissions but never replace owner approval.

## Performance definitions

| Metric | Calculation / source |
|---|---|
| Response SLA | Time from assigned actionable request to first qualifying response |
| Viewing completion | Attended or completed viewings ÷ eligible scheduled viewings |
| Listing accuracy | Confirmed valid source listings / applicable reviewed listings; disclose sampling |
| Inspection completion | Accepted completed inspections ÷ due inspections |
| Maintenance resolution | Time from source request to verified closure; severity segmented |
| Budget compliance | Approved spend within authorised cap; Payment/source confirmed amounts |
| Report timeliness | Submitted on time ÷ due reports |
| Satisfaction | Verified owner/tenant/guest relationship ratings; count, period and moderation state |
| Capacity | Active/reserved scope ÷ published eligible capacity; by firm/service zone |

Show denominator, period, data freshness, sample size and unknown values; do not inflate score when data absent. Ratings from actual verified relationships only; no duplicate/self-review, paid rating, retaliatory hiding or private owner data exposure. Complaints, violations, corrective action, restriction and appeal through Admin. Portable verified performance history retains source provenance and privacy protections. Marketplace profile projection displays approved metrics/badges, not raw cases.

**Acceptance:** report generation, owner comment, deadlines, scoped approval and denied self-approval, stale amount, verified rating eligibility, complaint/appeal moderation, metric recomputation and immutable report snapshots.


# 15. Management fees, invoices, payouts and financial safety (V5 §17)

PM owns commercial fee terms and fee obligation context, NOT money movement, ledger, balance, wallet, escrow or payout authority. Payment Service owns financial policies, locked financial quotes, beneficiary authority, collection, allocation, refund, payout, reconciliation and statements. Manager firm's financial identity/payee must be verified and separate from each owner's funds. No personal rent collection, hidden tenant agency fee, manager redirection of owner payout accounts or direct provider calls.

## Fee lifecycle

- Accepted immutable management agreement defines fee base, interval, amount/percentage, currency, start/end, tax/fee components, proration and refund/cancellation terms. Calculate fee obligation once per agreement + billing period + charge type/instance. Use stable idempotency key and versioned amount. Owner-visible invoice line items and payment instructions are generated in-app; actual invoice/receipt backed by Payment if it is authoritative for the financial document.
- Support fixed recurring management fees, bundle/per-unit, one-off and percent-of-verified-income fee only when applicable Payment policy permits and owner explicitly consents. Percentage applies to disclosed eligible verified collections net/gross as defined, with refund/reversal adjustments and no estimated amount treated as settled. Collection via Payment authorised workflow; no automatic debit without lawful consent and active policy. If deducting fee from owner revenue, use Payment allocation/release with explicit mandate and beneficiary binding. Never create a parallel balance.
- Verify fee recipient, scope, currency, approved policy and financial capacity through Payment. Use existing `financial-policies/resolve`, `locked-quotes`, `allocations`, `beneficiary-authorities`, `payout-destination-bindings`, `financial-cases`, `refunds`, readback and supported collection routes. Inspect actual policy families; add a narrow PM fee family or capability if absent with Admin maker-checker authoring and Payment enforcement. Do not seed production policy via service identity or assume `CUSTOMER_FUNDING` is authorable.
- Fee statuses DRAFT → DUE → COLLECTION_PENDING → VERIFIED/SETTLED (only authority) or FAILED/DISPUTED/REVERSED/CANCELLED. Payout status separately read from Payment. Unknown response remains `PENDING_READBACK`; worker reconciles stable IDs before retry. Hold disputed fee per authoritative policy, not entire unrelated owner funds.
- Manager statement shows own fees, withholding/tax refs, adjustments, payout status, approved expenses and currency; owner sees charges and receipts. Tax content/provider activation is external, calculation engine and source-backed policy internal. End-of-term reconcile final fee and refunds without obstructing owner access revocation.

**Acceptance:** actual Admin policy → Payment activation → PM fee quote/agreement → fee obligation → Payment verified collection/allocation → manager fee readback, receipts and owner report. Test duplicates, currency mismatch, inactive policy, over-limit, payout redirection, refund/reversal, disputed fee, concurrent billing and Payment outage. Use loopback payment provider only in tests; no live payment activation.


# 16. Communication, privacy, protection, offline and access (V5 §§20–24)

## Communications

CF Meet is human messaging, voice/video and virtual viewing authority. Use verified published Messaging contract (Business already has a v1.16.0 client; inspect pinned subset and owning repo if accessible). Create opaque context refs for assignment, property, tenancy, booking, viewing, job, professional engagement or dispute. Authorize participants by current mandate and relationship; revoke membership on assignment end/employee change. No local human message bodies/history, direct private phone exposure or independent relay. Preserve conversation access via CF Meet, with pending authority until credential/service/account principals exist. Notification Service owns push/email/SMS and consent-based WhatsApp delivery. Use templates, preferences, secure links, language and delivery readback; no private chat payload in notification. Mask contact until parties consent under policy.

## Privacy, safety and disputes

Purpose-limited tenant/owner data; enforce document expiry, access logs, consent, privacy requests, legal holds and retention. Report unlawful/unsafe/fraudulent owner instruction, conflicts, unauthorized action, fee violation, unsafe access, evidence and complaint. Admin owns review/restriction/appeal/decision; Payment owns financial hold/refund. PM supports case reference, updates and owner-visible permitted outcome, no self-clearing evidence. Protect emergency reporting without expanding operational access. Account closure requires handover, unresolved case/fee handling and retention; do not delete legal records prematurely.

## Offline field work and accessibility

Expose server API for offline operation receipts, client operation ID, expected version, captured_at, actor/assignment, evidence references and conflict result. Validate current authority at sync; stale or revoked command becomes reconciliation task, never silently apply. Offline inspections/checklists/photos/job updates may be queued; high-risk financial, access, inventory or approval operations require live authority. User preferences, locale/timezone, accessible text/error codes and assisted account/service workflows are backend requirements, no frontend coding. Schedule/route guidance uses optional maps adapter.

## Insurance and smart access

Project authorised property/liability/rent-default/deposit/damage/workmanship/fidelity cover refs and expiry. Report incident, upload Media evidence, coordinate professional/repair visit, claim status and report. Insurance provider owns claim/settlement; no beneficiary change or settlement acceptance without explicit source authority. Source owner issues and revokes physical/digital access grants. PM records key custody, one-time/time-limited access request, issue/return, compromised code, emergency reason and handover. No raw lock secrets in DB/logs; unknown device outcome remains pending/blocked. Use source smart-access adapters and manual controlled handover until hardware available. Revocation removes operational access immediately; track pending physical return and escalation independently.

**Acceptance:** CF Meet contract test and pending mode; notification receipt; privacy and restricted media; offline replay/conflict/revocation; claim evidence; key custody, access expiry/revocation and termination handover. Provider doubles clearly distinguished.


# 17. Cross-service implementation matrix: owner and demand domains

Every row below is required end-to-end. The agent must implement missing receiver/producer endpoints, schema, authorization, event workers and tests in the owning service. A client pointing to an unimplemented endpoint is not completion. Use existing contracts if semantically equivalent; report exact source files and versions.

| Counterpart | Observed baseline | Mandatory extension and proof |
|---|---|---|
| Individual Owner | Owner delegation usecases; `/internal/v1/owner/manager-assignments/{id}`, `/respond`, `/activity`; managed listing read/confirm/pause; consumes manager response/activity; `/managers/search` documented unavailable | Replace manual ID-only appointment with verified search, source scope validation, priced quote, signed agreement binding and canonical assignment. Extend live auth and typed managed action/readback for viewings, applications, tenancy, maintenance, sales, land, short-let, access, reports and approvals as required. Source rechecks current assignment and actor at commit. Real Owner → PM → Owner tests, immediate revoke before event, firm staff and price immutable. |
| Business Operations | `manager.assignment.updated.v1`, `/partner-records/manager_assignment/{id}`, `/manager-authorizations/{id}`, `/manager-assignments/{id}/maintenance-requests`; tested live maintenance delegation | Add manager discovery, appointment/quote/terms binding, explicit source property/unit scope and approved agreement lifecycle, firm actor mapping, typed source commands for other operations; preserve 1,024 existing operations and source canonical PMS/inventory/finance. E2E across company and multi-property, approval limits, revoke and concurrent operation. |
| Marketplace | Listing supply/readback, customer discovery/checkout, owner listing reports; no full PM catalogue contract observed | Public-safe manager catalogue projection, verified badges, published version and capacity; search/compare and profile deep link via owner app; assigned manager on relevant listings/transactions only if authorized; relationship-scoped reviews/report events. Marketplace cannot author manager pricing, mandate or source inventory. Real projection/publish/update/withdraw/search and stale price readback. |
| API Gateway | `/api/v1/property-manager/` domain routing with optional auth and domain restriction, signed gateway forwarding; internal not public | Explicit allowlist of public profile routes and approved owner-facing discovery proxies under Owner/Business/Marketplace routes; PM actor only for PM workspace. Test wrong issuer, tampered actor/org headers, anonymous private access, rate limits and internal paths blocked. |

## Cross-service command protocol

Send signed caller/audience, trace/request, actor domain/ID, firm membership version, source owner/organisation, assignment/permission version, typed resource, operation, command digest, amount/currency/approval and stable idempotency key. Receiver re-authorises, commits domain effect and outbox, returns authoritative ref/version. On timeout, read back by command ID before retry. Never return success from projection alone. Avoid holding DB transactions across network calls; implement durable pending command/saga where required. Keep separate actor account and mandate grant identifiers; do not impersonate source owner.


# 18. Cross-service implementation matrix: execution and platform

| Counterpart | Observed baseline / required implementation |
|---|---|
| Artisan | Existing `work-requests/by-assignment/{id}` and account status; Owner quote/job events, Business work execution. Add verified provider discovery/availability or use existing real contract; PM routes source maintenance request, comparison, approval, access, execution/readback, rework/warranty. Authoritative quote amount from Artisan; source accepts/approves. Test real provider assignment and completion, invalid refs, concurrent change order. |
| Professional | Existing `/professionals/{id}/credential`, account status; Owner engagement and Business appointment/certification. Add verified search and scoped source appointment, evidence and report linkage, appropriate Media grant validation. Test real professional credential and scoped report/readback, revoked grant. |
| Verification | Internal cases/create, evidence, submit, process, result, reverify and expiry/manual review. Add PM identity/company/credential/capacity cases if absent; restrict caller/subject binding and evidence access. Test real create→submit→process→verified/rejected/expired, no fabricated provider status. |
| Payment | 90 internal ops in baseline including policies, locked quotes, allocations, beneficiary, payout, refund, readback. Implement missing PM policy family, financial identity and fee obligations/allocations as needed; Admin authoring and Payment enforcement end-to-end. No direct provider execution. |
| Media | `/internal/v1/media/uploads`, metadata/status/download-url/access-policy. Add exact PM grant validation for owner evidence and staff scope, source-mediated access and expiry. Test upload, scanned/ready, cross-client deny, revocation and signed readback. |
| Notification | Internal notifications, recipients/preferences, push endpoints and templates. Add PM recipient/template scopes, consent and sender allowlist, outbox delivery/readback, no human chat content. Test real Notification process using approved capture adapter. |
| Admin | Internal case create/by-source/appeals plus financial-policy authoring. Extend PM verification/moderation, review/complaint/fraud/fee disputes, restriction/reinstatement and account status with actor/target scope and readback; no direct PM DB modification. Actual Admin decision and PM effect. |
| CF Meet | Separate repository; Business pinned Messaging client. Implement PM client, contexts, participant lifecycle, revoke and fail-closed pending state using verified contract. If exact upstream capability missing, document separate-repo patch; no unauthorized changes. Provision real credentials/principals later; contract test now. |

## Optional external adapters

Maps/routing, electronic signatures, smart devices, insurance, tax/FX, external notifications and AI/model providers are provider-neutral. Implement internal interfaces, policy validation, capability registry, pending/readback, failure recovery and deterministic/manual alternative where applicable. Do not buy services, activate credentials or claim physical/provider completion. OTA operations remain in Business connector boundary. All CosmicForge-owned required same-repo functionality is internal scope, not optional merely because absent.


# 19. Database catalogue and integrity

Existing tables (11): `domain_accounts`, `auth_sessions`, `auth_refresh_tokens`, `idempotency_records`, `outbox_events`, `processed_events`, `audit_events`, `mandates`, `mandate_actions`, `owner_mandates`, `owner_mandate_activities`. Keep and extend, no duplicate authority. The following are logical table families; names may be mapped to existing equivalent structures with proven behavior and explicit catalogue decisions.

| Context | Required persistence families |
|---|---|
| Security / identity | account_profiles, account_verifications, credential_refs, verification_refs, mfa_methods, devices, recovery_challenges, security_events, closure_cases |
| Firm | manager_firms, representatives, branches, teams, staff_memberships, roles, capabilities, staff_scope_grants, shifts, staff_assignment_history |
| Public profile | manager_profiles, profile_versions, service_areas, specialisations, credentials, insurance_refs, capacity_rules, capacity_reservations, profile_publications |
| Pricing | service_packages, package_versions, price_books, price_rule_versions, quantity_tiers, bundle_rules, addons, fee_quotes, quote_lines, scope_items, publication_history |
| Appointment/agreement | appointment_requests, appointment_status_history, management_agreements, agreement_versions, agreement_acceptances, amendments, conflict_declarations, source_assignment_bindings |
| Delegation / operations | mandate_scope_items, mandate_permission_projections, delegated_commands, command_attempts, source_resource_projections, task_assignments, tasks, task_status_history, activity_refs |
| Field work | inspection_templates, checklist_versions, inspections, checklist_responses, evidence_refs, viewing_refs, attendance, utility_observations, key_custody, access_refs, incident_refs |
| Coordination | maintenance_refs, quote_refs, provider_assignment_refs, professional_refs, warranty_refs, booking_refs, tenancy_refs, sale_refs, source_approval_refs, escalation_cases |
| Finance | fee_obligations, fee_calculation_lines, payment_refs, payout_refs, invoice_refs, fee_adjustments, billing_periods, financial_readback_jobs, fee_dispute_refs |
| Reports / trust | report_jobs, report_snapshots, performance_observations, verified_rating_refs, complaint_refs, dispute_refs, corrective_actions, owner_comments |
| Communications / privacy | communication_context_refs, notification_refs, preferences, consent_refs, offline_operation_receipts, reconciliation_tasks, handover_cases, handover_items, retention_jobs, legal_hold_refs |

All rows are scoped by owner/organisation and source service where applicable; company scope separate. UUIDv7, version, created/updated timestamp, unique idempotency/source identity, foreign keys only within PM. Partial unique constraints prevent two active versions, duplicate charge, duplicated unit and duplicate relationship rating. Use immutable version and decision history, append-only audit, explicit FSM guards, indexed pagination and expiry/lease indexes. Secret refs only. Do not duplicate source property, tenant, booking, ledger or media bytes. Runtime role cannot own schema or modify immutable evidence. Migration 00004 onward; prove empty→head and populated 00003→head without destructive change. Publish catalogue with exact implemented/equivalent table mapping, count and tests.


# 20. Required API catalogue A — PM account, discovery and pricing

All paths below are relative to `/api/v1/property-manager` unless stated. Each method/path is a required functional contract (or documented equivalent with parity). Public routes are explicitly classified. Authenticated operations use actor domain, resource scope and standard error envelope; mutations use Idempotency-Key and version/If-Match where appropriate. Existing routes remain supported.

| Method/path | Purpose |
|---|---|
| POST /auth/register; /auth/login; /auth/refresh; /auth/logout | Preserve account/session API *(A1: register/login become email one-time-code flows)* |
| POST /auth/verification/request; /auth/verification/confirm; /auth/recovery/request; /auth/recovery/confirm | Verification and recovery *(A1: recovery not applicable)* |
| POST /auth/mfa/enrol; /auth/mfa/verify; /auth/mfa/disable; /auth/password/change | Security; recent MFA as appropriate *(A1: replaced by email-code step-up; no password)* |
| GET /me; PATCH /me; GET /sessions; DELETE /sessions/{id}; GET /devices; DELETE /devices/{id} | Profile and session control |
| GET/POST /verification-cases; GET /verification-cases/{id}; POST /verification-cases/{id}/submit | Verification refs and authoritative processing |
| GET/PATCH /profile; POST /profile/publish; POST /profile/pause | Manager profile lifecycle |
| GET /directory; GET /directory/{id}; GET /directory/{id}/packages; GET /directory/{id}/availability | Public-safe discovery and catalogue |
| GET/POST /service-areas; PATCH /service-areas/{id}; GET/POST /capacity-rules; PATCH /capacity-rules/{id} | Coverage and capacity |
| GET/POST /packages; GET/PATCH /packages/{id}; POST /packages/{id}/versions; POST /packages/{id}/publish; POST /packages/{id}/retire | Versioned service packages |
| GET/POST /price-books; GET /price-books/{id}; POST /price-books/{id}/versions; POST /price-books/{id}/preview; POST /price-books/{id}/publish; POST /price-books/{id}/retire | Price books, tiers/bundles/add-ons and validation |
| GET /price-quotes/{id}; GET /price-quotes/{id}/breakdown | Own quote readback, access scoped to parties |
| GET/POST /firms; GET/PATCH /firms/{id}; GET/POST /firms/{id}/branches; GET/POST /firms/{id}/teams | Company workspace |
| GET/POST /firms/{id}/staff-invitations; POST /staff-invitations/{id}/accept; GET /firms/{id}/members; PATCH /firms/{id}/members/{id}; POST /firms/{id}/members/{id}/revoke | Staff management; distinct parameter names in actual routes |
| GET/POST /firms/{id}/roles; GET/POST /firms/{id}/scope-grants; POST /scope-grants/{id}/revoke; GET/POST /shifts | Scoped workforce |

Owner-facing search, quote and appointment creation belong in authenticated Owner/Business routes (Section 22), not PM actor endpoints open to all foreign tokens. Explicitly allow owner/manager parties access to their own quote through signed internal proxy. Availability hints and displayed prices are not a reservation/accepted fee until locked quote. Required API tests include pagination, validation, schema examples, method/path parity and unauthorized fields.


# 21. Required API catalogue B — PM operations and finance

| Method/path (PM prefix) | Purpose |
|---|---|
| GET /appointment-requests; GET /appointment-requests/{id}; POST /appointment-requests/{id}/accept; POST /appointment-requests/{id}/decline; POST /appointment-requests/{id}/request-scope-change | Accept published-price appointment; no fee counteroffer |
| GET /agreements; GET /agreements/{id}; GET /agreements/{id}/versions; POST /agreements/{id}/accept; POST /agreements/{id}/amendment-request; POST /agreements/{id}/terminate | Agreement and change requests; source authority governs mandate |
| GET /mandates; GET /mandates/{id}; POST /mandates/{id}/accept; POST /mandates/{id}/decline; GET /mandates/{id}/authorization; POST /mandates/{id}/maintenance-requests | Preserve Business routes |
| GET /owner-mandates; GET /owner-mandates/{id}; POST /owner-mandates/{id}/accept; POST /owner-mandates/{id}/decline; POST /owner-mandates/{id}/activities | Preserve Owner routes; hardened live checks |
| GET /portfolio; GET /portfolio/{source}/{id}; GET /dashboard; GET /calendar; GET /workload | Scoped read models |
| GET/POST /tasks; GET/PATCH /tasks/{id}; POST /tasks/{id}/assign; POST /tasks/{id}/transition; GET /tasks/{id}/history | Manager work orchestration |
| GET/POST /inspections; GET/PATCH /inspections/{id}; POST /inspections/{id}/submit; POST /inspections/{id}/review; GET/POST /inspection-templates | Field evidence/checklist |
| GET/POST /delegated-commands; GET /delegated-commands/{id}; POST /delegated-commands/{id}/reconcile | Typed action registry with strict allowlist; no arbitrary proxy URL |
| GET /listings; GET /viewings; GET /applications; GET /tenancies; GET /maintenance; GET /professional-appointments; GET /commercial; GET /land; GET /sales; GET /reservations; GET /hospitality | Scoped source projections; action schemas in Section 22 |
| GET/POST /approval-requests; GET /approval-requests/{id}; POST /approval-requests/{id}/cancel | Source approval orchestration |
| GET /fee-obligations; GET /fee-obligations/{id}; GET /invoices; GET /statements; GET /payouts; GET /financial-status; POST /fee-obligations/{id}/readback | Payment-backed manager financial views |
| GET/POST /report-jobs; GET /report-jobs/{id}; GET /reports/{id}; GET /performance; GET /ratings; GET /complaints; GET/POST /disputes; POST /disputes/{id}/appeal | Reports and trust |
| GET/POST /communication-contexts; GET /communication-contexts/{id}; GET/PATCH /preferences; GET /notification-status | CF Meet references and alerts |
| GET/POST /access-requests; GET/POST /key-custody; GET/POST /incidents; GET /insurance; POST /insurance/claim-requests | Source-authorized access/protection |
| POST /offline-sync; GET /reconciliation-tasks; POST /reconciliation-tasks/{id}/resolve; GET/POST /handover-cases; POST /handover-cases/{id}/complete; GET/POST /privacy-requests; POST /account/closure | Recovery, termination, privacy |

Use typed commands with explicit JSON schema discriminators and allowed transitions. Do not expose generic unrestricted table CRUD or arbitrary HTTP forwarding. Every domain action in Sections 10–16 maps to a concrete handler or discriminated command with dedicated validation and test.


# 22. Required API catalogue C — cross-service routes and typed actions

Implement actual signed receivers in each source service and corresponding client; reconcile existing contracts, do not assume proposed paths are already registered. Paths below illustrate required method/path families. Use existing equivalents with full contract evidence. No cross-service database queries.

| Owner of route | Required contract |
|---|---|
| PM internal | GET /internal/v1/mandates/by-assignment/{id}; POST /internal/v1/accounts/{id}/status (existing); GET /internal/v1/manager-directory; GET /internal/v1/manager-profiles/{id}; POST /internal/v1/manager-quotes; GET /internal/v1/manager-quotes/{id}; POST /internal/v1/manager-appointments; GET /internal/v1/manager-appointments/{id}; POST /internal/v1/manager-agreements/{id}/accept; GET /internal/v1/manager-agreements/{id}; GET /internal/v1/manager-staff-authorizations/{id} |
| Owner public | GET /api/v1/owner/managers/search; GET /managers/{id}; POST /manager-quotes; GET /manager-quotes/{id}; POST /manager-appointments; GET /manager-appointments/{id}; POST /manager-agreements/{id}/accept; POST /manager-agreements/{id}/amend; POST /manager-agreements/{id}/terminate (relative Owner prefix after first route) |
| Business public | Equivalent `/api/v1/business/managers/search`, manager detail, quote, appointment, agreement acceptance/amend/terminate; Business org RBAC and approvals |
| Both source internals | Signed scope-validation/readback, source assignment activation/status, live assignment authorization, typed delegated read/command, command readback, source approval create/read, report/incident refs, grant/revoke. Use exact source prefix and service caller allowlist. |
| Marketplace | Public-safe manager profile/search projection, listing assigned-manager summary, relationship review/report; signed projection readback. Keep customer identity and listing authority unchanged. |
| Other owning services | Verification case/credentials, Media upload/access, Notification request/status, Payment fee-policy/collection/readback, Admin case/review, Artisan and Professional search/assignment/readback; extend existing contracts rather than duplicate. |

## Typed delegated action registry (minimum)

LISTING_CREATE/EDIT/PUBLISH/PAUSE/AVAILABILITY_CONFIRM; VIEWING_CREATE/CONFIRM/RESCHEDULE/CANCEL/ATTEND/COMPLETE; APPLICATION_REVIEW/RECOMMEND/DECIDE; AGREEMENT_PREPARE/SIGN; TENANCY_MOVE_IN/RENEW/NOTICE/MOVE_OUT; MAINTENANCE_CREATE/QUOTE_REQUEST/QUOTE_RECOMMEND/APPROVE/ASSIGN/CHANGE_ORDER/COMPLETE/REWORK; PROFESSIONAL_REQUEST/DATA_ROOM_GRANT/REVOKE; COMMERCIAL_INSPECT/FIT_OUT/SERVICE_CHARGE/RENEWAL; LAND_INSPECT/ISSUE_REPORT; SALE_OFFER/CONDITION/HANDOVER; SHORTLET_RATE/BOOKING_CHANGE/CHECK_IN/CHECK_OUT/TURNOVER; HOTEL_ROOM_ASSIGN/ROOM_STATUS/GUEST_REQUEST/FOLIO_RECOMMEND/NIGHT_AUDIT_ACTION; ACCESS_ISSUE/REVOKE/KEY_TRANSFER; INSURANCE_INCIDENT/CLAIM_EVIDENCE; OWNER_APPROVAL_REQUEST; REPORT_SUBMIT. For every action define source capability, required fields, allowed state, MFA/approval, amount rule, response/version, idempotency and actual source handler test. Unsupported source category must reject explicitly, never simulate success.


# 23. Event contracts and workers

Preserve existing published types: `property_manager.account.registered.v1`, `property_manager.mandate.updated.v1`, `property_manager.action.recorded.v1`, `manager.mandate.responded.v1`, `manager.activity.recorded.v1`. Existing consumers include Business `manager.assignment.updated.v1` and Owner `manager.assignment.created/updated/revoked.v1`. Keep compatibility and source identity. Do not overload an existing event with new incompatible required fields; use v2 or new family with migration strategy when necessary.

| New logical event family (v1) | Producer / consumer purpose |
|---|---|
| property_manager.profile.published / withdrawn / verification.changed | PM → Marketplace / Owner / Business safe discovery and eligibility |
| property_manager.catalogue.published / price_book.updated | PM → discovery projection; immutable version readback |
| property_manager.quote.locked / expired | PM → requesting source; no financial settlement claim |
| property_manager.appointment.updated / agreement.updated | PM → source owner activation and signed terms reconciliation |
| property_manager.staff.scope.changed / capacity.changed | PM → source grant revalidation and capacity readback |
| property_manager.task.updated / inspection.completed / incident.reported | PM → source owner; authorized evidence and status |
| property_manager.approval.requested / report.ready / handover.updated | PM → source/Notification; action and reporting |
| property_manager.fee.obligation.created / fee.status.changed | PM → Payment request reference and owner-facing projection; Payment truth only |
| property_manager.access.custody.changed / context.updated | PM → source owner/communication readback |
| property_manager.performance.updated / complaint.updated / account.restricted | PM → Marketplace/Admin/source; moderated public fields only |

Every event uses standard UUIDv7 envelope, producer, aggregate type/id, occurred_at, trace and actor context; payload includes source identity, assignment/version, scope as applicable. Transactional outbox, at-least-once, atomic `processed_events`, stale-version ignore, poison quarantine and replay. Inspect NATS stream definitions: previous fixes added `manager.mandate.>` and `manager.activity.>` to PM stream; avoid subject overlaps with Owner/Business. Payment canonical stream is `finance`, professional `professional`. Add explicit schemas under `contracts/events/property-managers/` and actual registry/generator coverage; update consumer allowlists and ACL templates, not fake event counts.

| Worker | Responsibility |
|---|---|
| Outbox relay / upstream consumers | Durable events, source projection, broker recovery |
| Verification/profile expiry | Restrict discovery and new appointments; alert/revalidate |
| Quote/appointment/capacity expiry | Release reservation and stale quotes, no authority granted |
| Mandate/staff/access expiry | Revoke/deny, handover and CF Meet revocation reconciliation |
| Delegated command reconciliation | Pending readback, idempotent retries, unknown outcomes |
| Task/inspection/SLA scheduler | Recurrence, deadline, escalation and workload |
| Billing/Payment reconciliation | Stable fee period keys, verified status, adjustment/refund |
| Reports/performance/privacy | Snapshot/report generation, retention/legal holds, handover |

All workers use bounded leases/fencing, metrics, retry/backoff, dead-letter/replay and graceful shutdown. Test actual registration and execution under multiple replicas.


# 24. State machines, permissions and financial limits

| Aggregate | Required state rules |
|---|---|
| Profile / price book | DRAFT → REVIEW/PUBLISHED → PAUSED/RETIRED; versions immutable after publish |
| Verification projection | PENDING → VERIFIED/REJECTED/EXPIRED/REVOKED; source evidence only |
| Quote | LOCKED → ACCEPTED/EXPIRED/CANCELLED; no amount mutation |
| Appointment | REQUESTED → ACCEPTED/PENDING_SIGNATURE → PENDING_AUTHORITY → ACTIVE; decline/expiry/cancel side states |
| Source mandate | PROPOSED/ACCEPTED/ACTIVE → SUSPENDED/EXPIRING → REVOKED/EXPIRED/TERMINATED; source owns transition |
| Agreement amendment | DRAFT → QUOTED → ACCEPTED_BY_PARTIES → PENDING_SOURCE → EFFECTIVE; reject/expire side states |
| Staff assignment | INVITED → ACTIVE → SUSPENDED/REVOKED; owner scope intersection |
| Delegated command | RECEIVED → AUTHORIZED/PENDING_SOURCE → COMMITTED / DENIED / CONFLICT / UNKNOWN_PENDING_READBACK; no fabricated commit |
| Fee | DUE → PAYMENT_PENDING → VERIFIED/SETTLED or FAILED/DISPUTED/REVERSED; Payment truth |
| Handover | OPEN → ITEMS_PENDING → REVIEW → COMPLETE; operational mandate already disabled |

## High-risk permission matrix

| Action | Minimum control |
|---|---|
| Change PM package fee | PM catalogue author role; publish immutable version; cannot affect accepted agreement |
| Accept/renew/amend mandate | Owner verified resource scope and explicit agreement; manager accepts exact quote; MFA when required |
| Add firm staff or privileged role | Firm admin, membership and MFA; no self-escalation; source binding |
| Approve expense/quote | Source mandate capability + exact accepted amount/currency + remaining cap; independent owner above limit |
| Refund/fee allocation | Payment policy and verified beneficiary; Admin/owner approval where required |
| Sale/lease/agreement signature | Explicit legal authority and source approval/MFA; title/payout reserved |
| Key/access issuance | Time/purpose bound source grant; emergency reason and audit |
| View sensitive document | Source purpose and current mandate; Media time-limited grant |
| Revoke/terminate | Owner source authority; immediate denial; controlled handover and pending readback |
| Restrict/resolve dispute | Admin review/appeal; financial result only from Payment |

Use typed permission enums, resource and time scope, per-action limits and cumulative caps; reserve budget atomically at source. Bind every approval to digest of exact action, amount/currency, resource, actor and version. Prevent TOCTOU (revocation/approval expiry versus commit). Do not rely on cached role arrays for critical source actions. Record denied attempts without private secrets. All state-changing APIs return version, status, authoritative refs and reason codes. Use standard errors: forbidden/invalid scope, stale version, quote expired, capacity exhausted, approval required, source unavailable, dependency pending; stable machine codes and safe retry hints.


# 25. Primary user journeys and process certification (V5 §25)

Every journey must have named tests, actual assertions and test level. Use real service binaries, gateway, separate disposable PostgreSQL DBs, NATS JetStream, source auth and controlled external doubles. Existing tests must still pass: `TestCrossServiceCertificationFlows`, `TestOwnerConsumedFamiliesLiveAcrossRealProducers`, `TestCrossServiceTenantIsolationAndConcurrentInventory`, `TestAdminFinancialPolicyAuthoringAcrossServices` and platform/Owner regressions. Add PM-specific real-process suites rather than replacing old coverage.

| ID | Journey and acceptance |
|---|---|
| J01 | Independent PM registration → Verification → published profile/price book → search in Owner/Business/Marketplace |
| J02 | Company KYB → branches/staff/role → price catalogue → scoped staff invitation, replacement and capacity |
| J03 | Owner selects 1 unit → locked fee → request → manager accepts → digital agreement → active Owner mandate |
| J04 | Business selects multiple properties/units → volume/bundle quote → approved agreement → source assignments |
| J05 | Price book changes during request, expired quote, concurrent acceptance, capacity exhaustion; no hidden repricing |
| J06 | Add/remove units → amendment quote → both parties accept → source permission change → new effective billing |
| J07 | Owner/Business delegated listing → Marketplace projection → viewing slot/attendance → tenant application recommendation |
| J08 | Rental agreement/renewal/notice/move-out → Payment rent/deposit readback → owner report |
| J09 | Physical inspection + Media evidence + emergency incident + offline receipt/replay/conflict |
| J10 | Maintenance request → Artisan quotes → owner approval → work/access/evidence → completion/warranty → Payment readback |
| J11 | Commercial fit-out/service charge and land inspection → professional appointment → scoped evidence |
| J12 | Sale offer/condition/professional/data-room → closing/handover; no unapproved sale or title change |
| J13 | Owner short-let booking/guest/access/turnover → verified damage incident/report |
| J14 | Business hotel room/reservation/guest service/housekeeping/folio recommendation/night audit → source report |
| J15 | Admin Payment policy authoring → PM fee obligation → verified collection/fee allocation/payout readback → invoice/statement/refund |
| J16 | Report deadline, owner approval/comment, verified review and Admin complaint/appeal → restricted/reinstated profile |
| J17 | CF Meet context and participant grant/revoke (contract if external access absent); real Notification delivery capture |
| J18 | Key custody → time-limited grant → expiry/revoke → compromised key incident; actual physical provider activation deferred |
| J19 | Insurance coverage ref → incident/evidence → claim request/readback pending or verified; no fabricated settlement |
| J20 | Owner revokes mandate while PM command in flight → source rejects unauthorized commit; employee removed → no access |
| J21 | Termination → handover keys/docs/tasks/balances → closure and privacy/legal-hold preservation |
| J22 | Duplicate/out-of-order event, poison input, wrong issuer/tenant, broker outage, Payment/source outage and worker restart |

J01–J16, J18–J22 must demonstrate actual internal paths with real processes where multiple services participate. Provider-only contracts may use doubles; explicitly label boundary. J17 CF Meet live activation may remain pending. Test both source domains where capability applies; a Business-only workflow is not Owner coverage. Do not report process certification for a handler test alone.


# 26. Security, resilience, observability and API handoff

## Mandatory engineering controls

- Domain JWT issuer/subject/audience validation, gateway-signed forwarding, service caller allowlist, actor and source organisation propagated. Never trust client-set actor/tenant headers. Public discovery rate limits, strict safe projection; no internal route on edge. Current session/account/verification checks on privileged actions.
- OWASP-style authorization negative tests: foreign owner, other company/staff, wrong mandate, wrong source/aggregate, stale version, revoked grant, forged producer and duplicate request. Enforce MFA, scoped approvals, budget/amount limits, data minimization and immutable audit. No raw credentials, keys, provider secrets, guest identity files or chat bodies in logs/Postman.
- Network calls outside DB transaction wherever possible, transactional local intent + outbox, stable request key, bounded timeouts, retries with jitter and reconciliation. Unknown result never equals success. Leases/fencing, unique constraints and optimistic versions protect concurrency. Broker outage only degrades affected async paths; current authority still enforced. Offline cannot perform high-risk commands without live validation.
- Health/readiness/version, worker readiness and lag, graceful SIGTERM, structured trace/request IDs, outbox lag, projection freshness, denied authorization, quote expiry, capacity exhaustion, failed delivery, fee reconciliation, overdue handovers. Do not expose PII in metrics. Add bounded queries/indexes and load tests for search, 100+ unit quote, dashboard and concurrent last-capacity acceptance. Record measured results; no arbitrary unsupported throughput claim.

## Contract and handoff

Update `scripts/contracts/generate_domain_services.py` to cover all new PM route registrations and events (adjust scanner if layout changes). Update `contracts/public/openapi/property-manager.yaml`, `contracts/internal/openapi/property-manager-service-domain.yaml`, any changed Owner/Business/Marketplace/Payment/Verification/Media/Notification/Artisan/Professional/Admin contracts and official `postman/CosmicForge_RealEstate.postman_collection.json`.

Postman folder `04 Property Manager`: 00 Auth & Security; 01 Profile & Verification; 02 Firms & Staff; 03 Directory; 04 Packages & Pricing; 05 Appointments & Agreements; 06 Mandates & Permissions; 07 Portfolio & Dashboard; 08 Tasks & Fieldwork; 09 Listings & Viewings; 10 Tenants & Agreements; 11 Maintenance & Providers; 12 Commercial & Land; 13 Sales & Professionals; 14 Short-let & Hotel; 15 Reports & Approvals; 16 Fees & Payouts; 17 Performance & Disputes; 18 Communication; 19 Access & Insurance; 20 Offline & Handover; 21 Privacy & Closure; `_Internal`, `_Webhooks`, `_Admin` separated. Update connected source folders. Route method/path parity, schemas, request examples, errors, auth and representative tests; create responses capture IDs into variables. No real credentials. Backend only; no app/UI changes.


# 27. Workstreams, closure and execution (V5 §§26–27)

| Workstream | Scope and acceptance |
|---|---|
| PM-01 | Baseline and account/security/verification; J01–02 |
| PM-02 | Manager firms, staff, scoped authority and capacity; J02/J20 |
| PM-03 | Public profile, catalogue, pricing, discovery; J01/J03–05 |
| PM-04 | In-app priced appointments, agreements, amendments and source binding; J03–06 |
| PM-05 | Complete dual-source delegation and source commands; J07–14/J20 |
| PM-06 | Portfolio/dashboard, tasks, inspection, physical oversight/offline; J09/J21 |
| PM-07 | Listing/viewing/tenant lifecycle; J07–08 |
| PM-08 | Artisan coordination, commercial, land, sales and professional; J10–12 |
| PM-09 | Short-let and hotel/resort; J13–14 |
| PM-10 | Owner approvals, reports, performance and trust; J16 |
| PM-11 | Fees/invoices/Payment/Admin policy and reconciliation; J15 |
| PM-12 | Communications, access, protection, privacy and handover; J17–22 |
| PM-13 | Contract/API/event/worker and migration closure; all integration gates |
| PM-14 | Full regression, real-process certification, images and final evidence |

## Execution order (full autonomy)

Fetch latest staging, map all requirements and current code, and preserve prior certification. Implement account/firm/capacity and catalogue/quote first, then Owner and Business appointment/mandate integration. Implement source authorization and delegated action registry before exposing operational endpoints. Implement fieldwork, all property categories and execution integrations, then finance, reports, communications, safety/access/closure. Complete missing receiving services in the same pass. Build actual E2E harness in parallel with implementation and rerun all prior cross-service tests. Repair CI, commit on staging, verify final SHA and report. Do not ask for routine approval or stop after an audit; continue independent work if external credentials are unavailable.

## Final decision rules

`PROPERTY_MANAGER_BACKEND_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING` only if every mandatory internal requirement and required owning-service contract is implemented, the actual tests pass, exact-SHA CI and image evidence are recorded, and no known internal blockers remain. Otherwise report `PROPERTY_MANAGER_BACKEND_PARTIAL — INTERNAL_BLOCKERS_REMAIN` with exact requirement, reason, owner, evidence and next action. A count of routes, tables or green CI alone is not a completion verdict. No live deployment proof is claimed. Full Business and Individual Owner prior certification must remain intact; changes in other services must not be represented as full standalone product certification for those domains.


# Annex A. Feature-to-backend acceptance matrix

This matrix traces all original V5 sections. Each row requires source/handler/schema/event/test evidence in the final machine-readable matrix; the implementation agent must expand to individual feature bullets and document equivalent implementations. The pricing decision supersedes original manager-fee proposals/negotiation only, not negotiation of sale offers or the ability to clarify requested service scope.

| V5 section | Implementation reference | Acceptance |
|---|---|---|
| 1 Role boundary | §§2,8,24 | Owner source grant, deny revoked/unauthorized actions |
| 2 Registration/security | §4 | J01–02, MFA, verified expiry |
| 3 Public profile/Marketplace | §§4–7,17 | J01, verified search and published fee |
| 4 Appointment/agreement | §§5–7 | J03–06, no negotiation, exact price |
| 5 Permissions/spend | §§8,24 | J10/J20, source budget/approval |
| 6 Multi-client/geography | §§5,8–9 | J02/J04, isolation and workload |
| 7 Dashboard | §9 | Scoped projections, freshness and actions |
| 8 Listing/viewing | §10 | J07, source/Marketplace commit |
| 9 Tenant lifecycle | §10 | J08, source and Payment authority |
| 10 Physical oversight | §11,16 | J09/J18, custody/evidence |
| 11 Maintenance | §11 | J10, quotes/approval/warranty |
| 12 Commercial/land | §12 | J11, source/professional |
| 13 Sale/professional | §12 | J12, conditions/grants |
| 14 Short-let | §13 | J13, canonical source inventory |
| 15 Hotel/resort | §13 | J14, canonical Business PMS |
| 16 Owner reports/approvals | §14 | J16/J21, scoped exact approval |
| 17 Fees/invoices/payout | §§5–6,15 | J15, actual Payment policy/collection |
| 18 Company staff/branches | §9 | J02/J20, staff scope intersection |
| 19 Performance/ratings | §14 | Verified ratings, KPIs and appeal |
| 20 Communication | §16 | J17, CF Meet authority/notification |
| 21 Privacy/safety/fraud | §§16,24,26 | J16/J20–22, Admin/retention |
| 22 Offline/accessibility/closure | §16 | J09/J21, replay and handover |
| 23 Insurance | §16 | J19, evidence and partner boundary |
| 24 Smart access | §16 | J18/J20, grant and key revocation |
| 25 User journeys | §25 | J01–22 executed and classified |
| 26 Ecosystem | §§17–18 | All required counterpart contracts |
| 27 Product closure | §27, Annex B | Final repository certification |


# Annex B. CI, migration, certification and delivery requirements

## Gates (all mandatory)

| Gate | Proof |
|---|---|
| Go quality | gofmt, vet, staticcheck, module tidy/consistency and architecture checks |
| Database | Goose empty→head, populated 00003→head and each changed source migration; safe repeat, SQLC diff, runtime grants, data/immutable history |
| Identity/RBAC | MFA, session revocation, verified role/company, tenant isolation and source scope |
| Pricing/appointment | Exact amount, tiers/bundles, locked snapshot, expiry, amendment, capacity concurrency |
| Source/finance | Source action authority, approval limits, Payment policy/settlement/readback and refunds |
| Events/workers | Real JetStream, outbox, producer ACL, dedupe, leases, poison, restart, recovery |
| Contracts | OpenAPI valid, events schema, Postman parity for every changed route; examples and error schema |
| Security | Gitleaks, govulncheck, Trivy; no suppressed real vulnerabilities |
| Images | Non-root/distroless where current standard, health/readiness/version/SIGTERM, immutable digests |
| E2E | J01–22 within scope, real processes, prior platform/Business/Owner regressions; no required test skipped |

All five GitHub workflows (Backend, Architecture structure, Contracts, Security, Images) must be green on the actual final pushed staging SHA. Record each run URL, jobs/results, exact immutable image digest and tested SHA. CI local environment limitations are explicit; run Linux real-process harness in CI as needed. No claim of a new test execution in this specification. Do not replace failed assertions with permissive mocks. Resolve real issues rather than silently ignore them. If final report commit changes SHA, verify its own workflows or clearly distinguish code SHA from evidence-only commit; never cite an old image as current deployment input.

## Deliverables

Create `docs/specifications/CosmicForge_Property_Manager_Full_Backend_Implementation_Spec_v1.0.md` from the agreed scope. Create `docs/implementation/property-manager-final-backend-certification.md`, `property-manager-requirements-matrix.md` plus machine-readable JSON, `property-manager-database-catalogue.md`, `property-manager-cross-service-certification.md`, `property-manager-pricing-and-agreements.md`, `property-manager-api-event-worker-inventory.md`, `property-manager-staging-readiness.md`. Update source service compatibility matrices, OpenAPI/Postman, event catalogues, architecture and historical closure references without erasing prior evidence.

Final report: start/final SHA; commit list; service-by-service changes; actual database/migration/table counts; API route counts; event and worker inventory; all PM-01–14 and V5 §§1–27 rows; pricing examples/test evidence; exact source integrations; test totals/skips and process level; workflow URLs/digests; limitations; deferred activation; truthful final verdict. Required matrix columns: requirement ID, source section, business behavior, owning service, code, table/equivalence, API, event, worker, security, named test, test level, status, dependency. No mandatory internal row may remain open for complete verdict.


# Annex C. Activation boundary and source register

## Deferred live activation (not excuses for missing internal code)

Live staging/production deployment, VPS access/configuration, staging secrets, actual database provisioning and backup/restore/rollback proof; live payment rails and production Verification; CF Meet Platform Access credential/service principal/account principal provisioning; production notification delivery channels; physical smart-device certification; external maps, qualified e-signature, insurers, tax/FX and model provider activation where applicable. Business optional OTAs remain its own connector activation. All required local behavior, signed contracts, policy gates, pending/readback and provider-independent tests must exist. No deployment or live credential creation during this assignment.

Before a future release, operator must provision PM and changed service migrations, runtime grants, service keys/audience/caller policies, NATS stream and durable permissions, gateway routes, compatible image digest, provider config and verified backup. Perform staging smoke for actual manager registration, pricing, agreement, delegated source operations, fee reconciliation, revocation and rollback/forward-fix. Do not promote main until authorised live certification.

## Source register and audit limitations

- User-supplied `04_Property_Manager_Product_Feature_Document(2).docx`, Corporate Product Feature Document V5.0 (22 July 2026), pp. 1–11, Sections 1–27. Source requirements preserved except explicitly superseded fee negotiation.
- User's 27 November 2026 product direction: published manager fees per unit and flexible multiple-unit/portfolio pricing; every relationship activity in-app. Volume modes, immutable quote lifecycle, exact amount rules and backend contracts are engineering design decisions in this specification, not pre-existing product implementation or mandated prices.
- Repository pinned audit: https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/tree/b79a7d8daf7f2738093d6f35a43f799d4a5a0acf
- `services/property-manager-service/` migrations 00001–00003, usecases/mandates.go and owner.go, API/worker entrypoints; `contracts/public/openapi/property-manager.yaml`, internal PM contract; `docs/architecture/{FINAL_ARCHITECTURE,AUTHENTICATION_MODEL,ID_AND_REFERENCE_STANDARD,INTERNAL_API_RULES,BUILD_ORDER}.md`; Gateway routes, shared domainkit, other internal/public contracts, Owner delegation usecase and contract generator.
- `docs/implementation/REAL_ESTATE_FINAL_INTERNAL_BACKEND_CERTIFICATION.md` and `real-estate-final-cross-service-certification.md`; `tests/e2e/` inventory. Baseline prior reports certify narrow PM connections, not the whole product. Some Business contract content was too large to retrieve directly in the connector; Business source contract evidence was taken from PM call sites, repository tree and certification reports. Agent must inspect full local Business API and exact capabilities before edits. No competitor benchmark or current provider legal-policy verification was commissioned in this assignment; no unsupported parity claims.

**Final directive:** Implement all specified PM backend features and the required receiving/producing changes in every affected service. Work continuously and autonomously on staging. Preserve existing authorities and prior certification. Complete actual process-level verification; only external activation and live deployment may remain. No frontend, main, VPS or production changes.
