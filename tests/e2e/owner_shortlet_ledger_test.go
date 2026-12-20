package e2e

import (
	"fmt"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// POJ-23. Reuse the host and guest from the paid stay. Only the colliding
// corporate registration is a signed fixture, in Payment's disposable database.
func (p *platformEnv) stayLedger(t *testing.T, owner, guest serviceauth.Delegation, host, payer map[string]any, verificationID string) func(pool, kind string, amount int64) {
	t.Helper()
	const personal, commercial = platform.IndividualOwnerService, platform.BusinessOperationsService
	hostID, payerID := host["wallet_id"].(string), payer["wallet_id"].(string)
	company := serviceauth.Delegation{OrganizationID: owner.ActorID}
	staff := serviceauth.Delegation{ActorDomain: platform.DomainBusinessOperations, ActorID: owner.ActorID, OrganizationID: ids.New()}
	read := func(s platform.Service, who serviceauth.Delegation, wallet, suffix string) response {
		t.Helper()
		return p.asServiceActor(s, platform.PaymentService, who, "GET", "/internal/v1/wallets/"+wallet+suffix, nil)
	}
	registration := map[string]any{
		"domain": platform.DomainBusinessOperations, "account_id": company.OrganizationID, "role": "CORPORATE_OWNER",
		"party_kind": "ORGANIZATION", "legal_entity": "cosmicforge-ng", "currency": "NGN", "registration_ref": "synthetic-company:" + company.OrganizationID.String(),
	}
	register := func(caller platform.Service, who serviceauth.Delegation) response {
		t.Helper()
		return p.asServiceActor(caller, platform.PaymentService, who, "POST", "/internal/v1/wallets/ensure", registration)
	}
	corp := dataMap(t, register(commercial, company), 200)
	companyID := corp["wallet_id"].(string)
	replay := dataMap(t, register(commercial, company), 200)
	if companyID == hostID || companyID == payerID || corp["identity_id"] == host["identity_id"] || corp["identity_id"] == payer["identity_id"] ||
		replay["wallet_id"] != companyID || replay["identity_id"] != corp["identity_id"] {
		t.Fatal("corporate registration merged or changed an existing financial identity")
	}
	mustStatus(t, register(platform.PropertyOperationsService, company), 403)
	for _, suffix := range []string{"", "/balances", "/payout-account-references"} {
		mustStatus(t, read(commercial, staff, hostID, suffix), 404)
		mustStatus(t, read(personal, owner, companyID, suffix), 404)
		mustStatus(t, read(platform.MarketplaceService, guest, hostID, suffix), 404)
	}
	mustStatus(t, read(platform.PropertyOperationsService, owner, hostID, ""), 403)

	// A real Verification attestation gives Payment an opaque beneficiary
	// reference. No destination binding, provider recipient or transfer is made.
	beneficiary := "synthetic-beneficiary:" + owner.ActorID.String()
	attest := func() map[string]any {
		t.Helper()
		return dataMap(t, p.asServiceActor(personal, platform.VerificationService, owner, "POST", "/internal/v1/financial-attestations", map[string]any{
			"verification_id": verificationID, "financial_identity_id": host["identity_id"], "wallet_id": hostID,
			"beneficiary_ref": beneficiary, "jurisdiction": "NG",
		}), 200)
	}
	proof := attest()
	payoutID := proof["payout_account_id"].(string)
	if payoutID == "" || proof["wallet_id"] != hostID || proof["financial_identity_id"] != host["identity_id"] || attest()["payout_account_id"] != payoutID {
		t.Fatal("beneficiary reference changed on replay")
	}

	return func(pool, kind string, amount int64) {
		t.Helper()
		// Check every journal independently, including non-wallet control accounts.
		// A net-zero global sum alone could mask a cross-party or cross-pool posting.
		var balanced bool
		err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT FROM journals)
			AND NOT EXISTS (SELECT FROM journals j
				LEFT JOIN journal_entries e USING(journal_id)
				LEFT JOIN ledger_accounts a ON a.account_id=e.account_id
				GROUP BY j.journal_id,j.pool_id,j.legal_entity,j.currency
				HAVING count(e.entry_id)<2 OR j.pool_id<>$1 OR j.legal_entity<>'cosmicforge-ng' OR j.currency<>'NGN'
					OR NOT bool_and((a.pool_id,a.legal_entity,a.currency)=(j.pool_id,j.legal_entity,j.currency))
					OR sum(CASE e.side WHEN 'DEBIT' THEN e.amount_minor ELSE -e.amount_minor END)<>0)
			AND NOT EXISTS(SELECT FROM journal_entries e JOIN ledger_accounts a USING(account_id)
				WHERE a.wallet_id IS NOT NULL AND a.wallet_id NOT IN ($2,$3))
			AND NOT EXISTS(SELECT FROM payout_attempts)`, pool, hostID, payerID).Scan(&balanced)
		if err != nil || !balanced {
			t.Fatalf("unbalanced journal, foreign posting or payout at %s: %v", kind, err)
		}
		for _, party := range []struct {
			service  platform.Service
			as       serviceauth.Delegation
			wallet   string
			identity any
		}{{personal, owner, hostID, host["identity_id"]}, {platform.MarketplaceService, guest, payerID, payer["identity_id"]}} {
			active := dataMap(t, read(party.service, party.as, party.wallet, ""), 200)
			if active["wallet_id"] != party.wallet || active["identity_id"] != party.identity || active["domain"] != string(party.as.ActorDomain) ||
				active["currency"] != "NGN" || active["legal_entity"] != "cosmicforge-ng" {
				t.Fatal("wallet changed source or party")
			}
			var posted int64
			err := p.paymentDB.Pool.QueryRow(t.Context(), `SELECT COALESCE(sum(CASE WHEN e.side=a.normal_side THEN e.amount_minor ELSE -e.amount_minor END),0)
				FROM journal_entries e JOIN ledger_accounts a USING(account_id)
				JOIN wallets w ON w.wallet_id=a.wallet_id JOIN identity_bindings b ON b.identity_id=w.identity_id AND b.domain=w.domain
				WHERE w.wallet_id=$1 AND w.identity_id=$2 AND b.account_id=$3 AND b.domain=$4
				AND a.pool_id=$5 AND (w.currency,w.legal_entity)=(a.currency,a.legal_entity)`,
				party.wallet, party.identity, party.as.ActorID, string(party.as.ActorDomain), pool).Scan(&posted)
			want := int64(0)
			if (kind == "PROTECTED") == (party.wallet == hostID) {
				want = amount
			}
			if err != nil || posted != want {
				t.Fatalf("ledger mismatch for %s at %s: %v", party.service, kind, err)
			}
			balances := dataOf[[]struct {
				Kind   string
				Pool   string `json:"pool_id"`
				Amount string `json:"amount_minor"`
			}](t, mustStatus(t, read(party.service, party.as, party.wallet, "/balances"), 200))
			found := false
			for _, balance := range balances {
				value := "0"
				if balance.Kind == kind && balance.Pool == pool {
					if found {
						t.Fatal("duplicate balance view")
					}
					found = true
					value = fmt.Sprint(want)
				}
				if balance.Amount != value {
					t.Fatalf("unexpected %s balance for %s at %s", balance.Kind, party.service, kind)
				}
			}
			if len(balances) == 0 || want != 0 && !found {
				t.Fatal("missing signed balance view")
			}
		}
		refs := dataOf[[]map[string]any](t, mustStatus(t, read(personal, owner, hostID, "/payout-account-references"), 200))
		if len(refs) != 1 || refs[0]["payout_account_id"] != payoutID || refs[0]["wallet_id"] != hostID ||
			refs[0]["beneficiary_ref"] != beneficiary || refs[0]["verification_ref"] != verificationID {
			t.Fatal("original payout reference changed")
		}
		mustStatus(t, read(commercial, staff, hostID, "/payout-account-references"), 404)
	}
}
