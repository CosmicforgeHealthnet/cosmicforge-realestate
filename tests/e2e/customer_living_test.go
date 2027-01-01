package e2e

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// livesThere is what a tenant does between moving in and leaving. The owner
// answers in the workspace of Property Operations; stranger is a customer who
// has nothing to do with the home.
func (s *shopper) livesThere(owner personalAlias, tenancy string, stranger *shopper) {
	p, t := s.p, s.p.t
	t.Helper()
	desk := "/api/v1/property-operations/workspaces/" + owner.workspace.String()
	holder := func(want int, method, path string, body any) fields {
		t.Helper()
		return p.checked(p.as(owner.access, method, desk+path, body), want)
	}
	paper := func(name string) ids.ID {
		t.Helper()
		return p.upload(s.token, "DOCUMENT", name+".pdf", "application/pdf", pdf(name), fields{"document_type": "OTHER"})
	}

	// Writing to the owner. Contacts stay hidden until both share theirs.
	drawing := paper("drawing of the shelf")
	page := s.call(201, "POST", "/conversations", fields{"record_id": tenancy, "customer_name": "Ada", "text": "May I call you on 08031234567 about the shelf?"})
	talk := "/conversations/" + idIn(page["conversation"].(fields))
	stranger.call(404, "GET", talk, nil)
	page = s.call(200, "POST", talk+"/messages", fields{"text": "Here is the drawing.", "files": []ids.ID{drawing}})
	sent := idIn(page["messages"].([]any)[0].(fields))
	if link := s.call(200, "GET", talk+"/messages/"+sent+"/files/0/link", nil); link["url"] == nil {
		t.Fatalf("my own file opens as %v", link)
	}
	stranger.call(404, "GET", talk+"/messages/"+sent+"/files/0/link", nil)
	if n := len(holder(200, "GET", "/conversations?property_id="+owner.property.String(), nil)["items"].([]any)); n != 1 {
		t.Fatalf("the owner reads %d conversations", n)
	}
	if got := asText(holder(200, "GET", talk, nil)); strings.Contains(got, "08031234567") || !strings.Contains(got, "CONTACT_DETAILS") {
		t.Fatalf("a telephone number was passed on: %s", got)
	}
	if link := holder(200, "GET", talk+"/messages/"+sent+"/files/0", nil); link["url"] == nil {
		t.Fatalf("the owner opens the drawing as %v", link)
	}
	holder(200, "POST", talk+"/messages", fields{"text": "Looks good. Pay the fee to my own bank account, not on the platform."})
	page = s.call(200, "GET", talk, nil)
	last := page["messages"].([]any)[0].(fields)
	if last["side"] != "HOLDER" || !strings.Contains(asText(last["warnings"]), "PAYMENT_OUTSIDE") || page["conversation"].(fields)["unread"] != 1.0 {
		t.Fatalf("the answer of the owner %v", page)
	}
	if page = s.call(200, "POST", talk+"/read", fields{"message_id": last["id"]}); page["conversation"].(fields)["unread"] != 0.0 {
		t.Fatalf("read and still new: %v", page["conversation"])
	}
	s.call(200, "POST", talk+"/contact", fields{"contact": "ada@home.cross"})
	if c := holder(200, "GET", talk, nil)["conversation"].(fields); c["their_contact"] != nil {
		t.Fatalf("one side alone opened a contact: %v", c)
	}
	holder(200, "POST", talk+"/contact", fields{"contact": "owner@home.cross"})
	if c := s.call(200, "GET", talk, nil)["conversation"].(fields); c["their_contact"] != "owner@home.cross" {
		t.Fatalf("both shared and it reads %v", c)
	}
	page = s.call(200, "POST", talk+"/calls", fields{"mode": "VOICE", "starts_at": time.Now().UTC().Add(24 * time.Hour), "topic": "The shelf"})
	call := page["calls"].([]any)[0].(fields)
	s.call(409, "POST", talk+"/calls/"+idIn(call)+"/answer", fields{"version": call["version"], "decision": "AGREE"})
	holder(200, "POST", talk+"/calls/"+idIn(call)+"/answer", fields{"version": call["version"], "decision": "AGREE"})

	// Works in a rented home need the owner's permission.
	stranger.call(404, "POST", "/works-permissions", fields{"tenancy_id": tenancy, "works": "Put up a shelf"})
	asked := s.call(201, "POST", "/works-permissions", fields{"tenancy_id": tenancy, "works": "Put up a shelf in the kitchen", "evidence": []ids.ID{drawing}})
	granted := holder(200, "POST", "/works-permissions/"+idIn(asked)+"/answer", fields{"version": asked["version"], "decision": "GRANT", "conditions": "Fill the holes when you leave", "until": onDay(90)})
	mine := s.items("/works-permissions")
	if len(mine) != 1 || mine[0].(fields)["state"] != "GRANTED" || mine[0].(fields)["conditions"] != "Fill the holes when you leave" {
		t.Fatalf("permission %v", mine)
	}
	if v := s.call(200, "POST", "/works-permissions/"+idIn(asked)+"/withdraw", fields{"version": granted["version"]}); v["state"] == "GRANTED" {
		t.Fatalf("a permission given up stands: %v", v)
	}

	// A roommate is replaced: the owner decides, and who joins agrees to the
	// words that the owner approved. Nobody else sees any of it.
	group := idIn(s.call(201, "POST", "/groups", fields{"kind": "HOUSEHOLD", "name": "The flat"})["circle"].(fields))
	invite := s.call(201, "POST", "/groups/"+group+"/invitations", fields{"name": "Eve", "role": "ROOMMATE", "permissions": []string{"VIEW"}})
	change := fields{"tenancy_id": tenancy, "leaving_name": "Bola", "joining_member_id": invite["member_id"], "takes_over": "Half of the electricity", "effective_on": onDay(20), "reason": "Bola moves to Abuja"}
	s.call(404, "POST", "/occupancy-changes", change) // she did not accept the invitation yet
	stranger.call(200, "POST", "/group-invitations/answer", fields{"token": invite["token"], "accept": true})
	stranger.call(404, "POST", "/occupancy-changes", change)
	first := s.call(201, "POST", "/occupancy-changes", change)
	if len(stranger.items("/occupancy-changes")) != 0 {
		t.Fatal("a question to the owner is shown before it is answered")
	}
	s.call(200, "POST", "/occupancy-changes/"+idIn(first)+"/withdraw", fields{"version": first["version"]})
	second := idIn(s.call(201, "POST", "/occupancy-changes", change))
	approved := holder(200, "POST", "/occupancy-changes/"+second+"/answer", fields{"version": 1, "decision": "APPROVE", "conditions": "No pets", "releases_leaving": true})
	if n := len(holder(200, "GET", "/occupancy-changes", nil)["items"].([]any)); n != 2 {
		t.Fatalf("the owner reads %d changes", n)
	}
	shown := stranger.items("/occupancy-changes")
	if len(shown) != 1 || shown[0].(fields)["addendum"] != approved["addendum"] || !strings.Contains(asText(shown), "No pets") {
		t.Fatalf("who joins reads %v", shown)
	}
	agree := fields{"version": approved["version"], "decision": "AGREE", "addendum_digest": approved["addendum_digest"]}
	s.call(404, "POST", "/occupancy-changes/"+second+"/agree", agree)
	if v := stranger.call(200, "POST", "/occupancy-changes/"+second+"/agree", agree); v["state"] != "AGREED" {
		t.Fatalf("agreed %v", v)
	}

	// A meter, and what the customer keeps for themselves.
	meter := s.call(201, "POST", "/utilities", fields{"record_id": tenancy, "kind": "ELECTRICITY", "supplier": "Eko Electricity", "billing": "PREPAID", "who_pays": "ME", "number_ends_with": "4411"})
	stranger.call(404, "DELETE", "/utilities/"+idIn(meter), nil)
	s.call(200, "DELETE", "/utilities/"+idIn(meter), nil)
	quiet := fields{"start": "22:00", "end": "07:00", "timezone": "Africa/Lagos"}
	saved := s.call(200, "PUT", "/settings/messages", fields{"preferences": []fields{{"category": "ACTIVITY", "channel": "EMAIL", "enabled": false}}, "quiet_hours": quiet})
	if again := s.call(200, "GET", "/settings/messages", nil); asText(again["quiet_hours"]) != asText(saved["quiet_hours"]) || !strings.Contains(asText(again["quiet_hours"]), "22:00") {
		t.Fatalf("settings %v", again)
	}
	if link := s.call(200, "GET", "/documents/"+drawing.String()+"/link", nil); link["url"] == nil {
		t.Fatalf("my document opens as %v", link)
	}
	stranger.call(404, "GET", "/documents/"+drawing.String()+"/link", nil)
	request := s.call(201, "POST", "/privacy-requests", fields{"right": "ACCESS", "statement": "Please send me what you keep about me."})
	if c := request["case"].(fields); c["area"] != "PRIVACY" || c["respond_by"] == nil {
		t.Fatalf("privacy request %v", request)
	}

	// The trust passport: a changed item loses its confirmation, and an ended
	// share opens nothing.
	proof := paper("letter of the employer")
	job := fields{"kind": "EMPLOYMENT", "title": "Teacher", "issuer": "Lekki School", "evidence": []ids.ID{proof}, "facts": fields{"employment_type": "EMPLOYED", "occupation": "Teacher"}}
	item := s.call(201, "POST", "/trust-passport/items", job)
	job["title"], job["version"] = "Head teacher", item["version"]
	if item = s.call(200, "PATCH", "/trust-passport/items/"+idIn(item), job); item["title"] != "Head teacher" || item["state"] == "VERIFIED" {
		t.Fatalf("changed item %v", item)
	}
	given := s.call(201, "POST", "/trust-passport/shares", fields{"recipient": "New landlord", "purpose": "RENTAL_APPLICATION", "item_ids": []any{item["id"]}, "documents": true, "expires_in_hours": 24, "consent": true})
	reader := fields{"token": given["token"], "reader_name": "New landlord", "media_id": proof}
	open := func(want int) {
		t.Helper()
		if r := p.as("", "POST", "/api/v1/marketplace/trust-shares/document", reader); r.status != want {
			t.Fatalf("the shared paper returned %d, want %d: %s", r.status, want, r.body)
		}
	}
	open(200)
	s.call(200, "DELETE", "/trust-passport/shares/"+idIn(given["share"].(fields)), nil)
	open(404)
	s.call(200, "DELETE", "/trust-passport/items/"+idIn(item), nil)
}

