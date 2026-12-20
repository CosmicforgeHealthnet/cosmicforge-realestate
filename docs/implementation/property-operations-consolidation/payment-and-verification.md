# PO-09 · Financial, verification and private record boundaries

## Origin map

Property Operations can host both sets of handlers in one process. Its transport identity alone grants no financial or verification authority. The caller on the wire remains the original service. Each audience verifies that source's own key and applies its own policy.

| Source | Signed caller | Actor domain | Stable reference and scope |
| --- | --- | --- | --- |
| `OWNER` in `po_owner` | `individual-owner-service` | `individual-owner` | Original account UUID, personal legal party, ownership or co-ownership role and property authority |
| `BUSINESS` in `po_business` | `business-operations-service` | `business-operations` | Original organisation UUID for the company party, independently delegated staff account UUID and organisation, current approval and capacity |
| Canonical workspace in `property_operations` | `property-operations-service` | `property-operations` | Session, source selection and workspace validation only for these counterparts. No implicit grant, wallet, attestation, financial policy or recipient |

The [origin loader](../../../services/property-operations-service/internal/app/origins.go) takes independent `PROPERTY_OPERATIONS_OWNER_` and `PROPERTY_OPERATIONS_BUSINESS_` settings. Database selection comes from the host. Delegation comes from the verified request context. No caller-supplied actor or organisation header can serve as migration evidence. Service-only background reads retain their original principal. Do not promote a service read to a user command.

## Payment reconciliation

Payment owns the financial identities and ledger. [Core](../../../services/payment-service/internal/core/core.go) looks up an account binding by the pair of domain and source UUID. New personal and corporate legal party references use `individual-owner:<account UUID>` and `business-operations:<organisation UUID>`. Retain existing reference values exactly, including earlier evidence-backed links. Only Verification can request an account link. A registered company member has no general right to read an owner's wallet.

1. For each originating record retain its domain, actor and legal party, business reference, original operation and idempotency key, wallet and identity IDs, and currency. Resolve the original IDs through signed Payment readback. A workspace alias never replaces the payer or beneficiary.
2. Compare the accepted quote, original policy and version, payer and beneficiary authority, consent and approval digests, component amounts, allocation and hold IDs and remaining obligations. Preserve the existing rate, schedule, release conditions, remedy and deposit terms. Admin and Payment independently reject the host as an evidence authority. Payment also rejects the host as a transfer source.
3. Reconcile postings, outstanding reserves, released, deposited, collected and refunded totals by currency, legal entity and party. Compare provider references and settlement status through Payment. Read existing pending or ambiguous results before any retry. Keep completed captures, payouts and refunds final. Neither the host nor the importer posts money or resubmits an operation.
4. Stop on any missing or conflicting binding, policy, balance or provider result. Resolve with the original issuer and retain that evidence. An absent readback cannot authorize a replacement wallet, charge or settlement.

## Verification and private records

The [Verification policy](../../../services/verification-service/internal/http/router.go) retains separate caller capabilities. Internal requests carrying a canonical delegated actor are denied before claiming or replaying a command. Both sources can request identity checks on their own users and property authority checks on their own properties. Business KYB and operating capacity concern the business subject. An identity check cannot establish title, representative authority or capacity. Preserve requester, typed subject, case ID, decision, evidence references, provider outcome, timestamps, expiry and renewal chain. Case readback checks requester or subject domain, with separate Admin review. [Financial attestation](../../../services/verification-service/internal/usecases/attestations.go) additionally requires the requesting origin and a current verified identity or business case. Source systems must still bind the requested financial identity and payout reference to the legal party.

The [Owner projection](../../../services/property-operations-service/origins/owner/internal/usecases/verification.go) looks up the original case ID and checks verification type, subject domain, type and UUID against its link before applying an event or readback. The [Business KYB projection](../../../services/property-operations-service/origins/business/internal/organisation/verification.go) requires a Business subject for the exact organisation, rejects a different linked case, and compares provider time and expiry. The [capacity client](../../../services/property-operations-service/origins/business/internal/integrations/verification/client.go) also compares the capacity-specific caller reference. Neither projection issues a replacement decision during import.

