package e2e

import (
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// staffAt calls the staff side of Marketplace as one administrator.
func (p *crossEnv) staffAt(who ids.ID, want int, method, path string, body any) fields {
	p.t.Helper()
	r := p.signedCall(platform.AdminService, platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: who}, method, "/internal/v1/marketplace"+path, body, ids.New().String())
	if r.status != want {
		p.t.Fatalf("staff %s %s returned %d, want %d: %s", method, path, r.status, want, r.body)
	}
	return p.checked(r, want)
}

// guest calls an operation that needs no sign-in.
func (p *crossEnv) guest(want int, method, path string, body any) fields {
	p.t.Helper()
	r := p.as("", method, "/api/v1/marketplace"+path, body)
	if r.status != want {
		p.t.Fatalf("guest %s %s returned %d, want %d: %s", method, path, r.status, want, r.body)
	}
	if want >= 400 {
		return nil
	}
	return p.checked(r, want)
}

// joins brings another customer into a group and gives the member's id.
func (s *shopper) joins(other *shopper, group, role string, can ...string) string {
	s.p.t.Helper()
	invite := s.call(201, "POST", "/groups/"+group+"/invitations", fields{"name": "A colleague", "role": role, "permissions": can})
	token := fields{"token": invite["token"]}
	if seen := other.call(200, "POST", "/group-invitations/preview", token); seen["group_name"] == nil || strings.Contains(asText(seen), s.email) {
		s.p.t.Fatalf("the invitation shows %v", seen)
	}
	other.call(200, "POST", "/group-invitations/answer", fields{"token": invite["token"], "accept": true})
	for _, x := range other.call(200, "GET", "/groups/"+group, nil)["members"].([]any) {
		if x.(fields)["me"] == true {
			return idIn(x.(fields))
		}
	}
	s.p.t.Fatal("nobody joined")
	return ""
}

// insurerDouble is the sandbox of an insurance partner. It stands for an
// external company only: no real partner is connected and no cover exists.
type insurerDouble struct {
	sync.Mutex
	asked fields
	state string
	acts  []string
}

