# Vendor & Artisan implementation plan

## Session handoff, 19 December 2026

The [staging build](vendor-artisan/checkpoint-cff365a.json) passed all 43 journeys and five workflows. The [acceptance matrix](vendor-artisan-requirements-matrix.md) records 426 of 428 groups as verified. Checking the original V5.0 bullets and issuing the final verdict remain open. See the [certification record](vendor-artisan/final-backend-certification.md) for the evidence and exact limits.

Use the [specification](../specifications/vendor-artisan-master-backend-v1.1.md), [machine-readable matrix](vendor-artisan-requirements-matrix.json) and [compatibility register](../architecture/VENDOR_ARTISAN_COMPATIBILITY.md) for further review.

The canonical public prefix is `/api/v1/vendor-artisan`. Preserve the legacy prefix and service identity during the compatibility window. The Provider source is in `services/vendor-artisan-service`. The two web clients are in `apps/artisan/web` and `apps/marketplace/web`. The source catalogue lives in `services/vendor-artisan-service/catalogue/provider-taxonomy-1.1.0.json`. Use the Provider migration command's `catalogue --dry-run` and `catalogue --apply` after database migrations. Production publication still requires approved Admin policy and seller eligibility.

### Staging evidence and next checks

The [replacement build](vendor-artisan/checkpoint-cff365a.json) passed all five workflows with 1,266 top-level tests and all twelve matching images. The 46 process tests include the component directory check. All 43 journeys have passing test evidence. VA55-02 and VA56-T still require the original V5.0 bullet review. The strict handoff report keeps these items open. No host rollout, live integration or promotion took place.

[Replacement build 1336c5c](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50456419615) passed Architecture, Security, Contracts and Images. The module tests and all 39 platform process tests passed. Notification timed out waiting for broker confirmation during cleaning-agency startup. The Backend workflow failed. Stream setup now retries only lost or late acknowledgements and still requires a successful broker response.

[Pre-cutover revision 113a917](vendor-artisan/checkpoint-113a917.json) passed all five workflows. The verified tests covered the corrected role and category status during withdrawal, matching the current rental inspection in Admin and Payment, one dispute acknowledged by the buyer, and all four 100-request contention checks. The module and image were then renamed in the source tree. Runtime identity, session issuer and database stay unchanged.

Use [the staging handoff](vendor-artisan-staging.md) to verify the candidate. A deployment and all external activation decisions are outside this build.

## Earlier development records

The observations below refer to intermediate revisions and do not supersede the latest inventory, acceptance matrix or [checkpoint records](vendor-artisan/final-backend-certification.md).

### Earlier staging runs

[Staging cc39e7a](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50443130082) passed the module jobs including 138 Provider tests. The hosted platform runner exposed a JetStream shutdown race after the original-instrument maintenance refund completed. The fix waits for the subscription to finish before the worker releases dependencies. The full refund process passed twice with fresh race-enabled binaries in 34.55 and 26.42 seconds.

Local race runs used the Provider 204 process binaries built before the package extraction. The corrected gateway and combined purchase tests passed in 814.28 and 542.76 seconds. The rental and review process passed in 544.72 seconds after binding the remedy to the inspection version acknowledged by the API.

The process suites have independent databases and can run alongside module tests. The final Backend job requires lint, architecture, SQL generation, module tests and both process suites. The production workflow remains manual and requires the complete staging record before checking all twelve images. No promotion or deployment has been run.

The Provider 204 candidate adds worker leave across employers, independent incident reporting, recurring visit statements, controlled category publication and consent for shared maintenance costs. The Marketplace worker now verifies 18 source event types. Owner is at 41 and Payment at 14. See [recurring services](urgent-recurring.md) and [notification delivery](provider-notifications.md).

The 566dee4 Backend run exposed stale generated Payment code and three failing test jobs. Revisions 3efd48c, b90644c, 88b1f96 and 0c6d535 corrected generation, processor precision, payer context, independent incident reports and the expected source for recurring appointment notices. The six SQL generation comparisons, targeted race tests and service policy tests passed locally. The previous hosted results remain unchanged.

On a separate local copy of 88b1f96 the proposed source and image name passed the Provider race build, populated version 4 to 204 upgrade, restore and replay, empty and oversized manifest checks and bounded outbox retry. This was a rehearsal. The source cutover requires a passing J39 on staging.

Staging revision 566dee4 reaches Provider 201, Owner 40 and Payment 14. It includes typed catalogue searches, company and individual repair refunds, private resident intake, scheduled visit payment consent, installation remedies and limits on moving an accepted visit. [The previous checkpoint](vendor-artisan/checkpoint-33e340a.json) passed Backend, Images, Security and Architecture. The failing Contracts inventory check passed on 566dee4. Hosted results are specific to their revision.


All five workflows passed on [8a66df0](vendor-artisan/checkpoint-8a66df0.json). The 1,136 passing top-level tests included the tagged carrier check.

The next hosted revision, 33e340a, passed Architecture, Security and Images. Contracts reported a stale Property Manager inventory for the feedback routes. Commit 0f52f13 regenerated the inventory and the local contract checks passed. This is intermediate evidence. Check [the certification report](vendor-artisan/final-backend-certification.md) for the applicable staging revision.

The gateway process passed in 750.99 seconds with the expanded J16 two-supplier award. The test used the isolated services through Provider 143 and the manager retry fix. Across 100 concurrent stock attempts it recorded one reservation, 99 conflicts and a 429.29 ms p95. The separate migration 166 upgrade, restore, boundary and replay suite passed in 99.575 seconds.

The emergency and recurring process passed in 562.51 seconds on the isolated stack with recurring billing enabled in the disposable Payment adapter. The test covered signed collection, per-visit invoices, a missed occurrence across daylight saving, replacement, handover, restricted evidence and outage recovery. See [legal evidence](vendor-artisan/legal-forms.md), [staff custody](vendor-artisan/staff-custody.md), [category review](vendor-artisan/category-policy.md) and [time-limited case access](vendor-artisan/case-evidence.md).

