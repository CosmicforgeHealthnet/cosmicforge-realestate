# Between the services, tested again

All journeys start the eleven programs as they are built for production, PostgreSQL 16, Redis, NATS
and the gateway. Outside providers are labelled doubles; none of our own services is.

## Customer journeys

| Journey | Test |
|---|---|
| Sign in without a password, refresh, sign out of one or all devices, lost device, refused codes | `TestCustomerDailyLifeRealProcess`, `TestAccountRecoveryAcrossServices` |
| Ownesto ID: one each in five applications, none twice under parallel registration | `TestFiveApplicationsGiveFiveIdentifiersAndNoLink`, `TestParallelRegistrationGivesOneIdentifier` |
| Linking in both directions by ID, email and telephone; refuse, cancel, report, block, restore, revoke; a link gives no ownership or membership | `TestAccountLinksAcrossServices` |
| Find, save, compare; a place whose proof ends disappears; fraud report and protection | `TestCustomerProtectionRealProcess`, `TestCustomerDailyLifeRealProcess` |
| View, apply, sign, pay rent with the customer's own confirmation, live, replace a roommate, leave, deposit | `TestCustomerRentalRealProcess` |
| A company leases, a colleague takes over; company land published, offer made, joint venture proposed | `TestCustomerCompanyLeaseRealProcess` |
| Buy land, architect, permit, contractor, milestones, materials, defects, refund, six flats, the later link, manager appointed and dismissed | `TestCustomerConstructionRealProcess` |
| Joint buyers and a company buy | `TestCustomerBuyersRealProcess` |
| Hotel: race for the last room, change, cancel, refund | `TestCustomerStayRealProcess`, `TestPMJ14BusinessHotelOperationsRealProcess` |
| Private short stay with refund | `TestOwnerShortletPaymentRefundRealProcess` |
| Professionals: request, tender, award, questions, report, complaint, review, handover | `TestProfessionalClientMattersRealProcess`, `TestProfessionalClientTenderRealProcess`, `TestProfessionalCustomerJourneyRealProcess` |
| Goods: cart, pickup, delivery, returns, warranty, recall, handover, made to order, equipment hire | `TestVendorArtisanPublicRouteCompatibility`, `TestVendorAftercareRealProcess`, `TestVendorHireRecoveryRealProcess`, `TestVendorRentalAndVerifiedReviewRealProcess` |
| Work at home: emergency, several visits, insurance, a resident's share | `TestVendorEmergencyAndRecurringRealProcess`, `TestVendorCleaningAgencyRealProcess`, `TestVendorResidentVisitRealProcess` |
| One checkout for goods and work | `TestCombinedCheckoutRealProcess` |

Scenarios A to P and AT01 to AT09 with their tests and results: [21](21-END-TO-END-JOURNEYS.md).

## When something breaks in between

| Case | What is proved | Test |
|---|---|---|
| Verification, Media or Notification is away | An honest refusal, nobody becomes verified, the same command finishes later once | `TestDependencyOutagesFailClosedRealProcess` |
| Any owner of data is away | Every list of the customer still opens | `TestEveryReadSurvivesMissingServices` |
| The broker stops, a worker restarts, an event comes twice, late, forged or broken | One effect, older news never win, nothing is blocked | `TestPMJ22EventResilienceAndWorkerRestartRealProcess`, `TestOwnerListingsOverRealJetStream`, `TestMarketplaceProviderRefreshBroker` |
| The answer of Payment is lost | The same payment is read back, none is made twice | `TestCommerceReconcilesLostResponse`, `TestCommerceRecoveryBeforeSend`, `TestProviderReplayRealProcess` |
| The payment notice comes twice or never | One receipt; the provider is asked | `TestCrossServiceCertificationFlows`, `TestOpenedPageIsAskedAboutWithoutANotice` |
| Two want the last one | One hold | `TestCrossServiceTenantIsolationAndConcurrentInventory` |
| The handover of a place stops halfway | It continues or asks a person | `TestCustomerConstructionRealProcess` |

## The refund of a project payment

`TestCustomerConstructionRealProcess` follows `GET
/projects/{id}/charges/{charge_id}/refunds/{refund_id}` from the decided case, over the consent of two
people in Payment, to the answer of the provider double:

| Step | The customer reads |
|---|---|
| Half of the payment is to go back | `RESERVED`, in the currency of the payment, nothing returned yet |
| More than was decided | Refused by Payment |
| Sent to the provider | Still nothing returned |
| The provider confirms, twice | `CONFIRMED_REFUNDED`, counted once |
| The provider refuses the next part | Not returned; the first half stays as it is |
| Another customer, or a number that does not exist | `404` |

Approvers, wallets, provider references and how the money was divided are not in the answer. No
real money moved.

## Limits that are meant so

- Who takes over a company's deal starts a new conversation with the seller. The old one
  belongs to the colleague who wrote it; the record, its files and its decisions pass on. Checked in
  `TestCompanyDealPassesToAColleague`.
- Rent is never taken without the customer.
