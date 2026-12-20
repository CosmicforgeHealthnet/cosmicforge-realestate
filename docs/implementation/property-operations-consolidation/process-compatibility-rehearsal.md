# Consolidated process compatibility rehearsal

The local Windows rehearsal ran with the existing cross-platform test fixtures, PostgreSQL 18.4, Redis 8.8 and embedded JetStream. Owner and Business shared the Property Operations API, worker and database. Property Manager, Marketplace and Provider source clients used the canonical internal paths. The focused Manager rerun also started Professional Services with its canonical source setting. Legacy origin routes and credentials remained available to the tests. Payment used the test-provider double. Race instrumentation was disabled for this local run.

The working tree was prepared from `12ede77a2df4c784309bd038a1b513e91fbe387f` and checkpointed at `99fae0567879137249bfcec2a8553d52bc83c04d` during the run. The local run included additional counterpart changes. Hosted certification still requires a fresh run bound to one exact final staging revision.

| Existing process test | Observed result |
| --- | --- |
| `TestCrossPlatformBootsEveryOwningService` | Passed in 23.01 seconds. Verified 11 running components and 10 database owners, with no separate Owner or Business processes. |
| `TestVendorArtisanPublicRouteCompatibility` | Passed in 765.67 seconds. Both Provider prefixes, the original finance and assignment identities, signed supplier readback, original-instrument refunds, and corrective maintenance evidence were exercised on the consolidated topology. |
| `TestPMJ10BusinessMaintenanceArtisanRealProcess` | Passed in 79.28 seconds on a separate rerun. Verified delegated preventive approval, trade estimates, lost completion reply and signed readback after restart, original-price correction, one confirmed refund on the original instrument, redacted Provider readback and assignment-scoped history. |
| `TestCrossServiceCertificationFlows` | All eight subtests passed in 169.22 seconds. The suite exercised Marketplace publication, signed availability and real checkout, verified stay review, Provider maintenance, Manager mandate revocation, Professional evidence and Business milestone approval, Admin dispute decision, and JetStream outage with worker recovery and origin restriction. |

The Provider process test sent 100 concurrent stock reservation requests through the gateway. One returned 201 and 99 returned 409. All completed in 224.4053 ms on this fixture. The test also verified that a competing coupon claim preserved a budget of one and that the repair invoice reconciled with exactly one confirmed test transfer.

The first run hit the disposable PostgreSQL cluster's startup limit of 35 connections. Restarting that isolated cluster with a verified 110-connection limit resolved the startup failure. The captured retry log SHA-256 is `a962123e8ae5c5c92c829babad02f10544c45c2516c8cad64afe88111badd393`. The initial combined command returned exit code 1 because the Manager fault fixture changed only the Business URL, which triggered the independent split-endpoint guard. The repaired fixture proxies all three source URL settings through the same endpoint. The successful focused rerun returned exit code 0. Its log SHA-256 is `87e7ff1d48853aece4b7639a7b7316f70b6bb6d27883c62e2efaf35ea95bde62`.

The broader cross-service run returned exit code 0. Its log SHA-256 is `b3577e982f3a3430dbccb38bf53fcfdc9251cb96e1b33b5d4c19e46629759277`. It used the real local Media, Verification, Admin, Professional Services, Marketplace and Property Operations processes. The fixture injects Marketplace certification as an external-activation fact, and uses a test-provider double for actual payment events.

The corrected Owner-focused process run returned exit code 0. Seven top-level tests passed in 203.631 seconds including process builds. The original account journey, producer events, readiness and tracing, the four Owner functional subtests, personal Manager mandate revocation and the land fit-out and Professional appointment journey all passed. Those fixtures used the real consolidated API and worker, the original Owner JWKS alias and separate Business and canonical issuer pins.

The first run refused to start the Gateway because the Owner-focused fixture omitted its canonical issuer pin. Adding the distinct canonical and Business pins aligned the fixture with the same boundary as the broader cross-platform test. The first log SHA-256 is `a0af26a76305b7ede5d36e9afc35740f677672052b242aa429d194c743bdbe09`. The passing rerun SHA-256 is `872ebea5ed3f26d8b236bbf700da35e6c8c757360d0b0c224bbc5a7a1e14f625`.

## Tenant, rental, replay and checkout run

