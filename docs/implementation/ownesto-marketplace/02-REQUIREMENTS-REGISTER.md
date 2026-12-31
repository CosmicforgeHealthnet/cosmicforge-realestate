<!-- Written by scripts/closure/marketplace_documents.py. Do not edit by hand. -->

# Requirements register

336 requirements: every heading of E01 to E15, AT01 to AT09, the 272 numbered clauses of M01 to M34 and the scenarios A to P. Results are those of the full run recorded for commit `b2c8afd75856a8d68d273f4e2af210228f1f2a0a`; a named test that did not pass there makes an internal gap.

The full words are in [specification.json](specification.json), the reviewed links to code and tests in [`scripts/closure/marketplace.map`](../../../scripts/closure/marketplace.map), and every row with files, routes and results in the [system-wide register](../system-closure/requirements-register.json). `python scripts/closure/register.py --check` validates all of them.

| Status | Requirements |
| --- | --- |
| EQUIVALENT_IMPLEMENTATION_VERIFIED | 1 |
| EXTERNAL_CAPABILITY_UNAVAILABLE | 2 |
| IMPLEMENTED_AND_VERIFIED | 22 |
| INTERNAL_GAP_REMAINS | 311 |

## E01 How to use this document

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E01.01 | Implementation map: E02–E03 establish the baseline, application boundaries and service owners. E04–E06 define account identifiers, linking, notifications and recovery. E07–E10 define acquisition, construction, records and ownership. E11 onw… | a workflow | IMPLEMENTED_AND_VERIFIED | scripts/closure/register.py checks that every numbered requirement names code and a test or a recorded dependency |
| E01.02 | Precedence: The later decisions in this document supersede conflicting legacy wording. Use passwordless OTP. Retain the old password and social sign-in wording in the source register for traceability only. Do not introduce a password fallba… | CustomerRentalRealProcess, CustomerAccountLinks, AccountRecoveryRevealsNothing | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerAccountLinks: not run |
| E01.03 | Customers and scope: Serve seekers, residential and commercial tenants, land lessees, individual and joint buyers, corporate representatives, developers’ customers, short-let guests, hotel and resort guests. No compulsory intermediary. A ve… | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerBuyersRealProcess, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestMarketAccountClosesOnlyWithoutObligations: not run |
| E01.04 | Reading conventions: “Existing” means a repository artefact was identified. “Proposed” means a delivery requirement. Route names outside the inventory are design suggestions until reconciled with current contracts. Expiry periods, performan… | a workflow | IMPLEMENTED_AND_VERIFIED | the contract checks refuse a route that is served and not declared, or the other way round |

## E02 Staging baseline and audit method

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E02.01 | What to preserve: The pinned public Marketplace contract declares 311 operations. These include customer OTP and recovery, property search and passports, short stays, professional mandates, quotes, evidence, goods, custom orders, equipment … | CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | the Contracts workflow compares every existing operation with its published version; the old web client belongs to the frontend assignment; TestCustomerRentalRealProcess: not run |
| E02.02 | Where to inspect: contracts/public/openapi/marketplace.yaml contracts/internal/openapi/individual-owner-service-domain.yaml services/marketplace-service/internal/customer/ services/property-operations-service/internal/passport/ services/pro… | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run |
| E02.03 | Required engineering register: At the work SHA, regenerate public and internal inventories. Join by service, method and path. For each requirement record actor, authority, permission, existing implementation, missing operation, event, clien… | a workflow | IMPLEMENTED_AND_VERIFIED | the register is computed from the recorded test run and refuses a named test that does not exist or did not pass |

## E03 Service responsibilities

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E03.01 | Ten existing services and the gateway: Marketplace owns customer accounts, profiles, preferences, search projections, saved decisions, participation, customer task lists, orders and checkout coordination. It must recheck the source before c… | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerBuyersRealProcess, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestCustomerProtectionRealProcess: not run |
| E03.02 | Ecosystem boundaries: CF Meet supplies permitted communications. CosmicForge Pay sits behind Payment. Keep Centralized Admin and CosmicForge AI adapters disabled until contract, privacy and activation tests pass. No AI approval of title, fi… | CentralizedAdminIsOff, PS26OffByDefault | IMPLEMENTED_AND_VERIFIED | — |

## E04 Ownesto ID issuance and storage

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E04.01 | Identifier policy: Issue a unique alphanumeric Ownesto ID at registration in Marketplace, Property Operations, Property Manager, Professional Services and Vendor & Artisan. Include existing, invited and staff member user accounts in those p… | FiveApplicationsGiveFiveIdentifiersAndNoLink, CollidingIdentifiersAreDrawnAgainAndNeverReused | INTERNAL_GAP_REMAINS | TestFiveApplicationsGiveFiveIdentifiersAndNoLink: not run; TestCollidingIdentifiersAreDrawnAgainAndNeverReused: not run |
| E04.02 | Proposed registry placement: Implement one internal registry module with its own migrations and restricted service interface, initially in the existing Verification service. Keep it separate from government ID evidence. Reassess independent… | ParallelRegistrationGivesOneIdentifier, CollidingIdentifiersAreDrawnAgainAndNeverReused | INTERNAL_GAP_REMAINS | TestParallelRegistrationGivesOneIdentifier: not run; TestCollidingIdentifiersAreDrawnAgainAndNeverReused: not run |
| E04.03 | Recovery and rollout: On registration write a durable allocation request alongside the domain account. Try immediate allocation. If unavailable, show ID pending, allow ordinary login and disable linking until confirmed. Backfill in resumabl… | CustomerAccountLinks, AccountLinksAcrossServices, SuspensionReportReviewAndClosure | INTERNAL_GAP_REMAINS | TestCustomerAccountLinks: not run; TestAccountLinksAcrossServices: not run; TestSuspensionReportReviewAndClosure: not run |

## E05 Linking accounts in both directions

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E05.01 | Entry and discovery: Offer Link existing account during onboarding and under Settings → Connected accounts in all five applications. Source must be signed in. Choose the destination product, then enter its Ownesto ID or verified email or ph… | AccountLinksAcrossServices, LinkingNeedsBothSidesAndTellsBoth, LookupsRevealNothing | INTERNAL_GAP_REMAINS | TestAccountLinksAcrossServices: not run; TestLinkingNeedsBothSidesAndTellsBoth: not run; TestLookupsRevealNothing: not run |
| E05.02 | Consent ceremony: 1. The initiating account reconfirms authentication, selects exact information requested and confirms the destination. Record source consent, session assurance, purpose, scope digest and expiry. Do not expose recipient det… | LinkingNeedsBothSidesAndTellsBoth, AccountLinksAcrossServices, LinkRequestLimitsAndBlocks | INTERNAL_GAP_REMAINS | TestLinkingNeedsBothSidesAndTellsBoth: not run; TestAccountLinksAcrossServices: not run; TestLinkRequestLimitsAndBlocks: not run |
| E05.03 | State handling: PENDING → APPROVED \| REJECTED \| CANCELLED \| EXPIRED \| REVIEW APPROVED → ACTIVE link ACTIVE → SUSPENDED \| REVOKED A reviewer can resolve an identity discrepancy but cannot approve for either user. A changed scope require… | OppositeRequestsBecomeOne, SuspensionReportReviewAndClosure, LinkingNeedsBothSidesAndTellsBoth | INTERNAL_GAP_REMAINS | TestOppositeRequestsBecomeOne: not run; TestSuspensionReportReviewAndClosure: not run; TestLinkingNeedsBothSidesAndTellsBoth: not run |

## E06 Link contracts and notification guarantees

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E06.01 | Proposed routes under each product prefix: GET /me/ownesto-id GET /account-links POST /link-requests GET /link-requests?direction=incoming POST /link-requests/{id}/{approve\|reject\|cancel\|report} POST /account-links/{id}/{revoke\|report} … | CustomerAccountLinks, ManagerAccountLinks, ProviderAccountLinks, ProfessionalAccountLinks | INTERNAL_GAP_REMAINS | TestCustomerAccountLinks: not run; TestManagerAccountLinks: not run; TestProviderAccountLinks: not run; TestProfessionalAccountLinks: not run; TestLookupsRevealNothing: not run; TestLinkRequestLimitsAndBlocks: not run |
| E06.02 | Mandatory completion alerts: Notify BOTH accounts in-app, by email and by SMS to their respective verified contacts after successful linking. Include both application names and Ownesto IDs, timestamp and a safe route to review or report. No… | LinkMessagesAreTrackedHonestly, AccountLinksAcrossServices | INTERNAL_GAP_REMAINS | TestLinkMessagesAreTrackedHonestly: not run; TestAccountLinksAcrossServices: not run |

## E07 Acquisition before an owner account exists

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E07.01 | A customer can finish the purchase in Marketplace: Create an acquisition record against the accepted sale, purchaser party and source asset. Support an individual, joint buyers with shares, a company and its representative. Keep payment, co… | CustomerBuyersRealProcess, CustomerConstructionRealProcess, MarketAcquisitionsNameOnlyKnownPeople | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestMarketAcquisitionsNameOnlyKnownPeople: not run |
| E07.02 | Proposed authority model: Property Operations records a verified purchaser party reference even before a login is linked. Marketplace may submit buyer responses, upload supporting evidence and show authorised purchase records via signed int… | CustomerBuyersRealProcess, CustomerConstructionRealProcess, ContestedAndRefusedClaims | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestContestedAndRefusedClaims: not run |
| E07.03 | Failure exercise: Two buyers complete a joint purchase. One installs Property Operations a year later. They can discover only their authorised interest. The other buyer’s identity files remain private. A company director who bought personal… | CustomerBuyersRealProcess, CompanyPurchaseKeepsLegalIdentity | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCompanyPurchaseKeepsLegalIdentity: not run |

## E08 Connect an existing property to a workspace

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E08.01 | Customer experience: After approval of the connection, offer Find my existing properties. Present only eligible candidates with a safe summary of property, purchase, ownership capacity, verification state, available records and next action.… | CustomerConstructionRealProcess, CustomerBuyersRealProcess, ContestedAndRefusedClaims | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestContestedAndRefusedClaims: not run |
| E08.02 | Proposed operations: Marketplace GET /acquisitions GET /acquisitions/{id}/history Marketplace POST /acquisitions/{id}/sharing-consents Property Operations GET /property-claims/candidates POST /property-claims GET /property-claims/{id} POST … | CustomerConstructionRealProcess, CustomerBuyersRealProcess, ContestedAndRefusedClaims | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestContestedAndRefusedClaims: not run |
| E08.03 | Three distinct results: If the workspace already holds the asset, return the existing record. For an approved ownership relationship without a workspace mapping, attach the same asset to the eligible workspace. For an actual ownership chang… | CustomerConstructionRealProcess, CustomerBuyersRealProcess, ContestedAndRefusedClaims | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestContestedAndRefusedClaims: not run |

## E09 Property passport and record continuity

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E09.01 | One property history across applications: Extend the existing passport. Resolve each (origin, source_property_id) through an authoritative mapping to a stable asset reference. Identical UUIDs in separate origins do not establish equivalence… | CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| E09.02 | Record manifest: component(id, asset_id, type, source_service, source_ref, source_version, issuer_ref, effective_at, expires_at, status, visibility, supersedes) Include land survey and boundaries, title and legal checks, transaction history… | CustomerConstructionRealProcess, PS25PassportAndPublicationTrustGate, PS25PublicationProofAndPassportAccess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| E09.03 | Consent and revocation: Record purpose, audience, asset, source, permission, duration and every download. Check authorisation on each read. Invalidate cached previews and stop issuing links immediately on withdrawal. Use a mediated download… | MarketTrustPassportProvesOnlyWhatWasChecked, BuyerReadsWhatTheSellerShares | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestBuyerReadsWhatTheSellerShares: not run |