### December 19 verification

A separate race-enabled compatibility run through Provider 189 took 779.08 seconds. It included an Owner purchase, approved partial deliveries, an original-instrument refund, the hotel wholesale order and supplier allocation. The Owner equipment hire run took 586.16 seconds, covering collection, allocation, return and a deposit still held separately. The withdrawal test kept a role open pending a real till close and left the other role active. A concurrent pause blocked all 100 attempts, including eight already reading proofs. The separate stock test returned one successful hold and 99 expected conflicts in 3.09 seconds, with a 2.96-second p95.

The migration 200 catalogue check found 315 application tables, 69 views, 855 indexes, 649 foreign keys and 896 check constraints. Architecture and contract generation checks passed for the isolated snapshot with 517 public operations per Provider prefix and 198 internal operations. These are local results. Apply the evidence collector to the candidate commit before certifying a revision.

### Earlier local runs

The 652.82-second compatibility run through Provider 132 added a buyer RFQ, competing customer isolation, current stock checks and cancellation without stock holds. An isolated 133.05-second maintenance run with Business 58 also linked corrected work to the original assignment and its single payment. The later staff tests (50.296 seconds under race detection) confirmed independent warehouse checks, immediate loss of reviewer rights and fresh approval after replacement.

The newer staging revision 9a225f9 passed Architecture, Security, Contracts and Images. All 12 image references matched the manifest. The [Backend run](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50409940548) failed in Owner. Commit 3c39cf2 refreshes the generated steps and emergency cap fields and corrects renewal and notice expectations during the hour when Lagos is a calendar day ahead of UTC. The contract test passed against the isolated source. Residential lease, rent arrears and Owner supply passed together with race detection in 10.757 seconds.

The migration 145 catalogue check counted 251 application tables, 36 views, 696 indexes, 520 foreign keys and 713 check constraints. See the [database catalogue](vendor-artisan/database-catalogue.md) for the latest recorded head. The [staff recovery guide](vendor-artisan/staff-custody.md) covers independent stock approval and the exit queue. Recent changes include private supplier quotations, independent order disputes, direct purchase changes, scoped staff placement, retained rental custody, service triage, delivery instructions and valuation history. Use the generated [inventory](vendor-artisan-inventory.json) for the corresponding service routes and migration heads.

The gateway compatibility suite passed in 659.46 seconds through Provider migration 127. Its manager purchase checked a current approval, warranty replacement and unchanged allocation. A separate emergency suite passed in 516.74 seconds through Provider 124, including replacement workers, offline attendance, private work steps and a completion certificate. Both were isolated race builds. Later service and journey changes need a new certification run.

The commerce gateway run passed in 687.20 seconds including delegated invoice settlement, protected seller allocation, electronic register refund and retirement replay. The solar run passed in 473.26 seconds including two-seller settlement and exactly one installer release after a partial goods refund. A later Payment recovery correction passed service tests separately. The emergency and recurring gateway run passed in 486.97 seconds. These are isolated race runs with controlled external providers and prebuilt local binaries. See [measurements](vendor-artisan/load-results.md).

The privacy and recovery process passed in 433.35 seconds. A rejected trade needed new evidence and independent approval even after a successful appeal. During a broker outage the Verification expiry remained unpublished. The original event reached the durable consumer after restart, with one recorded effect even after another worker restart and an identical Admin request. Verification had 20 outbox entries, Media 30, Provider 65, Admin 37 and Notification 82. All five reported zero pending and zero dead entries. This isolated build predates the final build.

A separate replay test passed in 59.38 seconds. It stopped the Provider worker and injected terminal failure metadata on a real export event in a disposable database. The gateway refused an outdated observation, duplicate proposals and approval by the proposer. Admin verified one signed command and the Provider worker published the original payload. All twelve events across the test services drained.

The local restore through 115 passed in 28.86 seconds including 1,455 catalogue nodes and a processed Owner event. Gateway tests verified the same session and organization on both aliases and the removal of client-supplied authority headers. The staged snapshot passed the local contract checks and fourteen module checks. The later change to the gateway passed its own race suite.

Review [load measurements](vendor-artisan/load-results.md), [staging prerequisites](vendor-artisan/staging-readiness.md) and [migration recovery](vendor-artisan/migration-and-rollback.md). The latest isolated pricing, package, promotion, contention and restore tests passed with race detection in 42.655 seconds. Through migration 102 one hold was accepted, 99 received a stock conflict and eight outstanding requests were refused during a role pause. Stored product schemas, versioned variant additions, branch rates and both register types passed in a separate 32.915 second run.

The [staging Backend run for ce064dc](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50367736165) includes the restore client change and the corrected Admin case reader. The Provider job passed the Linux dump, restore and replay. The Images manifest contained twelve matching digests. The build predates the following local inventory revision. Do not combine workflow evidence across these revisions.

[Warehouse custody and stock](vendor-artisan/inventory-and-warehouses.md) describes migrations 96 and 97. Six race-enabled tests passed in 46.276 seconds. One of 100 stock requests succeeded and 99 received conflicts. Eight requests lost eligibility during proof readback. The upgrade, restore and Owner event replay passed. Three Marketplace tests covering pickup consent, delegate access and directory discovery passed in 3.402 seconds.

The mixed gateway journey reached a completed design appointment, inspection, handover and electronic sale. The register refund assertion expected the wrong Admin response shape. A later isolated solar run passed in 422.22 seconds after using separate collection windows. Two sellers, one paid mixed order, installer contention, stock compensation, branch dashboards, return, warranty and signed carrier tracking all ran against independent processes. The test used prebuilt race binaries through migration 101 and a local carrier double.