| Process test | Result |
| --- | --- |
| `TestCrossServiceTenantIsolationAndConcurrentInventory` | Passed in 43.74 seconds. Actor-domain isolation held. Concurrent holds made exactly one reservation for the last unit and other tenants could not read it. |
| `TestVendorRentalAndVerifiedReviewRealProcess` | Passed in 508.46 seconds. The fixture retained operator appointment, segregated deposit and protected allocation. Return, inspection dispute, partial deposit refund, private verified review and direct Owner hire completed. |
| `TestProviderReplayRealProcess` | Passed in 33.78 seconds. One maker-checker approval recovered the original privacy event after a worker crash. The Verification, Media, Provider, Admin and Notification outboxes each ended with zero pending and dead records. Injected metadata marked the disposable event as dead. |
| `TestCombinedCheckoutRealProcess` | Passed in 477.61 seconds. Competing holds, cancellation, separate goods and labour allocations, two seller orders under one payment, restocked partial wallet credit, one installer release and independent paid-order dispute all passed. The original-instrument rerun is recorded below. |

The full run exited successfully in 1,208.955 seconds including builds. Log SHA-256 `38bcf486011863730d116718654245399720abe579c9fed46d2f82967748912f`. All processes ran against disposable data and test providers.

Fresh lockfile installs and production builds passed for both web apps using Vite 7.3.8. The Provider log SHA-256 is `b02b8b57d68aca9431eea32c40fd8fe5a25c60a020ac4dea8fd27384adc68fc5`. The Marketplace log SHA-256 is `22218a9925af46e43ca705da58002f15056dcce0c46935871f524eb695726be9`.

See [the process fixture guide](../../../tests/e2e/PROPERTY_OPERATIONS.md) for reproduction. The release register keeps the remaining Provider journeys, contention gates, complete counterpart suites and exact staging artifact checks open.

A separate four-test boot and communication run then verified that candidate mode builds and starts the 11-component layout without separate Owner or Business binaries. Original Owner registration passed again. The real Manager communication test confirmed participant grants, duplicate denial, revocation on mandate termination, and real notification delivery. CF Meet remained pending external activation and produced no join link. The run returned exit code 0 in 207.497 seconds including builds. Log SHA-256 `ecb169a5568b75928a7f523a03ef6d3e5c7bd8ae521c03acc7c3e1d032af8be7`.

## Combined checkout on the original instrument

The consolidated scenario then passed with the mixed checkout refund routed to its original test payment instrument. The partial goods-and-tax refund left the installation agreement in place. The run confirmed one release for the accepted installer earnings, two seller orders under one payment, serialized replacement without a duplicate refund, and independent resolution of a paid delivery dispute. The original strategy was selected only for the consolidated test rail. The existing legacy wallet-credit scenario remains in the suite.

`TestCombinedCheckoutRealProcess` passed in 496.27 seconds, `TestPMJ10BusinessMaintenanceArtisanRealProcess` in 55.68 seconds, and `TestOriginalInstrumentRefundDouble` passed. The full command returned exit code 0 in 633.085 seconds including builds. Log SHA-256 `d9637c6a09da8d110a0083605c17008bc3ab9aa883931327de3473bcc4fd69d0`.

## Canonical inventory and case evidence

The scoped Windows run built the real consolidated processes with their test provider doubles. Both top-level tests and their selected subtests passed in 137.006 seconds including process builds. Raw log SHA-256 `9517ec1c84d90bd7f09a58877bce2401c0561314abed60449c28fdf4658d97d1`.

| Process check | Result |
| --- | --- |
| `TestCrossServiceCertificationFlows/POJ12_canonical_inventory_graph` | Real Business onboarding, KYB, hospitality capacity and hotel title verification used the running Verification and Media services. The representative exchanged a signed source session, adopted its company workspace and verified hotel, then read the original and canonical inventory through the Gateway. The canonical graph included only the granted property's portfolio, hotel, rooms, category and equipment, with the expected links and unambiguous canonical header. It excluded the property sharing that portfolio. A synthetic department denial hid the equipment and removed it from the summary. A synthetic branch denial blocked graph reads. Revoking the exact denials restored access. The graph subtest took 0.60 seconds. |
| `TestOwnerConsumesRealProducerEvents/public_listing_media_and_retained_private_case_evidence` | The real Media API and worker stored and scanned an Owner listing image and separate private evidence. The listing image could be read by the test-signed Marketplace service. Private evidence granted a time-bounded URL only to the matching case and denied access after revocation. A foreign source could not release a hold. Deletion remained blocked until both holds were released. PostgreSQL retained two policy changes, two hold placements and two releases. The subtest took 0.26 seconds. |

