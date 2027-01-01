# Corrections

Every fault below was found by calling the operation through the real gateway, by the load test or
by comparing contract and behaviour. Each has a test that fails without the correction. The
journeys run the real services; they end in `RealProcess`.

| | What was wrong | Why | Corrected in | Test |
|---|---|---|---|---|
| 1 | Binding professional steps (award, sign, pay) went through with an old sign-in, although the contract asked for a fresh one | The route table did not pass the demand on | professional-services | `TestProfessionalClientTenderRealProcess` |
| 2 | `GET /professional-services/client/my-data/{section}` was always refused | The client accepted small letters only, the sections are in capitals | shared client | `TestProfessionalClientMattersRealProcess`, client test |
| 3 | A holder could not give a customer access or a file with the number their workspace shows | Only the number of the origin was understood | property-operations | `TestCustomerConstructionRealProcess` |
| 4 | The customer's own lists of conversations and passes were always empty | An absent property was compared as a number of zeros instead of `NULL` | property-operations | `TestCustomerDailyLifeRealProcess`, relations and access tests |
| 5 | Empty lists were sometimes written as `null` | Go writes an unset list so | shared `apischema/filled.go` | `TestFilledWritesEmptyListsAsLists` |
| 6 | A customer could not cancel a held or confirmed hotel booking | The Marketplace connection was never given `RESERVATION_CHANGE` | marketplace | `TestCustomerStayRealProcess` |
| 7 | A scheduled payment of visits needed a number that nobody told the customer | The pool was asked for and not offered | marketplace | `TestScheduledPeriodConsent`, `TestVendorEmergencyAndRecurringRealProcess` |
| 8 | Accepting an agreement whose term is over gave `500` | The rule of the database was not translated | property-operations (owner); now `409 AGREEMENT_ENDED` | owner agreement tests |
| 9 | The owner contract differed from the routes | Earlier changes were not written into it | contracts | Contracts workflow |
| 10 | A second booking of the same place within a minute was refused | Both had the same version of the guest's details | marketplace | `TestCrossServiceCertificationFlows` |
| 11 | The refund of a project payment showed the customer how the money was divided, the fees and the approval behind it | The internal record was passed on whole | marketplace, type `ProjectRefund` | `TestCustomerConstructionRealProcess` |
| 12 | A scheduled payment never told Payment that the customer was checked, and always failed | The statement was missing from the request | marketplace, payment; without a check `IDENTITY_CHECK_REQUIRED` | `TestVendorEmergencyAndRecurringRealProcess`, period wallet tests |
| 13 | Signing out on one device ended every session, and nobody could see or end the others | One action for both | shared accounts (Marketplace, Admin) | `TestSigningOutEndsOneDeviceOrAll`, `TestCustomerDailyLifeRealProcess` |
| 14 | 313 answers were undescribed or said nothing about what is always there | The generator had no place for it | contracts, shared `AnswerSchema` | `TestAnswerSaysWhatIsAlwaysThere`, `exercised.py --check` |
| 15 | No word to the customer when somebody signs in on a new device | Built only for owners and companies | shared accounts; an email names the kind of device | `TestANewDeviceIsAnnounced` |
| 16 | `GET /properties/{id}/similar` read every place of the city; 6 s at 100,001 places | The price distance was worked out for each | marketplace, `00032_similar_places.sql` | `TestMarketplaceLoad` |
| 17 | Answers about categories, similar places, price history, comparisons and areas did not fit their description | The description was written by hand | marketplace, types in `shapes.go` | `exercised.py --check` |
| 18 | Replacing a roommate (requirement 12.05) was marked as done on the strength of household groups; asking the owner, the addendum and who takes over what did not exist | The map cited a test of something else | property-operations `occupancy.go`, `00017_occupancy_changes.sql`; marketplace `/occupancy-changes` | `TestRoommateIsReplacedWithTheHoldersApproval`, `TestMarketRoommateComesFromTheTenantsGroup`, `TestCustomerRentalRealProcess` |
| 19 | Interest in a joint venture (requirement 15.07) was marked as done; only the flag of the offer could be read | As above | property-operations (company desk), marketplace `/joint-ventures` | `TestMarketJointVentureNeedsACompanyThatAsks`, `TestCustomerCompanyLeaseRealProcess` |
| 20 | A plan of repeated deliveries that is not the caller's answered `409`, and so did a failing database | Every error became "reload the checkout" | marketplace; now `404 GOODS_SCHEDULE_NOT_FOUND` | `TestVendorAftercareRealProcess`, goods schedule test |
| 21 | No company could publish land. Activating a parcel made its checked authority old | Only a property took its check along into the next version | property-operations, `inventory_changes.go` | `TestCompanyOffersLandAndHearsOfAPartner`, `TestCustomerCompanyLeaseRealProcess` |
| 22 | Asking for the legal review of a parcel gave `500` | The record was written into the history of properties, which land does not have | property-operations, `market_reviews.go` | `TestCompanyOffersLandAndHearsOfAPartner` |
| 23 | A step that was refused once stayed refused: after a wrong discount code, or an installation review asked for before the installer lost the approval, every later attempt received the stored first refusal | Marketplace sent these steps to the vendor service under one fixed key; that service repeats its answer to a key, refusals too | marketplace, `customer/commitments.go` (`settle`), shared HTTP client (`Replayed`): a stored success still counts for ever, a stored refusal is judged anew. Two steps: the quote of a checkout and the installation review. A refused hold stays refused on purpose; a fresh quote is the way on (`TestCombinedCheckoutRealProcess`) | `TestEarlierRefusalIsJudgedAgain`, `TestVendorAftercareRealProcess` |
| 24 | The Ownesto web application could not show invoices without tax | Caused by this work itself: while the contract was made exact, an empty `tax_code` was left out of the answer; the application needs the field on every line. The browser test found it before anything was certified | professional-services, `finance/finance.go`: the field is always sent again | `TestPS16FinancialLifecycleAndIsolation`, `TestOwnestoBrowserRegistrationRealProcess` |
| 25 | The contract of the Property Manager application was behind the professional contract it takes its answers from, and taking everything over would have changed the types of that application | It copies these answers; the source now names every field that is always there | property-manager, `apidoc/responses.go`: it takes over the corrected formats and still promises only the fields somebody must fill in. The generated code of the application is unchanged | `TestGeneratedFilesAreCurrent` |
| 26 | The evidence tool, which the release to production relies on, refused every newer commit | It accepts an exact list of test files and of test-only checks; the call logs and the isolation test of the insurer double were not on it | `scripts/ci/provider_candidate.py`: both are named, and each is required | `scripts/ci/test_provider_evidence.py` |
| 27 | A test of the manager could fail between 23:00 and 24:00 UTC | It is already tomorrow in Lagos then: rent of today goes from due to overdue at once, and the test read the owner and the manager one after the other. The services were right | `pm_tenancy_journey_test.go`: the owner record must not have moved while the manager read it; every field is still compared | `TestPMJ08TenancyAgreementNoticeMoveOutRealProcess` |

Requirement 02.20 (sign out one device or all, warnings of new devices) was claimed in the same way;
rows 13 and 15 are its implementation.

## Left as they are, on purpose

- An insurer's answer to finished work (`/insurance/claims/{id}/work-response`) works only with an
  insurer. The test uses a labelled double that exists in test builds alone
  (`TestCarrierFixtureIsolationOfInsurer`).
- One code a minute and three in a quarter of an hour: the journeys wait for it. The rule was not
  loosened.
- A warranty passes to another person only when the seller allowed it for the product.

## To do when it is deployed

Connections between Marketplace and hotels that exist already have to be validated once more, so that
they receive `RESERVATION_CHANGE` ([26](26-STAGING-DEPLOYMENT-RUNBOOK.md)).