// runsTheHome is the rest of a tenancy: the door, the meters, a shared repair,
// papers of the owner, and a promise that was not kept. source is the lease as
// the owner knows it.
func (s *shopper) runsTheHome(home managedListing, owner personalAlias, tenancy, source string, stranger *shopper) {
	p, t := s.p, s.p.t
	t.Helper()
	desk := "/api/v1/property-operations/workspaces/" + owner.workspace.String()
	holder := func(want int, method, path string, body any) fields {
		t.Helper()
		return p.checked(p.as(owner.access, method, desk+path, body), want)
	}
	s.opensTheDoor(owner, stranger, source, "tenancy", "OCCUPANCY", time.Now().UTC().AddDate(0, 0, 30))

	// The owner asks for a call and the tenant answers.
	talk := "/conversations/" + idIn(s.items("/conversations")[0].(fields))
	calls := holder(200, "POST", talk+"/calls", fields{"mode": "VIDEO", "starts_at": time.Now().UTC().Add(48 * time.Hour), "topic": "The garden"})["calls"].([]any)
	for _, x := range calls {
		if c := x.(fields); c["topic"] == "The garden" {
			answer := fields{"version": c["version"], "decision": "AGREE"}
			stranger.call(404, "POST", talk+"/calls/"+idIn(c)+"/answer", answer)
			if page := s.call(200, "POST", talk+"/calls/"+idIn(c)+"/answer", answer); !strings.Contains(asText(page["calls"]), "AGREED") {
				t.Fatalf("calls %v", page["calls"])
			}
			s.call(409, "POST", talk+"/calls/"+idIn(c)+"/answer", answer)
		}
	}

	// A meter with its readings and a bill, that is paid and disputed.
	meter := "/utilities/" + idIn(s.call(201, "POST", "/utilities", fields{"record_id": tenancy, "kind": "ELECTRICITY", "supplier": "Eko Electricity", "billing": "SHARED", "who_pays": "SHARED", "my_share_bps": 5000, "number_ends_with": "4821"}))
	stranger.call(404, "GET", meter, nil)
	reading := fields{"purpose": "MOVE_IN", "value": "100", "unit": "kWh", "read_on": onDay(-20)}
	stranger.call(404, "POST", meter+"/readings", reading)
	s.call(201, "POST", meter+"/readings", reading)
	page := s.call(201, "POST", meter+"/readings", fields{"purpose": "PERIODIC", "value": "140.5", "unit": "kWh", "read_on": onDay(-1)})
	if used := page["readings"].([]any)[0].(fields)["used_since_previous"]; used != "40.500" {
		t.Fatalf("used %v", used)
	}
	s.call(422, "POST", meter+"/readings", fields{"purpose": "PERIODIC", "value": "90", "unit": "kWh", "read_on": onDay(0)})
	bill := fields{"kind": "BILL", "reference": "INV-9", "period_from": onDay(-20), "period_to": onDay(-1), "total_minor": 10000, "currency": "NGN", "estimated": true, "due_on": onDay(5)}
	stranger.call(404, "POST", meter+"/bills", bill)
	sent := s.call(201, "POST", meter+"/bills", bill)["bills"].([]any)[0].(fields)
	s.call(409, "POST", meter+"/bills", bill)
	if sent["my_part_minor"] != 5000.0 {
		t.Fatalf("my part %v", sent)
	}
	at := "/utility-bills/" + idIn(sent)
	stranger.call(404, "POST", at+"/payments", fields{"amount_minor": 1000, "version": sent["version"]})
	s.call(409, "POST", at+"/payments", fields{"amount_minor": 6000, "version": sent["version"]})
	s.call(200, "POST", at+"/payments", fields{"amount_minor": 1000, "version": sent["version"]})
	stranger.call(404, "POST", at+"/dispute", fields{"statement": "An estimate"})
	s.call(201, "POST", at+"/dispute", fields{"statement": "This is an estimate, not my meter"})
	if b := s.call(200, "GET", meter, nil)["bills"].([]any)[0].(fields); b["state"] != "DISPUTED" || b["case_id"] == nil {
		t.Fatalf("a disputed bill %v", b)
	}

	// A repair whose cost the owner and the tenant share. The tenant agrees to
	// exactly the offer that was shown.
	issue := fields{"issue_ref": ids.New(), "relationship": "TENANT", "category": "PLUMBING", "priority": "HIGH", "description": "The bath leaks into the hall"}
	stranger.call(404, "POST", "/resident-issues/"+source, issue)
	repair := s.call(202, "POST", "/resident-issues/"+source, issue)["request_id"].(string)
	work := "/api/v1/owner/maintenance/" + repair
	m := p.checked(p.as(home.tok, "GET", work, nil), 200)
	p.checked(p.ifMatch(home.tok, "PATCH", work, versionOf(m), fields{"priority": "HIGH", "responsibility": "SHARED"}), 200)
	p.ownerCommand(home.tok, "/maintenance/"+repair+"/request-quotes", fields{"sourcing": "SELF_SOURCED"})
	paper := p.platformEnv.upload(t, home.tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("quote"))
	m = p.checked(p.as(home.tok, "POST", work+"/quotes", fields{"provider_display_name": "The plumber next door", "scope": "Replace the bath seal", "amount_minor": 10000, "evidence_media_ids": []ids.ID{paper}}), 201)
	quote := m["quotes"].([]any)[0].(fields)
	offer := func(part int) {
		t.Helper()
		m = p.checked(p.as(home.tok, "GET", work, nil), 200)
		p.checked(p.as(home.tok, "POST", work+"/cost-share", fields{"request_version": m["version"], "quote_id": quote["id"], "owner_minor": part, "expires_at": time.Now().UTC().Add(time.Hour)}), 200)
	}
	share := "/resident-issues/" + repair + "/cost-share"
	offer(5000)
	stranger.call(404, "GET", share, nil)
	first := s.call(200, "GET", share, nil)
	if first["resident_minor"] != 5000.0 || strings.Contains(asText(first), "plumber next door") {
		t.Fatalf("the offer to share %v", first)
	}
	offer(7000)
	s.call(409, "POST", share, fields{"decision": "ACCEPTED", "digest": first["digest"]})
	next := s.call(200, "GET", share, nil)
	stranger.call(404, "POST", share, fields{"decision": "ACCEPTED", "digest": next["digest"]})
	s.call(200, "POST", share, fields{"decision": "ACCEPTED", "digest": next["digest"]})
	if v := s.call(200, "GET", share, nil); v["state"] != "ACCEPTED" || v["resident_minor"] != 3000.0 {
		t.Fatalf("the agreed share %v", v)
	}

	// The owner shares a paper of this lease and sees that it was read.
	plan := p.platformEnv.upload(t, home.tok, "DOCUMENT", "application/pdf", "FLOOR_PLAN", pdf("floor plan"))
	file := holder(201, "POST", "/customer-files", fields{"kind": "tenancy", "record_id": source, "property_id": owner.property, "media_id": plan, "category": "SPECIFICATION", "title": "Floor plan", "expires_at": time.Now().UTC().AddDate(0, 1, 0)})
	matter := "/transactions/" + tenancy
	stranger.call(404, "GET", matter+"/progress", nil)
	seen := s.call(200, "GET", matter+"/progress", nil)
	if len(seen["files"].([]any)) != 1 {
		t.Fatalf("papers of the lease %v", seen)
	}
	link := matter + "/files/" + idIn(file) + "/link"
	stranger.call(404, "GET", link, nil)
	opensLink(t, s.call(200, "GET", link, nil))
	if read := asText(holder(200, "GET", "/customer-files?property_id="+owner.property.String(), nil)); !strings.Contains(read, `"reads":1`) {
		t.Fatalf("the owner does not see that the paper was read: %s", read)
	}
	holder(200, "POST", "/customer-files/"+idIn(file)+"/withdraw", fields{})
	s.call(404, "GET", link, nil)

	// A promise that was not kept: asked, offered, accepted, done, confirmed.
	ask := fields{"record_id": tenancy, "reason": "UNMET_CONDITION", "wanted": "COMPENSATION", "statement": "The bath was promised to be new."}
	stranger.call(404, "POST", "/remedies", ask)
	wanted := s.call(201, "POST", "/remedies", ask)
	s.call(409, "POST", "/remedies", ask)
	step := "/remedies/" + idIn(wanted) + "/steps"
	holder(200, "POST", step, fields{"version": wanted["version"], "action": "OFFER", "amount_minor": 5000, "currency": "NGN", "note": "A part of the rent comes back"})
	s.answers(s.matter("REMEDY", "remedy", "OFFERED"), "ACCEPT", nil)
	now := holder(200, "GET", "/remedies?property_id="+owner.property.String(), nil)["items"].([]any)[0].(fields)
	holder(200, "POST", step, fields{"version": now["version"], "action": "DONE", "reference": "Credit note 1", "note": "Taken off the next rent"})
	s.answers(s.matter("REMEDY", "remedy", "DONE"), "CONFIRM", nil)
	if list := s.items("/remedies"); len(list) != 1 || list[0].(fields)["state"] != "CONFIRMED" {
		t.Fatalf("remedies %v", list)
	}
}

