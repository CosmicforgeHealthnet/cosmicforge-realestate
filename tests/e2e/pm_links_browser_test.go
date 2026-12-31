package e2e

import (
	"os"
	"regexp"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Exercise both contact proofs and independent security decisions through
// synthetic accounts. No browser receives another product's credentials.
func TestPropertyManagerLinksBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires local services, gateway and Chromium")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "links-browser.mjs" {
		t.Skip("different browser scenario")
	}
	addr := freeAddr(t)
	p := startCrossPlatformWithDelivery(t, true, "http://"+addr, true)
	manager := p.linker(platform.DomainPropertyManager, "pm.security@links.cross")
	artisan := p.linker(platform.DomainArtisan, "worker.security@links.cross")
	buyer := p.linker(platform.DomainMarketplace, "phone.security@links.cross")
	stranger := p.linker(platform.DomainMarketplace, "unfamiliar@links.cross")
	expert := p.linker(platform.DomainProfessionalServices, "expert.security@links.cross")
	staff, _, factor := p.staffMember("platform1")
	phone := testPhone(buyer.email)
	sent := p.link(buyer, "POST", "/auth/contact", fields{"phone": phone}, 202)
	mustStatus(t, p.linkCall(buyer, "POST", "/auth/contact/verify", fields{"challenge_id": sent["challenge_id"], "code": p.capturedCode(phone)}, "e2e-"+ids.New().String()), 204)
	p.link(buyer, "GET", "/me/ownesto-id", nil, 200)
	var linkID string
	check := func(who *linker, state string) fields {
		t.Helper()
		rows := p.linkList(who, "/account-links")
		if len(rows) != 1 || rows[0]["id"] != linkID || rows[0]["state"] != state {
			t.Fatal("unexpected link state", state)
		}
		return rows[0]
	}
	none := func(who *linker) {
		t.Helper()
		if len(p.linkList(who, "/account-links")) != 0 {
			t.Fatal("unexpected active link")
		}
	}
	runWithCounterparties(t, p.platformEnv, manager.email, addr, "links-browser.mjs", []counterparty{
		{"email", func() string { return p.captured(artisan.email, regexp.MustCompile(`enter the code (\d{6})`)) }},
		{"approve", func() string {
			none(manager)
			none(artisan)
			linkID = p.approveLink(artisan, manager.id)
			check(manager, "ACTIVE")
			return ""
		}},
		{"review", func() string {
			check(artisan, "SUSPENDED")
			item := check(manager, "SUSPENDED")
			if item["can_restore"] == true {
				t.Fatal("offered restoration before review")
			}
			res := p.linkCall(manager, "POST", "/account-links/"+linkID+"/restore", fields{"version": item["version"]}, "e2e-"+ids.New().String())
			if res.status < 400 {
				t.Fatal("restored before review")
			}
			mustStatus(t, adminRequest(t, p.gateway, staff, "POST", "/account-links/"+linkID+"/decision", fields{"decision": "CLEAR", "reason": "PERSON_CONFIRMED"}, factor.code(t), "e2e-"+ids.New().String()), 200)
			return ""
		}},
		{"restored", func() string { check(artisan, "ACTIVE"); check(manager, "ACTIVE"); return "" }},
		{"phone", func() string {
			none(manager)
			none(artisan)
			return p.captured(phone, regexp.MustCompile(`Ownesto: (\d{6}) confirms`))
		}},
		{"pending", func() string { p.asked(buyer, manager.id); none(manager); none(buyer); return "" }},
		{"incoming", func() string {
			none(manager)
			none(buyer)
			p.link(expert, "POST", "/link-requests", toOther(manager, "id"), 202)
			p.asked(manager, expert.id)
			return ""
		}},
		{"unknown", func() string {
			none(manager)
			none(expert)
			p.link(stranger, "POST", "/link-requests", toOther(manager, "id"), 202)
			p.asked(manager, stranger.id)
			return ""
		}},
		{"done", func() string {
			none(manager)
			none(stranger)
			if len(p.linkList(manager, "/account-links/history")) == 0 {
				t.Fatal("no history")
			}
			return ""
		}},
	}, "PM_TEST_ARTISAN="+artisan.email, "PM_TEST_PHONE="+phone, "PM_TEST_OWN="+manager.id)
}