// insurer starts the double and connects Marketplace to it, over HTTPS and
// with signed calls, as a deployment does.
func (p *crossEnv) insurer(name string) *insurerDouble {
	p.t.Helper()
	d := &insurerDouble{state: "SUBMITTED"}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.Lock()
		defer d.Unlock()
		var in fields
		_ = json.NewDecoder(r.Body).Decode(&in)
		out := fields{"reference": "P-1", "state": d.state}
		switch {
		case r.Header.Get("X-Signature") == "":
			w.WriteHeader(http.StatusUnauthorized)
			return
		case r.URL.Path == "/requests":
			d.asked = in
		case strings.HasSuffix(r.URL.Path, "/actions"):
			d.acts = append(d.acts, in["action"].(string))
			if in["action"] == "ACCEPT" {
				d.state = "ACTIVE"
				out["state"] = d.state
			}
		}
		if d.state == "OFFERED" {
			out["offer"] = fields{"amount_minor": 1000000, "months": 12, "monthly_minor": 2000, "total_cost_minor": 24000}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	p.t.Cleanup(srv.Close)
	cert := filepath.Join(p.t.TempDir(), "partner.pem")
	if err := os.WriteFile(cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		p.t.Fatal(err)
	}
	connection, _ := json.Marshal(fields{name: fields{"url": srv.URL, "secret": strings.Repeat("test-only-", 4)}})
	for _, env := range []map[string]string{p.apiEnv[platform.MarketplaceService], p.env[platform.MarketplaceService]} {
		env["MARKET_PARTNER_CONNECTIONS"], env["SSL_CERT_FILE"] = string(connection), cert
	}
	p.startAPI(platform.MarketplaceService)
	p.restartWorker(platform.MarketplaceService)
	return d
}

// TestCustomerDailyLifeRealProcess is what customers do around a place and
// with each other: they look, compare and share, visit safely, keep a
// household and a company, prove who they are, insure their things, ask for
// help, collect points, and close the account or keep it. A second customer
// tries each private thing first.
func TestCustomerDailyLifeRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("visits belong to the consolidated Property Operations service")
	}
	p := startCrossPlatformWithDelivery(t, true, "", true)
	cover := p.insurer("testcover")
	home, adopt := p.managedListingIdentity(t, "daily", "RENT_LONG_TERM", []string{"property.view"}, 0)
	ada, ben, eve := p.shopper("ada.daily@home.cross"), p.shopper("ben.daily@home.cross"), p.shopper("eve.daily@home.cross")
	place, _ := ada.seen("RENT", home)
	staff, second := ids.New(), ids.New()

	t.Run("looking, keeping and comparing", func(t *testing.T) { ada.keepsAnEye(ben, eve, place) })

	// A visit that somebody knows about, and the code of the door.
	start := time.Now().UTC().Add(time.Hour).Truncate(time.Minute)
	slot := p.checked(p.as(home.tok, "POST", "/api/v1/owner/viewing-slots", fields{"listing_id": home.listingID, "starts_at": start, "ends_at": start.Add(time.Hour), "mode": "PHYSICAL", "capacity": 1}), 201)
	ada.call(201, "POST", "/viewings", fields{"property_id": place, "mode": "PHYSICAL", "slot_id": slot["id"]})
	source := p.onlyOne(home, "/viewings?property_id="+home.propertyID.String())
	p.ownerCommand(home.tok, "/viewings/"+source+"/approve", nil)
	visit := ada.matter("VIEWING", "viewing", "CONFIRMED", "APPROVED", "SCHEDULED")
	t.Run("a safe visit", func(t *testing.T) {
		watch := fields{"record_id": visit["id"], "contact_name": "Bola", "safe_by": start.Add(3 * time.Hour)}
		eve.call(404, "POST", "/safety-shares", watch)
		given := ada.call(200, "POST", "/safety-shares", watch)
		token, share := fields{"token": given["token"]}, "/safety-shares/"+idIn(given["share"].(fields))+"/state"
		p.guest(404, "POST", "/safety-shares/open", fields{"token": strings.Repeat("wrong", 6)})
		if seen := p.guest(200, "POST", "/safety-shares/open", token); seen["state"] != "WATCHING" || strings.Contains(asText(seen), ada.email) {
			t.Fatalf("the trusted person sees %v", seen)
		}
		eve.call(404, "POST", share, fields{"state": "SAFE"})
		ada.call(200, "POST", share, fields{"state": "HELP", "note": "Somebody blocks the door"})
		if urgent := ada.list("/cases?area=SAFETY"); len(urgent) != 1 || urgent[0]["priority"] != "URGENT" {
			t.Fatalf("a call for help opened %v", urgent)
		}
		ada.call(200, "POST", share, fields{"state": "WITHDRAWN"})
		p.guest(404, "POST", "/safety-shares/open", token)
	})

	t.Run("a household and a company", func(t *testing.T) { ada.sharesWith(ben, eve, idIn(visit)) })
	t.Run("proofs, referees and an appeal", func(t *testing.T) { ada.provesAndChallenges(eve, staff, second) })
	t.Run("insurance of a partner", func(t *testing.T) { ada.insures(cover, eve, staff) })

	t.Run("settings, help and points", func(t *testing.T) {
		mine := fields{"version": 0, "preferred_name": "Ada", "language": "yo", "view": "TEXT", "needs": []string{"SCREEN_READER"}}
		ada.call(200, "PUT", "/settings", mine)
		ada.call(409, "PUT", "/settings", mine)
		if v := ada.call(200, "GET", "/settings", nil); v["language"] != "yo" || v["view"] != "TEXT" {
			t.Fatalf("settings %v", v)
		}
		asked := ada.call(201, "POST", "/help-requests", fields{"about": "SIGNATURE", "statement": "I cannot read the last page", "reach_me_by": "PHONE"})["case"].(fields)
		if !strings.Contains(asText(asked), "Language: yo") {
			t.Fatalf("the helper is not told the language: %v", asked)
		}
		eve.call(404, "POST", "/cases/"+idIn(asked)+"/actions", fields{"action": "WITHDRAW", "version": asked["version"]})
		more := ada.call(200, "POST", "/cases/"+idIn(asked)+"/actions", fields{"action": "ADD_EVIDENCE", "statement": "It is page seven", "version": asked["version"]})["case"].(fields)
		ada.call(409, "POST", "/cases/"+idIn(asked)+"/actions", fields{"action": "WITHDRAW", "version": asked["version"]})
		if v := ada.call(200, "POST", "/cases/"+idIn(asked)+"/actions", fields{"action": "WITHDRAW", "version": more["version"]})["case"].(fields); v["state"] != "WITHDRAWN" {
			t.Fatalf("a withdrawn request %v", v)
		}

		code := ada.call(200, "POST", "/rewards/referral-code", fields{})["referral_code"]
		if again := ada.call(200, "POST", "/rewards/referral-code", fields{})["referral_code"]; again != code || code == "" {
			t.Fatalf("codes %v and %v", code, again)
		}
		ada.call(409, "POST", "/rewards/referrals", fields{"code": code})
		fresh := p.shopper("fay.daily@home.cross")
		fresh.call(201, "POST", "/rewards/referrals", fields{"code": code})
		fresh.call(409, "POST", "/rewards/referrals", fields{"code": code})
	})

	t.Run("the door of the visit", func(t *testing.T) { ada.opensTheDoor(adopt(), eve, source, "viewing", "VIEWING", start) })

	t.Run("closing the account, and not", func(t *testing.T) {
		shut := fields{"reason": "I found a home", "confirm": "CLOSE_MY_ACCOUNT"}
		eve.signedInLongAgo()
		eve.call(403, "POST", "/account-closure-requests", shut)
		eve.stepUp()
		if v := eve.call(202, "POST", "/account-closure-requests", shut); v["state"] != "WAITING" {
			t.Fatalf("closure %v", v)
		}
		eve.call(200, "DELETE", "/account-closure-requests", nil)
		if v := eve.call(200, "GET", "/account-closure-requests", nil); v["state"] == "WAITING" {
			t.Fatalf("a closure taken back goes on: %v", v)
		}
		known := p.guest(202, "POST", "/account-appeals", fields{"email": eve.email, "statement": "I want my account back"})
		nobody := p.guest(202, "POST", "/account-appeals", fields{"email": "nobody@home.cross", "statement": "I want my account back"})
		if known["message"] != nobody["message"] {
			t.Fatal("the answer tells whether an account exists")
		}
	})

	t.Run("sessions", func(t *testing.T) {
		const base = "/api/v1/marketplace"
		old := p.lastCode("gil.daily@home.cross")
		r := send(t, "POST", p.gateway+base+"/auth/register", "", "", fields{"email": "gil.daily@home.cross", "phone": testPhone("gil.daily@home.cross"), "display_name": "Gil"}, "reg-"+ids.New().String())
		asked := p.checked(r, 202)
		code := p.freshCode("gil.daily@home.cross", old)
		wrong := "000000"
		if code == wrong {
			wrong = "000001"
		}
		p.guest(400, "POST", "/auth/otp/verify", fields{"challenge_id": asked["challenge_id"], "code": wrong})
		in := p.guest(200, "POST", "/auth/otp/verify", fields{"challenge_id": asked["challenge_id"], "code": code})
		p.guest(400, "POST", "/auth/otp/verify", fields{"challenge_id": asked["challenge_id"], "code": code})
		next := p.guest(200, "POST", "/auth/refresh", fields{"refresh_token": in["refresh_token"]})
		if next["refresh_token"] == in["refresh_token"] || next["account_id"] != in["account_id"] {
			t.Fatal("a refresh did not rotate the token")
		}
		token := next["access_token"].(string)
		mustStatus(t, p.as(token, "GET", base+"/me", nil), 200)
		if r := p.as(token, "POST", base+"/auth/logout", nil); r.status != 204 {
			t.Fatalf("logout returned %d %s", r.status, r.body)
		}
		p.guest(401, "POST", "/auth/refresh", fields{"refresh_token": next["refresh_token"]})
		if r := p.as(token, "GET", base+"/me", nil); r.status != 401 {
			t.Fatalf("a session works after logout: %d", r.status)
		}

		// again signs a shopper in on one more device.
		again := func(s *shopper) (string, string) {
			old := p.lastCode(s.email)
			// One code a minute goes to an address.
			asked := fields{}
			eventually(t, 75*time.Second, "another sign-in code", func() bool {
				r := send(t, "POST", p.gateway+base+"/auth/login", "", "", fields{"email": s.email}, "")
				if r.status == 202 {
					r.data(t, &asked)
				}
				return r.status == 202
			})
			in := p.guest(200, "POST", "/auth/otp/verify", fields{"challenge_id": asked["challenge_id"], "code": p.freshCode(s.email, old)})
			return in["access_token"].(string), in["session_id"].(string)
		}
		alive := func(token string) bool { return p.as(token, "GET", base+"/me", nil).status == 200 }
		// Signing out touches this device only.
		tablet, _ := again(ada)
		mustStatus(t, p.as(tablet, "POST", base+"/auth/logout", nil), 204)
		if alive(tablet) || !alive(ada.token) {
			t.Fatal("signing out on one device did not end that one alone")
		}
		// A lost phone is signed out from another device, and by nobody else.
		laptop, here := again(eve)
		devices := p.checked(p.as(laptop, "GET", base+"/auth/sessions", nil), 200)["items"].([]any)
		lost := ""
		for i, d := range devices {
			d := d.(map[string]any)
			if d["current"] != (i == 0) || i == 0 && d["id"] != here {
				t.Fatalf("the own device does not come first: %v", devices)
			}
			lost = d["id"].(string)
		}
		if len(devices) != 2 {
			t.Fatalf("eve is signed in on %d devices, not two", len(devices))
		}
		mustStatus(t, p.as(ada.token, "DELETE", base+"/auth/sessions/"+lost, nil), 404)
		mustStatus(t, p.as(laptop, "DELETE", base+"/auth/sessions/"+lost, nil), 204)
		if alive(eve.token) || !alive(laptop) {
			t.Fatal("the lost device is still signed in, or this one is not")
		}
		mustStatus(t, p.as(laptop, "POST", base+"/auth/logout-all", nil), 204)
		if alive(laptop) || !alive(ada.token) {
			t.Fatal("signing out everywhere did not end every session of eve alone")
		}
	})
	ada.readsEverything()
}

