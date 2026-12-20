package e2e

import (
	"bytes"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// The seller nominates a verified Owner-domain recipient by email. A
// Marketplace buyer's offer or milestone confirmation grants no title rights.
func (p *platformEnv) landSaleTransfer(seller string, property ids.ID, sale string, buyer, admin serviceauth.Delegation) func() {
	t := p.t
	t.Helper()
	const base = "/api/v1/owner"
	recipient, _ := p.activeOwner(t)
	email := p.checked(p.asUser(recipient, "GET", base+"/me", nil, ""), 200)["email"].(string)
	open := func(to string) response {
		return p.asUser(seller, "POST", base+"/transactions/sales/"+sale+"/ownership-transfer", map[string]string{
			"to_email": to, "reason": "Completed sale",
		}, ids.New().String())
	}
	if r := open(email); r.status != 409 || !strings.Contains(string(r.body), "SALE_NOT_COMPLETED") {
		t.Fatalf("transfer before closing: %d %s", r.status, r.body)
	}

	// Only run the remaining assertions after the original sale has completed
	// and its withdrawn listing has survived an API restart.
	return func() {
		path := "/properties/" + property.String()
		read := func(token, suffix string) map[string]any {
			return p.checked(p.asUser(token, "GET", base+path+suffix, nil, ""), 200)
		}
		checkOwner := func(token, status string) {
			t.Helper()
			view := read(token, "")
			title, _ := view["ownership"].(map[string]any)
			if view["my_role"] != "OWNER" || view["status"] != "ACTIVE" || title["status"] != status {
				t.Fatalf("expected active owner with %s title, got role %v property %v title %v", status, view["my_role"], view["status"], title["status"])
			}
		}
		checkOwner(seller, "VERIFIED")
		if read(seller, "/ownership")["transfer"] != nil {
			t.Fatal("sale completion opened a title case without a seller request")
		}

		invitation := p.checked(open(email), 201)
		caseID := idOf(invitation)
		checkCase := func(v map[string]any, status string) {
			t.Helper()
			if v["id"] != caseID || v["property_id"] != property.String() || v["sale_id"] != sale || v["case_type"] != "SALE" || v["status"] != status {
				t.Fatalf("wrong sale or property, or expected %s transfer, got %v", status, v["status"])
			}
		}
		checkCase(invitation, "OPEN")
		checkCase(p.checked(open(email), 201), "OPEN")
		if r := open("other-" + ids.New().String() + "@example.com"); r.status != 409 || !strings.Contains(string(r.body), "SALE_TRANSFER_EXISTS") {
			t.Fatalf("conflicting recipient: %d %s", r.status, r.body)
		}
		transfer := "/ownership-transfers/" + caseID
		if r := p.asUser(recipient, "POST", base+transfer+"/accept", nil, ids.New().String()); r.status != 422 || !strings.Contains(string(r.body), "IDENTITY_VERIFICATION_REQUIRED") {
			t.Fatalf("recipient without verified identity: %d %s", r.status, r.body)
		}

		pdf := func(label string) []byte {
			return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(label+" "+caseID+" "), 200)...)
		}
		doc := p.upload(t, recipient, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("recipient identity"))
		p.checked(p.asUser(recipient, "POST", base+"/verification", map[string]any{
			"evidence": []map[string]any{{"media_id": doc, "evidence_type": "ID_DOCUMENT_FRONT"}},
		}, ids.New().String()), 201)
		testkit.Eventually(t, 45*time.Second, func() bool {
			r := p.asUser(recipient, "GET", base+"/verification", nil, "")
			return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
		}, "recipient identity never verified")
		var incoming []map[string]any
		r := p.asUser(recipient, "GET", base+"/ownership-transfers/incoming", nil, "")
		if r.status != 200 {
			t.Fatalf("incoming transfers: %d %s", r.status, r.body)
		}
		r.data(t, &incoming)
		if len(incoming) != 1 {
			t.Fatalf("got %d incoming transfers for the new recipient", len(incoming))
		}
		checkCase(incoming[0], "OPEN")
		if r := p.asUser(seller, "POST", base+transfer+"/accept", nil, ids.New().String()); r.status != 404 {
			t.Fatalf("seller accepting the buyer invitation: %d", r.status)
		}
		checkCase(p.ownerCommand(recipient, transfer+"/accept", nil), "EVIDENCE_PENDING")
		deed := p.upload(t, seller, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("new deed"))
		checkCase(p.ownerCommand(seller, path+"/ownership-transfer/submit", map[string]any{
			"documents": []map[string]any{{"media_id": deed, "document_type": "DEED_OF_ASSIGNMENT"}},
		}), "UNDER_REVIEW")

		// Use the fixture signers to exercise the source's caller boundary.
		decision := map[string]string{"decision": "APPROVE", "note": "Fixture evidence reviewed"}
		if r := p.actor(platform.MarketplaceService, buyer, "POST", transfer+"/decision", decision); r.status != 403 {
			t.Fatalf("Marketplace buyer deciding a transfer: %d", r.status)
		}
		if r := p.asUser(recipient, "GET", base+path, nil, ""); r.status != 404 {
			t.Fatalf("recipient property access before approval: %d", r.status)
		}
		pending, _ := read(seller, "/ownership")["transfer"].(map[string]any)
		checkCase(pending, "UNDER_REVIEW")
		checkCase(p.checked(p.actor(platform.AdminService, admin, "POST", transfer+"/decision", decision), 200), "COMPLETED")
		checkOwner(recipient, "DRAFT")
		title := read(recipient, "/ownership")
		completed, _ := title["transfer"].(map[string]any)
		checkCase(completed, "COMPLETED")
		records, _ := title["previous_records"].([]any)
		if len(records) != 1 || records[0].(map[string]any)["status"] != "TRANSFERRED" {
			t.Fatal("buyer readback missing the prior transferred title")
		}
		if r := p.asUser(seller, "GET", base+path, nil, ""); r.status != 404 {
			t.Fatalf("former owner retained property access: %d", r.status)
		}
		if r := open(email); r.status != 404 {
			t.Fatalf("former owner retained sale authority: %d", r.status)
		}
	}
}