The inventory check covers this fixture's measured graph and restrictions. The two permission denials, continued Provider test rails and case IDs are disposable inputs. A large inventory load run and hosted race-instrumented evidence remain release work.

## Verified individual onboarding and title adoption

`TestOwnerFunctionalJourneyWithRealServices/verified_personal_workspace_and_property` passed against the real notification, Gateway, Verification, Media and consolidated Property Operations processes. The individual registered and confirmed the Notification-delivered email challenge, uploaded and scanned identity and title documents, and completed both real verification cases with the local test provider. A fresh recovery-code MFA login exchanged into a new canonical account with no workspaces. The verified personal workspace started with zero property grants. The Owner adopted the verified title, recovered the exact original detail through the legacy and canonical routes, and received the separate canonical property ID in the response header. An unscoped workspace token and unknown source property were denied.

The same run passed the four original Owner primary subtests for rental, Property Manager revocation, land sale and shortlet. It also reran the Business hotel inventory graph after enabling the new title evidence guard and property grant refresh. The complete local command took 150.352 seconds, with two passing top-level tests and six passing subtests. Raw log SHA-256 `f0dbaeaae3f0d55a1f6ccc82a5db249664d5aa192fc712043da6792e1fcf85c5`. The actual legal decisions came from the isolated test provider.

## Owner co-ownership and shortlet concurrency

The Owner functional process rerun passed in 128.101 seconds including builds. Real Owner invitations admitted the separately signed co-owner and view-only personal representative. The representative could read the property and could not start a title transfer. Adding the co-owner invalidated the prior title; the real Verification process supplied a new decision. The owner was then denied specifically because the required co-owner consent was still absent, with the property remaining active.

Two test-signed Marketplace customers then raced the original Owner shortlet booking for the same dates. One reservation succeeded and one received the availability conflict. Only the original winning customer could cancel, after which the calendar reopened. This process case uses off-platform collection and checks the captured source price. The platform Payment and refund lifecycle remains tracked separately.

Exact subtests are `TestOwnerFunctionalJourneyWithRealServices/co_owner_consent_blocks_title_transfer` and `TestOwnerFunctionalJourneyWithRealServices/14_4_shortlet_hold_stay_access_turnover_completion/concurrent_reservation_and_guest_cancellation`. Raw log SHA-256 `4e4b74816b6d7e598bd7ace6407f3e6a6485e2cd7ed6b603a627a70bdd72dbfc`.

## Owner platform booking, listing moderation and expired mandates

The three process tests below passed in 172.968 seconds including builds. Raw log SHA-256 `b03aea9e941c9d7035ba8336f57a54c9a41fc5a24234a7fa9bf4c279f5c97132`.

| Process check | Result |
| --- | --- |
| `TestOwnerShortletPaymentRefundRealProcess` | Actual Owner, Gateway, Marketplace and Payment processes kept the accepted price and guest wallet bound to the booking. Two charge notifications did not create a second intent or allocation. The stay stayed pending after collection and confirmed after verified funding. A signed cancellation freed the stay and turnover dates. The Payment process enforced the original test refund instrument, then the original booking read back exactly one refund for the same payer and charge. The payment rail, quote and administrative authorities were fixture inputs. |
| `TestPMJ22EventResilienceAndWorkerRestartRealProcess` | The Property Manager and Property Operations processes verified duplicate event delivery, restart recovery, revocation and an accepted command whose source outcome was unknown. The fixture changed only the exact disposable assignment's deadline. Property Operations denied the accepted command after expiry while the Manager's projection still read ACTIVE. A single bound denial stayed readable on replay, and the original work count remained unchanged. |
| `TestOwnerFunctionalJourneyWithRealServices/scoped_admin_listing_pause_and_release` | A test-signed Admin paused the exact Owner listing, blocked republication, removed the pause and read back the resumed publication. The unrelated property state remained active. An unknown listing and a Marketplace caller were denied. The test exercised the real Gateway and consolidated Owner endpoint. |