// keepsAnEye is everything around a place that is not yet a deal.
func (s *shopper) keepsAnEye(other, stranger *shopper, place string) {
	p, t := s.p, s.p.t
	at := "/properties/" + place
	if cost := s.call(200, "GET", at+"/cost", nil)["cost"]; cost == nil {
		t.Fatal("no cost of the place")
	}
	s.call(200, "GET", at+"/area", nil)
	s.call(200, "GET", at+"/similar", nil)
	if n := len(s.items(at + "/price-history")); n == 0 {
		t.Fatal("no public price")
	}
	s.call(200, "PUT", "/saved-properties/"+place, fields{"note": "Ask about parking", "alerts": []string{"PRICE_DROP"}})
	if kept := s.items("/saved-properties"); len(kept) != 1 || len(stranger.items("/saved-properties")) != 0 {
		t.Fatalf("kept %v", kept)
	}
	s.call(200, "DELETE", "/saved-properties/"+place, nil)
	search := s.call(201, "POST", "/saved-searches", fields{"name": "Rent", "filters": fields{"journey": "RENT"}, "alerts": []string{"NEW"}})
	change := fields{"name": "Rent in Lagos", "filters": fields{"journey": "RENT", "city": "lagos"}, "alerts": []string{}, "version": search["version"]}
	stranger.call(404, "PATCH", "/saved-searches/"+idIn(search), change)
	if v := s.call(200, "PATCH", "/saved-searches/"+idIn(search), change); v["name"] != "Rent in Lagos" {
		t.Fatalf("search %v", v)
	}
	s.call(409, "PATCH", "/saved-searches/"+idIn(search), change)
	s.call(200, "POST", "/alerts/read", fields{"all": true})
	if v := s.call(200, "GET", "/alerts?unread=true", nil); v["unread"] != 0.0 {
		t.Fatalf("read and still new: %v", v)
	}
	wish := s.call(200, "PUT", "/property-preferences", fields{"personalisation": false, "low_data": true, "preferences": fields{}, "version": 0})
	if wish["personalisation"] != false || s.call(200, "GET", "/property-preferences", nil)["low_data"] != true {
		t.Fatalf("preferences %v", wish)
	}

	table := "/property-comparisons/" + idIn(s.call(201, "POST", "/property-comparisons", fields{"title": "Homes", "property_ids": []string{place}}))
	s.call(200, "GET", table, nil)
	stranger.call(404, "POST", table+"/shares", fields{"label": "Mine"})
	link := s.call(201, "POST", table+"/shares", fields{"label": "Sister", "may_comment": true, "expires_in_hours": 24})
	token := fields{"token": link["token"]}
	if seen := p.guest(200, "POST", "/property-comparisons/shared", token); strings.Contains(asText(seen), s.email) {
		t.Fatalf("a shared comparison names its owner: %v", seen)
	}
	note := fields{"token": link["token"], "property_id": place, "body": "The road floods."}
	other.call(201, "POST", "/property-comparisons/shared/notes", note)
	if !strings.Contains(asText(s.call(200, "GET", table, nil)), "The road floods.") {
		t.Fatal("the note of the sister is lost")
	}
	s.call(200, "DELETE", table+"/shares/"+idIn(link["share"].(fields)), nil)
	p.guest(404, "POST", "/property-comparisons/shared", token)
	other.call(404, "POST", "/property-comparisons/shared/notes", note)

	// A draft of an application stays with the customer.
	content := fields{"desired_move_in": onDay(10), "occupants": 1, "tenancy_type": "RESIDENTIAL_LONG_TERM", "applicants": []fields{{"role": "PRIMARY", "display_name": "Ada", "employment_status": "EMPLOYED"}}}
	draft := s.call(201, "POST", "/applications", fields{"property_id": place, "content": content})
	path := "/applications/" + idIn(draft)
	stranger.call(404, "GET", path, nil)
	if missing := s.call(200, "GET", path, nil)["missing"]; !strings.Contains(asText(missing), "term_months") {
		t.Fatalf("missing %v", missing)
	}
	content["term_months"] = 12
	stranger.call(404, "PATCH", path, fields{"version": draft["version"], "content": content})
	s.call(200, "PATCH", path, fields{"version": draft["version"], "content": content})
	s.call(409, "PATCH", path, fields{"version": draft["version"], "content": content})
	stranger.call(404, "DELETE", path, nil)
	s.call(200, "DELETE", path, nil)
	s.call(404, "GET", path, nil)
}