The [Backend run for 681ca94](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50359602479) reported a failure in the Provider restore step. The runner selected its own PostgreSQL client. The log identified the failing executable and exit code only. The next revision uses pg_dump and pg_restore from the actual PostgreSQL 16 service, with the disposable archive streamed over standard I/O. The local PostgreSQL 18 restore test passed through Provider migration 94. The [Images artifact](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50359602365) contained twelve immutable digests matching 681ca94. Architecture, Security and Contracts passed on that commit. Any new revision requires a new five-workflow check.

The isolated role test passed in 416.79 seconds. It used the real gateway, restricted Media, independently bound Verification cases, two Admin reviewers and worker events. A common proof activated Vendor and Artisan only after separate approvals. The test denied company document reuse and duplicate registration, cross-role renewal and expiration without delegation. Credential expiry removed one role and then both. Recovery, export, a legal hold and closure completed on the same platform. A later isolated run including staff roles, revocation and customer consent passed in 383.38 seconds. The subsequent commerce run used the warehouse owner for stock intake and reached the refund review.


The [database catalogue](vendor-artisan/database-catalogue.md) records the schema after migration 107, including index definitions and check expressions. The [operation index](vendor-artisan/api-event-worker-inventory.md) links 402 public methods under each prefix and 149 internal calls to their handlers. The [rental evidence](rentals.md) covers a 472.41 second local process run, including the operator, complaint, appeal and reviewed partial wallet credit.

The [generated inventory](vendor-artisan-inventory.json) records migration history, both route prefixes, worker calls and event schemas. The current matrix tracks work at requirement-group level. A status of IN_PROGRESS includes partial work. The [load report](vendor-artisan-load.md) includes measured conflicts and latency. Each journey lists the package and test files used by the evidence collector. Final joint evidence, permissions and fault cases, residual queue checks and five workflows on one final SHA are still required.

Backend job 145020689669 reported that the Owner API failed to bind 127.0.0.1:35437 alongside the registration 404. The specific other listener was not identified. TestOwnerListenerCollision recreated an occupied port, a successful generic readiness response and a 404 for registration. It passed three times with race detection. The harness allocates unique test ports and checks the reported Owner service before use. The original registration assertions remain in place.

On ed123d92595a8faea42167575b1b7594ff862ad5 the [Images artifact](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50349203746) supplied twelve SHA-256 image references with the matching commit header. Contracts, architecture and security passed on that revision. [Backend](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50349203568) failed the Business migration test because the expected version was still 47, and the process suite was skipped. The corrected test passed locally against version 54. It checks the contiguous embedded versions, applied database records, projected columns and handover constraint. This evidence predates later changes.

Additional local runs passed the populated database restore, consumer replay and grant isolation tests. Service contract controls preserve accepted calendars and record renewal consent on both agreements. The Provider and Marketplace share read-only occurrence status. Missed-visit alerts are unique per booking and slot. The booking payment workflow remains per accepted visit. Tests of independent process snapshots exercised rental, privacy, manufacturing, direct service payment and manager purchase. Rerun all flows together at the candidate revision. See [asset service](asset-service.md), [commercial fees](commercial-fees.md) and [operational notices](provider-notifications.md).

### Combined backend checkpoint

See [staging and recovery](vendor-artisan-staging.md), [delivery](transport.md), [field access](field-access.md), [project supply](project-supply.md), [managed supply](managed-supply.md), [point of sale](point-of-sale.md), [booking payments](booking-payments.md), [manufacturing](manufacturing.md), [rentals](rentals.md), [packages](combined.md), [privacy](privacy-closure.md), [insurance](insurance-governance.md), [reviews](reviews.md), [reporting](reporting.md), [CRM](crm.md), [invoices](invoices.md) and [procurement](procurement.md).

The integration harness passed TestCrossServiceCertificationFlows, TestOwnerFunctionalJourneyWithRealServices and TestVendorArtisanPublicRouteCompatibility together in 1040.366 seconds with race detection on an intermediate snapshot. The reinstatement case now requires the suspended token to remain revoked and obtains a fresh session. The Owner registration failure did not recur in this run. Three J10 Business, collection and quote completion journeys also passed locally before subsequent edits. Preserve these tests when updating related contracts.

The staging configuration has been checked offline. TestStagingBrokerPermissions used a private JetStream server and separate worker accounts. Final CI, joined journeys and backlog reconciliation are pending. The populated Provider restore now passes on an isolated PostgreSQL instance. Historical notes below describe their own snapshots.

### Field teams and attendance

Apply Provider migration 53 after staff. Keep tables on rollback once staff have uploaded qualifications. Workers submit separate private identity and professional documents to Verification and offer region and trade shifts. Owners use a fresh step-up for crew assignment and quote rosters. Marketplace receives the quoted headcount and the named crew on a confirmed booking. Replacing the lead invalidates prior codes. Each assignment retains its own attendance. Workers can submit a timesheet after departure, including after removal. The original supervisor can return it or approve an exact charge once. A labour obligation records an agreement only. Payment retains exclusive control of money movement.

`TestCompanyFieldTeams` passed locally against PostgreSQL and Redis with signed service doubles. One of 100 competing shift requests succeeded. An undersized roster and revoked credential blocked the 20-person booking, and removing the lead allowed a replacement. The earlier smaller crew test and timesheet cases passed the Provider race suite. The race-enabled real gateway journey passed with both public prefixes, private worker documents and buyer visibility before and after removal. Final combined regression remains pending.

### Company staff and notifications

Apply Notification migrations 9 and 10 and Provider migrations 51 and 52 before deploying the Provider API and worker. Retain the additive tables on binary rollback. Migration 52 blocks a downgrade once there is staff history. The existing Notification URL and email verification key must be configured on both Provider processes.

