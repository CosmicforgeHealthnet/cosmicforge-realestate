<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Test and certification report

Commit under test: `b2c8afd75856a8d68d273f4e2af210228f1f2a0a`. Runs against real PostgreSQL, Redis and
NATS. Process suites start the built services and call them through the gateway;
payment, mail and AI providers are doubles.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped | Packages |
|---|---:|---:|---:|---:|---:|
| e2e-platform | 49 | 98 | 0 | 0 | 1 |
| e2e-professional | 4 | 10 | 0 | 0 | 1 |
| e2e-provider | 7 | 7 | 0 | 0 | 1 |
| gateway/api-gateway | 35 | 35 | 0 | 0 | 7 |
| services/admin-service | 26 | 27 | 0 | 0 | 9 |
| services/marketplace-service | 61 | 62 | 0 | 0 | 7 |
| services/media-document-service | 32 | 32 | 0 | 0 | 13 |
| services/notification-service | 60 | 70 | 0 | 0 | 13 |
| services/payment-service | 139 | 250 | 0 | 0 | 14 |
| services/professional-services-service | 79 | 96 | 0 | 0 | 32 |
| services/property-manager-service | 71 | 71 | 0 | 0 | 30 |
| services/property-operations-service | 602 | 784 | 0 | 0 | 77 |
| services/vendor-artisan-service | 157 | 202 | 0 | 0 | 16 |
| services/verification-service | 44 | 46 | 0 | 0 | 15 |
| shared/go | 174 | 177 | 0 | 0 | 41 |

Not passed: none.

## Against the reference commit

`9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b` had 1004 test functions outside the archive; this commit has 1207.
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

Commit `b2c8afd75856a8d68d273f4e2af210228f1f2a0a` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [52475090419](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090419) | 1 | 32 | success |
| contracts | [52475090443](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090443) | 1 | 1 | success |
| security | [52475090633](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090633) | 1 | 15 | success |
| images | [52475090448](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090448) | 1 | 12 | success |
| structure | [52475090445](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52475090445) | 1 | 1 | success |

Repeated after a failure on this commit: none.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-platform | 49 | 98 | 0 | 0 |
| e2e-professional | 4 | 10 | 0 | 0 |
| e2e-provider | 7 | 7 | 0 | 0 |
| gateway/api-gateway | 35 | 35 | 0 | 0 |
| services/admin-service | 26 | 27 | 0 | 0 |
| services/marketplace-service | 61 | 62 | 0 | 0 |
| services/media-document-service | 32 | 32 | 0 | 0 |
| services/notification-service | 60 | 70 | 0 | 0 |
| services/payment-service | 139 | 250 | 0 | 0 |
| services/professional-services-service | 79 | 96 | 0 | 0 |
| services/property-manager-service | 71 | 71 | 0 | 0 |
| services/property-operations-service | 602 | 784 | 0 | 0 |
| services/vendor-artisan-service | 157 | 202 | 0 | 0 |
| services/verification-service | 44 | 46 | 0 | 0 |
| shared/go | 174 | 177 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:4bb365d4172a310848865e758147e4ccfaad586712e74f671177c52a2249292e`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:ad3ed0acd4b032631c2c4807b0c26c9204c914ee11b2a583362b70434f053799`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:25fae4d1cd68aeb873af57192dca7575bd83bd524dee18a2983af5d2611a67eb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:ff8f9dafd3c83df70dcf217d3e708bd070318b46d2f8a05e521406b9f6939ea2`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:44c24acfadb76831f19f951ea043d6f9b26118c059669ed88ffd9ae404e906bb`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:c30ae520d27821d567f17dae02de9d4f6c28b3392039e8df50253eecf4f02227`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:06c7b054b223794fc978f30e093db9490dc83e57a39e2e7980fec05763bb9f32`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:71df90930bfb8e6bcb49774a1b6a58d61c343fe62634aefde87e899c54f265aa`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:f556243491a9ca04413faab57bc0f5b1870c31e6d561467e1db4277187c38ec3`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:ba8b6802986589b532eeb7fb9700074251f2e07466711563f899020874107f45`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:b72fd7e12aa93d22e9f6516febd6f8f66484241bf68615018219a293caf7da53`

Problems: none.