## E10 Construction and remote supervision

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E10.01 | One customer project from land to keys: Marketplace exposes My projects without requiring a landlord login. Property Operations owns the project authority and accepted asset hierarchy. Add a customer-scoped internal adapter where existing p… | CustomerConstructionRealProcess, CustomerBuildsSixUnits, JointBuyersAgreeBeforeBuilding, MarketProjectsBindTheCustomer | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestCustomerBuildsSixUnits: not run; TestJointBuyersAgreeBeforeBuilding: not run; TestMarketProjectsBindTheCustomer: not run |
| E10.02 | Proposed customer facade: /projects/{id}/brief, /budget, /tenders, /orders, /milestones, /inspections /projects/{id}/changes, /charges, /defects, /handover, /aftercare Expose list, detail and named actions according to service authority. A … | CustomerConstructionRealProcess, MarketProjectsBindTheCustomer | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestMarketProjectsBindTheCustomer: not run |

## E11 Customer APIs and search

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E11.01 | Proposed Marketplace resource families: Under /api/v1/marketplace use GET for scoped collections and detail, POST for commands, PATCH for mutable drafts and DELETE for revocable preferences. Retain all compatible existing paths. Generate Op… | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerBuyersRealProcess, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | the chapter calls its paths suggestions until reconciled; docs/implementation/ownesto-marketplace/18-API-COVERAGE.csv names the served operation for each family; TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerConstructionRealProcess: not run |
| E11.02 | Search and pricing: Build a read model from eligible personal and business supply. Index source, property, offer type, region, map bounds, characteristics, verification, availability, currency and total cost basis. Apply category filters in… | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |

## E12 Transaction safety and dispute management

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E12.01 | Keep obligations and money separate: Use the existing Payment Service and configured CosmicForge Pay adapter. Marketplace supplies an authorised obligation reference. Payment resolves amount, fee, beneficiary, currency and valid price versi… | CustomerRentalRealProcess, CustomerBuyersRealProcess, CustomerStayRealProcess, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerReadsWhatTheyPaid: not run |
| E12.02 | Fraud controls: Require documented legal-team review and current authority before property publication. Track source, reviewer, checks performed, effective date, expiry and limitations. Re-evaluate on edit, relisting or proof change. Quaran… | CustomerProtectionRealProcess, PublicationNeedsProvenAuthorityRealProcess | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run |
| E12.03 | Financial activation: Use isolated test funds. Document unavailable payment features separately, including custody, protected releases, mandates and partner finance. Do not promise escrow or government registration. Require provider capabil… | LiveOperationsCannotBeEnabled, CapabilityEvidenceCannotActivateProduction | IMPLEMENTED_AND_VERIFIED | — |

## E13 Reliability and operational controls

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E13.01 | Contract rules: Every mutation carries an intent key and body fingerprint. Scope replay to actor, product, workspace and command. Return the original result for the same body and conflict for a changed body. Lock or compare versions on cont… | MarketRentalApplicationIsDraftedAndSubmittedOnce, MarketTransactionsWithAnOwner | INTERNAL_GAP_REMAINS | TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run; TestMarketTransactionsWithAnOwner: not run |
| E13.02 | Events and recovery: Proposed events include account.id.assigned.v1, account.link.approved.v1, account.link.revoked.v1, purchase.closed.v1, claim.attached.v1, project.handover.accepted.v1 and passport.component.changed.v1. Map to existing s… | CustomerRecordFeedJoinsOwnersAndCompanies, OutboxRelayToJetStreamWithRecoveryAndContracts, EventNamespaceRejectsWildcards | INTERNAL_GAP_REMAINS | TestCustomerRecordFeedJoinsOwnersAndCompanies: not run |
| E13.03 | Security, observability and support: Enforce audience checks, resource-level permissions, scoped uploads, scan completion, redacted logs, encryption, key rotation and session revocation. Sensitive grants fail closed on unknown authority. Au… | MeasuresFitTheSchema, MarketplaceLoad, SuspensionReportReviewAndClosure | INTERNAL_GAP_REMAINS | TestMarketplaceLoad: not run; TestSuspensionReportReviewAndClosure: not run |

## E14 Delivery sequence and acceptance

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E14.01 | Run on staging only: Use an isolated checkout. Preserve concurrent Property Operations frontend changes. Fetch staging before every push, reconcile conflicts without overwriting others and regenerate shared contracts at the resulting SHA. N… | a workflow | IMPLEMENTED_AND_VERIFIED | promotion is closed in promote.yml and every workflow runs on staging |
| E14.02 | Required output: Commit source, migrations, public and internal OpenAPI, event schemas, architecture decisions, generated client examples, configuration samples without secrets, backfill and rollback runbooks, service permissions, test evid… | a workflow | IMPLEMENTED_AND_VERIFIED | scripts/closure/register.py --check and the contract checks fail when a document and the code differ |

## E15 Cross-service acceptance tests

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| E15.01 | Use isolated accounts and real gateway calls | AccountLinksAcrossServices, CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestAccountLinksAcrossServices: not run; TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestCustomerProtectionRealProcess: not run |
| AT01 | AT01: Register an account in each of five products with the same verified contact. Verify five distinct IDs, separate sessions and no implicit links. Force allocation collision and restart during backfill. Confirm no ID changes or reuse. | FiveApplicationsGiveFiveIdentifiersAndNoLink, ParallelRegistrationGivesOneIdentifier, AccountLinksAcrossServices, CollidingIdentifiersAreDrawnAgainAndNeverReused | INTERNAL_GAP_REMAINS | TestFiveApplicationsGiveFiveIdentifiersAndNoLink: not run; TestParallelRegistrationGivesOneIdentifier: not run; TestAccountLinksAcrossServices: not run; TestCollidingIdentifiersAreDrawnAgainAndNeverReused: not run |
| AT02 | AT02: Link accounts with different contacts by ID. Reject a first request, expire another and approve the third. Replay and race approval. Confirm one link, six logical notifications, no duplicates and no third-party visibility. Test a fail… | AccountLinksAcrossServices, LinkMessagesAreTrackedHonestly, LinkingNeedsBothSidesAndTellsBoth | INTERNAL_GAP_REMAINS | TestAccountLinksAcrossServices: not run; TestLinkMessagesAreTrackedHonestly: not run; TestLinkingNeedsBothSidesAndTellsBoth: not run |
| AT03 | AT03: Test email and phone discovery with missing, recycled and conflicting contacts. No account enumeration. Verify stale approval, replay, suspended target and changed scope are refused. Revoke from either side. A third connected app inhe… | AccountLinksAcrossServices, SuspensionReportReviewAndClosure, LookupsRevealNothing, LinkRequestLimitsAndBlocks | INTERNAL_GAP_REMAINS | TestAccountLinksAcrossServices: not run; TestSuspensionReportReviewAndClosure: not run; TestLookupsRevealNothing: not run; TestLinkRequestLimitsAndBlocks: not run |
| AT04 | AT04: Submit an application to an owner and a company. Revoke an agent, request evidence, correct screening, sign, pay, move in, report a defect, challenge deductions and close. A roommate cannot retrieve another applicant’s private documen… | CustomerRentalRealProcess, MarketplaceCustomerRentsFromACompany, PMJ20DelegatedCommandsAndRevocationRealProcess, MarketRentalApplicationIsDraftedAndSubmittedOnce | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketplaceCustomerRentsFromACompany: not run; TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run; TestMarketGroupsShareOnlyWhatTheyShould: not run |
| AT05 | AT05: Buy land with no owner login. Block premature transfer. Record the approved purchaser, verify building authority, commission six units, reject one milestone, correct and accept it. Link later, restart during import and confirm one par… | CustomerConstructionRealProcess, CustomerBuildsSixUnits | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestCustomerBuildsSixUnits: not run |
| AT06 | AT06: Repeat for a company, a director who leaves, joint buyers, a nominated email that differs from the verified buyer and an occupied property. Deny incorrect destinations. Confirm loss of former seller rights and preservation of historic… | CustomerBuyersRealProcess, CompanyDealPassesToAColleague, CompanyPurchaseKeepsLegalIdentity, ContestedAndRefusedClaims | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCompanyDealPassesToAColleague: not run; TestCompanyPurchaseKeepsLegalIdentity: not run; TestContestedAndRefusedClaims: not run |
| AT07 | AT07: Race two customers for one unit. Deliver callbacks twice and out of order. Interrupt checkout after collection. Verify one confirmed reservation or an explicit reconciliation case, correct refund balance and no double debit. | CustomerStayRealProcess, CustomerRentalRealProcess, MarketplaceOffPlanRace, DurableWebhookRecoveryAndReplay | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestCustomerRentalRealProcess: not run; TestMarketplaceOffPlanRace: not run; TestMarketplaceReservationRaceAndEndedProof: not run |
| AT08 | AT08: Expire a listing’s legal evidence after search. Refuse commitment, remove the stale result and open review. Test lost broker events, revoked documents, stale sessions and unavailable verification. | CustomerProtectionRealProcess, MarketplaceReservationRaceAndEndedProof, DependencyOutagesFailClosedRealProcess | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run; TestMarketplaceReservationRaceAndEndedProof: not run |
| AT09 | AT09: Confirm each M-series journey through success, denied access, conflict, interrupted submission and reload. Record both parties’ persisted views. Separately test client behaviour, assistive technology and provider delivery. No fabricat… | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerBuyersRealProcess, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | every M journey runs through the gateway against real processes with both sides read back; the client and assistive technology belong to the frontend assignment; TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestCustomerProtectionRealPr |

## M01 User Modes and Customer Dashboard

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 01.01 | This section explains who uses the platform, the boundaries of each user role and the main information, tasks and decisions available from the user dashboard. | MarketTransactionsWithAnOwner, MarketGroupsShareOnlyWhatTheyShould, CustomerRentalRealProcess, MarketCompanyRequestsKeepTheOffer | INTERNAL_GAP_REMAINS | TestMarketTransactionsWithAnOwner: not run; TestMarketGroupsShareOnlyWhatTheyShould: not run; TestCustomerRentalRealProcess: not run; TestMarketCompanyRequestsKeepTheOffer: not run |
| 01.02 | One account can act as property seeker, residential tenant, commercial tenant, land lessee, buyer, joint buyer, short-let guest, hotel guest or resort guest. | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerBuyersRealProcess, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 01.03 | Dashboard for saved properties, searches, comparisons, viewings, applications, offers, bookings, leases, purchases, payments, maintenance, professional appointments, disputes and documents. | MarketTransactionsWithAnOwner, MarketSavedSearchAlertsAndComparisons, CustomerReadsWhatTheyPaid, CustomerWritesAndReviews | INTERNAL_GAP_REMAINS | TestMarketTransactionsWithAnOwner: not run; TestMarketSavedSearchAlertsAndComparisons: not run; TestCustomerReadsWhatTheyPaid: not run; TestCustomerWritesAndReviews: not run |
| 01.04 | Personal, shared-household, family, corporate and travel booking contexts without duplicate identities. | MarketGroupsShareOnlyWhatTheyShould, CustomerStayRealProcess, CompanyDealPassesToAColleague | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run; TestCustomerStayRealProcess: not run; TestCompanyDealPassesToAColleague: not run |
| 01.05 | Invite co-applicants, co-tenants, roommates, guarantors, joint buyers, company representatives and booking companions. | MarketGroupsShareOnlyWhatTheyShould, MarketAcquisitionsNameOnlyKnownPeople, CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run; TestMarketAcquisitionsNameOnlyKnownPeople: not run; TestCustomerBuyersRealProcess: not run |
| 01.06 | Personal calendar for viewings, payment dates, lease dates, appointments, check-ins, maintenance visits and deadlines. | MarketTransactionsWithAnOwner, MarketUtilitiesKeepMetersAndBills | INTERNAL_GAP_REMAINS | TestMarketTransactionsWithAnOwner: not run; TestMarketUtilitiesKeepMetersAndBills: not run |

