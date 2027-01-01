package integration

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/relations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func customerNamed() serviceauth.Delegation {
	return serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
}

func (b *building) tenancy(home, tenant ids.ID, state string) ids.ID {
	id := ids.New()
	b.unlinked(`INSERT INTO po_owner.tenancies(id,property_id,agreement_id,customer_ref_id,tenant_display_name,status,start_date,rent_minor,currency,frequency,due_day,rent_collection,deposit_handling,created_at,updated_at)
 VALUES($1,$2,$1,$3,'Tenant',$4,current_date,100000,'NGN','ANNUAL',1,'OFF_PLATFORM','NONE',now(),now())`, id, home, tenant, state)
	return id
}

// A tenant and an owner talk about their tenancy. Contacts stay hidden until
// both agree, asking for money outside the platform is marked, and nobody
// else reads along.
func TestCustomerAndOwnerTalk(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("landlady", "+2348030000321")
	home := b.property(account, "12 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	other, _ := b.owner("otherowner", "+2348030000322")
	other, _ = b.adopt(other, authority.Owner)
	ada, eve := customerNamed(), customerNamed()
	tenancy := b.tenancy(home, ada.ActorID, "ACTIVE")

	desk := func(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, who, method, "/desk/conversations"+path, body)
	}
	open := map[string]any{"source_domain": "individual-owner", "kind": "tenancy", "record_id": tenancy, "customer_name": "Ada", "text": "The tap drips. Call me on 0803 123 4567 or ada@mail.test"}
	desk(404, eve, "POST", "", open)
	thread := obj(desk(201, ada, "POST", "", open)["conversation"])
	id := thread["id"].(string)
	desk(404, eve, "GET", "/"+id, nil)
	// Customers see their own conversations without naming a property.
	if items := desk(200, ada, "GET", "", nil)["items"].([]any); len(items) != 1 || obj(items[0])["id"] != id {
		t.Fatalf("the customer's conversations %v", items)
	}
	if items := desk(200, eve, "GET", "", nil)["items"].([]any); len(items) != 0 {
		t.Fatalf("somebody else's conversations %v", items)
	}
	base := "/workspaces/" + owner.OrganizationID.String() + "/conversations"
	b.must(400, owner, "GET", base, nil)
	list := b.must(200, owner, "GET", base+"?property_id="+home.String(), nil)
	if items := list.data["items"].([]any); len(items) != 1 || obj(items[0])["unread"].(float64) != 1 || strings.Contains(list.raw, ada.ActorID.String()) {
		t.Fatalf("conversations %s", list.raw)
	}
	b.must(404, other, "GET", "/workspaces/"+other.OrganizationID.String()+"/conversations/"+id, nil)
	b.must(403, other, "GET", base+"/"+id, nil)
	seen := b.must(200, owner, "GET", base+"/"+id, nil)
	if strings.Contains(seen.raw, "123 4567") || strings.Contains(seen.raw, "mail.test") || !strings.Contains(seen.raw, "CONTACT_DETAILS") {
		t.Fatalf("a contact was shown before both agreed: %s", seen.raw)
	}
	events := `SELECT count(*) FROM outbox_events WHERE event_type='property_operations.customer_record.changed.v1' AND payload->>'customer_id'=$1`
	sent := b.count(events, ada.ActorID.String())
	b.must(200, owner, "POST", base+"/"+id+"/messages", map[string]any{"text": "Please transfer the repair money to my GTBank account 0123456789"})
	if b.count(events, ada.ActorID.String()) != sent+1 {
		t.Fatal("Marketplace was not told")
	}
	// The event names whose records to read and nothing else.
	schema, err := os.ReadFile("../../../../contracts/events/property-operations/" + relations.Changed + ".schema.json")
	if err != nil || !strings.Contains(string(schema), `"additionalProperties": false`) {
		t.Fatalf("event contract: %v", err)
	}
	if n := b.count(`SELECT count(*) FROM outbox_events WHERE event_type=$1 AND (SELECT array_agg(k) FROM jsonb_object_keys(payload) k)<>ARRAY['customer_id']`, relations.Changed); n != 0 {
		t.Fatalf("%d events say more than their contract", n)
	}
	page := desk(200, ada, "GET", "/"+id+"?limit=1", nil)
	last := obj(page["messages"].([]any)[0])
	if w := last["warnings"].([]any); len(w) != 1 || w[0] != "PAYMENT_OUTSIDE" || page["next_before"] == nil {
		t.Fatalf("page %v", page)
	}
	state := func() string {
		for _, x := range b.signed(200, platform.MarketplaceService, ada, "GET", "/desk/records", nil)["items"].([]any) {
			if r := obj(x); r["kind"] == "conversation" {
				return r["state"].(string)
			}
		}
		return ""
	}
	if s := state(); s != "NEW_MESSAGE" {
		t.Fatalf("the record is %q", s)
	}
	desk(400, ada, "POST", "/"+id+"/read", map[string]any{"message_id": ids.New()})
	desk(200, ada, "POST", "/"+id+"/read", map[string]any{"message_id": last["id"]})
	if s := state(); s != "OPEN" {
		t.Fatalf("the record is %q", s)
	}

	// One side alone reveals nothing; taking back hides again.
	v := obj(desk(200, ada, "POST", "/"+id+"/contact", map[string]any{"contact": "0803 123 4567"})["conversation"])
	if v["i_shared_contact"] != true || v["their_contact"] != nil {
		t.Fatalf("contact %v", v)
	}
	v = obj(b.must(200, owner, "POST", base+"/"+id+"/contact", map[string]any{"contact": "landlady@mail.test"}).data["conversation"])
	if v["their_contact"] != "0803 123 4567" {
		t.Fatalf("contact %v", v)
	}
	desk(200, ada, "POST", "/"+id+"/contact", map[string]any{"contact": ""})
	if raw := b.must(200, owner, "GET", base+"/"+id, nil).raw; strings.Contains(raw, "123 4567") {
		t.Fatalf("the contact stayed: %s", raw)
	}

	call := map[string]any{"mode": "VIDEO", "starts_at": time.Now().Add(48 * time.Hour), "topic": "Look at the tap together"}
	asked := obj(desk(200, ada, "POST", "/"+id+"/calls", call)["calls"].([]any)[0])
	b.must(409, owner, "POST", base+"/"+id+"/calls", call)
	agree := map[string]any{"version": asked["version"], "decision": "AGREE"}
	desk(409, ada, "POST", "/"+id+"/calls/"+asked["id"].(string)+"/answer", agree)
	b.must(200, owner, "POST", base+"/"+id+"/calls/"+asked["id"].(string)+"/answer", agree)

	for range 19 {
		desk(200, ada, "POST", "/"+id+"/messages", map[string]any{"text": "And the light."})
	}
	desk(429, ada, "POST", "/"+id+"/messages", map[string]any{"text": "And the light."})
	if _, err := b.rt.Pool.Exec(t.Context(), `UPDATE property_operations.customer_thread_messages SET body='x'`); err == nil {
		t.Fatal("a message was changed")
	}

	// The next owner of the home does not inherit the first one's talks
	// before the place is theirs, and the first one loses them then.
	b.exec(`UPDATE po_owner.properties SET owner_account_id=(SELECT source_account_id FROM property_operations.account_origins WHERE account_id=$2 AND origin='OWNER') WHERE id=$1`, home, other.ActorID)
	b.must(404, owner, "GET", base+"/"+id, nil)
}

