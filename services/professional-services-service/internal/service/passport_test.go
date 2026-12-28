package service

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// standing reads what the property's service sees without a user.
func (w *world) standing(source string, property ids.ID, component string) string {
	w.T.Helper()
	r := w.Service(platform.PropertyOperationsService, ids.Nil, "GET", "/professionals/property-passports/"+property.String()+"/components?source="+source, "", nil)
	want(w.T, r, 200, "")
	for _, x := range items(r.Data()) {
		if x := x.(map[string]any); x["id"] == component {
			return x["state"].(string) + ":" + x["standing"].(string)
		}
	}
	return ""
}

// PS-J46 and PS-J47 (service part): the professional side of the passport and its trust gate.
func TestPS25PassportAndPublicationTrustGate(t *testing.T) {
	w := newWorld(t)
	p := w.signUp("lawyer")
	p.qualify("LAWYER", "NG")
	off := p.offer("TITLE_SEARCH", "NG")
	owner, buyer, stranger := w.customer(platform.IndividualOwnerService), w.customer(platform.MarketplaceService), w.customer(platform.IndividualOwnerService)
	home := ids.New()
	m := p.engage(owner, off, "TITLE_SEARCH", "NG-LA", obj{"property_ref": home})
	r := p.sign(p.final(m, "TITLE_REPORT", obj{"case_id": p.title(m)}), "TITLE_SEARCH")
	path := "/reports/" + r["id"].(string)
	in := obj{"source": "individual-owner", "property_ref": home, "public_summary": "The registry search found one owner.", "visibility": "BUYER"}
	p.refused(409, "REPORT_NOT_CURRENT", "POST", path+"/passport", in) // the client has not received it
	p.ok("POST", path+"/deliver", nil)
	spoofed := obj{"source": "individual-owner", "property_ref": ids.New(), "public_summary": in["public_summary"], "visibility": "BUYER"}
	p.refused(409, "PROPERTY_MISMATCH", "POST", path+"/passport", spoofed)
	other := w.signUp("other")
	other.qualify("LAWYER", "NG")
	other.refused(404, "REPORT_NOT_FOUND", "POST", path+"/passport", in)
	x := p.ok("POST", path+"/passport", in)
	p.refused(409, "DUPLICATE", "POST", path+"/passport", in)

	// The holder of the property decides; nobody else can see the offer.
	passport := "/property-passports/" + home.String()
	entry := passport + "/components/" + x["id"].(string)
	accept := obj{"version": x["version"], "action": "ACCEPT", "reason": "Matches our papers."}
	if n := items(stranger.ok("GET", passport+"/offers", nil)); len(n) != 0 {
		t.Fatalf("an offer without consent leaked: %v", n)
	}
	stranger.refused(404, "COMPONENT_NOT_FOUND", "POST", entry+"/decide", accept)
	buyer.refused(403, "", "POST", entry+"/decide", accept)
	owner.refused(404, "COMPONENT_NOT_FOUND", "POST", "/property-passports/"+ids.New().String()+"/components/"+x["id"].(string)+"/decide", accept)
	owner.refused(409, "VISIBILITY_TOO_WIDE", "POST", entry+"/decide", obj{"version": x["version"], "action": "ACCEPT", "reason": "Show it to everybody.", "visibility": "PUBLIC"})
	x = owner.ok("POST", entry+"/decide", accept)
	if s := w.standing("individual-owner", home, x["id"].(string)); s != "ACCEPTED:CURRENT" {
		t.Fatalf("standing %s", s)
	}
	if s := w.standing("business-operations", home, x["id"].(string)); s != "" {
		t.Fatalf("one id in two registries was mixed up: %s", s)
	}
	want(t, w.Service(platform.BusinessOperationsService, ids.Nil, "GET", "/professionals/property-passports/"+home.String()+"/components?source=individual-owner", "", nil), 404, "PASSPORT_NOT_FOUND")

	// The report opens for whom the holder lets in, and every reading is kept.
	read := obj{"audience": "BUYER", "reader": "grant:" + ids.New().String(), "purpose": "Due diligence before purchase"}
	d := owner.ok("POST", entry+"/report", read)
	if d["manifest_digest"] != x["manifest_digest"] || len(d["reviews"].([]any)) != 0 {
		t.Fatalf("report %v", d["manifest_digest"])
	}
	if n := w.scan(`SELECT count(*)::text FROM access_log WHERE subject_id=$1 AND purpose=$2`, r["id"], read["purpose"]); n != "1" {
		t.Fatalf("%s readings", n)
	}

	// A valuation written for the former owner does not follow the property.
	v := p.issue(m, "GENERAL_REPORT", "TITLE_SEARCH", nil)
	y := p.ok("POST", "/reports/"+v["id"].(string)+"/passport", in)
	private := passport + "/components/" + y["id"].(string)
	owner.ok("POST", private+"/decide", obj{"version": y["version"], "action": "ACCEPT", "reason": "Matches our papers."})
	w.scan(`UPDATE passport_components SET kind='LEGAL_OPINION',version=version+1 WHERE id=$1 RETURNING kind`, y["id"])
	stranger.ok("POST", entry+"/report", obj{"audience": "OWNER", "reader": "the new owner", "purpose": "I bought this house"})
	stranger.refused(404, "COMPONENT_NOT_FOUND", "POST", private+"/report", obj{"audience": "OWNER", "reader": "the new owner", "purpose": "I bought this house"})

	// The client can take consent back at any time.
	z := owner.ok("POST", "/passport-consents/"+y["id"].(string), obj{"version": w.version("passport_components", y["id"]), "allow": false})
	if z["state"] != "WITHDRAWN" {
		t.Fatalf("consent %v", z)
	}

	// A correction supersedes, a decision locks, a restriction warns, time runs out.
	judge := ids.New()
	lock := func(action, ref string) {
		want(t, w.admin(judge, "POST", "/professionals/integrity-decisions", obj{"subject_type": "REPORT", "subject_id": r["id"], "action": action, "reason": "The registry disputes one entry.", "decision_reference": ref, "decision_version": 1}), 201, "")
	}
	lock("QUARANTINE", "fake-title-1")
	if s := w.standing("individual-owner", home, x["id"].(string)); s != "ACCEPTED:QUARANTINED" {
		t.Fatalf("standing %s", s)
	}
	if n := w.scan(`SELECT count(*)::text FROM outbox_events WHERE event_type='professional.passport.component_changed.v1' AND payload->>'component_id'=$1 AND payload->>'standing'='QUARANTINED'`, x["id"]); n != "1" {
		t.Fatalf("%s announcements", n)
	}
	lock("RESTORE", "fake-title-2")
	w.sweep()
	if n := w.scan(`SELECT standing FROM passport_components WHERE id=$1`, x["id"]); n != "CURRENT" {
		t.Fatalf("restored %s", n)
	}
	w.scan(`UPDATE credentials SET state='SUSPENDED',version=version+1 WHERE account_id=$1 RETURNING state`, p.id)
	w.sweep()
	if s := w.standing("individual-owner", home, x["id"].(string)); s != "ACCEPTED:SIGNER_RESTRICTED" {
		t.Fatalf("standing %s", s)
	}
	w.scan(`UPDATE credentials SET state='VERIFIED',version=version+1 WHERE account_id=$1 RETURNING state`, p.id)
	p.ok("POST", path+"/withdraw", obj{"reason": "I searched the wrong plot number."})
	if s := w.standing("individual-owner", home, x["id"].(string)); s != "ACCEPTED:WITHDRAWN" {
		t.Fatalf("standing %s", s)
	}

	// Somebody else's report about the property needs its client first.
	m2 := p.engage(buyer, off, "TITLE_SEARCH", "NG-LA", obj{"property_ref": home})
	b := p.issue(m2, "GENERAL_REPORT", "TITLE_SEARCH", obj{"valid_until": w.RT.Now().AddDate(0, 0, 20).Format(time.DateOnly)})
	q := p.ok("POST", "/reports/"+b["id"].(string)+"/passport", obj{"source": "individual-owner", "property_ref": home, "public_summary": "Second search for a buyer.", "visibility": "PUBLIC"})
	path = passport + "/components/" + q["id"].(string) + "/decide"
	owner.refused(404, "COMPONENT_NOT_FOUND", "POST", path, obj{"version": q["version"], "action": "ACCEPT", "reason": "I want this one."})
	stranger.refused(404, "COMPONENT_NOT_FOUND", "POST", "/passport-consents/"+q["id"].(string), obj{"version": q["version"], "allow": true})
	q = buyer.ok("POST", "/passport-consents/"+q["id"].(string), obj{"version": q["version"], "allow": true})
	owner.ok("POST", path, obj{"version": q["version"], "action": "ACCEPT", "reason": "It confirms the first."})
	w.now += 30 * 24 * time.Hour
	w.sweep()
	if n := w.scan(`SELECT count(*)::text FROM outbox_events WHERE event_type='professional.passport.component_changed.v1' AND payload->>'component_id'=$1 AND payload->>'standing'='EXPIRED'`, q["id"]); n != "1" {
		t.Fatalf("%s expiry announcements", n)
	}
}

// title is a complete title search without anything adverse.
func (p *person) title(mandate string) string {
	p.w.T.Helper()
	k := p.kase(mandate, "title", "TITLE_SEARCH", obj{"parcel_ref": "LA/12/345", "registry": "Lagos Lands Registry", "search_valid_days": 90, "current_owner": "Ada Seller"}, nil)
	doc := p.file(mandate, "TITLE", nil)
	p.record(k, "chain", obj{"from": "Lagos State", "to": "Ada Seller", "instrument": "DEED", "reference": "D-1", "dated_on": "1990-01-01", "registered": true, "verified": true}, ev(doc))
	p.record(k, "searches", obj{"parcel_ref": "LA/12/345", "authority": "Lagos Lands Registry", "subject": "TITLE", "official_reference": "S-1", "searched_on": p.w.day(-1), "result": "NOTHING_ADVERSE", "provenance": "OFFICIAL_DOCUMENT"}, ev(doc))
	p.clean(k)
	return k
}

func (w *world) version(table string, id any) int {
	w.T.Helper()
	n := 0
	for _, c := range w.scan(`SELECT version::text FROM `+table+` WHERE id=$1`, id) {
		n = n*10 + int(c-'0')
	}
	return n
}
