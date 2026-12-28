<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Test and certification report

Commit under test: `bb002514213bf98c33a924308dadb602407c39f4`. Local runs against real PostgreSQL, Redis and
NATS. Process suites start the built services and call them through the gateway;
payment, mail and AI providers are doubles.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped | Packages |
|---|---:|---:|---:|---:|---:|
| admin-service | 11 | 12 | 0 | 0 | 6 |
| api-gateway | 34 | 34 | 0 | 0 | 7 |
| marketplace-service | 54 | 55 | 0 | 0 | 7 |
| media-document-service | 29 | 29 | 0 | 0 | 13 |
| notification-service | 51 | 61 | 0 | 0 | 13 |
| payment-service | 131 | 242 | 0 | 0 | 14 |
| process: platform | 42 | 78 | 0 | 0 | 1 |
| process: professional | 3 | 6 | 0 | 0 | 1 |
| process: provider | 7 | 7 | 0 | 0 | 1 |
| professional volume, normal build | 1 | 2 | 0 | 0 | 1 |
| professional-services-service | 76 | 93 | 0 | 0 | 32 |
| property-manager-service | 67 | 67 | 0 | 0 | 30 |
| property-operations-service | 581 | 754 | 0 | 0 | 77 |
| shared-go | 167 | 170 | 0 | 0 | 37 |
| vendor-artisan carrier isolation | 1 | 1 | 0 | 0 | 1 |
| vendor-artisan-service | 151 | 196 | 0 | 0 | 16 |
| verification-service | 37 | 39 | 0 | 0 | 15 |

Not passed: none.

## Against the reference commit

`9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b` had 1004 test functions outside the archive; this commit has 1089.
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
| PS-J11 | IN_PROGRESS | TestProfessionalUnifiedIdentityRealProcess, TestPSJ11CanonicalSignInAndProfessionalWork, TestPSJ11ColleagueWorksWithinCompanyPermissions, TestProfessionalWorkInventory, TestOriginSessionsRequireVerifiedProofAndPreserveWorkspaceSeparation, TestPropertyOperationsWorkspaceAndPropertyAuthority, TestProfessionalSessionDelegation, TestProfessionalSourcesRealProcess |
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
| PS-J60 | IN_PROGRESS | TestStagingBrokerPermissions |