// Only a deal that took place is reviewed, once. The owner answers and
// challenges but cannot hide; the platform removes, and another person
// decides the appeal.
func TestCustomerReviewsWhatTookPlace(t *testing.T) {
	b := buildingFixture(t)
	owner, account := b.owner("landlady", "+2348030000321")
	home := b.property(account, "12 Rose Street")
	owner, _ = b.adopt(owner, authority.Owner, home)
	ada, eve := customerNamed(), customerNamed()
	lived, waiting := b.tenancy(home, ada.ActorID, "ENDED"), b.tenancy(home, eve.ActorID, "PENDING_MOVE_IN")
	desk := func(want int, who serviceauth.Delegation, method, path string, body any) map[string]any {
		t.Helper()
		return b.signed(want, platform.MarketplaceService, who, method, "/desk/reviews"+path, body)
	}
	review := func(record ids.ID) map[string]any {
		return map[string]any{"source_domain": "individual-owner", "kind": "tenancy", "record_id": record, "overall": 2, "communication": 1, "maintenance": 2, "body": "The roof leaked for a month."}
	}
	desk(409, eve, "POST", "", review(waiting))
	desk(404, eve, "POST", "", review(lived))
	desk(400, ada, "POST", "", with(review(lived), "body", "Call 08031234567 for the truth"))
	desk(400, ada, "POST", "", with(review(lived), "safety", 6))
	id := desk(201, ada, "POST", "", review(lived))["id"].(string)
	desk(409, ada, "POST", "", review(lived))

	place := func() map[string]any {
		return b.signed(200, platform.MarketplaceService, serviceauth.Delegation{}, "GET", "/desk/places/individual-owner/"+home.String()+"/reviews", nil)
	}
	p := place()
	if s := obj(p["score"]); s["count"].(float64) != 1 || s["overall"].(float64) != 2 || s["safety"] != nil {
		t.Fatalf("score %v", p)
	}
	base := "/workspaces/" + owner.OrganizationID.String() + "/customer-reviews"
	held := obj(b.must(200, owner, "GET", base+"?property_id="+home.String(), nil).data["items"].([]any)[0])
	b.must(200, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": held["version"], "action": "RESPOND", "text": "The roof is new since May."})
	b.must(400, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": 2, "action": "CHALLENGE", "text": "Too low"})
	b.must(200, owner, "POST", base+"/"+id+"/answer", map[string]any{"version": 2, "action": "CHALLENGE", "reason": "FACTUALLY_WRONG", "text": "It leaked for two days."})
	if v := obj(place()["items"].([]any)[0]); v["challenged"] != true || v["response"] != "The roof is new since May." {
		t.Fatalf("a challenge must hide nothing: %v", v)
	}
	decide := func(want int, who serviceauth.Delegation, version int, what string) map[string]any {
		t.Helper()
		return b.signed(want, platform.AdminService, who, "POST", "/passports/reviews/"+id+"/decision", map[string]any{"version": version, "decision": what, "reason": "The repair invoice shows two days"})
	}
	if n := len(b.signed(200, platform.AdminService, b.reviewer, "GET", "/passports/reviews", nil)["items"].([]any)); n != 1 {
		t.Fatalf("%d reviews to decide", n)
	}
	decide(409, b.reviewer, 2, "REMOVE")
	decide(200, b.reviewer, 3, "REMOVE")
	if s := obj(place()["score"]); s["count"].(float64) != 0 {
		t.Fatal("a removed review counts")
	}
	appeal := map[string]any{"version": 4, "statement": "My photographs show four weeks of water."}
	desk(404, eve, "POST", "/"+id+"/appeal", appeal)
	desk(200, ada, "POST", "/"+id+"/appeal", appeal)
	decide(403, b.reviewer, 5, "REMOVE")
	decide(200, b.second, 5, "KEEP")
	if s := obj(place()["score"]); s["count"].(float64) != 1 {
		t.Fatal("the restored review is missing")
	}
	if _, err := b.rt.Pool.Exec(t.Context(), `UPDATE property_operations.place_reviews SET overall=5`); err == nil {
		t.Fatal("a rating was changed")
	}
}

// Staff speak for their company only at the properties where it lets them.
func TestStaffTalkWithinTheirRights(t *testing.T) {
	f, _ := canonicalFixture(t)
	boss := &person{email: "boss@company.invalid", phone: "+2348030000002"}
	rep := f.join(boss)
	f.must(201, rep, "POST", "/companies", map[string]any{"name": "Boss Homes"})
	org, account, branch := f.verifiedCompany(boss.email)
	hotel, annex := ids.New(), ids.New()
	f.companyProperty(hotel, org, account, branch, true)
	f.companyProperty(annex, org, account, branch, true)
	f.adopt(rep, authority.Business, hotel, annex)
	staff := &person{email: "staff@company.invalid", phone: "+2348030000003"}
	colleague := f.join(staff)
	f.must(201, colleague, "POST", "/companies", map[string]any{"name": "Staff Homes"})
	role, member := ids.New(), ids.New()
	f.company(`INSERT INTO po_business.role_templates(id,organisation_id,role_key,name,version) VALUES($1,$2,$3,'Desk',1)`, role, org, ids.New())
	f.company(`INSERT INTO po_business.role_permissions(role_id,permission) VALUES($1,'support:read'),($1,'support:write')`, role)
	f.company(`INSERT INTO po_business.staff_memberships(id,organisation_id,account_id,role_id,kind,status,effective_at,scope_id)
 SELECT $1,$2,id,$3,'EMPLOYEE','ACTIVE',now(),$2 FROM po_business.business_accounts WHERE email=$4`, member, org, role, staff.email)
	for _, c := range []string{"support:read", "support:write"} {
		f.company(`INSERT INTO po_business.staff_scope_grants(id,organisation_id,membership_id,capability,scope_kind,scope_id,inherit,deny,effective_at) VALUES($1,$2,$3,$4,'PROPERTY',$5,true,false,now()-interval '1 minute')`, ids.New(), org, member, c, hotel)
	}
	colleague = f.actorOf(f.signIn(staff))
	f.verifiedCompany(staff.email)
	s, session := authority.New(f.rt.Pool), authority.Session{AccountID: colleague.ActorID, SessionID: colleague.ActorSessionID}
	c, err := s.WorkspaceCandidate(t.Context(), session, authority.Business, org)
	if err != nil {
		t.Fatal(err)
	}
	expiry := time.Now().Add(time.Hour)
	w, err := s.ImportWorkspace(t.Context(), session, c, &expiry)
	if err != nil {
		t.Fatal(err)
	}
	colleague.OrganizationID = w.ID

	ada := customerNamed()
	talk := map[ids.ID]string{}
	for _, place := range []ids.ID{hotel, annex} {
		viewing := ids.New()
		f.company(`INSERT INTO po_business.viewings(id,organisation_id,scope_kind,scope_id,property_id,kind,state,title,counterparty_reference,created_by_service,starts_at) VALUES($1,$2,'PROPERTY',$3,$3,'IN_PERSON','REQUESTED','Look at the flat',$4,'marketplace-service',now())`, viewing, org, place, "marketplace-service:account:"+ada.ActorID.String())
		talk[place] = obj(f.signed(201, platform.MarketplaceService, ada, "POST", "/desk/conversations", map[string]any{"source_domain": "business-operations", "kind": "viewing", "record_id": viewing, "customer_name": "Ada", "text": "Is there a lift?"})["conversation"])["id"].(string)
	}
	base := "/workspaces/" + w.ID.String() + "/conversations"
	f.must(200, colleague, "GET", base+"?property_id="+hotel.String(), nil)
	f.must(403, colleague, "GET", base+"?property_id="+annex.String(), nil)
	f.must(200, colleague, "POST", base+"/"+talk[hotel]+"/messages", map[string]any{"text": "Yes, two."})
	f.must(403, colleague, "POST", base+"/"+talk[annex]+"/messages", map[string]any{"text": "Yes, two."})
	f.must(403, colleague, "GET", base+"/"+talk[annex], nil)
	f.company(`UPDATE po_business.staff_memberships SET status='SUSPENDED' WHERE id=$1`, member)
	f.must(403, colleague, "POST", base+"/"+talk[hotel]+"/messages", map[string]any{"text": "One more thing."})
}

func obj(v any) map[string]any { m, _ := v.(map[string]any); return m }