## Personal Professional report and approval

`TestPMJ11LandFitOutProfessionalRealProcess/personal_survey_report_and_owner_acceptance` passed. The Owner accepted the appointed surveyor's signed report after the running Media worker scanned it. The unsigned report, unrelated surveyor and unrelated Owner were denied. Source and Professional readbacks agreed on the accepted report and source version. The fixture used a signed, single-document Media grant and revoked it after source receipt. Automatic authenticated report metadata readback remains open.

The subtest ran in 0.48 seconds and its full process parent passed in 22.89 seconds. The command took 116.423 seconds including builds. Raw log SHA-256 `72401058fea594832a03315cbb3a13bf45ceb8b3eda755c09e6e039bf00893f6`.

## Pending payment and delegated Business operations

Five consolidated process tests passed in 299.389 seconds including builds. Raw log SHA-256 `9989082f523efa7e1695bc9307180f19b8ef7d9ffaf21d1dde64a10d0c03b9d1`.

| Process check | Result |
| --- | --- |
| `TestOwnerShortletPaymentRefundRealProcess` | Read back both UNKNOWN_OUTCOME and PENDING from the real Payment service. Adopted a canonical property alias and restarted the Owner host while the original intent stayed pending. The legacy checkout key retained its exact response and references. The authenticated callback, duplicate delivery, one collection receipt and one journal, signed allocation, and one original-instrument refund preserved the source links. The payment rail used the local provider double. |
| `TestPMJ04J15BusinessVolumeAppointmentAndFeeRealProcess` | A verified Business assigned a manager with the actual fee and volume mandate. The signed Manager client reached canonical source authority and the Payment-backed fee and collection readback passed. |
| `TestPMJ07BusinessListingViewingApplicationRealProcess` | The manager acted on the exact approved Business property, listing and letting records through the canonical source. The original owner approvals and source authority remained in effect. |
| `TestPMJ08BusinessTenancyRenewalRealProcess` | Independent source approval bound the exact renewal terms. Altered rent did not consume the approval. The approved offer created the correct renewal. The manager read the authoritative tenant and rent obligation, and revocation ended both reads. |
| `TestPMJ14BusinessHotelOperationsRealProcess` | The manager operated only within the Business hotel mandate. Live hospitality, assignment and source permission decisions passed through the owner and manager processes. |

Earlier real-process tests separately verified delegated Business maintenance, source permission restrictions, original-instrument refund and readback after restart.

## Private Professional reports and live personal listing discovery

Three real-process tests passed in 282.682 seconds including builds. Raw log SHA-256 `9ce362f78dfc10ef682a8df1ccaeeac34787993dee261ca234773d00c305943b`.

| Process check | Result |
| --- | --- |
| `TestPMJ11LandFitOutProfessionalRealProcess/personal_survey_report_and_owner_acceptance` | Professional read each upload through the real Media API, rejected a foreign file and issued authenticated report metadata for the exact appointment and update. The Owner worker verified that proof and accepted the report and finding. The original scan, wrong surveyor, wrong property owner and direct document access checks passed. This run used the normal integration path with the private file policy intact. |
| `TestCrossServiceCertificationFlows/6_professional_appointment_certification_evidence_and_Business_milestone_approval` | Business refused premature certification with `PROGRESS_NOT_CERTIFIED`. The milestone ID and version held until the independent Professional certification arrived. The approved Business action then certified that milestone against its original development scope. |
| `TestOwnerConsumedFamiliesLiveAcrossRealProducers` | Marketplace indexed the original Owner listing and used signed live canonical readback to show its public price and title on the explicit `source=OWNER` path. The default Business listing endpoint preserved its source boundary. |

Six focused Marketplace tests also passed. They covered source isolation with a shared UUID, private payload filtering, duplicate delivery, stale publications and the original Business checkout path. Raw JSONL SHA-256 `104ceed0cc6241f34c2e39b9e6c3d3dbb0aee6f06233fea4e0baeaa5d1122b22`.

## Marketplace personal shortlet quote, booking and cancellation