Company owners can use **Staff** in the selected business workspace. Verify the current session by email before creating an invitation or revoking access. Verification lasts ten minutes. Staff sign in with the invited email and open **Staff** without creating a merchant workspace. Invitations expire after 72 hours. The email contains instructions only. The API checks the signed-in account, verified email and current invitation version. The authenticated invitation ID carries no authority on its own. The separate invitation token digest in VA06-D remains open.

Cashier and warehouse summaries are restricted to one location. Field workers see their own assigned appointment count. Vendor and Artisan reports require separate permissions and active grants. The combined view also requires explicit combined reporting permission. Each read checks the membership again. Removal preserves the audit and event history and leaves unrelated account access intact. The Staff tab supports reading older records in pages of 50.

Provider migration 51 queues private and urgent service alerts. The worker checks delivery status with Notification. The staff invitation worker retries with a stable request key. Notification acceptance alone does not establish email delivery.

The local gateway run covered service alert readback, staff step-up, employee acceptance, role pause and revocation in 425.01 seconds excluding builds. The extended run reused the locally built race-enabled service binaries with a separate disposable database and passed in 454.11 seconds. It captured the invitation through SMTP, denied a cashier access to seller earnings and verified that the owner could authorize the same order. The subsequent roster pagination and warehouse labels have separate PostgreSQL and browser coverage.

Provider, Notification, Marketplace, Admin, Payment and shared domainkit tests passed with race detection. Both web builds, architecture checks, 350 domain routes and 43 event schemas passed. Chrome at 375 pixels exercised the Staff tab with API fixtures, including warehouse selection, older records, acceptance, combined reporting and removal.

**Next work.** J08 and J37 remain in progress. Implement worker qualifications, assignments, departure handover and branch scopes before delegating operational writes. Staff have no new payout authority. Full financial reporting, custom permission policies and reassignment of active obligations remain open. Local verification does not cover staging CI or image certification. Run each real gateway journey on its own disposable PostgreSQL instance because the Business test database has a fixed name.

### Recovery and urgent visits

Migration 50 preserves prior slots when an ended visit needs rework, access was denied or the buyer reported a missed visit. The worker proposes a time. Buyer approval checks the exact proposal, verification and calendar before allocating the new slot. A new check-in is required. The PostgreSQL test covers conflicts, decline, stale consent and acceptance.

Urgent requests currently support approved leak and drain repair listings with call-out pricing. The customer confirms site safety and a spending cap. The estimate includes one matching call-out fee. The implemented limits are a 24-hour completion window, two-hour arrival window and 15-minute quote validity. These local defaults still need policy review. Scope excludes emergency responder dispatch, property-source mandates and automatic payments.

The gateway change and evidence run passed in 414.775 seconds after correcting the Media service principal. It verified buyer-only photo access, the revised price and the pause while awaiting approval. Mobile Chrome exercised the urgent request, estimate and acceptance forms. Both web builds and verification of 342 routes and 42 event schemas passed.

### Preventive appointments

Migration 49 adds finite service series to eligible fixed-price appointments. Provider creates 2 to 52 visits in the worker calendar in one transaction. Marketplace shows the exact dates, timezone, checklist, response terms, rate and total before acceptance. A held series has one confirmation and each accepted visit has separate evidence, completion and coverage. Cancellation preserves past appointments. There is no automatic renewal or debit.

The recurrence test passed for DST, month-end anchoring, custom intervals, quarterly and annual schedules. PostgreSQL verified a weekly series, contention, confirmation and cancellation preserving an earlier obligation. Mobile Chrome exercised buyer review and cancellation at 375 pixels. Source contracts, renewal, replacement, missed service and invoice reconciliation are still open.

### Private estimates and visit evidence

Provider migration 44 adds private service invitations, assessment notes, itemized quote revisions, expiry and buyer-only acceptance into a worker calendar. Migration 45 adds one-time visit codes and purpose-bound photo evidence. No booking or report action releases money or unlocks property. The same worker and workspace must own the visit. The field workflow currently covers one worker on a privately booked trade, without delegated property mandates. Marketplace and Provider retain the original legacy maintenance endpoints.

The local gateway passed the fixed appointment journey in 428.658 seconds. The PostgreSQL appointment test also checked a revised estimate against an occupied worker calendar, stale acceptance, an invalid material line and wrong or revoked arrival codes. Mobile Chrome fixtures exercised request, assessment, estimate submission and acceptance. The private estimate run passed in 444.356 seconds. The visit and workmanship run passed in 428.407 seconds, including buyer acceptance and a claim against the resulting coverage.

Migrations 46 through 48 add workmanship claims, paused work with buyer approval of extra cost and separately timestamped arrival reports. A pending report on the worker device holds only the booking reference, version, observation time and retry key. It requires manual sync against a live appointment and grants no access. Mobile Chrome exercised saving offline and syncing after reconnect. The Provider appointment test checked timestamp bounds, wrong worker, retry, a stale report, change decisions and rework. Both web builds and the contract check passed with 337 routes and 41 event schemas. The Provider and Marketplace race suites passed before the offline reporting addition. Cross-source authorization, crew substitution and financial reconciliation remain open.

### Artisan publication and appointments

Provider migrations 41 and 42 add versioned service terms, independent moderation and restricted qualification, safety and insurance files. The gateway run in 392.469 seconds verified a Business Artisan block laying offer with a scanned qualification. It checked the fixed and quote-only revisions, region search, omission of restricted files and workspace keys, and removal from the directory on role pause. Service details use the existing 287 canonical trade schemas. Named worker qualification and crew support remain incomplete.

Provider migration 43 reserves individual fixed appointments. The Marketplace buyer accepts the digest of the published service, property type and appointment time. This creates no charge or payout. A PostgreSQL test with a Verification double proved single capacity under 20 buyers, expiry recovery, revocation checks and cancellation. Chrome fixtures at 375 pixels exercised the service form, sign-in, hold, confirmation and cancellation. Both builds passed. The gateway replacement run passed in 300.532 seconds and the architecture boundary check passed before the service changes.

