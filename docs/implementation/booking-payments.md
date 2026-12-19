# Direct Artisan visit payments

This path covers a Marketplace customer paying for an accepted visit. It uses the existing Provider identity, eligibility and step-up controls. No live policy, processor, settlement rail or provider account is enabled by these changes.

## Preparing an obligation

Provider `POST /artisan/bookings/{id}/earnings` takes the version of the completed booking. Only the workspace owner with a recently verified session may prepare earnings. The selected accepted report must match the booking version, digest, buyer and Marketplace actor. Mixed orders, project and managed requests have independent authority and cannot be billed here. A recurring contract requires a new completed visit and explicit customer payment for each date.

Provider derives the price from the accepted service or quote and approved changes. Fixed-price work and approved additions use labour. Quoted material and call-out amounts have separate components. Equipment, transport and discounts lack an unambiguous mapping in this policy and fail closed. Provider registers a bounded verified ARTISAN or SERVICE_COMPANY authority and snapshots the visit, proof, wallet and agreement references. There is at most one active payment per visit. There is no customer debit in this step.

The owner can read `GET /artisan/bookings/{id}/payment`. Only a signed Marketplace caller acting for the original customer can read or authorize the matching internal `/vendor-artisan/bookings/{id}/payment`. Payment checks the delegated account when Marketplace queries the backing. The Provider worker uses its signed service identity and checks the exact payer, booking, authority, terms and amounts.

## Visit, period, staffing and trade terms

Migration 174 preserves the model on new payment attempts. Existing attempts keep their original interpretation and digest. Provider derives the model from the approved version, accepted report and linked contract. Customers and staff cannot select a cheaper policy family.

| Obligation | Payment family | Contract | Main component | Evidence condition alongside acceptance |
|---|---|---|---|---|
| Individual visit | `ARTISAN_SERVICE` | `VISIT` | `LABOUR` | `COMPLETION` |
| One accepted recurring occurrence | `ARTISAN_RECURRING` | `SERVICE_PERIOD` | `LABOUR` | `SERVICE_PERIOD` |
| Standalone staffing with explicit headcount | `ARTISAN_MANPOWER` | `STAFFED_SHIFT` | `MANPOWER` | `ATTENDANCE` |
| Accepted trade milestone | `ARTISAN_TRADE` | `TRADE_MILESTONE` | `MILESTONE` | `MILESTONE` |

All four use product `SERVICE` and schedule `ONE_TIME`. The purchase covers one accepted occurrence. There is no standing authorization to charge the next appointment. For an explicit headcount, every distinct assigned worker must have an attendance interval on the relevant shift before the company may prepare earnings. A recurring staffing contract also requires these records and uses the period policy. A legacy crew size alone continues to describe capacity. It does not reclassify a trade service as a staffing contract. Materials are supported by visit, period and trade policies. A separate call-out applies only to individual visits. The staffing price covers labour only. Company payment does not automatically settle worker compensation.

Migration 186 scopes one milestone to one direct Marketplace trade quote. Include `milestone` and a nonempty `steps` list on a quote-only service. Only labour and itemized materials qualify. The customer selects the exact quote, reviews any later addition separately, and accepts a completed report for those steps. The payment agreement binds the quote digest, milestone and report. The invoice schedule retains the selected quote, its checklist and acceptance. A different milestone needs its own approved scope. A milestone cannot be attached to a staffed shift, an emergency call-out, a managed order or a Professional project. Those approvals remain separate.

The authorized owner can preview fees on an unexpired `READY` payment with `GET /finance/fee-preview`. Pass the payment ID as `preview_id` and the applicable `ARTISAN_RECURRING`, `ARTISAN_MANPOWER` or `ARTISAN_TRADE` family as `kind`. An unexpired proposed milestone quote can also be previewed as `ARTISAN_TRADE` using the quote ID. An incompatible family, another workspace or a pending payment is rejected. Each preview is advisory and payment authorization repeats the authoritative policy checks.

## Customer steps

1. `GET /service-bookings/{id}/payment` returns an expiring review. Marketplace resolves an active NGN policy for the exact service model above. Each included component requires a payer tax rule, including an explicit zero rate. Beneficiary fees reduce the corresponding earning.
2. `POST /service-bookings/{id}/payment` takes `payment_id`, `amount_minor`, `terms_digest` and `authorize=true`. Marketplace recalculates terms, ensures the signed buyer wallet, locks the exact quote, and requires Provider to record consent against the Payment readback before creating an intent. Retries reuse stable Payment keys.
3. `POST /service-bookings/{id}/payment/status` reads Payment and can finish allocation after a verified charge. A verified charge alone cannot mark the job funded. The settlement and allocation readback must match. A safe checkout URL is returned only for the matching pending intent.
4. `POST /service-bookings/{id}/payment/release` requires an explicit authorization for the same payment, amount and digest. Marketplace submits the accepted report and agreement against each policy-required completion, period, attendance, milestone or acceptance condition. Payment checks evidence authority, amount, holds and state. A replay skips already released lines.
5. The owner uses the authority-specific finance wallet and payout request routes described in [commercial invoices](invoices.md). Payment verifies the destination, approval, role, identity and available line before disbursement.