`TestOwnerShortletPaymentRefundRealProcess` reran with the actual Marketplace guest endpoints. An authenticated guest obtained the exact dated quote and booked it through Marketplace and the canonical Property Operations source. A second authenticated guest could neither use the quote nor read or cancel the booking. Replaying the original key returned the same booking. The attributed actual Owner and Payment processes then funded the same guest's pending stay, and a Marketplace cancellation settled back to the same test payment instrument. The original intent, receipt, journal and property alias survived source restart and duplicate callbacks. The process case passed in 23.34 seconds. The accompanying Owner functional journey also passed. Complete run 155.984 seconds including builds, raw output SHA-256 `54409439b9f81f392abd8f3b3a09a9719508a757aa5c5bb0bf333ae563de3b8a`.

The focused Marketplace race test let two requests with different caller keys reach the source. Both used the same deterministic source key. The result was one source booking, one persisted receipt, a 201 and a 409. It ran against PostgreSQL with an isolated signed source double. Raw log SHA-256 `987957f58b3c80ff00baf57854066f0c41ace059642fc3610651f91c1cc9894e`. See [the Marketplace shortlet handoff](marketplace-personal-shortlets.md) for the routes and authority.

## Governed Business revenue management

`TestCrossServiceCertificationFlows/POJ13_governed_RMS` passed against the actual consolidated Business, Gateway and Marketplace processes. The fixture created a separate hotel and recorded historical empty availability through the Business inventory API. The approved RMS policy forecast demand and yielded a recommendation bounded by the current rate. A distinct authorized employee approved its application. The original request replay retained the same rate version and an independent stale request was denied. Business and Marketplace quoted the same new version after the apply. These are first-party source and distribution observations on a disposable hotel.

The RMS subtest took 14.73 seconds and the parent took 40.48 seconds. The command took 134.818 seconds including builds. Raw log SHA-256 `ed686d453990d78a07286f2a3889e95e04d62dc23aa2fe3ec70fa452517c43a5`. The isolated channel simulator checks separately cover a queued unknown external outcome and a compensating rollback.

## Personal manager and financial authority rehearsal

The consolidated topology completed four real-process tests in 268.035 seconds. The local Payment provider, finance attestations and SMTP capture used disposable fixtures. Raw log SHA-256 `2396acbcdd929ec96dc137e3572c4f9d9a41b9b194f8bbde8a2090484568991f`.

| Test | Result |
| --- | --- |
| `TestPMJ03J05J06J21AppointmentToHandoverRealProcess` | Owner and Manager reviewed the appointment and signed one agreement. Its source mandate governed delegated action. Termination revoked it and the handover retained the original agreement and required items. |
| `TestPMJ08TenancyAgreementNoticeMoveOutRealProcess` | The original off-platform lease proceeded through independent signing, notice, move-out and revocation. A second platform lease used matching source and Manager property, rent and currency references. Move-in was refused before funding. |
| `TestPMJ15ManagerFeePaidByOwnerRealProcess` | Payment collected under the accepted mandate and fee policy. Allocation used the exact beneficiary, the signed settlement permitted release to the verified Manager wallet, and the final balance allowed handover completion. |
| `TestOwnerShortletPaymentRefundRealProcess` | The same synthetic identifier yielded separate personal and corporate legal wallets. Signed account and company checks denied cross-party balance and payout reads. The host retained the original beneficiary reference, Payment balanced each journal by pool, entity and currency through collection, protected hold and original-instrument refund, and replay preserved one host notification receipt and one captured email. |

The earlier local Manager resilience run retained one denied expired command while the Manager's projection still read active. The earlier real Provider rental exercised the separately protected deposit, inspection and original-instrument partial refund.

## Owner sale, rental history and Business approval delivery

The consolidated topology completed two process tests and three selected subtests in 141.086 seconds. Raw log SHA-256 `9adedc8188ab37586b741a8e44eea5c4f07ac14cfd6cbfc4c2c8fca513989e9f`.

- The signed Business employee invitation bound the intended organisation and produced an independent staff account. In Business approval, the requester received the pending and approved updates, and the authorized reviewer alone received the exact decision prompt. The loopback capture found one delivery for each message.
- The Owner rental reached the same signed application and lease from the Customer inquiry and viewing. The Owner recorded and corrected a meter reading with genuine private Media evidence, then resolved and reallocated the disputed bill. Readback after the Owner process restarted preserved the history, subject and shares.
- The completed Owner land sale retained its original transfer and property IDs. A verified recipient accepted the seller's exact nomination, the Marketplace caller was denied decision authority, and the signed local Admin fixture completed the transfer. The prior owner lost access, and the recipient saw the prior transferred title and the new draft ownership record. Settlement used the existing off-platform sale option. The live Professional report was exercised in the separate Owner report process.