### Safety reviews and returns

Provider migrations 38 and 39 persist a product-wide safety hold and a snapshot of the inspected return for Admin. The gateway run in 325.060 seconds covered a seller safety report, immediate catalogue and stock receipt blocks, separate Admin review and approval, recall status in the buyer order and preserved claim history. The refund reviewer could read the original policy, batch, disposition and findings.

Provider migration 40 supports a ten-minute replacement reservation of the same SKU at the original warehouse from a different batch. The buyer confirms at pickup. The Provider race suite verified that two confirmations produce one collection, stock reconciles and a refund is blocked. Both 375-pixel Chrome fixtures passed. Provider and Marketplace race suites passed in 35.756 and 11.517 seconds. The domain contract check verified 265 routes and 33 event schemas.

### Warranty and seller earnings

Provider migration 37 creates product coverage on accepted collection only where the quoted product specifies an issuer, term and duration. Claim history survives expiry and includes seller diagnosis, proposed remedy, rejection, appeal and buyer agreement. Agreement alone does not prove a completed repair. Both web clients passed mobile Chrome fixture checks. The gateway run with warranty claims passed in 276.852 seconds including builds. PostgreSQL tests covered a timely claim appealed after expiry.

Marketplace migration 13 records seller release confirmation. The local gateway run in 310.416 seconds covered an explicit buyer instruction releasing 833,000 NGN minor units for one settled manifest, a replay and denial on returned goods. The earlier 288.644 second run verified independent Admin review, a supervisor decision with MFA, Payment readback and the buyer receipt. These tests used local services and a test payment rail. The harness used Go race checking with service binary instrumentation disabled.

### Refund review

The seller may request up to the inspected return ceiling. Provider migration 36 records the evidence digest, stable request and reconciliation sequence. Payment migration 9 binds the request to the current allocation, seller and variant. The provider worker uses signed readback to show confirmed amounts and reversals. In the local gateway run of 279.540 seconds a test-only remedy policy and signed service fixtures verified a funded wallet credit of 858,500 NGN minor units across seller, fee and tax shares. Separate Payment and Admin race suites passed. No live refund or provider configuration changed.

The new Admin migration 8 queues independently reviewed decisions for Payment. The expanded gateway test includes actual Admin review and an MFA decision before the signed finance fixture. These are separate approvals. Configure Admin workers with Payment and Provider workers with both Admin and Payment. Run the cross-platform journeys serially per disposable PostgreSQL cluster because Business uses a fixed database name.

### Returns

Provider migration 36 ties each request to an accepted manifest and batch. Seller order lines serialize concurrent requests. The cumulative prorated ceiling uses the gross paid amount including tax. Original product revision, category, region, collection date and terms accompany the case. An owner authorizes physical receipt, checks the batch and quantity, and records findings. Restocking creates a unique receipt against the return. Quarantine and disposal keep returned stock out of saleable inventory. No default return deadline is inferred from free text.

The local gateway passed in 272.376 seconds through two partial handovers, a one-unit return, receipt, inspection, single restock and buyer readback. The Provider race suite rejected concurrent overclaims and a wrong batch. Both mobile Chrome fixtures verified the forms. Inspection alone issues no refund. Structured return windows now mark late requests for review. Original-instrument confirmation still needs coverage.

### Pickup and inspection

Provider migration 35 adds one active manifest per paid seller order, with partial quantities split across reserved batches by earliest expiry. GET `/vendor/shipments/{id}` returns the seller packing slip. The seller presents a short-lived code during the agreed window. The signed Marketplace buyer accepts the quantity or records damage or shortage. The worker retires expired proofs and retains the stock. A buyer acceptance writes one handover movement per allocated lot. Exceptions keep the reservation for review. These actions have no settlement authority.

`TestMultiSellerCommitments` passed with race checking against PostgreSQL including foreign seller denial, stale and reused code rejection, inspection exceptions, and the ledger after acceptance. Chrome at 375 pixels exercised seller pick, pack and code display and buyer acceptance against fixtures.

### Verified goods collection

Provider migrations 33 and 34, Marketplace migration 12 and Payment migration 8 connect accepted seller orders to protected payment. The seller authorizes earnings against verified business identity. The buyer reviews the locked amount, then authorizes hosted collection. Payment binds the grant to the hold, quote and net amounts by order. Provider retains the reserved stock while the outcome is unknown. Both workers read Payment and require verified success and an allocation before reporting paid. Configure both Marketplace processes with the Provider and Payment service URLs and both Provider processes with Payment access.

The local gateway journey passed in 281.435 seconds with a disposable goods policy and test rail. A second submission reused the original hosted intent. The gateway denied a foreign buyer access and refused cancellation during payment. Payment verified the webhook, allocated funds and Provider confirmed its status independently. This covers one paid seller. Combined multi-seller collection, settlement and refunds still require verification. No live policy or rail was activated.

### Unpaid seller orders

Provider migration 32 stores seller orders and line snapshots. The buyer requests seller confirmation after accepting collection terms. Every child order contains only its own seller lines and collection groups. Seller confirmation rechecks live proofs, category grants, publication, prices, held quantities and pickup windows. Declining releases all unpaid orders in the group. Buyer cancellation and expiry close outstanding requests. Each transition queues a seller order event.

The gateway journey passed in 281.806 seconds with actual local Admin authoring, independent MFA approval, activation of a test policy, Payment resolution, terms acceptance, seller confirmation and cancellation. Separate tests exercised two sellers, rejected cross-seller access, and recovered a lost order reply by signed readback. Both 375-pixel Chrome fixtures passed. No collection was attempted.

### Collection and buyer acceptance

Provider migration 31 adds pickup windows. Warehouse owners choose a public meeting point and the number of checkouts they can serve. The buyer selects one window per reserved origin through Marketplace. Provider locks all requested windows in ID order, checks capacity and lot expiry, and reserves all or none. Cancellation and expiry restore capacity. A pickup hold does not authorize dispatch or collection.

