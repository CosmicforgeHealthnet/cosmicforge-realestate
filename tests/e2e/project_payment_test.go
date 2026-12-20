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

// Reuse the company's existing verified payer identity. Only the wallet is
// shared with its ordinary purchases. This charge must have its own project
// evidence, consent, beneficiary authority, quote and settlement.
func exerciseProjectInstalment(t *testing.T, p *crossEnv, b *bizEnv, seller, source string, plan domainkit.ProjectSchedule, accepted domainkit.ProjectReceipt, policy ids.ID) {
	t.Helper()
	base := source + "/payments"
	org := b.owner.org
	payables := dataOf[struct {
		Items []domainkit.ProjectPayable `json:"items"`
	}](t, b.must(b.owner, "GET", base+"/payables", nil, 200))
	var payable domainkit.ProjectPayable
	for _, line := range accepted.Handover.Outcome.Lines {
		if line.Line != plan.Lines[0].ID || len(line.Invoices) != 2 {
			continue
		}
		for _, match := range line.Invoices {
			if match.Quantity != "600" || match.Amount != 600*850000 {
				continue
			}
			for _, item := range payables.Items {
				if item.Reference != match.Order {
					continue
				}
				if payable.Reference != ids.Nil || !item.Valid() || item.Kind != domainkit.ProjectMaterial || item.Line != line.Line || item.Request != line.Request ||
					item.Invoice == nil || *item.Invoice != match.Invoice || item.EvidenceDigest != match.Digest || item.ReceiptDigest != match.Receipt || item.Amount != match.Amount {
					t.Fatal("project payables did not preserve the exact matched split invoice")
				}
				payable = item
			}
		}
	}
	if payable.Reference == ids.Nil || payable.ReceiptDigest == "" {
		t.Fatal("missing accepted 600-bag project order")
	}
	wallet := p.checked(p.signedCall(platform.BusinessOperationsService, platform.PaymentService, serviceauth.Delegation{OrganizationID: org}, "POST", "/internal/v1/wallets/ensure", map[string]any{
		"domain": platform.DomainBusinessOperations, "account_id": org, "party_kind": "ORGANIZATION", "role": "CORPORATE_OWNER", "legal_entity": "cosmicforge-ng", "currency": "NGN", "registration_ref": "property-supply:" + org.String(),
	}, "supply-"+org.String()), 200)
	payer := ids.MustParse(wallet["wallet_id"].(string))
	p.checked(p.asServiceActor(platform.VerificationService, platform.PaymentService, serviceauth.Delegation{}, "PUT", "/internal/v1/financial-identities/"+wallet["identity_id"].(string)+"/verification", map[string]any{
		"verification_ref": ids.New().String(), "state": "VERIFIED", "expires_at": time.Now().UTC().Add(2 * time.Hour),
	}), 200)

	// The active goods policy charges payer tax and deducts the seller's fee.
	const principal int64 = 50000
	const fee, tax = principal * 2 / 100, principal / 100
	amount := principal + tax
	id := ids.New()
	proposal := map[string]any{
		"charge_id": id, "reference_id": payable.Reference, "payer_wallet_id": payer, "policy_id": policy, "policy_version": "goods-test-v1",
		"phase": "INSTALLMENT", "mode": "IN_APP", "amount_minor": amount, "tax_minor": tax, "fee_minor": fee, "requires_custody": false,
		"expires_at": time.Now().UTC().Add(7 * time.Minute).Truncate(time.Microsecond),
	}
	preview := dataOf[struct {
		Charge    domainkit.ProjectCharge `json:"charge"`
		Digest    string                  `json:"approval_digest"`
		Action    string                  `json:"approval_action"`
		Operation map[string]any          `json:"operation"`
	}](t, b.must(b.owner, "POST", base+"/preview", proposal, 200))
	c := preview.Charge
	if c.ID != id || c.Approval != ids.Nil || c.Sponsor != org || c.Actor != b.owner.account || c.Project != plan.Grant.Project || c.Property != b.property ||
		c.Grant != plan.Grant.ID || c.ScheduleDigest != plan.Digest || c.HandoverDigest != accepted.Handover.Digest || c.Payable.Reference != payable.Reference ||
		c.Payable.EvidenceDigest != payable.EvidenceDigest || c.Payable.ReceiptDigest != payable.ReceiptDigest || c.PayerWallet != payer || c.Amount != amount || c.Fee != fee || c.Tax != tax ||
		c.ApprovalDigest() != preview.Digest || preview.Action != "COMMERCIAL_EXPENSE_APPROVAL" || preview.Operation["decision"] != "PAY_PROJECT_CHARGE" {
		t.Fatal("approval preview detached from the accepted project charge")
	}
	approval := b.approval(preview.Action, "finance:approve", "", &amount, "NGN", preview.Operation, "COMPANY", org)
	proposal["approval_id"], proposal["approval_digest"] = approval, preview.Digest
	proposal["amount_minor"] = amount + 1
	b.must(b.owner, "POST", base+"/authorize", proposal, 409)
	proposal["amount_minor"] = amount
	key := "project-consent-" + id.String()
	authorize := func() domainkit.ProjectCharge {
		t.Helper()
		return dataOf[domainkit.ProjectCharge](t, mustStatus(t, send(t, "POST", p.gateway+"/api/v1/business"+base+"/authorize", b.owner.access, "", proposal, key), 201))
	}
	charge := authorize()
	if !charge.Valid(time.Now().UTC()) || charge.Approval != approval || charge.ApprovalDigest() != preview.Digest || authorize().Digest != charge.Digest {
		t.Fatal("project authorization lost exact company consent on replay")
	}
	path := base + "/" + id.String()
	lookup := "/internal/v1/property-operations/business/project-authorizations/" + charge.Grant.String() + "/charges/" + id.String() + "?digest=" + charge.Digest
	mustStatus(t, p.signedCall(platform.ArtisanService, platform.PropertyOperationsService, serviceauth.Delegation{OrganizationID: ids.New()}, "GET", lookup, nil, ""), 404)
	earning := platform.VendorArtisanAPIPrefix + "/project-supply/" + payable.Reference.String() + "/earnings"
	mandate := p.checked(p.as(seller, "POST", earning, map[string]any{"source_domain": charge.Source, "sponsor_id": org, "grant_id": charge.Grant, "charge_id": id, "digest": charge.Digest}), 200)
	if mandate["authority_id"] != id.String() || mandate["digest"] != charge.Digest || mandate["earnings_ready"] != true {
		t.Fatal("wrong project beneficiary mandate")
	}
	b.must(b.approver, "POST", path+"/checkout", nil, 403)
	exerciseProjectFunding(t, p, b, path, charge)
}