## Scheduling one accepted service period

The buyer may choose `POST /service-bookings/{id}/payment/schedule` for a completed and accepted `ARTISAN_RECURRING` visit. Supply `payment_id`, `terms_digest`, `amount_minor` and `authorize` set to true from the same visit approval. Also choose the buyer's funded `pool_id`, `currency` set to NGN, `deduct_at` and `expires_at`. Both times must be in the future, in order, and inside the accepted quote window.

Marketplace obtains an authenticated buyer wallet, locks the exact service quote and registers consent against the original Provider obligation. Payment records the instruction by quote and buyer. Once scheduled, a new hosted payment or immediate wallet spend against that quote is rejected. `GET /service-period-payments/{payment_id}` reads the instruction. `POST /service-period-payments/{payment_id}/cancel` with the original `booking_id` cancels an unprocessed approval. A cancellation leaves the underlying payment obligation intact.

The Payment worker checks the source, wallet ownership, available funds, effective policy and remedy rules, verification, assigned beneficiary and service components before debiting. A single transaction records the wallet debit, funded protected allocation and terminal receipt. If eligibility has been withdrawn or the balance no longer covers the full amount, no funds move. Worker outages never extend the approved deadline. A successful scheduled payment uses the usual booking status and evidence-based release. A separate approval is required for every future visit.

Payment migration 14 retains instructions and resulting allocation references. Rollback is blocked while evidence remains. This feature uses only the existing wallet spending capability. Generic recurring design and external mandates remain disabled. `TestScheduledPeriod` covers the Payment worker, concurrent execution, cancellation, expiry, beneficiary revocation and buyer isolation. `TestScheduledPeriodConsent` exercises the Marketplace endpoints without calling an external rail.

## Recovery and accounting

Provider migrations 72 and 75 add payment references, expiry and reconciliation. The worker leases due rows with skip-locked locking, checks the signed Payment readback and retries unknown outcomes. An unused offer may expire. An authorized attempt requires definitive failed or expired Payment evidence before another attempt. Funding, dispute, refund and reversal observations do not reopen the visit for a second charge. Subsequent checks update the source used by invoices and reports. Credits remain separate accounting actions. A statement can show an exception if the original invoice no longer matches taxes, refunds or credits. Provider never stores a wallet balance as authority.

## Crew members

A company booking pays the verified service company. An approved employee timesheet may be settled separately by that company under [approved crew compensation](invoices.md#approved-crew-compensation). The personal worker mandate, employer approval, payment, protected allocation and release have their own identifiers. The customer retains the original booking receipt.

## Verification and boundaries

- Provider `TestServiceAppointments` covers rework, customer acceptance, approved changes, labour and materials, step-up, stale version, duplicate preparation, wrong customer, stale consent, unfunded, funded and partial and full refund observations. Its remote verification and payment dependencies use HTTP doubles.
- Provider `TestServiceAppointments` also checks the accepted period rate, preview expiry after consent and refusal of a generic visit policy for a recurring visit. `TestCrewInstallation` covers refusal of incomplete staffing attendance and the company fee preview.
- Marketplace `TestRecurringVisitConsent` and `TestStaffedShiftConsent` check the specific model, release condition and buyer consent. Payment `TestRecurringVisitRefund` and `TestStaffedShiftPayout` exercise the same model families independently with simulated rails.
- `TestTradeMilestone` checks the proposed scope, approved addition, rework, acceptance, invoice and separate materials pricing. `TestTradeMilestoneConsent` and `TestTradeMilestonePayout` cover the Marketplace and Payment sides with local doubles.
- Marketplace `TestBookingPaymentConsent` covers explicit review, amount mismatch, quote and intent binding, one allocation, accepted evidence, release and replay against HTTP doubles.
- Payment `TestServiceBookingRefund` and `TestServiceBookingCompanyPayout` exercise the real lifecycle, ledger, financial case, payment readback and payout controls with simulated charge and transfer rails.
- `TestVendorArtisanPublicRouteCompatibility` calls `exerciseBookingPayment` through the gateway with a reviewed business, accepted repair, approved variation and a separate customer. The scenario exercises a policy approved in Admin, payment consent, a hosted checkout replay, settlement, beneficiary release and authority-specific wallet readback. With the test policy, 153000 minor units of labour and 1530 of payer tax produce a 154530 charge. The release equals 149940 after a 3060 beneficiary fee. The external rail uses a disposable double. Payout and refund controls are tested in Payment separately.

The direct flow does not grant debit authority to a property manager or a contractor. Those sources require their own Owner or Business funding approval and readback. A customer claim does not itself authorize a refund. The tested refund is initiated by Payment's financial case controls. Automatic deductions, customer claim routing to a Payment decision and live provider certification remain outside this checkpoint.