Marketplace migration 11 stores accepted terms. GET `/commerce-checkouts/{id}/terms` verifies quantities against the pickup plan and resolves the effective Payment policy. Each taxable component needs an explicit rule, even at zero. Payment checks tax against its named base and isolates the tax allocation. POST `/commerce-checkouts/{id}/accept` rechecks the digest, checkout version and self-collection choice. Acceptance creates no intent or order.

The real gateway compatibility test passed with pickup readback and cancellation in 240.501 seconds including builds. The integration test for two competing buyers found exactly one place available and recovered it on cancellation. Marketplace tested the breakdown against signed doubles, including a changed policy and mismatched pickup quantities. Both web builds and 375-pixel Chrome fixtures passed. The expanded domain generator reports 236 routes and 28 events.

### Payment roles and component fees

Payment retains the artisan domain, identity and earnings wallet for VENDOR and VENDOR_COMPANY. The legacy roles remain bound. Eleven additional policy templates are disabled by default. Admin can propose a beneficiary fee on an eligible gross component with an explicit contract, basis points, rounding and optional cap. The existing maker and checker process applies. Payment checks payer ownership and the disclosed fee at quote lock, creates its own commission lines, and checks seller authority against the type of work.

Set `PAYMENT_SERVICE_URL` on Provider to enable the optional fee lookup. After calculating a volume subtotal, choose **Check seller fee**. The GET endpoint `/finance/fee-preview?preview_id=...` resolves VENDOR_GOODS for NG, NGN, READY_STOCK and GOODS. A missing policy or unavailable Payment service leaves the estimate unavailable. Delivery and tax are excluded. This creates no payment, order or subscription.

Race tests covered Admin approval with a Payment double, Payment allocation with PostgreSQL and a rail double, and Provider preview with a Payment double. The Provider build and a 375-pixel Chrome fixture passed, including a failed policy refresh. Full buyer checkout, integrated refunds and other fee bases and bearers remain open. No live policy was activated.

### Buyer stock reservations from baseline `dc8ef59`

VA11, VA12, VA17, VA47 and VA53 now cover temporary stock reservations for ready-stock goods in NGN. The product subtotal excludes delivery and tax. A reservation creates no order, charge, settlement or right to dispatch. The existing property checkout uses separate tables and routes.

1. Marketplace snapshots up to 50 distinct cart selections in `POST /commerce-checkouts`. The buyer requests a quote and reviews the price, delivery, returns and warranty terms. `POST /commerce-checkouts/{id}/hold` requires the current version and reviewed `quote_digest`. The 15-minute window starts at quotation. A retry never extends it.
2. Marketplace records the pending action before contacting Provider. The signed Marketplace buyer must match the quote buyer, checkout, quote ID and digest. Provider reads both proofs from Verification before opening the allocation transaction. It locks the current publication and account, checks the policy and price book, locks eligible vendor lots by ID, then allocates earliest expiry first. A shortfall rolls back the entire transaction across sellers. Owner reservations and transfers share the same lot locks.
3. `GET /commerce-checkouts` lists up to 50 current quotes and reservations for the buyer. `GET /commerce-checkouts/{id}` reconciles pending or held state. `POST /commerce-checkouts/{id}/cancel` uses the current version. Cancellation can arrive before a delayed hold and closes the quote permanently. The Vendor inventory view shows the checkout share of reserved quantity and the nearest expiry without disclosing buyer or checkout identifiers.
4. Provider uses `POST /internal/v1/vendor-artisan/commerce/commitments/hold`, `POST .../cancel` and `GET .../{quote_id}` restricted to Marketplace. The quote ID is the stable lookup key even if the caller lost the hold ID. A cancelled row may exist without any allocation. The worker closes whole expired commitments in batches of 50 every 15 seconds. Availability excludes expired reservations immediately.
5. The Provider outbox records `artisan.commerce_hold.updated.v1` and `artisan.price_book.changed.v1`. Marketplace consumer `marketplace-commerce-holds` schedules a signed status read for matching checkouts. It cannot grant a hold from the notification. Every 30 seconds the Marketplace worker leases up to 50 due rows for one minute. After an uncertain response it reads the commitment first, then retries a missing action with its original checkout-scoped key. Version and pending-action checks prevent a delayed success from overwriting cancellation.

**Lot reconciliation.** An owner can use **Check stock movements** in Provider inventory or call `GET /vendor/inventory/{id}/reconciliation`. A single database snapshot compares receipts plus incoming transfers less dispatches and handovers with on-hand stock, and matches each reservation with its opening and closing movements. The pending expiry field distinguishes lapsed holds awaiting worker entries from live reservations. The comparison never corrects stock automatically. `TestVendorProductDraftHistoryAndSKUOwnership` covers inbound and outbound balances, foreign account denial and detection of a deliberate one-unit discrepancy.

**Low stock.** Owners can set a threshold and target per warehouse, SKU and unit in the inventory form or through `POST /vendor/inventory/replenishment`. Use the version from the workspace read or zero for a new rule. Both quantities at zero disable a rule. The matching GET calculates the quantity needed to reach the target when available stock is at or below the threshold. This excludes live holds, expired lots, transfers in transit and customer stock. Suggestions are calculated on demand. They never authorize a purchase.

**Deployment and recovery.** Apply Provider through migration 00036, Marketplace through 00013, Admin through 00008 and Payment through 00009. Upgrade Provider API and worker before enabling Marketplace holds. Keep both additive schemas on binary rollback. Do not downgrade over live holds or pending actions. If checkout requests time out, inspect pending actions and due times, verify the Provider and Verification dependencies and restore worker processing. Use the signed readback before retrying. Do not manually clear reservations or update stock balances.

