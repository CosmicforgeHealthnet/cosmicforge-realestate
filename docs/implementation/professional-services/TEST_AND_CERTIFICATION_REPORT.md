<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Test and certification report

Commit under test: `fbe245d7f87d557e2de95f17177797cee52f8ba9`. Runs against real PostgreSQL, Redis and
NATS. Process suites start the built services and call them through the gateway;
payment, mail and AI providers are doubles.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped | Packages |
|---|---:|---:|---:|---:|---:|
| e2e-manager | 50 | 52 | 0 | 0 | 1 |
| e2e-ownesto | 2 | 2 | 0 | 0 | 1 |
| e2e-platform | 31 | 87 | 0 | 0 | 1 |
| e2e-professional | 4 | 10 | 0 | 0 | 1 |
| e2e-provider | 7 | 7 | 0 | 0 | 1 |
| gateway/api-gateway | 35 | 35 | 0 | 0 | 7 |
| services/admin-service | 26 | 27 | 0 | 0 | 9 |
| services/marketplace-service | 94 | 95 | 0 | 0 | 9 |
| services/media-document-service | 36 | 36 | 0 | 0 | 14 |
| services/notification-service | 60 | 70 | 0 | 0 | 13 |
| services/payment-service | 140 | 251 | 0 | 0 | 14 |
| services/professional-services-service | 81 | 101 | 0 | 0 | 32 |
| services/property-manager-service | 91 | 100 | 0 | 0 | 30 |
| services/property-operations-service | 630 | 793 | 0 | 0 | 79 |
| services/vendor-artisan-service | 158 | 203 | 0 | 0 | 16 |
| services/verification-service | 54 | 56 | 0 | 0 | 16 |
| shared/go | 177 | 200 | 0 | 0 | 43 |

Not passed: none.

## Against the reference commit

`9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b` had 1004 test functions outside the archive; this commit has 1346.
No test of the reference commit was removed or renamed.
`services/property-operations-service/internal/projectpayments/TestProjectControlledRelease` moved with its code to `shared/go/domainkit/projectcharge/TestProjectControlledRelease`.
`services/property-operations-service/internal/projectpayments/TestProjectOriginalInstrumentReadback` moved with its code to `shared/go/domainkit/projectcharge/TestProjectOriginalInstrumentReadback`.

## Acceptance journeys