## M02 Registration, Security and Identity Verification

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 02.01 | This section explains how users create and secure their account, complete the verification appropriate to their role and keep important identity or business information current. | MarketTrustPassportProvesOnlyWhatWasChecked, CustomerAccountLinks, AccountRecoveryRevealsNothing | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestCustomerAccountLinks: not run |
| 02.02 | Authorised NIN, passport, driver’s-licence or other supported identity checks. | MarketTrustPassportProvesOnlyWhatWasChecked, HappyPathSynchronousProvider, ManualReviewAuthorizationAndDecision | INTERNAL_GAP_REMAINS | a registry provider for NIN, passport and licence checks is not chosen; checks are decided by a reviewer and say so; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 02.03 | Automatic retention and deletion schedules for applications, identity documents, financial records, disputes and closed accounts. | MarketAccountClosesOnlyWithoutObligations, UnusedRecoveryEvidenceIsRemoved, DeletionAndRetention | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |
| 02.04 | Automatic warning when users attempt to request payment outside the platform or send unapproved bank details. | CustomerWritesAndReviews, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestCustomerProtectionRealProcess: not run |
| 02.05 | Bank-account-name matching before any payout or refund account is approved. | DestinationCoolingCanonicalBankAndAvailabilityTruth, PayoutAccountsWithPaymentContract | IMPLEMENTED_AND_VERIFIED | — |
| 02.06 | Biometric sign-in on supported mobile devices. | StepUpConfirmsAnOlderSession | INTERNAL_GAP_REMAINS | the device unlocks the app; the server keeps passwordless codes and a fresh code for sensitive steps; TestStepUpConfirmsAnOlderSession: not run |
| 02.07 | Business registration, TIN, director, authorised-representative and beneficial-owner checks where the user acts for an organisation. | CustomerCompanyLeaseRealProcess, MarketTrustPassportProvesOnlyWhatWasChecked, CompanyVerificationEvidenceDelegation, CompanyEvidenceScopeAndReplay | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 02.08 | Correction and appeal process for inaccurate identity or verification outcomes. | MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 02.09 | Government-issued identity document capture and verification. | MarketTrustPassportProvesOnlyWhatWasChecked, HappyPathSynchronousProvider, EvidenceValidationCrossServiceCall | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 02.10 | Identity re-verification after material personal, business, banking or device-risk changes. | ExpiryAndReverify, AccountRecovery, AccountRecoveryIsGuarded, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run |
| 02.11 | Notification history showing delivery, opening, acknowledgement and failed-delivery status. | MarketSavedSearchAlertsAndComparisons, QueueAndDispatchLifecycle, EmailReceipts, MarketTransactionsWithAnOwner | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run; TestMarketTransactionsWithAnOwner: not run |
| 02.12 | One verified personal identity capable of holding more than one approved platform role while keeping each role’s permissions, documents, transactions and public profile separate. | AccountLinksAcrossServices, FiveApplicationsGiveFiveIdentifiersAndNoLink, LinkingNeedsBothSidesAndTellsBoth | INTERNAL_GAP_REMAINS | E01 to E05 give each application its own account; one person connects them by an Ownesto ID and permissions stay apart; TestAccountLinksAcrossServices: not run; TestFiveApplicationsGiveFiveIdentifiersAndNoLink: not run; TestLinkingNeedsBothSidesAndTellsBoth: not run |

## M02 Registration, Security and Identity Verification continued

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 02.13 | Phone ownership, email risk and duplicate-identity checks. | CollidingIdentifiersAreDrawnAgainAndNeverReused, AccountRecovery, AccountRecoveryRevealsNothing, IPRateLimitAndSuspendedAccounts | INTERNAL_GAP_REMAINS | TestCollidingIdentifiersAreDrawnAgainAndNeverReused: not run |
| 02.14 | Phone-number and email verification, password reset, account recovery and recovery-code management. | AccountRecovery, AccountRecoveryAcrossServices, AccountRecoveryIsRefused | EQUIVALENT_IMPLEMENTATION_VERIFIED | there is no password (E01); recovery proves the person and replaces the lost address |
| 02.15 | Protection from decisions made solely by automated screening where the decision has a significant effect. | MarketTrustPassportProvesOnlyWhatWasChecked, DecisionsSayWhatTheyRestOn | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 02.16 | Users can request human review and appeal. | MarketTrustPassportProvesOnlyWhatWasChecked, AccountRecoveryIsDecidedByAPerson | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 02.17 | Registration using email and password, mobile number with one-time password, and supported Google, Apple, Facebook or LinkedIn sign-in options. | CustomerAccountLinks, CustomerRentalRealProcess, AccountRecoveryRevealsNothing | INTERNAL_GAP_REMAINS | E01 replaces passwords and outside sign-in by codes to the proven email address or phone; TestCustomerAccountLinks: not run; TestCustomerRentalRealProcess: not run |
| 02.18 | Selfie liveness and face-to-document matching. | HappyPathSynchronousProvider, ProviderTimeoutUnknownThenReadBack, ManualReviewAuthorizationAndDecision | EXTERNAL_CAPABILITY_UNAVAILABLE | a provider for liveness and face matching is not chosen |
| 02.19 | Structured dispute categories for listings, identity, ownership, hidden fees, viewings, applications, payments, deposits, contracts, property condition, maintenance, bookings, managers, professionals, privacy and harassment. | MarketReportsPassOnFraudAndKeepSafety, MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestMarketReportsPassOnFraudAndKeepSafety: not run; TestMarketAccountClosesOnlyWithoutObligations: not run |
| 02.20 | Trusted-device list, active-session list, remote logout and suspicious-login alerts. | AccountRecovery, CustomerAccountLinks, AccountRecoveryIsGuarded | INTERNAL_GAP_REMAINS | TestCustomerAccountLinks: not run |
| 02.21 | Two-factor authentication through authenticator application, SMS or email, with stronger verification for payments, bank changes, document access and property transfers. | StepUpConfirmsAnOlderSession, CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | a fresh code to the proven address confirms sensitive steps of a customer; owners and companies also have an authenticator; TestStepUpConfirmsAnOlderSession: not run; TestCustomerRentalRealProcess: not run |
| 02.22 | Verification badges with clear meaning, date, evidence level, expiry and limitations. | MarketDiscoveryFindsOwnersAndCompanies, MarketTrustPassportProvesOnlyWhatWasChecked, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestCustomerProtectionRealProcess: not run |
| 02.23 | Account-status centre showing pending checks, verified items, expired documents, restrictions, appeals and required actions. | MarketTrustPassportProvesOnlyWhatWasChecked, MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestMarketAccountClosesOnlyWithoutObligations: not run |
| 02.24 | Emergency contact and trusted-contact settings where relevant. | SomebodyKnowsAboutAVisit, SettingsAndHelp | INTERNAL_GAP_REMAINS | TestSomebodyKnowsAboutAVisit: not run; TestSettingsAndHelp: not run |
| 02.25 | User-controlled account deactivation, account closure, personal-data requests, records export and legally required record-retention notices. | MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |

## M03 Customer Profile and Portable Trust Passport

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 03.01 | This section covers the user profile, verified credentials, preferences, reputation information and reusable records that support trusted interactions. | MarketTrustPassportProvesOnlyWhatWasChecked, CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestCustomerRentalRealProcess: not run |
| 03.02 | Basic profile, occupation, employment type, income range, rental preferences, property preferences and preferred locations. | MarketTrustPassportProvesOnlyWhatWasChecked, SettingsAndHelp | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestSettingsAndHelp: not run |
| 03.03 | Verified employment, income evidence, guarantor, co-applicant, rental references and previous tenancy records where voluntarily supplied. | MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 03.04 | Reusable verified application profile so documents do not need to be uploaded repeatedly. | MarketTrustPassportProvesOnlyWhatWasChecked, MarketRentalApplicationIsDraftedAndSubmittedOnce | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run |
| 03.05 | On-time payment record, completed lease record, verified stay record and approved references. | MarketTrustPassportProvesOnlyWhatWasChecked, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestCustomerReadsWhatTheyPaid: not run |
| 03.06 | User chooses which trust-passport items are shared, with whom and for how long. | MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 03.07 | Correction, reference challenge and appeal. | MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 03.08 | No secret tenant or guest blacklist. | MarketTrustPassportProvesOnlyWhatWasChecked, MarketReportsPassOnFraudAndKeepSafety | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run |
| 03.09 | Saved payment methods, refund account, emergency contact and trusted viewing contact. | CustomerReadsWhatTheyPaid, SettingsAndHelp, SomebodyKnowsAboutAVisit | INTERNAL_GAP_REMAINS | cards are kept by the payment provider only and refunds return to the instrument that paid, so no card or refund account is stored; TestCustomerReadsWhatTheyPaid: not run; TestSettingsAndHelp: not run; TestSomebodyKnowsAboutAVisit: not run |
| 03.10 | Export verified rental and payment history for future applications or approved credit-assessment use. | MarketTrustPassportProvesOnlyWhatWasChecked, MarketAccountClosesOnlyWithoutObligations, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestMarketAccountClosesOnlyWithoutObligations: not run; TestCustomerReadsWhatTheyPaid: not run |
| 03.11 | User permission before any trust or payment history is shared with a financing or insurance partner. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestCustomerAsksForFinance: not run |

## M04 Unified Marketplace Navigation

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 04.01 | This section explains how customers move between Rent, Buy, Land, Commercial, New Developments, Short-Let, Hotels and Resorts without creating separate accounts or losing their saved activity. | MarketDiscoveryFindsOwnersAndCompanies, HotelRoomsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestHotelRoomsAreFoundByTheirNights: not run |
| 04.02 | Top-level journeys for Rent, Buy, Short-Let, Hotels and Resorts, Commercial, Land and New Developments. | MarketDiscoveryFindsOwnersAndCompanies, HotelRoomsAreFoundByTheirNights, PrivateHostsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestHotelRoomsAreFoundByTheirNights: not run; TestPrivateHostsAreFoundByTheirNights: not run |
| 04.03 | Search by country, state, city, neighbourhood, street, estate, development, hotel, resort, landmark, map area or current location. | MarketDiscoveryFindsOwnersAndCompanies, HotelRoomsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestHotelRoomsAreFoundByTheirNights: not run |
| 04.04 | Residential categories: apartment, flat, duplex, detached house, semi-detached house, room, self-contained unit, hostel, student housing, co-living and serviced residence. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 04.05 | Commercial categories: office, shop, warehouse, factory, clinic, school, restaurant, petrol station, event centre, shopping facility, hotel building and mixed-use space. | MarketDiscoveryFindsOwnersAndCompanies, CustomerCompanyLeaseRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerCompanyLeaseRealProcess: not run |
| 04.06 | Land categories: residential, commercial, industrial, agricultural, mixed-use, development and temporary-use land. | MarketDiscoveryFindsOwnersAndCompanies, CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerConstructionRealProcess: not run |
| 04.07 | Hospitality categories: short-let apartment, serviced apartment, vacation home, villa, hotel, resort, guest house, lodge and chalet. | HotelRoomsAreFoundByTheirNights, PrivateHostsAreFoundByTheirNights, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | TestHotelRoomsAreFoundByTheirNights: not run; TestPrivateHostsAreFoundByTheirNights: not run; TestCustomerStayRealProcess: not run |
| 04.08 | Development discovery by project, phase, block, unit type, completion stage and payment plan. | MarketDiscoveryFindsOwnersAndCompanies, CustomerConstructionRealProcess, MarketplaceOffPlanRace | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerConstructionRealProcess: not run; TestMarketplaceOffPlanRace: not run |

