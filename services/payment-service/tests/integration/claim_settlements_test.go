package integration

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type claimStatement struct {
	entry finance.ClaimStatement
	fail  bool
	reads atomic.Int32
}

func (d *claimStatement) ReadClaim(_ context.Context, id ids.ID) (finance.ClaimStatement, error) {
	d.reads.Add(1)
	if d.fail || id != d.entry.Award.Claim {
		return finance.ClaimStatement{}, errors.New("offline")
	}
	return d.entry, nil
}
func TestDirectClaimSettlement(t *testing.T) {
	f := setup(t)
	provider := ctx(platform.ArtisanService, platform.DomainArtisan, ids.New())
	a := domainkit.ClaimAward{Claim: ids.New(), Policy: ids.New(), Verification: ids.New(), Claimant: ids.New(), ClaimantRole: "BUYER", ReferralDigest: strings.Repeat("a", 64), DecisionRef: "claim-decision", SettlementRef: "claim-payment", InsurerRef: "insured-company", Provider: f.cfg.ID, Amount: 120000, Currency: "NGN"}
	in := domainkit.ClaimSettlementCheck{Provider: f.cfg.ID, Digest: a.Digest()}
	apply := func(who context.Context, award domainkit.ClaimAward, check domainkit.ClaimSettlementCheck) (domainkit.ClaimSettlementReceipt, error) {
		return f.s.ReconcileClaim(who, award.Claim, check, "claim-settlement:"+award.Claim.String())
	}
	if _, e := apply(provider, a, in); e == nil {
		t.Fatal("unconfigured settlement accepted")
	}
	statement := finance.ClaimStatement{Award: a, State: "SETTLED", Final: true, PayerVerified: true, BeneficiaryVerified: true, ReceiptRef: "bank-final-receipt", SettledAt: time.Now().UTC().Add(-time.Minute).Truncate(time.Microsecond)}
	bank := &claimStatement{entry: statement}
	register := func() {
		if err := f.s.Register(system(), f.cfg, finance.Adapter{Claims: bank}); err != nil {
			t.Fatal(err)
		}
	}
	register()
	if _, e := apply(provider, a, in); e == nil || bank.reads.Load() != 0 {
		t.Fatal("missing capability accepted")
	}
	f.cfg.Capabilities = append(f.cfg.Capabilities, "CLAIM_SETTLEMENT_READBACK")
	register()
	if _, e := apply(admin(), a, in); e == nil || bank.reads.Load() != 0 {
		t.Fatal("Admin cannot supply insurer decisions")
	}
	bank.fail = true
	if _, e := apply(provider, a, in); e == nil {
		t.Fatal("offline statement accepted")
	}
	bank.fail = false
	for _, alter := range []func(*finance.ClaimStatement){
		func(p *finance.ClaimStatement) { p.State = "PENDING" },
		func(p *finance.ClaimStatement) { p.PayerVerified = false },
		func(p *finance.ClaimStatement) { p.BeneficiaryVerified = false },
		func(p *finance.ClaimStatement) { p.Final = false },
		func(p *finance.ClaimStatement) { p.Award.Amount++ },
		func(p *finance.ClaimStatement) { p.Award.Claimant = ids.New() },
		func(p *finance.ClaimStatement) { p.Award.SettlementRef = "other" },
		func(p *finance.ClaimStatement) { p.Award.Verification = ids.New() },
		func(p *finance.ClaimStatement) { p.Award.DecisionRef = "other" },
		func(p *finance.ClaimStatement) { p.Award.Currency = "USD" },
		func(p *finance.ClaimStatement) { p.SettledAt = time.Now().Add(time.Hour) },
	} {
		bank.entry = statement
		alter(&bank.entry)
		if _, err := apply(provider, a, in); err == nil {
			t.Fatal("invalid confirmation accepted", bank.entry)
		}
	}
	if _, err := f.s.ClaimReceipt(provider, a.Claim); err == nil {
		t.Fatal("premature readback")
	}
	bank.entry = statement
	proof, err := apply(provider, a, in)
	if err != nil || proof.Digest != in.Digest || proof.State != "SETTLED" || len(proof.Evidence) != 64 || !proof.SettledAt.Equal(statement.SettledAt) {
		t.Fatal(proof, err)
	}
	if _, err = f.s.ClaimReceipt(admin(), a.Claim); err == nil {
		t.Fatal("foreign read")
	}
	if got, err := f.s.ClaimReceipt(provider, a.Claim); err != nil || got.ID != proof.ID {
		t.Fatal("independent readback", got, err)
	}
	reads := bank.reads.Load()
	bank.fail = true
	if got, err := apply(provider, a, in); err != nil || got.ID != proof.ID || bank.reads.Load() != reads {
		t.Fatal("unstable replay")
	}
	a.Amount++
	in.Digest = a.Digest()
	if _, e := apply(provider, a, in); e == nil {
		t.Fatal("replayed changed scope")
	}
	bank.fail = false
	a.Claim = ids.New()
	in.Digest = a.Digest()
	bank.entry.Award = a
	if _, e := apply(provider, a, in); e == nil {
		t.Fatal("reused external receipt accepted")
	}
	bank.entry.ReceiptRef = "other-bank-ref"
	if _, e := apply(provider, a, in); e == nil {
		t.Fatal("reused insurer disbursement accepted")
	}
	var exact bool
	err = f.db.Pool.QueryRow(t.Context(), `SELECT count(*)=1 AND NOT EXISTS(SELECT FROM journals) FROM insurer_settlement_receipts`).Scan(&exact)
	if err != nil || !exact {
		t.Fatal("duplicate observation or funds moved", err)
	}
}
