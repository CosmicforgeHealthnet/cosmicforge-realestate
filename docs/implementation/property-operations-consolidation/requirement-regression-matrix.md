# Property Operations requirements and regression register

Source baseline `12ede77a2df4c784309bd038a1b513e91fbe387f`. The [machine-readable register](requirement-regression-matrix.json) keeps source paths, row assessments and test evidence. Baseline coverage identifies existing behavior for retest through the new authority. Consolidation closes only with observed results.

## Workstreams

| ID | Requirement | Status |
| --- | --- | --- |
| [PO-01](../../../docs/implementation/property-operations-consolidation/master-plan.md#L130) | Baseline and dependency inventory | DONE |
| [PO-02](../../../docs/implementation/property-operations-consolidation/master-plan.md#L134) | Architecture and migration design | DONE |
| [PO-03](../../../docs/implementation/property-operations-consolidation/master-plan.md#L138) | Unified backend skeleton and platform registry | DONE |
| [PO-04](../../../docs/implementation/property-operations-consolidation/master-plan.md#L142) | Accounts, legal parties, verification and roles | IN_PROGRESS |
| [PO-05](../../../docs/implementation/property-operations-consolidation/master-plan.md#L146) | Canonical property, portfolio, inventory graph and ownership | IN_PROGRESS |
| [PO-06](../../../docs/implementation/property-operations-consolidation/master-plan.md#L150) | Shared property lifecycle and personal capabilities | IN_PROGRESS |
| [PO-07](../../../docs/implementation/property-operations-consolidation/master-plan.md#L154) | Enterprise business capabilities | IN_PROGRESS |
| [PO-08](../../../docs/implementation/property-operations-consolidation/master-plan.md#L158) | Delegated Property Manager workflows | IN_PROGRESS |
| [PO-09](../../../docs/implementation/property-operations-consolidation/master-plan.md#L162) | Cross-service integration closure (all other services) | IN_PROGRESS |
| [PO-10](../../../docs/implementation/property-operations-consolidation/master-plan.md#L166) | Compatibility, canonical API, events and worker cutover | IN_PROGRESS |
| [PO-11](../../../docs/implementation/property-operations-consolidation/master-plan.md#L170) | Full data migration and recovery rehearsal | DONE |
| [PO-12](../../../docs/implementation/property-operations-consolidation/master-plan.md#L176) | Unified mobile and frontend API handoff | IN_PROGRESS |
| [PO-13](../../../docs/implementation/property-operations-consolidation/master-plan.md#L180) | Security, performance and certification | IN_PROGRESS |
| [PO-14](../../../docs/implementation/property-operations-consolidation/master-plan.md#L184) | Final repository and staging readiness | IN_PROGRESS |

## Process journeys

| ID | Requirement | Status |
| --- | --- | --- |
| [POJ-01](../../../docs/implementation/property-operations-consolidation/master-plan.md#L241) | Existing Owner register/login, existing Business register/login and old API compatibility; historical Owner registration regression remains passing. | DONE |
| [POJ-02](../../../docs/implementation/property-operations-consolidation/master-plan.md#L242) | New individual onboarding and legal property owner verification. | IN_PROGRESS |
| [POJ-03](../../../docs/implementation/property-operations-consolidation/master-plan.md#L243) | New business onboarding and KYB/representative/corporate approval. | IN_PROGRESS |
| [POJ-04](../../../docs/implementation/property-operations-consolidation/master-plan.md#L244) | Verified person adds business workspace and personal workspace without duplicate account or automatic authority. | IN_PROGRESS |
| [POJ-05](../../../docs/implementation/property-operations-consolidation/master-plan.md#L245) | Legacy account conflict/linking proof, unresolved conflict, MFA recovery, old tokens and revoked session. | IN_PROGRESS |
| [POJ-06](../../../docs/implementation/property-operations-consolidation/master-plan.md#L246) | Employee invitation, multiple companies, branch/role limits, workspace switch/logout, revoked staff, no scope escalation. | IN_PROGRESS |
| [POJ-07](../../../docs/implementation/property-operations-consolidation/master-plan.md#L247) | Co-ownership, consent, personal representative and company authorization differ; rejected unauthorized title transfer. | IN_PROGRESS |
| [POJ-08](../../../docs/implementation/property-operations-consolidation/master-plan.md#L248) | Canonical property registry, unique qualified origin refs, duplicates requiring review, old property IDs, ownership/graph reconciliation. | IN_PROGRESS |
| [POJ-09](../../../docs/implementation/property-operations-consolidation/master-plan.md#L249) | Owner property listing, leads/viewing, rental/tenancy, deposits, utility and history. | IN_PROGRESS |
| [POJ-10](../../../docs/implementation/property-operations-consolidation/master-plan.md#L250) | Owner land sale/property transfer and Professional findings, source approval. | IN_PROGRESS |
| [POJ-11](../../../docs/implementation/property-operations-consolidation/master-plan.md#L251) | Owner shortlet availability, booking, cancellation and finance; concurrent reservation. | IN_PROGRESS |
| [POJ-12](../../../docs/implementation/property-operations-consolidation/master-plan.md#L252) | Business portfolio, hotel/room/asset graph, branch/department scope. | IN_PROGRESS |
| [POJ-13](../../../docs/implementation/property-operations-consolidation/master-plan.md#L253) | Business commercial supply, reservations, pricing/RMS and distribution rules. | IN_PROGRESS |
| [POJ-14](../../../docs/implementation/property-operations-consolidation/master-plan.md#L254) | Business hospitality/PMS, folio, business day, housekeeping, access, guest/CRM and offline flow. | IN_PROGRESS |
| [POJ-15](../../../docs/implementation/property-operations-consolidation/master-plan.md#L255) | Business development/project milestones, approved PO/approval, no principal contractor authority drift. | IN_PROGRESS |
| [POJ-16](../../../docs/implementation/property-operations-consolidation/master-plan.md#L256) | Existing employee multi-level approval, maker/checker, delegation and emergency scope; cannot self-approve. | IN_PROGRESS |
| [POJ-17](../../../docs/implementation/property-operations-consolidation/master-plan.md#L257) | PM personal owner mandate, approvals, appointments, rent/tenancy, revocation, expiry and handover. | IN_PROGRESS |
| [POJ-18](../../../docs/implementation/property-operations-consolidation/master-plan.md#L258) | PM corporate mandate, fee, letting/tenancy, hotel and maintenance; live source cap/readback. | IN_PROGRESS |
| [POJ-19](../../../docs/implementation/property-operations-consolidation/master-plan.md#L259) | PM transaction after revocation or expired mandate blocked despite stale projection; duplicate event/command safe. | IN_PROGRESS |
| [POJ-20](../../../docs/implementation/property-operations-consolidation/master-plan.md#L260) | Vendor & Artisan personal and company maintenance, quote and accepted scope, assignment, evidence, completion and rework/warranty; both existing Provider prefixes and old/new source references remain compatible. | IN_PROGRESS |
| [POJ-21](../../../docs/implementation/property-operations-consolidation/master-plan.md#L261) | Professional personal and corporate appointments, independent findings, Media evidence and source approval. | IN_PROGRESS |
| [POJ-22](../../../docs/implementation/property-operations-consolidation/master-plan.md#L262) | Marketplace both supply modes, no duplicate publication, price lock, canonical booking/checkout/cancellation, consumer replay. | IN_PROGRESS |
| [POJ-23](../../../docs/implementation/property-operations-consolidation/master-plan.md#L263) | Payment personal vs company identity/wallet separation, collections/deposits/fees/allocations/holds/releases/refunds/payout references; journal balance and no double action. | IN_PROGRESS |
| [POJ-24](../../../docs/implementation/property-operations-consolidation/master-plan.md#L264) | Legacy Payment intent/callback unknown or pending; replays reconcile across source ref changes. | IN_PROGRESS |
| [POJ-25](../../../docs/implementation/property-operations-consolidation/master-plan.md#L265) | Verification legal person/company/title/representative expiry and restriction; no skipped verification from migration. | IN_PROGRESS |
| [POJ-26](../../../docs/implementation/property-operations-consolidation/master-plan.md#L266) | Admin exact account/workspace/listing case, suspension, appeal, financial case and enforcement readback. | IN_PROGRESS |
| [POJ-27](../../../docs/implementation/property-operations-consolidation/master-plan.md#L267) | Media public listing vs private evidence, source grants, revoked access, legal holds/history. | IN_PROGRESS |
| [POJ-28](../../../docs/implementation/property-operations-consolidation/master-plan.md#L268) | Notification OTP/MFA/invite/booking/approval, recipient mapping and event deduplication. | IN_PROGRESS |
| [POJ-29](../../../docs/implementation/property-operations-consolidation/master-plan.md#L269) | CF Meet/adapters context grants and revocation where internally available, outage/failure with no fabricated external success. | DONE |
| [POJ-30](../../../docs/implementation/property-operations-consolidation/master-plan.md#L270) | Migration empty + populated source snapshots, counts/digests, FK integrity, legacy ID lookup, pending/completed records and history, repeat importer with zero duplicate effects. | DONE |
| [POJ-31](../../../docs/implementation/property-operations-consolidation/master-plan.md#L271) | Cutover dry run, offline snapshot/replay, worker lease fencing, interrupted import/resume/restore, rollback/recovery without lost writes. | IN_PROGRESS |
| [POJ-32](../../../docs/implementation/property-operations-consolidation/master-plan.md#L272) | Old and canonical route equivalence, source/caller isolation, wrong issuer/audience, spoofed actor/workspace header, internal route denied. | IN_PROGRESS |
| [POJ-33](../../../docs/implementation/property-operations-consolidation/master-plan.md#L273) | NATS duplicate/out-of-order/restart, inbox/outbox idempotency, pending jobs and unknown source result; no duplicate approvals/payments/alerts. | IN_PROGRESS |
| [POJ-34](../../../docs/implementation/property-operations-consolidation/master-plan.md#L274) | Concurrent capacity, availability, staff/approval revocation, conflicting booking and controlled load with measured invariant evidence. | IN_PROGRESS |
| [POJ-35](../../../docs/implementation/property-operations-consolidation/master-plan.md#L275) | Unified mobile login/workspace switch/onboarding, representative authentic backend interactions, negative permissions and isolated cache/deep link/push; preserve tested Owner mock functionality until replaced. | IN_PROGRESS |
| [POJ-36](../../../docs/implementation/property-operations-consolidation/master-plan.md#L276) | Full regression of all original Owner, Business, PM, Vendor & Artisan and other affected cross-service tests, generated contracts, DB/Go/security/architecture/Images; final topology and exact SHA all five workflows green. | IN_PROGRESS |
| [POJ-37](../../../docs/implementation/property-operations-consolidation/master-plan.md#L277) | Source-specific Vendor purchase and wholesale RFQ: personal and company purchasing, staff permissions and budget approval, exact quote/policy digest, competing purchase and supplier isolation; no duplicate source commitments. | IN_PROGRESS |
| [POJ-38](../../../docs/implementation/property-operations-consolidation/master-plan.md#L278) | Multi-vendor and mixed goods/installation checkout: real Marketplace, Provider, Property Operations and Payment processes, current price, concurrent stock holds, approval and compensation, separate seller/installer allocations, signed readback and original-instrument partial refund. | IN_PROGRESS |
| [POJ-39](../../../docs/implementation/property-operations-consolidation/master-plan.md#L279) | Equipment rental and custody: approved personal/company and PM-delegated rent, operator assignment, delivery/collection and return inspection, deposit/charge treatment, denied mismatched scope, remedy and cancellation. | IN_PROGRESS |
| [POJ-40](../../../docs/implementation/property-operations-consolidation/master-plan.md#L280) | Project procurement and land-to-home journey: Professional principal contractor and independent inspector, approved BOQ/trade package, Vendor supply and Artisan execution, evidence and milestones, accepted payments and completion against canonical property and project references. | IN_PROGRESS |
| [POJ-41](../../../docs/implementation/property-operations-consolidation/master-plan.md#L281) | Recurring maintenance, emergency repairs and fieldwork: different workspace authority, PM cap and mandate expiry, crew delegation, visit rescheduling, evidence, consent and warranty; revoked scope blocks new execution without losing existing work. | IN_PROGRESS |
| [POJ-42](../../../docs/implementation/property-operations-consolidation/master-plan.md#L282) | Dual Provider roles and legacy identity: verify independent Vendor/Artisan grants, source actor signatures, canonical and legacy Provider route aliases, unchanged Provider account/session IDs, issuer, actor domain, outbox event IDs and database owner. | IN_PROGRESS |
| [POJ-43](../../../docs/implementation/property-operations-consolidation/master-plan.md#L283) | Return, warranty, POS and financial reconciliation: partial goods return, original payment reference, deposit/settlement readback, paid order during source migration, grants withdrawn with obligations retained; no stock or money duplicates across aliases. | IN_PROGRESS |
| [POJ-44](../../../docs/implementation/property-operations-consolidation/master-plan.md#L284) | Provider migration, worker and consumer recovery: upgrade/restore through actual migration head 208 or later, preserve all original records, pending jobs and offsets, signed source alias resolution, replay and duplicate/out-of-order events; validate no backlog or unexplained dead events in test fixture. | IN_PROGRESS |
| [POJ-45](../../../docs/implementation/property-operations-consolidation/master-plan.md#L285) | Provider concurrency gates: repeat all four documented contention scenarios (stock, crew allocation, rental and role pause), inspect current named tests, verify expected conflicts/denials and timing; refresh generated inventory and preserve all mapped requirement and V5 evidence. | DONE |
| [POJ-46](../../../docs/implementation/property-operations-consolidation/master-plan.md#L286) | Exact-SHA Provider compatibility and release evidence: every original J01–J43 and associated named test passes as applicable to consolidated topology; confirm all 428 groups and 133 V5 checks still mapped, Provider and Marketplace web builds/API compatibility, 11 final immutable images and 10 database owners, strict evidence collector and current run/artifact hashes; live providers remain pending. | IN_PROGRESS |

## Individual Owner source groups

| ID | Requirement | Status |
| --- | --- | --- |
| [IO-SEC-00](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L41) | Document status, authority and reading guide | BASELINE_PRESENT |
| [IO-SEC-01](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L77) | Executive implementation mandate | BASELINE_PRESENT |
| [IO-SEC-02](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L110) | Service architecture and hard boundaries | BASELINE_PRESENT |
| [IO-SEC-03](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L182) | Domain decomposition | BASELINE_PRESENT |
| [IO-SEC-04](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L238) | IDs, references, money and time | BASELINE_PRESENT |
| [IO-SEC-05](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L250) | Authentication, owner roles and authorization | BASELINE_PRESENT |
| [IO-SEC-06](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L289) | `individual_owner_db` logical data model | BASELINE_PRESENT |
| [IO-SEC-07](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L432) | Canonical domain state machines | BASELINE_PRESENT |
| [IO-SEC-08](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L552) | Public API surface (`/api/v1/owner/*`) | BASELINE_PRESENT |
| [IO-SEC-09](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L716) | Internal service API contracts | BASELINE_PRESENT |
| [IO-SEC-10](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L744) | Event catalogue and Marketplace projections | BASELINE_PRESENT |
| [IO-SEC-11](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L793) | Background workers and scheduled jobs | BASELINE_PRESENT |
| [IO-SEC-12](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L823) | Cross-service and external integration contracts | BASELINE_PRESENT |
| [IO-SEC-13](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L859) | Product-section implementation map (V5 sections 1–30) | BASELINE_PRESENT |
| [IO-SEC-14](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1330) | Primary end-to-end journeys | BASELINE_PRESENT |
| [IO-SEC-15](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1391) | Engineering additions required for completeness | BASELINE_PRESENT |
| [IO-SEC-16](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1429) | Security, privacy and data protection implementation | BASELINE_PRESENT |
| [IO-SEC-17](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1456) | Financial architecture and Payment Service dependency | BASELINE_PRESENT |
| [IO-SEC-18](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1477) | Reliability, observability and recovery | BASELINE_PRESENT |
| [IO-SEC-19](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1499) | Configuration and secrets | BASELINE_PRESENT |
| [IO-SEC-20](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1529) | Migrations, Docker, deployment and branch flow | BASELINE_PRESENT |
| [IO-SEC-21](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1541) | OpenAPI and Postman frontend handoff | BASELINE_PRESENT |
| [IO-SEC-22](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1556) | Test and certification matrix | BASELINE_PRESENT |
| [IO-SEC-23](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1605) | Implementation workstreams and closure order | BASELINE_PRESENT |
| [IO-SEC-24](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1652) | Final acceptance checklist | BASELINE_PRESENT |
| [IO-V5-01](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L863) | Owner Role and Dashboard | BASELINE_PRESENT |
| [IO-V5-02](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L879) | Registration, Security and Personal Verification | BASELINE_PRESENT |
| [IO-V5-03](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L895) | Owner Banking, Payout and Tax Profile | BASELINE_PRESENT |
| [IO-V5-04](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L910) | Ownership and Authority Records | BASELINE_PRESENT |
| [IO-V5-05](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L927) | Permanent Property and Portfolio Records | BASELINE_PRESENT |
| [IO-V5-06](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L943) | Property Verification and Listing Authenticity | BASELINE_PRESENT |
| [IO-V5-07](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L957) | Listing Creation for Every Property Category | BASELINE_PRESENT |
| [IO-V5-08](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L971) | Complete Price and Fee Configuration | BASELINE_PRESENT |
| [IO-V5-09](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L988) | Availability and Listing Freshness | BASELINE_PRESENT |
| [IO-V5-10](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1001) | Marketing, Inquiries and Lead Management | BASELINE_PRESENT |
| [IO-V5-11](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1015) | Viewing and Access Management | BASELINE_PRESENT |
| [IO-V5-12](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1031) | Residential Applications and Tenant Selection | BASELINE_PRESENT |
| [IO-V5-13](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1047) | Agreement and Move-In | BASELINE_PRESENT |
| [IO-V5-14](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1064) | Rent, Deposit and Financial Management | BASELINE_PRESENT |
| [IO-V5-15](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1084) | Renewal, Rent Review, Notices and Move-Out | BASELINE_PRESENT |
| [IO-V5-16](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1099) | Utilities and Service-Charge Management | BASELINE_PRESENT |
| [IO-V5-17](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1114) | Commercial Property Rent and Sale | BASELINE_PRESENT |
| [IO-V5-18](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1128) | Land Rent, Lease and Sale | BASELINE_PRESENT |
| [IO-V5-19](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1145) | Property Sale, Offers and Closing | BASELINE_PRESENT |
| [IO-V5-20](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1161) | Personally Operated Short-Let | BASELINE_PRESENT |
| [IO-V5-21](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1177) | Property Manager Marketplace and Delegation | BASELINE_PRESENT |
| [IO-V5-22](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1196) | Maintenance, Artisans and Preventive Care | BASELINE_PRESENT |
| [IO-V5-23](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1211) | Professional Services and Due Diligence | BASELINE_PRESENT |
| [IO-V5-24](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1225) | Communication and Notifications | BASELINE_PRESENT |
| [IO-V5-25](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1242) | Owner Finance, Reports and Market Intelligence | BASELINE_PRESENT |
| [IO-V5-26](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1257) | Fraud, Privacy, Safety and Disputes | BASELINE_PRESENT |
| [IO-V5-27](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1272) | Accessibility, Assisted Use and Account Closure | BASELINE_PRESENT |
| [IO-V5-28](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1285) | Rent Financing, Mortgage and Payment-Plan Options | BASELINE_PRESENT |
| [IO-V5-29](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1301) | Insurance and Property Protection | BASELINE_PRESENT |
| [IO-V5-30](../../../docs/product/individual-owner/CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt#L1315) | Smart Access and Remote Property Controls | BASELINE_PRESENT |

## Business Operations source groups

| ID | Requirement | Status |
| --- | --- | --- |
| [BO-SEC-01](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L23) | Architecture boundaries | BASELINE_PRESENT |
| [BO-SEC-02](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L59) | Bounded-context package layout | BASELINE_PRESENT |
| [BO-SEC-03](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L105) | Account, organisation, RBAC and approvals | BASELINE_PRESENT |
| [BO-SEC-04](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L141) | Enterprise inventory graph | BASELINE_PRESENT |
| [BO-SEC-05](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L167) | Database catalogue | BASELINE_PRESENT |
| [BO-SEC-06](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L189) | Distribution and Channel Manager Hub | BASELINE_PRESENT |
| [BO-SEC-07](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L222) | Inventory, rate-plan and restriction engine | BASELINE_PRESENT |
| [BO-SEC-08](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L246) | Revenue Management System (RMS) | BASELINE_PRESENT |
| [BO-SEC-09](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L272) | Canonical reservation engine | BASELINE_PRESENT |
| [BO-SEC-10](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L304) | Hotel PMS, front desk, folio and business-day operations | BASELINE_PRESENT |
| [BO-SEC-11](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L318) | Guest CRM, loyalty and service recovery | BASELINE_PRESENT |
| [BO-SEC-12](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L330) | Unified communication and AI operations inbox | BASELINE_PRESENT |
| [BO-SEC-13](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L344) | Reviews, reputation and quality loop | BASELINE_PRESENT |
| [BO-SEC-14](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L358) | Marketing, direct commerce and conversion | BASELINE_PRESENT |
| [BO-SEC-15](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L370) | Enterprise finance integration | BASELINE_PRESENT |
| [BO-SEC-16](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L383) | API surface | BASELINE_PRESENT |
| [BO-SEC-17](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L412) | Internal API dependencies | BASELINE_PRESENT |
| [BO-SEC-18](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L427) | Event catalogue | BASELINE_PRESENT |
| [BO-SEC-19](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L464) | Background workers | BASELINE_PRESENT |
| [BO-SEC-20](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L487) | Key state machines | BASELINE_PRESENT |
| [BO-SEC-21](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L549) | Security, privacy and enterprise controls | BASELINE_PRESENT |
| [BO-SEC-22](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L567) | Resilience and concurrency | BASELINE_PRESENT |
| [BO-SEC-23](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L583) | Postman and OpenAPI handoff | BASELINE_PRESENT |
| [BO-SEC-24](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L595) | CI, migration and certification gates | BASELINE_PRESENT |
| [BO-SEC-25](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L615) | Implementation workstreams | BASELINE_PRESENT |
| [BO-SEC-26](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L638) | Production blockers / deferred external dependencies | BASELINE_PRESENT |
| [BO-SEC-27](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L652) | Competitive implementation acceptance | BASELINE_PRESENT |
| [BO-APPENDIX-A](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L674) | Research benchmark sources | BASELINE_PRESENT |
| [BO-APPENDIX-B](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L695) | Current repository baseline | BASELINE_PRESENT |
| [BO-ANNEX-D](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L710) | Detailed V6 feature-to-backend map | BASELINE_PRESENT |
| [BO-D-01](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L714) | Business Types and Operating Capacities | BASELINE_PRESENT |
| [BO-D-02](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L725) | Business Registration, Security and Verification | BASELINE_PRESENT |
| [BO-D-03](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L736) | Organisation, Branches, Departments and Staff | BASELINE_PRESENT |
| [BO-D-04](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L747) | Enterprise Banking, Finance and Approval Controls | BASELINE_PRESENT |
| [BO-D-05](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L758) | Enterprise Property Identity, Portfolio and Unit Hierarchy | BASELINE_PRESENT |
| [BO-D-06](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L769) | Corporate Ownership, Authority and Property Verification | BASELINE_PRESENT |
| [BO-D-07](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L780) | Bulk Listing and Inventory Management | BASELINE_PRESENT |
| [BO-D-08](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L791) | Marketing, Customer Engagement and Lead Management | BASELINE_PRESENT |
| [BO-D-09](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L802) | Residential Rental Operations | BASELINE_PRESENT |
| [BO-D-10](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L813) | Commercial Property Operations | BASELINE_PRESENT |
| [BO-D-11](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L824) | Land Rent, Lease, Sale and Parcel Operations | BASELINE_PRESENT |
| [BO-D-12](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L835) | Property Sales and Buyer Management | BASELINE_PRESENT |
| [BO-D-13](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L846) | Developer and Off-Plan Project Operations | BASELINE_PRESENT |
| [BO-D-14](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L857) | Short-Let Business Operations | BASELINE_PRESENT |
| [BO-D-15](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L868) | Hotel and Resort Property Structure | BASELINE_PRESENT |
| [BO-D-16](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L879) | Hotel and Resort Reservations and Front Desk | BASELINE_PRESENT |
| [BO-D-17](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L890) | Housekeeping, Guest Service and Hospitality Maintenance | BASELINE_PRESENT |
| [BO-D-18](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L901) | Hospitality Channel, Pricing and Revenue Management | BASELINE_PRESENT |
| [BO-D-19](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L912) | Property Manager and Management Company Delegation | BASELINE_PRESENT |
| [BO-D-20](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L923) | Maintenance, Vendors, Service Companies and Assets | BASELINE_PRESENT |
| [BO-D-21](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L934) | Professional Services and Secure Data Rooms | BASELINE_PRESENT |
| [BO-D-22](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L945) | Customer Support, Communication and Notifications | BASELINE_PRESENT |
| [BO-D-23](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L956) | Business Reporting and Analytics | BASELINE_PRESENT |
| [BO-D-24](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L967) | Privacy, Security, Fraud and Disputes | BASELINE_PRESENT |
| [BO-D-25](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L978) | Accessibility, Assisted Migration and Business Closure | BASELINE_PRESENT |
| [BO-D-26](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L989) | Financing, Mortgage and Customer Payment Plans | BASELINE_PRESENT |
| [BO-D-27](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1000) | Enterprise Insurance and Protection | BASELINE_PRESENT |
| [BO-D-28](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1011) | Smart Access, Keys and Property Devices | BASELINE_PRESENT |
| [BO-D-29](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1022) | Distribution and Channel Manager Hub | BASELINE_PRESENT |
| [BO-D-30](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1033) | Advanced Revenue Management System | BASELINE_PRESENT |
| [BO-D-31](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1044) | Unified Reservation Command Center | BASELINE_PRESENT |
| [BO-D-32](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1055) | Guest CRM, Loyalty and Service Recovery | BASELINE_PRESENT |
| [BO-D-33](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1066) | Reputation and Review Operations | BASELINE_PRESENT |
| [BO-D-34](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1077) | AI Operations and Automation Center | BASELINE_PRESENT |
| [BO-D-35](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1088) | Direct Commerce and Brand Control | BASELINE_PRESENT |
| [BO-D-36](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1099) | Integration and Partner Platform | BASELINE_PRESENT |
| [BO-D-37](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1110) | Enterprise Tax, Currency and Fiscal Controls | BASELINE_PRESENT |
| [BO-D-38](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1121) | Night Audit, Cashier and Business-Day Close | BASELINE_PRESENT |
| [BO-D-39](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1132) | Group, Corporate, Conference and Event Sales | BASELINE_PRESENT |
| [BO-D-40](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1143) | Content Intelligence, Digital Twin and 3D | BASELINE_PRESENT |
| [BO-D-41](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1154) | Offline Continuity and Disaster Recovery | BASELINE_PRESENT |
| [BO-D-42](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1165) | Trust, Reservation Risk and Protection | BASELINE_PRESENT |
| [BO-ANNEX-E](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1176) | Required route catalogue | BASELINE_PRESENT |
| [BO-ANNEX-F](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1498) | High-risk permission and approval matrix | BASELINE_PRESENT |
| [BO-ANNEX-G](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1516) | Critical sequence contracts | BASELINE_PRESENT |
| [BO-ANNEX-H](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1588) | KPI definitions for the command center | BASELINE_PRESENT |
| [BO-ANNEX-I](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1610) | Postman folder contract | BASELINE_PRESENT |
| [BO-ANNEX-J](../../../docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md#L1657) | Final service closure criteria | BASELINE_PRESENT |

## Property Manager source groups

| ID | Requirement | Status |
| --- | --- | --- |
| [PM-S01-01](../../../docs/implementation/property-manager-requirements-matrix.json#L14) | Preserve migrations 00001–00003 unchanged; new migrations from 00004 | BASELINE_PRESENT |
| [PM-S01-02](../../../docs/implementation/property-manager-requirements-matrix.json#L31) | Preserve Business mandate projection, accept/decline, live authorization, maintenance request (mandates.go) | BASELINE_PRESENT |
| [PM-S01-03](../../../docs/implementation/property-manager-requirements-matrix.json#L48) | Preserve Owner assignment consumer, accept/decline, activity (owner.go) | BASELINE_PRESENT |
| [PM-S01-04](../../../docs/implementation/property-manager-requirements-matrix.json#L65) | Do not change shared domainkit semantics used by Admin/Artisan/Marketplace/Professional | BASELINE_PRESENT |
| [PM-S01-05](../../../docs/implementation/property-manager-requirements-matrix.json#L82) | Contract generator covers PM routes after package restructure; OpenAPI/Postman parity | BASELINE_PRESENT |
| [PM-S02-01](../../../docs/implementation/property-manager-requirements-matrix.json#L99) | No cross-service DB access; each service only its own DB | BASELINE_PRESENT |
| [PM-S02-02](../../../docs/implementation/property-manager-requirements-matrix.json#L116) | Every property reference carries source domain/service, property ID, owner/org; UUIDv7 for new records | BASELINE_PRESENT |
| [PM-S03-01](../../../docs/implementation/property-manager-requirements-matrix.json#L133) | Bounded-context package layout; API/worker/migrator binaries retained | BASELINE_PRESENT |
| [PM-S03-02](../../../docs/implementation/property-manager-requirements-matrix.json#L150) | Discovery routes explicitly classified at Gateway; foreign tokens not accepted on PM account routes | BASELINE_PRESENT |
| [PM-S04-01](../../../docs/implementation/property-manager-requirements-matrix.json#L167) | Account types INDEPENDENT_MANAGER, COMPANY_REPRESENTATIVE, STAFF (staff only via invitation) | BASELINE_PRESENT |
| [PM-S04-02](../../../docs/implementation/property-manager-requirements-matrix.json#L184) | Passwordless registration: email + display name + account type → emailed one-time code | BASELINE_PRESENT |
| [PM-S04-03](../../../docs/implementation/property-manager-requirements-matrix.json#L201) | Passwordless sign-in: email one-time code request/verify; enumeration-safe responses | BASELINE_PRESENT |
| [PM-S04-04](../../../docs/implementation/property-manager-requirements-matrix.json#L218) | Code security: hashed, single-use, 10-min expiry, attempt lockout, resend cooldown, rate limit per email/IP | BASELINE_PRESENT |
| [PM-S04-05](../../../docs/implementation/property-manager-requirements-matrix.json#L235) | Step-up (recent MFA) by fresh email code for sensitive actions | BASELINE_PRESENT |
| [PM-S04-06](../../../docs/implementation/property-manager-requirements-matrix.json#L252) | Rotating refresh tokens with reuse detection revoking the session | BASELINE_PRESENT |
| [PM-S04-07](../../../docs/implementation/property-manager-requirements-matrix.json#L269) | Session and device listing and revocation; logout-all | BASELINE_PRESENT |
| [PM-S04-08](../../../docs/implementation/property-manager-requirements-matrix.json#L286) | Security events recorded (sign-in, new device, revocation, step-up, email change) | BASELINE_PRESENT |
| [PM-S04-09](../../../docs/implementation/property-manager-requirements-matrix.json#L303) | Email change with code to new address and notice to old; sessions revoked | BASELINE_PRESENT |
| [PM-S04-10](../../../docs/implementation/property-manager-requirements-matrix.json#L320) | Onboarding state separate from technical status; status gains RESTRICTED, CLOSURE_PENDING, CLOSED | BASELINE_PRESENT |
| [PM-S04-11](../../../docs/implementation/property-manager-requirements-matrix.json#L337) | Email channel unavailable → PENDING_CHANNEL, no fake delivery, no tokens | BASELINE_PRESENT |
| [PM-S04-12](../../../docs/implementation/property-manager-requirements-matrix.json#L354) | PM case types: manager identity, KYB, licence, insurance; caller/subject binding | BASELINE_PRESENT |
| [PM-S04-13](../../../docs/implementation/property-manager-requirements-matrix.json#L371) | Typed verification refs with status/version/expiry; expiry worker restricts affected capabilities | BASELINE_PRESENT |
| [PM-S04-14](../../../docs/implementation/property-manager-requirements-matrix.json#L388) | Profile fields (name, media logo, bio, experience, certifications, languages, areas, specialisations, capacity, availability, emergency hours, insurance, contact masking); badge provenance | BASELINE_PRESENT |
| [PM-S04-15](../../../docs/implementation/property-manager-requirements-matrix.json#L405) | Profile lifecycle DRAFT→REVIEW→PUBLISHED→PAUSED/RESTRICTED; publish requires verification + valid catalogue | BASELINE_PRESENT |
| [PM-S04-16](../../../docs/implementation/property-manager-requirements-matrix.json#L422) | Account closure CLOSURE_PENDING→CLOSED with mandates/fees/handover/retention checks | BASELINE_PRESENT |
| [PM-S04-17](../../../docs/implementation/property-manager-requirements-matrix.json#L439) | Company: legal entity, representatives, branches, KYB, authorised signatory, financial identity | BASELINE_PRESENT |
| [PM-S04-18](../../../docs/implementation/property-manager-requirements-matrix.json#L456) | Staff invitation cannot self-escalate | BASELINE_PRESENT |
| [PM-S05-01](../../../docs/implementation/property-manager-requirements-matrix.json#L473) | Price model FIXED_PER_UNIT | BASELINE_PRESENT |
| [PM-S05-02](../../../docs/implementation/property-manager-requirements-matrix.json#L490) | Price model VOLUME ALL_UNITS | BASELINE_PRESENT |
| [PM-S05-03](../../../docs/implementation/property-manager-requirements-matrix.json#L507) | Price model VOLUME MARGINAL | BASELINE_PRESENT |
| [PM-S05-04](../../../docs/implementation/property-manager-requirements-matrix.json#L524) | Price model PORTFOLIO_BUNDLE (+overflow or reject) | BASELINE_PRESENT |
| [PM-S05-05](../../../docs/implementation/property-manager-requirements-matrix.json#L541) | Price model WHOLE_PROPERTY | BASELINE_PRESENT |
| [PM-S05-06](../../../docs/implementation/property-manager-requirements-matrix.json#L558) | Price model PERCENTAGE (basis points, min/cap, verified base) | BASELINE_PRESENT |
| [PM-S05-07](../../../docs/implementation/property-manager-requirements-matrix.json#L575) | Price model ONE_OFF | BASELINE_PRESENT |
| [PM-S05-08](../../../docs/implementation/property-manager-requirements-matrix.json#L592) | Zones/property category variants; packages for long-let, short-let, commercial, land, inspection | BASELINE_PRESENT |
| [PM-S05-09](../../../docs/implementation/property-manager-requirements-matrix.json#L609) | Distinct canonical unit IDs counted once; no double billing for overlapping coverage | BASELINE_PRESENT |
| [PM-S05-10](../../../docs/implementation/property-manager-requirements-matrix.json#L626) | Mixed currencies never summed; per-currency totals | BASELINE_PRESENT |
| [PM-S05-11](../../../docs/implementation/property-manager-requirements-matrix.json#L643) | Immutable catalogue/price-rule versions, effective dates, integer minor units, exact rounding | BASELINE_PRESENT |
| [PM-S05-12](../../../docs/implementation/property-manager-requirements-matrix.json#L660) | Validation: no overlapping brackets, uncovered quantities, conflicting active versions, negative totals | BASELINE_PRESENT |
| [PM-S05-13](../../../docs/implementation/property-manager-requirements-matrix.json#L677) | Boundary preview; non-monotonic total warning requires explicit confirmation | BASELINE_PRESENT |
| [PM-S05-14](../../../docs/implementation/property-manager-requirements-matrix.json#L694) | Add-ons/commissions itemized; no preselected hidden fee | BASELINE_PRESENT |
| [PM-S06-01](../../../docs/implementation/property-manager-requirements-matrix.json#L711) | Spec example: 12 units MARGINAL = NGN 248,000; ALL_UNITS = NGN 210,000 | BASELINE_PRESENT |
| [PM-S06-02](../../../docs/implementation/property-manager-requirements-matrix.json#L728) | Locked quote: scope digest, unit count, tier breakdown, totals, currency, interval, formula, parties, version, expiry | BASELINE_PRESENT |
| [PM-S06-03](../../../docs/implementation/property-manager-requirements-matrix.json#L745) | Quote idempotency binds payload digest; same key different scope fails | BASELINE_PRESENT |
| [PM-S06-04](../../../docs/implementation/property-manager-requirements-matrix.json#L762) | Quote FSM DRAFT→LOCKED→ACCEPTED/EXPIRED/CANCELLED; accepted quote becomes agreement snapshot | BASELINE_PRESENT |
| [PM-S06-05](../../../docs/implementation/property-manager-requirements-matrix.json#L779) | Price edits never affect signed terms; expired version requires new quote | BASELINE_PRESENT |
| [PM-S06-06](../../../docs/implementation/property-manager-requirements-matrix.json#L796) | Amendment quote for unit/coverage/term/package change with effective date and proration | BASELINE_PRESENT |
| [PM-S06-07](../../../docs/implementation/property-manager-requirements-matrix.json#L813) | Legacy mandates flagged LEGACY_TERMS_UNCONFIRMED; no fee until valid agreement | BASELINE_PRESENT |
| [PM-S07-01](../../../docs/implementation/property-manager-requirements-matrix.json#L830) | Public directory search (region, property type, service, fee range, rating, capacity, language, emergency); rate limited, paginated, safe fields | BASELINE_PRESENT |
| [PM-S07-02](../../../docs/implementation/property-manager-requirements-matrix.json#L847) | Owner manager search/detail/compare/shortlist in Owner app | BASELINE_PRESENT |
| [PM-S07-03](../../../docs/implementation/property-manager-requirements-matrix.json#L864) | Business manager search/detail in Business app with org RBAC | BASELINE_PRESENT |
| [PM-S07-04](../../../docs/implementation/property-manager-requirements-matrix.json#L881) | Marketplace public-safe manager profile projection and search | BASELINE_PRESENT |
| [PM-S07-05](../../../docs/implementation/property-manager-requirements-matrix.json#L898) | Signed scope validation of selected property/unit refs by source | BASELINE_PRESENT |
| [PM-S07-06](../../../docs/implementation/property-manager-requirements-matrix.json#L915) | Priced appointment request; capacity reserved at request with expiry; manager accept/decline cannot change amount; REQUOTE_REQUIRED on scope mismatch | BASELINE_PRESENT |
| [PM-S07-07](../../../docs/implementation/property-manager-requirements-matrix.json#L932) | Digital agreement versions, both-party acceptance with actor/time/digest; simple consent not labelled qualified signature; e-signature adapter interface | BASELINE_PRESENT |
| [PM-S07-08](../../../docs/implementation/property-manager-requirements-matrix.json#L949) | Source assignment created after acceptance, bound to agreement; PM ACTIVE only after readback; outbox saga | BASELINE_PRESENT |
| [PM-S07-09](../../../docs/implementation/property-manager-requirements-matrix.json#L966) | Business source assignments bound to agreement, multi-property | BASELINE_PRESENT |
| [PM-S07-10](../../../docs/implementation/property-manager-requirements-matrix.json#L983) | Appointment FSM incl. DECLINED/EXPIRED/CANCELLED releasing capacity and SUSPENDED/REVOKED/TERMINATED | BASELINE_PRESENT |
| [PM-S07-11](../../../docs/implementation/property-manager-requirements-matrix.json#L1000) | Legacy proposal/assignment APIs preserved | BASELINE_PRESENT |
| [PM-S08-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1017) | Authorization decision contract binding actor, firm, owner, assignment, resource, capability, version, amount, approval, idempotency | BASELINE_PRESENT |
| [PM-S08-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1034) | Owner live assignment authorization endpoint; commit-time re-check | BASELINE_PRESENT |
| [PM-S08-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1051) | Business live authorization generalized to all actions (exists for maintenance) | BASELINE_PRESENT |
| [PM-S08-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1068) | Source-side spend reserve/commit/release with per-action and cumulative caps | BASELINE_PRESENT |
| [PM-S08-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1085) | Assignment types PRIMARY/BACKUP/TEMPORARY/INSPECTION_ONLY/VIEWING_ONLY/EMERGENCY; overlap warning; exclusive conflict denied | BASELINE_PRESENT |
| [PM-S08-06](../../../docs/implementation/property-manager-requirements-matrix.json#L1102) | Time-limited pre-authorised emergency rules with reason, audit, notification | BASELINE_PRESENT |
| [PM-S08-07](../../../docs/implementation/property-manager-requirements-matrix.json#L1119) | Effective scope = mandate ∩ firm role ∩ staff grant ∩ verification ∩ source policy | BASELINE_PRESENT |
| [PM-S08-08](../../../docs/implementation/property-manager-requirements-matrix.json#L1136) | Immediate revocation invalidates tasks, links, access, CF Meet participants; source enforces before event | BASELINE_PRESENT |
| [PM-S08-09](../../../docs/implementation/property-manager-requirements-matrix.json#L1153) | Forged events cannot widen privileges; PM token not usable as Owner/Business token | BASELINE_PRESENT |
| [PM-S09-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1170) | Firms, branches, teams, staff invitations, roles (8 named), scoped capabilities, effective dates, approval limits | BASELINE_PRESENT |
| [PM-S09-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1187) | Staff removal revokes access immediately; assignments stay with firm; closure cannot orphan tasks/keys | BASELINE_PRESENT |
| [PM-S09-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1204) | Capacity rules by service/property type/geography/units/staff; reservation, release; no double counting | BASELINE_PRESENT |
| [PM-S09-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1221) | Scheduling: duration, timezone, shifts, coverage, backup; optional maps adapter; manual scheduling | BASELINE_PRESENT |
| [PM-S09-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1238) | Portfolio views with source ID/version/last-sync/freshness; per owner/property/unit/region/service/mandate | BASELINE_PRESENT |
| [PM-S09-06](../../../docs/implementation/property-manager-requirements-matrix.json#L1255) | Dashboard/calendar/workload; quick actions return capabilities + reason codes; no mutation on stale state | BASELINE_PRESENT |
| [PM-S10-LIST](../../../docs/implementation/property-manager-requirements-matrix.json#L1272) | Listing draft/edit/publish/pause/availability via source | BASELINE_PRESENT |
| [PM-S10-VIEW](../../../docs/implementation/property-manager-requirements-matrix.json#L1289) | Viewing slots, confirm/reschedule/cancel, hashed single-use code, attendance, CF Meet virtual | BASELINE_PRESENT |
| [PM-S10-APPL](../../../docs/implementation/property-manager-requirements-matrix.json#L1306) | Application queue/review/recommend/decide if authorised | BASELINE_PRESENT |
| [PM-S10-AGRE](../../../docs/implementation/property-manager-requirements-matrix.json#L1323) | Rental agreement prepare/sign where legally authorised | BASELINE_PRESENT |
| [PM-S10-TENA](../../../docs/implementation/property-manager-requirements-matrix.json#L1340) | Tenancy move-in/renew/notice/move-out; rent status from Payment only | BASELINE_PRESENT |
| [PM-S10-MKT](../../../docs/implementation/property-manager-requirements-matrix.json#L1357) | Marketplace projection reflects source changes only | BASELINE_PRESENT |
| [PM-S11-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1374) | Inspections: checklist version, schedule, actual time, actor, consented location, Media evidence, severity | BASELINE_PRESENT |
| [PM-S11-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1391) | Task FSM PLANNED→…→COMPLETED/REWORK; CANCELLED/BLOCKED | BASELINE_PRESENT |
| [PM-S11-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1408) | Verified artisan discovery, multiple quotes comparison, immutable accepted amount | BASELINE_PRESENT |
| [PM-S11-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1425) | Maintenance approve within limit or owner approval; change order, completion, rework, warranty | BASELINE_PRESENT |
| [PM-S11-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1442) | Deterministic provider matching + model adapter interface; suggestions never auto-commit | BASELINE_PRESENT |
| [PM-S12-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1459) | Commercial inspect/fit-out/service charge/renewal actions | BASELINE_PRESENT |
| [PM-S12-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1476) | Land inspect/issue report actions | BASELINE_PRESENT |
| [PM-S12-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1493) | Sale offer/condition/handover; no unapproved sale/title change | BASELINE_PRESENT |
| [PM-S12-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1510) | Professional search, scoped appointment, report linkage | BASELINE_PRESENT |
| [PM-S12-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1527) | Data-room grant/revoke, purpose and time bound | BASELINE_PRESENT |
| [PM-S13-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1544) | Short-let rate/booking change/check-in/out/turnover via Owner | BASELINE_PRESENT |
| [PM-S13-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1561) | Hotel room assign/status/guest request/folio recommend/night audit action via Business PMS | BASELINE_PRESENT |
| [PM-S13-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1578) | Owner hospitality KPIs from source definitions; stale/estimated labelled | BASELINE_PRESENT |
| [PM-S14-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1595) | Approval requests to source bound to action digest + amount; PM cannot self-approve | BASELINE_PRESENT |
| [PM-S14-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1612) | Report jobs (daily/weekly/monthly/incident/...) with Media download; owner comments; end-of-assignment report | BASELINE_PRESENT |
| [PM-S14-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1629) | Performance metrics per §14 table with denominator/period/freshness | BASELINE_PRESENT |
| [PM-S14-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1646) | Verified relationship ratings only; approved metrics on profile | BASELINE_PRESENT |
| [PM-S14-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1663) | Complaints, corrective action, restriction, appeal through Admin with PM effect | BASELINE_PRESENT |
| [PM-S15-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1680) | PM management-fee policy family; Admin maker-checker authoring | BASELINE_PRESENT |
| [PM-S15-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1697) | Fee obligation once per agreement+period+charge; stable idempotency | BASELINE_PRESENT |
| [PM-S15-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1714) | Manager financial identity/beneficiary verified, separate from owner funds | BASELINE_PRESENT |
| [PM-S15-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1731) | Collection/allocation, percentage on verified settled base only, refunds/reversals | BASELINE_PRESENT |
| [PM-S15-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1748) | Fee FSM; unknown → PENDING_READBACK; reconciliation worker | BASELINE_PRESENT |
| [PM-S15-06](../../../docs/implementation/property-manager-requirements-matrix.json#L1765) | Manager statements, owner invoices/receipts | BASELINE_PRESENT |
| [PM-S16-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1782) | CF Meet contexts and participant grant/revoke; fail-closed pending (contract test) | BASELINE_PRESENT |
| [PM-S16-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1799) | PM notification templates/preferences/consent; delivery readback | BASELINE_PRESENT |
| [PM-S16-03](../../../docs/implementation/property-manager-requirements-matrix.json#L1816) | Privacy requests, consent, retention, legal hold | BASELINE_PRESENT |
| [PM-S16-04](../../../docs/implementation/property-manager-requirements-matrix.json#L1833) | Offline sync receipts; stale/revoked → reconciliation task; high-risk requires live | BASELINE_PRESENT |
| [PM-S16-05](../../../docs/implementation/property-manager-requirements-matrix.json#L1850) | Preferences, locale/timezone, accessible error codes | BASELINE_PRESENT |
| [PM-S16-06](../../../docs/implementation/property-manager-requirements-matrix.json#L1867) | Insurance refs, incident, claim evidence/readback, no fabricated settlement | BASELINE_PRESENT |
| [PM-S16-07](../../../docs/implementation/property-manager-requirements-matrix.json#L1884) | Key custody, time-limited access grants, compromised key, no raw secrets | BASELINE_PRESENT |
| [PM-S16-08](../../../docs/implementation/property-manager-requirements-matrix.json#L1901) | Termination handover cases | BASELINE_PRESENT |
| [PM-S17-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1918) | Public directory allowlist; tampered headers, wrong issuer, internal paths blocked; rate limits | BASELINE_PRESENT |
| [PM-S17-02](../../../docs/implementation/property-manager-requirements-matrix.json#L1935) | Cross-service command protocol: signed envelope, readback by command ID on timeout | BASELINE_PRESENT |
| [PM-S18-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1952) | PM evidence grant validation, cross-client deny, revocation | BASELINE_PRESENT |
| [PM-S19-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1969) | Database catalogue with table mapping and counts; partial uniques; immutable history; runtime grants | BASELINE_PRESENT |
| [PM-S20-01](../../../docs/implementation/property-manager-requirements-matrix.json#L1986) | API catalogue A implemented with parity | BASELINE_PRESENT |
| [PM-S21-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2003) | API catalogue B implemented with parity | BASELINE_PRESENT |
| [PM-S22-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2020) | Typed delegated action registry (full list); unsupported actions rejected explicitly | BASELINE_PRESENT |
| [PM-S23-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2037) | Preserve 5 existing event types and consumers | BASELINE_PRESENT |
| [PM-S23-02](../../../docs/implementation/property-manager-requirements-matrix.json#L2054) | New event families with schemas under contracts/events/property-managers/; stream subjects without overlap | BASELINE_PRESENT |
| [PM-S23-03](../../../docs/implementation/property-manager-requirements-matrix.json#L2071) | Workers: outbox, verification expiry, quote/appointment/capacity expiry, mandate/staff/access expiry, command reconciliation, SLA scheduler, billing reconciliation, reports/privacy; leases under multiple replicas | BASELINE_PRESENT |
| [PM-S24-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2088) | State machines per §24 table with guards | BASELINE_PRESENT |
| [PM-S24-02](../../../docs/implementation/property-manager-requirements-matrix.json#L2105) | High-risk permission matrix enforced; TOCTOU protection; standard reason codes | BASELINE_PRESENT |
| [PM-J01](../../../docs/implementation/property-manager-requirements-matrix.json#L2122) | Journey J01 real-process certification | BASELINE_PRESENT |
| [PM-J02](../../../docs/implementation/property-manager-requirements-matrix.json#L2139) | Journey J02 real-process certification | BASELINE_PRESENT |
| [PM-J03](../../../docs/implementation/property-manager-requirements-matrix.json#L2156) | Journey J03 real-process certification | BASELINE_PRESENT |
| [PM-J04](../../../docs/implementation/property-manager-requirements-matrix.json#L2173) | Journey J04 real-process certification | BASELINE_PRESENT |
| [PM-J05](../../../docs/implementation/property-manager-requirements-matrix.json#L2190) | Journey J05 real-process certification | BASELINE_PRESENT |
| [PM-J06](../../../docs/implementation/property-manager-requirements-matrix.json#L2207) | Journey J06 real-process certification | BASELINE_PRESENT |
| [PM-J07](../../../docs/implementation/property-manager-requirements-matrix.json#L2224) | Journey J07 real-process certification | BASELINE_PRESENT |
| [PM-J08](../../../docs/implementation/property-manager-requirements-matrix.json#L2241) | Journey J08 real-process certification | BASELINE_PRESENT |
| [PM-J09](../../../docs/implementation/property-manager-requirements-matrix.json#L2258) | Journey J09 real-process certification | BASELINE_PRESENT |
| [PM-J10](../../../docs/implementation/property-manager-requirements-matrix.json#L2275) | Journey J10 real-process certification | BASELINE_PRESENT |
| [PM-J11](../../../docs/implementation/property-manager-requirements-matrix.json#L2292) | Journey J11 real-process certification | BASELINE_PRESENT |
| [PM-J12](../../../docs/implementation/property-manager-requirements-matrix.json#L2309) | Journey J12 real-process certification | BASELINE_PRESENT |
| [PM-J13](../../../docs/implementation/property-manager-requirements-matrix.json#L2326) | Journey J13 real-process certification | BASELINE_PRESENT |
| [PM-J14](../../../docs/implementation/property-manager-requirements-matrix.json#L2343) | Journey J14 real-process certification | BASELINE_PRESENT |
| [PM-J15](../../../docs/implementation/property-manager-requirements-matrix.json#L2360) | Journey J15 real-process certification | BASELINE_PRESENT |
| [PM-J16](../../../docs/implementation/property-manager-requirements-matrix.json#L2377) | Journey J16 real-process certification: report deadline, organisation escalation in the Business app, verified rating, Admin complaint (reviewer + supervisor TOTP) restricting the profile, one appeal overturned, profile restored (PAUSED, then republished) | BASELINE_PRESENT |
| [PM-J17](../../../docs/implementation/property-manager-requirements-matrix.json#L2394) | Journey J17 real-process certification | BASELINE_PRESENT |
| [PM-J18](../../../docs/implementation/property-manager-requirements-matrix.json#L2411) | Journey J18 real-process certification | BASELINE_PRESENT |
| [PM-J19](../../../docs/implementation/property-manager-requirements-matrix.json#L2428) | Journey J19 real-process certification | BASELINE_PRESENT |
| [PM-J20](../../../docs/implementation/property-manager-requirements-matrix.json#L2445) | Journey J20 real-process certification | BASELINE_PRESENT |
| [PM-J21](../../../docs/implementation/property-manager-requirements-matrix.json#L2462) | Journey J21 real-process certification | BASELINE_PRESENT |
| [PM-J22](../../../docs/implementation/property-manager-requirements-matrix.json#L2479) | Journey J22 real-process certification | BASELINE_PRESENT |
| [PM-REG-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2496) | Prior regressions: TestCrossServiceCertificationFlows, TestOwnerConsumedFamiliesLiveAcrossRealProducers, TestCrossServiceTenantIsolationAndConcurrentInventory, TestAdminFinancialPolicyAuthoringAcrossServices | BASELINE_PRESENT |
| [PM-S26-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2513) | OWASP authorization negative tests (foreign owner, other firm, wrong mandate, stale version, revoked, forged producer, duplicate) | BASELINE_PRESENT |
| [PM-S26-02](../../../docs/implementation/property-manager-requirements-matrix.json#L2530) | Observability: health/readiness/version, outbox lag, freshness, denials, quote expiry, capacity, delivery, fee reconciliation, overdue handovers; no PII in metrics | BASELINE_PRESENT |
| [PM-S26-03](../../../docs/implementation/property-manager-requirements-matrix.json#L2547) | Load tests: directory search, 100+ unit quote, dashboard, concurrent last-capacity acceptance; measured results | BASELINE_PRESENT |
| [PM-S26-04](../../../docs/implementation/property-manager-requirements-matrix.json#L2564) | Postman 04 Property Manager folders 00–21 + _Internal/_Webhooks/_Admin | BASELINE_PRESENT |
| [PM-AB-01](../../../docs/implementation/property-manager-requirements-matrix.json#L2581) | All five workflows green on final staging SHA; image digests recorded | BASELINE_PRESENT |
| [PM-AB-02](../../../docs/implementation/property-manager-requirements-matrix.json#L2598) | Deliverable docs: final certification, matrix, database catalogue, cross-service certification, pricing & agreements, API/event/worker inventory, staging readiness | BASELINE_PRESENT |
| [PM-AB-03](../../../docs/implementation/property-manager-requirements-matrix.json#L2615) | Spec copied to docs/specifications/ | BASELINE_PRESENT |
