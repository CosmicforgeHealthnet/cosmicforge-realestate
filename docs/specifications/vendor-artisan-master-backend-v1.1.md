# COSMICFORGE REAL ESTATE

# 05 — Vendor & Artisan Service

## Final Master Product & 360° Backend Implementation Specification

**V1.1 | 9 December 2026 | Engineering baseline | Staging only | Backend only**

Supersedes CosmicForge Vendor Service V1.0 (8 December 2026) and 05_Artisan_and_Property_Service_Provider_Product_Feature_Document V5.0 (22 July 2026). Preserves the original 21-section Artisan scope, all non-conflicting commerce features from V1.0, and the final user-approved dual-role architecture. This specification is a target, not a claim of implementation. No repository write, deployment or provider activation was performed during the audit.

**Repository:** CosmicforgeHealthnet/cosmicforge-realestate. Audited staging SHA: ca288446a4edaacb7d19b73d7130635f25cc4bb2; tree 8d95d44c07bd77014964ab67597643958d435e81 (3,413 entries, untruncated). Branch rechecked 9 December 2026. Latest head remains 4 December 2026 docs/deployment-plan commit. Four CI workflows green; Backend red (Owner registration 404). See Annex B for exact routes, source inventory, CI links and limits.

**Deliverables in this package:** this specification in Word and Markdown, CosmicForge_Vendor_Artisan_Master_Backend_Spec_v1.1_Catalogue_Seed.json (802 Vendor and 287 Artisan canonical leaf types; 23 navigation cross-links; all 17 departments/122 categories), CosmicForge_Vendor_Artisan_Master_Backend_Spec_v1.1_Requirements_Matrix.json (428 starting requirement groups and 43 journey rows). The JSONs are code-ready inputs to validate and adapt, not production-approved policy or implemented code.

## Binding product decisions

- One provider application, one authentication authority, one deployable backend and one service-owned database. Replace Artisan, not add another service. Seven user domains + four shared services + gateway = 12 deployables, 11 databases.
- Two business roles: VENDOR = products/e-commerce, manufacturing, supply, equipment sale/rental; ARTISAN = manpower, trade work, installation, repairs, cleaning, maintenance, property services. BOTH is only an onboarding choice creating two grants.
- Role selection first after common email OTP, then Individual or Business. Six paths; Business CAC/KYB and Individual proof, role/category requirements independently verified. Staff join via invitation. Add role or category later; no new account. Separate Vendor and Artisan dashboards; All only for dual-role authorized overview.
- Principal contractors, general construction tender/contracts and overall construction project execution belong to Professional Services. Owner/Business owns property/development master and budget; PM delegates, Payment moves money, independent inspectors remain separate. Provider supplies materials/equipment and assigned trade work only.
- Full backend/cross-service counterpart work required now. No full unrelated Professional/Customer/Admin product expansion, frontend, production, VPS changes or external repository edits. Integrate every counterpart required for these journeys; no fake live claims.

## How the agent must execute

Use sections 01–56 sequentially as executable work packages. Before editing each section: inspect current repository, derive exact schema/route DTO and permissions using existing conventions, and update the requirement matrix. Implement owning service and required receiver/source changes together; run focused tests locally and proceed without waiting on GitHub between work packages. Later cross-service sections are closure checks, not permission to delay required counterpart APIs. Where a design name differs from established repository contract, document tested equivalence rather than adding duplicate authority. No unresolved internal feature may be called done. New proposed route names below are relative to P=/api/v1/vendor-artisan unless explicitly other prefix; a suffix after a resource applies to that resource. Methods listed CRUD mean specific create/read/list/update and governed retire only; no unrestricted deletion or generic state edits. Use Annex C for common contract, state and data rules. All sections require public/internal OpenAPI and Postman parity, named tests and evidence. Actual third-party activation and commercial rate decisions separately registered.

## Section index

01. Baseline, migration and monorepo ownership

02. Universal authentication and account lifecycle

03. Role-first onboarding: Vendor, Artisan or Both

04. Individual and business legal verification

05. Role activation, category expansion and withdrawal

06. Company employees, branches, teams and authorization

07. Taxonomy, category schemas and seed import

08. Admin taxonomy, listing rules and moderation

09. Role-specific profiles, storefront and discovery

10. Vendor product listings, variants, conditions and dynamic forms

11. Vendor pricing, wholesale tiers, promotions and price locks

12. Vendor inventory, lot and reservation ledger

13. Vendor locations, warehouse operations and collection

14. Vendor procurement, RFQ, suppliers and contract supply

15. Vendor manufacturing and made-to-order products

16. Vendor equipment sales and rental

17. Vendor orders, cart commitments and multi-vendor checkout

18. Vendor fulfilment, delivery, pickup and carrier integration

19. Vendor returns, replacements and refund authorization

20. Vendor product warranties, recalls and claims

21. Vendor physical POS and offline commercial sales

22. Vendor commercial CRM and supplier relationships

23. Artisan trades, profiles and service offerings

24. Artisan discovery, job invitations, requests and triage

25. Artisan quotations, service pricing and change orders

26. Artisan scheduling, access, attendance and field permissions

27. Artisan execution, evidence, completion and rework

28. Artisan emergency and urgent repairs

29. Artisan recurring contracts and preventive services

30. Artisan asset servicing, workmanship warranties and claims

31. Artisan manpower, skilled crews and service agencies

32. Project-linked material procurement and trade work packages

33. Combined goods-and-services packages and checkout

34. Separate Vendor, Artisan and All dashboards

35. Commercial invoicing, expenses and financial read models

36. Payment integration and financial lifecycle

37. Configurable fees, subscriptions and Admin financial policies

38. Reviews, reputation, fraud and product authenticity

39. Insurance, incident protection and claims

40. Communications, alerts and context access

41. Safety, privacy, offline field use and account closure

42. Analytics, reporting and optional AI

43. Individual Owner — buyer authority and maintenance regression

44. Business Operations — corporate procurement and governed work

45. Property Manager — delegated supplier and Artisan access

46. Professional Services — construction boundary and required counterpart

47. Marketplace / Customer — complete demand-side counterparts

48. Verification Service — proof, category and role eligibility

49. Media & Document Service — evidence and access isolation

50. Notification Service — recipient scopes, templates and delivery

51. Admin — full Provider governance and case enforcement

52. Gateway, shared packages, contracts and repository restructure

53. Events, workers, reconciliation and operational resilience

54. Database design, state machines, security and migration integrity

55. End-to-end certification and cross-service acceptance

56. Final staging closure, deployment readiness and handoff

# Part I — Shared foundation, role onboarding and taxonomy

## 01 | Baseline, migration and monorepo ownership

**Owner / counterparts:** Provider + gateway + all consumers. **Dependencies:** None.

- VA01-01: Fetch staging and compare with audited SHA; preserve original Artisan accounts, IDs, 4 migrations, 23 public and 3 internal operations, 6 events and original behavior. Record existing test failure, reproduce root cause and fix without weakening gates. Inspect untracked/local changes before edit.

- VA01-02: Target logical and repository component vendor-artisan-service, replacing artisan-service, not adding another deployable. apps/artisan -> apps/vendor-artisan only for backend-related metadata; marketplace remains actual Customer directory. One service database (keep physical artisan_db through compatible migration; rename only via approved cutover with rollback). One runtime API/worker/migrate. No central identity or second monetary ledger.

- VA01-03: First expand current runtime additively; migrate existing account to an Individual Artisan workspace by default only when source proves individual status, preserve legacy provider/account IDs and credential expiry; ambiguous legal/entity records enter review. No automatic Vendor grant. Maintain password migration and old tokens safely; only new issuer when consumers and keys upgraded; legacy domain remains canonical until proven migration.

- VA01-04: Audit all references to ArtisanService, DomainArtisan, artisan_db, ARTISAN_SERVICE_URL, event stream/subject, go.work, Go module imports, Docker builds, NATS ACLs, contract generators, Postman, CI, tests/e2e, service env, deployment and architecture docs. One writer; no dual-write database, no second service. Legacy routes delegate to same authority; map stable IDs and retain event ordering.

**VA01-D — Data and invariants.** Existing 15 tables preserved; additive migration registry, identity/workspace legacy mapping, migration audit and alias registry. Unique (legacy_domain, legacy_id); FK inside provider DB; no cross-DB joins.