**Local evidence.** `TestMultiSellerCommitments` covers two sellers, reverse line order, lost eligibility, stale prices, short stock, expiry and cancellation. In a separate contention phase, one of 100 simultaneous buyers obtained the available quantity. `TestCommerceReconcilesLostResponse` covers timeouts on hold and cancellation, replay, foreign producer rejection, a delayed event and queued delivery across an embedded JetStream restart. `TestCommerceRecoveryBeforeSend` covers a recorded intent with no remote write, a mismatched reply and recovery by signed readback. `TestVendorArtisanPublicRouteCompatibility` exercised the real gateway, verification, hold, inventory and release. Both service suites with Go race detection, both web builds, architecture checks, 216 domain routes and 27 event schemas passed locally. Chrome at 375 px with fixtures verified buyer hold, navigation, resume, refresh, release, Provider inventory refresh, lot reconciliation and the threshold form. The gateway journey passed with race-enabled binaries in 490.567 seconds including builds. It covered the checkout routes. The subsequent inventory reconciliation and replenishment changes have separate service and browser coverage. Staging CI and OCI certification remain unverified.

**Next work.** Add seller delivery and address support. Recheck all current grants before confirmation and preserve active obligations after withdrawal. Use Payment readback for collection, unknown outcomes and refunds. Continue payment readback, fulfilment, returns and both web interfaces. Staff controls, Artisan scheduling, rentals, custom production, mixed orders, public image derivatives and other open groups remain in the matrix.

**Recheck locally.** Run `python scripts/contracts/generate_domain_services.py --check`, the architecture script, and `npm ci` then `npm run build` inside each web app. Use disposable PostgreSQL and Redis instances with `CF_TEST_POSTGRES_URL`, `CF_TEST_REDIS_ADDR`, `CF_REQUIRE_INTEGRATION=1` and `GOWORK=off`. Run `go test -count=1 ./...` within each affected service and `go test -count=1 -v -run '^TestVendorArtisanPublicRouteCompatibility$' .` inside `tests/e2e`. The initial local Windows run used `CF_E2E_NO_RACE=1`. For the race run, add `C:\mingw64\bin` to the process PATH, set `CGO_ENABLED=1` and `CF_E2E_NO_RACE=0`, and pass `-race` to Go tests. Browser checks used temporary Playwright fixtures, separate from the committed real-process Go tests.

Three pre-existing local changes were excluded from the previous push. They are `go.work.sum`, `tests/e2e/platform_test.go`, and `tests/e2e/cross_platform_test.go`. The local real-service tests used those existing port allocation changes. Preserve them in this workspace and check the pushed revision in CI.

Baseline `ca288446a4edaacb7d19b73d7130635f25cc4bb2`. The requirements matrix records individual requirements and the 43 backend acceptance journeys. This page records the order of work and the next verification gate.

| Work packages | Deliverable | Status |
| --- | --- | --- |
| 01 | Reproduce the baseline failure, establish legacy route parity, and verify migration compatibility | In progress |
| 02–09 | Shared sign-in, legal workspaces, independent Vendor and Artisan grants, staff permissions, taxonomy, and discovery | In progress |
| 10–22 | Vendor commerce from catalogue and inventory through orders, fulfilment, returns, and supplier operations | In progress |
| 23–31 | Artisan service listings, quotes, scheduling, completion, warranties, and workforce | In progress |
| 32–42 | Mixed orders, Payment lifecycle, dashboards, financial administration, trust, and operations | In progress |
| 43–56 | Verify cross-service counterparts as each feature lands. Close gateway, migration and rollback, operational, and staging gates | Open |
| Provider web | Sign-in, role onboarding and switching, Vendor storefront and order management, and Artisan work management | In progress |
| Marketplace web | Customer discovery, product checkout and order management, and Artisan requests, quotes, and booking | In progress |

For each package, record source contracts and owners, then implement the owning service and affected counterparts together. Verify database upgrades, authorization failures, retries, and successful journeys as applicable. Generate OpenAPI and Postman from the same route definitions, and record named tests and outcomes before closing a matrix row. Carry the Provider and Marketplace web flows forward as their APIs become available.

The first cross-service demonstration is Owner-to-Artisan maintenance with Payment confirmation and refund verification. Vendor purchase follows. The existing `artisan-service` trust identity and `artisan_db` stay in place during the additive migration. Perform the repository and deployment rename after the compatibility cutover gate J39.

## Earlier checkpoint