// sharesWith keeps a household with another customer, and hands a deal of a
// company to a colleague.
func (s *shopper) sharesWith(other, stranger *shopper, record string) {
	t := s.p.t
	flat := "/groups/" + idIn(s.call(201, "POST", "/groups", fields{"kind": "HOUSEHOLD", "name": "Lake flat"})["circle"].(fields))
	member := s.joins(other, strings.TrimPrefix(flat, "/groups/"), "ROOMMATE", "VIEW", "EXPENSES")
	stranger.call(404, "GET", flat+"/messages", nil)
	other.call(404, "GET", "/transactions/"+record, nil)
	s.call(200, "POST", flat+"/records", fields{"record_id": record, "shared": true})
	other.call(200, "GET", "/transactions/"+record, nil)
	other.call(201, "POST", flat+"/messages", fields{"kind": "MESSAGE", "body": "I bring the plants"})
	if n := len(s.items(flat + "/messages")); n != 1 {
		t.Fatalf("%d messages", n)
	}
	var parts []fields
	var mine any
	for _, x := range s.call(200, "GET", flat, nil)["members"].([]any) {
		m := x.(fields)
		if m["me"] == true {
			mine = m["id"]
		}
		parts = append(parts, fields{"member_id": m["id"], "value": 1})
	}
	cost := other.call(201, "POST", flat+"/expenses", fields{"kind": "UTILITY", "title": "December power", "amount_minor": 101, "currency": "NGN", "rule": "EQUAL", "parts": parts, "due_on": onDay(5)})
	total := 0.0
	for _, x := range cost["shares"].([]any) {
		total += x.(fields)["amount_minor"].(float64)
	}
	if total != 101 {
		t.Fatalf("the parts make %v", total)
	}
	paid := flat + "/expenses/" + idIn(cost) + "/settlements"
	stranger.call(404, "POST", paid, fields{"member_id": mine, "amount_minor": 10})
	s.call(409, "POST", paid, fields{"member_id": mine, "amount_minor": 102})
	s.call(200, "POST", paid, fields{"member_id": mine, "amount_minor": 50})
	if n := len(other.items(flat + "/expenses")); n != 1 {
		t.Fatalf("%d costs", n)
	}
	other.call(200, "PATCH", flat+"/members/"+member, fields{"end": true, "version": 2})
	other.call(404, "GET", flat, nil)
	other.call(404, "GET", "/transactions/"+record, nil)

	// The company's deal passes to a colleague who may sign, and to nobody else.
	firm := idIn(s.call(201, "POST", "/groups", fields{"kind": "COMPANY", "name": "Ada Trading"})["circle"].(fields))
	signer := s.joins(other, firm, "REPRESENTATIVE", "VIEW", "ACT", "SIGN")
	hand := fields{"record_id": record, "member_id": signer, "reason": "I leave the company"}
	s.call(404, "POST", "/groups/"+firm+"/handovers", hand)
	s.call(200, "POST", "/groups/"+firm+"/records", fields{"record_id": record, "shared": true})
	offer := s.call(201, "POST", "/groups/"+firm+"/handovers", hand)
	answer := "/groups/" + firm + "/handovers/" + idIn(offer) + "/answer"
	stranger.call(404, "POST", answer, fields{"accept": true})
	s.call(404, "POST", answer, fields{"accept": true})
	if v := other.call(200, "POST", answer, fields{"accept": true}); v["state"] != "ACCEPTED" {
		t.Fatalf("handover %v", v)
	}
	if page := s.call(200, "GET", "/transactions/"+record, nil); page["handed_over"] != true || len(page["record"].(fields)["next_actions"].([]any)) != 0 {
		t.Fatalf("who left still acts: %v", page["record"])
	}
	if n := len(other.items("/groups/" + firm + "/handovers")); n != 1 {
		t.Fatalf("%d handovers", n)
	}
	stranger.call(404, "GET", "/groups/"+firm+"/handovers", nil)

	// Back to the first person, so that one holder follows another.
	var first string
	for _, x := range s.call(200, "GET", "/groups/"+firm, nil)["members"].([]any) {
		if x.(fields)["me"] == true {
			first = idIn(x.(fields))
		}
	}
	other.call(409, "POST", "/groups/"+firm+"/handovers", fields{"record_id": record, "member_id": first, "reason": "Back to you"})
}

