"""Sections 4–6 contracts use schemas reflected from the actual Go DTOs."""
import json
import subprocess

def extend(root, schemas, routes, obj, ref, array, text, uuid):
    data = subprocess.check_output(["go", "run", "./cmd/contracts"], cwd=root / "services/payment-service", text=True)
    dto_schemas = json.loads(data)
    dto_schemas["ReleaseEvidence"] = dto_schemas.pop("Evidence")
    # The rent builder cannot create a project charge. Keep its immutable
    # Obligation and published rent event specific to the rent workflow.
    del dto_schemas["Obligation"]["properties"]["quote"]["properties"]["project"]
    schemas.update(dto_schemas)
    recorded=obj(dict(recorded={"type":"boolean"}))
    definitions=[
        ("GET","/financial-policy-families",None,array(ref("Family")),"All disabled blueprint templates; no tariff or legal deadline is supplied."),
        ("POST","/financial-policies","Policy",ref("Policy"),"Admin only; immutable approved jurisdiction/contract/product/effective version, idempotent per policy_id (identical replay returns the recorded version; a different payload is POLICY_VERSION_IMMUTABLE). Optional supersedes_policy_id atomically deactivates the active predecessor of the same scope at effective_from. Deactivated versions remain historical."),
        ("POST","/financial-policies/resolve","PolicySelector",ref("Policy"),"Signed caller; resolve an approved effective policy for exact jurisdiction, currency, contract and product."),
        ("POST","/financial-policy-deactivations","PolicyDeactivation",recorded,"Admin only; append an evidenced effective deactivation without editing accepted policy history."),
        ("GET","/financial-policies/{id}/revenue",None,ref("PolicyRevenue"),"Admin only. Read operational totals for the latest allocations on this commerce policy by legal entity, including commission released and posted."),
        ("GET","/financial-policies/{id}",None,ref("Policy"),"Signed caller; historical policy version."),
        ("GET","/financial-policy-deactivations/{id}",None,ref("PolicyDeactivation"),"Signed caller; recorded deactivation readback by decision id. A supersession (Policy.supersedes_policy_id) is recorded atomically with the superseding version under decision_id = its policy_id."),
        ("POST","/beneficiary-authorities","Authority",ref("Authority"),"Authoritative domain; ownership percentages verified by owner/business; manager fee mandates issued by owner/business only; platform requires Admin."),
        ("GET","/beneficiary-authorities/{id}",None,ref("AuthorityStatus"),"Original issuer, Admin/Core or the authenticated service owning a locked quote for the exact business reference; read-only existing entitlement and expiry/revocation state."),
        ("POST","/beneficiary-authorities/{id}/revoke","Evidence",recorded,"Original issuer or Admin; irreversible evidenced revocation."),
        ("POST","/rental-return-decisions","GoodsReturnDecision",ref("RentalReturnStatus"),"Record the independent Admin decision for the original rental deposit review. No funds move."),
        ("POST","/rental-return-reviews","RentalReturnReview",ref("RentalReturnStatus"),"Provider binds the inspected return to its funded protected deposit. No funds move."),
        ("GET","/rental-return-reviews/{id}",None,ref("RentalReturnStatus"),"Provider or Admin reads a deposit decision. Subsequent financial review and refund must use rental-deposit:{return_id}:{digest}."),
        ("POST","/goods-return-decisions","GoodsReturnDecision",ref("GoodsRefundStatus"),"Admin records an immutable independently reviewed decision on the exact inspected return. No funds move."),
        ("POST","/period-wallet-approvals","PeriodApproval",ref("PeriodReceipt"),"Schedule one confirmed service period against an authenticated customer wallet and funded pool. No rail mandate."),
        ("GET","/period-wallet-approvals/{id}",None,ref("PeriodReceipt"),"Read the authenticated buyer's scheduled service-period debit."),
        ("POST","/period-wallet-approvals/{id}/cancel","PeriodCancel",ref("PeriodReceipt"),"Cancel an unprocessed service-period wallet approval."),
        ("POST","/goods-return-reviews","GoodsReturnReview",ref("GoodsRefundStatus"),"Bind a Provider review to the original goods or exact unstarted booking component including its own tax. Independent Admin approval is required before a refund. No funds move."),
        ("GET","/goods-return-reviews/{id}",None,ref("GoodsRefundStatus"),"Provider and Admin read observed refunds net of reversals. The case and refund authority must match goods-return:{return_id}:{digest}."),
        ("POST","/goods-commitments","GoodsCommitment",ref("GoodsCollection"),"Provider confirms held stock and the seller split on an accepted Marketplace quote. A wholesale quote requires wholesale confirmation. A mixed package requires the service booking and labour breakdown. Maintenance requires explicit confirmation against SUPPLY_AND_MAINTAIN. Only the buyer can initiate payment."),
        ("GET","/rental-backing/{id}",None,ref("RentalBacking"),"Provider reads rental funding, segregated deposit and confirmed deposit refunds. Property hires also bind the source, approval, agreement, intent and allocation. This read initiates no payment."),
        ("GET","/provider-clearance/{id}",None,ref("ProviderClearance"),"Check provider role closure blockers for the signed personal or organisation financial identity."),
        ("GET","/provider-outcomes/{id}",None,ref("ProviderOutcome"),"Signed Provider reconciliation worker only. Read the current allocation, settlement coverage, refunds and payout effects for an exact issued beneficiary authority. No wallet balances or payment instructions."),
        ("GET","/provider-wallets/{id}",None,ref("ProviderWallet"),"Signed Provider owner reads only the allocations and payout states bound to this verified authority."),
        ("POST","/provider-withdrawals/{id}","Withdrawal",ref("ProviderPayout"),"Signed Provider owner requests an existing approved withdrawal against an exact authority line. Payment applies verification, policy, entitlement and destination controls with approval-level idempotency."),
        ("GET","/pos-backing/{id}",None,ref("POSBacking"),"Read verified electronic register collection, allocation, release and refund evidence."),
        ("POST","/crew-collections","CrewCollection",ref("CrewBacking"),"A verified service company may COLLECT, CHECK or RELEASE one accepted assignment after separate worker approval."),
        ("GET","/crew-collections/{id}",None,ref("CrewBacking"),"Signed Provider readback of approved timesheet payment, fund protection and reversal status."),
        ("POST","/delivery-collections","DeliveryCollection",ref("DeliveryBacking"),"Signed Provider seller only. COLLECT, CHECK or RELEASE one accepted freight invoice with a separately verified carrier company mandate."),
        ("GET","/delivery-collections/{id}",None,ref("DeliveryBacking"),"Signed Provider readback of a vendor-funded freight authorization including allocation, refund and reversal status."),
        ("GET","/booking-backing/{id}",None,ref("BookingBacking"),"Read the model, components, allocation, settlement and refund evidence for one accepted visit, service period or staffed shift."),
        ("POST","/manufacturing-return-decisions","ManufacturingReturnDecision",ref("ManufacturingReturnDecision"),"Admin binds one independently reviewed custom return installment to its funded allocation. Use manufacturing-return:{return_id}:{digest} for subsequent refund review and payment."),
        ("GET","/manufacturing-backing/{id}",None,ref("ManufacturingBacking"),"Provider or delegated Marketplace buyer reads a manufacturing advance and any net confirmed refund."),
        ("GET","/goods-commitments/{id}",None,ref("GoodsCollection"),"Provider or delegated Marketplace payer reads collection and allocation status by locked quote ID."),
        ("POST","/project-external-records","ExternalProjectRequest",ref("ExternalProjectRecord"),"Exact source actor and approved external quote only. Idempotency-Key project-external:{quote_id}. Requires independent final institution readback. Does not move or credit funds."),
        ("POST","/locked-quotes","Quote",ref("Quote"),"Original business domain; immutable full accepted quote, payer consent and components. Idempotency-Key required."),
        ("GET","/locked-quotes/{id}",None,ref("Quote"),"Original source or delegated payer only."),
        ("GET","/locked-quotes/{id}/receipt",None,ref("Receipt"),"Original source or payer; component classification and current financial facts. Deposits remain separate."),
        ("POST","/allocations","AllocationInput",ref("Allocation"),"Original canonical quote source only; exact reconciliation, verified current beneficiary authority, immutable version. Unreleased corrections compensate the previous journal."),
        ("GET","/allocations/{id}",None,ref("Allocation"),"Original source or owned beneficiary lines only; unrelated allocations are filtered."),
        ("POST","/allocation-lines/{id}/hold","Hold",recorded,"Original source or Admin; independent share hold. Clearing requires two distinct approvers. Idempotency-Key required."),
        ("POST","/release-evidence","ReleaseEvidence",recorded,"Policy-permitted authenticated evidence authority; bound to allocation/condition/version and expiry. HTTP source cannot be supplied by user data."),
        ("POST","/allocation-releases","Release",obj(dict(journal_id=uuid)),"Original source or Admin; required evidence, actual matched funding, restrictions and custody requirements; capped atomic partial release. Idempotency-Key required."),
        ("POST","/transaction-funding","FundingInput",recorded,"Admin with two finance approvers; provider settlement membership and liquidity readback plus reconciled cash attestation. Test mode only; merchant balance is not lawful custody proof."),
        ("POST","/payout-destination-bindings","Destination",recorded,"Verification only; bank owner and payout reference attested, recipient readback validates provider/merchant/mode/currency. Immutable binding."),
        ("POST","/withdrawal-approvals","WithdrawalApproval",recorded,"Admin only; exact beneficiary/amount/destination, authoritative step-up and risk references, threshold approvals, expiry; single-use."),
        ("POST","/withdrawals","Withdrawal",ref("Payout"),"Delegated beneficiary domain only; AVAILABLE-only, atomic reservation, approved test payout capability, one original-provider attempt. Idempotency-Key required."),
        ("GET","/withdrawals/{id}",None,ref("Payout"),"Delegated wallet owner or Admin; unconfirmed external results remain reserved."),
        ("POST","/withdrawals/{id}/resolve",None,ref("Payout"),"Delegated owner or Admin; original-reference provider readback. Unknown never releases money or resubmits; definitive no-effect failure compensates safely."),
        ("POST","/rent-agreements","Agreement",ref("Agreement"),"Owner/business authority only; immutable accepted agreement/version, fixed or continuing term, separately contracted owner commission/manager fee and components."),
        ("POST","/rent-obligations","RentRequest",ref("Obligation"),"Owner/business authority; manually commanded exact period/due date; unique non-overlapping obligation, eligible recurrence only, separate deposit stream. No automatic charge."),
        ("GET","/rent-obligations/{id}",None,ref("Obligation"),"Original source or payer; immutable terms plus current payment status."),
        ("POST","/rent-obligations/{id}/allocate","RentAllocate",ref("Allocation"),"Original source; configured owner-side commission and mandate-specific fee, exact co-owner arithmetic, deposit separated."),
    ]
    schemas["RentAllocate"]=obj(dict(intent_id=uuid))
    routes.extend(definitions)
    schemas["IntentInput"]["properties"]["locked_quote_id"]=uuid
    return [r for r in definitions if r[0]=="GET" and r[1] in ["/allocations/{id}","/withdrawals/{id}","/rent-obligations/{id}","/locked-quotes/{id}/receipt"]]