Media and Notification retain the existing seven owner and recipient domains. Canonical actors cannot create private uploads, receive explicit private actor grants or use canonical push endpoints. The host cannot receive a service grant. Failed replacement of an existing media policy must preserve the prior grants. A future canonical grant or recipient requires a checked mapping, expiry and revocation semantics, storage support and counterpart tests. Changing the runtime manifest cannot enable it.

The seven focused Media integrations passed against disposable PostgreSQL in 4.062 seconds. They exercised source-specific access, signed upload and scan, policy revocation and audit history. Two case holds independently prevented deletion. A foreign source could neither place nor release a hold, and deleting the evidence became eligible only after the owner released both holds. The raw local log SHA-256 is `e5bd68ebc373f676259cc759f57ed21d4658e0b0eb87f087a47444f7bdeba5e4`.

### Evidence that remains necessary

Verification reads protected Media metadata with its existing service authority. Business KYB and operating capacity attachments and submissions now require a Business service signature with the exact company and authenticated account before command replay. Media must match the requested ID, its protected classification and the original Business owner domain. A user-owned file must belong to that signed account. A company-owned file must belong to the case's company. Submission rechecks every attached file, including files on an older draft.

Ten focused Verification tests passed on disposable PostgreSQL, including two distinct company cases, a different same-company uploader, company-owned evidence, legacy draft rechecks and deliberate replay attempts with the wrong company. The original property-evidence test still passes. The retained Business client's signed outgoing attachment and submission also passed. Raw log SHA-256 values are `10d7ce9c15086fd3db6806f455a4f154f6eb1a533b6b29093c96b549bf97c2b0` for Verification and `a3130dd304eeee159cf6adc648f657a22f2848195b5979fbef27696e24f1db16` for the Business client.

The Business title attachment and submission also require the signed company recorded when the property case was created. A Property-owned deed must belong to the exact property. A legacy service-created case with no company recorded can still use a deed that belongs to the exact property. It cannot authorize use of an account-owned or company-owned file. The focused run passed 11 tests in 8.096 seconds, including exact title, sibling property, wrong company, wrong account, cross-company replay and retained service-created property evidence. Raw log SHA-256 `6aa843421b9d172087c2b4fdb595e951a3362950561a34c2f4c1e3f3b2110dc9`. The subsequent full Verification module run passed 36 top-level cases in four test-bearing packages with zero failures or skips. Raw JSONL SHA-256 `2ac314e3df2b0ea722dd875ee65ba0dc1653b6d249819468f634c29b21bf2083`. The complete representative change, provider renewals and legal restriction journey remains open.

## Source comparison

On 20 December 2026 a local comparison of the files below matched each retained origin to its pre-consolidation counterpart after normalizing line endings and the Go package import prefix. This is a source comparison only. Re-run the counterpart tests on the final candidate revision.

| Origin compared against | Files under `internal/` |
| --- | --- |
| `services/individual-owner-service` | `usecases/verification.go`, `integrations/verification/client.go`, `integrations/payment/wallet.go` |
| `services/business-operations-service` | `integrations/verification/client.go`, `integrations/payment/client.go`, `organisation/verification.go`, `http/organisation.go`, `http/capacities.go`, `http/inventory_references.go` |

## Evidence scope

The local process snapshot uses synthetic records and test-only keys. Signed HTTP requests check service identity within the fixture. The local run record is unsigned, has no deployment provenance and does not attest the final commit. The process binaries were compiled before the additional internal Verification delegation guard. The coordinated Windows rehearsal used PostgreSQL 18, JetStream, Redis and provider doubles. `TestCrossPlatformBootsEveryOwningService` passed in 23.01 seconds and `TestVendorArtisanPublicRouteCompatibility` passed in 765.67 seconds. The corrected Manager fault-injection fixture used one shared proxy URL and passed in 79.28 seconds. It verified restoration by signed readback after restart and one confirmed refund against the original instrument. Final CI must run against the exact release revision and bind its process results and candidate artifacts to that revision.

## Fixture coverage

On 20 December 2026 from 05:45 to 05:47 CET, 34 top-level Go tests passed with no skips on a Windows working copy. These focused runs used `go test -count=1 -v`, one compiler, required integration tests and a private PostgreSQL 18 cluster. Race instrumentation was off. The cluster stopped after verification.