## M05 Search, Filters, Sorting and Recommendations

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 05.01 | This section covers keyword and map search, category-specific filters, total-cost ranges, sorting, saved searches, alerts and recommendations based on the customer’s stated needs. | MarketDiscoveryFindsOwnersAndCompanies, MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestMarketSavedSearchAlertsAndComparisons: not run |
| 05.02 | Price range, all-in cost, transaction type, property type, bedrooms, bathrooms, size, furnishing, parking, security, power, water, internet, pets and amenities. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 05.03 | Rent frequency, lease duration, move-in date, service charge, deposit, flexible payment and total move-in cost. | MarketDiscoveryFindsOwnersAndCompanies, MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestMarketSavedSearchAlertsAndComparisons: not run |
| 05.04 | Commercial filters for area, price per square metre, permitted use, zoning, power, loading access, ceiling height, parking, signage, lift and fit-out. | MarketDiscoveryFindsOwnersAndCompanies, CustomerCompanyLeaseRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerCompanyLeaseRealProcess: not run |
| 05.05 | Land filters for area, measurement unit, title type, survey, road access, utilities, permitted use, lease duration, topography, fencing and boundary confirmation. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 05.06 | Hospitality filters for dates, guest count, room count, meal plan, cancellation, refundable rate, accessibility, airport pickup, pool, spa, beach and conference facilities. | HotelRoomsAreFoundByTheirNights, PrivateHostsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestHotelRoomsAreFoundByTheirNights: not run; TestPrivateHostsAreFoundByTheirNights: not run |
| 05.07 | Sort by relevance, newest confirmed, total cost, price, price per square metre, distance, verification, rating and availability confidence. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 05.08 | Saved searches, instant alerts, price-drop alerts, availability alerts, newly verified listing alerts and personalised recommendations. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run |
| 05.09 | Voice search, recent searches and recently viewed properties. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | speech becomes text on the device; the server searches words, keeps recent searches and forgets them on request; TestMarketSavedSearchAlertsAndComparisons: not run |
| 05.10 | AI-assisted property matching based on stated preferences, affordability, verified availability and previous searches, with controls to reset or disable personalisation. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | fixed rules that are named explain each suggestion; AI stays off as M05 and E03 ask; TestMarketSavedSearchAlertsAndComparisons: not run |

## M06 Listing Details and Property Trust Information

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 06.01 | This section explains how property information, media, availability and listing status remain accurate, current, attributable and easy to evaluate. | MarketDiscoveryFindsOwnersAndCompanies, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerProtectionRealProcess: not run |
| 06.02 | Persistent property identifier, listing identifier, property and transaction type, address level shown, map, coordinates and directions. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 06.03 | Owner, operator and manager source label, verification badges, last-confirmed date, inspection status and verification limitations. | MarketDiscoveryFindsOwnersAndCompanies, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerProtectionRealProcess: not run |
| 06.04 | Description, room or unit details, size, floor plan, photographs, video, virtual tour, exterior, street and neighbourhood media. | MarketDiscoveryFindsOwnersAndCompanies, ListingMediaMarketplaceAccess, SmallCopies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestSmallCopies: not run |
| 06.05 | Amenities, utilities, accessibility, rules, restrictions, permitted use, environmental information and physical condition. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 06.06 | Complete cost summary, refundable amounts, recurring charges, price history, fee history, payment schedule and cancellation or refund rules. | MarketDiscoveryFindsOwnersAndCompanies, MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestMarketSavedSearchAlertsAndComparisons: not run |
| 06.07 | Availability, viewing slots, application status, reservation status, occupancy, unit inventory and similar properties. | MarketDiscoveryFindsOwnersAndCompanies, MarketTransactionsWithAnOwner, HotelRoomsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestMarketTransactionsWithAnOwner: not run; TestHotelRoomsAreFoundByTheirNights: not run |
| 06.08 | Ownership and authority summary without exposing confidential documents. | MarketDiscoveryFindsOwnersAndCompanies, PS25PassportAndPublicationTrustGate, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerProtectionRealProcess: not run |
| 06.09 | Report stale, duplicate, misleading, unavailable, unsafe or unauthorised listing. | MarketReportsPassOnFraudAndKeepSafety, CustomerProtectionRealProcess, OwnerListingProjectionAndCustomerReports | INTERNAL_GAP_REMAINS | TestMarketReportsPassOnFraudAndKeepSafety: not run; TestCustomerProtectionRealProcess: not run |

## M07 Property Comparison and Decision Support

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 07.01 | This section enables customers to compare shortlisted properties side by side using total cost, verification, size, amenities, location, terms, risks and other category-specific decision factors. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run |
| 07.02 | Compare several properties side by side. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run |
| 07.03 | Compare rent or price, all-in cost, price per square metre, service charge, deposits, utilities, verification level and contract terms. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run |
| 07.04 | Compare commute, transport, schools, hospitals, markets, internet, power, water, flood information and neighbourhood reviews. | MarketSavedSearchAlertsAndComparisons, MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run; TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 07.05 | Compare commercial permitted use, power, parking, fit-out, loading, lease escalation and service charge. | MarketSavedSearchAlertsAndComparisons, CustomerCompanyLeaseRealProcess | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run; TestCustomerCompanyLeaseRealProcess: not run |
| 07.06 | Compare land title, survey, access, boundary, utilities, use and lease obligations. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run |
| 07.07 | Compare hospitality total price, room size, amenities, cancellation, meal plan, check-in and rating. | MarketSavedSearchAlertsAndComparisons, HotelRoomsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run; TestHotelRoomsAreFoundByTheirNights: not run |
| 07.08 | Share comparison with family, co-applicant, business team or adviser and record collaborative notes. | MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run |

## M08 Neighbourhood and Location Intelligence

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 08.01 | This section presents location context such as commute, transport, utilities, connectivity, services, accessibility, environmental considerations and verified neighbourhood information. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 08.02 | Distance and estimated travel time to selected destinations. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | straight-line distances and a named estimate; no route provider is chosen, and unknown stays unknown; TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 08.03 | Nearby transport, roads, schools, healthcare, markets, shopping, recreation, worship and emergency services. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 08.04 | Power, water, internet and mobile-network availability with source and freshness. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 08.05 | Flood, drainage, noise, traffic and construction information where reliable data exists. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 08.06 | Resident and verified-tenant reviews, area service charges, rent trends, sale trends and market activity. | MarketAreaFactsAreSourcedOrUnknown, CustomerWritesAndReviews | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run; TestCustomerWritesAndReviews: not run |
| 08.07 | Clear source, date and limitations. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 08.08 | No unverified discriminatory neighbourhood scoring. | MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestMarketAreaFactsAreSourcedOrUnknown: not run |

## M09 Viewing, Inspection and Physical Safety

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 09.01 | This section covers appointment scheduling, identity, safety, access, attendance, evidence and follow-up for physical or remote property activity. | CustomerRentalRealProcess, InquiriesAndViewings, MarketTransactionsWithAnOwner | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketTransactionsWithAnOwner: not run |
| 09.02 | Book physical viewing, virtual viewing, live video tour, open house or professional inspection. | CustomerRentalRealProcess, MarketTransactionsWithAnOwner, InquiriesAndViewings, PS15CalendarConcurrencyAndVisit | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketTransactionsWithAnOwner: not run |
| 09.03 | Available slots, alternative-time request, reschedule, cancellation and reminders. | MarketTransactionsWithAnOwner, BusinessDelegatedListingsAndViewings | INTERNAL_GAP_REMAINS | TestMarketTransactionsWithAnOwner: not run |
| 09.04 | Verified identity of owner, manager, business staff or viewing representative. | CustomerRentalRealProcess, PMJ07DelegatedListingViewingApplicationRealProcess, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerProtectionRealProcess: not run |
| 09.05 | One-time viewing code, check-in and check-out, directions and access instructions. | CustomerRentalRealProcess, MarketTransactionsWithAnOwner, CustomerOpensACode | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketTransactionsWithAnOwner: not run; TestCustomerOpensACode: not run |
| 09.06 | Share viewing with trusted contact, emergency assistance and incident report. | SomebodyKnowsAboutAVisit, MarketReportsPassOnFraudAndKeepSafety | INTERNAL_GAP_REMAINS | TestSomebodyKnowsAboutAVisit: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run |
| 09.07 | Occupied-property consent, privacy and restricted access. | OccupiedPropertyViewingNeedsOccupantConsent | IMPLEMENTED_AND_VERIFIED | — |
| 09.08 | Viewing feedback, mismatch report, fee report, safety report and no-show record. | MarketTransactionsWithAnOwner, CustomerWritesAndReviews, MarketReportsPassOnFraudAndKeepSafety | INTERNAL_GAP_REMAINS | TestMarketTransactionsWithAnOwner: not run; TestCustomerWritesAndReviews: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run |
| 09.09 | Remote or diaspora customer can appoint an inspector or trusted representative and receive a structured report. | CustomerConstructionRealProcess, PS28RemoteAcquisitionToManagement, MarketProjectsBindTheCustomer | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestMarketProjectsBindTheCustomer: not run |

## M10 Residential Rental Application and Screening

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 10.01 | This section covers the application, information-sharing, screening, review, decision, offer and appeal stages used to select a tenant or customer fairly. | CustomerRentalRealProcess, MarketRentalApplicationIsDraftedAndSubmittedOnce | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run |
| 10.02 | Start, save, edit, submit, withdraw and track a rental application. | MarketRentalApplicationIsDraftedAndSubmittedOnce, CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run; TestCustomerRentalRealProcess: not run |
| 10.03 | Add co-applicants, occupants, roommates, guarantors, proposed move-in date and lease term. | MarketRentalApplicationIsDraftedAndSubmittedOnce, MarketGroupsShareOnlyWhatTheyShould | INTERNAL_GAP_REMAINS | TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run; TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 10.04 | Securely share identity, employment, income, guarantor, reference and previous-tenancy information. | MarketRentalApplicationIsDraftedAndSubmittedOnce, MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 10.05 | Alternative evidence for self-employed, informal-sector, student, pensioner and newly employed applicants. | MarketRentalApplicationIsDraftedAndSubmittedOnce | INTERNAL_GAP_REMAINS | TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run |
| 10.06 | Owner information request, applicant response, deadline and full application timeline. | CustomerRentalRealProcess, ApplicationsScreeningDecisionsAndOffers, MarketTransactionsWithAnOwner | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketTransactionsWithAnOwner: not run |
| 10.07 | Lawful screening criteria, explanation of automated flags, human review, correction and appeal. | ApplicationsScreeningDecisionsAndOffers, MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 10.08 | Approved, conditionally approved, declined, withdrawn, expired and waitlisted states. | ApplicationsScreeningDecisionsAndOffers, ApplicationAndOfferDeadlines | IMPLEMENTED_AND_VERIFIED | — |
| 10.09 | Review rental offer, full move-in cost, conditions, acceptance, decline and expiry. | CustomerRentalRealProcess, MarketTransactionsWithAnOwner, ConcurrentOfferAcceptanceAllowsExactlyOne | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketTransactionsWithAnOwner: not run |

## M11 Residential Agreement and Occupancy

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 11.01 | This section covers offer acceptance, tenancy terms, signatures, payments, move-in evidence, active occupancy, rent obligations, renewal, notices and move-out for long-term residential rentals. | CustomerRentalRealProcess, ResidentialLeaseLifecycle | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 11.02 | Review agreement, attachments, payment schedule, rules, inventory, condition report, deposit and notice requirements. | CustomerRentalRealProcess, ResidentialLeaseLifecycle | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 11.03 | Request correction, negotiate permitted terms, sign electronically and receive signature certificate. | CustomerRentalRealProcess, ElectronicSignatureReconciliation, MarketTransactionsWithAnOwner | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketTransactionsWithAnOwner: not run |
| 11.04 | Move-in date, key or access handover, meter readings, room-by-room evidence and disagreement record. | CustomerRentalRealProcess, ResidentialLeaseLifecycle, CustomerOpensACode, ConcurrentMoveInAllowsOneOccupancy | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerOpensACode: not run |
| 11.05 | Rent calendar, reminders, receipts, arrears, approved late fees, auto-pay and statements. | CustomerRentalRealProcess, CustomerReadsWhatTheyPaid, RentArrearsLateFeesAndWaivers, AutomaticLateFeesNeedApprovedPolicy | INTERNAL_GAP_REMAINS | automatic debit needs a mandate that the payment provider does not offer to us yet; reminders, one-tap payment pages, arrears, late fees and statements work; TestCustomerRentalRealProcess: not run; TestCustomerReadsWhatTheyPaid: not run |
| 11.06 | Renewal request, owner proposal, counterproposal, rent-change explanation, addendum and deadline. | ResidentialLeaseLifecycle, MarketplaceCustomerRentsFromACompany | INTERNAL_GAP_REMAINS | TestMarketplaceCustomerRentsFromACompany: not run |
| 11.07 | Early termination request, notice delivery, penalty calculation, move-out scheduling and final inspection. | CustomerRentalRealProcess, NoticeEffectiveDate | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 11.08 | Deposit deduction evidence, tenant response, disputed balance hold, partial refund and final refund. | CustomerRentalRealProcess, ContestedAmountOnlyAndConcurrentClaimCaps, DepositTypesSegregationClaimsAndPartialAward, DepositSilenceNeedsApprovedPolicy | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |

