package integration

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestScheduledPeriod(t *testing.T) {
	f := newLife(t, "RESIDENTIAL_INITIAL", 10000)
	f.fund(t)
	buyer, vendor := ids.New(), ids.New()
	payer, user, funding := customerFixtureFor(t, f, buyer)
	fundedCustomer(t, f, payer, user, funding)
	provider := ctx(platform.ArtisanService, platform.DomainArtisan, vendor)
	recipient, e := f.s.EnsureWallet(provider, core.Provision{Domain: "artisan", AccountID: vendor, Role: "ARTISAN", PartyKind: "PERSON", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "weekly-cleaner"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Verification(verifier(), recipient.IdentityID, recipient.IdentityID.String(), "VERIFIED", time.Now().Add(24*time.Hour)); e != nil {
		t.Fatal(e)
	}
	p := makePolicy("ARTISAN_RECURRING")
	p.Product, p.ContractType = "SERVICE", "SERVICE_PERIOD"
	p.Schedules = []string{"ONE_TIME"}
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("LABOUR", 0)}
	p.Conditions = []string{"ACCEPTANCE", "SERVICE_PERIOD"}
	p.EvidenceServices = []string{string(platform.MarketplaceService)}
	if _, e = f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	if e = f.l.PutRemedyPolicy(admin(), remedyPack(p.ID)); e != nil {
		t.Fatal(e)
	}
	makePeriod := func() (lifecycle.Quote, domainkit.PeriodApproval) {
		t.Helper()
		id, booking := ids.New(), ids.New()
		auth := f.authority
		auth.ID, auth.Domain, auth.Role, auth.BusinessRef = id, "artisan", "ARTISAN", "booking:"+booking.String()
		auth.MandateRef, auth.WalletID, auth.OwnershipBPS = "accepted-terms", &recipient.WalletID, 0
		auth.LegalPartyRef = "artisan:" + vendor.String()
		auth.Components = []string{"LABOUR"}
		auth.MaxMinor = 10000
		if _, e = f.l.PutAuthority(provider, auth); e != nil {
			t.Fatal(e)
		}
		expires := time.Now().UTC().Add(10 * time.Minute)
		q := f.quote
		q.ID, q.AgreementRef, q.Domain, q.PolicyID = id, booking.String(), "marketplace", p.ID
		q.Schedule, q.PayerType, q.BusinessRef, q.PayerWalletID = "ONE_TIME", "CUSTOMER", auth.BusinessRef, payer.WalletID
		q.LegalPartyRef = "marketplace:" + buyer.String()
		q.ExpiresAt = &expires
		q.QuoteVersion = core.Fingerprint(booking)
		q.AgreementVersion = strings.Repeat("a", 64)
		q.PayerConsentRef = "visit:" + q.QuoteVersion
		q.Components = []lifecycle.Component{{Ref: "LABOUR", Kind: "LABOUR", AmountMinor: 10000, PayerRef: q.LegalPartyRef, Recurrence: "ONE_TIME", Beneficiary: &id}}
		if _, e = f.l.LockQuote(user, q, id.String()); e != nil {
			t.Fatal(e)
		}
		in := domainkit.PeriodApproval{Wallet: payer.WalletID, Booking: booking, PeriodInstruction: domainkit.PeriodInstruction{BookingConsent: domainkit.BookingConsent{Payment: id, Authorize: true, Terms: q.QuoteVersion, Amount: q.AmountMinor}, Pool: f.cfg.PoolID, Currency: "NGN", Due: time.Now().UTC().Add(3 * time.Second), Expires: expires.Add(-time.Minute)}}
		return q, in
	}
	_, cancel := makePeriod()
	for _, actor := range []context.Context{provider, admin(), system(), ctx(platform.MarketplaceService, platform.DomainMarketplace, ids.New())} {
		if _, e = f.l.ApprovePeriod(actor, cancel); e == nil {
			t.Fatal("wrong wallet actor")
		}
	}
	bad := cancel
	bad.Amount--
	if _, e = f.l.ApprovePeriod(user, bad); e == nil {
		t.Fatal("mismatched amount")
	}
	if _, e = f.l.ApprovePeriod(user, cancel); e != nil {
		t.Fatal(e)
	}
	if _, e = f.l.ReadPeriod(user, cancel.Payment, &domainkit.PeriodCancel{Booking: ids.New()}); e == nil {
		t.Fatal("wrong booking cancelled")
	}
	for range 2 {
		if r, e := f.l.ReadPeriod(user, cancel.Payment, &domainkit.PeriodCancel{Booking: cancel.Booking}); e != nil || r.State != "CANCELLED" {
			t.Fatal("cancel", r, e)
		}
	}
	_, expired := makePeriod()
	expired.Due = time.Now().Add(time.Second)
	expired.Expires = expired.Due.Add(500 * time.Millisecond)
	if _, e = f.l.ApprovePeriod(user, expired); e != nil {
		t.Fatal(e)
	}
	_, revoked := makePeriod()
	if _, e = f.l.ApprovePeriod(user, revoked); e != nil {
		t.Fatal(e)
	}
	if e = f.l.RevokeAuthority(provider, revoked.Payment, "withdrawn employee authority"); e != nil {
		t.Fatal(e)
	}
	q, in := makePeriod()
	for range 2 {
		if v, e := f.l.ApprovePeriod(user, in); e != nil || v.State != "SCHEDULED" {
			t.Fatal("scheduled", v, e)
		}
	}
	// The customer names no pool: the one with the money is used, and a repeat
	// is the same approval.
	_, plain := makePeriod()
	plain.Pool, plain.Due = ids.Nil, time.Now().Add(5*time.Minute)
	for range 2 {
		if v, e := f.l.ApprovePeriod(user, plain); e != nil || v.Pool != f.cfg.PoolID || v.State != "SCHEDULED" {
			t.Fatal("pool of the wallet", v, e)
		}
	}
	bad = in
	bad.Due = bad.Due.Add(time.Second)
	if _, e = f.l.ApprovePeriod(user, bad); e == nil {
		t.Fatal("changed consent")
	}
	if _, e = f.s.CreateIntent(user, finance.IntentInput{LockedQuoteID: &q.ID, WalletID: q.PayerWalletID, AmountMinor: q.AmountMinor, Currency: q.Currency, Country: q.Jurisdiction, Category: p.Key, PolicyVersion: p.Version, EvidenceRef: q.QuoteVersion, Email: "payer@example.invalid"}, "conflict"); e == nil {
		t.Fatal("concurrent checkout")
	}
	if e = f.l.ProcessPeriods(user); e == nil {
		t.Fatal("buyer drove worker")
	}
	if e = f.l.ProcessPeriods(system()); e != nil {
		t.Fatal(e)
	}
	if r, e := f.l.ReadPeriod(user, in.Payment, nil); e != nil || r.State != "SCHEDULED" {
		t.Fatal("early debit", r, e)
	}
	time.Sleep(time.Until(in.Due.Add(100 * time.Millisecond)))
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.l.ProcessPeriods(system()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for id, state := range map[ids.ID]string{cancel.Payment: "CANCELLED", expired.Payment: "EXPIRED", revoked.Payment: "DECLINED", in.Payment: "DEBITED"} {
		v, e := f.l.ReadPeriod(user, id, nil)
		if e != nil || v.State != state || (v.Allocation != nil) != (state == "DEBITED") {
			t.Fatal("receipt", state, v, e)
		}
	}
	if _, e = f.l.ReadPeriod(user, in.Payment, &domainkit.PeriodCancel{Booking: in.Booking}); e == nil {
		t.Fatal("cancelled spent funds")
	}
	var n int
	if e = f.l.DB.QueryRow(t.Context(), "SELECT count(*) FROM wallet_spends WHERE wallet_id=$1", payer.WalletID).Scan(&n); e != nil || n != 1 {
		t.Fatal("wallet postings", n, e)
	}
	if b, e := f.l.BookingBacking(provider, in.Payment); e != nil || b.Model != "SERVICE_PERIOD" || b.Amount != in.Amount || !b.Funded || !b.Protected || len(b.Lines) != 1 || b.Lines[0].Released != 0 {
		t.Fatal("signed readback", b, e)
	}
}
