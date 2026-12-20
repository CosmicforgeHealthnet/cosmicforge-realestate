package usecases

import (
	"context"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// ProviderMaintenancePayment reads only the payment facts the assigned
// provider may see. The stored job and accepted quote identify the binding.
func (s *Service) ProviderMaintenancePayment(ctx context.Context, subj authz.Subject, id ids.ID) (domainkit.OwnerMaintenancePayment, error) {
	var out domainkit.OwnerMaintenancePayment
	provider, err := s.requireProvider(ctx, subj, platform.DomainArtisan)
	if err != nil {
		return out, err
	}
	j, err := s.q.GetMaintenanceJob(ctx, s.Pool, id)
	if isNoRows(err) || err == nil && (j.ProviderRef == nil || *j.ProviderRef != provider) {
		return out, notFound("maintenance_job")
	}
	if err != nil {
		return out, err
	}
	out = domainkit.OwnerMaintenancePayment{JobID: j.ID, RequestID: j.RequestID, AmountMinor: j.AmountMinor,
		Currency: j.Currency, CollectionMode: j.PaymentCollection, ProviderAcknowledged: j.ProviderPaymentAck}
	if j.PaymentCollection != "PLATFORM" {
		return out, nil
	}
	if j.PaymentIntentRef == nil {
		out.CollectionState = "AWAITING_COLLECTION"
		return out, nil
	}
	binding, err := s.coreBinding(ctx, "maintenance_job", id)
	if err != nil {
		return out, err
	}
	if binding.Business.ReceivingPartyRef != "artisan:"+provider.String() || binding.Business.AgreementVersion != j.QuoteID.String() ||
		binding.Intent.ID.String() != *j.PaymentIntentRef || binding.Business.Currency != j.Currency || binding.Business.AmountMinor != j.AmountMinor {
		return out, precondition("PAYMENT_READBACK_CONTEXT_MISMATCH", "The Payment binding no longer matches the accepted job.")
	}
	receipt, err := s.readCoreReceipt(ctx, binding)
	if err != nil {
		return out, err
	}
	out.CollectionState, out.SettlementState = receipt.CollectionState, receipt.SettlementState
	out.FundingConfirmed, out.ReversedMinor = receipt.FundingConfirmed, receipt.ReversedMinor
	// The signed receipt covers the original intent in a single Payment
	// snapshot. An observed reversal can supersede an older confirmed link.
	if receipt.RefundObservedAt != nil || receipt.RefundedMinor != 0 || receipt.RefundPendingMinor != 0 {
		if receipt.RefundedMinor < 0 || receipt.RefundPendingMinor < 0 || receipt.RefundedMinor > j.AmountMinor || receipt.RefundPendingMinor > j.AmountMinor-receipt.RefundedMinor || receipt.RefundObservedAt != nil && receipt.RefundObservedAt.IsZero() {
			return out, precondition("PAYMENT_READBACK_CONTEXT_MISMATCH", "The refund receipt does not match the approved job.")
		}
		out.ConfirmedRefundMinor, out.RefundPending, out.RefundObservedAt = receipt.RefundedMinor, receipt.RefundPendingMinor > 0, receipt.RefundObservedAt
		return out, nil
	}
	// Older signed receipts can omit refund fields. A failed or mismatched
	// receipt has already returned an error above.
	// These resource links are written or updated only after the Owner
	// validated signed Payment responses against the original quote and line.
	err = s.Pool.QueryRow(ctx, `SELECT coalesce(sum((snapshot->>'amount_minor')::bigint) FILTER (WHERE state='CONFIRMED_REFUNDED'),0)::bigint,
		coalesce(bool_or(state IN ('RESERVED','SUBMITTED','PROCESSING','UNKNOWN_OUTCOME','REVIEW_REQUIRED')),false),max(updated_at)
		FROM financial_core_resource_links WHERE intent_id=$1 AND resource_type='REFUND'
		AND coalesce(snapshot->>'component_kind','') NOT IN ('PLATFORM','ONBOARDING','LEGAL')`, binding.Intent.ID).
		Scan(&out.ConfirmedRefundMinor, &out.RefundPending, &out.RefundObservedAt)
	if err == nil && (out.ConfirmedRefundMinor < 0 || out.ConfirmedRefundMinor > out.AmountMinor) {
		err = precondition("PAYMENT_READBACK_CONTEXT_MISMATCH", "Observed refunds exceed the accepted amount.")
	}
	return out, err
}
