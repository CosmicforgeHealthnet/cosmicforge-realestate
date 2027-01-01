package e2e

import (
	"database/sql"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// linker is one account in one application.
type linker struct {
	domain           platform.Domain
	email, id, token string
	user             *bizUser // property operations keeps its own session
}

func (p *crossEnv) linker(domain platform.Domain, email string) *linker {
	p.t.Helper()
	l := &linker{domain: domain, email: email}
	if domain == platform.DomainPropertyOperations {
		l.user = p.personAt(email, "Ada Person")
	} else {
		l.token, _ = p.domainUser(domain, email)
	}
	eventually(p.t, 30*time.Second, "an Ownesto ID for "+email, func() bool {
		own := p.link(l, "GET", "/me/ownesto-id", nil, 200)
		l.id, _ = own["ownesto_id"].(string)
		return own["status"] == "ASSIGNED"
	})
	return l
}

func (p *crossEnv) linkCall(l *linker, method, path string, body any, key string) response {
	p.t.Helper()
	token := l.token
	if l.user != nil {
		token = l.user.current(p)
	}
	return send(p.t, method, p.gateway+"/api/v1/"+string(l.domain)+path, token, "", body, key)
}

func (p *crossEnv) link(l *linker, method, path string, body any, status int) fields {
	p.t.Helper()
	out := fields{}
	mustStatus(p.t, p.linkCall(l, method, path, body, "e2e-"+ids.New().String()), status).data(p.t, &out)
	return out
}

func (p *crossEnv) linkList(l *linker, path string) (out []fields) {
	p.t.Helper()
	mustStatus(p.t, p.linkCall(l, "GET", path, nil, ""), 200).data(p.t, &out)
	return out
}

// asked waits for the one open request an account received.
func (p *crossEnv) asked(l *linker, from string) fields {
	p.t.Helper()
	var found fields
	eventually(p.t, 15*time.Second, "a request from "+from+" in "+string(l.domain), func() bool {
		for _, r := range p.linkList(l, "/link-requests?direction=incoming") {
			if r["state"] == "PENDING" && r["ownesto_id"] == from {
				found = r
			}
		}
		return found != nil
	})
	return found
}

func (p *crossEnv) approveLink(by *linker, from string) string {
	p.t.Helper()
	r := p.asked(by, from)
	done := p.link(by, "POST", "/link-requests/"+r["id"].(string)+"/approve", fields{"version": r["version"], "consent_hash": r["consent_hash"]}, 200)
	return done["link"].(fields)["id"].(string)
}

func toOther(to *linker, by string) fields {
	in := fields{"target_product": to.domain, "purpose": "Use my own accounts together", "scopes": []string{"identity.status", "profile.basic"}}
	switch by {
	case "id":
		in["ownesto_id"] = to.id
	case "email":
		in["email"] = to.email
	}
	return in
}

// TestAccountLinksAcrossServices links accounts of all five applications
// through the gateway and the real services: by Ownesto ID, email address and
// phone number, also when the contact differs, with refusal, expiry, replay,
// races, a message that cannot be sent, a report that staff look into, a
// suspended account and the end of a link.
func TestAccountLinksAcrossServices(t *testing.T) {
	p := startCrossPlatformWithDelivery(t, true, "", true)
	ada := p.linker(platform.DomainMarketplace, "ada@links.cross")
	owner := p.linker(platform.DomainPropertyOperations, "ada.home@links.cross")
	manager := p.linker(platform.DomainPropertyManager, "ada@links.cross")
	artisan := p.linker(platform.DomainArtisan, "ada.works@links.cross")
	expert := p.linker(platform.DomainProfessionalServices, "ada.plans@links.cross")
	stranger := p.linker(platform.DomainMarketplace, "bola@links.cross")
	seen := map[string]bool{}
	for _, l := range []*linker{ada, owner, manager, artisan, expert, stranger} {
		if len(l.id) != 10 || seen[l.id] {
			t.Fatalf("%s has the Ownesto ID %q", l.email, l.id)
		}
		seen[l.id] = true
	}

	// The customer confirms the phone, so that messages also reach it.
	phone := testPhone(ada.email)
	sent := p.link(ada, "POST", "/auth/contact", fields{"phone": phone}, 202)
	mustStatus(t, p.linkCall(ada, "POST", "/auth/contact/verify", fields{"challenge_id": sent["challenge_id"], "code": p.capturedCode(phone)}, "e2e-"+ids.New().String()), 204)

	p.link(ada, "GET", "/me/ownesto-id", nil, 200) // reports the new number at once

	staff, _, factor := p.staffMember("platform1")
	records := func(view, query string) []fields {
		t.Helper()
		var page struct {
			Items []fields `json:"items"`
		}
		mustStatus(t, p.as(staff, "GET", "/api/v1/admin/records/"+string(platform.VerificationService)+"/"+view+"?"+query, nil), 200).data(t, &page)
		return page.Items
	}

	var home string
	t.Run("an Ownesto ID finds the account and only its approval links it", func(t *testing.T) {
		key := "e2e-" + ids.New().String()
		in := toOther(owner, "id")
		first := p.linkCall(ada, "POST", "/link-requests", in, key)
		mustStatus(t, first, 202)
		if again := p.linkCall(ada, "POST", "/link-requests", in, key); again.status != 202 || string(again.body) != string(first.body) {
			t.Fatalf("the same request again: %d %s, want %s", again.status, again.body, first.body)
		}
		if n := len(p.linkList(ada, "/account-links")) + len(p.linkList(owner, "/account-links")); n != 0 {
			t.Fatal("linked before anybody approved")
		}
		r := p.asked(owner, ada.id)
		if s, _ := r["masked_name"].(string); s == "" || strings.Contains(string(mustStatus(t, p.linkCall(owner, "GET", "/link-requests", nil, ""), 200).body), ada.email) {
			t.Fatalf("the request shows %v", r)
		}
		path := "/link-requests/" + r["id"].(string) + "/approve"
		if res := p.linkCall(ada, "POST", path, fields{"version": r["version"], "consent_hash": r["consent_hash"]}, "e2e-"+ids.New().String()); res.status != 403 {
			t.Fatalf("the requester approved its own request: %d %s", res.status, res.body)
		}
		if res := p.linkCall(owner, "POST", path, fields{"version": r["version"], "consent_hash": strings.Repeat("0", 64)}, "e2e-"+ids.New().String()); res.status < 400 {
			t.Fatalf("approved something that was not shown: %s", res.body)
		}
		home = p.approveLink(owner, ada.id)
		if again := p.link(owner, "POST", path, fields{"version": r["version"], "consent_hash": r["consent_hash"]}, 200)["link"].(fields); again["id"] != home || again["version"] != float64(1) {
			t.Fatalf("a second approval changed something: %v", again)
		}
		if res := p.linkCall(owner, "POST", strings.Replace(path, "/approve", "/reject", 1), fields{"version": r["version"]}, "e2e-"+ids.New().String()); res.status != 409 {
			t.Fatalf("rejected what was approved: %d %s", res.status, res.body)
		}
		for _, l := range []*linker{ada, owner} {
			links := p.linkList(l, "/account-links")
			if len(links) != 1 || links[0]["id"] != home || links[0]["state"] != "ACTIVE" {
				t.Fatalf("%s sees %v", l.domain, links)
			}
			eventually(t, 30*time.Second, "an in-app message in "+string(l.domain), func() bool {
				return slices.ContainsFunc(p.linkList(l, "/account-links/notices"), func(n fields) bool { return n["action"] == "APPROVED" })
			})
			p.captured(l.email, regexp.MustCompile(`(Connected accounts)`))
		}
		p.captured(phone, regexp.MustCompile(`(Connected accounts)`))
		eventually(t, 90*time.Second, "the state of every message", func() bool {
			state := map[string]string{}
			for _, a := range records("ownesto-alerts", "limit=100") {
				if a["action"] == "APPROVED" {
					reason, _ := a["reason"].(string)
					state[a["ownesto_id"].(string)+" "+a["channel"].(string)] = a["state"].(string) + reason
				}
			}
			// The owner never confirmed a phone number: that is said, not hidden.
			return len(state) == 6 && state[owner.id+" SMS"] == "UNAVAILABLENO_CONFIRMED_PHONE" && slices.Contains([]string{"SENT", "DELIVERED"}, state[owner.id+" EMAIL"]) && slices.Contains([]string{"SENT", "DELIVERED"}, state[ada.id+" SMS"])
		})
	})

	t.Run("nobody learns who has an account", func(t *testing.T) {
		shape := func(in fields) string {
			r := p.link(stranger, "POST", "/link-requests", in, 202)
			var keys []string
			for k := range r {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			return r["state"].(string) + strings.Join(keys, ",")
		}
		real, wrong := toOther(expert, "id"), toOther(expert, "id")
		wrong["ownesto_id"] = "Z2Z2Z2Z2Z2"
		if a, b := shape(real), shape(wrong); a != b {
			t.Fatalf("a real account answers %s, none answers %s", a, b)
		}
		if res := p.linkCall(stranger, "POST", "/link-requests", toOther(manager, "email"), "e2e-"+ids.New().String()); res.status != 403 && res.status != 422 && res.status != 409 {
			t.Fatalf("searched by somebody else's address: %d %s", res.status, res.body)
		}
	})

	t.Run("the same address is found but never linked by itself, and may refuse", func(t *testing.T) {
		if len(p.linkList(manager, "/account-links")) != 0 {
			t.Fatal("the same address linked by itself")
		}
		p.link(ada, "POST", "/link-requests", toOther(manager, "email"), 202)
		r := p.asked(manager, ada.id)
		p.link(manager, "POST", "/link-requests/"+r["id"].(string)+"/reject", fields{"version": r["version"]}, 200)
		if len(p.linkList(manager, "/account-links")) != 0 {
			t.Fatal("a refused request linked")
		}
	})

	t.Run("a different address or phone number is proved first", func(t *testing.T) {
		in := toOther(artisan, "email")
		sent := p.link(ada, "POST", "/link-requests/contact-codes", fields{"email": artisan.email}, 202)
		code := p.captured(artisan.email, regexp.MustCompile(`enter the code (\d{6})`))
		in["contact_challenge_id"] = p.link(ada, "POST", "/link-requests/contact-codes/verify", fields{"challenge_id": sent["challenge_id"], "code": code}, 200)["contact_challenge_id"]
		p.link(ada, "POST", "/link-requests", in, 202)
		p.approveLink(artisan, ada.id)

		in = toOther(ada, "")
		in["phone"] = phone
		sent = p.link(expert, "POST", "/link-requests/contact-codes", fields{"phone": phone}, 202)
		code = p.captured(phone, regexp.MustCompile(`Ownesto: (\d{6}) confirms`))
		in["contact_challenge_id"] = p.link(expert, "POST", "/link-requests/contact-codes/verify", fields{"challenge_id": sent["challenge_id"], "code": code}, 200)["contact_challenge_id"]
		p.link(expert, "POST", "/link-requests", in, 202)
		p.approveLink(ada, expert.id)
		if n := len(p.linkList(ada, "/account-links")); n != 3 {
			t.Fatalf("the customer has %d links", n)
		}
		// Links are not passed on: the owner is still linked with one account only.
		if n := len(p.linkList(owner, "/account-links")); n != 1 {
			t.Fatalf("a link opened another one: %d", n)
		}
	})

	t.Run("two requests at once make one, and it expires", func(t *testing.T) {
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				p.linkCall(manager, "POST", "/link-requests", toOther(artisan, "id"), "e2e-"+ids.New().String())
			})
		}
		wg.Wait()
		r := p.asked(artisan, manager.id)
		if n := len(p.linkList(artisan, "/link-requests?direction=incoming")); n != 2 { // with the customer's from before
			t.Fatalf("%d requests", n)
		}
		db, err := sql.Open("pgx", p.dbs[platform.VerificationService])
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err = db.Exec(`UPDATE ownesto_link_requests SET created_at=created_at-interval '1 hour',expires_at=expires_at-interval '1 hour' WHERE id=$1`, r["id"]); err != nil {
			t.Fatal(err)
		}
		if res := p.linkCall(artisan, "POST", "/link-requests/"+r["id"].(string)+"/approve", fields{"version": r["version"], "consent_hash": r["consent_hash"]}, "e2e-"+ids.New().String()); res.status != 409 && res.status != 410 {
			t.Fatalf("approved after it expired: %d %s", res.status, res.body)
		}
	})

	t.Run("the customer withdraws, refuses, reports and ends links", func(t *testing.T) {
		ends := func(l *linker, want int, path string, v fields, more fields) fields {
			t.Helper()
			in := fields{"version": v["version"]}
			for k, x := range more {
				in[k] = x
			}
			r := p.linkCall(l, "POST", path, in, "e2e-"+ids.New().String())
			if r.status != want {
				t.Fatalf("%s returned %d, want %d: %s", path, r.status, want, r.body)
			}
			out := fields{}
			if want < 300 {
				r.data(t, &out)
			}
			return out
		}
		in := func(l *linker, direction string, id any) fields {
			t.Helper()
			for _, r := range p.linkList(l, "/link-requests?direction="+direction) {
				if id == nil && r["state"] == "PENDING" || id != nil && r["id"] == id {
					return r
				}
			}
			return nil
		}
		cara := p.linker(platform.DomainMarketplace, "cara@links.cross")
		shop := p.linker(platform.DomainArtisan, "cara.works@links.cross")
		nosy := p.linker(platform.DomainArtisan, "nosy@links.cross")

		// A request is withdrawn by who sent it, once.
		p.link(cara, "POST", "/link-requests", toOther(shop, "id"), 202)
		sent := in(cara, "outgoing", nil)
		path := "/link-requests/" + idIn(sent)
		ends(nosy, 404, path+"/cancel", sent, nil)
		ends(shop, 403, path+"/cancel", sent, nil)
		ends(cara, 200, path+"/cancel", sent, nil)
		if again := ends(cara, 200, path+"/cancel", in(cara, "outgoing", sent["id"]), nil); again["request"].(fields)["state"] != "CANCELLED" {
			t.Fatalf("a second cancel changed something: %v", again)
		}
		if r := p.linkCall(shop, "POST", path+"/approve", fields{"version": sent["version"], "consent_hash": sent["consent_hash"]}, "e2e-"+ids.New().String()); r.status < 400 {
			t.Fatalf("approved what was withdrawn: %s", r.body)
		}

		// The customer refuses one request and reports the next one.
		p.link(nosy, "POST", "/link-requests", toOther(cara, "id"), 202)
		asked := p.asked(cara, nosy.id)
		ends(cara, 200, "/link-requests/"+idIn(asked)+"/reject", asked, nil)
		p.link(shop, "POST", "/link-requests", toOther(cara, "id"), 202)
		friend := p.asked(cara, shop.id)
		linked := p.link(cara, "POST", "/link-requests/"+idIn(friend)+"/approve", fields{"version": friend["version"], "consent_hash": friend["consent_hash"]}, 200)["link"].(fields)
		pest := p.linker(platform.DomainProfessionalServices, "pest@links.cross")
		p.link(pest, "POST", "/link-requests", toOther(cara, "id"), 202)
		asked = p.asked(cara, pest.id)
		ends(nosy, 404, "/link-requests/"+idIn(asked)+"/report", asked, fields{"reason": "NOT_ME"})
		ends(cara, 200, "/link-requests/"+idIn(asked)+"/report", asked, fields{"reason": "NOT_ME"})
		p.linkCall(pest, "POST", "/link-requests", toOther(cara, "id"), "e2e-"+ids.New().String())
		for _, r := range p.linkList(cara, "/link-requests?direction=incoming") {
			if r["ownesto_id"] == pest.id && r["state"] == "PENDING" {
				t.Fatal("a reported account asks again")
			}
		}

		// A reported link is suspended for both, comes back only after staff
		// looked into it, and ends when the customer says so.
		at := "/account-links/" + idIn(linked)
		state := func(l *linker) fields {
			t.Helper()
			for _, v := range p.linkList(l, "/account-links?ended=true") {
				if v["id"] == linked["id"] {
					return v
				}
			}
			t.Fatal("the link is not listed")
			return nil
		}
		ends(nosy, 404, at+"/report", linked, fields{"reason": "NOT_ME"})
		ends(cara, 200, at+"/report", state(cara), fields{"reason": "NOT_ME"})
		for _, l := range []*linker{cara, shop} {
			if v := state(l); v["state"] != "SUSPENDED" {
				t.Fatalf("a reported link is %v for %s", v["state"], l.email)
			}
		}
		if r := p.linkCall(cara, "POST", at+"/restore", fields{"version": state(cara)["version"]}, "e2e-"+ids.New().String()); r.status < 400 {
			t.Fatalf("restored before the review: %s", r.body)
		}
		mustStatus(t, adminRequest(t, p.gateway, staff, "POST", "/account-links/"+idIn(linked)+"/decision", map[string]any{"decision": "CLEAR", "reason": "PERSON_CONFIRMED"}, factor.code(t), "e2e-"+ids.New().String()), 200)
		// Only the person who reported it may bring it back.
		ends(shop, 409, at+"/restore", state(shop), nil)
		ends(cara, 200, at+"/restore", state(cara), nil)
		if v := state(shop); v["state"] != "ACTIVE" {
			t.Fatalf("the restored link is %v", v["state"])
		}
		ends(cara, 200, at+"/revoke", state(cara), nil)
		if n := len(p.linkList(shop, "/account-links")); n != 0 {
			t.Fatalf("%d links after the end", n)
		}
		if r := p.linkCall(cara, "POST", at+"/restore", fields{"version": state(cara)["version"]}, "e2e-"+ids.New().String()); r.status < 400 {
			t.Fatalf("an ended link came back: %s", r.body)
		}
	})

	t.Run("a message waits for the notification service", func(t *testing.T) {
		p.link(manager, "POST", "/link-requests", toOther(owner, "id"), 202)
		p.stopAPI(platform.NotificationService)
		p.approveLink(owner, manager.id)
		time.Sleep(8 * time.Second)
		for _, a := range records("ownesto-alerts", "product=property-manager&limit=100") {
			if a["action"] == "APPROVED" && a["channel"] == "EMAIL" && a["state"] != "QUEUED" {
				t.Fatalf("a message that nobody sent is %v", a["state"])
			}
		}
		p.startAPI(platform.NotificationService)
		eventually(t, 3*time.Minute, "the message is sent once the service is back", func() bool {
			return slices.ContainsFunc(records("ownesto-alerts", "product=property-manager&limit=100"), func(a fields) bool {
				return a["action"] == "APPROVED" && a["channel"] == "EMAIL" && (a["state"] == "SENT" || a["state"] == "DELIVERED")
			})
		})
	})

	t.Run("a reported link stops until staff looked into it", func(t *testing.T) {
		link := func(l *linker) fields {
			for _, v := range p.linkList(l, "/account-links") {
				if v["id"] == home {
					return v
				}
			}
			return fields{}
		}
		p.link(owner, "POST", "/account-links/"+home+"/report", fields{"version": link(owner)["version"], "reason": "NOT_ME"}, 200)
		if v := link(ada); v["state"] != "SUSPENDED" {
			t.Fatalf("a reported link is %v", v["state"])
		}
		restore := fields{"version": link(owner)["version"]}
		if res := p.linkCall(owner, "POST", "/account-links/"+home+"/restore", restore, "e2e-"+ids.New().String()); res.status < 400 {
			t.Fatalf("restored before the review: %s", res.body)
		}
		mustStatus(t, adminRequest(t, p.gateway, staff, "POST", "/account-links/"+home+"/decision", map[string]any{"decision": "CLEAR", "reason": "PERSON_CONFIRMED"}, factor.code(t), "e2e-"+ids.New().String()), 200)
		p.link(owner, "POST", "/account-links/"+home+"/restore", fields{"version": link(owner)["version"]}, 200)
		if v := link(ada); v["state"] != "ACTIVE" {
			t.Fatalf("the restored link is %v", v["state"])
		}
	})

	t.Run("either side ends a link for good", func(t *testing.T) {
		v := p.linkList(owner, "/account-links")
		i := slices.IndexFunc(v, func(l fields) bool { return l["id"] == home })
		in := fields{"version": v[i]["version"], "reason": "NOT_NEEDED"}
		if res := p.linkCall(stranger, "POST", "/account-links/"+home+"/revoke", in, "e2e-"+ids.New().String()); res.status != http.StatusNotFound {
			t.Fatalf("a stranger ended a link: %d %s", res.status, res.body)
		}
		p.link(owner, "POST", "/account-links/"+home+"/revoke", in, 200)
		if slices.ContainsFunc(p.linkList(ada, "/account-links"), func(l fields) bool { return l["id"] == home }) {
			t.Fatal("the other side still has the link")
		}
		var actions []string
		for _, h := range p.linkList(ada, "/account-links/history?limit=100") {
			if h["link_id"] == home {
				actions = append(actions, h["action"].(string))
			}
		}
		for _, want := range []string{"APPROVED", "REPORTED", "RESTORED", "REVOKED"} {
			if !slices.Contains(actions, want) {
				t.Fatalf("the history says %v, without %s", actions, want)
			}
		}
	})
}