## M12 Shared Housing and Co-Tenancy

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 12.01 | This section covers joint occupancy, co-tenants, roommates, shared payments, household communication, privacy and changes to the household. | MarketGroupsShareOnlyWhatTheyShould | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 12.02 | Joint agreement, individual occupant record, roommate invitation and occupant change. | MarketGroupsShareOnlyWhatTheyShould, ResidentialLeaseLifecycle | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 12.03 | Rent, deposit, utility and shared-expense splitting with individual receipts. | MarketGroupsShareOnlyWhatTheyShould | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 12.04 | Household group chat, shared notices, shared maintenance and household documents. | MarketGroupsShareOnlyWhatTheyShould | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 12.05 | Replacement roommate request, owner approval, addendum and responsibility transfer. | MarketGroupsShareOnlyWhatTheyShould, CustomerWritesAndReviews | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run; TestCustomerWritesAndReviews: not run |
| 12.06 | Privacy so occupants cannot view one another’s sensitive identity or financial documents. | MarketGroupsShareOnlyWhatTheyShould, MarketRentalApplicationIsDraftedAndSubmittedOnce | INTERNAL_GAP_REMAINS | TestMarketGroupsShareOnlyWhatTheyShould: not run; TestMarketRentalApplicationIsDraftedAndSubmittedOnce: not run |

## M13 Utilities, Meter and Service-Charge Features

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 13.01 | This section covers utility accounts, meter readings, payment responsibility, shared-service allocation, service-charge budgeting, reconciliation and customer communication. | MarketUtilitiesKeepMetersAndBills, UtilitiesAndServiceCharges | INTERNAL_GAP_REMAINS | TestMarketUtilitiesKeepMetersAndBills: not run |
| 13.02 | Electricity, water, gas, generator, internet, waste and other property utility accounts where supported. | MarketUtilitiesKeepMetersAndBills | INTERNAL_GAP_REMAINS | TestMarketUtilitiesKeepMetersAndBills: not run |
| 13.03 | Move-in, periodic and move-out meter readings with photographs. | MarketUtilitiesKeepMetersAndBills, CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestMarketUtilitiesKeepMetersAndBills: not run; TestCustomerRentalRealProcess: not run |
| 13.04 | Utility bill, receipt, arrears, shared-meter allocation, estimated-bill challenge and interruption notice. | MarketUtilitiesKeepMetersAndBills, UtilitiesAndServiceCharges | INTERNAL_GAP_REMAINS | TestMarketUtilitiesKeepMetersAndBills: not run |
| 13.05 | Service-charge budget, categories, amount billed, amount paid, actual spending, invoice evidence, balance and adjustment. | UtilitiesAndServiceCharges, AnnexDCommercialLOITermsLeaseServiceChargeLifecycle, ServiceChargeClosure | INTERNAL_GAP_REMAINS | TestServiceChargeClosure: not run |
| 13.06 | Utility payment and moving-service booking where available. | MarketUtilitiesKeepMetersAndBills, ServiceAppointments | INTERNAL_GAP_REMAINS | paying a utility supplier needs a biller connection that is not chosen; bills and receipts are recorded and movers are booked as a service; TestMarketUtilitiesKeepMetersAndBills: not run |

## M14 Commercial Property Journey

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 14.01 | This section covers the property, business-use, lease, pricing, facility and corporate-customer requirements specific to commercial real estate. | CustomerCompanyLeaseRealProcess, AnnexDCommercialLOITermsLeaseServiceChargeLifecycle | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run |
| 14.02 | Personal or corporate commercial-customer profile. | CustomerCompanyLeaseRealProcess, MarketGroupsShareOnlyWhatTheyShould | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestMarketGroupsShareOnlyWhatTheyShould: not run |
| 14.03 | Business verification, TIN, beneficial owner, authorised signatory, board approval, references, financial information and use declaration. | CustomerCompanyLeaseRealProcess, MarketTrustPassportProvesOnlyWhatWasChecked, CompanyVerificationEvidenceDelegation, CompanyEvidenceScopeAndReplay | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 14.04 | Commercial viewing, fit-out inspection, facility review and technical questions. | CustomerCompanyLeaseRealProcess, MarketCompanyRequestsKeepTheOffer | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestMarketCompanyRequestsKeepTheOffer: not run |
| 14.05 | Letter of intent, application, proof of funds, offer, counteroffer and conditional approval. | CustomerCompanyLeaseRealProcess, MarketCompanyRequestsKeepTheOffer | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestMarketCompanyRequestsKeepTheOffer: not run |
| 14.06 | Lease terms including area, price per square metre, escalation, fit-out, rent-free period, break, service charge, parking, signage, subletting and repairs. | CustomerCompanyLeaseRealProcess, AnnexDCommercialLOITermsLeaseServiceChargeLifecycle, CommercialTermsLOIAndLandTerms | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run |
| 14.07 | Corporate approval, signature, payment schedule, access, fit-out approval, insurance and obligation calendar. | CustomerCompanyLeaseRealProcess, CompanyDealPassesToAColleague | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestCompanyDealPassesToAColleague: not run |
| 14.08 | Commercial purchase with valuation, inspection, professional appointments, conditions and closing. | CustomerBuyersRealProcess, AnnexDSaleOfferUnitHoldConditionsPaymentMilestonesClosing | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run |

## M15 Land Rent, Lease and Purchase

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 15.01 | This section covers customer review of parcel, use, boundary, survey and title information; professional due diligence; negotiation; agreement; payment; possession and post-completion records for land. | CustomerConstructionRealProcess, CustomerBuyersRealProcess, PS28RemoteAcquisitionToManagement | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run; TestCustomerBuyersRealProcess: not run |
| 15.02 | Search land for annual rent, multi-year lease, temporary use, agriculture, commerce, industry, residential development or purchase. | MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 15.03 | Parcel size, plot, scheme, survey, coordinates, boundary, beacon, road access, easement, utilities, title and permitted use. | MarketDiscoveryFindsOwnersAndCompanies, PS08ParcelSurveyBoundaryAndEvidence | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 15.04 | Land inspection, surveyor appointment, boundary confirmation and encroachment report. | PS08ParcelSurveyBoundaryAndEvidence, PMJ11LandFitOutProfessionalRealProcess | IMPLEMENTED_AND_VERIFIED | — |
| 15.05 | Lease application, development obligations, restoration, renewal, break, sublease and rent review. | AnnexDLandTitleAllocationDueDiligenceAndClosingMilestones, CommercialTermsLOIAndLandTerms, BusinessCommercialDealAndLandTransactionApprovedLifecycles | IMPLEMENTED_AND_VERIFIED | — |
| 15.06 | Purchase offer, proof of funds, title search, charting, encumbrance, lawyer appointment, conditions, payment milestones and perfection tracking. | CustomerConstructionRealProcess, PS07TitleChainEncumbranceAndExpiry, PS06ConveyancingClosingAndNotice | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 15.07 | Joint-venture expression of interest where the owner enables it. | MarketCompanyRequestsKeepTheOffer, MarketplaceCustomerRentsFromACompany | INTERNAL_GAP_REMAINS | TestMarketCompanyRequestsKeepTheOffer: not run; TestMarketplaceCustomerRentsFromACompany: not run |

## M16 Property Purchase and Closing

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 16.01 | This section covers the offer, due-diligence, professional review, payment, completion and handover stages of a property sale. | CustomerBuyersRealProcess, CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerConstructionRealProcess: not run |
| 16.02 | Buyer, joint buyer, corporate buyer and representative profiles. | CustomerBuyersRealProcess, MarketAcquisitionsNameOnlyKnownPeople | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestMarketAcquisitionsNameOnlyKnownPeople: not run |
| 16.03 | Proof of funds, mortgage pre-approval, source-of-funds information where required and buyer verification. | CustomerBuyersRealProcess, CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerAsksForFinance: not run |
| 16.04 | Inspection, valuation, survey, title search, legal review and building assessment. | CustomerConstructionRealProcess, PS09ValuationTraceabilityAndValidity, PS10InspectionDefectAndDanger, PS07TitleChainEncumbranceAndExpiry | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 16.05 | Offer, conditions, expiry, reservation deposit, seller response and counteroffer. | CustomerBuyersRealProcess, PropertySaleOffersClosingAndDataRoom, MarketTransactionsWithAnOwner | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestMarketTransactionsWithAnOwner: not run |
| 16.06 | Secure data room, document requests, questions, professional reports and access history. | BuyerReadsWhatTheSellerShares, DelegatedDataRoomGrantAndRevokeForSaleDueDiligence | INTERNAL_GAP_REMAINS | TestBuyerReadsWhatTheSellerShares: not run |
| 16.07 | Purchase agreement, electronic signatures, financing and due-diligence conditions. | CustomerBuyersRealProcess, PropertySaleOffersClosingAndDataRoom | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run |
| 16.08 | Closing checklist, final statement, outstanding charges, final inspection, possession, keys and documents. | CustomerBuyersRealProcess, CustomerConstructionRealProcess, SalePlatformMilestonesAndCancellation | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerConstructionRealProcess: not run |
| 16.09 | Milestone payments, disputed conditions, completion and registration or perfection tracking. | CustomerBuyersRealProcess, CustomerConstructionRealProcess, CompanyPurchaseKeepsLegalIdentity, ContestedAndRefusedClaims | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestCompanyPurchaseKeepsLegalIdentity: not run; TestContestedAndRefusedClaims: not run |

## M17 New Development and Off-Plan Journey

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 17.01 | This section covers development inventory, approvals, construction progress, buyer payments, allocation, inspection and handover. | BuyerFollowsTheBuildAndEscalates, BusinessDevelopmentAllocationMilestonesSnagsAndHandover | INTERNAL_GAP_REMAINS | TestBuyerFollowsTheBuildAndEscalates: not run |
| 17.02 | Browse project, phase, block, unit type, unit, plot, construction stage, target completion and availability. | MarketDiscoveryFindsOwnersAndCompanies, MarketplaceOffPlanRace | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestMarketplaceOffPlanRace: not run |
| 17.03 | Developer verification, land or development rights, approvals, project documents, plans and specifications. | BusinessDevelopmentAllocationMilestonesSnagsAndHandover, PublicationNeedsProvenAuthorityRealProcess | IMPLEMENTED_AND_VERIFIED | — |
| 17.04 | Unit comparison, reservation hold, deposit, allocation and payment plan. | MarketplaceOffPlanRace, JointPurchaseOfAUnit | INTERNAL_GAP_REMAINS | TestMarketplaceOffPlanRace: not run; TestJointPurchaseOfAUnit: not run |
| 17.05 | Construction milestones, independent progress certification, notifications, delays and variations. | BuyerFollowsTheBuildAndEscalates, AnnexDOffPlanProgressCertificationVariationAndConservation, A09OffPlanIndependentConstructionCertification | INTERNAL_GAP_REMAINS | TestBuyerFollowsTheBuildAndEscalates: not run |
| 17.06 | Buyer visit, snagging, defect list, correction, final inspection, handover, keys and warranties. | BuyerFollowsTheBuildAndEscalates, BusinessDevelopmentAllocationMilestonesSnagsAndHandover | INTERNAL_GAP_REMAINS | TestBuyerFollowsTheBuildAndEscalates: not run |
| 17.07 | Refund and remedy rules for qualifying delay, cancellation, variation or unmet condition. | BuyerAsksARemedyForDelay, BuyerFollowsTheBuildAndEscalates | INTERNAL_GAP_REMAINS | TestBuyerAsksARemedyForDelay: not run; TestBuyerFollowsTheBuildAndEscalates: not run |

