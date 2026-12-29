# Cross-service integration register

Rules that hold for every line: signed caller, acting person passed on, time limit,
the same key for a repeated command, and no success assumed from silence. A `503` or a
lost answer stays "unknown" until it is read back. All lines are exercised with real
processes, broker and databases, not with stand-ins for our own services.

| Subject | From → to | How it is bound | When it fails | Tests |
|---|---|---|---|---|
| Codes for signing in | every account service → Notification | One message per challenge; the code is encrypted there | No sign-in; "try later". Nobody is let in | `TestDependencyOutagesFailClosedRealProcess`, `TestSignInIsUnavailableWithoutDelivery` |
| Identity, company, property, licence proof | owners of the subject → Verification → Media | Subject and evidence of the same person; expiry and revocation by event and read-back | Nothing opens; what was open closes when proof ends | `TestPublicationNeedsProvenAuthorityRealProcess`, `TestDependencyOutagesFailClosedRealProcess` |
| Account recovery | account services → Verification → Admin | Case bound to the account; waiting period; old contact told | The account stays locked as before | `TestAccountRecoveryAcrossServices` |
| Files | everybody → Media | Owner, purpose, class, scan result; short signed links | Not usable until `READY` | `TestSignedUploadScanAndDownload`, `TestCaseEvidenceAccess` |
| Listings | Property Operations, Property Manager, Vendor and Artisan, Professional → Marketplace | Source and record number together; authority read again on each view | The listing is not shown | `TestPublicationNeedsProvenAuthorityRealProcess`, `TestMarketplaceBusinessSupplyContractRealProcess` |
| Mandates | Property Operations ↔ Property Manager | Version, capability, property, limit, expiry; checked before each act | Act refused | `TestPMJ20DelegatedCommandsAndRevocationRealProcess` |
| Repairs | Owner, company, manager → Vendor and Artisan | Request, limit, quote, approval, evidence | Stays open; no second job | `TestPMJ10MaintenanceArtisanCollectionRealProcess`, `TestApprovedArtisanTakesOwnerWork` |
| Materials for a project | Property Operations, Professional → Marketplace → Vendor | Authorized project, quantity, delivery, receipt | Order kept or released, never doubled | `TestVendorArtisanPublicRouteCompatibility` |
| Appointment of professionals | Owner, company, manager, customer → Professional | Right to the property proved at its owner; conflicts checked; purpose and scope | No access to the case | `TestProfessionalSourcesRealProcess`, `TestProfessionalUnifiedIdentityRealProcess` |
| Collections, refunds, payouts | the owner of the obligation → Payment | Obligation, amount, currency, approval digest | `UNKNOWN` until read back; never charged twice | `TestOwnerShortletPaymentRefundRealProcess`, `TestJourney09PaymentAndBrokerOutageRecoverWithoutDuplicateEffects` |
| Money outside the platform | Payment → CosmicForge Pay | Checkout, read-back, signed callbacks; the only gateway that is required. Paystack is an optional adapter | `UNKNOWN` until read back; what Pay does not offer is refused, never routed elsewhere | `TestCosmicForgePayAdapter`, `TestCosmicForgePayPayoutsAndSettlements` |
| Messages outside the platform | Notification → Resend (email), Termii (SMS) | Our message number is the provider's key against duplicates; signed delivery reports | Retried with growing pauses; a wrong key or sender is reported and the message waits | `TestResend`, `TestEmailReceipts`, `TestTermii` |
| Checks outside the platform | Verification → staff, or a provider once chosen | Each decision says what it rests on: documents, provider, official source | The case goes to staff | `TestDecisionsSayWhatTheyRestOn`, `TestStaffDecideWhileNoProviderIsChosen` |
| Manager's fee | Property Manager → Payment ← Property Operations | Confirmed cost line, approval of the owner or company | Fee stays open | `TestPMJ15ManagerFeePaidByOwnerRealProcess` |
| Administration | Admin → every service | The staff member's permission; the owner's rules decide | The owner's answer is shown, not replaced | `TestAdministrationAcrossServices` |
| Events | all → all | Written with the fact, delivered at least once, applied once | Wait in the outbox; dead letters are shown and replayed by decision | `TestPMJ22EventResilienceAndWorkerRestartRealProcess`, `TestProviderReplayRealProcess` |

Detail per service: [Property Operations](../property-operations-consolidation/cross-service-integration-register.md),
[Property Manager](../property-manager-api-event-worker-inventory.md),
[Vendor and Artisan](../vendor-artisan/),
[Professional](../professional-services/), [Company](../business-operations-cross-service-integration-report.md).
Routes and callers: `contracts/public`, `contracts/internal`, `contracts/registry`.
