package lifecycle

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type ProviderClearance struct {
	Account        ids.ID `json:"account_id"`
	VendorBlocked  bool   `json:"vendor_blocked"`
	ArtisanBlocked bool   `json:"artisan_blocked"`
}

// The assignment and the remaining debit must both refer to the current
// allocation's wallet. A reversal alone never transfers liability.
const assignedRecovery = `EXISTS(SELECT FROM allocation_snapshots snap
 JOIN financial_reversals rev ON rev.intent_id=snap.intent_id
 JOIN financial_recoverables debt ON debt.reversal_id=rev.reversal_id
 JOIN recoverable_actions act ON act.recoverable_id=debt.recoverable_id AND act.action='ASSIGN_BENEFICIARY'
 JOIN ledger_accounts la ON la.dimension_ref='reversal:'||rev.reversal_id::text AND la.kind='RECOVERABLE'
 JOIN account_balances bal ON bal.account_id=la.account_id AND bal.balance_minor>0
 WHERE snap.allocation_id=l.allocation_id AND act.wallet_id=l.wallet_id)`

// This read returns only whether the authenticated beneficiary has unfinished
// allocations, payouts or assigned recoveries. Never expose a balance across workspaces.
func (s *Service) ProviderClearance(ctx context.Context, id ids.ID) (ProviderClearance, error) {
	var out ProviderClearance
	p, e := core.Caller(ctx)
	if e != nil {
		return out, e
	}
	account := p.Delegation.ActorID
	vendor, artisan := "VENDOR", "ARTISAN"
	if !p.Delegation.OrganizationID.IsZero() {
		account = p.Delegation.OrganizationID
		vendor, artisan = "VENDOR_COMPANY", "SERVICE_COMPANY"
	}
	if p.Service != platform.ArtisanService || !p.Delegation.HasActor() || p.Delegation.ActorDomain != platform.DomainArtisan || id != account {
		return out, core.Fail(403, "PROVIDER_ACCOUNT_REQUIRED")
	}
	out.Account = account
	e = s.DB.QueryRow(ctx, `WITH pending AS(
 SELECT DISTINCT wr.role FROM identity_bindings b JOIN wallets w ON w.identity_id=b.identity_id AND w.domain=b.domain
 JOIN wallet_roles wr ON wr.wallet_id=w.wallet_id AND wr.role IN ($2,$3)
 JOIN allocation_lines l ON l.wallet_id=w.wallet_id LEFT JOIN beneficiary_authorities a ON a.authority_id=l.authority_id
 WHERE b.account_id=$1 AND b.domain='artisan' AND (a.authority_id IS NULL OR a.snapshot->>'role'=wr.role)
 AND (l.state NOT IN ('PAID_OUT','CORRECTED','REVERSED') AND l.amount_minor>l.paid_minor OR EXISTS(
 SELECT FROM payout_attempts p WHERE p.line_id=l.line_id AND p.state NOT IN ('CONFIRMED_PAID','CONFIRMED_FAILED'))
 OR EXISTS(SELECT FROM payout_attempts p JOIN financial_reversals r ON r.payout_id=p.payout_id WHERE p.line_id=l.line_id) OR `+assignedRecovery+`)
 ) SELECT EXISTS(SELECT FROM pending WHERE role=$2),EXISTS(SELECT FROM pending WHERE role=$3)`, account, vendor, artisan).Scan(&out.VendorBlocked, &out.ArtisanBlocked)
	return out, e
}
