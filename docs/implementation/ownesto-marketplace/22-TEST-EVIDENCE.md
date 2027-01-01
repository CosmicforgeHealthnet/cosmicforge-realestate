<!-- Written by scripts/closure/marketplace_documents.py. Do not edit by hand. -->

# Test evidence

219 tests prove the Marketplace requirements. The results are those of the full run recorded for commit `fbe245d7f87d557e2de95f17177797cee52f8ba9`.

| Test | Where | Requirements | Result |
| --- | --- | --- | --- |
| `TestA09OffPlanIndependentConstructionCertification` | `services/payment-service/tests/integration/sections15_acceptance_test.go` | 17.05 | pass |
| `TestANewDeviceIsAnnounced` | `shared/go/domainkit/account_sessions_test.go` | 02.20, 26.05 | not run |
| `TestAccessControl` | `services/media-document-service/tests/integration/media_test.go` | 26.03 | pass |
| `TestAccountLinksAcrossServices` | `tests/e2e/account_links_test.go` | E04.03, E05.01, E05.02, E06.02, E15.01, AT01, AT02, AT03, 02.12, SC-J | pass |
| `TestAccountRecovery` | `services/marketplace-service/tests/integration/account_recovery_test.go` | 02.10, 02.13, 02.14 | pass |
| `TestAccountRecoveryAcrossServices` | `tests/e2e/account_recovery_test.go` | 02.14 | pass |
| `TestAccountRecoveryIsDecidedByAPerson` | `services/verification-service/tests/integration/account_recovery_test.go` | 02.16 | pass |
| `TestAccountRecoveryIsGuarded` | `services/marketplace-service/tests/integration/account_recovery_test.go` | 02.10 | pass |
| `TestAccountRecoveryIsRefused` | `services/marketplace-service/tests/integration/account_recovery_test.go` | 02.14 | pass |
| `TestAccountRecoveryRevealsNothing` | `services/marketplace-service/tests/integration/account_recovery_test.go` | E01.02, 02.01, 02.13, 02.17 | pass |
| `TestAdministrationAcrossServices` | `tests/e2e/administration_test.go` | 33.05 | pass |
| `TestAnnexDCommercialLOITermsLeaseServiceChargeLifecycle` | `archive/business-operations-service/tests/integration/annex_d_lifecycles_test.go` | 13.05, 14.01, 14.06 | pass |
| `TestAnnexDFXFreshnessOrganisationChangeAndClosureContinuity` | `archive/business-operations-service/tests/integration/annex_d_lifecycles_test.go` | 20.07 | pass |
| `TestAnnexDLandTitleAllocationDueDiligenceAndClosingMilestones` | `archive/business-operations-service/tests/integration/annex_d_lifecycles_test.go` | 15.05 | pass |
| `TestAnnexDOffPlanProgressCertificationVariationAndConservation` | `archive/business-operations-service/tests/integration/annex_d_lifecycles_test.go` | 17.05 | pass |
| `TestAnnexDSaleOfferUnitHoldConditionsPaymentMilestonesClosing` | `archive/business-operations-service/tests/integration/annex_d_lifecycles_test.go` | 14.08 | pass |
| `TestApplicationAndOfferDeadlines` | `archive/individual-owner-service/tests/integration/leads_test.go` | 10.08 | pass |
| `TestApplicationsScreeningDecisionsAndOffers` | `archive/individual-owner-service/tests/integration/leads_test.go` | 10.06, 10.07, 10.08, 26.08 | pass |
| `TestAssignedAssetHistoryAndMaintenance` | `services/vendor-artisan-service/tests/integration/asset_service_test.go` | 21.09 | pass |
| `TestAutomaticLateFeesNeedApprovedPolicy` | `archive/individual-owner-service/tests/integration/legal_policy_test.go` | 11.05 | pass |
| `TestBusinessCommercialDealAndLandTransactionApprovedLifecycles` | `archive/business-operations-service/tests/integration/s16_operations_test.go` | 15.05 | pass |
| `TestBusinessDelegatedListingsAndViewings` | `archive/business-operations-service/tests/integration/manager_letting_test.go` | 09.03 | pass |
| `TestBusinessDevelopmentAllocationMilestonesSnagsAndHandover` | `archive/business-operations-service/tests/integration/s16_operations_test.go` | 17.01, 17.03, 17.06, 29.05 | pass |
| `TestBusinessJourneyCorporateBookingSplitFolioAndReporting` | `archive/business-operations-service/tests/integration/journey_crm_test.go` | 19.04, 19.07 | pass |
| `TestBusinessJourneyGroupReservationFragmentationToCheckout` | `archive/business-operations-service/tests/integration/journey_reservation_test.go` | 19.03 | pass |
| `TestBusinessJourneyHotelOperationsExtensionChargesCheckoutNightAudit` | `archive/business-operations-service/tests/integration/journey_pms_test.go` | 19.06 | pass |
| `TestBusinessMarketplaceCheckoutQuoteHoldCollectionAndAutoConfirm` | `archive/business-operations-service/tests/integration/marketplace_checkout_test.go` | 19.01 | pass |
| `TestBusinessPMSAutomaticNoShowConservesAcceptedStockFeesAndUnoccupiedAssignments` | `archive/business-operations-service/tests/integration/pms_arrivals_test.go` | 19.09 | pass |
| `TestBusinessPMSConferenceUsesActualFacilityReservationCapacity` | `archive/business-operations-service/tests/integration/pms_groups_test.go` | 19.03 | pass |
| `TestBusinessWorkOrderQuoteApprovalEvidenceVerificationAndWarrantyRework` | `archive/business-operations-service/tests/integration/s16_operations_test.go` | 21.04 | pass |
| `TestBuyerAsksARemedyForDelay` | `services/property-operations-service/tests/integration/customer_deals_test.go` | 17.07 | pass |
| `TestBuyerFollowsTheBuildAndEscalates` | `services/marketplace-service/tests/integration/market_dealroom_test.go` | 17.01, 17.05, 17.06, 17.07 | pass |
| `TestBuyerReadsWhatTheSellerShares` | `services/property-operations-service/tests/integration/customer_deals_test.go` | E09.03, 16.06, 26.03, 26.06 | pass |
| `TestCallerAllowList` | `services/verification-service/internal/domain/domain_test.go` | E03.01 | pass |
| `TestCapabilityEvidenceCannotActivateProduction` | `services/payment-service/tests/integration/universal_wallets_test.go` | E12.03 | pass |
| `TestCentralizedAdminIsOff` | `services/admin-service/tests/integration/central_test.go` | E03.02 | pass |
| `TestChargeContextMismatches` | `services/payment-service/tests/integration/foundation_test.go` | E12.01, 20.04 | pass |
| `TestChargebackAfterPaidPayoutCreatesRecoverableAndPayable` | `services/payment-service/tests/integration/payout_remedy_test.go` | 20.06 | pass |
| `TestClientSpeaksPinnedCFMeetMessagingContract` | `archive/business-operations-service/internal/integrations/cfmeet/client_test.go` | 23.06 | pass |
| `TestCollidingIdentifiersAreDrawnAgainAndNeverReused` | `services/verification-service/tests/integration/ownesto_test.go` | E04.01, E04.02, AT01, 02.13 | pass |
| `TestCommercialTermsLOIAndLandTerms` | `archive/individual-owner-service/tests/integration/sale_test.go` | 14.06, 15.05 | pass |
| `TestCompanyDealPassesToAColleague` | `services/marketplace-service/tests/integration/market_handovers_test.go` | AT06, 01.04, 14.07, 28.04 | pass |
| `TestCompanyEvidenceScopeAndReplay` | `services/verification-service/tests/integration/company_evidence_test.go` | 02.07, 14.03 | pass |
| `TestCompanyPurchaseKeepsLegalIdentity` | `services/property-operations-service/tests/integration/property_claims_test.go` | E07.03, AT06, 16.09 | pass |
| `TestCompanyVerificationEvidenceDelegation` | `services/property-operations-service/origins/business/verification_evidence_test.go` | 02.07, 14.03 | pass |
| `TestConcurrentMoveInAllowsOneOccupancy` | `archive/individual-owner-service/tests/integration/tenancy_test.go` | 11.04 | pass |
| `TestConcurrentOfferAcceptanceAllowsExactlyOne` | `archive/individual-owner-service/tests/integration/leads_test.go` | 10.09 | pass |
| `TestContestedAmountOnlyAndConcurrentClaimCaps` | `services/payment-service/tests/integration/remedies_test.go` | 11.08 | pass |
| `TestContestedAndRefusedClaims` | `services/property-operations-service/tests/integration/property_claims_test.go` | E07.02, E08.01, E08.02, E08.03, AT06, 16.09 | pass |
| `TestConvertMinorRejectsUnsafeInputs` | `archive/business-operations-service/internal/revenue/fx_test.go` | 20.07 | pass |
| `TestCosmicForgePayAdapter` | `services/payment-service/tests/integration/cosmicforge_pay_test.go` | 20.02 | pass |
| `TestCosmicForgePaySettings` | `services/payment-service/internal/config/config_test.go` | 20.02 | pass |
| `TestCustomerAccessEndsWithTheTenancy` | `services/property-operations-service/tests/integration/customer_access_test.go` | 26.09 | pass |
| `TestCustomerAccountLinks` | `services/marketplace-service/tests/integration/account_links_test.go` | E01.02, E04.03, E06.01, 02.01, 02.17 | pass |
| `TestCustomerAndOwnerTalk` | `services/property-operations-service/tests/integration/customer_relations_test.go` | 23.03 | pass |
| `TestCustomerAsksForFinance` | `services/marketplace-service/tests/integration/market_partners_test.go` | 03.11, 16.03, 29.01, 29.02, 29.03, 29.04, 29.05, 29.06, 29.07, 29.08, 29.09, 32.09 | pass |
| `TestCustomerBuildsSixUnits` | `services/property-operations-service/tests/integration/customer_projects_test.go` | E10.01, AT05 | pass |
| `TestCustomerBuyersRealProcess` | `tests/e2e/customer_purchase_test.go` | E01.03, E03.01, E07.01, E07.02, E07.03, E08.01, E08.02, E08.03, E11.01, E12.01, E15.01, AT06 and 20 more | pass |
| `TestCustomerCompanyLeaseRealProcess` | `tests/e2e/customer_company_lease_test.go` | E01.03, E02.02, E03.01, E11.01, E15.01, AT09, 01.02, 02.07, 04.05, 05.04, 07.05, 14.01 and 12 more | pass |
| `TestCustomerConstructionRealProcess` | `tests/e2e/customer_construction_test.go` | E01.03, E03.01, E07.01, E07.02, E08.01, E08.02, E08.03, E09.01, E09.02, E10.01, E10.02, E11.01 and 26 more | pass |
| `TestCustomerDailyLifeRealProcess` | `tests/e2e/customer_daily_test.go` | 02.20 | not run |
| `TestCustomerIncidentEvidenceAndClaim` | `services/marketplace-service/tests/integration/insurance_test.go` | 30.04, 30.07 | pass |
| `TestCustomerOpensACode` | `services/marketplace-service/tests/integration/market_benefits_test.go` | 09.05, 11.04, 31.01, 31.02, 31.03, 31.04, 31.06 | pass |
| `TestCustomerProtectionRealProcess` | `tests/e2e/customer_protection_test.go` | E03.01, E12.02, E15.01, AT08, AT09, 02.04, 02.10, 02.22, 06.01, 06.03, 06.08, 06.09 and 7 more | pass |
| `TestCustomerReadsWhatTheyPaid` | `services/marketplace-service/tests/integration/market_statement_test.go` | E12.01, 01.03, 03.05, 03.09, 03.10, 11.05, 20.01, 20.03, 20.05, 28.03 | pass |
| `TestCustomerRecordFeedJoinsOwnersAndCompanies` | `services/property-operations-service/tests/integration/market_desk_test.go` | E13.02, 33.01 | pass |
| `TestCustomerRentalRealProcess` | `tests/e2e/customer_rental_test.go` | E01.02, E01.03, E02.01, E02.02, E03.01, E11.01, E12.01, E15.01, AT04, AT07, AT09, 01.01 and 41 more | pass |
| `TestCustomerReviewsWhatTookPlace` | `services/property-operations-service/tests/integration/customer_relations_test.go` | 24.02, 24.03, 24.04 | pass |
| `TestCustomerStayRealProcess` | `tests/e2e/customer_stay_test.go` | E01.03, E03.01, E11.01, E12.01, E15.01, AT07, AT09, 01.02, 01.04, 04.07, 18.01, 18.03 and 15 more | pass |
| `TestCustomerWritesAndReviews` | `services/marketplace-service/tests/integration/market_relations_test.go` | 01.03, 02.04, 08.06, 09.08, 18.09, 19.09, 20.08, 21.06, 23.01, 23.03, 23.06, 24.01 and 4 more | pass |
| `TestCustomersReachProfessionals` | `services/marketplace-service/tests/integration/professional_services_test.go` | 22.01 | pass |
| `TestDVACollectionMatchingExactlyOnceAndRevokedVerification` | `services/payment-service/tests/integration/dva_receipts_test.go` | 20.02 | pass |
| `TestDamageClaimSilenceGoesToReview` | `archive/individual-owner-service/tests/integration/legal_policy_test.go` | 18.08 | pass |
| `TestDecisionsSayWhatTheyRestOn` | `services/verification-service/tests/integration/decision_basis_test.go` | 02.15 | pass |
| `TestDelegatedAccessIssueAndRevoke` | `archive/individual-owner-service/tests/integration/delegated_lifecycle_test.go` | 31.06 | pass |
| `TestDelegatedDataRoomGrantAndRevokeForSaleDueDiligence` | `archive/individual-owner-service/tests/integration/field_records_test.go` | 16.06 | pass |
| `TestDeletionAndRetention` | `services/media-document-service/tests/integration/media_test.go` | 02.03 | pass |
| `TestDeliveryStateMachine` | `services/notification-service/internal/domain/domain_test.go` | 27.07 | pass |
| `TestDependencyOutagesFailClosedRealProcess` | `tests/e2e/dependency_outage_test.go` | AT08 | pass |
| `TestDepositSilenceNeedsApprovedPolicy` | `archive/individual-owner-service/tests/integration/legal_policy_test.go` | 11.08 | pass |
| `TestDepositTypesSegregationClaimsAndPartialAward` | `services/payment-service/tests/integration/remedy_reliability_test.go` | 11.08 | pass |
| `TestDestinationCoolingCanonicalBankAndAvailabilityTruth` | `services/payment-service/tests/integration/payout_remedy_test.go` | 02.05 | pass |
| `TestDisplayCurrencyPolicyFXSnapshotStalenessMismatchAndFiscalReport` | `archive/business-operations-service/tests/integration/migration_currency_closure_test.go` | 20.07 | pass |
| `TestDurableWebhookRecoveryAndReplay` | `services/payment-service/tests/integration/foundation_test.go` | AT07 | pass |
| `TestElectronicSignatureReconciliation` | `archive/individual-owner-service/tests/integration/tenancy_test.go` | 11.03 | pass |
| `TestEmailReceipts` | `services/notification-service/tests/integration/receipts_test.go` | 02.11 | pass |
| `TestEmergencySafetyQuestions` | `services/marketplace-service/tests/integration/service_safety_test.go` | 21.03 | pass |
| `TestEventNamespaceRejectsWildcards` | `archive/business-operations-service/tests/unit/config_test.go` | E13.02 | pass |
| `TestEvidenceValidationCrossServiceCall` | `services/verification-service/tests/integration/verification_test.go` | 02.09 | pass |
| `TestExpiryAndReverify` | `services/verification-service/tests/integration/verification_test.go` | 02.10 | pass |
| `TestFiveApplicationsGiveFiveIdentifiersAndNoLink` | `services/verification-service/tests/integration/ownesto_test.go` | E04.01, AT01, 02.12 | pass |
| `TestGuestAsksTheHotelThroughTheirStay` | `services/marketplace-service/tests/integration/market_stays_test.go` | 18.07, 19.01, 19.05, 19.06, 19.07, 19.08, 19.09, 32.10, 32.11 | pass |
| `TestGuestReadsTheirStayAndAsksTheHotel` | `services/property-operations-service/origins/business/tests/integration/stay_desk_test.go` | 19.05, 19.07, 19.08 | pass |
| `TestHappyPathSynchronousProvider` | `services/verification-service/tests/integration/verification_test.go` | 02.02, 02.09, 02.18 | pass |
| `TestHolderSeesOnlyTheFinancingStatus` | `services/property-operations-service/tests/integration/customer_access_test.go` | 29.06 | pass |
| `TestHotelRoomsAreFoundByTheirNights` | `services/marketplace-service/tests/integration/market_stays_test.go` | 04.01, 04.02, 04.03, 04.07, 05.06, 06.07, 07.07, 18.02, 19.01, 19.02, 19.03, 19.04 and 2 more | pass |
| `TestIPRateLimitAndSuspendedAccounts` | `services/property-manager-service/tests/integration/identity_test.go` | 02.13 | pass |
| `TestInquiriesAndViewings` | `archive/individual-owner-service/tests/integration/leads_test.go` | 09.01, 09.02 | pass |
| `TestInsurerDecidesALateClaim` | `services/marketplace-service/tests/integration/market_partners_test.go` | 30.01, 30.02, 30.03, 30.04, 30.05, 30.06, 30.07, 30.08 | pass |
| `TestJointBuyersAgreeBeforeBuilding` | `services/property-operations-service/tests/integration/customer_projects_test.go` | E10.01 | pass |
| `TestJointPurchaseOfAUnit` | `services/property-operations-service/tests/integration/property_claims_test.go` | 17.04 | pass |
| `TestLinkMessagesAreTrackedHonestly` | `services/verification-service/tests/integration/ownesto_test.go` | E06.02, AT02, SC-J | pass |
| `TestLinkRequestLimitsAndBlocks` | `services/verification-service/tests/integration/ownesto_test.go` | E05.02, E06.01, AT03 | pass |
| `TestLinkingNeedsBothSidesAndTellsBoth` | `services/verification-service/tests/integration/ownesto_test.go` | E05.01, E05.02, E05.03, AT02, 02.12, SC-J | pass |
| `TestListingMediaMarketplaceAccess` | `archive/individual-owner-service/tests/integration/listing_test.go` | 06.04 | pass |
| `TestLiveOperationsCannotBeEnabled` | `services/payment-service/internal/config/config_test.go` | E12.03 | pass |
| `TestLookupsRevealNothing` | `services/verification-service/tests/integration/ownesto_test.go` | E05.01, E06.01, AT03, SC-J | pass |
| `TestMaintenancePlatformQuotesManagerLimitsCompletionAndWarranty` | `archive/individual-owner-service/tests/integration/maintenance_test.go` | 21.04 | pass |
| `TestManagerAccountLinks` | `services/property-manager-service/tests/integration/account_links_test.go` | E06.01 | pass |
| `TestManualReviewAuthorizationAndDecision` | `services/verification-service/tests/integration/verification_test.go` | 02.02, 02.18 | pass |
| `TestMarketAccountClosesOnlyWithoutObligations` | `services/marketplace-service/tests/integration/market_customer_test.go` | E01.03, 02.03, 02.19, 02.23, 02.25, 03.10, 26.01, 26.02, 26.04, 26.07, 28.01, 28.02 and 5 more | pass |
| `TestMarketAcquisitionsNameOnlyKnownPeople` | `services/marketplace-service/tests/integration/market_acquisitions_test.go` | E07.01, 01.05, 16.02 | pass |
| `TestMarketAreaFactsAreSourcedOrUnknown` | `services/marketplace-service/tests/integration/market_places_test.go` | 07.04, 08.01, 08.02, 08.03, 08.04, 08.05, 08.06, 08.07, 08.08, 32.05 | pass |
| `TestMarketCompanyRequestsKeepTheOffer` | `services/marketplace-service/tests/integration/market_customer_test.go` | 01.01, 14.04, 14.05 | pass |
| `TestMarketDiscoveryFindsOwnersAndCompanies` | `services/marketplace-service/tests/integration/market_places_test.go` | E11.02, 02.22, 04.01, 04.02, 04.03, 04.04, 04.05, 04.06, 04.08, 05.01, 05.02, 05.03 and 18 more | pass |
| `TestMarketGroupsShareOnlyWhatTheyShould` | `services/marketplace-service/tests/integration/market_customer_test.go` | AT04, 01.01, 01.02, 01.04, 01.05, 10.03, 12.01, 12.02, 12.03, 12.04, 12.06, 14.02 | pass |
| `TestMarketJointVentureNeedsACompanyThatAsks` | `services/marketplace-service/tests/integration/market_living_test.go` | 15.07 | not run |
| `TestMarketProjectsBindTheCustomer` | `services/marketplace-service/tests/integration/market_projects_test.go` | E10.01, E10.02, 09.09 | pass |
| `TestMarketRentalApplicationIsDraftedAndSubmittedOnce` | `services/marketplace-service/tests/integration/market_customer_test.go` | E13.01, AT04, 03.04, 10.01, 10.02, 10.03, 10.04, 10.05, 12.06 | pass |
| `TestMarketReportsPassOnFraudAndKeepSafety` | `services/marketplace-service/tests/integration/market_customer_test.go` | 02.19, 03.08, 06.09, 09.06, 09.08, 18.07, 19.08, 25.01, 25.02, 25.03 | pass |
| `TestMarketRoommateComesFromTheTenantsGroup` | `services/marketplace-service/tests/integration/market_living_test.go` | 12.05 | not run |
| `TestMarketSavedSearchAlertsAndComparisons` | `services/marketplace-service/tests/integration/market_places_test.go` | 01.03, 02.11, 05.01, 05.03, 05.08, 05.09, 05.10, 06.06, 07.01, 07.02, 07.03, 07.04 and 9 more | pass |
| `TestMarketTransactionsWithAnOwner` | `services/marketplace-service/tests/integration/market_customer_test.go` | E13.01, 01.01, 01.03, 01.06, 02.11, 06.07, 09.01, 09.02, 09.03, 09.05, 09.08, 10.06 and 4 more | pass |
| `TestMarketTrustPassportProvesOnlyWhatWasChecked` | `services/marketplace-service/tests/integration/market_customer_test.go` | E09.03, 02.01, 02.02, 02.07, 02.08, 02.09, 02.15, 02.16, 02.22, 02.23, 03.01, 03.02 and 15 more | pass |
| `TestMarketUtilitiesKeepMetersAndBills` | `services/marketplace-service/tests/integration/market_customer_test.go` | 01.06, 13.01, 13.02, 13.03, 13.04, 13.06, 31.05 | pass |
| `TestMarketplaceAppointmentAlertsAndPaidRecalls` | `services/marketplace-service/tests/integration/appointment_alerts_test.go` | 23.02 | pass |
| `TestMarketplaceContractApproval` | `services/marketplace-service/tests/integration/contract_quotes_test.go` | 21.05 | pass |
| `TestMarketplaceCustomerRentsFromACompany` | `services/property-operations-service/origins/business/tests/integration/market_desk_test.go` | AT04, 11.06 | pass |
| `TestMarketplaceJobClarifications` | `services/marketplace-service/tests/integration/job_clarifications_test.go` | 21.06 | pass |
| `TestMarketplaceJobTriage` | `services/marketplace-service/tests/integration/service_triage_test.go` | 21.01, 21.03 | pass |
| `TestMarketplaceLoad` | `services/marketplace-service/tests/integration/market_load_test.go` | E13.03 | pass |
| `TestMarketplaceOffPlanRace` | `services/property-operations-service/origins/business/tests/integration/market_desk_test.go` | AT07, 04.08, 17.02, 17.04 | pass |
| `TestMarketplaceReservationRaceAndEndedProof` | `services/property-operations-service/origins/business/tests/integration/market_desk_test.go` | AT07, AT08, SC-K | pass |
| `TestMarketplaceResidentMaintenanceIntake` | `services/marketplace-service/tests/integration/resident_visits_test.go` | 21.02 | pass |
| `TestMarketplaceResidentShareConsent` | `services/marketplace-service/tests/integration/resident_share_test.go` | 21.07 | pass |
| `TestMarketplaceServicePricePreview` | `services/marketplace-service/tests/integration/service_preview_test.go` | 21.05 | pass |
| `TestMarketplaceVisitOptionsAndWorkRecord` | `services/marketplace-service/tests/integration/visit_options_test.go` | 21.07 | pass |
| `TestMarksCoverThePicture` | `services/media-document-service/internal/pictures/pictures_test.go` | 26.06 | pass |
| `TestMeasuresFitTheSchema` | `services/admin-service/internal/usecases/measures_test.go` | E13.03 | pass |
| `TestNoticeEffectiveDate` | `archive/individual-owner-service/internal/domain/tenancy_test.go` | 11.07 | pass |
| `TestOccupiedPropertyViewingNeedsOccupantConsent` | `archive/individual-owner-service/tests/integration/leads_test.go` | 09.07 | pass |
| `TestOppositeRequestsBecomeOne` | `services/verification-service/tests/integration/ownesto_test.go` | E05.03 | pass |
| `TestOutboxRelayToJetStreamWithRecoveryAndContracts` | `services/verification-service/tests/integration/events_test.go` | E13.02 | pass |
| `TestOwnerListingProjectionAndCustomerReports` | `services/marketplace-service/tests/integration/owner_listings_test.go` | 06.09 | pass |
| `TestOwnerShortletPaymentRefundRealProcess` | `tests/e2e/owner_shortlet_payment_test.go` | SC-H | pass |
| `TestPMJ07DelegatedListingViewingApplicationRealProcess` | `tests/e2e/pm_listing_journey_test.go` | 09.04, 33.02 | pass |
| `TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess` | `tests/e2e/pm_maintenance_journey_test.go` | 21.04, 33.03 | pass |
| `TestPMJ11LandFitOutProfessionalRealProcess` | `tests/e2e/pm_land_professional_journey_test.go` | 15.04 | pass |
| `TestPMJ18KeyCustodyAccessGrantAndCompromiseRealProcess` | `tests/e2e/pm_access_journey_test.go` | 31.03, 31.04 | pass |
| `TestPMJ20DelegatedCommandsAndRevocationRealProcess` | `tests/e2e/pm_journeys_test.go` | AT04, 33.02, SC-E | pass |
| `TestPS03VerifiedDirectoryAndDiscovery` | `services/professional-services-service/internal/service/engagement_test.go` | 22.02, 22.03 | pass |
| `TestPS04IndependenceAcrossWorkspaces` | `services/professional-services-service/internal/service/engagement_test.go` | 22.06 | pass |
| `TestPS04QuoteConflictMandateLifecycle` | `services/professional-services-service/internal/service/engagement_test.go` | 22.04, 22.06 | pass |
| `TestPS05DataRoomIsolationAndEvidence` | `services/professional-services-service/internal/service/report_test.go` | 22.05 | pass |
| `TestPS06ConveyancingClosingAndNotice` | `services/professional-services-service/internal/service/casework_test.go` | 15.06 | pass |
| `TestPS07TitleChainEncumbranceAndExpiry` | `services/professional-services-service/internal/service/casework_test.go` | 15.06, 16.04, 32.07 | pass |
| `TestPS08ParcelSurveyBoundaryAndEvidence` | `services/professional-services-service/internal/service/casework_test.go` | 15.03, 15.04, 32.07 | pass |
| `TestPS09ValuationTraceabilityAndValidity` | `services/professional-services-service/internal/service/casework_test.go` | 16.04 | pass |
| `TestPS10InspectionDefectAndDanger` | `services/professional-services-service/internal/service/casework_test.go` | 16.04 | pass |
| `TestPS14SignedReportIntegrityAndLifecycle` | `services/professional-services-service/internal/service/report_test.go` | 22.05 | pass |
| `TestPS14WithdrawalReassessmentAndRepresentative` | `services/professional-services-service/internal/service/vocabulary_test.go` | 22.06 | pass |
| `TestPS15CalendarConcurrencyAndVisit` | `services/professional-services-service/internal/service/engagement_test.go` | 09.02 | pass |
| `TestPS16FinancialLifecycleAndIsolation` | `services/professional-services-service/internal/service/finance_test.go` | 22.04 | pass |
| `TestPS17ReputationComplaintsAndRestriction` | `services/professional-services-service/internal/service/quality_test.go` | 22.06 | pass |
| `TestPS25PassportAndPublicationTrustGate` | `services/professional-services-service/internal/service/passport_test.go` | E09.02, 06.08 | pass |
| `TestPS25PublicationProofAndPassportAccess` | `services/property-operations-service/origins/owner/tests/integration/passport_test.go` | E09.02 | pass |
| `TestPS26OffByDefault` | `services/professional-services-service/internal/service/assist_test.go` | E03.02 | pass |
| `TestPS28RemoteAcquisitionToManagement` | `services/professional-services-service/internal/service/timeline_test.go` | 09.09, 15.01 | pass |
| `TestParallelRegistrationGivesOneIdentifier` | `services/verification-service/tests/integration/ownesto_test.go` | E04.02, AT01 | pass |
| `TestPayoutAccountsWithPaymentContract` | `archive/individual-owner-service/tests/integration/property2_test.go` | 02.05 | pass |
| `TestPersonalStayQuoteAndBooking` | `services/marketplace-service/tests/integration/personal_stays_test.go` | 18.03 | pass |
| `TestPlatformSuspension` | `services/marketplace-service/tests/integration/oversight_test.go` | 28.01, 28.06 | pass |
| `TestPrivateHostsAreFoundByTheirNights` | `services/marketplace-service/tests/integration/market_stays_test.go` | 04.02, 04.07, 05.06, 18.01, 18.02, 18.04 | pass |
| `TestProfessionalAccountLinks` | `services/professional-services-service/internal/service/account_links_test.go` | E06.01 | pass |
| `TestProfessionalCustomerJourneyRealProcess` | `tests/e2e/professional_services_test.go` | 22.01, 33.04 | pass |
| `TestProfessionalDirectoryListsOnlyVerifiedListed` | `services/professional-services-service/tests/integration/directory_test.go` | 22.02, 22.03 | pass |
| `TestPropertySaleOffersClosingAndDataRoom` | `archive/individual-owner-service/tests/integration/sale_test.go` | 16.05, 16.07 | pass |
| `TestProviderAccountLinks` | `services/vendor-artisan-service/tests/integration/account_links_test.go` | E06.01 | pass |
| `TestProviderTimeoutUnknownThenReadBack` | `services/verification-service/tests/integration/verification_test.go` | 02.18 | pass |
| `TestProviderWhatsAppConsentAndRetry` | `services/notification-service/tests/integration/provider_activity_test.go` | 23.05, 27.07 | pass |
| `TestPublicationNeedsProvenAuthorityRealProcess` | `tests/e2e/publication_gate_test.go` | E12.02, 17.03 | pass |
| `TestQueueAndDispatchLifecycle` | `services/notification-service/tests/integration/notification_test.go` | 02.11, 23.05 | pass |
| `TestRefundUnknownPartialCapsAndSingleSubmission` | `services/payment-service/tests/integration/remedies_test.go` | 20.06 | pass |
| `TestRentArrearsLateFeesAndWaivers` | `archive/individual-owner-service/tests/integration/tenancy_test.go` | 11.05 | pass |
| `TestRentScheduleMonthlyWithEscalation` | `archive/individual-owner-service/internal/domain/tenancy_test.go` | 20.04 | pass |
| `TestResend` | `services/notification-service/internal/channels/resend_test.go` | 23.05 | pass |
| `TestResidentialLeaseLifecycle` | `archive/individual-owner-service/tests/integration/tenancy_test.go` | 11.01, 11.02, 11.04, 11.06, 12.02, 32.03 | pass |
| `TestResumableDrawing` | `services/media-document-service/tests/integration/parts_test.go` | 27.02 | pass |
| `TestReviewEvidenceAndDelegation` | `services/marketplace-service/tests/integration/reviews_test.go` | 21.08, 24.02 | pass |
| `TestRewardsArePaidOnceForRealEvents` | `services/marketplace-service/tests/integration/market_benefits_test.go` | 24.01, 24.05, 24.06 | pass |
| `TestRoommateIsReplacedWithTheHoldersApproval` | `services/property-operations-service/tests/integration/customer_projects_test.go` | 12.05 | not run |
| `TestSaleDiligenceFindingScope` | `services/property-operations-service/origins/owner/tests/integration/sale_finding_scope_test.go` | 16.04 | pass |
| `TestSalePlatformMilestonesAndCancellation` | `archive/individual-owner-service/tests/integration/sale_test.go` | 16.08 | pass |
| `TestServiceAppointments` | `services/vendor-artisan-service/tests/integration/service_bookings_test.go` | 13.06 | pass |
| `TestServiceChargeClosure` | `services/property-operations-service/origins/owner/tests/integration/service_charge_test.go` | 13.05 | pass |
| `TestServiceWarrantyEvidenceAndResponse` | `services/marketplace-service/tests/integration/service_warranties_test.go` | 21.08 | pass |
| `TestSettingsAndHelp` | `services/marketplace-service/tests/integration/market_benefits_test.go` | 02.24, 03.02, 03.09, 23.04, 23.05, 27.01, 27.03, 27.04, 27.05, 27.06, 27.07 | pass |
| `TestShortLetSeasonWeekendLongStay` | `archive/individual-owner-service/internal/domain/pricing_test.go` | 18.03 | pass |
| `TestShortletBookingRaceApprovalStayAndDamageClaim` | `archive/individual-owner-service/tests/integration/shortlet_test.go` | 18.04, 18.08 | pass |
| `TestShortletExpectedPriceBeforeReservation` | `services/property-operations-service/origins/owner/tests/integration/shortlet_price_test.go` | 18.03 | pass |
| `TestShortletExtensionRacesNewBooking` | `archive/individual-owner-service/tests/integration/shortlet_extension_test.go` | 18.06 | pass |
| `TestShortletPropertyClockAndAccessWindow` | `archive/individual-owner-service/tests/integration/shortlet_test.go` | 18.05 | pass |
| `TestShortletRefundsAndOverrides` | `archive/individual-owner-service/internal/domain/tenancy_test.go` | 18.06 | pass |
| `TestShortletStayExtensionPlatformPayment` | `archive/individual-owner-service/tests/integration/shortlet_extension_test.go` | 18.06 | pass |
| `TestSigningOutEndsOneDeviceOrAll` | `shared/go/domainkit/account_sessions_test.go` | 02.20, 26.05 | not run |
| `TestSmallAndMarkedCopies` | `services/media-document-service/tests/integration/copies_test.go` | 26.06, 27.02 | pass |
| `TestSmallCopies` | `services/media-document-service/internal/pictures/pictures_test.go` | 06.04 | pass |
| `TestSmartAccessGrantsLifecycle` | `archive/individual-owner-service/tests/integration/partners_test.go` | 31.01, 31.02 | pass |
| `TestSmartAccessUnknownOutcomeRecoveryAndFencing` | `archive/individual-owner-service/tests/integration/partners_test.go` | 31.02 | pass |
| `TestSomebodyKnowsAboutAVisit` | `services/marketplace-service/tests/integration/market_dealroom_test.go` | 02.24, 03.09, 09.06, 25.02 | pass |
| `TestStepUpConfirmsAnOlderSession` | `services/marketplace-service/tests/integration/account_links_test.go` | 02.06, 02.21 | pass |
| `TestSuspensionReportReviewAndClosure` | `services/verification-service/tests/integration/ownesto_test.go` | E04.03, E05.03, E13.03, AT03 | pass |
| `TestTermii` | `services/notification-service/internal/channels/termii_test.go` | 23.05 | pass |
| `TestTimelyWorkmanshipClaim` | `services/vendor-artisan-service/tests/integration/asset_service_test.go` | 21.08, SC-I | pass |
| `TestUnitsParcelsAssetsMediaAndImports` | `archive/individual-owner-service/tests/integration/property_test.go` | 27.04 | pass |
| `TestUnusedRecoveryEvidenceIsRemoved` | `services/media-document-service/tests/integration/media_test.go` | 02.03 | pass |
| `TestUtilitiesAndServiceCharges` | `archive/individual-owner-service/tests/integration/tenancy_test.go` | 13.01, 13.04, 13.05 | pass |
| `TestVendorArtisanPublicRouteCompatibility` | `tests/e2e/vendor_artisan_compatibility_test.go` | SC-I | pass |
| `TestVendorEmergencyAndRecurringRealProcess` | `tests/e2e/vendor_emergency_test.go` | SC-I | pass |