// provesAndChallenges shows proofs to one reader, has a referee answer and
// takes a wrong answer to staff, where a second person decides the appeal.
func (s *shopper) provesAndChallenges(stranger *shopper, staff, second ids.ID) {
	p, t := s.p, s.p.t
	job := s.call(201, "POST", "/trust-passport/items", fields{"kind": "INCOME", "title": "Salary", "facts": fields{"monthly_income_from_minor": 1, "monthly_income_to_minor": 2, "currency": "NGN"}})
	given := s.call(201, "POST", "/trust-passport/shares", fields{"recipient": "Harbour Estates", "purpose": "RENTAL_APPLICATION", "item_ids": []any{job["id"]}, "expires_in_hours": 24, "consent": true})
	reader := fields{"token": given["token"], "reader_name": "Letting desk"}
	if seen := p.guest(200, "POST", "/trust-shares/open", reader); len(seen["items"].([]any)) != 1 || strings.Contains(asText(seen), s.email) {
		t.Fatalf("the reader sees %v", seen)
	}
	if n := len(s.items("/trust-passport/shares/" + idIn(given["share"].(fields)) + "/reads")); n != 1 {
		t.Fatalf("%d reads", n)
	}
	agreed := s.items("/privacy/consents")
	if len(agreed) != 1 {
		t.Fatalf("consents %v", agreed)
	}
	consent := "/privacy/consents/" + idIn(agreed[0].(fields))
	stranger.call(404, "DELETE", consent, nil)
	s.call(200, "DELETE", consent, nil)
	p.guest(404, "POST", "/trust-shares/open", reader)

	lived := s.call(201, "POST", "/trust-passport/items", fields{"kind": "RENTAL_REFERENCE", "title": "Flat in Ring Road 2023"})
	at := "/trust-passport/items/" + idIn(lived)
	stranger.call(409, "POST", at+"/referee", fields{"name": "Me"})
	token := s.call(201, "POST", at+"/referee", fields{"name": "Mr Bello"})["token"]
	if ask := p.guest(200, "POST", "/references/open", fields{"token": token}); strings.Contains(asText(ask), s.email) {
		t.Fatalf("the referee sees a contact: %v", ask)
	}
	says := fields{"token": token, "confirm": false, "name": "A. Bello", "statement": "I do not know this person"}
	p.guest(200, "POST", "/references/answer", says)
	p.guest(404, "POST", "/references/answer", says)
	wrong := fields{"category": "REFERENCE_CHALLENGE", "statement": "The link went to the wrong person"}
	stranger.call(409, "POST", at+"/challenge", wrong) // the same answer as for an item that does not exist
	opened := s.call(201, "POST", at+"/challenge", wrong)["case"].(fields)
	path := "/cases/" + idIn(opened)
	p.staffAt(staff, 200, "POST", path+"/work", fields{"action": "DECIDE", "outcome": "NOT_UPHELD", "text": "The answer stands", "version": opened["version"]})
	now := s.call(200, "GET", path, nil)["case"].(fields)
	appeal := fields{"action": "APPEAL", "statement": "Please call the landlord", "version": now["version"]}
	stranger.call(404, "POST", path+"/actions", appeal)
	s.call(200, "POST", path+"/actions", appeal)
	s.call(409, "POST", path+"/actions", appeal)
	now = s.call(200, "GET", path, nil)["case"].(fields)
	decision := fields{"action": "DECIDE", "outcome": "UPHELD", "text": "The wrong person answered", "version": now["version"]}
	p.staffAt(staff, 403, "POST", path+"/work", decision)
	p.staffAt(second, 200, "POST", path+"/work", decision)
}

