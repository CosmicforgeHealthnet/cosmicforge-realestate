# Direct Artisan visit payments

This path covers a Marketplace customer paying for an accepted visit. It uses the existing Provider identity, eligibility and step-up controls. No live policy, processor, settlement rail or provider account is enabled by these changes.

## Preparing an obligation

Provider `POST /artisan/bookings/{id}/earnings` takes the version of the completed booking. Only the workspace owner with a recently verified session may prepare earnings. The selected accepted report must match the booking version, digest, buyer and Marketplace actor. Mixed orders, project and managed requests have independent authority and cannot be billed here. A recurring contract requires a new completed visit and explicit customer payment for each date.

Provider derives the price from the accepted service or quote and approved changes. Fixed-price work and approved additions use labour. Quoted material and call-out amounts have separate components. Equipment, transport and discounts lack an unambiguous mapping in this policy and fail closed. Provider registers a bounded verified ARTISAN or SERVICE_COMPANY authority and snapshots the visit, proof, wallet and agreement references. There is at most one active payment per visit. There is no customer debit in this step.

The owner can read `GET /artisan/bookings/{id}/payment`. Only a signed Marketplace caller acting for the original customer can read or authorize the matching internal `/vendor-artisan/bookings/{id}/payment`. Payment checks the delegated account when Marketplace queries the backing. The Provider worker uses its signed service identity and checks the exact payer, booking, authority, terms and amounts.

## Customer steps

1. `GET /service-bookings/{id}/payment` returns an expiring review. Marketplace resolves an active NGN policy for ARTISAN_SERVICE, VISIT, SERVICE and ONE_TIME. Each included component requires a payer tax rule, including an explicit zero rate. Beneficiary fees reduce the corresponding earning.
2. `POST /service-bookings/{id}/payment` takes `payment_id`, `amount_minor`, `terms_digest` and `authorize=true`. Marketplace recalculates terms, ensures the signed buyer wallet, locks the exact quote, and requires Provider to record consent against the Payment readback before creating an intent. Retries reuse stable Payment keys.
3. `POST /service-bookings/{id}/payment/status` reads Payment and can finish allocation after a verified charge. A verified charge alone cannot mark the job funded. The settlement and allocation readback must match. A safe checkout URL is returned only for the matching pending intent.
4. `POST /service-bookings/{id}/payment/release` requires an explicit authorization for the same payment, amount and digest. Marketplace submits the accepted report and agreement against each policy-required completion or acceptance condition. Payment checks evidence authority, amount, holds and state. A replay skips already released lines.
5. The owner uses the authority-specific finance wallet and payout request routes described in [commercial invoices](invoices.md). Payment verifies the destination, approval, role, identity and available line before disbursement.

## Recovery and accounting

Provider migrations 72 and 75 add payment references, expiry and reconciliation. The worker leases due rows with skip-locked locking, checks the signed Payment readback and retries unknown outcomes. An unused offer may expire. An authorized attempt requires definitive failed or expired Payment evidence before another attempt. Funding, dispute, refund and reversal observations do not reopen the visit for a second charge. Subsequent checks update the source used by invoices and reports. Credits remain separate accounting actions. A statement can show an exception if the original invoice no longer matches taxes, refunds or credits. Provider never stores a wallet balance as authority.

## Verification and boundaries

- Provider `TestServiceAppointments` covers rework, customer acceptance, approved changes, labour and materials, step-up, stale version, duplicate preparation, wrong customer, stale consent, unfunded, funded and partial and full refund observations. Its remote verification and payment dependencies use HTTP doubles.
- Marketplace `TestBookingPaymentConsent` covers explicit review, amount mismatch, quote and intent binding, one allocation, accepted evidence, release and replay against HTTP doubles.
- Payment `TestServiceBookingRefund` and `TestServiceBookingCompanyPayout` exercise the real lifecycle, ledger, financial case, payment readback and payout controls with simulated charge and transfer rails.
- `TestVendorArtisanPublicRouteCompatibility` calls `exerciseBookingPayment` through the gateway with a reviewed business, accepted repair, approved variation and a separate customer. The scenario exercises a policy approved in Admin, payment consent, a hosted checkout replay, settlement, beneficiary release and authority-specific wallet readback. With the test policy, 153000 minor units of labour and 1530 of payer tax produce a 154530 charge. The release equals 149940 after a 3060 beneficiary fee. The external rail uses a disposable double. Payout and refund controls are tested in Payment separately.

The direct flow does not grant debit authority to a property manager or a contractor. Those sources require their own Owner or Business funding approval and readback. A customer claim does not itself authorize a refund. The tested refund is initiated by Payment's financial case controls. Automatic deductions, customer claim routing to a Payment decision and live provider certification remain outside this checkpoint.