| Journey | Status | Tests |
|---|---|---|
| PS-J01 | PASS_VERIFIED | TestPS02NativeAuthLifecycle, TestPS02ThrottlingAndEmailChange |
| PS-J02 | PASS_VERIFIED | TestPSMigrationPopulatedUpgrade |
| PS-J03 | PASS_VERIFIED | TestPS01ProfessionEligibilityAndScope, TestPS02ExpiryRevocation |
| PS-J04 | PASS_VERIFIED | TestPS02WorkspacesFirmsAndSuccession |
| PS-J05 | PASS_VERIFIED | TestPS02WorkspacesFirmsAndSuccession, TestPS02CredentialAndFirmVerification, TestProfessionalRemoteOwnerRealProcess |
| PS-J06 | PASS_VERIFIED | TestPS02CredentialAndFirmVerification, TestPS02ExpiryRevocation, TestProfessionalCustomerJourneyRealProcess |
| PS-J07 | PASS_VERIFIED | TestPS03VerifiedDirectoryAndDiscovery, TestCustomersReachProfessionals, TestProfessionalCustomerJourneyRealProcess |
| PS-J08 | PASS_VERIFIED | TestPS21OffPlatformClient, TestPS05OffPlatformUpload |
| PS-J09 | PASS_VERIFIED | TestProfessionalSourcesRealProcess, TestOwnerWorksWithProfessionals, TestOwnerEngagementProjectionAndProviderUpdates, TestOwnerReportEvidenceScope |
| PS-J10 | PASS_VERIFIED | TestProfessionalSourcesRealProcess, TestCompanyWorksWithProfessionals, TestPartnerProfessionalAppointmentFindingCertificationAndGrant |
| PS-J11 | PASS_VERIFIED | TestProfessionalUnifiedIdentityRealProcess, TestPSJ11CanonicalSignInAndProfessionalWork, TestPSJ11ColleagueWorksWithinCompanyPermissions, TestProfessionalWorkInventory, TestOriginSessionsRequireVerifiedProofAndPreserveWorkspaceSeparation, TestPropertyOperationsWorkspaceAndPropertyAuthority, TestProfessionalSessionDelegation, TestProfessionalSourcesRealProcess |
| PS-J12 | PASS_VERIFIED | TestManagerWorksWithProfessionalsUnderMandate, TestProfessionalRemoteOwnerRealProcess, TestPMJ11LandFitOutProfessionalRealProcess |
| PS-J13 | PASS_VERIFIED | TestPS04FeeBasesDeclineAndExpiry, TestPS04QuoteConflictMandateLifecycle |
| PS-J14 | PASS_VERIFIED | TestPS04QuoteConflictMandateLifecycle, TestPS04IndependenceAcrossWorkspaces, TestPS27TenderCompetitionAndConsortium |
| PS-J15 | PASS_VERIFIED | TestPS05DataRoomIsolationAndEvidence, TestPS05ClientUploads, TestProfessionalSourcesRealProcess |
| PS-J16 | PASS_VERIFIED | TestPS06ConveyancingClosingAndNotice |
| PS-J17 | PASS_VERIFIED | TestPSVocabulary, TestPS07TitleChainEncumbranceAndExpiry |
| PS-J18 | PASS_VERIFIED | TestPSVocabulary, TestPS08ParcelSurveyBoundaryAndEvidence |
| PS-J19 | PASS_VERIFIED | TestPS09ValuationTraceabilityAndValidity |
| PS-J20 | PASS_VERIFIED | TestPS10InspectionDefectAndDanger, TestPSVocabulary |
| PS-J21 | PASS_VERIFIED | TestPS11BOQCostPlanAndVariation, TestPSVocabulary |
| PS-J22 | PASS_VERIFIED | TestPS13SpecialistAssessmentAndEscalation, TestPS14WithdrawalReassessmentAndRepresentative, TestPSVocabulary |
| PS-J23 | PASS_VERIFIED | TestPS14SignedReportIntegrityAndLifecycle, TestPS19QuarantineDecisions, TestProfessionalSourcesRealProcess |
| PS-J24 | PASS_VERIFIED | TestPS14SignedReportIntegrityAndLifecycle, TestPS14WithdrawalReassessmentAndRepresentative, TestPS19PrivacyDisputeAndFraudControls |
| PS-J25 | PASS_VERIFIED | TestPS15CalendarConcurrencyAndVisit, TestPS15ClockChanges, TestPS14WithdrawalReassessmentAndRepresentative |
| PS-J26 | PASS_VERIFIED | TestPS21FirmCRMERPAndIsolation |
| PS-J27 | PASS_VERIFIED | TestPS22DesignEngineeringRevisionControl, TestDrawingContentIsChecked |
| PS-J28 | PASS_VERIFIED | TestPS23PlanningPermitLifecycle |
| PS-J29 | PASS_VERIFIED | TestPS24ConstructionProjectIntelligence |
| PS-J30 | EQUIVALENT_IMPLEMENTATION_VERIFIED | TestIndependentProjectApproval, TestPrincipalContractorCompany, TestBusinessProjectAuthority, TestOwnerProjectAuthority |
| PS-J31 | EQUIVALENT_IMPLEMENTATION_VERIFIED | TestProjectSupply, TestProjectMaterialCompletion, TestVendorArtisanPublicRouteCompatibility |
| PS-J32 | EQUIVALENT_IMPLEMENTATION_VERIFIED | TestRentalReservationContention, TestProjectEquipmentHire, TestEquipmentRental, TestCompanyFieldTeams, TestVendorArtisanPublicRouteCompatibility |
| PS-J33 | PASS_VERIFIED | TestIndependentProjectVariation, TestProjectVariation, TestPS24ConstructionProjectIntelligence |
| PS-J34 | PASS_VERIFIED | TestPS12ProgressCertificationAndHandover, TestBusinessProjectCertifiedMilestone, TestVendorArtisanPublicRouteCompatibility |
| PS-J35 | PASS_VERIFIED | TestPS24ConstructionProjectIntelligence, TestBusinessProjectHandover, TestOwnerProjectHandover, TestVendorArtisanPublicRouteCompatibility |
| PS-J36 | PASS_VERIFIED | TestPS27TenderCompetitionAndConsortium, TestPS27FirmIssuerTwoEnvelopesAndSubcontract, TestIndependentProjectApproval |
| PS-J37 | PASS_VERIFIED | TestPS27TenderCompetitionAndConsortium, TestPS27FirmIssuerTwoEnvelopesAndSubcontract |
| PS-J38 | PASS_VERIFIED | TestPS16FinancialLifecycleAndIsolation, TestProfessionalCustomerJourneyRealProcess, TestPayAndFinishOnce, TestCollectAndAllocateOnce |
| PS-J39 | PASS_VERIFIED | TestPS16FinancialLifecycleAndIsolation, TestProfessionalCustomerJourneyRealProcess, TestProfessionalPayers |
| PS-J40 | PASS_VERIFIED | TestPS16ExternalPaymentConflict |
| PS-J41 | PASS_VERIFIED | TestPS17ReputationComplaintsAndRestriction |
| PS-J42 | PASS_VERIFIED | TestPS18ContextConsentAndNotifications, TestCommunicationProxyScope, TestProfessionalClientNoticeIssuer |
| PS-J43 | PASS_VERIFIED | TestPSVocabulary, TestPS19PrivacyDisputeAndFraudControls, TestPS19QuarantineDecisions, TestProfessionalServicesOversight |
| PS-J44 | PASS_VERIFIED | TestPS20AccessibleAssistedClosure, TestPS05ClientUploads, TestResumableDrawing |
| PS-J45 | PASS_VERIFIED | TestPS20AccessibleAssistedClosure, TestPS02WorkspacesFirmsAndSuccession |
| PS-J46 | PASS_VERIFIED | TestPSVocabulary, TestPS25PassportAndPublicationTrustGate, TestPS25SharedPassportAndPolicyAuthority, TestPS25PublicationProofAndPassportAccess, TestCustomersReadPassports |
| PS-J47 | PASS_VERIFIED | TestPS25PublicationProofAndPassportAccess, TestPS25CompanyPublicationProof, TestPS25SharedPassportAndPolicyAuthority, TestPS25PassportAndPublicationTrustGate |
| PS-J48 | PASS_VERIFIED | TestProfessionalRemoteOwnerRealProcess, TestPS28RemoteAcquisitionToManagement |
| PS-J49 | PASS_VERIFIED | TestPS26AIConsentAndHumanApproval, TestPS26OffByDefault, TestPS26SearchKeepsToPermittedWork |
| PS-J50 | PASS_VERIFIED | TestPS29EducationCPDAndCredentialBoundary, TestPS29PaidTrainingFollowsPayment |
| PS-J51 | PASS_VERIFIED | TestPS30InstitutionalBatchAndIsolation, TestPS32ScaleRecoveryAndConsistency |
| PS-J52 | PASS_VERIFIED | TestPS30ClientAPIAndWebhooks, TestProfessionalRemoteOwnerRealProcess |
| PS-J53 | PASS_VERIFIED | TestPS31CommercialPolicyEntitlementsAndAnalytics |
| PS-J54 | PASS_VERIFIED | TestPS31CommercialPolicyEntitlementsAndAnalytics, TestPS31AnalyticsKeepFirmsApart |
| PS-J55 | PASS_VERIFIED | TestPSSECActorAndServiceBoundary, TestProfessionalSourcesRealProcess, TestProfessionalSessionDelegation, TestRejections |
| PS-J56 | PASS_VERIFIED | TestPS32ScaleRecoveryAndConsistency, TestOwnerEngagementsOverRealJetStream, TestProfessionalSourcesRealProcess, TestPS32OperationsShowAndRetry |
| PS-J57 | PASS_VERIFIED | TestPSMigrationPopulatedUpgrade, TestPSMigrationInterruptionAndRestore |
| PS-J58 | PASS_VERIFIED | TestPS32ScaleRecoveryAndConsistency, TestPS15CalendarConcurrencyAndVisit, TestPS27TenderCompetitionAndConsortium, TestPS16FinancialLifecycleAndIsolation |
| PS-J59 | PASS_VERIFIED | TestCrossPlatformBootsEveryOwningService, TestVendorArtisanPublicRouteCompatibility, TestProfessionalVerifiedCredentialAppointmentFindingsCertificationAndDocuments |
| PS-J60 | PASS_VERIFIED | TestStagingBrokerPermissions |