**VA01-A — Implement API and contracts.** Preserve /api/v1/artisan/* and three /internal/v1 legacy routes (Annex B). New canonical prefix P=/api/v1/vendor-artisan. GET P/me returns active workspace, available role grants and compatibility references. Do not mount new internal routes at edge.

**VA01-E — Events and workers.** Preserve six old event schemas and two durable consumers. Backfill resumable with checkpoint, count/digest verification, no fabricated events; no double event emission. Document old/new subject handling.

**VA01-T — Acceptance gate.** Populated 00004 -> head migration preserves row IDs, version, job/quote/warranty links, credentials, legacy account access. Test same request through alias/canonical route, same idempotency outcome, old consumer replay. Build all modules/images with exactly 12 deployables. J01, J02, J39.

**V1.0 crosswalk:** 48, 50.

## 02 | Universal authentication and account lifecycle

**Owner / counterparts:** Provider + Gateway + Notification. **Dependencies:** 01.

- VA02-01: OTP request/verify with non-enumerating responses, rate limits, hashed expiring single-use codes, attempts, replay and resend protection; session refresh rotation/reuse revocation, device/session list, logout/all, security events, email change with old/new proof and recovery/manual escalation. Step-up for financial destination changes, staff authority, high-risk approvals and sensitive data.

- VA02-02: Use common email OTP registration/login for Vendor and Artisan, not role-specific login. OTP challenge -> verified account -> onboarding/last authorized workspace. Existing account returns same identity. Existing password login stays transitional only, with verified email migration/recovery and no enumeration.

- VA02-03: Session policy aligns with repo domain JWT (Ed25519, common audience, default 15 min access, rotating hashed refresh; use existing PM passwordless patterns). Tokens convey identity, not irrevocable role permissions; verify current membership/capability on writes. Email change proves old/new addresses or governed recovery; no automatic cross-domain email identity linking.

**VA02-D — Data and invariants.** accounts (normalized email unique, status, version); otp_challenges (digest, purpose, expiry, attempts, consumed_at); sessions, refresh families, devices, security_events; existing account mappings. No plaintext OTP/logging.

**VA02-A — Implement API and contracts.** POST P/auth/otp/request {email,purpose}; POST P/auth/otp/verify {challenge_id,code}; POST /auth/refresh, /logout, /logout-all; GET /auth/sessions; DELETE /auth/sessions/{id}; POST /auth/step-up/request, /verify; POST /auth/email-change, /recovery; GET /me. Paths relative to P except legacy.

**VA02-E — Events and workers.** account.registered, session.revoked, security.alert (candidate v1 families); OTP cleanup, session expiry, notification retry, audit. Never publish raw codes to domain events.

**VA02-T — Acceptance gate.** Duplicate email concurrent signup produces one account; unknown/existing email response indistinguishable; replay, brute force, expired OTP, stolen refresh, revoked role and invalid issuer denied. Existing Artisan password/OTP migration and no new account on same verified email. J02, J03.

**V1.0 crosswalk:** 02, 04.

## 03 | Role-first onboarding: Vendor, Artisan or Both

**Owner / counterparts:** Provider. **Dependencies:** 02.

- VA03-01: First-time identity chooses VENDOR (commerce, goods, manufacturing, equipment sale/rental), ARTISAN (manpower, installation, cleaning, repairs, maintenance), or BOTH (two role applications, not a third role). Return explanatory labels and onboarding requirements for each choice. Then choose INDIVIDUAL or BUSINESS, exactly six onboarding paths. Employee invitation bypasses independent provider onboarding; accept invitation after identity verification.

- VA03-02: Create or resume a legal workspace; then dedicated Vendor and/or Artisan flow, independent progress. Vendor selects merchant models (retail/wholesale/distributor/manufacturer/importer/supplier/rental), product departments and permitted listing modes. Artisan selects service categories/trades, skills, regions, capacity and availability. BOTH runs both onboarding paths with shared identity/legal evidence. Role may become active independently when its own conditions plus common conditions satisfied.

- VA03-03: User may save draft, return to onboarding, view missing documents, rejected requirements, appeals and resubmit. No accidental publishing, sales, bookings or access while pending. Initial selection is requested capability, never automatic approval. Explicitly activate new role later using same account/workspace.

**VA03-D — Data and invariants.** workspaces, onboarding_flows, role_applications, onboarding_steps, role_category_requests, evidence_links. Unique (workspace,role) active application; no BOTH enum in authorization.

**VA03-A — Implement API and contracts.** GET P/onboarding/options; POST /onboarding {roles:[VENDOR,ARTISAN],legal_type:INDIVIDUAL|BUSINESS}; GET /onboarding/{id}; PUT /onboarding/{id}/role-details/{role}; POST /onboarding/{id}/submit; GET /workspaces/{id}/onboarding. Return separate role state/checklists, safe next_actions.

**VA03-E — Events and workers.** onboarding.started/submitted, role.application.submitted, role.state.changed; checklist recalculation from Verification state and category schema version.

**VA03-T — Acceptance gate.** Six paths plus employee invitation, resume draft, one approval while other pending, duplicate submit, wrong legal type and role mismatch; BOTH has two grants and no third role; role-specific dashboard visible only when permitted. J04–J06.

**V1.0 crosswalk:** 01, 02, 03.

## 04 | Individual and business legal verification

**Owner / counterparts:** Provider + Verification + Payment + Admin. **Dependencies:** 02–03.

- VA04-01: Individuals submit applicable identity/contact/address and work/business details. Businesses submit CAC registration and registration number, registered name/address, tax ID as applicable, beneficial owners, authorized representatives, signatory authority, bank details, business licences and supporting records. Sole proprietorship/other entities require jurisdiction-specific evidence; do not assume individuals exempt from law.

- VA04-02: One personal identity may operate personal and multiple company workspaces. Company and individual financial/contract identities remain distinct. Deduplicate entity by registry/country/number with governed exception; no automatic transfer of old contracts or funds. Company invitations/representative changes require evidence and step-up.

- VA04-03: Reuse valid, scope-compatible personal/KYB evidence across role applications, not across unrelated legal entities. Role/category proof independently verified: Vendor product provenance, commercial permits, facility/equipment docs, certification and safety; Artisan qualifications, experience, references, portfolio, licences, crew credentials, insurance. Verification authoritative; no self approval.

**VA04-D — Data and invariants.** legal_parties, organisation_profiles, representatives, beneficial_owner_refs, registration_refs, verification_requirements, case_links, beneficiary_refs, expiry & attestations; encrypted sensitive fields, scoped evidence.

**VA04-A — Implement API and contracts.** POST P/workspaces; GET/PATCH /workspaces/{id}; POST /workspaces/{id}/verification-cases {requirement_key,media_ids}; GET /verification-cases/{id}; POST /verification-cases/{id}/submit, /refresh, /renew, /appeal. Existing Verification internal operations reused, no new verification authority.

**VA04-E — Events and workers.** verification case result/expiry from Verification; provider.verification.changed; expiry sweep, reconcile authoritative status, notifications. Financial destination verification through Payment.

**VA04-T — Acceptance gate.** CAC/KYB rejection, duplicate entity, invalid representative, expired licence, evidence from another org, reused valid identity, distinct personal/company contracts and balances; issuer revocation restricts both roles where common proof fails. J04–J07.

**V1.0 crosswalk:** 02, 04.

## 05 | Role activation, category expansion and withdrawal

**Owner / counterparts:** Provider + Admin + Verification. **Dependencies:** 03–04.

- VA05-01: Persist business role grants separately from user staff permissions and legal account type. A workspace can have VENDOR and ARTISAN; roles use REQUESTED, EVIDENCE_REQUIRED, UNDER_REVIEW, ACTIVE, PAUSED, SUSPENDED, EXPIRED, REJECTED, WITHDRAWING, WITHDRAWN. Category eligibility uses same lifecycle independently. No arbitrary category tags or unchecked listing.

- VA05-02: Add another role later or extend categories in existing role; only missing evidence requested. Reuse shared proof and preserve history. Suspend or withdraw one role without stopping unrelated role when common identity remains valid; stop new commitments but keep returns, active jobs, rentals, warranties, disputes and financial readback serviceable. Governed pause/renewal/appeal/reinstatement.

- VA05-03: Capability check on every publish/order/assignment and again at acceptance: workspace, role, category, membership scope, worker eligibility, source mandate, current verification, policy version. Existing accepted obligations use immutable terms with safety/revocation handling.

**VA05-D — Data and invariants.** role_grants, category_grants, eligibility_requirements, capability_versions, role_actions, restrictions; unique role and canonical category per workspace, optimistic version.

**VA05-A — Implement API and contracts.** GET P/workspaces/{id}/roles; POST /roles/applications {workspace_id,role,categories[]}; POST /roles/{id}/categories; POST /roles/{id}/pause, /withdraw, /renew; GET /capabilities?workspace_id=; admin decisions via signed internal commands only.

**VA05-E — Events and workers.** role.state.changed, category.eligibility.changed; expiry/revocation worker and reconciliation; event carries role, workspace, category, version, reason code, no sensitive proofs.

**VA05-T — Acceptance gate.** Artisan adds Vendor, Vendor adds Artisan, add category, independent rejection/expiry, category suspension blocks create and direct-ID acceptance, existing warranties survive withdrawal. J06, J07.

**V1.0 crosswalk:** 03, 04.

## 06 | Company employees, branches, teams and authorization

**Owner / counterparts:** Provider. **Dependencies:** 04–05.

- VA06-01: Multiple branches, departments, teams, warehouses, factories, approved job sites and crews; representative/signatory roles, employee invites, member lifecycle, built-in and custom scoped RBAC, approval separation, branch/job/warehouse context. Separate customer data, stock, pricing, sales, procurement, financial and admin capabilities.

- VA06-02: Worker identity, qualifications, licence/insurance, availability, service area, shift, leave, skills, deployment, attendance, time sheets, workload, supervisor performance and incidents. Verified named worker for high-risk work; no unverified worker assigned when required. Replacements and capacity checks.

- VA06-03: Staff departure revokes sessions/scopes, reassigns jobs, stock custody, keys, shifts and open approvals; audit continuity; no orphaned financial authority. Company handover, change of representative and ownership verification; manager role cannot exceed corporate authority.

- VA06-04: One company can have separate Vendor sales/warehouse staff and Artisan field workers plus shared management. Membership roles and permissions scoped by business role, legal workspace, branch, warehouse, job, category and finance action. Employees may have either/both; All requires explicit consolidated reporting permissions. Staff invitation is not a new merchant registration.

**VA06-D — Data and invariants.** branches, departments, teams, memberships, invitations, scoped_permissions, approval_rules, worker_profiles, qualification_refs, shifts, staff_exit_cases. Unique invitation token digest and scope.

**VA06-A — Implement API and contracts.** POST P/workspaces/{id}/invitations; POST /invitations/{token}/accept; GET/PATCH /memberships/{id}; POST /memberships/{id}/revoke; CRUD /branches,/teams,/permissions,/approval-rules; GET /employees; POST /employees/{id}/handover. Role-specific workforce routes later.

**VA06-E — Events and workers.** membership.changed, worker.eligibility.changed, branch.changed; invitation expiry, staff revocation and reassignment worker.

**VA06-T — Acceptance gate.** Cashier cannot payout/assign workers; Artisan supervisor cannot edit product price; multi-company switching does not leak data; revoke membership invalidates writes, access grants and assignment, while audit remains. J08.

**V1.0 crosswalk:** 33.

## 07 | Taxonomy, category schemas and seed import

**Owner / counterparts:** Provider + Admin + Marketplace. **Dependencies:** 05.

- VA07-01: Use one shared taxonomy engine with strict role trees: role -> department -> category -> subcategory -> canonical product or service type. Annex A and accompanying JSON seed define the agreed initial scope: 9 Vendor departments, 78 categories; 8 Artisan departments, 44 categories. Not all nodes are automatically activated; no unrelated categories. General contractor, architect, engineer, valuation and independent certification belong to Professional.

- VA07-02: Persist stable UUIDs and slugs, parent relationships, labels, display order, locale, aliases, category icon/media, version, status and canonical cross-links. A listing references a canonical leaf and schema version. Cross-links are browse navigation only, not duplicate product/stock IDs. Room/property type/construction stage are curated collections referencing canonical nodes. No arbitrary Other leaf; missing category request to Admin.

- VA07-03: Typed attributes (string, enum, enum set, boolean, integer, decimal, date, media_ref_array), unit/dimension validation, applicability conditions and required/optional flags, filters, variant eligibility, visibility, default and validation rules. Seed includes templates and type overrides; enforce per-leaf published schema, refine irrelevant optional attributes before activating. Brand/model, condition, SKU, size/grade/capacity, safety, variant price/stock are validated by effective leaf schema. For service types, include scope, pricing model, availability, coverage, capacity, qualification and safety. Reject invalid or unknown field, wrong role, incompatible unit and stale required schema. Use exact decimal quantity and minor-unit money.

- VA07-04: Import seed with manifest/hash, schema validation, deterministic IDs, dry-run diff, idempotent upsert, referential integrity and rollback of unapproved draft. No production data overwrite; no silent taxonomy migration. Publish only approved category policy; test fixtures may activate known safe cases.

**VA07-D — Data and invariants.** taxonomy_nodes, taxonomy_edges/canonical_links, category_versions, attribute_definitions, attribute_schema_versions, attribute_options, unit_definitions, brands, aliases, collections, category_requests, seed_import_runs. Parent-role check, cycle detection, unique sibling slug; one canonical type.

**VA07-A — Implement API and contracts.** GET P/categories?role=&parent_id=&q=; GET /categories/{id}/children,/schema?version=; GET /brands,/units,/collections; POST /category-requests; internal GET /taxonomy/{id}/effective-policy; Admin routes in section 08. Seed CLI dry-run/apply with checksum.

**VA07-E — Events and workers.** taxonomy.version.published, category.restricted, schema.changed; rebuild projections/reindex and migration review worker; versioned schema snapshots.

**VA07-T — Acceptance gate.** Import all nodes twice, verify counts/IDs, role boundaries and canonical links; validate sofa vs cement vs solar vs cleaning fields, unknown enum, duplicate type, cycle, incompatible UOM, stale schema and old listing readback. Test all leaves have resolved schema and moderation policy. J09–J10.

**V1.0 crosswalk:** 06, 07, 14.

## 08 | Admin taxonomy, listing rules and moderation

**Owner / counterparts:** Admin + Provider + Verification. **Dependencies:** 07.

- VA08-01: Admin backend owns authoring and review of category changes, restricted goods/service rules, risk tiers, required proofs, permitted condition/modes, location and display policy. Provider owns operational taxonomy store and enforcement. Maker/checker for material eligibility changes, publish version and schedule; reject/revise, retire/deprecate and rollback by forward version. No deletion of referenced nodes.

- VA08-02: Seed category policies start DRAFT_POLICY_REVIEW. Activate compliant initial baseline through explicit approved policy (test fixtures separately); no assumption that all machinery, chemicals, security, used electrical/structural goods are permitted. Allow used/refurbished/open-box only by category policy; require proof/inspection where needed. Admin evaluates missing category requests and product/service moderation, recall and suspension.

- VA08-03: Historical snapshots preserved; schema change produces migration/republish queue, not destructive edit. Search hides blocked listings and checkout revalidates current restrictions.

**VA08-D — Data and invariants.** Admin taxonomy_drafts, review_cases, decisions; Provider policy_versions, category_publications, listing_reviews, restriction_records, audit. Source version and effective date.

**VA08-A — Implement API and contracts.** Admin POST /api/v1/admin/vendor-artisan/categories/drafts, /{id}/submit,/approve,/reject,/publish,/retire; GET /category-requests; POST /moderation-cases/{id}/decide; Provider internal /internal/v1/vendor-artisan/taxonomy/commands and /restrictions with signed digest and readback.

**VA08-E — Events and workers.** admin.taxonomy.decision, provider.taxonomy.applied; moderation SLA and drift reconciliation. Idempotent decisions and stale version rejection.

**VA08-T — Acceptance gate.** Maker cannot approve own draft, illegal parent/role denied, deprecate active leaf preserves historical orders, policy restricts new commerce; seed apply cannot bypass Admin. J10, J34.

**V1.0 crosswalk:** 06, 45.

## 09 | Role-specific profiles, storefront and discovery

**Owner / counterparts:** Provider + Marketplace + Owner/Business/PM. **Dependencies:** 05–08.

- VA09-01: Versioned profile: name/logo, description, business/trade categories, experience, languages, accessibility, service regions/radius, business hours, emergency coverage, contact preferences, branches/showrooms, team size, capacity, galleries, policy terms and verified performance. Display only approved public attributes; hide personal contact and exact private addresses.

- VA09-02: Public company profile links separate Vendor storefront and Artisan service profile; Vendor displays goods, rentals, custom production and supply contracts, Artisan displays verified services; product variant/availability, published price, terms, warranty, indicative delivery estimates, verified badges and reviews. Support draft/preview/publish/pause/archive, moderated changes and expiry.

- VA09-03: Search filters region, distance (when supported), category, price, skill, availability, ratings, stock and capacity; cursor pagination, deterministic ranking, clearly labelled sponsored placements, accessible results and stale-data indication. Marketplace projection is derived; final price, eligibility and inventory always confirmed at Vendor.

- VA09-04: Preserve /internal/v1/artisans/search callers and behavior while adding generalized provider search. Directory does not expose customer addresses or unverified activity; blocked vendor removed from eligible results and new transactions.

- VA09-05: Separate public ratings by product/role and service type; common legal profile may link both, no cross-role approval inheritance. Search uses canonical taxonomy facets, location, stock/availability, verification and pagination.

**VA09-D — Data and invariants.** public_profiles, vendor_storefronts, artisan_profiles (reuse), publication_versions, discovery_projections, category facets, ranking rules, review refs.

**VA09-A — Implement API and contracts.** GET/PUT P/vendor/storefront; GET/PUT P/artisan/profile; POST role profiles/{id}/publish,/pause; internal GET /internal/v1/vendor-artisan/vendors/search,/artisans/search,/offerings/{id}; retain legacy /artisans/search. Marketplace public search routes section 47.

**VA09-E — Events and workers.** storefront.published/withdrawn, service_profile.changed; projection retry, eligibility invalidation and expiry.

**VA09-T — Acceptance gate.** Vendor-only profile cannot publish service; Artisan verified legacy remains discoverable; directory hides contact and revoked roles; stale search result fails authoritative checkout/assignment. J11.

**V1.0 crosswalk:** 05.

# Part II — Vendor commerce and commercial operations

## 10 | Vendor product listings, variants, conditions and dynamic forms

**Owner / counterparts:** Provider Vendor. **Dependencies:** 07–09.

- VA10-01: Product draft, import (validate preview and row-level errors), edit, publish, pause, archive; stable product and variant IDs, brand/manufacturer, SKU uniqueness within vendor, barcode/GTIN if supplied, model, grade, dimensions, colour, weight, country of origin, photos, documents, SDS/safety and compliance refs, compatible products and installation add-ons.

- VA10-02: Typed unit-of-measure registry for pieces, bags, cartons, pallets, length, area, volume, mass and time. Decimal quantities with allowed precision; exact rational conversions within compatible dimensions; pack-size and conversion snapshot per line. Never convert kg to cubic metres without approved item-specific conversion basis. Preserve order history when product data changes.

- VA10-03: Bundles, configurable products, accessories, substitutions, samples, serial/batch traceability, supplier lead times, preorder/made-to-order flag, backorder policy, handling and delivery restrictions. Availability distinguished from actual on-hand stock; no fake in-stock claims.

- VA10-04: Product/version validation and moderation workflow; seller proof and product certifications where required. Product recall/restriction withdraws future sale and alerts affected purchasers; returns and warranties remain serviceable.

- VA10-05: Catalogue supports ready stock, pre-order, made-to-order, RFQ, wholesale, contract supply and permitted rental. New/used/refurbished/open-box based on category policy. Upload and bulk import with dry-run, row errors, duplicate detection; mandatory schema version, product type, title, description, media, variant attributes, location and delivery/returns/warranty policy.

**VA10-D — Data and invariants.** products, product_versions, variants, sku_registry, product_attributes (typed), media_links, listing_modes, product_certifications, lot/serial links, publication_review; unique workspace/SKU and variant combination.

**VA10-A — Implement API and contracts.** POST/GET P/vendor/products; GET/PATCH /vendor/products/{id}; POST /variants,/submit,/publish,/pause,/archive; POST /vendor/product-imports and /{id}/commit; GET /vendor/products/{id}/schema. Request {category_type_id,schema_version,title,attributes,variants[],listing_modes[],media_ids}.

**VA10-E — Events and workers.** product.created/updated/published/restricted, variant.changed; bulk import job, schema migration queue, recall invalidation.

**VA10-T — Acceptance gate.** Sofa colour/size variants independently priced and stocked; cement unit/grade validation, invalid used structural item rejected; foreign media denied; recalled SKU cannot be reserved. J12.

**V1.0 crosswalk:** 06, 07.

## 11 | Vendor pricing, wholesale tiers, promotions and price locks

**Owner / counterparts:** Provider Vendor + Payment. **Dependencies:** 10.

- VA11-01: Retail, wholesale, volume tiers (all-units or marginal, explicitly labelled), fixed package, location-specific, contract, customer-specific, promotional, custom quotation and made-to-order prices; minimum order, maximum quantity, valid period, currency, tax classification, delivery/installation components, discounts and eligibility. Reject overlapping ambiguous tiers and negative amounts. Admin controls platform fee policy, vendor controls authorized selling price.

- VA11-02: Immutable price books, quote/checkout line snapshots and expiry; customer receives full amount breakdown and terms before acceptance. Price changes never rewrite existing contracts. Requote stale price/stock, require explicit acceptance of material substitution or revised costs; no hidden fees.

- VA11-03: Integer minor-unit money, deterministic rounding and allocation; no floating-point money. Never silently mix currencies or assume tax rates. Use Payment policy/FX authority when supported, otherwise refuse unsupported currency conversion. Example: 1–49 bags at NGN 10,000; 50–199 at NGN 9,700, if vendor chooses those illustrative rates. Do not seed example prices as policy.

- VA11-04: Add coupons, promotion budgets/usage limits, validity, bundle pricing, buyer groups and branch-specific availability; reserve coupon uses atomically and release on cancellation. Prices in ISO currency integer minor units, quantities decimals, explicit tax basis, no invented rate.

**VA11-D — Data and invariants.** price_books, price_versions, volume_tiers, customer_prices, promotions, coupons, coupon_reservations, quote_snapshots, quote_lines; nonoverlap and rounding.

**VA11-A — Implement API and contracts.** CRUD P/vendor/price-books,/promotions,/coupons; POST /vendor/products/{id}/prices; POST /vendor/quotes/preview; GET /vendor/quotes/{id}; internal /vendor-artisan/commerce/quote {buyer_ref,lines,delivery_mode,requested_currency}.

**VA11-E — Events and workers.** price.version.changed, quote.locked/expired; expiration worker; Payment locked quote/policy readback.

**VA11-T — Acceptance gate.** All-units vs graduated tier, boundary/MOQ, concurrent coupon limit, expired quote and currency mismatch, accepted price remains unchanged. J13.

**V1.0 crosswalk:** 08.

## 12 | Vendor inventory, lot and reservation ledger

**Owner / counterparts:** Provider Vendor. **Dependencies:** 10–11.

- VA12-01: Per-organisation, warehouse, bin, SKU, lot/batch and serial stock with immutable movement ledger, available/on-hand/reserved/in-transit/committed/quarantine/damaged/return buckets. Validate unit, stock condition and nonnegative balances. Explicit ownership of consigned/project stock; do not sell customer-owned materials.

- VA12-02: Receive PO, reserve with expiry, allocate, pick, pack, dispatch, consume, return, transfer, adjust, cycle count, reconcile; reason and approval for adjustment/wastage. Row locks or equivalent atomic invariants prevent oversell, duplicate serial and double release. Idempotent movement IDs, audit and reconstructable balances.

- VA12-03: Low-stock threshold, reorder, replenishment recommendation, lot expiry/recall, traceability to fulfilled lines and stock valuation (chosen accounting method documented, currency/period). Reservation recovery and discrepancy queue. Forecast is advisory; no automatic unauthorized purchase.

- VA12-04: Support serial-level uniqueness, customer-owned/site allocation and consignment; every movement immutable and balanced by stock bucket/source location. Inventory availability computed from actual sellable stock minus live reservations, not pre-order or in-transit.

**VA12-D — Data and invariants.** stock_balances, stock_movements, stock_reservations, stock_lots, serial_assets, inventory_counts, adjustments, recall_lots, valuation_snapshots. Lock SKU/location/bucket; nonnegative quantity; unique movement/ref.

**VA12-A — Implement API and contracts.** GET P/vendor/inventory; POST /vendor/inventory/receive,/reserve,/adjust,/counts,/reconcile; POST /vendor/reservations/{id}/release; internal /commerce/reservations/hold,/confirm,/release. Fields sku_id,warehouse_id,qty,unit,lot_id,owner_ref,reason,expected_version.

**VA12-E — Events and workers.** inventory.changed, reservation.expired, lot.recalled; reservation expiry, stock reconciliation, lot expiry/reorder worker.

**VA12-T — Acceptance gate.** Concurrent checkout cannot oversell; expired reservation releases exactly once; customer stock not sellable; invalid serial/lot or negative count rejected; movement rebuild equals balances. J14.

**V1.0 crosswalk:** 11.

## 13 | Vendor locations, warehouse operations and collection

**Owner / counterparts:** Provider Vendor. **Dependencies:** 06,12.

- VA13-01: Multiple branches, warehouses, showrooms, factories, distribution centres and pickup points under one company, with locations, hours, capacity, service/delivery coverage, bin layout and staff scopes. Inventory belongs to specified location; no unauthorized branch access.

- VA13-02: Receiving, inspection, put-away, pick lists, packing, dispatch, stock transfers with sending/receiving confirmation, losses/damage and reconciliation. Transfer in transit cannot be simultaneously available at both locations. Dispatch proof and delivery references.

- VA13-03: Store collection appointment, pickup code, identity/authorized delegate and handover confirmation. Support location-specific pricing and stock, capacity controls and warehouse KPIs. Close locations only after stock, commitments and staff handed over.

**VA13-D — Data and invariants.** locations, bins, receipt_docs, pick_lists, packing_records, transfers, pickup_appointments, pickup_grants, damage_reports; branch/warehouse scopes and transfer status.

**VA13-A — Implement API and contracts.** CRUD P/vendor/warehouses,/bins; POST /vendor/transfers, /{id}/dispatch,/receive; POST /vendor/receipts,/pick-lists,/packings; POST /vendor/pickups/{id}/handover; GET location stock.

**VA13-E — Events and workers.** warehouse.transfer.changed, pickup.completed; overdue transfer and pickup expiry sweep.

**VA13-T — Acceptance gate.** Transfer A→B not available twice, receiving discrepancies, wrong branch/pickup code rejected, closing location with stock/commitments blocked. J15.

**V1.0 crosswalk:** 12.

## 14 | Vendor procurement, RFQ, suppliers and contract supply

**Owner / counterparts:** Provider Vendor + source buyers. **Dependencies:** 11–13.

- VA14-01: RFQ creation from manual list, approved BOQ, asset replacement or replenishment; item specifications, quantities, preferred/allowed brands, alternate grades, delivery phases, budget, deadline, source property/project and invitation eligibility. Open/limited/private tenders; avoid leaking competing confidential offers.

- VA14-02: Vendors submit versioned itemized offers with lead times, stock/production basis, tax, shipping, warranty, expiry and terms. Clarifications, bid revisions/withdrawal, comparison and split award; selection may optimize verified quality, price and delivery. B2B approval and source spending limits revalidated atomically before award.

- VA14-03: Convert accepted bid into purchase order(s), framework/supply agreement and delivery schedule; confirm quantities and price locks. Partial receipt, discrepancy, rejected goods, change orders, cancellation, reorder and supplier performance. Link invoice/receipt and approved budget to canonical source; prevent double award or commitment.

- VA14-04: Vendor internal procurement supports supplier onboarding, purchase request, approval, PO, goods received, three-way match (PO/receipt/invoice), returns and payable obligation. Direct supplier records separate from verified platform vendors; no fake provider verification.

- VA14-05: Only procurement tenders and supply contracts, never principal construction tender. Buyer Professional may submit approved BOQ material RFQ within source grant. Supplier internal purchase and customer sale are separate directions; no unapproved spend.

**VA14-D — Data and invariants.** supplier_profiles, rfqs, rfq_lines, invitations, supplier_bids, bid_versions, award_lines, purchase_orders, supply_agreements, scheduled_deliveries, goods_receipts, invoice_matches, supplier_returns.

**VA14-A — Implement API and contracts.** POST/GET P/vendor/procurement/rfqs; POST /rfqs/{id}/bids,/clarifications,/awards; POST /purchase-orders,/supply-agreements; POST /purchase-orders/{id}/receive,/match-invoice,/cancel; internal /procurement/requests,/awards with source authorization.

**VA14-E — Events and workers.** rfq.published, bid.submitted, award.accepted, purchase_order.changed; expiry, scheduled supply, overdue receipt and three-way match recovery.

**VA14-T — Acceptance gate.** Split awards limited to requested quantity, competing bids private, stale source approval rejects award, duplicate PO receipt idempotent, vendor-to-vendor supply and replenishment. J16.

**V1.0 crosswalk:** 10.

## 15 | Vendor manufacturing and made-to-order products

**Owner / counterparts:** Provider Vendor. **Dependencies:** 10–14.

- VA15-01: Ready-made and made-to-order products: furniture, blocks, metal/aluminium, doors/windows, kitchen cabinets, prefabrication. Capture measurements, approved design/version, material/finish choices, sample/prototype approval, custom quote, deposit/terms and lead time. Revisions require renewed acceptance.

- VA15-02: Bill of materials (BOM, distinct from construction BOQ), routing/work steps, raw material reservation and consumption, production order, schedule, work-in-progress, labour/equipment assignments, waste, QC and finished goods receipt. No double consumption or output without validated movement. Track batch/serial and cost.

- VA15-03: Customer-approved specification, progress, delays, variation, inspection, defects/rework, final acceptance, shipment, installation and product warranty. Cancellation/custom return rights according to applicable policy; deposit refund through Payment only. Protect proprietary designs and customer dimensions.

- VA15-04: Manufacturing finished goods belongs to Vendor; fabrication sold as goods is Vendor. On-site labour, measurement service or installation sold separately requires Artisan role and linked job; no principal construction contract.

**VA15-D — Data and invariants.** custom_orders, specifications, design_versions, bom_versions, production_orders, work_steps, raw_material_allocations, WIP, quality_checks, finished_goods_receipts, production_costs.

**VA15-A — Implement API and contracts.** POST P/vendor/custom-orders; POST /custom-orders/{id}/specifications,/quote,/accept,/changes; POST /vendor/production-orders,/steps,/consume,/quality-check,/complete; GET /production-orders/{id}.

**VA15-E — Events and workers.** custom_order.changed, production.started/completed, quality.rejected; work schedule, stock/WIP and deposit reconciliation.

**VA15-T — Acceptance gate.** Custom cabinet quote requires accepted dimension version; duplicate consumption/output denied; reject QC then rework; cancellation/refund according to terms; separate installation role. J17.

**V1.0 crosswalk:** 13.

## 16 | Vendor equipment sales and rental

**Owner / counterparts:** Provider Vendor + Artisan operator + Payment. **Dependencies:** 11–15.

- VA16-01: Sale or rental of tools, scaffolding, mixers, generators, cranes, excavators and related equipment. Serialized assets or fungible pools, condition, operator/qualification requirements, service history, insurance, location, downtime, availability, rates (hour/day/week/month), minimum/maximum term, deposit and delivery/collection.

- VA16-02: Rental quote, time/capacity reservation, accepted rental agreement, payment/deposit authorization, outbound inspection, handover, actual usage, extensions with new approval, incident, return, inbound inspection, damage evidence, charges dispute and deposit release/refund. Concurrent reservations cannot overlap; maintenance/unsafe asset blocked. Operator scheduled as linked service, not duplicate rental stock.

- VA16-03: Late returns, replacement, downtime, early termination, breakdown and maintenance; documented charges and customer acceptance or Admin decision. Financial hold/refund only via Payment; no invented damage charge or settlement. Track return obligation and asset status after account closure.

- VA16-04: Equipment rental and sale are Vendor. Operator labour is Artisan (separate verified capability/worker reservation); bundle only via section 33. Heavy machinery maintenance and operator licence checked; no unsafe item or unapproved mode.

**VA16-D — Data and invariants.** equipment_assets, equipment_pools, inspection_records, maintenance_blocks, rental_quotes, rental_reservations, rental_agreements, usage_records, return_inspections, deposit_refs, damage_cases. Exclusion constraint/atomic time ranges for serial assets.

**VA16-A — Implement API and contracts.** POST/GET P/vendor/equipment; POST /equipment/{id}/inspections,/maintenance; POST /vendor/rentals/quote,/reserve,/confirm; POST /rentals/{id}/handover,/extend,/report-damage,/return,/inspect,/close; internal rental availability and commitment.

**VA16-E — Events and workers.** rental.state.changed, equipment.condition.changed; rental expiry/overdue/maintenance sweeps, deposit reconcile.

**VA16-T — Acceptance gate.** Overlapping rental rejected, deposit separate from earnings, operator required but no valid Artisan fails, extension price reapproved, damage dispute and partial refund with real Payment double. J18.

**V1.0 crosswalk:** 29.

## 17 | Vendor orders, cart commitments and multi-vendor checkout

**Owner / counterparts:** Provider Vendor + Marketplace + Payment + buyers. **Dependencies:** 11–16; 35–36 counterparts concurrently.

- VA17-01: Marketplace owns customer cart/demand; Vendor confirms each seller's quote, stock, delivery options and order. Owner/Business/Vendor B2B buyers can initiate through their own authorized APIs. Multi-vendor checkout creates linked seller-specific child orders and payer approval; no duplicate collection on retry. Support retail, wholesale, scheduled, preorder, recurring and mixed supply/installation orders.

- VA17-02: Quote validity, inventory reservation with expiry, delivery capacity and verified activity recheck before confirmation; accepted price/digest and payer/recipient addresses. Confirmations must be idempotent and recover from timeouts/partial failure. Compensation releases abandoned reservations, never silently cancels paid obligations.

- VA17-03: Order and line states independently reflect reservation, payment, picking, packing, partial dispatch, delivery, acceptance, cancellation, backorder and return. Partial quantities with traceable allocations; substitution approval; split shipments and scheduled site delivery. Disclose per-vendor costs and status.

- VA17-04: Customer sees authorized order/receipt, track, cancel, receive, dispute, rate, return and warranty routes. Vendor sees scoped fulfilment queues, packing slips, order notes, invoices and reconciliation. No cross-vendor customer history access. Order completion is not payment settlement; Payment confirms funds.

- VA17-05: Marketplace owns cart, buyer demand and checkout orchestration; Vendor validates seller line price, stock, eligibility and seller order. Each seller order holds line references and immutable pricing/terms. Source buyers (Owner/Business/PM/Professional) submit scoped purchase intent and authorization. Saga state and compensation documented; never treat cart as accepted order.

**VA17-D — Data and invariants.** seller_orders, order_lines, checkout_links, order_reservations, order_actions, cancellation_requests, order_receipts, fulfillment_allocations, idempotency and saga checkpoints.

**VA17-A — Implement API and contracts.** GET P/vendor/orders,/orders/{id}; POST /orders/{id}/confirm,/cancel,/allocate,/acceptance; internal POST /commerce/quotes,/commitments/hold,/confirm,/cancel; GET /commerce/commitments/{id}; payload source_ref, quote_digest, payer_ref, stock_token, approval_ref, idempotency_key.

**VA17-E — Events and workers.** order.created/confirmed/cancelled, order.line.changed; hold expiration, saga readback, abandoned checkout recovery; consume Payment authoritative status.

**VA17-T — Acceptance gate.** Two vendors same cart, one hold fails releases other, retry after timeout not double charge, partial dispatch/cancel line, no foreign seller view, cash not settled. J19.

**V1.0 crosswalk:** 09.

## 18 | Vendor fulfilment, delivery, pickup and carrier integration

**Owner / counterparts:** Provider Vendor + Karryam adapter + Marketplace. **Dependencies:** 13,17.

- VA18-01: Vendor delivery, customer collection or authorized carrier. Quote shipment by origin/destination, weight/dimension/quantity, vehicle/handling needs, restricted goods, time window, loading/unloading, delivery fee payer and instructions. Multiple shipments, multi-drop where supported, partial delivery, site appointment and pickup.

- VA18-02: Karryam integration proposed: request quote/booking with idempotent order/shipment refs, receive carrier job ID and status, verify signed callbacks or authenticated readback, cancellation, failed delivery, proof of delivery and reconciliation. Real Estate owns order, Karryam owns transport. Do not assert availability of a vehicle or API until contract confirmed. Adapter, contract tests and controlled double required; live activation separate.

- VA18-03: Pick/pack/dispatch, manifest, tracking, customer acceptance, shortages/damage, inspection and return/replacement. Photo/code/signature evidence validated, no unauthorized recipient data; transport proof alone does not certify goods quality or release funds. Vendor carrier supports equivalent traceable process without Karryam.

- VA18-04: Do not assume Karryam live contract exists. Use pinned authenticated adapter or explicitly agreed contract double, signed callback/dedupe and readback; fallback vendor-managed delivery or pickup. No fabricated ETA or booking; actual transport job owned by carrier.

**VA18-D — Data and invariants.** shipments, shipment_lines, manifests, delivery_quotes, carrier_jobs, delivery_attempts, proof_refs, delivery_acceptances, exceptions, pickup_refs.

**VA18-A — Implement API and contracts.** POST P/vendor/orders/{id}/shipments; POST /shipments/{id}/quote,/book,/dispatch,/record-proof,/accept,/fail,/cancel; GET /shipments/{id}; authenticated internal carrier callback/readback endpoints only.

**VA18-E — Events and workers.** shipment.changed, delivery.proof.recorded; retry carrier status, failed shipment and stale proof sweep.

**VA18-T — Acceptance gate.** Partial shipments, pickup, shortage/damage, duplicate callback, wrong recipient/tenant, carrier outage and actual delivery proof not automatic settlement. J20.

**V1.0 crosswalk:** 30.

## 19 | Vendor returns, replacements and refund authorization

**Owner / counterparts:** Provider Vendor + Payment + Admin + buyers. **Dependencies:** 17–18.

- VA19-01: Versioned category/region return policy, eligibility window and reason, damaged/incorrect/defective/incomplete/eligible change-of-mind, RMA, evidence, return collection, inspection, replacement, partial/full approved refund, restock/quarantine/disposal, supplier claim and customer communication. Custom order restrictions cannot override applicable consumer rights.

- VA19-02: Line-level quantity and amount bounds, actual returned serial/batch and proof; prevent duplicate refunds, double restock and fraudulent returns. Refund authorization/digest and Payment readback; statuses REQUESTED/APPROVED/PENDING_PAYMENT/REFUNDED/FAILED etc reflect actual authority. Never call provider from Vendor. If live rail deferred, complete internal case/contract and provider-double behavior.

**VA19-D — Data and invariants.** return_cases, return_lines, RMA, inspection_results, replacement_orders, refund_authorizations, restock_movements, refund_refs, return_policy_versions.

**VA19-A — Implement API and contracts.** POST P/vendor/returns; GET /returns/{id}; POST /returns/{id}/authorize,/receive,/inspect,/replace,/request-refund,/resolve; buyer source files return via internal /commerce/returns; Payment readback.

**VA19-E — Events and workers.** return.changed, refund.requested, refund.confirmed consumed; refund reconciliation/return SLA worker.

**VA19-T — Acceptance gate.** Duplicate refund/restock blocked, returned quantity<=fulfilled eligible quantity, correct serial, partial/full refunds via Payment, return policy snapshot, failed refund not falsely completed. J21.

**V1.0 crosswalk:** 31.

## 20 | Vendor product warranties, recalls and claims

**Owner / counterparts:** Provider Vendor + Admin + buyers. **Dependencies:** 10,17–19.

- VA20-01: Manufacturer, supplier, equipment and product warranties, with terms, coverage, start/end, serial/batch, claim eligibility, issuer and purchase reference. Record eligible extensions/protection where approved; no fictitious coverage.

- VA20-02: Claim intake, evidence, inspection, diagnosis, revisit, repair/replacement/rework, documented rejection, escalation and appeal, accepted resolution, recurrence metrics. Transfer warranty when allowed; maintain access after closure. Insurance resolution does not erase warranty unless authorized resolution expressly replaces obligation.

- VA20-03: Installed-part and workmanship claims attach to Artisan when labour-related; product recall and supplier warranty handled here. General construction defect liability belongs to principal contractor/Professional.

**VA20-D — Data and invariants.** product_warranties, warranty_terms_versions, claims, inspections, replacement_links, recall_cases, evidence_refs.

**VA20-A — Implement API and contracts.** GET P/vendor/warranties; POST /warranties/{id}/claims; POST /claims/{id}/inspect,/resolve,/reject,/appeal; internal customer warranty read/claim; Admin recall decision.

**VA20-E — Events and workers.** product.warranty.changed, product.recall.started; claim SLA, timely-claim expiry handling and notifications.

**VA20-T — Acceptance gate.** Recall blocks future sale, existing claim accessible after role withdrawal, product vs workmanship routing, no warranty expiry of timely claim. J22.

**V1.0 crosswalk:** 32.

## 21 | Vendor physical POS and offline commercial sales

**Owner / counterparts:** Provider Vendor + Payment. **Dependencies:** 12,17,19.

- VA21-01: Store register/shift, barcode or SKU search, cart, discounts and authorization, tax breakdown, cash sale, approved electronic payment, invoice/receipt, stock deduction, return, register closing, cash reconciliation and supervisor variance approval. Record walk-in sales and distinguish from platform transactions; POS role scoped to store.

- VA21-02: Offline queue with local receipt ID, device/actor context, timestamps, immutable amounts and server reconciliation. Enforce preallocated offline stock limits or pending sale with conflict review; do not oversell on reconnect. No offline financial release or invented provider success; authorized payment confirmed online by Payment. Cash sale is external record, not wallet balance.

- VA21-03: Receipt numbering, refunds/voids with approval, stock and audit readback, reports and export. Use existing Payment terminals/rails only where available and authorized; no new payment-processing authority.

**VA21-D — Data and invariants.** pos_registers, shifts, cashier_sessions, receipts, sale_lines, offline_batches, stock_caps, cash_counts, variance_cases, payment_refs.

**VA21-A — Implement API and contracts.** POST P/vendor/pos/registers,/shifts,/sales,/sync; POST /pos/shifts/{id}/close,/approve-variance; POST /pos/sales/{id}/void,/return; GET /pos/receipts/{id}.

**VA21-E — Events and workers.** pos.sale.recorded, pos.shift.closed; offline batch reconciliation, receipt/stock sync.

**VA21-T — Acceptance gate.** Offline duplicate IDs, preallocated stock or pending conflict, cash sale not wallet, cashier cannot override stock or payout, shift reconciliation. J23.

**V1.0 crosswalk:** 36.

## 22 | Vendor commercial CRM and supplier relationships

**Owner / counterparts:** Provider Vendor. **Dependencies:** 06,14,17.

- VA22-01: CRM contacts, organization relationship, consent, authorized customer records, purchases, quote history, contracts, product/warranty history, communication preferences, outstanding invoices and account notes. Platform identity links verified only through source; external/walk-in contacts separate, no unilateral account creation for others.

- VA22-02: Supplier registry, catalogue refs, purchase terms, reliability, approved price lists, supplier quotes/POs, incoming deliveries, invoice matching and dispute history. Scope contacts to company and legitimate purpose, dedupe, correction/export and retention. Vendor-to-vendor commerce follows same buyer/seller safeguards.

- VA22-03: Artisan relationship history is separate scoped view (section 34); shared contact identity only when purpose and permissions allow.

**VA22-D — Data and invariants.** vendor_customer_relationships, contacts, consent, notes, supplier_refs, commercial_terms, customer_groups, interaction_refs.

**VA22-A — Implement API and contracts.** GET/POST P/vendor/customers,/suppliers; GET/PATCH /customers/{id}; POST /customers/{id}/notes,/consent,/export-request; GET /suppliers/{id}/performance.

**VA22-E — Events and workers.** relationship.changed, consent.revoked; retention and access audit.

**VA22-T — Acceptance gate.** Walk-in contact distinct from platform account; unauthorized company cannot read other buyer; consent withdrawal, export scope, supplier performance computed from actual transactions. J24.

**V1.0 crosswalk:** 35.

# Part III — Artisan manpower and property services

## 23 | Artisan trades, profiles and service offerings

**Owner / counterparts:** Provider Artisan + Verification. **Dependencies:** 05–09.

- VA23-01: Preserve plumbing, electrical, painting, carpentry, tiling, roofing, HVAC, generator, solar, lift, appliance, locksmith, glass, masonry, drainage, water, cleaning, laundry, waste, fumigation/pest control, landscaping, security, moving and general repair. Add demolition, excavation, earthmoving, concrete, welding, assigned structural trade labour, waterproofing, boreholes, swimming pools, fire-safety, smart-home, fabrication, site facilities, renovation/restoration and facility operation.

- VA23-02: Individual artisan, trade worker, cleaner, technician, security worker, moving provider and companies support one-time, emergency, inspection, preventive, recurring and project-based work. Eligibility and licensure enforced per trade and worker. Temporary labour and crews governed by manpower and safety requirements.

- VA23-03: Separate independent licensed professional advice/certification from trade work. Professional Services owns independent findings; Artisan may execute work or provide own completion report, not certify itself as independent.

- VA23-04: Versioned service offerings, skill, service radius, eligibility, workload/capacity, hours, duration, warranty, exclusions, materials inclusion and booking conditions. Fixed, call-out, assessment, hourly, daily, per-unit, per-area, package, recurring, quantity/volume and emergency rates; quotation-only when unknown scope. Provide disclosed price preview or range, never imply a final quote when assessment needed.

- VA23-05: Offer labour-only, labour with consumables, service add-ons and linked Vendor supply/install or equipment/operator packages. Mixed service/product package creates related orders and job commitments with explicit price components; avoid duplicate inventory reservation and payment allocation.

- VA23-06: Direct booking from published price, assessment-to-quote or bid workflow; accepted scope/price locked, change orders and expiry. Availability and activity verification rechecked on confirmation; temporary capacity hold with expiry and concurrency controls.

- VA23-07: No standalone sale from Artisan: incidental materials used and itemized in accepted job are permitted, but independent merchandise listings require Vendor. No general contractor or turnkey construction role. Artisan-only service forms, taxonomy leaf + schema, pricing model, region, skills, coverage, hours, duration, qualifications, crew and safety.

**VA23-D — Data and invariants.** artisan_profiles legacy reuse, trade_grants, service_offerings, service_versions, service_prices, service_areas, availability_rules, worker_qualification_links.

**VA23-A — Implement API and contracts.** POST/GET P/artisan/services; GET/PATCH /artisan/services/{id}; POST /publish,/pause; PUT /artisan/profile; GET /artisan/services/{id}/schema; internal search/availability. Service payload {service_type_id,schema_version,scope,price_model,rate_minor,currency,capacity,service_areas,attributes}.

**VA23-E — Events and workers.** artisan.service.published/withdrawn, artisan.credential.updated.v1 preserved; credential/availability expiry and projection worker.

**VA23-T — Acceptance gate.** Verified plumber publishes fixed/quote-only service; cleaning agency registered as Business Artisan; product-only role denied; category and worker eligibility checked; original 16 trade codes mapped. J25.

**V1.0 crosswalk:** 14, 15.

## 24 | Artisan discovery, job invitations, requests and triage

**Owner / counterparts:** Provider Artisan + Owner/Business/PM/Marketplace/Professional. **Dependencies:** 23.

- VA24-01: Preserve direct Owner, Business, PM and authorized support invitations plus eligible open work, competitive tenders and recurring contracts. Filters service, region, urgency, budget, time, property type, skills, capacity, verified ratings; accept/decline, ask questions, schedule assessment, submit quote. No unrelated customer data before assignment; only region/zone, scope and necessary context.

- VA24-02: Triage issue description, photo/video, urgency, property type, responsible payer (owner/tenant/shared/warranty/insurer), deadline, safety questions, access constraints, asset model/serial/fault history and budget. Assessment/remote diagnosis/immediate dispatch; emergency guidance appropriate to public emergency services. Confirm approved scope and payer.

- VA24-03: Capacity and travel conflicts; deterministic preferred-provider ranking based on quality/skills/availability/location; optional AI matching and route suggestions with provider control. No AI dependency for basic matching. No stale projections authorize new work; reject missing/expired qualifications at write time.

- VA24-04: Professional contractor may invite a verified Artisan to a specific trade package under a scoped source approval. No entire construction tender in Artisan. Tenant/guest issue creates source work request only via authority; payer responsibility must be resolved.

**VA24-D — Data and invariants.** job_requests, source_job_projections, invitations, assessments, triage_records, responsibility_refs, job_interest, provider_matches.

**VA24-A — Implement API and contracts.** GET P/artisan/job-requests; POST /job-requests/{id}/interest,/clarify,/accept-invitation,/decline,/assess; internal POST /artisan/job-requests,/invitations; GET /artisan/jobs/{id}/source. Legacy owner/business paths preserved.

**VA24-E — Events and workers.** owner maintenance and Business assignment/quote consumers preserved; job.request.projected, invitation.changed; source replay, expiry, privacy invalidation.

**VA24-T — Acceptance gate.** Owner open work discoverable without occupant details; assigned work visible only named provider; Business, PM and Professional requests governed; stale mandate/expired trade fails. J26–J28.

**V1.0 crosswalk:** 16.

## 25 | Artisan quotations, service pricing and change orders

**Owner / counterparts:** Provider Artisan + source payer + Payment. **Dependencies:** 23–24.

- VA25-01: Immutable quote versions with labour, call-out, material item/brand/grade/quantity, equipment, transport, tax, discount, duration, worker count, start/end, access requirements, warranty, exclusions, alternatives and expiry. Side-by-side comparison and clarification; no confidential bid leakage. Preserve historical single quote endpoints via adapters.

- VA25-02: Buyer/source accepts exact quote digest after scope and permission checks; owner co-owner consent or company approval where required. PM approval bounded by live mandate and cumulative spend. Additional cost requires evidence and accepted change order, except an explicitly preauthorized emergency limit. Reprice amendments, preserve original accepted terms.

- VA25-03: Quote withdraw/expire/revise, partial acceptance only as explicitly supported, rejection reasons, prevent double booking and duplicate financial obligations. No acceptance on behalf of payer from provider account.

- VA25-04: Direct booking locks published rate and scope when unambiguous; quote-only requires assessment and acceptance. Material/labour/equipment line split, linked Vendor supply where separately sold. Never quote whole development as principal contractor.

**VA25-D — Data and invariants.** service_quote_versions, quote_lines, quote_acceptances, scope_digests, service_bookings, variations, change_approvals, capacity_holds.

**VA25-A — Implement API and contracts.** POST P/artisan/job-requests/{id}/quotes; POST /quotes/{id}/revise,/withdraw; POST /artisan/bookings/quote,/hold; POST /jobs/{id}/change-orders; internal /artisan/quotes/{id}/accept and /changes/{id}/decision from buyer/source only.

**VA25-E — Events and workers.** artisan.quote.submitted.v1 and updated.v1 remain; service.quote.locked, variation.changed; quote/hold expiry and approval reconciliation.

**VA25-T — Acceptance gate.** Itemized quote, alternate options, exact digest, no self-approval, PM budget exceeded, double accept blocked, approved change vs unapproved additional charge. J26–J29.

**V1.0 crosswalk:** 15, 17.

## 26 | Artisan scheduling, access, attendance and field permissions

**Owner / counterparts:** Provider Artisan + property source. **Dependencies:** 06,23–25.

- VA26-01: Provider proposes dates/time zone, occupant/manager confirms; availability calendar, crew/shift assignment, capacity, route suggestion, arrival notifications, delays, no-show, access denied, reschedule, cancellation and customer unavailable. Customer sees verified named worker/crew before arrival; replacements require proper qualification and updated notification.

- VA26-02: Directions and masked contact after authorization; property source grants time-limited, purpose-limited access. Code-based or consented geofence check-in, safety check-in, start/pause/resume/check-out, time sheets; reject replay and wrong worker. Physical device state confirmed only by provider; revoke/expire access promptly on termination or staff removal.

- VA26-03: Job-specific field permissions, restricted location/occupant data, minimum evidence and access retention. Emergency dispatch and escalation. Offline attendance recorded as pending with actual and received timestamps; reconcile against live assignment, not retroactively grant access.

- VA26-04: Distinguish Artisan crew capacity from Vendor stock and rental asset availability. Confirm schedule with authorized occupant/manager; time-zone aware. Access grant source-issued, purpose limited, immediate revocation. No actual smart-lock action without provider attestation.

**VA26-D — Data and invariants.** availability_slots, job_appointments, crew_assignments, time_entries, access_grant_refs, checkin_challenges, device_ops, schedule_conflicts.

**VA26-A — Implement API and contracts.** GET P/artisan/calendar; POST /jobs/{id}/schedule,/assign,/replace-worker,/check-in,/start,/pause,/resume,/check-out,/reschedule,/no-show; GET /jobs/{id}/access-grant. Code/geo consent and expected version.

**VA26-E — Events and workers.** job.schedule.changed, attendance.recorded, access.revoked; reminder, stale access and capacity release sweeps.

**VA26-T — Acceptance gate.** Wrong worker, overlapping job, expired/replayed code, revoked mandate, delayed/offline check-in and reassignment without unauthorized access. J29.

**V1.0 crosswalk:** 18.

## 27 | Artisan execution, evidence, completion and rework

**Owner / counterparts:** Provider Artisan + source work owner + Media. **Dependencies:** 25–26.

- VA27-01: Approved work steps/checklists, before-condition photo/video, progress, workers/time, materials consumed/remaining, receipts, damage/unsafe findings, incident, pause and additional approval. Upload Media evidence and validate READY, ownership, classification, source grant and purpose; no arbitrary foreign media IDs.

- VA27-02: After-work evidence, test result, cleanup, completion report and digital completion certificate (Artisan work record, not official certificate). Tenant/guest feedback where authorized; owner/manager/business review according to source authority. Incomplete, delayed, rejected, cancelled, rework and completed states; preserve previous evidence and reasons.

- VA27-03: Source accepts or rejects completion with exact evidence/version; provider cannot self-release money. Work execution changes propagate via signed commands and events with readback. Warranty begins according to accepted terms. Preserve existing Owner event flow and Business partner transitions, with compensation/readback for unknown outcomes.

- VA27-04: Preserve Business partner transition before local commit with recoverable timeout/readback; Owner projection/event model, not Vendor claiming source accepted. Digital service completion record is not an official professional or occupancy certificate.

**VA27-D — Data and invariants.** jobs, job_steps, work_evidence legacy, progress_records, materials_used, completion_submissions, source_decisions, rework_links, job_certificates.

**VA27-A — Implement API and contracts.** POST P/artisan/jobs/{id}/progress,/evidence,/submit-completion,/request-rework; GET /jobs/{id}; internal /artisan/jobs/{id}/completion-decision from authorized source; maintain legacy /work-requests/{id}/complete and Owner job events.

**VA27-E — Events and workers.** artisan.job.event_recorded.v1, artisan.work_request.updated.v1; job.completion.submitted/decided; pending source command reconciliation.

**VA27-T — Acceptance gate.** Before/during/after evidence ownership, unsafe work pause, source rejects/rework, duplicate completion, warranty triggered only accepted terms, no self-release, existing Owner and Business real-process journeys. J26–J29.

**V1.0 crosswalk:** 19.

## 28 | Artisan emergency and urgent repairs

**Owner / counterparts:** Provider Artisan + property source. **Dependencies:** 23–27.

- VA28-01: Provider emergency status, service radius, skill/licence, crew capacity, response targets and published surcharge. Rapid alerts for burst pipes, electrical danger, power failure, flooding, access/security/fire-related issues; direct escalation to public emergency services as appropriate. Immediate accept/decline and ETA (source/estimated label).

- VA28-02: Validate emergency category, approved spending authority, cumulative cap and reason. Temporary safe intervention with evidence and follow-up recommendation; approval before exceeding limit, no unsafe dispatch. Emergency surcharge disclosed before dispatch wherever possible and captured in accepted terms. Post-incident report, further work and financial reconciliation.

**VA28-D — Data and invariants.** emergency_availability, dispatch_requests, dispatch_attempts, emergency_caps, incident_refs, followup_jobs.

**VA28-A — Implement API and contracts.** PUT P/artisan/emergency/availability; GET /emergency/requests; POST /emergency/{id}/accept,/decline,/report,/follow-up; internal authorized emergency request with cap, reason and source approval.

**VA28-E — Events and workers.** emergency.requested/assigned/escalated; dispatch timeout, replacement/notification, cap and follow-up reconciliation.

**VA28-T — Acceptance gate.** Urgent burst pipe, cap exceeded denies extra work, no unsafe dispatch, estimated ETA clearly labelled, public emergency guidance, temporary repair plus follow-up. J30.

**V1.0 crosswalk:** 20.

## 29 | Artisan recurring contracts and preventive services

**Owner / counterparts:** Provider Artisan + Owner/Business/PM + Payment. **Dependencies:** 23–28.

- VA29-01: Weekly, monthly, quarterly, annual and custom recurrence, timezone/DST, effective dates, staff, scope/checklist, price, SLA, invoice cycle, renewal, suspension and termination. Cleaning, security, waste, pest control, landscaping, generator, HVAC, lift, fire equipment, water and pool service. Source retains property/asset and contract approval authority.

- VA29-02: Generate occurrences exactly once per contract/schedule version, reserve capacity, assign/reassign workers, reminders, missed service, reschedule, escalation, completion, preventive next due and service reports. Change/renewal price acceptance and cancellation stop future occurrences, not historical obligations.

- VA29-03: Contract performance, recurring invoice/authorized payment, disputed visit, service recovery and asset history. No duplicate schedule after worker restart or timezone change; reconcile with Business preventive-maintenance and service contract refs rather than duplicate the source schedule.

**VA29-D — Data and invariants.** service_contracts, schedule_versions, occurrence_keys, SLA_rules, recurring_jobs, contract_invoices, renewal_decisions.

**VA29-A — Implement API and contracts.** POST P/artisan/contracts/quote; GET /contracts; POST /contracts/{id}/accept,/renew,/pause,/terminate; GET /contracts/{id}/occurrences; POST /occurrences/{id}/reschedule,/report-missed; source approval counterpart.

**VA29-E — Events and workers.** service_contract.changed, occurrence.created, visit.missed; exactly-once scheduler timezone/DST, renewals and escalation.

**VA29-T — Acceptance gate.** Recurring cleaning/security/maintenance, missed visit and replacement, restart no duplicate occurrence, cancellation stops future jobs only, source preventive plan remains authoritative. J31.

**V1.0 crosswalk:** 21.

## 30 | Artisan asset servicing, workmanship warranties and claims

**Owner / counterparts:** Provider Artisan + Owner/Business/PM. **Dependencies:** 27,29.

- VA30-01: Authorized read of asset identity, model/serial, installation date, prior faults/services and warranty. Record parts replaced, service history, preventive checklist, future cost/replacement recommendation and repeated failure. Link evidence and completion to canonical Owner/Business asset; no direct cross-DB writes.

- VA30-02: Workmanship and installed-part warranty with terms, start/expiry, exclusions, claim/revisit/diagnosis/rework/repair/rejection/resolution and recurrence flag. Source and Artisan exchange approved outcomes; quality review and notification. Preserve legacy warranty refs; no expiry of existing timely claims solely due to date change.

- VA30-03: Installed-part and workmanship warranties, with terms, coverage, start/end, serial/batch, claim eligibility, issuer and job reference. Record eligible extensions/protection where approved; no fictitious coverage.

- VA30-04: Claim intake, evidence, inspection, diagnosis, revisit, repair/replacement/rework, documented rejection, escalation and appeal, accepted resolution, recurrence metrics. Transfer warranty when allowed; maintain access after closure. Insurance resolution does not erase warranty unless authorized resolution expressly replaces obligation.

- VA30-05: Product warranty routed to Vendor; general construction defects routed to Professional principal contractor with independent inspector. Asset records remain with source Owner/Business.

**VA30-D — Data and invariants.** asset_service_refs, service_history, parts_replaced, workmanship_warranties, warranty_claims, claim_evidence, rework, preventive_recommendations.

**VA30-A — Implement API and contracts.** GET P/artisan/assets/{source_ref}/service-history; POST /jobs/{id}/asset-record; GET /artisan/warranties; POST /warranties/{id}/claims; POST /claims/{id}/diagnose,/revisit,/resolve,/reject,/appeal; internal source claim/readback.

**VA30-E — Events and workers.** asset.serviced, workmanship.warranty.changed; next due, claim SLA and expiry sweep.

**VA30-T — Acceptance gate.** Only assigned asset visible, serial and replacement history source updated, warranty claim/revisit/rework, timely claim retained, no duplicate warranty on retry. J32.

**V1.0 crosswalk:** 22, 32.

## 31 | Artisan manpower, skilled crews and service agencies

**Owner / counterparts:** Provider Artisan + Professional/Business. **Dependencies:** 06,23–30.

- VA31-01: Independent artisans, service companies, cleaning agencies, security companies, skilled labour and temporary workforce providers can list crew and labour services. Track verified worker identity, skill, licence, coverage, availability, shift, supervisor, capacity, attendance, time sheets, replacements, agreed labour charges, incidents and quality. Employee verification required before regulated work. No unauthorized employment or payroll claim.

- VA31-02: Professional principal contractor can issue scoped labour/trade work packages with approved budget and contract ref. Artisan accepts defined scope; may organize its own employees/crews. General subcontracting authority, whole development contracts, construction tenders and project scheduling belong to Professional. Artisan cannot accept whole-house turnkey responsibility.

- VA31-03: Worker capacity reservations prevent conflicting shifts across jobs; equipment operator booking separate from equipment reservation. Record labour obligations; Payment alone executes authorized payouts.

**VA31-D — Data and invariants.** manpower_offers, crew_profiles, worker_qualifications, capacity_reservations, labour_requests, crew_assignments, shifts, timesheets, labour_obligations, replacement_cases.

**VA31-A — Implement API and contracts.** POST/GET P/artisan/manpower/offers; POST /manpower/requests/{id}/quote,/accept; POST /jobs/{id}/assign-crew,/replace-worker,/timesheets; GET /workforce/availability; internal /artisan/work-packages/requests with source scope.

**VA31-E — Events and workers.** crew.assignment.changed, timesheet.submitted/approved, worker.replaced; shift and qualification expiry/reassignment.

**VA31-T — Acceptance gate.** Cleaning company and 20-person crew, invalid worker licence, conflicting job, approved trade package and unauthorized whole-build contract denied, staff removal and replacement. J33.

**V1.0 crosswalk:** 26, 33.

# Part IV — Combined operations, financial and trust infrastructure

## 32 | Project-linked material procurement and trade work packages

**Owner / counterparts:** Provider + Professional + Owner/Business. **Dependencies:** 14,17,23–31; 46 counterpart.

- VA32-01: Reallocate V1.0 Part D: Professional owns principal contractor onboarding, construction tenders/contracts, overall execution management, BOQ version, general subcontracting, construction milestones, project snagging/commissioning/handover coordination. Owner/Business owns property/development project and budget/acceptance. Independent inspector must be separately authorized; contractor never independently certifies own work.

- VA32-02: Provider consumes approved project/package references and BOQ material lines from Professional/Owner/Business only. Convert approved quantities to material RFQ, compare offers, reserve, deliver, inspect, allocate site stock, consume, record waste/loss, return and reconcile. Store BOQ line ID, unit, approved qty/spec version, award and order refs; no editable authoritative BOQ or duplicate project authority.

- VA32-03: Artisan receives scoped trade package and reports attendance, material usage, work progress, completion evidence and own warranty. Vendor supplies goods/equipment and records delivery acceptance. Variations, milestone release and overall project approval require Professional/source; no new construction master contract in Provider.

**VA32-D — Data and invariants.** project_supply_links, boq_line_projections, requisitions, approved_material_allocations, site_receipts, usage_reconciliations, package_refs, scoped_acceptance_refs. No project-master table.

**VA32-A — Implement API and contracts.** Internal POST /internal/v1/vendor-artisan/project-supply/requests {source_domain,project_ref,boq_version,line_refs,approval_ref}; GET /project-supply/{id}; POST /project-supply/{id}/receipts,/usage; POST /artisan/work-packages/requests; source reads and grants in section 46.

**VA32-E — Events and workers.** project_supply.changed, material.received/consumed, trade_package.completed; source version reconcile, discrepancy queue; no construction certification event emitted by Provider.

**VA32-T — Acceptance gate.** Approved BOQ 1000 bags converted to split PO, delivery/usage bounds, expired approval/substitution denied, Artisan trade package and Professional independent evidence; no direct project master change or principal contractor self-certification. J35.

**V1.0 crosswalk:** 23, 24, 25, 26, 27, 28.

## 33 | Combined goods-and-services packages and checkout

**Owner / counterparts:** Provider Combined + Marketplace + Payment. **Dependencies:** 17–20,23–27,32.

- VA33-01: Same legal workspace with both ACTIVE roles may publish mixed supply-and-install, furniture+assembly, solar+install, equipment+operator or goods+maintenance packages. Cross-workspace vendor/Artisan pairing permitted only with both parties authorization and distinct contracts. A standalone product or service remains independently bookable. Never use BOTH as third authority.

- VA33-02: Create package version and component graph; explicit seller/provider refs, SKU/qty, service scope/rate, price/fee/delivery/tax breakdown, stock and worker/rental holds, dependency, cancellation/return/refund rules. Accept digest; create separate Vendor order, Artisan booking/job and rental/transport where needed. Compensate failed hold; no paid obligations silently canceled. Payment single approved collection or explicitly disclosed separate obligations; allocations cannot double count. Goods delivery does not auto-complete labour.

- VA33-03: When one role paused or verification expires, block new bundle, preserve active component obligations and use governed reassign/refund. Combined dashboard joins references, not duplicate ledger.

**VA33-D — Data and invariants.** mixed_packages, package_versions, package_components, bundle_quotes, combined_checkout_links, component_dependencies, saga_steps, allocation_refs.

**VA33-A — Implement API and contracts.** POST/GET P/combined/packages; POST /packages/{id}/publish; POST /combined/quotes,/holds,/confirm,/cancel; GET /combined/transactions/{id}; internal /combined/checkout with both role capability checks and source authorization.

**VA33-E — Events and workers.** package.published, combined.checkout.changed, component.changed; saga recovery/hold expiry and financial readback.

**VA33-T — Acceptance gate.** Solar kit+install one buyer checkout, 2 role records and one approved allocation; unavailable installer compensates stock; partial product return independent of service warranty; no double fees or All metrics. J36.

**V1.0 crosswalk:** 09, 15, 34, 39.

## 34 | Separate Vendor, Artisan and All dashboards

**Owner / counterparts:** Provider Combined + role modules. **Dependencies:** 06,17–33.

- VA34-01: Single-role workspace receives only applicable dashboard and permitted navigation. Dual-role workspace receives separate Vendor dashboard (store, products, orders, stock, warehouses, wholesale, manufacturing, procurement, equipment rentals, POS, deliveries, returns, customers, finance) and Artisan dashboard (services, jobs, bookings, quotes, calendar, workers, teams, attendance, recurring contracts, maintenance, evidence, warranties, earnings). All is a read/reporting view only, not another role.

- VA34-02: Role switch without logout; preserve selected workspace, default last authorized role. All shows consolidated revenue, orders/jobs, workforce, expenses, margins, alerts and shortcuts, separate metric definitions and freshness. No double-counting mixed components, no cross-entity balance aggregation, no unauthorized reporting. Shared CRM contacts only by authorized purpose; Artisan service history scoped separately.

- VA34-03: Expose backend capability and menu descriptors, actionable queues and filters (branch, role, date, currency, category); unavailable metrics UNKNOWN not 0; all actions same server authorization. No frontend development.

**VA34-D — Data and invariants.** dashboard_preferences, reporting_projections, metric_definitions, role_view_scopes, artisan_customer_relationships (purpose-bound).

**VA34-A — Implement API and contracts.** GET P/dashboard?workspace_id=&view=VENDOR|ARTISAN|ALL; PUT /dashboard/preferences; GET /capabilities; GET /artisan/customers; GET /combined/alerts. Response role, allowed_views, metrics with unit/as_of/source, queue_refs, permissions.

**VA34-E — Events and workers.** projection updates from order/job/finance events; reconciliation, freshness worker; no event needed for pure read switch.

**VA34-T — Acceptance gate.** Vendor-only cannot fetch Artisan/All unauthorized, both switches no logout; staff permission scope; mixed ₦1m goods+₦350k labour totals exactly once, disputed/unsettled metrics defined. J37.

**V1.0 crosswalk:** 34, 35.

## 35 | Commercial invoicing, expenses and financial read models

**Owner / counterparts:** Provider Shared + Payment. **Dependencies:** 17–34; 36 alongside.

- VA35-01: Invoice/credit note with line items, tax, discount, labour/materials, delivery, milestones, recurring, rental deposit and approved employee/authorized crew obligations. A/R and A/P commercial records, outstanding/overdue, partial/failed payments, expenses, cost allocation, inventory cost, approved package budget vs actual, margin and reports. Track off-platform evidence separately.

- VA35-02: Payment references and authoritative readback for collections, holds, allocations, fees, refunds, settlement, earnings, wallet and payouts. Verified beneficiary and payout destination changes require step-up and applicable maker/checker. Distinguish gross, fees, tax, holds, refunds and net; never create a second monetary ledger.

- VA35-03: Financial statement exports, income/tax information, branch/role/package profitability, reconciliation and exception queues; retain source reference and currency. No automatic statutory filing, licensed lending, payroll tax calculation or accounting compliance claim without appropriate rules/provider. Salary-style obligations permitted with authorized payout workflow, not invented payroll processing.

- VA35-04: Separate Vendor sale/rental/manufacture from Artisan service earnings. Record internal costs, taxes, payable/receivable, invoices and credit notes; shared reports roll up only within authorized legal workspace. No construction-contract ledger or general accounting claims.

**VA35-D — Data and invariants.** commercial_invoices, invoice_lines, credit_notes, receivables, payables, expense_records, cost_allocations, payment_refs, statement_projections, reconciliation_exceptions.

**VA35-A — Implement API and contracts.** GET/POST P/finance/invoices,/expenses; POST /invoices/{id}/issue,/credit-note; GET /finance/earnings,/wallet-readback,/statements,/reconciliation; POST /finance/payout-requests via Payment only.

**VA35-E — Events and workers.** invoice.issued, commercial.obligation.changed; financial readback/reconciliation, overdue reminders, export worker.

**VA35-T — Acceptance gate.** Partial payment, verified payout, cash vs verified collection, no duplicate journal, currency distinct, payout step-up, rejected payment remains unpaid. J38.

**V1.0 crosswalk:** 37.

## 36 | Payment integration and financial lifecycle

**Owner / counterparts:** Payment + Provider + Marketplace + Owner/Business/PM/Professional. **Dependencies:** 11–35; implement incrementally.

- VA36-01: Reuse Payment financial identities, ARTISAN/SERVICE_COMPANY compatibility, verified beneficiary authority, locked quotes, policy resolution, intents, allocations, holds, releases, refunds, financial cases, payout bindings and reconciliation. Add explicit Vendor/Artisan role/policy aliases or supported extensions only after auditing consumers, never bypass existing Payment rules. Payer initiates and authorizes checkout from own source. Provider may invoice, not debit a payer unilaterally.

- VA36-02: Policy families for goods, service labour, materials, mixed packages, wholesale, approved trade-job milestone, manpower, rental/deposit, manufacturing, recurring, delivery, POS and subscription/advertising where approved. Names are design proposals, not existing policy claims. Admin authoring, review, maker-checker approval, activation/effective version, preview, revocation and enforcement in Payment; configurable payer/bearer, calculation base, fee, tax, currency, cap and rounding. No hard-coded fee percentages.

- VA36-03: Collection confirmed by Payment; line-level allocation to verified recipients (vendor/company, permitted Artisan crew beneficiary, carrier, platform, tax as applicable), hold/release only on accepted evidence. Separate refundable deposit from revenue. Partial fulfilment, milestone, refunds/reversal, chargeback, dispute, withholding and settlement reconciliation. Prevent double charging commission or allocating gross more than collected. Each component has documented bearer and base; one mixed order can use different policies.

- VA36-04: Example only: NGN 1,000,000 materials + NGN 350,000 installation + NGN 150,000 delivery = NGN 1,500,000 before any additional disclosed charges. If policy charges 10% on materials only, fee is NGN 100,000, not automatically 10% of total. No actual rates approved. Lock exact breakdown before payer acceptance; Payment computes and confirms ledger result. Payouts only to verified destination; refunds do not silently double debit.

- VA36-05: Wallet, checkout, authorized recurring deductions, milestones, deposits and provider double end-to-end. Distinguish provider-verified payment from external cash acknowledgement. Internal collection/readback and refunds remain required in target scope; existing PM deferred J10 must be revisited with Payment owner. Live keys/financial licensing and rail activation separately tracked; if previously deferred internal Payment work cannot be completed, mark explicit DEFERRED_BY_DECISION only with confirmed scope, otherwise INTERNAL_BLOCKED. Never claim fully certified money movement from mocks or manual acknowledgements.

- VA36-06: Add/extend financial role and domain mapping only after auditing ARTISAN/SERVICE_COMPANY and financial identity/beneficiary ownership. New merchant person/company roles and policy families explicitly supported in Payment; preserve old wallet IDs and role bindings. Payment owns allocation, hold/release, refunds, settlement, beneficiary, payout and journals. Provider stores reference and readback, not wallet balance as authority.

- VA36-07: Transaction models: goods/wholesale/supply, Artisan job/recurring/manpower, rentals and refundable deposits, manufacturing deposits, delivery, mixed package, POS verified payments, approved subscription/ads only if activated. Source-specific payer/approval and evidence; price lock and policy version before payment. Finish internally testable J10 Artisan payment readback and refund pathways with actual Payment process and provider double; prior unrelated live PM rent activation stays separate.

**VA36-D — Data and invariants.** Payment financial identities, wallet links, policies, locked quotes, intents, allocations, holds, releases, refund cases, destination bindings (existing tables reused/extended); Provider payer_authorizations, payment_operation_refs, snapshots, reconciliation state.

**VA36-A — Implement API and contracts.** Reuse Payment /internal/v1/financial-identities, /beneficiary-authorities, /locked-quotes, /payment-intents, /allocations, /allocation-lines/{id}/hold, /allocation-releases, /refundable-deposits, /financial-cases, /refunds, /payout-destination-bindings. Provider internal /commerce/payment/authorize, /artisan/payment/authorize, /payment/readback; source payer initiates. Exact existing schema checked, extensions generated.

**VA36-E — Events and workers.** Consume authoritative payment/collection/allocation/refund/payout events with source-bound IDs, dedupe, readback; reconcile late/unknown outcome. Use existing Payment worker; no provider direct API in Provider.

**VA36-T — Acceptance gate.** Real Payment service + rail double for goods, mixed, rental deposit, manufacturing, recurring, Owner/Business Artisan, refund, partial hold/release, chargeback, payout, stale quote, invalid beneficiary, retries; journal balance and no double commission. J19, J21, J36, J38.

**V1.0 crosswalk:** 39.

## 37 | Configurable fees, subscriptions and Admin financial policies

**Owner / counterparts:** Admin + Payment + Provider. **Dependencies:** 36.

- VA37-01: Revenue opportunities: goods/materials, services, wholesale procurement, rental, custom manufacturing, recurring service, optional subscription, sponsored placements and Karryam transport. No mandatory monetization percentage or price assumed. Distinguish GMV from recognized platform revenue and net vendor earnings.

- VA37-02: Admin-configured versioned commercial/financial policy; display transparent payer/bearer, basis, rates and tax before acceptance. Subscription and advertising require explicit commercial activation, no blocking baseline workflows with invented subscription plan. If implemented as optional, include lifecycle, cancellation and payment controls; no paid ranking overrides eligibility or moderation.

- VA37-03: No fixed rate or subscription plan assumed. Separate fee policies by role, category, commercial model, payer/bearer, taxable base, caps, effective version, rounding and refund behavior. Use existing Admin financial policy maker/checker; Payment resolves exact version. Optional subscription/ads disabled until approved, never gate core testing on absent plan.

**VA37-D — Data and invariants.** Admin policy drafts/versions/approval; Payment families/policies; Provider commercial_policy_refs, fee_previews, optional entitlement_refs.

**VA37-A — Implement API and contracts.** Reuse /api/v1/admin/financial-policies, /submit,/approve,/activate,/preview,/revocation; Payment policy resolve; GET P/finance/fee-preview; no direct client policy mutation in Provider.

**VA37-E — Events and workers.** financial_policy.activated/revoked; policy cache invalidation/authoritative recheck; optional activation register.

**VA37-T — Acceptance gate.** Different material/labour rates, old lock remains immutable, maker/checker separation, no unapproved fee, no subscription required when not configured. J38, J34.

**V1.0 crosswalk:** 39, 49.

## 38 | Reviews, reputation, fraud and product authenticity

**Owner / counterparts:** Provider + Admin + buyers. **Dependencies:** 19–33.

- VA38-01: Verified relationship reviews per eligible completed order/job/rental/contract; owner, business, manager, tenant/customer only as source authorizes. Ratings for authenticity, quality, cost accuracy, punctuality, communication, cleanliness, workmanship, safety and warranty; no self-reviews, duplicates or paid fake reviews. Provider response, factual challenge and moderation/appeal.

- VA38-02: Metrics with denominators: quote variance, delivery/response time, no-show, cancellation, rework, warranty, complaint, completion and quality. Priority recommendations use verified eligibility and capacity; ads clearly labelled. Corrective actions, category restriction, suspension and reinstatement with audit; existing obligations remain.

- VA38-03: Detect/report fake vendor, counterfeit/unsafe goods, false stock, suspicious price, inflated quotation, falsified evidence, false progress, payment diversion, unauthorized substitution, fake review, duplicate refund and account takeover. Evidence and explainable flags route to Admin; no automatic unreviewed finding solely from AI.

- VA38-04: Product provenance, supplier/manufacturer references, batch/serial, certificates, evidence checks, recall handling, independent inspection references and verified payment readback. Conflict-of-interest declarations for related supplier, service provider, contractor and inspector; source approvals and restrictions enforce separation. Preserve immutable audit and evidence chain.

- VA38-05: Prevent unauthorized data disclosure and financial changes; alert customers on restrictions affecting active orders. Support investigation, corrective action, appeal and verified restitution. No promise of zero fraud or guaranteed returns.

- VA38-06: Separate Vendor product reviews and Artisan service ratings; company overview shows both without blending misleading scores. Verified purchase/job relation, no fake feedback, report counterfeit, unsafe goods, false stock, credentials, evidence, diversion or duplicated refund. No AI-only finding or guarantee.

**VA38-D — Data and invariants.** reviews, review_dimensions, review_responses, challenges, quality_metrics, fraud_reports, provenance_links, restriction_refs, recall_refs.

**VA38-A — Implement API and contracts.** POST P/vendor/reviews/{id}/respond; POST P/artisan/reviews/{id}/respond; POST /reviews/{id}/challenge; GET /quality/metrics; internal buyer review submission and /risk/report; Admin moderation case.

**VA38-E — Events and workers.** review.submitted/moderated, fraud.flagged, restriction.applied; metrics rebuild, recall notification and appeal SLA.

**VA38-T — Acceptance gate.** Verified buyer only, duplicate/self-review rejected, counterpart rating remains separate, product counterfeit/false evidence investigation, moderated restriction enforced without deleting history. J34.

**V1.0 crosswalk:** 40, 41.

## 39 | Insurance, incident protection and claims

**Owner / counterparts:** Provider + Admin + insurer adapters. **Dependencies:** 04,20,27,30.

- VA39-01: Public liability, employee, vehicle, equipment, job-related, goods-in-transit, product and workmanship insurance refs, coverage, issuer, dates, exclusions, evidence, verification/expiry and eligible disclosure. Category and job/source policy determines required coverage. Do not self-attest coverage or make unlicensed insurance offers.

- VA39-02: Incident and claim, claimant, approved scope, photos/documents, insurer inspection, repair/replacement, status and settlement reference. Insurer authority confirms decision and Payment confirms money. Warranty remains unless authorized resolution expressly replaces it; no invented claim payment. External insurer adapters optional activation with contract test and explicit pending state.

**VA39-D — Data and invariants.** insurance_policy_refs, coverage_versions, incident_records, claims, insurer_decision_refs, coverage_eligibility, evidence_links.

**VA39-A — Implement API and contracts.** POST P/insurance/policies,/claims; GET /insurance/claims/{id}; POST /claims/{id}/evidence,/refer,/record-outcome; verification and insurer contract; actual payout only Payment.

**VA39-E — Events and workers.** insurance.coverage.changed, incident.reported, claim.changed; expiry/claim reconciliation; external activation pending when no insurer.

**VA39-T — Acceptance gate.** Expired policy blocks high-risk new task, claim evidence scoped, insurer approval not fabricated, warranty obligations remain. J34.

**V1.0 crosswalk:** 42.

## 40 | Communications, alerts and context access

**Owner / counterparts:** Provider + CF Meet + Notification + Media. **Dependencies:** 02,17,23–33.

- VA40-01: CF Meet context per order, quote, job, rental, delivery, approved trade package, warranty or dispute; participant grants/revocation, purpose and access expiry. Text, photos, documents, voice notes, voice/video calls when supported; masked contacts, legal/preferred name, photo/logo, languages and preferences. Store context references, not duplicate message bodies. No general cross-customer access; close/revoke after authorization ends with applicable retention.

- VA40-02: Use existing CF Meet pinned contract; pending external activation means no fabricated conversation or join link. Adapter and contract tests, participant reconciliation and retry; no changes to CF Meet repo without separate permission. Support evidence access by authorized case staff only, not blanket chat surveillance.

- VA40-03: Notification templates for signup, invites, job/quote, expiry, stock, order, delivery, milestone, payment, recurring service, incident, warranty, disputes and privacy. Email, in-app/push, SMS/consent WhatsApp where activated; secure links and preference/quiet hours, mandatory security alerts, delivery readback, dedupe and retry. Provider double/capture evidence required; live channel keys separate.

**VA40-D — Data and invariants.** communication_context_refs, participant_grants, notification_preferences_refs, delivery_refs, template_keys; no duplicate chat store.

**VA40-A — Implement API and contracts.** POST P/communications/contexts {resource_type,resource_id}; GET /communications/contexts/{id}; POST /participants/revoke via authenticated adapter; GET /notification-status; Notification sends through existing routes.

**VA40-E — Events and workers.** context.participants.changed, notification.requested; grant reconcile, retries, expiry and event dedupe. CF Meet external contract version pinned; no fake join links.

**VA40-T — Acceptance gate.** Buyer/vendor and assigned worker context only, revoked employee denied, support evidence case scope, duplicate notification, missing channel/CF Meet outage does not invent success. J40.

**V1.0 crosswalk:** 43.

## 41 | Safety, privacy, offline field use and account closure

**Owner / counterparts:** Provider + Admin + Media + property source. **Dependencies:** 06,18–33.

- VA41-01: Risk-based safety checklists, PPE, hazardous condition reporting, stop-work, restricted work, safety qualification, incident escalation and customer/worker abuse reports. Do not dispatch unsafe or unqualified worker. Address/occupant details only after accepted job and active grant. Access revocation and staff changes enforced at source.

- VA41-02: Offline assigned job details, checklists, time/evidence capture and later sync using scoped device/actor operation IDs, version and conflict reconciliation. Encrypt sensitive device data by client contract, expire cached grants and allow server revocation. No offline high-risk approval, payout, stock override or bypass of expired authority.

- VA41-03: Consent, access/export/correction/restriction/erasure, legal hold and retention with audited decisions, minimize third-party data, secure Media export links, accessible preferences and assisted-service workflows with authorization. No sensitive logs or unbounded exports. Retain legally/contractually required records under policy; do not promise deletion contrary to holds.

- VA41-04: Orderly individual/company closure: open quote, order, rental, job, warranty, invoice, deposit, payout, dispute, contract and legal hold checks, handover/reassignment, residual obligations, revoke sessions/staff grants, unpublish and preserve history. Admin exception workflow with reason and policy, no silent deletion of debts or warranty rights.

- VA41-05: Closure per role and workspace; retain open obligations with restricted remediation. Accessibility, assisted service, communication preferences; no forced exposure of occupant contact. Offline device operation requires scoped grant, event version and conflict review.

**VA41-D — Data and invariants.** safety_checklists, incidents, offline_operation_queue, sync_conflicts, privacy_requests, retention_rules, legal_holds, closure_cases, handover_refs.

**VA41-A — Implement API and contracts.** POST P/artisan/jobs/{id}/incidents,/offline-sync; POST /privacy/requests; GET /privacy/requests/{id}; POST /workspaces/{id}/closure-requests; POST /roles/{id}/withdraw; Admin decision commands.

**VA41-E — Events and workers.** incident.reported, privacy.request.changed, role.withdrawal.changed; retention/hold, offline reconciliation and closure sweeps.

**VA41-T — Acceptance gate.** Unsafe task stop, revoked access, offline replay/conflict, legal hold blocks deletion, outstanding rental/job/claim prevents unconditional closure; worker removed but history intact. J29, J34, J40.

**V1.0 crosswalk:** 44.

## 42 | Analytics, reporting and optional AI

**Owner / counterparts:** Provider role modules + Combined + CF AI adapter. **Dependencies:** 34–41.

- VA42-01: Sales volume, revenue, margin, inventory turnover, slow-moving products, quote acceptance, completion/late delivery, cancellations, rework, complaint, warranty, worker capacity, package variance and repeat customers. Definitions, time zone, currency, denominators, filters and freshness documented; exclude failed/reversed transactions or disclose treatment. No fabricated numbers.

- VA42-02: Demand/replenishment, capacity and job matching recommendations; route suggestions, anomaly flags and operational forecasts. Optional CosmicForge AI integration with scoped data, consent, versioned requests/results and deterministic fallback; no secrets or unauthorized personal data; AI cannot approve payments, contracts, independent certifications, fraud findings or safety-sensitive decisions.

- VA42-03: Report role/branch/category metrics, inventory turnover, net and gross distinct, capacity and quality, time zone/currency/period definitions. Recommendations advisory; no automatic purchase, dispatch, regulated conclusion or fee approval.

**VA42-D — Data and invariants.** metric_projections, report_requests, export_refs, forecast_runs, recommendation_refs, metric_watermarks.

**VA42-A — Implement API and contracts.** GET P/vendor/analytics,/artisan/analytics,/combined/analytics; POST /reports/exports; GET /reports/exports/{id}; POST /analytics/recommendations where enabled.

**VA42-E — Events and workers.** report.ready, metric.projection.updated; periodic rebuild, export expiry, optional AI fallback.

**VA42-T — Acceptance gate.** All metrics reconcile to source and never double count mixed transaction, unauthorized branch denied, export expires, AI outage fallback. J37, J40.

**V1.0 crosswalk:** 38.

# Part V — 360° cross-service implementation

## 43 | Individual Owner — buyer authority and maintenance regression

**Owner / counterparts:** individual-owner-service + Provider. **Dependencies:** 14,17,23–33; implement counterparts during those sections.

- VA43-01: Preserve the Owner property, ownership, maintenance, delegated manager, asset and financial workflows. Current maintenance /request-quotes, /quotes, /change-orders, /completion, /job-events, /warranty-claim and /offline-payment remain canonical. Reuse approval rules and source events; no direct access to provider DB.

- VA43-02: Implement owner-facing discovery of Vendor goods/rental and Artisan services, product/RFQ checkout, materials procurement, delivery acceptance, returns/warranty claims, service quote acceptance and authorized bookings; owner records retain purchase/contract refs and payer authority. Confirm property, co-owner consent, exact scope/price, budget, approvals and live source version before forwarding. Authorized project supply only after source project and Professional BOQ exist. Extend project/BOQ linking only as needed; no duplicate project master.

- VA43-03: Persist source commands and typed projections; reconcile provider and Payment outcomes with existing owner financial records. Tenant reports do not establish financial authority. Handle source revoke/cancel, ongoing obligations, service evidence access and property assets. Close legacy PM J10 payment readback internally with real Payment double; no unrelated live rent activation.

**VA43-D — Data and invariants.** Owner: existing maintenance/assets/financial records; owner_supply_requests, approvals or equivalent source workflow extensions, provider_order_refs, package_refs, purchase_command_receipts, return/warranty projections. Provider retains seller records.

**VA43-A — Implement API and contracts.** Existing /api/v1/owner/maintenance/* preserved. Add /api/v1/owner/supply/catalogue, /quotes,/rfqs,/orders,/bookings,/rentals,/returns,/warranties; /orders/{id}/authorize,/accept-delivery,/cancel; /projects/{id}/supply where source project exists. Internal source grant + receipt readback. Map exact naming to existing route registry and publish parity.

**VA43-E — Events and workers.** Retain maintenance.request.created/updated.v1 and Artisan quote/job-event consumers; consume order, fulfilment, return, warranty and finance outcome with dedupe. Source command reconcile and grant revocation worker.

**VA43-T — Acceptance gate.** Owner direct repair and legacy PM delegated job still pass; owner purchases materials, partial delivery, return/refund, linked rental, co-owner/mandate denial, approved source evidence and confirmed payment; real processes. J19, J21, J26, J32, J35, J38.

**V1.0 crosswalk:** 46, 47.

## 44 | Business Operations — corporate procurement and governed work

**Owner / counterparts:** business-operations-service + Provider. **Dependencies:** 14–33; concurrent.

- VA44-01: Preserve existing Business organisation, property inventory graph, approval framework, maintenance/work-orders, preventive schedules, vendor_quote/provider_assignment partner transitions, service_contract and development project/milestone/snagging/warranty lifecycles. Property inventory is not merchandise stock. Reuse Business canonical approvals and partner transitions; add commercial procurement not duplicate property graph or financial ledger.

- VA44-02: Add employee/department/branch scoped catalogue search, RFQ/PO, wholesale and contract supply, equipment rental, scheduled deliveries, hotel/estate/facility supplies, service/manpower bookings, recurring service and return/warranty. Govern purchase budgets, exact approval digest, authorized signatory/step-up, policy and segregation of duties at commit. Provider executes; Business accepts goods, trade completion and authorized payments.

- VA44-03: Professional contractor/package grant connects Business development to Vendor/Artisan supply. Business remains project and budget authority. Reconcile project material quantities, approved substitutions, site receipts and contractor evidence. No direct Business DB from Provider.

**VA44-D — Data and invariants.** Business procurement_request/approval records, approved commitment refs, source command receipt, order/booking/rental projections, receipt and claim links; reuse existing tables where behavior equivalent.

**VA44-A — Implement API and contracts.** Existing /api/v1/business/maintenance,/work-orders,/preventive-maintenance,/assets,/professional-appointments,/projects/{id}/milestones preserved; add /api/v1/business/supply/catalogue,/rfqs,/purchase-requests,/orders,/rentals,/service-bookings,/returns,/warranties; POST /purchase-requests/{id}/submit,/approve,/commit; internal /business-supply/provider-commands and readback using existing convention.

**VA44-E — Events and workers.** Preserve maintenance.assignment.updated.v1, maintenance.quote.updated.v1 and signed provider_assignment/vendor_quote transitions. Consume order/receipt/return/finance outcomes; source approval and command reconcile worker.

**VA44-T — Acceptance gate.** Hotel purchases supplies, company-approved wholesale PO, recurring cleaning, site materials and crew; reject staff without scope, self approval, stale budget, duplicate award or unauthorized assignment; existing Business and PM E2E pass. J16, J27, J31, J35.

**V1.0 crosswalk:** 46, 47.

## 45 | Property Manager — delegated supplier and Artisan access

**Owner / counterparts:** property-manager-service + Owner/Business + Provider. **Dependencies:** 43–44 alongside feature work.

- VA45-01: Retain existing /artisans, /provider-matches, maintenance and quote, mandate and approval workflows; add Vendor goods/service/rental discovery, governed material requisitions, order status, returns/warranty and purchase/booking commands for approved property. Property Manager is not supplier merely because management account exists.

- VA45-02: Every PM operation binds live mandate, property/unit, permitted action, expiry, delegated role, cumulative spending limit, approval digest and source version. Owner/Business must re-authorize at commit. Direct PM-originated purchase never bypasses source approval. PM may inspect trade completion only within granted scope; no self-release, general property access or independent certification.

- VA45-03: Read source projections with freshness; handle revocation/transfer of manager, remaining orders, job access and residual handover. Preserve PM fee flows. Complete relevant J10 on-platform Artisan payment readback; retain prior deferred unrelated rent and live integrations as explicit register.

**VA45-D — Data and invariants.** PM source-linked requisition/order/booking/claim projections and command receipts, mandate scope/action extensions, spend commitment references; canonical spend tracked by Owner/Business.

**VA45-A — Implement API and contracts.** GET /api/v1/property-manager/vendors,/artisans,/supply-offers,/orders,/rentals,/warranties; POST /mandates/{id}/purchase-requests,/service-bookings,/rental-requests,/returns; GET /mandates/{id}/supply-commands/{command_id}; source typed approve/commit/readback routes in Owner/Business. No public client internal call.

**VA45-E — Events and workers.** PM/source mandate changed and provider events; invalidate revoked grants and reconcile pending source approvals. Reuse existing PM worker architecture.

**VA45-T — Acceptance gate.** Manager buys replacement pump/hires plumber within authorized cap; cap overrun, revocation between quote and commit, wrong property, stale approval, tenant access revocation, source cancellation and payment readback; original J10 real-process journeys preserved. J28, J32, J38.

**V1.0 crosswalk:** 46.

## 46 | Professional Services — construction boundary and required counterpart

**Owner / counterparts:** professional-services-service + Owner/Business + Provider. **Dependencies:** 23–32,43–44 concurrently.

- VA46-01: As explicitly clarified, general contractor and principal construction company registration, tender/contract, overall execution plan, full subcontracting, construction milestones, project coordination and handover belong to Professional Services. Owner/Business owns property/development master, budget, approvals and acceptance; independent professional inspection separate from principal contractor. Full unrelated Professional application scope remains its later assignment, but every endpoint, record, state transition and test needed to complete supply/trade journeys must be implemented now.

- VA46-02: Reuse existing professional profile verification, appointments, owner engagements, findings/report and certification; add verified principal contractor individual/company capability and scoped project engagement needed for this integration. Implement contract tender acceptance/source authorization for linked work, versioned technical specification/BOQ, approved trade package and material request, provider award/booking, source authority readback, site evidence grant, independent findings/reinspection and handover refs. No unapproved engineering judgement or official permit issuance; proof/role checked by Verification. Do not copy entire full construction project management into Vendor or Artisan.

- VA46-03: Principal contractor can procure as an authorized buyer, hire Artisan crews, rent equipment, track material and job outcomes. Contractor cannot impersonate independent certifier. Approval and milestone finance for principal contract remain in Professional/source and Payment; Provider supplies records only. Scope transfer register maps every original V1.0 23–28 requirement to Professional/source, or retained supply/trade portion; document which larger Professional-only features are explicitly assigned to future full Professional build, not omitted provider work.

**VA46-D — Data and invariants.** Professional: approved contractor capability, project_engagement_refs, tender/contract references and versions, approved BOQ/specification versions, material_request_refs, trade_package_refs, independent_inspection_assignments/findings, source_grants, command receipts; source project master unchanged.

**VA46-A — Implement API and contracts.** Reuse /api/v1/professional-services/appointments/{id}/findings,/report; /certifications/{id}/review,/certify,/reject; add /contractor-engagements,/construction-tenders,/contracts/{id}/boqs,/trade-packages,/procurement,/inspection-requests,/handover-references and exact source approval/readback needed for scoped journeys. Internal /internal/v1/professional-services/project-supply/authorization and /findings/readback; Provider /project-supply and /artisan/work-packages.

**VA46-E — Events and workers.** professional.contractor.engagement.changed, boq.approved, trade_package.authorized, inspection.finding.recorded (proposed v1 names); consume Provider material/job outcomes and source revoke; reconcile evidence and scope. No Provider-owned construction certificate.

**VA46-T — Acceptance gate.** Separate verified contractor and independent inspector; approved BOQ material RFQ, crew trade package, receipt/consumption, source accepts evidence, variation requires source approval, unrelated project ID and self-certification denied, final source inspection/readback. J35, J41.

**V1.0 crosswalk:** 23, 24, 25, 26, 27, 28, 46, 47.

## 47 | Marketplace / Customer — complete demand-side counterparts

**Owner / counterparts:** marketplace-service + Provider + Payment + property sources. **Dependencies:** 09–33 concurrently.

- VA47-01: Marketplace currently has 18 public operations for property demand; implement all required customer-side commerce and Artisan operations now, not UI and not waiting for later full Customer app. Keep existing property listings, manager discovery and property checkout isolated. Public browsing by role/category, canonical leaves, search facets, brand, condition, region, stock/availability, delivery/service coverage, room and construction stage collections. Listing detail and public profiles no private contact, occupant data or stock cost.

- VA47-02: Support saved products, wishlist, comparison, cart, multi-vendor checkout with product/variant, quantity/UOM, service booking, rental, mixed package and RFQ. Buyer controls consent, quote lock, payment, address, delivery/collection, order tracking, cancellations, returns, warranty, verified review, support and dispute. Source Owner/Business retains property permissions and responsibility; tenant/guest issue via authorized source. Buyer may be private consumer or authorized workspace source; validate identity and source grants.

- VA47-03: Marketplace creates demand and checkout group, sends authenticated source/quote/hold/confirm commands to Provider, Payment confirms; retry saga and compensate uncommitted holds. All data authoritative readback when price/stock/role sensitive. Preserve existing property checkout semantics and avoid generic catch-all endpoints.

**VA47-D — Data and invariants.** Marketplace catalogue projections, saved_items, comparisons, carts/cart_lines, checkout_groups, seller_order_refs, service_booking_refs, rental_refs, source_links, buyer_actions, receipt_refs, projection watermarks and saga state.

**VA47-A — Implement API and contracts.** GET /api/v1/marketplace/catalogue/categories,/products,/products/{id},/services,/rentals,/vendors/{id},/artisans/{id}; CRUD /saved-items,/comparisons,/commerce-carts; POST /commerce-checkouts,/checkout/{id}/quote,/hold,/pay,/confirm,/cancel; GET /orders,/bookings,/rentals; POST /orders/{id}/receive,/return,/review,/dispute; POST /service-requests,/warranty-claims,/rfqs. Separate property and supply checkout identifiers.

**VA47-E — Events and workers.** Consume Provider publication, stock/availability, order/job/rental, warranty and return outcomes and Payment readback; stale projection fallback, saga reconcile, wishlist availability alert optional.

**VA47-T — Acceptance gate.** Customer browses all 17 departments, dynamic filters, multi-vendor purchase, standalone Artisan booking, combined solar package, rental, delivery/return/warranty/review, failed checkout compensation and no cross-tenant leakage; real processes. J11–J13, J19–J22, J25, J36, J41.

**V1.0 crosswalk:** 46, 47.

## 48 | Verification Service — proof, category and role eligibility

**Owner / counterparts:** verification-service + Provider + Admin. **Dependencies:** 04–08,23,31,46.

- VA48-01: Reuse internal verification case APIs (create, evidence, submit, process, result, reverify, expire, manual assign/decision), existing approved IDENTITY, BUSINESS and PROFESSIONAL_CREDENTIAL schemas and caller policies. Extend verified subject types and scope for Vendor legal persons/companies, employee/worker qualifications, role/category commercial proof, equipment/product evidence and beneficiary attestations where supported. Inspect exact enums, adapters and policies before extending; do not overload professional credential for every product.

- VA48-02: Verification owns result; Provider owns capability evaluation based on authoritative verified result, expiry and policy. Common identity/KYB can satisfy both roles only with matching subject/issuer/scope; no fake or reused evidence across entities. Support manual review/appeals, version/evidence provenance, renewal/revocation. Admin delegates according to existing Verification authorization.

- VA48-03: Live registry/KYB, licensing and insurer data only through authorized providers; implement internal case flow with pinned double, actual human decision or supported provider; no pretend external attestation.

**VA48-D — Data and invariants.** Verification case type/policy definitions, subject scope, evidence records, expiry and manual-review routes (reuse); Provider verified case links, requirement scopes, result/version cache. No duplicate identity verification store.

**VA48-A — Implement API and contracts.** Reuse /internal/v1/verifications and /{verification_id}/evidence,/submit,/process,/result,/reverify,/expire,/manual-review/assign,/manual-review/decision. Extend caller allowlists and case contracts for Provider and required Professional role. GET readback by exact subject/case, reject mismatched refs.

**VA48-E — Events and workers.** Consume verification.verified/rejected/expired or actual repository families; signed source binding, case-version dedupe and refresh. Revoke eligibility immediately on authoritative read; projection repair.

**VA48-T — Acceptance gate.** Identity+CAC reuse, rejected second role, category-specific worker expiry, cross-entity evidence denial, reverify, manual maker/checker, no self-approval; real Verification/Media services. J04–J10, J33.

**V1.0 crosswalk:** 04, 46.

## 49 | Media & Document Service — evidence and access isolation

**Owner / counterparts:** media-document-service + Provider + source services. **Dependencies:** 04,10,19,23–33,46.

- VA49-01: Use Media-owned upload, metadata, scan/completion, status, access-policy, download URL and deletion. Catalogue photos public only after approved publication and safe classification. Private CAC/ID/qualification, contracts, photos of occupied homes, delivery proof, incident and claim evidence not public.

- VA49-02: Every evidence reference checked READY, owning subject/domain, purpose, source grant and media version; no unverified URLs or duplicate object store. Share time-limited evidence grants to authorized Owner, Business, PM, Professional or Admin case, revoke on context expiry; audit grant and legal hold. Independent inspection evidence separately owned by Professional.

- VA49-03: Keep existing Artisan-to-Owner ShareMediaWith behavior compatible; no public read of raw media object or storage secret. Object storage provider remains existing Media configuration; no new external R2 change assumed.

**VA49-D — Data and invariants.** Media existing objects/access policies and scan state; Provider purpose-bound media_refs, grant_receipts, evidence hash/metadata; no media blobs.

**VA49-A — Implement API and contracts.** Reuse /internal/v1/media/uploads,/media/{id},/status,/complete,/download-url,/access-policy,/deletion; Provider POST role offering/evidence link validates Media and requests grant; approved case exports use authorized Media URL.

**VA49-E — Events and workers.** media.ready, scanning, rejected/deleted as existing contracts; evidence readiness reconciliation, grant expiry and retention/hold worker.

**VA49-T — Acceptance gate.** Pending/foreign media denied, private evidence unavailable to anonymous store, authorized owner and inspector can read exact evidence, revoked/expired link denied, recall/closure retention enforced. J10, J12, J29, J35, J40.

**V1.0 crosswalk:** 43, 44, 46.

## 50 | Notification Service — recipient scopes, templates and delivery

**Owner / counterparts:** notification-service + Provider + source services. **Dependencies:** 02–49 as needed.

- VA50-01: Reuse Notification templates, recipients, channel preferences, push endpoints and status. Add typed template registry and safe recipient routing for OTP, onboarding, role/category review, staff invites, product moderation/recalls, stock, order, RFQ, shipment, rental, job/attendance, emergency, recurrence, quote/approval, payment, warranty, dispute, safety, privacy and security. No OTP leaked in logs/events; secure links require authorization.

- VA50-02: Channel selection based on preferences, consent and supported provider; mandatory security notifications handled by policy. Email, in-app/push, SMS and consented WhatsApp only where activated. Never fake delivery. Implement provider-double/capture tests and retries. No third-party keys required for core test.

- VA50-03: Do not send full property address or sensitive ID in insecure notification. Deduplicate by event/template/recipient/channel; expiration, delivery readback and failed delivery recovery.

**VA50-D — Data and invariants.** Notification existing templates, push endpoints, preferences, delivery records; Provider notification_requests, recipient_context_refs and status projection.

**VA50-A — Implement API and contracts.** Reuse /internal/v1/notifications, /notifications/{id}, /notifications/templates, /push-endpoints, /recipients/{domain}/{id}/preferences and endpoint scopes. Extend allowed provider recipient domain alias and templates; GET P/notifications/status and preference read/write through appropriate authority.

**VA50-E — Events and workers.** notification.queued/sent/failed as existing, provider outbox commands with no private fields; retry/backoff, idempotency and dead-letter/recovery.

**VA50-T — Acceptance gate.** OTP capture and expired code, staff invite, role approval, order/job changes, safety alerts and recall; duplicate event sends once; restricted recipient, disabled channel, failure and retry correct. J03, J08, J40.

**V1.0 crosswalk:** 43, 46.

## 51 | Admin — full Provider governance and case enforcement

**Owner / counterparts:** admin-service + Provider + all authorities. **Dependencies:** 08,37–50.

- VA51-01: Implement required APIs in existing admin-service now (backend only). Category/attribute and activity rule authoring, Vendor/Artisan/company/worker verification oversight, listing/product moderation, recall/restrictions, complaint queues, assignment, evidence, investigation, maker/checker, decision, remediation, suspension/reinstatement, appeals and audit reports. Verification remains authoritative for verification decisions; Admin uses approved routes.

- VA51-02: Complaints by customer, tenant/guest, owner, business, manager, worker or provider within verified relationship; categories quality, unsafe work, delivery, payment, warranty, counterfeit, fraud, review, privacy and contractual dispute. Case IDs/source refs, chronology, evidence and deadlines; restricted case views, lawful contact and documented decision.

- VA51-03: Admin decisions flow to owning service with authenticated evidence-bound command, idempotency, version, enforcement/readback and appeal. Payment decisions use financial cases, not admin direct ledger; no unverified arbitrary beneficiary change. Provider restrictions do not cancel active obligations without governed action. Build customer-facing and source filing/readback routes now, not only test-only internals.

- VA51-04: Create distinct role/category/product/service and company queues, complaints for product delivery/returns, Artisan workmanship/emergency, rentals, fraud, review/privacy/insurance and mixed cases. Use existing generic cases and financial policies; typed case source, authorized claimant relation, maker/checker where needed, evidence, severity, SLA, timeline, reasoned decisions, appeals and readback. Do not duplicate Verification or Payment authority.

- VA51-05: Execute decisions via owning service authenticated commands, source version and expected digest; confirm actual enforcement. Source-specific restriction vs global account suspension must be scoped; legacy Business account status call must be audited and restricted to lawful case/target, not widened. No frontend or centralized HQ repo modifications.

**VA51-D — Data and invariants.** Admin case families, assignments, decision proposals, actions, appeal and enforcement_receipts; Provider complaint/case_refs, restrictions, remediation and audit; Payment financial case refs.

**VA51-A — Implement API and contracts.** Reuse /api/v1/admin/cases, /{id}/claim,/propose,/decide,/return,/notes and financial policy routes. Add /api/v1/admin/vendor-artisan/accounts,/roles,/listings,/categories,/complaints,/recalls,/appeals and specific case transitions, internal /internal/v1/vendor-artisan/admin/decisions with signed exact target; buyer complaint routes in sources.

**VA51-E — Events and workers.** admin.case.decided, restriction.applied/readback, appeal.resolved; case SLA, enforcement retry, reconciliation and notification. No direct ledger or DB manipulation.

**VA51-T — Acceptance gate.** Fraud complaint and refund case real Admin+Payment+Provider, maker/checker, wrong target/version rejected, restrictions enforce new transactions, appeals/reinstatement, history and active obligations preserved. J34, J38, J40.

**V1.0 crosswalk:** 45, 46.

# Part VI — Repository, security and certification

## 52 | Gateway, shared packages, contracts and repository restructure

**Owner / counterparts:** Gateway + shared/go + all services. **Dependencies:** 01–51 (continuous).

- VA52-01: Target folder services/vendor-artisan-service with cmd/api,worker,migrate; internal/shared (identity/auth/onboarding/workspaces/roles/memberships/verification/permissions/branches/compliance/finance/audit), taxonomy, vendor (catalogue/pricing/inventory/warehouse/commerce/RFQ/manufacture/rentals/POS/logistics/returns/warranties), artisan (profiles/trades/services/quotes/booking/jobs/workforce/attendance/recurrence/maintenance/evidence/rework/warranties), combined (packages/reporting/dashboard), integrations, HTTP/repos/events/outbox/workers/compatibility, migrations/sql/tests, catalogue/vendor & artisan seed, schemas/units and manifest. Preserve existing runtime and imports until safe cutover; no duplicate modules running. Actual root uses shared/ not packages/. Actual apps/marketplace stays Customer app. Update paths in go.work, Go imports, Docker, tests and docs consistently.

- VA52-02: Use canonical P=/api/v1/vendor-artisan and old /api/v1/artisan routes routed to same service. Gateway trusts configured domain issuer, signature, audience, expiry and route/domain permissions; strips spoofed actor/role/org/service headers. New internal prefix /internal/v1/vendor-artisan not public. Old domain alias and event subjects explicitly authorized; no blanket service identity access. All protected actions recheck live role, category, membership and source grants.

- VA52-03: Reuse shared/go auth, jwt, sessions, permissions, serviceauth, domainkit, outbox, money, UUID conventions, errors, tracing and health. Update platform service/domain registry, contracts/public/internal/openapi, event schemas in contracts/events, scripts/contracts/generate_domain_services.py and relevant owner/business/PM/payment generators, Postman (05 Vendor & Artisan plus legacy), architecture docs, Makefile, service env, structure check, Backend/Contracts/Security/Images CI, promote config. Do not alter unrelated modules or weaken lint/architecture/security checks.

**VA52-D — Data and invariants.** No gateway DB. Domain alias/issuer mapping and service ACL config; Provider migration compatibility registry. No shared identity DB.

**VA52-A — Implement API and contracts.** P canonical role-specific endpoints in sections; old 23 public and 3 internal routes retained. Contract every method/path and DTO, auth, caller, role, error, idempotency, version, status and response examples. Shared request rules in Annex C. Generate OpenAPI/Postman from actual registrations or repository-standard generators and --check.

**VA52-E — Events and workers.** Service-domain/subject registry and NATS ACLs; legacy streams preserved, no accidental double publish; test source binding and audience. Update health/readiness and trace propagation.

**VA52-T — Acceptance gate.** Edge route parity, internal endpoint inaccessible via gateway, spoofed headers rejected, old/new issuer behavior, 12 images, standalone Go builds, generated contract parity, no cross-db or duplicate deployable. J01, J02, J39, J42.

**V1.0 crosswalk:** 48, 50.

## 53 | Events, workers, reconciliation and operational resilience

**Owner / counterparts:** Provider + every participating service. **Dependencies:** 01–52 (continuous).

- VA53-01: Each mutation uses transactionally consistent state/audit/outbox. Versioned event envelope with source service, event_id, aggregate_id/type/version, occurred_at, correlation/causation, payload schema, tenant scope where appropriate. Consumer validates source and schema, dedupes event_id, enforces ordering and authoritative readback for stale/gap; no arbitrary event authorizes spending. Legacy six schemas/subjects retained and mapped without duplicate effects.

- VA53-02: Workers: OTP/invite/session expiry; credential/insurance/category/role expiry; listing/schema reindex, stock hold and lot expiry, counts/reorder, quote and coupon expiry, manufacturing/WIP, shipment/carrier reconcile, rental overdue/inspection/maintenance, schedule/capacity/access expiry, recurrence/renewal, work evidence readback, emergency escalation, warranty/return/refund/payment/payout reconcile, Admin case SLA/enforcement, notifications/context grants, privacy/closure/retention, reporting/export and migration backfill. Each has interval/trigger, bounded batch, lease/lock, dedupe, retry/backoff, dead-letter or exception queue, replay/runbook and metrics. Use existing worker/outbox patterns.

- VA53-03: Use explicit saga for cross-service hold/confirm/pay/fulfil and compensating actions. UNKNOWN outcome -> read by command ID, not blind duplicate; distinguish accepted source action from local commit. Source unavailable fails closed for irreversible write, stale public read labelled. Readiness reports DB/broker and actual dependencies according to existing policy; no fake successful external service calls.

**VA53-D — Data and invariants.** outbox_events, processed_events, command_receipts, aggregate_versions, saga_steps, worker_leases/checkpoints, retries, exceptions, projection_watermarks, audit_events; unique event and command keys.

**VA53-A — Implement API and contracts.** Internal GET /internal/v1/vendor-artisan/commands/{id}, /reconciliation/{id}; authenticated support replay with authorized reason and bounded scope, no public arbitrary replay. /health,/ready and metrics per repo convention.

**VA53-E — Events and workers.** All proposed event names in sections normalized to repository naming/version .v1 and registered schema. Explicit producer, consumers, data-minimization, retry and DLQ evidence in implementation inventory.

**VA53-T — Acceptance gate.** Stop/restart workers mid-transaction, duplicate/out-of-order and foreign-publisher events, broker outage/recovery, Payment timeout, partial checkout failure, exactly once effect and no data leak, bounded lease recovery. J42.

**V1.0 crosswalk:** 48.

## 54 | Database design, state machines, security and migration integrity

**Owner / counterparts:** Provider + all affected services. **Dependencies:** 01–53 (continuous).

- VA54-01: Use Go/PostgreSQL/Goose/pgx/SQLC where repo uses them, NATS JetStream, REST/OpenAPI, existing Docker/shared libraries. UUIDv7 business IDs per current standard (taxonomy seed UUIDv5 deterministic exception); integer minor units with ISO currency and decimal quantities, UTC persisted plus original zone, explicit versions and immutable historical snapshots. Each microservice owns its DB; cross-service refs qualified by domain and ID, no cross-db foreign keys.

- VA54-02: Every write with actor and workspace scope (derived from membership, never trusted header), current role/category/worker/mandate, version and Idempotency-Key. Tenant scoped unique/FK constraints and query predicates, optimistic locking and transaction ordering. Sensitive changes require step-up and approval; no broad admin self-approval or arbitrary status mutation. Strict input length, enum, pagination, upload restrictions, secrets redaction, rate limits, privacy and purpose-bound PII. Prevent SSRF, injection, privilege escalation, broken object access and replay.

- VA54-03: Implement explicit lifecycle transition tables in code/DB checks (Annex C), per-action guards, terminal state rules, legal remediation and exception handling. Migrate empty DB and representative populated legacy 00004; preserve constraints/data and exact IDs, reversible pre-cutover migration where safe, backup/restore and rollback runbook. Do not use DROP to recreate live data. Expand/contract; keep legacy API/event compatibility until consumers verified.

**VA54-D — Data and invariants.** Section data families are mandatory logical entities. Agent writes exact column/type/PK/FK/unique/check/index/ownership catalogue and generated migrations per section before implementing API; no generic JSON blob for invariant-bearing records. Typed attributes may use validated schema JSON/typed indexes. Separate accounting projections from ledger.

**VA54-A — Implement API and contracts.** Standard DTO and error rules in Annex C; action-specific routes, not unguarded generic CRUD. Reject wrong domain/workspace/role/permissions; 401/403/404 as appropriate, 409 version/idempotency/state conflict, 422 invalid business schema, 429 rate limited, 503 dependency unavailable.

**VA54-E — Events and workers.** State and outbox/audit commit atomically; migration/rollback and recovery evidence; operational logs do not reveal OTP, PII, bank secrets or raw documents.

**VA54-T — Acceptance gate.** Migration/rollback/upgrade populated DB, cross-tenant IDOR, SQL injection, rate limits, replay, policy race, revoked worker and source grant, concurrency/stock/rental/job capacity, race tests, secret/dependency/security gates. J39, J42, J43.

**V1.0 crosswalk:** 48, 50.

## 55 | End-to-end certification and cross-service acceptance

**Owner / counterparts:** All 12 backend components. **Dependencies:** 01–54.

- VA55-01: Run all mandatory acceptance journeys in Annex D with actual service processes, isolated PostgreSQL databases, one JetStream broker, gateway, shared services and configured provider doubles where external live activation unavailable. Unit tests alone, mocked counterpart handlers or manually inserted completed state do not certify cross-service journeys. Real API/DB/event/worker transitions and readback required; test both success and negative paths.

- VA55-02: Maintain requirement matrix one atomic row per source bullet and new requirement with source mapping, owning code/data/API/event/worker/security and named tests/evidence. Baseline present is not DONE. Section-by-section gate: implement schema + migrations, handlers, permissions, contracts, workers, integrations both directions, unit/integration/contract tests and docs; mark closed only with evidence. Continue local work while CI queues; fix prior baseline failure and new regressions. Use Linux/WSL where needed; no test weakening.

- VA55-03: Run all existing Owner, Business, PM, Marketplace, Professional, Payment and foundation regression suites, SQLC drift, architecture and contracts parity, security and Docker build. Test synthetic load of at least 100 concurrent stock holds, conflicting rental and crew slots, role revocation during transactions, restart/replay; record throughput, latency, failures, test hardware, environment and invariant checks. This is a minimum proposed test floor, not production capacity claim.

**VA55-D — Data and invariants.** Evidence matrix and actual test logs, DB counts/digests, event correlation IDs, no secret exposure. Store generated implementation inventories and test results, no real customer data.

**VA55-A — Implement API and contracts.** All section routes and cross-service counterpart API parity verified by actual contract generation and tests. No test-only production endpoints or forced success status.

**VA55-E — Events and workers.** All event producers/consumers and worker catalogue proven at least one success, failure/retry and idempotent replay as appropriate; orphan command/queue check.

**VA55-T — Acceptance gate.** J01–J43 all mandatory internally; separate live external tests. Each row expected, actual, named tests, commit, evidence and status. Final five CI workflows required on exact final SHA. Section 56 closure.

**V1.0 crosswalk:** 50.

## 56 | Final staging closure, deployment readiness and handoff

**Owner / counterparts:** All services + CI. **Dependencies:** 55.

- VA56-01: Work staging only, backend only. Agent executes sections 01 to 56 in dependency order, implement cross-service counterparts concurrently where needed. No frontend, main/production promotion, VPS changes, external repo mutation or live provider enablement without separate authorization. Update deployment plan and Compose/env templates for safe staging readiness (configuration as code only); actual deployment not part of this assignment.

- VA56-02: Save this specification, seed JSON and generated requirement matrix to repository docs/specifications and catalogue/seed with checksums. Deliver architecture ADR, migration/compatibility/rollback, data catalogue, API/event/worker inventory, state machines, policy and security, cross-service cert, load results, progress log, deployment readiness and final report. Include exact counts, actual migration ranges, service-env alias and credentials references (no values), API/worker/migrate containers, broker ACL, gateway trust/JWKS, DB backup, health/readiness, smoke and rollback instructions.

- VA56-03: Push coherent staging changes and final code/document SHA; Backend, Contracts, Security, Images, Architecture structure all green on exact final SHA. Capture immutable digests for 12 deployables and workflow run URLs. If CI queued/red, report not certified; no rerunning unrelated workflows or weakening gates. Resolve observed Owner register 404 and preserve earlier PM certificates.

- VA56-04: Separate external activation register for live Paystack/approved rails, KYB/registry, CF Meet, Karryam, insurance, maps, AI, SMS/WhatsApp/push, permits/tax/licences, commercial fee plans, deployment and production. User-authorized prior PM S15-04/J08/J10 deferral recorded; internal Vendor-related refund and J10 readback now required with provider double, no silently broad deferral. No claim of live funds or deployed stack.

**VA56-D — Data and invariants.** Final matrix/status files, CI evidence, migration manifest, source reference mapping, immutable image digest list; no extra DB or microservice.

**VA56-A — Implement API and contracts.** Final inventory generated from repository routes; acceptance report links to source, contracts, test names and exact SHA. Deployment readiness scripts dry-run/test only.

**VA56-E — Events and workers.** Final check: outbox/backlog exceptions documented, no unexplained pending tasks, migrations reversible or restore-tested, live dependencies explicit.

**VA56-T — Acceptance gate.** Verdict only VENDOR_ARTISAN_BACKEND_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING when all internal rows DONE, all 43 journeys internally certified, legacy compatibility and five gates green. Approved deferrals: VENDOR_ARTISAN_SCOPE_COMPLETE_WITH_APPROVED_DEFERRALS — CERTIFICATION_LIMITED. Otherwise PARTIAL or CI_PENDING with exact blockers. No invented certification.

**V1.0 crosswalk:** 50.

# Annex A — Complete initial category seed directory

The category tree below and JSON are a proposed implementation seed based on Jiji public listings, the six supplied furniture screenshots and agreed property-only scope. Counts: 9 Vendor departments, 78 categories, 155 subcategories, 802 canonical product types; 8 Artisan departments, 44 categories, 49 subcategories, 287 canonical service types. Cross-links are navigation links, not duplicate listing IDs. Type names are labels; stable deterministic UUID and role/path in seed. Exact-name overlaps are linked conservatively, review contextual ambiguity before publication (e.g. commercial vs residential models). Do not publish unreviewed safety/legal policies. The taxonomy is extensive, not a claim to enumerate all possible future products; Admin extension is mandatory. Type attribute schema templates and explicit overrides in JSON are an implementation baseline; resolve applicability per leaf and test every schema, approve rule versions before listing publication. Candidate modes are not automatic permission. A category may permit RENTAL only after rental policy approval. Repeated product types can be visible in collections, not duplicate SKUs. [linked] indicates a canonical reference.

## VENDOR — Building Materials & Construction Supplies

**Cement, concrete & aggregates** (attribute template: cement)

- Cement: ordinary Portland cement, blended cement, masonry cement, white cement.

- Concrete & mortar: ready-mix concrete, dry mortar, repair mortar, grout.

- Aggregates: sharp sand, plastering sand, laterite, granite chippings, gravel, crushed stone.

- Additives: admixtures, concrete fibres.

**Blocks, bricks & masonry** (attribute template: building)

- Blocks: hollow blocks, solid blocks, interlocking blocks, lightweight blocks, glass blocks.

- Bricks: clay bricks, facing bricks, fire bricks.

- Masonry systems: retaining-wall blocks, paving blocks.

**Steel & reinforcement** (attribute template: building)

- Reinforcement: rebar, binding wire, steel mesh, welded mesh.

- Structural steel: beams, channels, angles, plates, hollow sections, metal profiles.

**Timber, boards & wood products** (attribute template: building)

- Timber: hardwood, softwood, treated timber, wooden beams, battens.

- Sheet products: plywood, MDF, HDF, chipboard, OSB, veneer, formwork boards.

**Roofing materials** (attribute template: building)

- Roof covering: aluminium roofing sheets, stone-coated roofing, zinc sheets, steel roofing, clay roof tiles, concrete roof tiles, shingles.

- Roof accessories: ridge caps, flashing, gutters, roofing membranes, roof fasteners.

**Ceilings, partitions & drywall** (attribute template: building)

- Ceilings: POP materials, gypsum boards, PVC ceiling panels, acoustic ceiling panels, suspended ceilings.

- Partitions: partition boards, plasterboards, ceiling grids, metal framing.

**Tiles, flooring & stone** (attribute template: building)

- Tiles: ceramic tiles, porcelain tiles, mosaic tiles, marble tiles, granite tiles.

- Flooring: vinyl flooring, laminate flooring, engineered wood flooring, terrazzo, epoxy materials, rubber flooring.

- Accessories: skirting, grout [linked], underlay, tile spacers.

**Paints & wall finishing** (attribute template: finish)

- Paint: interior paint, exterior paint, primer, emulsion, gloss paint, textured coating, varnish, wood stain.

- Wall covering: wallpaper, decorative wall panels, screeding compound, plaster, mouldings.

**Waterproofing, insulation & adhesives** (attribute template: finish)

- Waterproofing: damp-proof membrane, waterproof coating, sealant.

- Insulation: thermal insulation, acoustic insulation, mineral wool, polystyrene.

- Adhesives: tile adhesive, construction adhesive, silicone, expanding foam, bonding compound.

**Fasteners & construction hardware** (attribute template: hardware)

- Fasteners: nails, screws, bolts, nuts, washers, anchors, rivets.

- Fittings: brackets, clamps, structural connectors, hinges.

**Prefabricated building components** (attribute template: building)

- Precast: precast columns, lintels, slabs, staircases, wall panels.

- Modular: modular panels, portable cabins, site offices, container structures.

**External works & civil supplies** (attribute template: building)

- Paving & drainage: kerbs, interlocking paving, drainage channels, manhole covers, culverts.

- Civil materials: geotextiles, road-building materials, retaining systems, erosion-control products.

## VENDOR — Doors, Windows, Glass & Architectural Hardware

**Doors** (attribute template: fixture)

- Entry: entrance doors, security doors, fire-rated doors, garage doors.

- Interior: wooden doors, steel doors, aluminium doors, glass doors, PVC doors, sliding doors, folding doors.

- Accessories: door frames, seals.

**Windows** (attribute template: fixture)

- Window units: sliding windows, casement windows, fixed windows, louvre windows, tilt-and-turn windows, roof windows.

- Materials & accessories: aluminium frames, uPVC frames, insect screens, window fittings.

**Glass & glazing** (attribute template: fixture)

- Glazing: clear glass, tinted glass, tempered glass, laminated glass, double-glazed units, decorative glass, shower glass.

- Accessories: mirrors, glazing fittings.

**Gates, railings & fencing** (attribute template: fixture)

- Gates: entrance gates, pedestrian gates, gate hardware.

- Barriers: fencing panels, metal fencing, decorative railings, staircase handrails, balcony balustrades, pool barriers.

**Locks & door hardware** (attribute template: hardware)

- Locks: mechanical locks, smart locks, hotel card locks, cylinders, padlocks.

- Fittings: handles, door closers, access hardware, door seals.

**Architectural finishes** (attribute template: fixture)

- Facades: facade panels, cladding, decorative mouldings, cornices, columns, parapets.

- External features: pergolas, awnings, canopies, sunshades.

## VENDOR — Plumbing, Water & Sanitation

**Pipes & fittings** (attribute template: plumbing)

- Pipes: PVC pipes, PPR pipes, HDPE pipes, copper pipes, steel pipes.

- Fittings: elbows, tees, unions, reducers, couplings, flanges, valves, flexible hoses.

**Water supply equipment** (attribute template: powered)

- Storage: water tanks, pressure tanks.

- Pumps: surface pumps, submersible pumps, booster pumps, borehole pumps.

- Control: water meters, float valves, pressure controllers, pump accessories.

**Bathroom fixtures** (attribute template: fixture)

- Sanitary ware: toilets, washbasins, bathtubs, shower enclosures, shower trays, bidets, urinals.

- Fittings: taps, mixers, shower heads, bathroom cabinets, vanity units, bathroom accessories.

**Kitchen plumbing** (attribute template: plumbing)

- Sinks & taps: kitchen sinks, utility sinks, kitchen taps.

- Drain fittings: sink strainers, waste fittings, drain assemblies.

**Water heating** (attribute template: powered)

- Heaters: electric water heaters, solar water heaters, instantaneous heaters, storage heaters.

- Parts: thermostats, heating elements, heater accessories.

**Drainage & sewage** (attribute template: plumbing)

- Drainage: drain pipes, floor drains, inspection chambers, grease traps.

- Sewage: septic tanks, sewage pumps, wastewater treatment equipment.

**Water purification** (attribute template: powered)

- Treatment: water filters, reverse-osmosis equipment, water softeners, UV treatment systems, commercial treatment systems.

- Consumables: replacement cartridges, filter housings.

**Swimming pool equipment** (attribute template: powered)

- Pool systems: pool pumps, filters, lights, liners, ladders, covers, skimmers.

- Care: pool cleaning equipment, approved pool treatment products.

## VENDOR — Electrical, Energy, Lighting & Security

**Electrical installation supplies** (attribute template: electrical)

- Wiring: cables, wires, conduits, trunking.

- Devices: sockets, switches, junction boxes, distribution boards, circuit breakers, contactors, relays.

- Protection: grounding equipment, electrical connectors.

**Solar & renewable energy** (attribute template: solar)

- Generation: solar panels, solar water pumps.

- Conversion: hybrid inverters, solar controllers.

- Installation: mounting structures, solar cables, combiner boxes, complete solar systems, monitoring devices.

**Generators & power equipment** (attribute template: powered)

- Generators: petrol generators, diesel generators, standby generators, soundproof generators.

- Parts & control: alternators, control panels, automatic transfer switches, generator spare parts.

**Inverters, batteries & backup power** (attribute template: solar)

- Storage: lithium batteries, tubular batteries, deep-cycle batteries, portable power stations.

- Conversion: inverters, UPS systems, battery chargers, stabilizers, voltage protectors.

**Lighting** (attribute template: lighting)

- Interior: chandeliers, pendant lights, ceiling lights, spotlights, recessed lights, wall lights, table lamps, floor lamps.

- Lamps & exterior: LED strips, bulbs, floodlights, streetlights, garden lights, emergency lights, lighting accessories.

**Security & surveillance** (attribute template: electrical)

- Detection: CCTV cameras, surveillance recorders, video doorbells, alarm systems, motion detectors, security sensors.

- Access: intercoms, access-control systems, security accessories.

**Fire & life safety** (attribute template: safety)

- Detection: smoke detectors, heat detectors, fire alarm panels.

- Suppression & egress: fire extinguishers, sprinkler components, fire hoses, emergency signage, emergency lighting.

**Smart home & building automation** (attribute template: electrical)

- Controls: smart switches, smart thermostats, automation hubs, smart plugs, occupancy sensors.

- Automation: smart curtains, remote controls, automated lighting, energy-monitoring systems.

**Networking & building connectivity** (attribute template: electrical)

- Networking: network cables, routers, switches [linked], access points, network cabinets, fibre accessories.

- Building communications: intercom wiring, building communication equipment.

## VENDOR — Furniture, Home Accessories & Interior Living

**Furniture** (attribute template: furniture)

- Bedroom: beds & bed frames, bunk beds, headboards & footboards, mattresses, wardrobes, dressers & drawers, nightstands, dressing tables, vanities, make-up stations, bedroom sets, storage chests.

- Living room: sofas, sofa beds, corner sofas, recliners, armchairs, loveseats, coffee tables, side tables, poufs & footstools, TV stands & mounts, display cabinets, room dividers, frameless furniture, futons, futon frames & covers.

- Dining: dining sets, dining tables, dining chairs, benches, stools & bar stools, bar carts, sideboards & buffets, drinks cabinets.

- Office & commercial: office desks, home office desks, executive desks, office chairs, reception desks, conference tables, filing cabinets, workstations, lockers, training desks, pulpits & lecterns.

- Kitchen: kitchen cabinets & islands, cupboards, pantry cabinets, breakfast stools, kitchen trolleys.

- Outdoor: garden chairs, garden tables, patio sets, outdoor sofas, sun loungers, swing chairs, outdoor benches, hammocks.

- Shelving & specialist: bookcases & shelving, shelving units, shoe racks, bag racks, hat stands, CD & DVD racks, plant stands, trunks & chests, children's furniture, accessibility furniture, electric fireplace units.

- Parts: furniture legs, drawer slides, cabinet handles, replacement cushions, furniture covers, tabletops, casters, upholstery materials, furniture fittings.

- General: chairs, tables, furniture sets.

**Storage & organization** (attribute template: household)

- Containers: storage boxes, baskets, storage bags, under-bed storage.

- Organizers: shoe organizers, clothes racks, hangers, hooks, drawer organizers, jewellery organizers, closet organizers, laundry baskets, document organizers, utility shelving, cupboard organizers, bathroom organizers.

**Home accessories & decoration** (attribute template: household)

- Wall & display: wall art, paintings, picture frames, decorative mirrors, clocks, sculptures, ornaments, artificial flowers, vases, decorative trays, candleholders, decorative cushions, wall decorations, planters, room accessories.

**Bedding & home textiles** (attribute template: textile)

- Bedding: bed sheets, duvet covers, duvets, blankets, comforters, pillows, pillowcases, mattress protectors, bedspreads, mosquito nets.

- Linen: bath towels, hand towels, bathrobes, table linen.

**Curtains, blinds & window treatments** (attribute template: textile)

- Curtains: blackout curtains, sheer curtains.

- Blinds: roller blinds, vertical blinds, Venetian blinds, Roman blinds, motorized blinds.

- Accessories: curtain rails, curtain rods, curtain hooks, curtain accessories.

**Rugs, carpets & soft flooring** (attribute template: textile)

- Floor textiles: area rugs, Persian-style rugs, runners, wall-to-wall carpets, floor mats, entrance mats, bathroom mats, carpet tiles, underlays.

**Custom furnishings** (attribute template: furniture)

- Made-to-order: custom sofas, fitted wardrobes, custom kitchen cabinets, fitted shelving, personalized office furniture, custom upholstery.

## VENDOR — Home Appliances, Kitchen & Household Essentials

**Home appliances** (attribute template: appliance)

- Laundry & cleaning: washing machines, dryers, washer-dryers, vacuum cleaners, steam cleaners, irons, garment steamers.

- Home utility: sewing machines, water dispensers, appliance accessories.

**Refrigeration** (attribute template: appliance)

- Refrigerators: single-door refrigerators, double-door refrigerators, side-by-side refrigerators, mini-fridges.

- Freezing: chest freezers, upright freezers, wine coolers, ice makers.

**Cooking appliances** (attribute template: appliance)

- Major appliances: gas cookers, electric cookers, induction cooktops, built-in hobs, ovens, microwaves, extractor hoods.

- Countertop: air fryers, rice cookers, electric pressure cookers, grills, deep fryers.

**Small kitchen appliances** (attribute template: appliance)

- Preparation: blenders, mixers [linked], food processors, juicers, kitchen scales.

- Drinks & breakfast: kettles, coffee machines, toasters, sandwich makers.

- Other: food dehydrators, bread makers.

**Kitchenware & cookware** (attribute template: household)

- Cooking: pots, pans, baking equipment, cooking utensils, chopping boards, kitchen knives.

- Dining: cutlery, plates [linked], bowls, dinner sets, mugs, glasses.

- Storage: flasks, water bottles, food containers, kitchen organizers.

**Air conditioning, ventilation & climate** (attribute template: appliance)

- Cooling: split air conditioners, portable air conditioners, window air conditioners, central cooling systems, ceiling fans, standing fans, air coolers.

- Air quality: extractor fans, air purifiers, humidifiers, dehumidifiers, air filters.

**Home entertainment electronics** (attribute template: appliance)

- Media: televisions, home cinema systems, soundbars, speakers, projectors, home audio equipment.

- Accessories: television accessories, mounts.

**Household cleaning supplies** (attribute template: household)

- Manual cleaning: mops, brooms, brushes, buckets, dustpans, cleaning cloths, sponges, microfiber products, squeegees.

- Waste: waste bins, cleaning accessories.

**Household chemicals & consumables** (attribute template: chemical)

- Household cleaning: laundry detergents, dishwashing products, surface cleaners, floor cleaners, disinfectants, furniture polishes, air fresheners, toilet cleaners.

**Bathroom & laundry essentials** (attribute template: household)

- Bathroom: soap dispensers, bathroom organizers [linked], shower curtains, toilet brushes, bathroom scales, towel holders.

- Laundry: laundry baskets [linked], drying racks, laundry accessories.

**Appliance replacement parts** (attribute template: hardware)

- Replacement parts: filters [linked], appliance belts, thermostats [linked], heating elements [linked], replacement shelves, compressor parts, fan motors, remote controls [linked], compatible spare parts.

## VENDOR — Garden, Outdoor & Property Exterior

**Garden supplies** (attribute template: garden)

- Living plants: plants, seeds, grass, soil products.

- Accessories: artificial grass, flowerpots, planters [linked], approved fertilizers, approved garden-care supplies.

**Gardening tools** (attribute template: equipment)

- Cutting: lawnmowers, hedge trimmers, grass cutters, pruning tools.

- Manual: rakes, spades, wheelbarrows, garden tool sets.

**Irrigation** (attribute template: plumbing)

- Irrigation systems: hoses, sprinklers, drip-irrigation kits, watering equipment, irrigation controllers, garden pumps.

**Outdoor structures** (attribute template: fixture)

- Garden structures: gazebos, pergolas [linked], garden sheds, carports, outdoor shelters, parasols, awnings [linked], patio covers.

**Outdoor recreation & leisure** (attribute template: fixture)

- Outdoor leisure: residential playground equipment, outdoor exercise equipment, swings, garden trampolines, pool accessories, barbecue equipment.

**Property exterior maintenance supplies** (attribute template: equipment)

- Exterior care: pressure washers, drainage accessories, gutter-care products, outdoor cleaning equipment, outdoor storage, approved pest-prevention products.

## VENDOR — Tools, Construction Machinery & Safety

**Hand tools** (attribute template: hardware)

- General tools: hammers, spanners, wrenches, screwdrivers, pliers, chisels, hand saws, trowels, clamps [linked], socket sets, toolboxes.

**Power tools** (attribute template: equipment)

- Power tools: drills, impact drivers, grinders, sanders, rotary hammers, demolition hammers, saws, routers [linked], planers, polishers, heat guns.

**Measuring & testing tools** (attribute template: equipment)

- Measurement: tape measures, laser levels, spirit levels, multimeters, clamp meters, moisture meters, thermal cameras, pressure gauges, electrical testers, material-testing equipment.

**Welding & fabrication equipment** (attribute template: equipment)

- Workshop: welding machines, cutting equipment, welding accessories, fabrication tools, workbenches, bending equipment, workshop machinery.

**Heavy construction machinery** (attribute template: equipment)

- Earthmoving: excavators, bulldozers, loaders, backhoes, graders, compactors.

- Lifting & concrete: cranes, concrete pumps, concrete mixers, drilling rigs, lifting machinery.

**Scaffolding, access & lifting** (attribute template: equipment)

- Access: scaffolding systems, ladders [linked], access towers, construction hoists, aerial platforms.

- Handling: lifting slings, lifting accessories, material-handling equipment.

**Manufacturing machinery** (attribute template: equipment)

- Production: block-making machines, concrete batching equipment, woodworking machinery, panel saws, CNC woodworking equipment, metalworking machines, construction-related fabrication machinery.

**Personal protective equipment** (attribute template: safety)

- PPE: safety helmets, work gloves, safety footwear, eye protection, hearing protection, respiratory protection, high-visibility clothing, safety harnesses, workwear.

**Tool accessories & equipment spare parts** (attribute template: hardware)

- Consumables: drill bits, saw blades, abrasive discs, cutting wheels.

- Parts: replacement motors, filters [linked], hydraulic parts, hoses [linked], batteries, compatible attachments.

**Temporary construction-site equipment** (attribute template: equipment)

- Site utilities: portable toilets, site lighting, temporary barriers, site storage, mobile site facilities, temporary utility systems.

## VENDOR — Commercial, Hospitality & Facility Equipment

**Hotel & resort supplies** (attribute template: household)

- Rooms: hotel beds, hospitality furniture, linen, room accessories [linked], luggage racks, minibars, guest safes.

- Operations: housekeeping trolleys, hotel amenities.

**Commercial kitchen equipment** (attribute template: equipment)

- Cooking: industrial cookers, ovens [linked], commercial refrigeration, commercial freezers.

- Preparation & wash: food preparation tables, commercial dishwashers, serving equipment, kitchen ventilation systems.

**Commercial laundry equipment** (attribute template: equipment)

- Laundry: industrial washers, dryers [linked], pressing equipment, ironing stations, laundry-handling equipment.

**Retail & store fixtures** (attribute template: fixture)

- Shop fittings: display shelves, glass display cabinets, checkout counters, supermarket shelving, shopping baskets, trolleys.

- Checkout: POS equipment, commercial weighing scales.

**Office & business equipment** (attribute template: household)

- Office: office storage, whiteboards, printers, shredders, reception equipment, conference equipment, property-related office accessories.

**Lifts, elevators & escalators** (attribute template: equipment)

- Lifts: passenger lifts, goods lifts, accessibility lifts, escalators.

- Parts: lift components, doors, control systems, replacement parts.

**Commercial cleaning equipment** (attribute template: equipment)

- Cleaning machines: floor scrubbers, industrial vacuum cleaners, pressure washers [linked], sweepers, carpet-cleaning machines.

- Supplies: janitorial equipment, cleaning supplies.

**Facility engineering equipment** (attribute template: equipment)

- Plant: commercial HVAC equipment, industrial ventilation, building management systems, water-treatment plants, pumps, motors, facility-maintenance equipment.

**Accessibility & mobility fixtures** (attribute template: fixture)

- Access: ramps, grab rails, accessible bathroom fixtures, handrails, tactile surfaces, accessibility signage, property-related accessibility equipment.

## ARTISAN — Building & Construction Trades

**Masonry & bricklaying** (attribute template: trade)

- Masonry: block laying, bricklaying, concrete work, plastering, rendering, screeding, wall repairs, minor masonry work.

**Reinforcement & formwork** (attribute template: trade)

- Structural labour: steel fixing, reinforcement preparation, formwork installation, concrete shuttering.

**Roofing & waterproofing** (attribute template: trade)

- Roof & water protection: roof installation, roof repairs, leak detection, waterproofing, gutter installation, roof maintenance, damp treatment.

**Carpentry & joinery** (attribute template: trade)

- Carpentry: door fitting, wooden structures, cabinetry installation, fitted wardrobes, furniture assembly, wood repairs.

**Welding & metalwork** (attribute template: trade)

- Metalwork: welding, metal fabrication labour, gate installation, railing installation, metal repairs, assigned steelwork.

**Doors, windows & glazing** (attribute template: trade)

- Fitting: window fitting, door installation, glass replacement, aluminium installation, sliding-door repairs, garage-door fitting, glazing work, automatic door installation.

**Ceilings & partitions** (attribute template: trade)

- Fitting: POP installation, gypsum ceiling installation, PVC ceiling installation, suspended ceilings, drywall, partitions, ceiling repairs.

**Site preparation & earthwork labour** (attribute template: site)

- Site work: land clearing, excavation labour, trenching, backfilling, grading, demolition labour, debris handling.

**Scaffolding & site access** (attribute template: site)

- Scaffold support: scaffold assembly, dismantling, temporary access structures.

## ARTISAN — Finishing & Interior Installation

**Painting & wall finishing** (attribute template: trade)

- Wall finishing: interior painting, exterior painting, wall screeding, decorative painting, textured finishes, wallpaper installation, paint restoration.

**Flooring & tiling** (attribute template: trade)

- Floor and wall: floor tiling, wall tiling, marble fitting, granite installation, vinyl flooring, laminate flooring, epoxy flooring, terrazzo restoration, tile repairs.

**Furniture assembly & upholstery** (attribute template: trade)

- Furniture work: furniture assembly [linked], sofa repair, upholstery replacement, furniture restoration, cabinet fitting, on-site furniture modifications.

**Curtains, blinds & decoration installation** (attribute template: trade)

- Installation: curtain fitting, blind installation, curtain-rail fitting, wall-art mounting, mirror installation, decorative installations.

**Kitchen & bathroom fitting** (attribute template: trade)

- Fitting: kitchen cabinet fitting, countertop installation, bathroom accessory fitting, shower-enclosure installation.

## ARTISAN — Electrical, Energy & Mechanical Services

**Electrical services** (attribute template: technical)

- Wiring & devices: domestic wiring, commercial wiring, socket installation, switch replacement, lighting installation, electrical fault diagnosis, distribution-board work, electrical maintenance.

**Solar & backup power** (attribute template: technical)

- Solar work: solar panel installation, inverter installation, battery installation, solar maintenance, power-system troubleshooting, energy-system servicing.

**Generator services** (attribute template: technical)

- Generator work: generator installation, generator servicing, generator repairs, alternator repairs, preventive maintenance, backup-power servicing.

**Air conditioning & refrigeration** (attribute template: technical)

- Climate & cooling: AC installation, AC repairs, AC servicing, refrigeration maintenance, commercial cooling, ventilation work.

**Home appliance repairs** (attribute template: technical)

- Repair: washing machine repair, refrigerator repair, freezer repair, oven repair, cooker servicing, dishwasher repair, small-appliance servicing.

**Security system installation** (attribute template: technical)

- Authorized systems: CCTV installation, alarm installation, access-control fitting, intercom installation, smart-lock installation, security-system maintenance.

**Smart home installation** (attribute template: technical)

- Automation: smart-lighting setup, smart-device installation, building automation, sensor installation, home-network setup, TV installation.

**Lift & mechanical systems** (attribute template: technical)

- Qualified mechanical work: lift installation labour, elevator maintenance, escalator servicing, mechanical repair, equipment commissioning.

**Fire safety installation & maintenance** (attribute template: technical)

- Fire systems: smoke-detector fitting, fire-alarm installation, extinguisher servicing, fire-system maintenance, qualified fire-protection work.

## ARTISAN — Plumbing, Water & Sanitation

**Plumbing** (attribute template: technical)

- Plumbing: pipe installation, leak repairs, tap repairs, bathroom plumbing, kitchen plumbing, drain repairs, sanitation work.

**Borehole & water supply services** (attribute template: technical)

- Water systems: borehole drilling services, pump installation, pump repairs, water-tank installation, water-supply maintenance, water-system servicing.

**Drainage & sewage services** (attribute template: technical)

- Drainage: drain unblocking, septic-tank servicing, wastewater-system maintenance, drainage cleaning, sanitation services.

**Water purification services** (attribute template: technical)

- Treatment: water-filter installation, filter replacement, water-treatment system maintenance, purification-equipment servicing.

**Swimming pool services** (attribute template: technical)

- Pool service: pool cleaning, pump servicing, pool-equipment installation, pool maintenance, approved pool repair work.

## ARTISAN — Cleaning, Housekeeping & Hygiene

**Cleaning & hygiene services** (attribute template: cleaning)

- Residential: regular house cleaning, deep cleaning, move-in cleaning, move-out cleaning, apartment cleaning, kitchen cleaning, bathroom cleaning.

- Commercial: office cleaning, retail premises cleaning, hotel cleaning, resort housekeeping, industrial premises cleaning, janitorial services.

- Specialized: carpet cleaning, sofa cleaning, mattress cleaning, curtain cleaning, window cleaning, facade cleaning, floor polishing, pressure washing, roof and gutter cleaning.

- Construction: post-construction cleaning, post-renovation cleaning, site cleanup, construction debris handling.

- Laundry: laundry services, ironing, linen cleaning, housekeeping attendants, short-let turnover cleaning, holiday rental cleaning.

- Pest & hygiene: fumigation, termite control, bedbug control, rodent control, mosquito control, disinfection, preventive pest management.

## ARTISAN — Gardening & Outdoor Services

**Landscaping** (attribute template: trade)

- Landscape labour: lawn installation, garden preparation, planting, garden maintenance, landscape labour, exterior property improvements.

**Gardening** (attribute template: trade)

- Care: grass cutting, hedge trimming, pruning, weed control, plant care, recurring garden maintenance.

**Paving & exterior maintenance** (attribute template: trade)

- Surface work: interlocking paving installation, driveway repairs, pavement cleaning, outdoor surface maintenance, minor fencing repairs.

**Irrigation services** (attribute template: technical)

- Irrigation: sprinkler installation, irrigation maintenance, garden pump servicing, irrigation-system repairs.

## ARTISAN — Security & Property Operations

**Security manpower** (attribute template: manpower)

- Security staffing: licensed security companies, security guards, gate attendants, patrol personnel, property access attendants.

**Locksmith services** (attribute template: technical)

- Authorized access: lock installation, lock repair, key replacement, authorized emergency access, door-security maintenance.

**Facility services** (attribute template: trade)

- Facility support: general maintenance, building maintenance crews, facility support personnel, equipment servicing, recurring technical support.

**Waste management** (attribute template: site)

- Waste handling: household waste collection, commercial waste collection, recycling services, construction debris removal, authorized waste handling.

**Emergency property repair** (attribute template: technical)

- Emergency routes: urgent plumbing, urgent electrical repair, urgent locksmith, urgent roofing, urgent maintenance.

## ARTISAN — Manpower & Property Support

**General construction labour** (attribute template: manpower)

- Labour: general labourers, site helpers, material handlers, construction support workers.

**Skilled workforce supply** (attribute template: manpower)

- Crews: electrician crews, plumbing teams, masonry teams, carpentry crews, painting teams, welding teams, qualified workforce providers.

**Equipment operators** (attribute template: manpower)

- Operators: excavator operators, crane operators, forklift operators, concrete-equipment operators, lifting-equipment operators, qualified machinery personnel.

**Hospitality support manpower** (attribute template: manpower)

- Hospitality workers: housekeeping staff, laundry attendants, maintenance workers, groundskeepers, facility-support workers.

**Moving & relocation services** (attribute template: manpower)

- Relocation labour: packing, unpacking, loading, unloading, furniture disassembly, furniture reassembly, relocation manpower.

**Property caretaker & support services** (attribute template: manpower)

- Support: caretakers, property attendants, facility assistants, authorized on-site support workers.

## A2. Taxonomy research and deliberate boundaries

Reviewed 9 December 2026: Jiji Nigeria public sections https://jiji.ng/home-garden (furniture, lighting, storage, household accessories/appliances/kitchenware/chemicals, garden); https://jiji.ng/repair-and-construction and https://jiji.ng/building-materials (materials, energy, plumbing, tools, hardware); https://jiji.ng/building-and-trades-services (trade types and specialists); https://jiji.ng/cleaning-services (cleaning type/service includes). The user-provided screenshots show furniture type lists including beds, chairs, tables, sofas, shelving, storage, parts, wardrobe, room divider, TV stands and other types. These are reference observations, not a data export, not listing-count or demand estimates. Jiji combines certain contractors and professional services under trades; CosmicForge intentionally separates principal contracting and professional judgement. Exclude unrelated fashion, phones, personal vehicles, food and non-property goods. No copied listings or advertiser data.

## A3. Concrete attribute rules and seed checks

- All Vendor types: canonical category/type and schema version, brand/model when relevant, unit_of_sale, positive quantity, condition, dimension/weight as applicable, media and approved commercial mode. Product title/description, seller SKU, variant stock/price, delivery/return/warranty are separate domain fields. Furniture e.g. corner sofa width/depth/material/seating, mattress size; cement grade and bag weight, ready mix strength/UOM; solar panel watts/voltage, battery capacity/chemistry; split AC cooling capacity/brand/model; pipe diameter; equipment operating capacity/inspection. Attributes not relevant to a leaf hidden/rejected by published applicability rule. Used/refurbished allowed only after approved policy.
- All Artisan types: role/category schema, property type, pricing model, scope and service area, qualified worker where required, service capacity, materials included, emergency/recurring flags, warranty and availability. Cleaning area/frequency/supplies, crew headcount/shift/skill, electrical system/qualification and assessment, site work risk and access. Product stock/pricing fields never requested for Artisan service; service time/capacity never treated as product SKU stock.
- Seed importer validates parent graph, role, leaf/cross-link, stable IDs, unique slug, valid templates/attribute keys/options/units, exact counts, no duplicate canonical references, publication state and schema version. Dry-run diff and idempotent replay required. Add alias for Jiji/user terms without storing external listing IDs. Record schema changes and validate historical orders against accepted schema version.

# Annex B — Staging audit and compatibility register

## B1. Verified baseline and audit method

Read-only GitHub connector inspection on 9 December 2026: branch staging at ca288446a4edaacb7d19b73d7130635f25cc4bb2, tree 8d95d44c07bd77014964ab67597643958d435e81, 3,413 entries, untruncated. Reviewed complete repository path inventory, Artisan source/usecase layout and route registrations, original feature document, connected API contracts, architecture, PM certification, deployment plan and latest workflow/job logs. This is a targeted code/contract audit, not a local clone, every-line review, fresh test execution, provider activation or live VPS audit. Agent must reproduce and expand the baseline against the current SHA before making changes.

- Repository: https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/tree/ca288446a4edaacb7d19b73d7130635f25cc4bb2
- Current Artisan: services/artisan-service (44 tracked files, many empty scaffolding folders). Four migrations, 15 tables: 7 platform tables (domain_accounts, auth_sessions, auth_refresh_tokens, idempotency_records, outbox_events, processed_events, audit_events); work_requests, work_evidence, quote_requests, warranties; owner_work_requests, owner_work_quotes, owner_job_events; artisan_profiles. Confirm migration counts locally.
- Source: internal/usecases/artisan.go (Business assignments and quotes); owner.go (Owner work projections and job events); profile.go (trade credentials, verified directory, expiry); cmd/api, cmd/worker, cmd/migrate. Four integration test files including base helper; no full Vendor modules. Existing trade categories include plumbing, electrical, carpentry, masonry, painting, roofing, HVAC, appliance, cleaning, pest control, landscaping, security, generator, welding, tiling and general. Current profile has regions, skills, availability and indicative call-out fee, not a full price catalogue.
- Current migrations: 00001_platform.sql, 00002_artisan_work.sql, 00003_owner_work.sql, 00004_artisan_profiles.sql. Baseline uses domainkit ARTISAN role and password login/refresh; no verified company/staff system or broad commerce. New passwordless design is proposed, not current behavior.
- Current public contract: contracts/public/openapi/artisan.yaml, 23 operations; internal: contracts/internal/openapi/artisan-service-domain.yaml, 3 operations. Six existing event schemas. No vendor-service, vendor-artisan-service or standalone materials-commerce-service present. Current user-domain naming remains Artisan in docs/architecture/FINAL_ARCHITECTURE.md.

## B2. Existing interfaces that must remain compatible

Public prefix /api/v1/artisan. Preserve existing behavior during migration; add canonical Vendor & Artisan routes without exposing private internal operations. All existing 23 operations:

- POST /auth/register, /auth/login, /auth/logout, /auth/refresh; GET /me.
- GET and PUT /profile; POST /profile/verification and /profile/verification/refresh.
- GET /work-requests, /work-requests/{id}; POST /work-requests/{id}/accept, /decline, /arrive, /complete, /evidence (suffixes on same resource).
- GET /quote-requests; POST /quote-requests/{id}/submit; GET /warranties.
- GET /owner-work-requests, /owner-work-requests/{id}; POST /owner-work-requests/{id}/quotes and /job-events.

Internal prefix /internal/v1. GET /artisans/search (PM, Owner, Business; verified listed available with filters; no contacts); GET /work-requests/by-assignment/{id} (Business/Admin); POST /accounts/{id}/status (Business/Admin in existing route). Audit legacy global suspension authority and constrain to authorized case/target; do not broaden existing caller privileges. Preserve valid Business-scoped restrictions; globally suspend only through authoritative Admin governance.

Existing outgoing events (keep schema and source binding): artisan.account.registered.v1, artisan.credential.updated.v1, artisan.job.event_recorded.v1, artisan.quote.submitted.v1, artisan.quote.updated.v1, artisan.work_request.updated.v1. Incoming Owner maintenance.request.created.v1 and maintenance.request.updated.v1; Business maintenance.assignment.updated.v1 and maintenance.quote.updated.v1. Two upstream consumers. Business uses signed PartnerTransition provider_assignment and vendor_quote before local commit; handle remote success/local failure by stable command IDs and authoritative readback. Owner uses event projection and append-only quote/job records, including ATTENDED, PROGRESS, COMPLETION_SUBMITTED, INVOICE, PAYMENT_ACKNOWLEDGED, WITHDRAWN. Payment acknowledgement is not actual collection. Before/after evidence and Media sharing are existing features; audit all evidence paths, not only happy paths. Existing open Owner quote visibility includes eligible platform work, with incomplete trade/verification enforcement to be checked locally.

Preserve TestArtisanWorkLifecycleReportsToBusinessBeforeLocalCommit, TestOwnerWorkOpenQuotingAssignmentAndJobEvents, TestOwnerWorkOverRealJetStream and TestArtisanDirectoryFindsVerifiedListedArtisans. Preserve PM real-process Owner/Business maintenance journeys (TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess, TestPMJ10BusinessMaintenanceArtisanRealProcess), J11 independent professional path, cross-platform tests and existing upstream event contracts. Previous certification expressly deferred Payment readback for PM J10; it is not complete financial certification.

## B3. Monorepo service baseline (tracked files / SQL migrations)

- admin-service: 45 / 5; case, moderation and financial policy foundation. Add vendor-specific queues, enforcement, product/activity governance and appeals.
- artisan-service: 44 / 4; replacement target described above.
- business-operations-service: 513 / 47; property inventory graph, work orders, maintenance, provider assignments, quotes, assets, preventive schedules, projects/milestones/snagging/warranties, approvals. Public Business OpenAPI has 1,066 method/path operations including internal/webhook entries; this is contract count, not a claim all are public.
- individual-owner-service: 274 / 30; canonical maintenance, quotes, change orders, completion, offline payment, warranty claims, assets, ownership and delegated manager approvals. Existing domain OpenAPI contains maintenance/asset routes; preserve both owner OpenAPI contracts.
- marketplace-service: 48 / 6; 18 public operations; property listings, manager discovery, property quotes/checkouts, account. No complete product/cart/order/rental/Artisan customer experience.
- media-document-service: 34 / 1; authenticated uploads, status/scan, completion, access-policy, download and deletion. Reuse scoped access grants.
- notification-service: 54 / 8; delivery, templates, preferences, push and readback. Add Vendor-specific templates and recipient authorization.
- payment-service: 127 / 7; 90 internal operations; financial identities, policy resolution, beneficiary authority, locked quotes, intents, allocations, holds/releases, deposits, financial cases, refunds and payout destinations. Verify actual caller and policy support; existing APIs do not prove Vendor lifecycle implemented. Legacy role ARTISAN and SERVICE_COMPANY supported by historical payment architecture.
- professional-services-service: 43 / 4; 23 public operations, appointments, findings, report, certification, owner engagements, directory/credentials. Add required contractor engagement, approved BOQ/trade-package and independent inspection counterparts now; full Professional-only scope remains separate.
- property-manager-service: 148 / 24; 203 public operations including /artisans, /provider-matches, /maintenance and /maintenance-quotes; active mandate, delegation and source approvals. Earlier certification 150/154 done, 3 payment rows deferred, 1 CF Meet pending. Do not treat this as all external payments live.
- verification-service: 50 / 4; case/evidence/submit/process/result/reverify/expiry/manual review; add appropriate vendor/worker/product activity coverage and caller policies. API Gateway owns routing and token validation, no database.

## B4. Actual latest CI and deployment status

Latest staging head ca288446a4edaacb7d19b73d7130635f25cc4bb2 is a documentation/deployment-plan commit. Four workflows succeeded; Backend failed in end-to-end job 145020689669, step go test (tests/e2e). Log: owner_functional_test.go:25: register: 404 404 page not found; TestOwnerFunctionalJourneyWithRealServices failed. Logs also show consumer retry warnings and unclean Owner API exit; root cause not confirmed. Reproduce independently, inspect route/upstream readiness and process logs; fix cause or prove transient with repeat runs, not test deletion. Do not assume previous green SHA guarantees latest head. Previously certified PM code at 6f8115a and doc commit ba49b9e had five green gates.

- Backend (failure): https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/47322167571
- Failed E2E job: https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/47322167571/job/145020689669
- Architecture structure (success): https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/47322167466
- Contracts (success): https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/47322167491
- Security (success): https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/47322167615
- Images (success): https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/47322167574

Deployment plan docs/deployment/staging-vps-deployment-plan.md explicitly says planned, not executed; staging Compose lacks Artisan API/worker/migrate and its env template, among other all-service gaps. No live deployment is verified. Record required Vendor & Artisan env, dependencies, migrations, aliases and rollback in updated plan; do not apply it to VPS. Current repository source of truth: docs/architecture/FINAL_ARCHITECTURE.md, DATABASE_OWNERSHIP.md, AUTHENTICATION_MODEL.md, EVENT_ARCHITECTURE.md, INTERNAL_API_RULES.md; docs/product/payments/ARCHITECTURE_AND_AUTHORIZATION.md (historical, newer payment closure supersedes deferred descriptions); docs/implementation/property-manager-final-backend-certification.md, property-manager-cross-service-certification.md; contracts/public/openapi and contracts/internal/openapi; scripts/contracts/generate_domain_services.py (currently scans artisan usecases, folder 05 Artisan); gateway/api-gateway/internal/routing/routes.go. Pin links to audited SHA when recording evidence.



# Annex C — Implementation contract, security and authority rules

## C1. Common command and DTO contract (proposed baseline; align actual shared conventions)

Public authenticated actor: current domain JWT (Ed25519, configured issuer/audience), chosen legal workspace, membership and live role/category. Source-specific buyer routes derive buyer authority from source actor and property/workspace, not caller-supplied payer. Internal calls: signed service JWT with exact audience, allowed caller, actor_domain, actor_id, organisation_id where relevant, request_id, trace_id; use existing serviceauth delegation. Internal command request: command_id UUID, idempotency_key, source_domain, source_aggregate_type/id/version, workspace_ref, actor_ref, action, scope_ref, approval_ref/digest, expected_version, payload typed per action, correlation_id. No secret, raw OTP or private docs in events. Compare exact canonical scope digest and authorize before commit. Command receipt: command_id, status ACCEPTED|REJECTED|PENDING|UNKNOWN, result_ref, source_version, reason_code, trace_id, recorded_at; authenticated GET readback. Same idempotency key and same digest returns same receipt; different payload 409; pending retry reads existing state. All cross-domain refs typed (domain, kind, id), not cross-DB FK. HTTP 200/201/202 according to read/create/async, 400 syntax, 401 auth, 403 forbidden, 404 non-owned resource, 409 version/state/conflict, 422 invalid schema/business rules, 429, 503 dependency; use repo error envelope. Cursor pagination with stable sort and bounded size. Mutations versioned and auditable; no route accepts arbitrary payer, settlement, role, verified flag or status change.

## C2. Data and lifecycle invariants

The per-section logical data model is binding in behavior. Implement exact SQL migrations and constraints using repo conventions; choose names after inspecting existing schema. Common fields: id, workspace_id or legal subject ref, owning domain, aggregate version, created/updated, actor audit refs, status, correlation/idempotency. Amounts integer minor units with currency, quantity decimal + canonical unit, timestamps UTC with schedule TZ. No float money; no physical stock or capacity update without atomic movement/hold. Validate no overlapping reservations, quantity ceilings, double award/refund or negative stock. For audit and historical terms, retain accepted price/attribute/policy versions, evidence digest, source grant and approved scope. No duplicate canonical property, BOQ, construction contract or Payment journal in Provider.

- **Account:** PENDING_EMAIL -> ACTIVE -> RESTRICTED/SUSPENDED -> CLOSING -> CLOSED; recovery/reinstatement only governed. Closure preserves obligations.

- **Role/category:** REQUESTED -> EVIDENCE_REQUIRED/UNDER_REVIEW -> ACTIVE/REJECTED; ACTIVE -> PAUSED/SUSPENDED/EXPIRED/WITHDRAWING -> WITHDRAWN; renew/appeal via authorized case. Common proof failure restricts both as applicable.

- **Listing:** DRAFT -> IN_REVIEW -> PUBLISHED -> PAUSED/RESTRICTED/ARCHIVED; republish with current policy. Never publish if ineligible.

- **Quote:** DRAFT -> OFFERED -> ACCEPTED/REJECTED/EXPIRED/WITHDRAWN; accepted digest immutable; revise creates version.

- **Stock hold:** HELD -> CONFIRMED/RELEASED/EXPIRED; exactly one release; consume only confirmed. Transfer DISPATCHED -> IN_TRANSIT -> RECEIVED/EXCEPTION.

- **Order:** DRAFT/QUOTED -> HELD -> AWAITING_PAYMENT -> CONFIRMED -> PARTIALLY_FULFILLED/FULFILLED -> ACCEPTED/CLOSED; cancellation/return/dispute separate line-level state. Payment is separate.

- **RFQ/PO:** DRAFT -> OPEN -> AWARDED/PARTIALLY_AWARDED/EXPIRED/CANCELLED -> PO APPROVED -> PARTIALLY_RECEIVED/RECEIVED -> MATCHED/CLOSED; no overaward.

- **Manufacturing:** SPEC_DRAFT -> SPEC_ACCEPTED -> APPROVED -> SCHEDULED -> IN_PROGRESS -> QC_REVIEW -> PASSED/REWORK -> FINISHED -> DELIVERED; approved changes only.

- **Rental:** QUOTED -> RESERVED -> CONFIRMED -> OUT -> RETURN_PENDING -> INSPECTED -> CLOSED; damage/dispute and deposit separate; overdue and extensions governed.

- **Artisan job:** REQUESTED -> TRIAGED/QUOTING -> APPROVED -> ASSIGNED -> SCHEDULED -> ON_SITE/IN_PROGRESS -> COMPLETION_REVIEW -> COMPLETED/REWORK; cancelled/disputed managed with source. Keep legacy state mapping; no self-approval.

- **Recurring contract:** DRAFT -> ACTIVE -> PAUSED/TERMINATED/EXPIRED; each occurrence SCHEDULED -> ASSIGNED -> COMPLETED/MISSED/RESCHEDULED/CANCELLED with unique key; no duplicate invoice.

- **Warranty/return:** REQUESTED -> REVIEW -> APPROVED/REJECTED -> IN_PROGRESS -> RESOLVED or ESCALATED; return receipt, inspection, restock and refund separately idempotent. Timely claims survive expiry.

- **Financial:** Payment intents, allocations, holds, release/refund/payout states per existing Payment authority; Provider read models can be PENDING/CONFIRMED/FAILED/UNKNOWN only with authoritative reference. Never infer from fulfilment.

- **Case/closure:** OPEN -> ASSIGNED -> INVESTIGATION -> PROPOSED -> DECIDED -> ENFORCEMENT_PENDING -> RESOLVED/REOPENED/APPEALED; separate legal hold, active obligation remediation, exact maker/checker and readback.

## C3. Reallocation of V1.0 construction scope (mandatory boundary)

- 23 contracts/tendering: Professional principal contractor engagement/contract and source approval. Vendor retains procurement tender/supply agreement; Artisan retains trade quote.

- 24 execution workspace: Professional full construction plan, WBS, dependencies, site diary/RFI, construction risk/issue, subcontract coordination and overall schedule; Owner/Business project master. Provider retains own production, delivery, labour assignment and job evidence.

- 25 BOQ: approved design/BOQ from Professional/source; Vendor RFQ, PO, delivery, allocation, consumption reconciliation; no Provider-owned authoritative BOQ.

- 26 subcontracting: principal subcontract contract and overall subcontract authority Professional; Artisan manpower and assigned trade work package, worker/crew attendance/replacement, labour obligations retained.

- 27 milestones/variation: construction milestone/certification Professional plus source approval and Payment; Artisan job completion/authorized job change, Vendor supply change and return remain. Independent inspection separate from contractor.

- 28 completion/handover: overall construction snagging/commissioning/handover/defect liability Professional/source; product/installed-part/workmanship warranty, goods receipt, own trade completion, evidence/asset references remain Provider. All required scoped Professional counterpart functions for land-to-home journey implemented now; full unrelated Professional feature document not available and not silently invented. Record future Professional-only full-scope work in transfer register.

## C4. Repository layout and configuration

Current root verified: apps/, services/, gateway/, contracts/, shared/, integrations/, infrastructure/, postman/, scripts/, tests/, docs/, firebase/, go.work. Target changes (additive first; actual rename only after J39):

```text
services/vendor-artisan-service/
  cmd/{api,worker,migrate}/
  internal/shared/{identity,authentication,onboarding,workspaces,roles,verification,permissions,memberships,employees,branches,finance,compliance,audit}/
  internal/taxonomy/{nodes,attributes,schemas,units,aliases,versioning,moderation}/
  internal/vendor/{profiles,storefront,catalogue,products,variants,pricing,promotions,inventory,warehouses,orders,wholesale,procurement,suppliers,manufacturing,custom_orders,equipment,rentals,pos,fulfilment,logistics,returns,warranties,analytics}/
  internal/artisan/{profiles,trades,qualifications,services,pricing,discovery,bookings,job_requests,assignments,quotations,scheduling,manpower,workforce,attendance,emergency,recurring,contracts,maintenance,asset_servicing,field_operations,evidence,completion,rework,warranties,analytics}/
  internal/combined/{packages,checkout,dashboard,reporting}/
  internal/{integrations,http,repositories,events,outbox,workers,compatibility,observability}/
  catalogue/{vendor,artisan,schemas,units,seed-manifest.json}/
  migrations/  sql/  tests/{unit,integration,contract,migration,security,performance}/
  Dockerfile  go.mod  README.md
```

Audit all 11 service identities; change only the replacement service and affected references/consumers; target service env includes existing ARTISAN_SERVICE_URL alias and proposed VENDOR_ARTISAN_SERVICE_URL mapping to same runtime during transition, DB alias, Verification/Payment/Media/Notification/Admin/Owner/Business/PM/Professional/Marketplace endpoints, NATS_URL/subject prefix matching actual repository, keys/JWKS, Redis gateway, health/readiness, optional adapter env only when configured. Retain one DB and one runtime. Existing staging Compose plan is not applied; prepare configuration and dry-run tests, not deployment.

# Annex D — 43 mandatory real-process acceptance journeys

All journeys OPEN at specification issuance. Agent assigns exact named test(s), source refs, process setup, positive and negative assertions, event/DB/worker readback, evidence and status. Reuse existing test fixtures and actual provider double; no simulated counterpart success for internal certification. J01–J43 are minimum, split into more tests as necessary.

**J01 — Repository baseline and 12-component compatibility** (sections 01,52,54). Start at audited SHA, compare current staging; legacy API/internal caller/event and image count preserved; baseline register 404 reproduced and fixed; no duplicate service/database.

**J02 — Legacy Artisan identity migration** (sections 01–02,54). Populate 00004 profile/quote/job/warranty, upgrade and login with legacy compatibility; canonical routes same ID and idempotency; no automatic Vendor grant.

**J03 — Common email OTP and session security** (sections 02,50). New and returning user, OTP expiry/replay/brute force, refresh rotation, logout/revoke, step-up, recovery and no enumeration.

**J04 — Six first-registration paths** (sections 03–04,48). Vendor individual/business, Artisan individual/business, Both individual/business; correct labels, CAC/KYB vs individual proof, no third role.

**J05 — Dual role onboarding and independent approvals** (sections 03–05,48). Common proof reused, Vendor approved while Artisan pending then approved; no missing scope bypass; dashboard grants correct.

**J06 — Later role and category activation** (sections 05). Add Vendor to Artisan and reverse; add category, scope-specific review; pause/withdraw role while existing obligations remain.

**J07 — Individual/company workspaces and expiry** (sections 04–06,48). One identity personal and distinct companies, duplicate CAC rejected; revoke common proof and one trade credential; isolated workspaces/contracts.

**J08 — Company staff and role permissions** (sections 06,34). Vendor cashier, Artisan field worker, dual manager; invite, accept, scope, revoke, handover and no unauthorized payout.

**J09 — Complete taxonomy seed and dynamic schemas** (sections 07–08). All 17 departments/122 categories, canonical types, import twice, no cycles, valid cross-links and all schema validation.

**J10 — Admin category policy and versioning** (sections 07–08,48,51). Draft/approve/publish/retire, policy blocks listing and checkout, old order retains schema, maker/checker and invalid category rejected.

**J11 — Role-specific directory and search** (sections 09,47). Verified product/store and service profile, filters/category search, aliases, no private contact, stale listing fails authoritative check.

**J12 — Product and variant listing** (sections 10,49). Furniture/cement/solar/appliance dynamic form, media, SKU/barcode, variant and condition restriction, bulk import and recall.

**J13 — Pricing, wholesale and promotions** (sections 11,36–37). Tier boundary, MOQ, coupon concurrent use, price lock, currency/tax/fee snapshot, expired quote.

**J14 — Concurrent inventory and stock ownership** (sections 12). 100 holds for limited stock, expiry and release exactly once, lot/serial traceability and customer-owned stock not sold.

**J15 — Warehouse and pickup** (sections 13). Two locations, transfer in transit, receipt discrepancy, pickup authorization, stock reconciliation and branch isolation.

**J16 — Procurement RFQ and supplier purchase** (sections 14,43–44). Owner/Business/Professional approved BOQ RFQ, split award, purchase order, receipt/three-way match; quantity and confidential bids safe.

**J17 — Manufacturing and custom order** (sections 15). Approved cabinet measurement/spec, deposit, BOM, WIP and material movements, QC/rework, finished stock, delivery/installation separate.

**J18 — Equipment rent and operator** (sections 16,31,36). Serialized reservation, concurrent overlap, inspection, deposit, operator linked Artisan, damage/return/refund; maintenance blocks.

**J19 — Multi-vendor checkout and payment** (sections 17,36,47). Two seller orders from cart, signed quote hold, real Payment double, partial failure compensation, retry no duplicate collection.

**J20 — Delivery and logistics** (sections 18,47). Pickup, vendor delivery, carrier adapter quote/book/track/dedupe, partial delivery/shortage and recipient evidence; external unavailable explicit.

**J21 — Return, replacement and refund** (sections 19,36). Partial/full return, quantity/serial checks, no duplicate stock/refund, approved decision, Payment failure/readback, customer view.

**J22 — Product warranty and recall** (sections 20,38). Claim after closure, manufacturer warranty, recall stops new stock, replacement and routing to Artisan for workmanship.

**J23 — POS and offline sales** (sections 21). Cash/electronic receipt, stock cap, offline duplicate/conflict, shift close/variance, void/return; no fabricated wallet.

**J24 — CRM and supplier privacy** (sections 22,34,41). Walk-in and platform customer distinction, consent, scoped notes and supplier record, no identity linking or cross-tenant access.

**J25 — Artisan service publication** (sections 23,47). Verified plumber and cleaning agency publish fixed/quote services; wrong role denied; original trade mappings and booking forms.

**J26 — Owner legacy/new Artisan maintenance** (sections 24–27,43). Open request/quotes, exact accepted scope, named assignment, evidence, source completion, rework/warranty and Payment readback.

**J27 — Business legacy/new Artisan maintenance** (sections 24–27,44). Governed Business quote and assignment, provider partner transitions before local commit, timeout reconciliation, completion/rework.

**J28 — PM delegated procurement and maintenance** (sections 24–27,45). Live mandate, approved spend, owner/Business commit authorization, revoked grant and over-cap denied; real J10 regression.

**J29 — Artisan scheduling, attendance, changes and evidence** (sections 25–27,41,49). Check-in/out, worker replacement, offline queue, stale approval, change order, before/after Media, reject/rework; no self-release.

**J30 — Emergency repair** (sections 28). Urgent request and capacity, approved emergency cap, temporary intervention, ETA, escalation, surcharge and follow-up.

**J31 — Recurring service and preventive maintenance** (sections 29,44). Schedule with DST and restart, missed visit/replacement, source service contract, renewal/change/cancel, recurring invoice.

**J32 — Asset history and workmanship warranty** (sections 30,43–45). Authorized asset model/serial, parts and next due, claim/revisit/rework, timely claim retained, no duplicate warranty.

**J33 — Manpower and crew assignments** (sections 31,46). Individual vs company crew, qualification, shift/overlap, approved trade package, rejected principal construction contract and staff revocation.

**J34 — Admin trust, case, insurance and appeals** (sections 08,38–41,51). Counterfeit or unsafe work, verified review, policy/insurance scope, complaint, maker/checker, enforcement/readback, appeal and restriction.

**J35 — Professional contractor to material and trade procurement** (sections 32,43–46). Authorized principal contractor and separate independent inspector, approved BOQ/RFQ/PO, site receipt/consumption, trade package and source decision, no project master in Provider.

**J36 — Mixed package checkout** (sections 33,36,47). Solar goods+installation, stock and worker reservation, distinct line records, one approved payment and fee allocation, partial return/service warranty, compensation.

**J37 — Vendor, Artisan and All reporting** (sections 34,42). Single role isolated, dual switch without logout, role-specific and consolidated metrics, mixed totals once, branch permissions and freshness.

**J38 — Financial lifecycle and configurable policies** (sections 35–37,51). Actual Payment process + provider double; beneficiary verification, locked policy, collections, holds, releases, refunds, payouts, fees, no double commission; existing J10 internal readback.

**J39 — Compatibility cutover, migration and rollback** (sections 01,52,54). Empty and populated 00004 upgrade, restore/replay, old/new route alias, issuer/service ACL, source integrations and 12 images; no data loss.

**J40 — Communication, notifications, privacy and external outage** (sections 39–42,49–50). CF Meet context grants/revoke, Notification capture, signed evidence links, privacy/hold/closure, insurer/AI/channel fallback; no invented external success.

**J41 — Complete land-to-home integration** (sections 32,43–47). Use verified land/source project (existing property flow), Professional design/approved BOQ/contract reference, Vendor materials and furniture, Artisan trade job/installation, delivery, independent inspection/source handover refs, cleaning and recurring maintenance. No duplicate ownership or construction authority.

**J42 — Resilience, cross-service isolation and contract parity** (sections 52–54). Actual gateway and service auth, retries/outbox/replay/broker restart, stale source read, unauthorized actor/caller, exact generated contracts, legacy regression.

**J43 — Load, concurrency and final certification** (sections 54–56). 100+ concurrent stock holds, rental and crew conflict, role revoke under load, isolation, migration, race/security/build gates, final exact staging SHA all five workflows green.

# Annex E — Traceability, implementation evidence and closure

## E1. Original Artisan V5.0 crosswalk

- A01 — Provider Types and Service Categories: sections 03,05,07,23,31. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A02 — Registration, Security and Verification: sections 02–06,48. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A03 — Public Service Profile: sections 09,23,38. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A04 — Job Discovery, Invitation and Bidding: sections 24–26,42. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A05 — Job Details and Maintenance Triage: sections 24,28,30. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A06 — Quotation and Cost Breakdown: sections 25,33,35–37. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A07 — Scheduling, Access and Attendance: sections 26,28,31,41. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A08 — Work Execution and Evidence: sections 27,30,32,49. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A09 — Emergency Services: sections 28. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A10 — Recurring and Preventive Services: sections 29,30. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A11 — Property Asset and Warranty Features: sections 20,30,32. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A12 — Service Company Staff and Workforce: sections 06,26,31,34. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A13 — Invoices, Payments and Earnings: sections 35–37. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A14 — Ratings, Reputation and Service Quality: sections 38,51. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A15 — Communication and Notifications: sections 40,50. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A16 — Safety, Compliance, Privacy and Disputes: sections 39–41,51. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A17 — Offline Field Use, Accessibility and Account Closure: sections 06,21,26,41. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A18 — Insurance, Workmanship Protection and Claims: sections 20,30,39. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A19 — Primary User Journeys: sections 55; Annex D J04, J25–J33. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A20 — How the Platform Connects to the Ecosystem: sections 43–53. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

- A21 — Closing Product Summary: sections 01,34,55–56. Preserve every original bullet and map to atomic test/evidence rows. Original 21 sections retained in scope; no removal of independent worker, company, job, recurring, safety, warranty, payment or closure behavior.

## E2. V1.0 coverage and mandatory scope correction

- V1.0 01: 03.

- V1.0 02: 02, 03, 04.

- V1.0 03: 03, 05.

- V1.0 04: 02, 04, 05, 48.

- V1.0 05: 09.

- V1.0 06: 07, 08, 10.

- V1.0 07: 07, 10.

- V1.0 08: 11.

- V1.0 09: 17, 33.

- V1.0 10: 14.

- V1.0 11: 12.

- V1.0 12: 13.

- V1.0 13: 15.

- V1.0 14: 07, 23.

- V1.0 15: 23, 25, 33.

- V1.0 16: 24.

- V1.0 17: 25.

- V1.0 18: 26.

- V1.0 19: 27.

- V1.0 20: 28.

- V1.0 21: 29.

- V1.0 22: 30.

- V1.0 23: 32, 46 — principal construction ownership moved per Annex C3.

- V1.0 24: 32, 46 — principal construction ownership moved per Annex C3.

- V1.0 25: 32, 46 — principal construction ownership moved per Annex C3.

- V1.0 26: 31, 32, 46 — principal construction ownership moved per Annex C3.

- V1.0 27: 32, 46 — principal construction ownership moved per Annex C3.

- V1.0 28: 32, 46 — principal construction ownership moved per Annex C3.

- V1.0 29: 16.

- V1.0 30: 18.

- V1.0 31: 19.

- V1.0 32: 20, 30.

- V1.0 33: 06, 31.

- V1.0 34: 33, 34.

- V1.0 35: 22, 34.

- V1.0 36: 21.

- V1.0 37: 35.

- V1.0 38: 42.

- V1.0 39: 33, 36, 37.

- V1.0 40: 38.

- V1.0 41: 38.

- V1.0 42: 39.

- V1.0 43: 40, 49, 50.

- V1.0 44: 41, 49.

- V1.0 45: 08, 51.

- V1.0 46: 43, 44, 45, 46, 47, 48, 49, 50, 51.

- V1.0 47: 43, 44, 46, 47.

- V1.0 48: 01, 52, 53, 54.

- V1.0 49: 37.

- V1.0 50: 01, 52, 54, 55, 56.

## E3. Required repository artifacts and evidence

- docs/specifications/vendor-artisan-master-backend-v1.1.md and catalogue seed/checksum; architecture ADR, transfer register for Professional-only scope, compatibility plan and source inventory at current SHA.
- docs/implementation/vendor-artisan-requirements-matrix.json and generated human report; one atomic child per requirement group and every original V5.0 bullet, statuses OPEN/IN_PROGRESS/BASELINE_PRESENT/DONE/INTERNAL_BLOCKED/DEFERRED_BY_DECISION/EXTERNAL_PENDING, exact code/table/API/event/worker/permission/test/evidence and blocker. Initial JSON contains requirement groups, not completion claims.
- vendor-artisan-progress.md, database-catalogue.md, api-event-worker-inventory.md, state-machines.md, financial-policies.md, security-and-privacy.md, migration-and-rollback.md, cross-service-certification.md, load-results.md, staging-readiness.md, final-backend-certification.md. Update service READMEs, architecture/DB/auth docs, OpenAPI/JSON schemas, Postman, CI structure and deployment plan. Actual inventory with migration ranges/table counts, routes/callers, DTO/error/permissions, events producers/consumers, worker leases/retries, exact tests and test logs.
- Each section closure record: code diff, migration, positive/negative tests, contract parity, integration evidence and remaining dependencies. Local tests continue while CI queues; final SHA all gates green. No fake percentage, no blank TODO, no empty skeleton counted as complete. No credentials in docs or logs.

## E4. External activation and design decisions

Approved user decisions: one service, two roles and optional Both choice, role-first registration then Individual/Business, independent role/category verification, separate dashboards with All for authorized dual-role view, role extension without new login, Vendor sells/rents goods and Artisan supplies manpower, principal contractors in Professional. Design recommendations chosen in this document: logical vendor-artisan-service name and canonical prefix, physical DB stays artisan_db until safe cutover, email OTP matching PM pattern, taxonomy hierarchy/seed IDs and attribute templates, section/API/data names, worker patterns and 43 acceptance journeys. Exact field types, routes and migration names to be reconciled with source conventions while behavior mandatory. Commercial commission, subscription, legal/financial/risk policy values, live providers and production not approved by this document. Jiji research is public category sampling, not complete export. Audit is read-only complete tree + relevant service source/contract/CI inspection, not every-line review, local tests or VPS certification. Full original Professional feature doc unavailable in mounted sources; only user-approved scope boundary and actual existing Professional contracts are used, not invented historical requirements.

Separate external register: live Paystack/authorized financial rails and licenses; registry/KYB; CF Meet; Karryam; optional AI, maps, insurers, e-signature and physical access devices; notification channels; government permits, actual tax and licensure/condition policies; commercial rates; actual staging deployment and production promotion. Every dependency has owner, missing input, pinned contract/double, internal test, failure behavior, activation test and status. Previously deferred PM S15-04/J08/J10 documented; implement internal Provider-related refund and J10 readback now with Payment double; prior unrelated live PM rent activation stays separate. If internal deferral needs user decision, record exact approval; cannot be certified fully. End of specification.