## M18 Short-Let Booking and Stay

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 18.01 | This section covers date-based search, unit availability, nightly and extended-stay pricing, guest verification, booking, check-in, access, cleaning, stay support, checkout, deposits and damage handling for short-lets. | CustomerStayRealProcess, PrivateHostsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestPrivateHostsAreFoundByTheirNights: not run |
| 18.02 | Search by destination, dates, adults, children, infants, pets and number of units. | PrivateHostsAreFoundByTheirNights, HotelRoomsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestPrivateHostsAreFoundByTheirNights: not run; TestHotelRoomsAreFoundByTheirNights: not run |
| 18.03 | Nightly, weekly, monthly, weekend, seasonal and event prices, discounts, cleaning, deposit and total stay price. | CustomerStayRealProcess, ShortLetSeasonWeekendLongStay, PersonalStayQuoteAndBooking, ShortletExpectedPriceBeforeReservation | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run |
| 18.04 | Availability, minimum or maximum stay, instant or approval booking, booking hold and waitlist. | CustomerStayRealProcess, PrivateHostsAreFoundByTheirNights, ShortletBookingRaceApprovalStayAndDamageClaim | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestPrivateHostsAreFoundByTheirNights: not run |
| 18.05 | Guest identity, guest list, arrival, rules, access, early check-in and late check-out. | CustomerStayRealProcess, ShortletPropertyClockAndAccessWindow | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run |
| 18.06 | Confirmation, modification, extension, cancellation, refund, no-show and reschedule. | CustomerStayRealProcess, ShortletStayExtensionPlatformPayment, ShortletRefundsAndOverrides, ShortletExtensionRacesNewBooking | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run |
| 18.07 | In-stay communication, cleaning, maintenance, add-ons and emergency support. | CustomerStayRealProcess, GuestAsksTheHotelThroughTheirStay, MarketReportsPassOnFraudAndKeepSafety | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestGuestAsksTheHotelThroughTheirStay: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run |
| 18.08 | Pre-stay and post-stay condition, damage claim, response, deduction, dispute and refund. | CustomerStayRealProcess, ShortletBookingRaceApprovalStayAndDamageClaim, DamageClaimSilenceGoesToReview | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run |
| 18.09 | Verified stay and property review. | CustomerStayRealProcess, CustomerWritesAndReviews | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestCustomerWritesAndReviews: not run |

## M19 Hotel and Resort Booking and Guest Services

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 19.01 | This section covers destination and date search, room and facility selection, rate plans, reservations, guest details, check-in, hotel services, booking changes, checkout and settlement for hotels and resorts. | HotelRoomsAreFoundByTheirNights, GuestAsksTheHotelThroughTheirStay, BusinessMarketplaceCheckoutQuoteHoldCollectionAndAutoConfirm | INTERNAL_GAP_REMAINS | TestHotelRoomsAreFoundByTheirNights: not run; TestGuestAsksTheHotelThroughTheirStay: not run |
| 19.02 | Search by dates, guests, rooms, destination, room type, meal plan, amenities, accessibility and cancellation. | HotelRoomsAreFoundByTheirNights | INTERNAL_GAP_REMAINS | TestHotelRoomsAreFoundByTheirNights: not run |
| 19.03 | Multi-room, group, connecting-room, corporate, conference, event and recreational booking. | HotelRoomsAreFoundByTheirNights, BusinessJourneyGroupReservationFragmentationToCheckout, BusinessPMSConferenceUsesActualFacilityReservationCapacity | INTERNAL_GAP_REMAINS | TestHotelRoomsAreFoundByTheirNights: not run |
| 19.04 | Refundable, non-refundable, corporate, group, promotional and package rates. | HotelRoomsAreFoundByTheirNights, BusinessJourneyCorporateBookingSplitFolioAndReporting | INTERNAL_GAP_REMAINS | TestHotelRoomsAreFoundByTheirNights: not run |
| 19.05 | Guest details, requests, arrival information, reservation modification and room assignment where shown. | GuestAsksTheHotelThroughTheirStay, GuestReadsTheirStayAndAsksTheHotel | INTERNAL_GAP_REMAINS | TestGuestAsksTheHotelThroughTheirStay: not run; TestGuestReadsTheirStayAndAsksTheHotel: not run |
| 19.06 | Digital or front-desk check-in, room change, extension and check-out. | GuestAsksTheHotelThroughTheirStay, BusinessJourneyHotelOperationsExtensionChargesCheckoutNightAudit | INTERNAL_GAP_REMAINS | TestGuestAsksTheHotelThroughTheirStay: not run |
| 19.07 | Guest folio, meals, spa, laundry, transfers, tours, recreation, event services and extra charges. | GuestAsksTheHotelThroughTheirStay, GuestReadsTheirStayAndAsksTheHotel, BusinessJourneyCorporateBookingSplitFolioAndReporting | INTERNAL_GAP_REMAINS | TestGuestAsksTheHotelThroughTheirStay: not run; TestGuestReadsTheirStayAndAsksTheHotel: not run |
| 19.08 | Incident, lost-and-found, maintenance, housekeeping and safety request. | GuestAsksTheHotelThroughTheirStay, MarketReportsPassOnFraudAndKeepSafety, GuestReadsTheirStayAndAsksTheHotel | INTERNAL_GAP_REMAINS | TestGuestAsksTheHotelThroughTheirStay: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run; TestGuestReadsTheirStayAndAsksTheHotel: not run |
| 19.09 | Cancellation, no-show, refund, payment dispute and verified review. | GuestAsksTheHotelThroughTheirStay, CustomerWritesAndReviews, BusinessPMSAutomaticNoShowConservesAcceptedStockFeesAndUnoccupiedAssignments | INTERNAL_GAP_REMAINS | TestGuestAsksTheHotelThroughTheirStay: not run; TestCustomerWritesAndReviews: not run |

## M20 Payments, Deposits, Receipts and Refunds

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 20.01 | This section covers the amounts, obligations, approvals, receipts, reconciliations and protections required for transparent property-related financial activity. | CustomerRentalRealProcess, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerReadsWhatTheyPaid: not run |
| 20.02 | Bank transfer, card, supported mobile payment, virtual account, approved wallet and other local methods. | CustomerRentalRealProcess, CosmicForgePayAdapter, DVACollectionMatchingExactlyOnceAndRevokedVerification, CosmicForgePaySettings | INTERNAL_GAP_REMAINS | which methods are offered is decided by the CosmicForge Pay account; live keys are pending; TestCustomerRentalRealProcess: not run |
| 20.03 | Verified beneficiary, payment reference, status, receipt, invoice, statement and refund account. | CustomerRentalRealProcess, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerReadsWhatTheyPaid: not run |
| 20.04 | Annual, semi-annual, quarterly, monthly and approved custom schedules. | CustomerRentalRealProcess, RentScheduleMonthlyWithEscalation, ChargeContextMismatches | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 20.05 | Separate rent, service charge, deposit, booking, purchase, professional and maintenance payment records. | CustomerRentalRealProcess, CustomerBuyersRealProcess, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerReadsWhatTheyPaid: not run |
| 20.06 | Conditional release, partial payment, split payment, disputed hold, chargeback, refund and failed-payment recovery. | CustomerRentalRealProcess, CustomerStayRealProcess, ChargebackAfterPaidPayoutCreatesRecoverableAndPayable, RefundUnknownPartialCapsAndSingleSubmission | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerStayRealProcess: not run |
| 20.07 | Foreign-currency or diaspora payment where supported, with fee and conversion disclosure. | AnnexDFXFreshnessOrganisationChangeAndClosureContinuity, DisplayCurrencyPolicyFXSnapshotStalenessMismatchAndFiscalReport, ConvertMinorRejectsUnsafeInputs | EXTERNAL_CAPABILITY_UNAVAILABLE | a conversion provider is not chosen; amounts are paid in the currency of the agreement and never converted silently |
| 20.08 | Undeclared off-platform payments do not receive platform transaction protection. | CustomerWritesAndReviews, CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestCustomerRentalRealProcess: not run |

## M21 Maintenance and Property Services

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 21.01 | This section explains how property work is requested, assessed, quoted, assigned, completed, evidenced, paid and reviewed. | CustomerRentalRealProcess, MarketplaceJobTriage | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 21.02 | Create request with category, description, media, urgency, access time and safety concern. | CustomerRentalRealProcess, MarketplaceResidentMaintenanceIntake | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 21.03 | Guided diagnosis, immediate safety instruction, responsibility and emergency escalation. | MarketplaceJobTriage, EmergencySafetyQuestions | IMPLEMENTED_AND_VERIFIED | — |
| 21.04 | Track triage, quotation, approval, provider, appointment, attendance, progress, completion, rework and warranty. | CustomerRentalRealProcess, MaintenancePlatformQuotesManagerLimitsCompletionAndWarranty, PMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess, BusinessWorkOrderQuoteApprovalEvidenceVerificationAndWarrantyRework | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 21.05 | View labour, materials, fees, duration, warranty and total quotation. | MarketplaceServicePricePreview, MarketplaceContractApproval | IMPLEMENTED_AND_VERIFIED | — |
| 21.06 | Communicate with owner, manager or provider without exposing unnecessary information. | CustomerWritesAndReviews, MarketplaceJobClarifications | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run |
| 21.07 | Confirm access, provider identity and completion. | MarketplaceVisitOptionsAndWorkRecord, MarketplaceResidentShareConsent | IMPLEMENTED_AND_VERIFIED | — |
| 21.08 | Reject incomplete work and rate verified work. | ServiceWarrantyEvidenceAndResponse, ReviewEvidenceAndDelegation, TimelyWorkmanshipClaim | IMPLEMENTED_AND_VERIFIED | — |
| 21.09 | View relevant property maintenance and asset history. | AssignedAssetHistoryAndMaintenance, CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |

## M22 Professional Property Services

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 22.01 | This section covers the discovery, appointment, secure collaboration, reports, fees and accountability of verified property professionals. | CustomersReachProfessionals, ProfessionalCustomerJourneyRealProcess | IMPLEMENTED_AND_VERIFIED | — |
| 22.02 | Search verified lawyer, surveyor, valuer, inspector, quantity surveyor and title professional. | PS03VerifiedDirectoryAndDiscovery, ProfessionalDirectoryListsOnlyVerifiedListed | IMPLEMENTED_AND_VERIFIED | — |
| 22.03 | Filter by location, licence, specialisation, fee, availability, rating and completed work. | PS03VerifiedDirectoryAndDiscovery, ProfessionalDirectoryListsOnlyVerifiedListed | IMPLEMENTED_AND_VERIFIED | — |
| 22.04 | Request quote, compare, appoint, sign mandate, pay and track. | PS04QuoteConflictMandateLifecycle, CustomerConstructionRealProcess, PS16FinancialLifecycleAndIsolation | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 22.05 | Secure data room, document request, questions, visit, report progress and signed report. | PS05DataRoomIsolationAndEvidence, PS14SignedReportIntegrityAndLifecycle | IMPLEMENTED_AND_VERIFIED | — |
| 22.06 | Conflict disclosure, licence status, complaint and replacement request. | PS04IndependenceAcrossWorkspaces, PS17ReputationComplaintsAndRestriction, PS14WithdrawalReassessmentAndRepresentative, PS04QuoteConflictMandateLifecycle | IMPLEMENTED_AND_VERIFIED | — |

