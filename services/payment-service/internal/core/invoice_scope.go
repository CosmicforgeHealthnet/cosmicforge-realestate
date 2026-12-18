package core

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// A signed organization is usable only inside a verified provider operation
// and only for the wallet already bound to this authority. Generic wallet
// endpoints always retain the original actor's account scope.
type providerCompanyWallet struct{}

func (s *Service) ProviderScope(ctx context.Context, authority ids.ID) (context.Context, Wallet, ids.ID, error) {
	p, e := Caller(ctx)
	if e != nil {
		return ctx, Wallet{}, ids.Nil, e
	}
	forbidden := Fail(403, "VERIFIED_PROVIDER_AUTHORITY_REQUIRED")
	if p.Service != platform.ArtisanService || !p.Delegation.HasActor() || p.Delegation.ActorDomain != platform.DomainArtisan {
		return ctx, Wallet{}, ids.Nil, forbidden
	}
	account, roles := p.Delegation.ActorID, []string{"VENDOR", "ARTISAN"}
	if !p.Delegation.OrganizationID.IsZero() {
		account, roles = p.Delegation.OrganizationID, []string{"VENDOR_COMPANY", "SERVICE_COMPANY"}
	}
	var id ids.ID
	var role string
	e = s.DB.QueryRow(ctx, `SELECT a.wallet_id,wr.role FROM beneficiary_authorities a JOIN wallets w USING(wallet_id)
 JOIN wallet_roles wr ON wr.wallet_id=w.wallet_id AND wr.role=a.snapshot->>'role'
 JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
 JOIN verification_refs v ON v.identity_id=w.identity_id
 WHERE a.authority_id=$1 AND a.source_service=$2 AND NOT a.revoked AND a.expires_at>now()
 AND w.domain='artisan' AND wr.role=ANY($3::text[]) AND w.currency='NGN' AND b.account_id=$4
 AND a.snapshot->>'legal_party_ref'='artisan:'||b.account_id::text
 AND v.state='VERIFIED' AND v.expires_at>now()`, authority, p.Service, roles, account).Scan(&id, &role)
	if errors.Is(e, pgx.ErrNoRows) {
		return ctx, Wallet{}, ids.Nil, forbidden
	}
	if e != nil {
		return ctx, Wallet{}, ids.Nil, e
	}
	if !p.Delegation.OrganizationID.IsZero() {
		ctx = context.WithValue(ctx, providerCompanyWallet{}, id)
	}
	w, e := s.OwnWallet(ctx, id)
	w.Role = role
	return ctx, w, account, e
}