type projectPaymentReceipt struct {
	Intent     ids.ID `json:"intent_id"`
	State      string `json:"collection_state"`
	Funded     bool   `json:"funding_confirmed"`
	Review     bool   `json:"remedy_review_required"`
	Refunded   int64  `json:"refunded_minor"`
	Reversed   int64  `json:"reversed_minor"`
	Pending    int64  `json:"refund_pending_minor"`
	Allocation *struct {
		ID      ids.ID `json:"allocation_id"`
		Quote   ids.ID `json:"quote_id"`
		Intent  ids.ID `json:"intent_id"`
		Policy  ids.ID `json:"policy_id"`
		Version int    `json:"version"`
		Lines   []struct {
			ID        ids.ID `json:"line_id"`
			Authority ids.ID `json:"authority_id"`
			Component string `json:"component_ref"`
			Kind      string `json:"kind"`
			Amount    int64  `json:"amount_minor"`
			Released  int64  `json:"released_minor"`
		} `json:"lines"`
	} `json:"allocation"`
}

func exerciseProjectFunding(t *testing.T, p *crossEnv, b *bizEnv, path string, c domainkit.ProjectCharge) {
	t.Helper()
	collection := dataOf[struct {
		Intent   ids.ID `json:"intent_id"`
		Wallet   ids.ID `json:"wallet_id"`
		Amount   int64  `json:"amount_minor"`
		Currency string `json:"currency"`
		URL      string `json:"checkout_url"`
	}](t, b.must(b.owner, "POST", path+"/checkout", nil, 201))
	ref := strings.TrimPrefix(collection.URL, "https://checkout.paystack.test/")
	if collection.Intent.ValidateV7() != nil || collection.Wallet != c.PayerWallet || collection.Amount != c.Amount || collection.Currency != "NGN" || ref == collection.URL || !p.paystack.pay(ref, "success") {
		t.Fatal("missing exact disposable project collection")
	}
	if res := p.paystack.webhook(t, p.gateway, p.providerAccount, "charge.success", ref); res.status >= 300 {
		t.Fatal(res.status, string(res.body))
	}
	read := func() projectPaymentReceipt {
		t.Helper()
		result := dataOf[struct {
			Charge  domainkit.ProjectCharge `json:"charge"`
			Payment projectPaymentReceipt   `json:"payment"`
		}](t, b.must(b.owner, "GET", path, nil, 200))
		v := result.Payment
		if result.Charge.Digest != c.Digest || v.Intent != collection.Intent || v.Review || v.Refunded != 0 || v.Reversed != 0 || v.Pending != 0 {
			t.Fatal("project payment did not reconcile to the approved intent")
		}
		return v
	}
	await := func(funded bool) {
		t.Helper()
		eventually(t, 90*time.Second, "verified project instalment", func() bool {
			v := read()
			if v.Allocation != nil || v.Funded && !funded {
				t.Fatal("premature project funding or allocation")
			}
			if v.State == "VERIFIED_SUCCESS" && v.Funded == funded {
				return true
			}
			time.Sleep(500 * time.Millisecond)
			return false
		})
	}
	await(false)
	b.must(b.owner, "POST", path+"/allocate", nil, 409)
	finance := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	p.checked(p.signedCall(platform.AdminService, platform.PaymentService, finance, "POST", "/internal/v1/transaction-funding", map[string]any{
		"intent_id": collection.Intent, "settlement_ref": p.paystack.settle(ref), "cash_evidence_ref": "test-bank-" + collection.Intent.String(), "approvers": []string{"finance-a", "finance-b"},
	}, ids.New().String()), 200)
	await(true)
	allocate := func() projectPaymentReceipt {
		return dataOf[projectPaymentReceipt](t, b.must(b.owner, "POST", path+"/allocate", nil, 200))
	}
	var allocation, beneficiary ids.ID
	for _, v := range []projectPaymentReceipt{allocate(), allocate(), read()} {
		a := v.Allocation
		if v.Intent != collection.Intent || v.State != "VERIFIED_SUCCESS" || !v.Funded || a == nil || a.ID.ValidateV7() != nil || a.Intent != collection.Intent || a.Quote != c.ID || a.Policy != c.Policy || a.Version != 1 || allocation != ids.Nil && allocation != a.ID {
			t.Fatal("project allocation changed on replay or source readback")
		}
		allocation = a.ID
		count := 0
		for _, line := range a.Lines {
			if line.Kind != "BENEFICIARY" {
				continue
			}
			count++
			if line.ID.ValidateV7() != nil || line.Authority != c.ID || line.Component != "payee" || line.Amount != c.Amount-c.Tax-c.Fee || line.Released != 0 || beneficiary != ids.Nil && beneficiary != line.ID {
				t.Fatal("unprotected or misdirected project material earnings")
			}
			beneficiary = line.ID
		}
		if count != 1 {
			t.Fatal("expected exactly one project seller allocation")
		}
	}
	t.Log("Project instalment independently approved, collected and funded with one protected seller allocation")
}