The focused Owner and Business integrations also verified wrong inquiry actor and listing denial, current approval authority and unchanged historical decision policy. Raw log SHA-256 `a4f3bd1d304f22b2ee0795c478e6f7a9d8885505bc6b541e9ded5fd778fcd8ba`.

## Business hotel access and Owner residential deposit

The two process tests completed in 181.241 seconds. Raw log SHA-256 `541bc4ccf9aa475f6d6427ae3f01cc72d8f1c8f8673435dff15c0bb4ca217f5a`.

- `TestPMJ14BusinessHotelOperationsRealProcess` exercised paid Marketplace booking, checked-in guest and registration, folio review, housekeeping and inspection under the Business mandate. An offline command for an obsolete room revision created one reconciliation task and could not change its receipt. A separate current Manager command assigned the room. Staff recorded issue and return of the exact manual key, and the source refused substitution and unauthorized close. The retained Business integration verified the normal business-day close and immutable report.
- `TestPMJ08TenancyAgreementNoticeMoveOutRealProcess` exercised a Payment-backed security deposit in the scoped platform tenancy. The verified tenant, agreement and policy bound the original intent and protected allocation. Duplicate callbacks left one credited journal. Owner and Manager read the protected holding state. The signed source refused move-in while rent remained unpaid. The local Payment rail was a test double.

## Professional finding for the exact land sale

`TestPMJ11LandFitOutProfessionalRealProcess/sale_survey_finding_and_transfer` passed. The same verified surveyor served the exact signed sale-specific appointment in the live local Professional service. Owner linked the accepted report to its blocking survey item, proved the report could not close the item by itself, recorded the owner's resolution, then completed the sale and verified the independent transfer decision. The earlier real process independently proved old Owner access loss and the recipient's title history.

The property-only and same-sale scoped integration regressions both passed. The original property workflow retained its source reference. The cross-sale and wrong appointment cases were refused before new evidence or a finding link was recorded. Focused log SHA-256 `f23d8b5ec5806fc6faa91ab3e4bf80e22be69789186f7a6dfec99a268f9a8dfb`. The targeted Professional process passed within a combined run whose separate Business fixture assertions initially failed. Combined log SHA-256 `fe55e15e39073c8713fce53d4d8979cfddacada93bb122d1b78ef7e0f5dfa4e27`.

## Provider personal purchasing and Business wholesale RFQ

`TestVendorArtisanPublicRouteCompatibility` passed against the full consolidated local platform in 763.04 seconds. Package run including builds took 865.789 seconds. Raw log SHA-256 `193702d28a2c13a46e0a2996fc02a04f62a21fd70bdda30e8a246b91dc0d599b`.

The personal purchase preserved its exact partial deliveries, protected allocation, return and refund on the original test payment instrument. Business independently approved its fiscal period, budget and private wholesale RFQ. The invited seller’s signed quote matched the original product and requested terms. A different seller could not submit it. Staff without purchase authority were refused.

One purchase and its approval replay preserved the original commitment. A separately approved competing purchase exceeded the same budget line, remained pending and produced no Provider order. The selected purchase kept the exact versioned wholesale price book and owning supplier allocation after local funding. The same run exercised the legacy Provider prefixes, schedule changes, role pause, one successful stock reservation out of 100 competing requests and the original Provider forward revision.

## Signed Gateway equivalence, restrictions and maintenance continuity

The individual process checks below passed in a combined run. The same run found a missing independent approval in the separate emergency fixture. Raw log SHA-256 `81ffd1227296530dee157910690e4b693bb9bbb78f4df8cd962d589d5f91a24e`.