## M23 Communication and Notifications

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 23.01 | This section explains how relevant parties communicate, receive time-sensitive information, share records and obtain assistance. | CustomerWritesAndReviews, MarketSavedSearchAlertsAndComparisons | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestMarketSavedSearchAlertsAndComparisons: not run |
| 23.02 | Automated notifications for status changes, deadlines, approvals, expiring documents, payments, viewing times, maintenance visits and disputes. | MarketTransactionsWithAnOwner, MarketSavedSearchAlertsAndComparisons, MarketplaceAppointmentAlertsAndPaidRecalls | INTERNAL_GAP_REMAINS | TestMarketTransactionsWithAnOwner: not run; TestMarketSavedSearchAlertsAndComparisons: not run |
| 23.03 | In-app messaging with conversation history connected to the relevant property, application, booking, lease, job, appointment or dispute. | CustomerWritesAndReviews, CustomerAndOwnerTalk | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestCustomerAndOwnerTalk: not run |
| 23.04 | Profile photograph or business logo, legal name, preferred name, contact information, communication language, notification preferences and accessibility preferences. | SettingsAndHelp | INTERNAL_GAP_REMAINS | TestSettingsAndHelp: not run |
| 23.05 | SMS, email, in-app and consent-based WhatsApp notifications with secure links back to the platform. | MarketSavedSearchAlertsAndComparisons, SettingsAndHelp, QueueAndDispatchLifecycle, Resend | INTERNAL_GAP_REMAINS | the WhatsApp channel and the live email and SMS accounts are not activated; TestMarketSavedSearchAlertsAndComparisons: not run; TestSettingsAndHelp: not run |
| 23.06 | Voice and video call options where permitted, with masked contact details before the relevant parties agree to exchange direct information. | CustomerWritesAndReviews, ClientSpeaksPinnedCFMeetMessagingContract | INTERNAL_GAP_REMAINS | CF Meet has no published call contract; a call is agreed in the conversation and contacts stay masked until both sides share them; TestCustomerWritesAndReviews: not run |

## M24 Reviews, Reputation, Loyalty and Referrals

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 24.01 | This section covers verified reviews, ratings, responses, reputation history, loyalty benefits and referral activity linked to genuine platform interactions. | CustomerWritesAndReviews, RewardsArePaidOnceForRealEvents | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestRewardsArePaidOnceForRealEvents: not run |
| 24.02 | Verified-transaction reviews for property, owner, operator, manager, provider, professional, short-let, hotel and resort. | CustomerStayRealProcess, CustomerWritesAndReviews, CustomerReviewsWhatTookPlace, ReviewEvidenceAndDelegation | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestCustomerWritesAndReviews: not run; TestCustomerReviewsWhatTookPlace: not run |
| 24.03 | Separate ratings for accuracy, communication, cleanliness, maintenance, safety, value and service. | CustomerWritesAndReviews, CustomerReviewsWhatTookPlace | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestCustomerReviewsWhatTookPlace: not run |
| 24.04 | Review response, factual challenge, moderation, appeal and removal of abusive or fraudulent reviews. | CustomerWritesAndReviews, CustomerReviewsWhatTookPlace | INTERNAL_GAP_REMAINS | TestCustomerWritesAndReviews: not run; TestCustomerReviewsWhatTookPlace: not run |
| 24.05 | Rewards for verified referrals, on-time payments, renewal or responsible activity where offered. | RewardsArePaidOnceForRealEvents | INTERNAL_GAP_REMAINS | TestRewardsArePaidOnceForRealEvents: not run |
| 24.06 | No reward that hides fees or pressures customers to give a positive review. | RewardsArePaidOnceForRealEvents, CustomerWritesAndReviews | INTERNAL_GAP_REMAINS | TestRewardsArePaidOnceForRealEvents: not run; TestCustomerWritesAndReviews: not run |

## M25 Safety, Fraud Reporting and Disputes

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 25.01 | This section covers customer safety reporting, suspected fraud, hidden fees, harassment, unsafe property conditions, payment diversion, evidence submission, case tracking, remedies and appeal. | CustomerProtectionRealProcess, MarketReportsPassOnFraudAndKeepSafety | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run |
| 25.02 | Emergency viewing and stay support, verified host or manager identity and unsafe-property report. | SomebodyKnowsAboutAVisit, MarketReportsPassOnFraudAndKeepSafety, CustomerStayRealProcess | INTERNAL_GAP_REMAINS | TestSomebodyKnowsAboutAVisit: not run; TestMarketReportsPassOnFraudAndKeepSafety: not run; TestCustomerStayRealProcess: not run |
| 25.03 | Report prohibited camera, harassment, discrimination, unsafe access, false property, hidden fee, impersonation or payment diversion. | MarketReportsPassOnFraudAndKeepSafety, CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestMarketReportsPassOnFraudAndKeepSafety: not run; TestCustomerProtectionRealProcess: not run |

## M26 Privacy, Document Control and Screening Rights

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 26.01 | This section explains how sensitive information and documents are collected, shared, reviewed, retained and corrected while protecting the rights of the people involved. | MarketAccountClosesOnlyWithoutObligations, MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 26.02 | Privacy incident reporting and status tracking. | MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |
| 26.03 | Purpose-based document access so owners, managers, tenants, professionals and platform staff only see information needed for the active transaction or task. | AccessControl, CustomerRentalRealProcess, BuyerReadsWhatTheSellerShares | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestBuyerReadsWhatTheSellerShares: not run |
| 26.04 | Role-specific privacy notice and clear explanation of why each category of personal information is required. | MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |
| 26.05 | Shared-device privacy controls, automatic logout and sensitive-information masking. | AccountRecovery, CustomerAccountLinks, AccountRecoveryIsGuarded | INTERNAL_GAP_REMAINS | sessions end by themselves and from any device, answers to private pages are never cached, and contacts and identity numbers are masked; what a shared screen shows is decided by the app; TestCustomerAccountLinks: not run |
| 26.06 | Time-limited access to sensitive documents, dynamic watermarking, view history, download history and access revocation. | SmallAndMarkedCopies, MarksCoverThePicture, MarketTrustPassportProvesOnlyWhatWasChecked, BuyerReadsWhatTheSellerShares | INTERNAL_GAP_REMAINS | pictures and scanned pages carry the mark in the file; for a PDF the reference is shown over it, and every opening is recorded; TestSmallAndMarkedCopies: not run; TestMarksCoverThePicture: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestBuyerReadsWhatTheSellerShares: not run |
| 26.07 | User-controlled consent, consent withdrawal, data-access request, data-correction request, data-portability request, deletion request and processing objection. | MarketAccountClosesOnlyWithoutObligations, MarketTrustPassportProvesOnlyWhatWasChecked | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run; TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 26.08 | Applicants can see why screening information is requested, correct inaccurate information, request human review of significant automated decisions and appeal an adverse outcome. | MarketTrustPassportProvesOnlyWhatWasChecked, ApplicationsScreeningDecisionsAndOffers | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run |
| 26.09 | Sensitive application and transaction documents remain available only to the people who require them for the active application, booking, purchase, lease or dispute. | MarketTrustPassportProvesOnlyWhatWasChecked, CustomerAccessEndsWithTheTenancy | INTERNAL_GAP_REMAINS | TestMarketTrustPassportProvesOnlyWhatWasChecked: not run; TestCustomerAccessEndsWithTheTenancy: not run |

## M27 Accessibility, Languages and Low-Bandwidth Use

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 27.01 | This section covers inclusive access, low-connectivity support, assisted service, accessibility preferences and orderly account or relationship closure where relevant. | SettingsAndHelp, MarketDiscoveryFindsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestSettingsAndHelp: not run; TestMarketDiscoveryFindsOwnersAndCompanies: not run |
| 27.02 | Low-data mode, compressed media, resumable uploads and text-first listing views. | MarketDiscoveryFindsOwnersAndCompanies, SmallAndMarkedCopies, ResumableDrawing | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestSmallAndMarkedCopies: not run |
| 27.03 | Progressive web access for users who cannot install the mobile application. | MarketDiscoveryFindsOwnersAndCompanies, SettingsAndHelp | INTERNAL_GAP_REMAINS | every operation works over plain HTTPS from a browser; the installable web app belongs to the frontend assignment; TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestSettingsAndHelp: not run |
| 27.04 | Screen-reader support, keyboard navigation, scalable text, captions for videos and text alternatives for images. | SettingsAndHelp, UnitsParcelsAssetsMediaAndImports | INTERNAL_GAP_REMAINS | pictures carry alternative text and needs are kept; reading order and scaling belong to the frontend assignment; TestSettingsAndHelp: not run |
| 27.05 | English is supported from launch, with phased support for Hausa, Yoruba, Igbo and additional Nigerian languages. | SettingsAndHelp | INTERNAL_GAP_REMAINS | the language is stored and every state, reason and error has a stable code that is its translation key; the translated texts belong to the frontend assignment; TestSettingsAndHelp: not run |
| 27.06 | Assisted onboarding supports customers who require help with identity documents, applications, digital signatures, payments or accessibility needs. | SettingsAndHelp | INTERNAL_GAP_REMAINS | TestSettingsAndHelp: not run |
| 27.07 | Consent-based SMS, email and WhatsApp notifications allow users to continue important journeys even when mobile data is limited. | MarketSavedSearchAlertsAndComparisons, SettingsAndHelp, DeliveryStateMachine, ProviderWhatsAppConsentAndRetry | INTERNAL_GAP_REMAINS | TestMarketSavedSearchAlertsAndComparisons: not run; TestSettingsAndHelp: not run |

## M28 Account Closure and Record Continuity

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 28.01 | This section covers account status, restrictions, role changes, closure, record continuity and the responsibilities that continue after active use ends. | MarketAccountClosesOnlyWithoutObligations, PlatformSuspension | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |
| 28.02 | Withdraw active applications, cancel eligible bookings, close saved searches and manage active agreements before closure. | MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |
| 28.03 | Retain access to receipts, agreements and completed transaction records for the required period. | MarketAccountClosesOnlyWithoutObligations, CustomerReadsWhatTheyPaid | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run; TestCustomerReadsWhatTheyPaid: not run |
| 28.04 | Transfer an active corporate relationship to an authorised replacement where approved. | CompanyDealPassesToAColleague | INTERNAL_GAP_REMAINS | TestCompanyDealPassesToAColleague: not run |
| 28.05 | Closure does not erase open obligations, disputes, unpaid amounts or required records. | CustomerRentalRealProcess, MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketAccountClosesOnlyWithoutObligations: not run |
| 28.06 | Reactivation or appeal for voluntarily closed or restricted accounts. | MarketAccountClosesOnlyWithoutObligations, PlatformSuspension | INTERNAL_GAP_REMAINS | TestMarketAccountClosesOnlyWithoutObligations: not run |

## M29 Rent, Deposit, Mortgage and Purchase Financing

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 29.01 | This section covers optional finance products, eligibility, total cost, repayment terms, partner involvement, consent, payment status and customer protection. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestCustomerAsksForFinance: not run |
| 29.02 | View approved partner options for monthly or instalment rent while the owner receives the agreed payment structure. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | no finance partner has an agreement; products appear only for a recorded licence; TestCustomerAsksForFinance: not run |
| 29.03 | Rent advance, rent guarantee, security-deposit support and moving-cost support where offered. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | no finance partner has an agreement; TestCustomerAsksForFinance: not run |
| 29.04 | Mortgage pre-qualification, lender comparison, repayment illustration, required deposit and eligibility checklist. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | no lender has an agreement; the comparison and the illustration work with recorded terms; TestCustomerAsksForFinance: not run |
| 29.05 | Developer and seller payment plans with total cost, interest or fee, due dates and early settlement information. | CustomerAsksForFinance, BusinessDevelopmentAllocationMilestonesSnagsAndHandover | INTERNAL_GAP_REMAINS | TestCustomerAsksForFinance: not run |
| 29.06 | Clear separation between a financing decision and the owner’s tenancy or sale decision. | HolderSeesOnlyTheFinancingStatus, CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestHolderSeesOnlyTheFinancingStatus: not run; TestCustomerAsksForFinance: not run |
| 29.07 | Consent before sharing income, identity or transaction information with a financing partner. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestCustomerAsksForFinance: not run |
| 29.08 | Financing application, offer, acceptance, repayment status, early settlement, missed payment support and dispute. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | no finance partner has an agreement; the lifecycle runs against a labelled double; TestCustomerAsksForFinance: not run |
| 29.09 | No hidden finance fee or misleading monthly-price advertisement. | CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestCustomerAsksForFinance: not run |