// looksAround is what somebody does before they decide on a place.
func (s *shopper) looksAround(place string) {
	t := s.p.t
	t.Helper()
	s.call(200, "GET", "/properties/"+place+"/passport", nil)
	if cover, _ := s.call(200, "GET", "/properties/"+place, nil)["property"].(fields)["cover_media_id"].(string); cover != "" {
		eventually(t, 60*time.Second, "the picture opens", func() bool {
			r := s.p.as(s.token, "POST", "/api/v1/marketplace/properties/"+place+"/media/"+cover+"/link?size=SMALL", fields{})
			return r.status == 200 && strings.Contains(string(r.body), `"url"`)
		})
	}
	s.call(201, "POST", "/inquiries", fields{"property_id": place, "occupants": 2, "term_months": 12, "intended_move_in": onDay(30)})
	table := s.call(201, "POST", "/property-comparisons", fields{"title": "Homes", "property_ids": []string{place}})
	path := "/property-comparisons/" + idIn(table)
	s.call(201, "POST", path+"/notes", fields{"body": "Close to work", "property_id": place})
	if v := s.call(200, "PATCH", path, fields{"title": "Homes near work", "property_ids": []string{place}, "version": table["version"]}); v["title"] != "Homes near work" {
		t.Fatalf("comparison %v", v)
	}
	s.call(200, "DELETE", path, nil)
	s.call(404, "GET", path, nil)
	search := s.call(201, "POST", "/saved-searches", fields{"name": "Lagos", "filters": fields{"journey": "RENT"}, "alerts": []string{"NEW"}})
	s.call(200, "DELETE", "/saved-searches/"+idIn(search), nil)
	s.call(200, "DELETE", "/properties/recent", nil)
}

// asText is a part of an answer as JSON, to compare or to search in.
func asText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