| Test target | Passed | Reported package time |
| --- | ---: | ---: |
| Admin use cases | 1 | 0.215 s |
| Notification integration | 2 | 1.067 s |
| Media integration | 5 | 2.967 s |
| Verification integration | 8 | 4.366 s |
| Payment integration | 14 | 13.759 s |
| Owner payment adapter | 1 | 0.426 s |
| Business payment adapter | 1 | 0.147 s |
| Business verification adapter | 2 | 0.192 s |

The auxiliary result counter initially included the five nested Payment schedule cases. The Go package passed in that run. Recounting only top-level tests and repeating the Payment package confirmed all 14 passed in 14.402 seconds.

The following tests exercise the boundaries using temporary databases, signed loopback HTTP or controlled provider doubles. Service-level checks cannot establish migrated ledger balance equality or certify a cutover.

| Boundary | Focused tests |
| --- | --- |
| Origin adapters | `TestWalletRegistrationSignedHTTPAdapter`, `TestExistingPaymentHTTPContractRequiresIdentityAndPropagatesContext`, `TestAuthenticatedBusinessContract`, `TestCapacityAssertionBinding` |
| Payment caller, account and policy | `TestPropertyOriginWalletAuthority`, `TestPropertyOriginWalletCollision`, `TestOwnerSourceAuthorityReadContract`, `TestPropertyHostHasNoFinancialPolicyEntitlement`, `TestVerifiedPayoutReferenceReadEligibility`, `TestPolicyEffectiveDeactivationAndRentFixedSchedules`, `TestRemedyPolicyEvidenceAndDecisionAuthority`, Admin `TestPropertyOriginEvidenceServices` |
| Personal and company purchases | `TestIndividualSupplyInvoice`, `TestBusinessSupplyInvoice`, `TestBusinessRentalInvoice`, `TestBusinessWholesaleInvoice` |
| Unknown outcomes and recovery | `TestRoutingAndUnknownOutcomeNeverRecharges`, `TestLifecyclePayoutUnknownReservationReadbackAndRace`, `TestRefundUnknownPartialCapsAndSingleSubmission` |
| Verification | `TestPropertyOriginCaseIsolation`, `TestVerificationRejectsHostDelegationBeforeIdempotency`, `TestCallerAllowList`, `TestEvidenceValidationCrossServiceCall`, `TestFinancialAttestationFollowsTheVerification`, `TestExpiryAndReverify`, `TestPublicEndpointsOnlyViaGatewayForOwnSubject`, `TestOperatingCapacityTypeBoundToCapacityCode` |
| Private records | `TestPropertyOriginMediaIsolation`, `TestAccessPolicyChange`, `TestAccessControl`, `TestCaseEvidenceAccess`, `TestPublicUploadViaGateway`, `TestPropertyOriginRecipientIsolation`, `TestRecipientIsolationAndCallerPolicy` |

## Canonical import readback

The signed staff rehearsal reproduced HTTP 503 at the canonical workspace import. The local Verification API returned 403 because its original-origin endpoint received a canonical actor. Workspace and property import now sign the read with the source account and organisation derived from the verified origin session. The source case must still match the exact subject and evidence before the import transaction rechecks the local binding. Verification's original caller and domain checks remain active.

`TestVerifiedCaseReaderSignsExactOriginActor` passed both source cases. It verified the outgoing signature, exact source actor and organisation, request correlation and the case path, and rejected invalid source organisation shapes. Log SHA-256 `eedfcbece1df2e434d9a71fff8e97ca0c4718d40168092f343007d9e7d5b3feb`.

## Admin Business organisation scope

The current Admin PostgreSQL integration package passed nine top-level tests and one nested case in 7.166 seconds with no skips. Signed Business case submissions and appeal idempotency use the exact organisation. The same organisation can read its case and replay its request. A second organisation cannot retrieve that receipt, reuse its source reference, appeal the case or withdraw it with an event. The package also covers original maker-checker enforcement, separate Property Manager review and voluntary company review. Older Business cases without a stored organisation require independent review before source readback. The original reviewer keeps access to the case record. Raw log SHA-256 `94aa2feabcf96ab9bb72ca3bbc5792111e16181ae5d53816f65673a713370c9f`.

The populated migration rehearsal preserved the exact existing high-risk case across migration 14 to 15. An empty downgrade passed. PostgreSQL refused a downgrade containing a company review and retained both rows. Raw log SHA-256 `3a8f718e3d51a379cd242e505c51fffd1f8445ebd029d4b97cfcc27409d6a124`.