## Staging workflows

Commit `fbe245d7f87d557e2de95f17177797cee52f8ba9` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52940210448](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210448) | 1 | 34 | success |
| contracts | [52940210411](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210411) | 1 | 1 | success |
| security | [52940210472](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210472) | 1 | 15 | success |
| images | [52940210425](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210425) | 2 | 12 | success |
| structure | [52940210435](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52940210435) | 1 | 1 | success |

Repeated after a failure on this commit: images: image (admin-service), attempt 1, failure; images: image digests (deployment input), attempt 1, skipped.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-manager | 50 | 52 | 0 | 0 |
| e2e-ownesto | 2 | 2 | 0 | 0 |
| e2e-platform | 31 | 87 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 35 | 35 | 0 | 0 |
| services/admin-service | 26 | 27 | 0 | 0 |
| services/marketplace-service | 94 | 95 | 0 | 0 |
| services/media-document-service | 36 | 36 | 0 | 0 |
| services/notification-service | 60 | 70 | 0 | 0 |
| services/payment-service | 140 | 251 | 0 | 0 |
| services/professional-services-service | 81 | 101 | 0 | 0 |
| services/property-manager-service | 91 | 100 | 0 | 0 |
| services/property-operations-service | 630 | 793 | 0 | 0 |
| services/vendor-artisan-service | 158 | 203 | 0 | 0 |
| services/verification-service | 54 | 56 | 0 | 0 |
| shared/go | 177 | 200 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:bc2d0e75b93353ec8454a6841ca12c36b5597502a2510c33fbc94c45e7affe9b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:645fe0186bd72032996ca905b925dbbf1847755dbe7693fd6a3c621fe3987768`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:fbaf71a89248d00e35e2e2dd336eb430f8f28ffead38e80d812329cef6435c38`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:82b6eb7d669a18fcc87f6e31400bb1adc3f449cbac4bc7e9282b7ebf4ce370b2`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:699982aa10110aca27776bc747d4a7e5b3d2fafca1a171545de203bbd76c6dd6`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:5861b3436b5b3e09f70cd7b7d5c70a47ce9d746c2e9c6d4cb397df005119956c`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:a92b2a84cd862ee6d6600b80556394a863ece5be62d185f4cf907f49b77027cc`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:21151d5cb92ca20e646b84d26c480142554f142f8a1b392a3a86ca9de697c959`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:fea53f6e704151e6e8889429b7f4ce3fa3a47961775dd54027425fff96cd1a9b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:53e173163a1010316c5e04509749cbdb93a83c4794e4f7871c44fb41a5bf4ac1`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:85f71c8f8433aff8c86bb6f8c764e18ef6e7d4b5b99848d35c9bba6d994b58f9`

Problems: none.

