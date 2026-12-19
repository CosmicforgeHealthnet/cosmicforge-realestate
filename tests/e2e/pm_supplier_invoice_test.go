package e2e

import (
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// A manager can request goods. The payer is the source organisation, with a
// separate approval covering the exact amount, tax, invoice and order.
func exerciseManagerInvoice(t *testing.T, p *crossEnv, b *bizEnv, seller string, purchase managerPurchase, policy ids.ID) {
	t.Helper()
	exerciseBusinessInvoice(t, p, b, seller, purchase.id, policy, 850000, &purchase)
}

// The same signed checkout must reconcile the delegated PO and the hotel's
// directly approved wholesale order. Only the original mandate may file
// the delegated warranty.
func exerciseBusinessInvoice(t *testing.T, p *crossEnv, b *bizEnv, seller string, source, policy ids.ID, gross int64, purchase *managerPurchase) {
	t.Helper()
	tax, fee := gross/100, gross*2/100
	amount := gross + tax
	orderPath := "/supply/orders/" + source.String()
	read := func() domainkit.SupplyOrder {
		return dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "GET", orderPath, nil, 200))
	}
	order := read()
	if order.State != "ACCEPTED" || order.Provider == nil || order.Provider.Invoice != nil || order.Terms.Amount != amount || order.Terms.Tax != tax || order.Payment != nil {
		t.Fatal("expected an accepted, unpaid managed purchase")
	}
	b.must(b.owner, "GET", orderPath+"/payment", nil, 409)
	issue := platform.VendorArtisanAPIPrefix + "/vendor/managed-supply/" + order.Provider.ID.String() + "/invoice"
	invoice := dataOf[domainkit.SupplyInvoice](t, mustStatus(t, p.as(seller, "POST", issue, map[string]any{"version": order.Provider.Version}), 201))
	mustStatus(t, p.as(seller, "POST", issue, map[string]any{"version": order.Provider.Version}), 409)
	if invoice.Command != source || invoice.Amount != amount || invoice.Tax != tax || invoice.Fee != fee || invoice.Policy != policy {
		t.Fatal("invoice differs from tax-inclusive purchase")
	}
	// The worker can already have reconciled a new Provider version.
	refresh := func() domainkit.SupplyOrder {
		t.Helper()
		for i := 0; i < 3; i++ {
			v := read()
			b.stepUp(b.owner)
			res := b.call(b.owner, "POST", orderPath+"/reconcile", map[string]any{"version": v.Version})
			if res.status == 409 {
				continue
			}
			return dataOf[domainkit.SupplyOrder](t, mustStatus(t, res, 200))
		}
		t.Fatal("unable to reconcile managed purchase")
		return domainkit.SupplyOrder{}
	}
	order = refresh()
	if order.Provider == nil || order.Provider.Invoice == nil || !order.Provider.Invoice.Valid(order) || order.Provider.Invoice.Digest != invoice.Digest {
		t.Fatal("missing invoice reconciliation")
	}
	checkout := domainkit.SupplyCheckout{Version: order.Version, Digest: invoice.Digest, Email: b.owner.email}
	b.must(b.owner, "POST", orderPath+"/checkout", checkout, 409)
	decision := map[string]any{"version": order.Version, "action": "PAY", "digest": invoice.Digest}
	b.must(b.owner, "POST", orderPath+"/approve", decision, 403)
	op := map[string]any{"supply_order_id": source, "digest": invoice.Digest, "decision": "PAY", "version": order.Version}
	total := int64(amount)
	decision["approval_id"] = b.approval("COMMERCIAL_EXPENSE_APPROVAL", "finance:approve", "", &total, "NGN", op, "COMPANY", b.owner.org)
	approved := dataOf[domainkit.SupplyOrder](t, b.must(b.owner, "POST", orderPath+"/approve", decision, 200))
	if approved.PaymentApproval == nil || approved.PaymentDigest != invoice.Digest || approved.Payment != nil {
		t.Fatal("wrong payment approval")
	}
	checkout.Version = approved.Version
	b.must(b.approver, "POST", orderPath+"/checkout", checkout, 403)
	checkout.Digest = order.Digest
	b.must(b.owner, "POST", orderPath+"/checkout", checkout, 409)
	checkout.Digest = invoice.Digest
	collection := dataOf[domainkit.SupplyCheckoutResult](t, b.must(b.owner, "POST", orderPath+"/checkout", checkout, 200))
	if collection.Intent == ids.Nil || collection.Amount != amount || collection.Currency != "NGN" || collection.Checkout == nil {
		t.Fatal("missing corporate collection")
	}
	b.must(b.owner, "POST", orderPath+"/checkout", checkout, 409)
	ref := strings.TrimPrefix(*collection.Checkout, "https://checkout.paystack.test/")
	if ref == *collection.Checkout || !p.paystack.pay(ref, "success") {
		t.Fatal("missing disposable corporate payment")
	}
	if res := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); res.status >= 300 {
		t.Fatal(res.status, string(res.body))
	}
	// A charge webhook is collection evidence only. Settlement must be
	// independently observed before Business can report available backing.
	verified := func() domainkit.SupplyPayment {
		v := dataOf[domainkit.SupplyPayment](t, b.must(b.owner, "GET", orderPath+"/payment", nil, 200))
		if v.Intent != collection.Intent || v.Amount != amount || v.Currency != "NGN" || v.Refunded != 0 || v.Reversed != 0 {
			t.Fatal("unexpected corporate payment readback")
		}
		return v
	}
	eventually(t, 90*time.Second, "verified corporate charge", func() bool {
		v := verified()
		if v.Funded || v.Allocation != nil {
			t.Fatal("unsettled collection was reported funded")
		}
		if v.State == "VERIFIED_SUCCESS" {
			return true
		}
		time.Sleep(500 * time.Millisecond)
		return false
	})
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", map[string]any{"intent_id": collection.Intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-bank-" + collection.Intent.String(), "approvers": []string{"finance-a", "finance-b"}}, ids.New().String()), 200)
	eventually(t, 90*time.Second, "corporate material funding", func() bool {
		v := verified()
		if v.State == "VERIFIED_SUCCESS" && v.Funded {
			return true
		}
		time.Sleep(500 * time.Millisecond)
		return false
	})
	paid := refresh()
	if paid.Payment == nil || paid.Payment.Intent != collection.Intent || paid.Payment.State != "VERIFIED_SUCCESS" || !paid.Payment.Funded || paid.State != "ACCEPTED" {
		t.Fatal("source did not retain the verified corporate payment")
	}
	a := paid.Payment.Allocation
	if a == nil || a.ID.ValidateV7() != nil || a.Seller != gross-fee || a.Released != 0 || a.Version != 1 {
		t.Fatal("protected allocation does not match the approved invoice")
	}
	if v := verified(); v.Allocation == nil || *v.Allocation != *a {
		t.Fatal("allocation changed across independent receipt reads")
	}
	if purchase == nil {
		if !paid.Direct || paid.Terms.WholesaleBook == nil || invoice.WholesaleBook == nil || *paid.Terms.WholesaleBook != *invoice.WholesaleBook {
			t.Fatal("missing approved wholesale price on invoice")
		}
		t.Log("Hotel wholesale PO funded and verified against the signed supplier allocation")
		return
	}
	t.Log("PM purchase funded and allocated to supplier with tax and fee retained, no release")
	exerciseManagerWarranty(t, p, b, seller, *purchase, paid)
	if v := verified(); v.Allocation == nil || *v.Allocation != *a {
		t.Fatal("warranty acknowledgment changed protected funds")
	}
}
