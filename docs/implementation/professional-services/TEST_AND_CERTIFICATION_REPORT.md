<!-- Written by scripts/professional_services/documents.py. Do not edit. -->

# Test and certification report

Commit under test: `10e36b14f6c2fdacfad152a318969b710e5a6802`. Runs against real PostgreSQL, Redis and
NATS. Process suites start the built services and call them through the gateway;
payment, mail and AI providers are doubles.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped | Packages |
|---|---:|---:|---:|---:|---:|
| e2e-manager | 56 | 60 | 0 | 0 | 1 |
| e2e-ownesto | 2 | 2 | 0 | 0 | 1 |
| e2e-platform | 32 | 98 | 0 | 0 | 1 |
| e2e-professional | 6 | 12 | 0 | 0 | 1 |
| e2e-provider | 10 | 10 | 0 | 0 | 1 |
| gateway/api-gateway | 36 | 36 | 0 | 0 | 7 |
| services/admin-service | 26 | 27 | 0 | 0 | 9 |
| services/marketplace-service | 98 | 106 | 0 | 0 | 9 |
| services/media-document-service | 36 | 36 | 0 | 0 | 14 |
| services/notification-service | 60 | 70 | 0 | 0 | 13 |
| services/payment-service | 140 | 251 | 0 | 0 | 14 |
| services/professional-services-service | 83 | 103 | 0 | 0 | 32 |
| services/property-manager-service | 98 | 107 | 0 | 0 | 30 |
| services/property-operations-service | 634 | 797 | 0 | 0 | 79 |
| services/vendor-artisan-service | 159 | 204 | 0 | 0 | 16 |
| services/verification-service | 54 | 56 | 0 | 0 | 16 |
| shared/go | 182 | 207 | 0 | 0 | 43 |

Not passed: none.

## Against the reference commit

`9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b` had 1004 test functions outside the archive; this commit has 1382.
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

Commit `10e36b14f6c2fdacfad152a318969b710e5a6802` of `staging`. The workflow *Professional Services acceptance* repeats this
judgement for every later staging commit and keeps it as the artifact
`professional-services-acceptance` of that commit.

| Workflow | Run | Attempt | Jobs | Result |
|---|---|---:|---:|---|
| backend | [53189093590](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093590) | 1 | 35 | success |
| contracts | [53189093601](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093601) | 1 | 2 | success |
| security | [53189093612](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093612) | 1 | 15 | success |
| images | [53189093585](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093585) | 1 | 12 | success |
| structure | [53189093544](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53189093544) | 1 | 1 | success |

Repeated after a failure on this commit: none.

| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |
|---|---:|---:|---:|---:|
| e2e-manager | 56 | 60 | 0 | 0 |
| e2e-ownesto | 2 | 2 | 0 | 0 |
| e2e-platform | 32 | 98 | 0 | 0 |
| e2e-professional | 6 | 12 | 0 | 0 |
| e2e-provider | 10 | 10 | 0 | 0 |
| gateway/api-gateway | 36 | 36 | 0 | 0 |
| services/admin-service | 26 | 27 | 0 | 0 |
| services/marketplace-service | 98 | 106 | 0 | 0 |
| services/media-document-service | 36 | 36 | 0 | 0 |
| services/notification-service | 60 | 70 | 0 | 0 |
| services/payment-service | 140 | 251 | 0 | 0 |
| services/professional-services-service | 83 | 103 | 0 | 0 |
| services/property-manager-service | 98 | 107 | 0 | 0 |
| services/property-operations-service | 634 | 797 | 0 | 0 |
| services/vendor-artisan-service | 159 | 204 | 0 | 0 |
| services/verification-service | 54 | 56 | 0 | 0 |
| shared/go | 182 | 207 | 0 | 0 |

Published images, by digest:

- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/admin-service@sha256:4d71f64dedeefaee8443e219952176083bd94762f5b8a04ea5ad1deb7977da67`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/api-gateway@sha256:fb8d19f40f369017faea010003933d4f3a96ac752ec081d96088fdfa4970e488`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/marketplace-service@sha256:1361e681fbbfcb777f8cbfdf1bee8122d9a7cee84b43e037d535e4474a18ab27`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/media-document-service@sha256:4f039aef3d1f0a861373514a840c039cbc862476aec0df26cbab72123b996a6b`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/notification-service@sha256:95d1951dc4f081e71720fb093786893fdeab46750dd99e507c88412f288c8827`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/payment-service@sha256:65829b96449901325344159dcd97e3fe0d8f710717a96776dde6c97c2179fbce`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/professional-services-service@sha256:aa8d507e5b60c9c8d3e0a3bfa7a9b9de85017cc03fa937a67990e4ea448e9955`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-manager-service@sha256:c8343795bda7dc97a2b9f4aff8b7ab1c0cda1592bd1b0c1fb2e1c66c30dd6a74`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/property-operations-service@sha256:a06c2e4eeb17d4ca8ca33cbc1717a4c8cefad65e9933f0a7ee40a557fab0ee4d`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/vendor-artisan-service@sha256:6eae802245487e1a950eee2e81e6e5840cb57b0af3ebccea651d4bab774c0a95`
- `ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/verification-service@sha256:15a61d4bf62bedb83cd2cd2b25884550ebd05b28c97592b6bcb30bf07df0022c`

Problems: none.

