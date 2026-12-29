<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Test and certification report

Commit under test: `4fd53f81be7641ecc2b0c2e4ec461d45f41eaafa`. Runs against real PostgreSQL, Redis and
NATS. Process suites start the built services and call them through the gateway;
payment, mail and AI providers are doubles.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped | Packages |
|---|---:|---:|---:|---:|---:|
| e2e-platform | 48 | 95 | 0 | 0 | 1 |
| e2e-professional | 4 | 10 | 0 | 0 | 1 |
| e2e-provider | 7 | 7 | 0 | 0 | 1 |
| gateway/api-gateway | 35 | 35 | 0 | 0 | 7 |
| services/admin-service | 25 | 26 | 0 | 0 | 9 |
| services/marketplace-service | 60 | 61 | 0 | 0 | 7 |
| services/media-document-service | 31 | 31 | 0 | 0 | 13 |
| services/notification-service | 55 | 65 | 0 | 0 | 13 |
| services/payment-service | 135 | 246 | 0 | 0 | 14 |
| services/professional-services-service | 79 | 96 | 0 | 0 | 32 |
| services/property-manager-service | 71 | 71 | 0 | 0 | 30 |
| services/property-operations-service | 596 | 776 | 0 | 0 | 77 |
| services/vendor-artisan-service | 156 | 201 | 0 | 0 | 16 |
| services/verification-service | 39 | 41 | 0 | 0 | 15 |
| shared/go | 173 | 176 | 0 | 0 | 39 |

Not passed: none.

## Against the reference commit

`9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b` had 1004 test functions outside the archive; this commit has 1181.
No test of the reference commit was removed or renamed.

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

Commit `4fd53f81be7641ecc2b0c2e4ec461d45f41eaafa` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52430729308](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729308) | 1 | 31 | success |
| contracts | [52430729257](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729257) | 1 | 1 | success |
| security | [52430729242](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729242) | 1 | 15 | success |
| images | [52430729302](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729302) | 1 | 12 | success |
| structure | [52430729272](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52430729272) | 1 | 1 | success |

Repeated after a failure on this commit: none.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-platform | 48 | 95 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 35 | 35 | 0 | 0 |
| services/admin-service | 25 | 26 | 0 | 0 |
| services/marketplace-service | 60 | 61 | 0 | 0 |
| services/media-document-service | 31 | 31 | 0 | 0 |
| services/notification-service | 55 | 65 | 0 | 0 |
| services/payment-service | 135 | 246 | 0 | 0 |
| services/professional-services-service | 79 | 96 | 0 | 0 |
| services/property-manager-service | 71 | 71 | 0 | 0 |
| services/property-operations-service | 596 | 776 | 0 | 0 |
| services/vendor-artisan-service | 156 | 201 | 0 | 0 |
| services/verification-service | 39 | 41 | 0 | 0 |
| shared/go | 173 | 176 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:5b34ca863c23b30741a50c518d8446f0f98a491e5070623b36c9bab174d2646a`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:a239e0f324071f059d45ee323365c9e47080e42aa28fd99dedfe219b63844376`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:1b33f7d15489aea5fb59d43017bc86c4a4b6d8b3152980628aa6bf23d0d4e020`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:6d255272bb23d8e5afb6c46f6deb28ec537b70b9f62035c68f4a683a53bcfc8a`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:e17d4d7eb5c73e16def4ef4284e1724cdc88baed8f67256641e1afd724f46518`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:846a0d56115bdcf3f82eb7e1f1204111ef5135cdf50baa7a23962473ad416ddd`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:84d11ac86366f6269f1927c0f4b4aceae439136e1c89f3a71dfbc167b8f35dfb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:76a8731f9f85421693948df0be48a1fde8d238ad18993b40ff4abf17c2f5425d`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:5a5bc3b6462c28c894e929bc2bbf62922794a9a315cd18a51119c720223b0325`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:eb82e5755dcb9cfc004828537a88c3a2c7a1467c62ccdc088d8f6b6c04827582`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:00db941aed93d96226b1b3cbd5626150a9834527ce313376e03a6194c565f162`

Problems: none.

