package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/lifecycle"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestCarrierInvoice(t *testing.T) { exerciseCheckoutAllocation(t, true, false, true) }

func exerciseCarrierInvoice(t *testing.T, f *lifeFixture, seller context.Context, order, original ids.ID) {
	t.Helper()
	p := makePolicy("COMMERCE_DELIVERY")
	p.ContractType, p.Product = "PROOF_OF_DELIVERY", "FREIGHT"
	p.Schedules = []string{"ONE_TIME"}
	p.Conditions = []string{"ACCEPTANCE", "DELIVERY"}
	p.EvidenceServices = []string{string(platform.ArtisanService)}
	p.ComponentTaxes = []lifecycle.ComponentFee{fixtureTax("DELIVERY", 100)}
	p.ComponentFees = []lifecycle.ComponentFee{{Component: "DELIVERY", Bearer: "BENEFICIARY", Base: "COMPONENT_GROSS", ContractRef: "test", Rate: money.Rate{BPS: 700, CapMinor: 125, Rounding: "HALF_UP"}}}
	if _, e := f.l.PutPolicy(admin(), p); e != nil {
		t.Fatal(e)
	}
	id := ids.New()
	d := domainkit.DeliveryTerms{Payment: id, Invoice: id, Order: order, Job: ids.New(), Carrier: ids.New(), Proof: ids.New(), Agreement: strings.Repeat("a", 64), Policy: p.ID, Version: p.Version, Amount: 2525, Tax: 25, Fee: 125, Expires: time.Now().UTC().Add(10 * time.Minute)}
	carrier := serviceauth.WithPrincipal(t.Context(), serviceauth.Principal{Service: platform.ArtisanService, Delegation: serviceauth.Delegation{ActorID: ids.New(), ActorDomain: "artisan", OrganizationID: d.Carrier}})
	w, e := f.s.EnsureWallet(carrier, core.Provision{Domain: "artisan", AccountID: d.Carrier, Role: "SERVICE_COMPANY", PartyKind: "ORGANIZATION", LegalEntity: f.w.LegalEntity, Currency: "NGN", RegistrationRef: "carrier"})
	if e != nil {
		t.Fatal(e)
	}
	if e = f.s.Verification(verifier(), w.IdentityID, w.IdentityID.String(), "VERIFIED", time.Now().Add(time.Hour)); e != nil {
		t.Fatal(e)
	}
	a := f.authority
	a.ID, a.Role, a.Domain, a.OwnershipBPS = d.Payment, "SERVICE_COMPANY", "artisan", 0
	a.WalletID = &w.WalletID
	a.LegalPartyRef = "artisan:" + d.Carrier.String()
	a.BusinessRef, a.MandateRef, a.MaxMinor = "delivery:"+d.Job.String(), "freight:"+d.Digest(), 2375
	a.Components = []string{"DELIVERY"}
	cmd := domainkit.DeliveryCollection{Terms: d, Action: "COLLECT", Consent: d.Digest(), Email: "seller@example.invalid"}
	if _, e = f.l.CollectDelivery(seller, cmd); e == nil {
		t.Fatal("missing carrier mandate")
	}
	if _, e = f.l.PutAuthority(carrier, a); e != nil {
		t.Fatal(e)
	}
	for _, actor := range []context.Context{carrier, f.user, admin()} {
		if _, e = f.l.CollectDelivery(actor, cmd); e == nil {
			t.Fatal("not seller")
		}
	}
	for _, change := range []func(*domainkit.DeliveryTerms){
		func(t *domainkit.DeliveryTerms) { t.Proof = ids.New() }, func(t *domainkit.DeliveryTerms) { t.Carrier = ids.New() }, func(t *domainkit.DeliveryTerms) { t.Tax = 0 }, func(t *domainkit.DeliveryTerms) { t.Order = ids.New() },
	} {
		bad := cmd
		change(&bad.Terms)
		bad.Consent = bad.Terms.Digest()
		if _, e = f.l.CollectDelivery(seller, bad); e == nil {
			t.Fatal("substituted freight")
		}
	}
	paused := cmd
	paused.Email = ""
	if _, e = f.l.CollectDelivery(seller, paused); e == nil {
		t.Fatal("missing seller contact")
	}
	if b, e := f.l.DeliveryBacking(seller, id); e != nil || b.State != "AUTHORIZED" || b.Intent != nil {
		t.Fatal("failed initialization stranded approval", b, e)
	}
	b, e := f.l.CollectDelivery(seller, cmd)
	if e != nil || b.Intent == nil || *b.Intent == original || b.State != "PENDING" {
		t.Fatal("seller collect", b, e)
	}
	again, e := f.l.CollectDelivery(seller, cmd)
	if e != nil || again.Intent == nil || *again.Intent != *b.Intent {
		t.Fatal("duplicate freight payment", again, e)
	}
	if _, e = f.l.DeliveryBacking(f.user, id); e == nil {
		t.Fatal("buyer saw carrier settlement")
	}
	i, e := f.s.GetIntent(seller, *b.Intent)
	if e != nil {
		t.Fatal(e)
	}
	f.fake.success(i)
	if _, e = f.s.VerifyIntent(seller, i.ID); e != nil {
		t.Fatal(e)
	}
	cmd.Action = "CHECK"
	b, e = f.l.CollectDelivery(seller, cmd)
	if e != nil || b.Allocation == nil || b.State != "PENDING" || b.Fee != 125 || b.Tax != 25 {
		t.Fatal("protected delivery", b, e)
	}
	cmd.Action = "RELEASE"
	if _, e = f.l.CollectDelivery(seller, cmd); e == nil {
		t.Fatal("unfunded carrier release")
	}
	f.intent = i
	f.p.charge, e = f.fake.VerifyCharge(system(), i.Reference)
	if e != nil {
		t.Fatal(e)
	}
	f.fund(t)
	if _, e = f.l.CollectDelivery(carrier, cmd); e == nil {
		t.Fatal("carrier self-release")
	}
	for range 2 {
		b, e = f.l.CollectDelivery(seller, cmd)
		if e != nil || b.State != "RELEASED" || b.Released != 2375 {
			t.Fatal("carrier release", b, e)
		}
	}
	report, e := f.l.PolicyRevenue(admin(), p.ID)
	if e != nil || len(report.Items) != 1 || report.Items[0].Commission != 125 || report.Items[0].Beneficiaries != 2375 || report.Items[0].GMV != 2500 {
		t.Fatal("carrier revenue", report, e)
	}
}