- The local and GitHub `staging` commits matched the audited baseline. The checkout already had edits in `go.work.sum`, `tests/e2e/cross_platform_test.go`, and `tests/e2e/platform_test.go`.
- `TestOwnerFunctionalJourneyWithRealServices` passed three times from a clean archive of the audited GitHub commit on Windows with isolated PostgreSQL and Redis and local service race instrumentation disabled. The GitHub CI 404 has no confirmed root cause.
- `TestVendorArtisanPublicRouteCompatibility` passed through the real gateway, Notification and local SMTP capture, Provider, and Marketplace. It proved route parity, immediate session revocation, dual-role draft creation, sanitized discovery, and session-bound step-up. A workspace-owned business document went through Media scanning and Verification sandbox readback. A different account could not read the case.
- `TestProviderUpgradePreservesLegacyArtisanIdentity` passed at the current tested migration head with version 4 account, profile, credentials, work, quote, and warranty rows. The fixture checks rollback to version 4 and preservation of the previously issued refresh token.
- `TestProviderOnboardingCreatesSixIsolatedDraftPaths` covers all role/legal-type combinations, workspace selection, and adding the second role to a submitted workspace. Starting and submitting the second application leaves the first application's details and version intact. Both roles still require evidence.
- `TestProviderWorkspaceRegistrationDraftIsPrivate` covers a second company under the same sign-in, request replay with the same workspace ID, and isolated legal names, registrations and role drafts.
- Category evidence has its own Verification case and Media upload scope per workspace, role and requested category. The real compatibility journey passed through upload, scanning, submission and sandbox readback. It rejected reusing a legal-registration document and restricted cross-role and cross-account access. Chromium verified the Provider category upload and case readback with API fixtures. A verified proof does not activate a role or approve publication.
- `TestProviderCatalogueImportsPinnedDraftIdempotently` passed on PostgreSQL. The dry run counted 1,455 nodes, and applying twice imported one draft per canonical leaf, 23 navigation links, and 20 unit codes. The schema enforces draft publication state.
- The extended `TestVendorArtisanPublicRouteCompatibility` passed signed Admin intake, an assigned reviewer proposal, a separate supervisor decision with MFA, and scoped decision readback. The Artisan category received approval while the Vendor category still required evidence. Publication requires separate policy and role grants.
- `TestCanonicalAttributeSchemas` exercised draft attributes for 1,089 canonical types and rejected unknown fields, wrong roles and stale versions. Provider catalogue endpoints support role and parent browsing, name search and schema preview.
- `TestVendorProductDraftHistoryAndSKUOwnership` passed product versioning, SKU isolation, invalid units, cross-account denial, warehouse receipt, concurrent stock holds, customer ownership, release and worker expiry on PostgreSQL. Chromium with API fixtures verified the responsive Vendor product draft editor and minor-unit pricing. Drafts are private. Draft pricing currently accepts NGN.
- The same PostgreSQL journey exercised versioned all-units and marginal SKU pricing, current-book lookup, rejection of superseded prices and preservation of historical subtotal previews. Browser checks with fixtures covered adding a tier, previewing a subtotal, creating a warehouse, recording a receipt, and reviewing the resulting batch on a narrow screen. Preview amounts exclude tax and delivery and have no Payment authority.
- Provider and Marketplace production builds passed. Chromium smoke tests with API fixtures checked email login, role selection, separate company setup, adding and submitting a second role, assignment acceptance, Owner quotes, Marketplace filtering, and narrow-screen layout. Cross-service behavior is covered by the real-process tests.
- J39 remains open. The image workflow lists 12 components, and this Windows environment has no Docker or Podman command for image certification. The physical rename remains behind the spec's J39 gate.
- `TestPMJ10MaintenanceArtisanCollectionRealProcess` passed through delegated PM maintenance, Artisan quote, approved Owner checkout, Payment rail settlement, and the assigned Artisan's receipt. `TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess` verified off-platform payment. `TestActualOwnerFinancialCoreConsumer` passed with race checking and a local rail fixture. It verified funding, assigned-provider authorization, and an unknown refund later confirmed as a partial refund without double counting.

- Admin and Provider publication policy tests covered imported type validation, distinct reviewer and supervisor, a fresh MFA decision, digest comparison, publication retry, and forward retirement. The real gateway journey also verified that a pending Vendor role stays separate from Artisan approval, pause, verified resume, and withdrawal. Withdrawal remains pending until outstanding obligations can be reconciled.
- PostgreSQL import tests covered duplicate SKUs, dry-run rollback, stale conflicts, cross-account denial and stable commit IDs. Chromium with API fixtures covered the import dialog and role controls on a narrow screen.
- Category expansion and scheduled proof expiry passed PostgreSQL tests. A second eligible category remains active until its own proof expires. The transfer journey tested reserved stock, in-transit balance, wrong destination, short receipt, immutable movements and duplicate handling. Chromium covered dispatch and receiving.
- The extended gateway journey verified workspace-bound Media uploads, separate Vendor approval, a moderated product with explicitly published category policy, public product search and detail, hidden private identifiers, and immediate removal on pause. Saved items, comparisons and cart lines passed authenticated creation, duplicate rejection, update, isolation and deletion. Browser fixtures checked filter navigation, variant availability, delivery terms, buyer sign-in and cart changes. Product images remain restricted in Media pending a public derivative workflow.

## Commercial and project work

Provider migrations 54?63 add [procurement](procurement.md), [manufacturing](manufacturing.md), [rentals](rentals.md), [point of sale](point-of-sale.md), [CRM](crm.md), promotion reservations, [reviews](reviews.md), [commercial invoices](invoices.md), [project supply](project-supply.md) and coverage. See [source authorizations](project-supply-authority.md) for Owner 31 and Business 48. Professional Services 5 holds project approvals. Marketplace 14 records requested quantities independently of sale units.

The project tests passed with local HTTP counterparts. A stale digest, incorrect quantity, substitution of days for hours, an out-of-scope quote and a contractor attempting inspector acceptance were denied. Split orders reserved 1000 bags. Expiry released only the undelivered order. The Professional Services retry test verified one stable remote request key across an outage and successful local replay.

## Field access, governance and maintenance

- The Provider race suite passed at the commercial and project checkpoint in 111.774 seconds for integration tests. Subsequent targeted race runs covered updated catalogue policy including retained order snapshots, project supply, appointments, urgent repairs, company workers, communication grants, offline records and safety. See [field access](field-access.md), [insurance and governance](insurance-governance.md), [combined packages](combined.md) and [managed supply](managed-supply.md).
- All three PMJ10 real-process maintenance tests passed on a disposable stack with race instrumentation and a controlled external payment adapter. Business maintenance took 44.33 seconds, Owner approval and completion 31.78 seconds and Owner collection 25.24 seconds. These are local results with the workspace port allocation helper. An independent regression run uses the repository port allocation.
- The staging Backend failure on dc8ef59 was a test trying to reuse an explicitly revoked session after Admin reinstatement. The regression now checks fresh sign-in and denial of the previous token. This failure is distinct from the earlier Owner 404. The CI toolchain was updated to 1.26.12, x/net to 0.64.0 and compress to 1.20.2. Both local Gitleaks 8.28.0 scans passed after reviewing the 38 catalogue field-name matches. No new staging CI verdict is implied.