- The signed Owner and Business legacy property reads matched their canonical aliases. The Business compatibility prefix matched the original source. Both domains refused use of legacy bearers on canonical paths, canonical bearers on legacy paths, a public attempt to reach an internal route and unscoped requests carrying client-supplied actor or workspace headers.
- The scoped Admin Owner suspension revoked the target's signed source session and its canonical personal access. An unrelated Owner remained active. Reinstatement retained the original resolution and actor history and did not restore the revoked bearer. The Business Provider dispute and appeal confirmed independent approval, exact organisation and account readback and reinstatement of the original restricted Provider account.
- The real Verification API expired independently bound title and KYB cases. Title expiry first removed the canonical property and its graph without changing the Business organisation state. KYB expiry subsequently restricted that company and prevented workspace selection, import and ordinary source writes. Generic KYB proof could not approve a representative change.
- The two personal Manager maintenance tests passed. Exact quote, approved scope, asset identity, progress evidence, rework and warranty history were preserved across the legacy and canonical routes and both Provider prefixes. The source denied a newly accepted command after the assignment expired while the Manager's projection still read active. The original completion and warranty stayed readable after restart. The funded case retained the signed allocation and confirmed one refund on the original test instrument.

## Scoped staff approvals and temporary authority

`TestCrossServiceCertificationFlows/POJ16_scoped_approval_and_delegation` passed against the local Business, Gateway and Notification processes. Its parent took 30.31 seconds. The company enrolled two independent employees through real invitations and MFA. The requester could not decide, one employee could not satisfy both levels, and replay preserved the first decision. A temporary branch grant did not cover a sibling and could not be delegated onward. With the direct grant withdrawn in the disposable fixture, only the separately approved emergency grant allowed the exact branch read. The requester could not review the grant. An independent reviewer revoked it and the same session lost access again.

## Recurring repairs and delegated fieldwork

`TestVendorEmergencyAndRecurringRealProcess` passed against the consolidated local processes in 536.01 seconds. Urgent attendance retained separate follow-up authority. A Notification outage delayed delivery and retry retained the same alert. The recurring plan handled the missed occurrence, qualified crew handover and the authorized permanent repair. An unavailable meeting provider preserved the job and its evidence. Assigned reviewers read the exact case evidence and signed resolution.

`TestPMJ09InspectionEvidenceEmergencyAndOfflineRealProcess` passed in 25.15 seconds. The record complements the personal maintenance result with evidence, emergency choice and offline readback. The personal source separately refused a newly accepted command after assignment expiry while preserving completed work and warranty history.

### Project invoice and trade payment authority

Four Provider integration tests passed on disposable PostgreSQL in 33.148 seconds. Two project materials awards for 600 and 400 units had separate deliveries, accepted invoice matches and exact quantities and amounts. The stepped-up sellers received four `409 SUPPLY_CHANGED` responses when they supplied either project order ID or invoice ID to managed checkout. No managed invoice was written. A completed project trade with the correct booking version and independently accepted evidence received `409 BOOKING_PAYMENT_CHANGED` on the direct customer earnings route. No direct booking charge was written. The ordinary managed delivery and customer trade milestone tests passed in the same run. Raw log SHA-256 `1b496a2c46bf5ada207ad2cd30df67565a578d6c3b31eac314e8fa00e93de52c`.

The project grant and inspection acceptance currently establish the scope of work and its evidence. Each material installment or trade milestone still needs its own payer consent, payee authority and Payment allocation before the project can report paid. Approved equipment hire already uses separate source reservation and invoice approvals tied to its exact equipment line.

### Equipment hire across Owner, Business and Property Manager

The consolidated `TestVendorRentalAndVerifiedReviewRealProcess` passed in 557.62 seconds. The buyer's rental retained its operator agreement, segregated deposit and protected allocation. The signed early return kept the approved amounts. The inspection, dispute and appeal retained the original scope. The direct Owner completed a separate paid collection and return with the protected deposit awaiting settlement. The approved Business order and manager mandate independently held and cancelled disjoint windows and restored availability. An altered company approval or manager window failed before reservation. Both cancellations left no payment or custody change. Raw log SHA-256 `eb6c722359f867c4b401ef0f62917373e3217ef43694c6db76f4ab58ce9d1e67`.

The final real project run proceeded from approved design, revised BOQ, independent trade inspection, two accepted material batches and the certified Business development milestone to an independently authorized supplier instalment. The matched invoice, project and canonical property stayed linked after verified funding and protected allocation. The signed unrelated company and changed amount were rejected. The broader Vendor & Artisan public compatibility test and all its remaining scenarios also passed. Raw SHA-256 `fdee09411691654341407f41fe1c32a601669ecf4a6e6cec3ce9dcbf8ba88920`. [Project payments](project-payments.md)