// insures compares and asks for the cover of a partner, accepts it, claims
// and ends the consent.
func (s *shopper) insures(cover *insurerDouble, stranger *shopper, staff ids.ID) {
	p, t := s.p, s.p.t
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }
	partner := p.staffAt(staff, 201, "POST", "/partners", fields{"name": "Test Cover", "country": "NG", "area": "INSURANCE", "licence_body": "Regulator", "licence_number": "T-1", "licence_checked_on": day(-1), "licence_until": day(300), "gateway": "testcover"})
	product := p.staffAt(staff, 201, "POST", "/partner-products", fields{"partner_id": partner["id"], "kind": "TENANT_CONTENTS", "title": "Cover for my things", "currency": "NGN", "valid_until": day(200),
		"terms": fields{"min_months": 1, "max_months": 12, "cover_minor": 5000000, "monthly_premium_minor": 2000, "excess_minor": 10000, "covers": []string{"Fire"}, "exclusions": []string{"Wear"}, "beneficiary": "The tenant", "how_to_claim": "Tell us within 30 days", "eligibility": []string{"Tenants"}}})
	if shown := list(p.guest(200, "POST", "/partner-products/illustrations", fields{"product_ids": []any{product["id"]}, "amount_minor": 1000000, "months": 12})); len(shown) != 1 || shown[0].(fields)["fits"] != true {
		t.Fatalf("illustration %v", shown)
	}
	ask := fields{"product_id": product["id"], "amount_minor": 1000000, "months": 12, "scopes": []string{"IDENTITY"}, "consent_version": "old"}
	s.call(400, "POST", "/partner-requests", ask)
	terms := consentText(t)
	ask["consent_version"] = terms
	made := s.call(201, "POST", "/partner-requests", ask)
	path := "/partner-requests/" + idIn(made)
	cover.Lock()
	if cover.asked["name"] == nil || cover.asked["email"] != nil || cover.asked["phone"] != nil {
		t.Errorf("the partner received %v", cover.asked)
	}
	cover.state = "OFFERED"
	cover.Unlock()
	stranger.call(404, "GET", path, nil)
	var now fields
	eventually(t, 3*time.Minute, "the offer of the partner", func() bool {
		now = s.call(200, "GET", path, nil)
		return now["state"] == "OFFERED"
	})
	step := func(want int, who *shopper, action string, more fields) {
		t.Helper()
		body := fields{"version": now["version"], "action": action}
		for k, v := range more {
			body[k] = v
		}
		v := who.call(want, "POST", path+"/actions", body)
		if want == 200 {
			now = v
		}
	}
	step(404, stranger, "ACCEPT", nil)
	step(200, s, "ACCEPT", nil)
	step(200, s, "CLAIM", fields{"text": "A fire in the kitchen", "incident_on": day(0)})
	step(200, s, "END_CONSENT", nil)
	if now["consent_ended_at"] == nil {
		t.Fatalf("the consent did not end: %v", now)
	}
	cover.Lock()
	defer cover.Unlock()
	if strings.Join(cover.acts, ",") != "ACCEPT,CLAIM,END_CONSENT" {
		t.Fatalf("the partner was told %v", cover.acts)
	}
}

