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