## M30 Insurance and Customer Protection Products

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 30.01 | This section covers optional insurance and protection products, policy information, eligibility, coverage, claims, evidence and partner responsibilities. | InsurerDecidesALateClaim | INTERNAL_GAP_REMAINS | TestInsurerDecidesALateClaim: not run |
| 30.02 | Tenant contents insurance, renter liability, rent-payment protection, security-deposit protection and emergency accommodation cover where offered. | InsurerDecidesALateClaim | INTERNAL_GAP_REMAINS | no insurer has an agreement; TestInsurerDecidesALateClaim: not run |
| 30.03 | Buyer title-risk, building, mortgage, transaction and property-condition protection where commercially and legally available. | InsurerDecidesALateClaim | INTERNAL_GAP_REMAINS | no insurer has an agreement; TestInsurerDecidesALateClaim: not run |
| 30.04 | Short-let and hotel travel, cancellation, guest damage and personal-property protection. | InsurerDecidesALateClaim, CustomerIncidentEvidenceAndClaim | INTERNAL_GAP_REMAINS | no insurer has an agreement; TestInsurerDecidesALateClaim: not run |
| 30.05 | Policy comparison, price, coverage, exclusion, beneficiary, start date, expiry and document storage. | InsurerDecidesALateClaim | INTERNAL_GAP_REMAINS | TestInsurerDecidesALateClaim: not run |
| 30.06 | Consent-based purchase through verified insurance partners. | InsurerDecidesALateClaim | INTERNAL_GAP_REMAINS | no insurer has an agreement; without its confirmation a policy is never shown as active; TestInsurerDecidesALateClaim: not run |
| 30.07 | Claim creation, evidence, claim status, decision, payout and complaint. | InsurerDecidesALateClaim, CustomerIncidentEvidenceAndClaim | INTERNAL_GAP_REMAINS | TestInsurerDecidesALateClaim: not run |
| 30.08 | Insurance remains optional unless a lawful agreement clearly requires it. | InsurerDecidesALateClaim | INTERNAL_GAP_REMAINS | TestInsurerDecidesALateClaim: not run |

## M31 Digital Access and Smart Property Features

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 31.01 | This section covers controlled physical and digital access, keys, access codes, property devices, access history, revocation and safety alerts. | CustomerOpensACode, SmartAccessGrantsLifecycle | INTERNAL_GAP_REMAINS | TestCustomerOpensACode: not run |
| 31.02 | One-time access code, digital key, smart-lock invitation and access expiry where the property supports it. | CustomerOpensACode, SmartAccessGrantsLifecycle, SmartAccessUnknownOutcomeRecoveryAndFencing | INTERNAL_GAP_REMAINS | no lock provider is connected; codes and keys that a person hands over are recorded, and a device never reports success by itself; TestCustomerOpensACode: not run |
| 31.03 | Access history visible to authorised parties and connected to viewing, check-in, maintenance, move-in or move-out. | CustomerOpensACode, PMJ18KeyCustodyAccessGrantAndCompromiseRealProcess | INTERNAL_GAP_REMAINS | TestCustomerOpensACode: not run |
| 31.04 | Lost key or compromised code report and immediate revocation. | CustomerOpensACode, PMJ18KeyCustodyAccessGrantAndCompromiseRealProcess | INTERNAL_GAP_REMAINS | TestCustomerOpensACode: not run |
| 31.05 | Smart meter, utility reading and approved property-device information where available. | MarketUtilitiesKeepMetersAndBills | INTERNAL_GAP_REMAINS | no meter provider is connected; readings are entered with a photograph; TestMarketUtilitiesKeepMetersAndBills: not run |
| 31.06 | No remote access control by a manager or owner after the customer’s lawful access period ends. | DelegatedAccessIssueAndRevoke, CustomerOpensACode | INTERNAL_GAP_REMAINS | TestCustomerOpensACode: not run |

## M32 Primary User Journeys

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 32.01 | The following journeys illustrate how the major feature areas work together from the user’s perspective. | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerConstructionRealProcess, CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run |
| 32.02 | Rent a home | CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 32.03 | Search, compare, book a viewing, apply, complete screening, sign, pay, move in, manage rent, request maintenance and renew or move out. | CustomerRentalRealProcess, MarketSavedSearchAlertsAndComparisons, ResidentialLeaseLifecycle | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketSavedSearchAlertsAndComparisons: not run |
| 32.04 | Lease commercial property | CustomerCompanyLeaseRealProcess | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run |
| 32.05 | Assess location and building capability, submit business information, negotiate commercial terms, sign the lease and manage recurring obligations. | CustomerCompanyLeaseRealProcess, MarketAreaFactsAreSourcedOrUnknown | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run; TestMarketAreaFactsAreSourcedOrUnknown: not run |
| 32.06 | Rent or buy land | CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 32.07 | Review parcel, use, survey and title information, appoint professionals, complete due diligence, sign and track possession or registration. | CustomerConstructionRealProcess, PS07TitleChainEncumbranceAndExpiry, PS08ParcelSurveyBoundaryAndEvidence | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 32.08 | Buy a property | CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run |
| 32.09 | Submit interest or an offer, complete proof of funds and due diligence, satisfy conditions, make protected payments and complete handover. | CustomerBuyersRealProcess, CustomerAsksForFinance | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerAsksForFinance: not run |
| 32.10 | Book accommodation | CustomerStayRealProcess, HotelRoomsAreFoundByTheirNights, GuestAsksTheHotelThroughTheirStay | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestHotelRoomsAreFoundByTheirNights: not run; TestGuestAsksTheHotelThroughTheirStay: not run |
| 32.11 | Choose dates and guests, compare total prices, book a short-let, hotel or resort, complete check-in, use guest services and check out. | CustomerStayRealProcess, HotelRoomsAreFoundByTheirNights, GuestAsksTheHotelThroughTheirStay | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestHotelRoomsAreFoundByTheirNights: not run; TestGuestAsksTheHotelThroughTheirStay: not run |

## M33 How the Platform Connects to the Ecosystem

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 33.01 | Listings and availability originate from the Individual Property Owner and Business Property Operations platforms. | MarketDiscoveryFindsOwnersAndCompanies, CustomerRecordFeedJoinsOwnersAndCompanies | INTERNAL_GAP_REMAINS | TestMarketDiscoveryFindsOwnersAndCompanies: not run; TestCustomerRecordFeedJoinsOwnersAndCompanies: not run |
| 33.02 | Owner-appointed managers may conduct viewings, tenant communication, check-in, inspections and maintenance coordination. | CustomerConstructionRealProcess, PMJ07DelegatedListingViewingApplicationRealProcess, PMJ20DelegatedCommandsAndRevocationRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 33.03 | Maintenance requests connect customers with owners, managers and approved service providers. | CustomerRentalRealProcess, PMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| 33.04 | Professional appointments connect buyers and lessees with lawyers, surveyors, valuers and inspectors. | CustomerConstructionRealProcess, ProfessionalCustomerJourneyRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| 33.05 | Platform operations teams support verification, payments, refunds, complaints and disputes. | CustomerProtectionRealProcess, AdministrationAcrossServices | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run |

## M34 Closing Product Summary

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| 34.01 | The Unified Property Marketplace forms a distinct but connected part of the CosmicForge real-estate ecosystem. Its features are designed to give the relevant users a clear, trustworthy and complete experience from onboarding through active … | CustomerRentalRealProcess, CustomerCompanyLeaseRealProcess, CustomerConstructionRealProcess, CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestCustomerCompanyLeaseRealProcess: not run; TestCustomerConstructionRealProcess: not run; TestCustomerBuyersRealProcess: not run; TestCustomerStayRealProcess: not run; TestCustomerProtectionRealProcess: not run; TestMarketAccountClosesOnlyWithoutObligations: not run |

## Mandatory end-to-end acceptance scenarios

| ID | Requirement | Tests | Status | Note |
| --- | --- | --- | --- | --- |
| SC-A | Scenario A: A customer registers, verifies their identity, finds a home, books a viewing, submits an application, signs an agreement, pays, moves in, requests maintenance and eventually moves out. | CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| SC-B | Scenario B: A corporate customer leases commercial property, completes company verification, negotiates terms and manages obligations. | CustomerCompanyLeaseRealProcess | INTERNAL_GAP_REMAINS | TestCustomerCompanyLeaseRealProcess: not run |
| SC-C | Scenario C: A customer purchases land, completes legal due diligence, hires professionals, procures materials, constructs a six-unit building and completes handover. | CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| SC-D | Scenario D: The customer in Scenario C creates a Property Operations account later, links through Ownesto ID, approves the connection in-app and receives all applicable notifications. The customer then discovers the original parcel, complet… | CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| SC-E | Scenario E: The customer appoints a property manager through Property Operations and verifies that delegated authority works and can subsequently be revoked. | CustomerConstructionRealProcess, PMJ20DelegatedCommandsAndRevocationRealProcess | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| SC-F | Scenario F: A customer purchases property through a verified company and the property is associated only with the approved company workspace. | CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run |
| SC-G | Scenario G: Joint ownership is preserved without granting one buyer unrestricted access to another buyer's private information. | CustomerBuyersRealProcess | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run |
| SC-H | Scenario H: A customer books short-let accommodation and completes payment, check-in, checkout, review and applicable refund. | CustomerStayRealProcess, OwnerShortletPaymentRefundRealProcess | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run |
| SC-I | Scenario I: A customer purchases materials, hires an artisan, rejects unsatisfactory work, receives corrections and exercises warranty rights. | CustomerConstructionRealProcess, VendorEmergencyAndRecurringRealProcess, VendorArtisanPublicRouteCompatibility, TimelyWorkmanshipClaim | INTERNAL_GAP_REMAINS | TestCustomerConstructionRealProcess: not run |
| SC-J | Scenario J: Account linking is tested through Ownesto ID, email and phone, including different contact information, rejection, expiry, revocation, replay and notification failure. | AccountLinksAcrossServices, LinkMessagesAreTrackedHonestly, LinkingNeedsBothSidesAndTellsBoth, LookupsRevealNothing | INTERNAL_GAP_REMAINS | TestAccountLinksAcrossServices: not run; TestLinkMessagesAreTrackedHonestly: not run; TestLinkingNeedsBothSidesAndTellsBoth: not run; TestLookupsRevealNothing: not run |
| SC-K | Scenario K: Two customers attempt to reserve the same property. | CustomerStayRealProcess, MarketplaceReservationRaceAndEndedProof | INTERNAL_GAP_REMAINS | TestCustomerStayRealProcess: not run; TestMarketplaceReservationRaceAndEndedProof: not run |
| SC-L | Scenario L: Verification evidence expires after discovery but before a transaction. | CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run |
| SC-M | Scenario M: A payment succeeds while the client loses connectivity, and reconciliation prevents a duplicate payment. | CustomerRentalRealProcess | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run |
| SC-N | Scenario N: A former owner loses unauthorised access following a completed ownership transfer. | CustomerBuyersRealProcess, CustomerConstructionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerBuyersRealProcess: not run; TestCustomerConstructionRealProcess: not run |
| SC-O | Scenario O: A customer closes an account with outstanding obligations and required historical records. | CustomerRentalRealProcess, MarketAccountClosesOnlyWithoutObligations | INTERNAL_GAP_REMAINS | TestCustomerRentalRealProcess: not run; TestMarketAccountClosesOnlyWithoutObligations: not run |
| SC-P | Scenario P: A fraudulent or unauthorised property claim is detected, held for review and resolved without leaking private records. | CustomerProtectionRealProcess | INTERNAL_GAP_REMAINS | TestCustomerProtectionRealProcess: not run |