// consentText is the consent text that the contract names.
func consentText(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../contracts/public/openapi/marketplace.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(raw), "under consent_version ")
	version, _, _ := strings.Cut(after, ".")
	if !ok || version == "" {
		t.Fatal("the contract names no consent text")
	}
	return version
}

// opensTheDoor has the holder give a code for one record. Only the customer
// reads it, while it is valid, and a known code stops at once.
func (s *shopper) opensTheDoor(owner personalAlias, stranger *shopper, record, kind, purpose string, from time.Time) {
	p, t := s.p, s.p.t
	t.Helper()
	desk := "/api/v1/property-operations/workspaces/" + owner.workspace.String() + "/customer-access"
	given := p.checked(p.as(owner.access, "POST", desk, fields{"record_id": record, "kind": kind, "property_id": owner.property, "purpose": purpose, "method": "CODE", "device": "Front door", "code": "4711", "manual_fallback": "Ask at the gate",
		"starts_at": time.Now().UTC().Add(-time.Minute), "ends_at": from.Add(30 * time.Minute)}), 201)
	if strings.Contains(asText(given), "4711") {
		t.Fatal("the holder's answer repeats the code")
	}
	path := "/access/" + idIn(given)
	if list := s.items("/access"); len(list) != 1 || idIn(list[0].(fields)) != idIn(given) {
		t.Fatalf("my access %v", list)
	}
	if list := stranger.items("/access"); len(list) != 0 {
		t.Fatalf("somebody else's access %v", list)
	}
	stranger.call(404, "GET", path, nil)
	stranger.call(404, "POST", path+"/code", fields{})
	if v := s.call(200, "GET", path, nil); v["state"] != "VALID" || strings.Contains(asText(v), "4711") {
		t.Fatalf("access %v", v)
	}
	seen := s.call(200, "POST", path+"/code", fields{})
	if seen["code"] != "4711" {
		t.Fatalf("code %v", seen)
	}
	version := seen["access"].(fields)["version"]
	stranger.call(404, "POST", path+"/steps", fields{"version": version, "action": "COMPROMISED", "note": "Mine"})
	s.call(400, "POST", path+"/steps", fields{"version": version, "action": "REVOKE"})
	if v := s.call(200, "POST", path+"/steps", fields{"version": version, "action": "COMPROMISED", "note": "A stranger saw it"}); v["state"] != "COMPROMISED" {
		t.Fatalf("a known code is %v", v["state"])
	}
	s.call(409, "POST", path+"/code", fields{})
}
