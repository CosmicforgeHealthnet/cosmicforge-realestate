package e2e

import (
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Read through the gateway again after revocation. A continuation token
// grants no access, even if it originally came from a live assignment.
func checkPMRepairPages(t *testing.T, p *platformEnv, token, source, mandate, property string, create func(string), revoke func()) {
	t.Helper()
	create("Inspect damaged pipe")
	create("Replace leaking valve")
	path := "/api/v1/property-manager/maintenance?mandate_id=" + mandate + "&mandate_source=" + source + "&limit=1"
	read := func(token, suffix string) response { return p.asUser(token, "GET", path+suffix, nil, "") }
	page := func(suffix, want string, more bool) string {
		t.Helper()
		d := dataMap(t, read(token, suffix), 200)
		rows := d["items"].([]any)
		if d["property_id"] != property || d["mandate_source"] != source || d["mandate_id"] != mandate || len(rows) != 1 || rows[0].(map[string]any)["title"] != want {
			t.Fatal("wrong record on " + source + " page")
		}
		meta := d["page"].(map[string]any)
		next, _ := meta["next_cursor"].(string)
		if meta["has_more"] != more || (next != "") != more {
			t.Fatal("unexpected page metadata", source, meta["has_more"])
		}
		return next
	}
	next := "&cursor=" + url.QueryEscape(page("", "Replace leaking valve", true))
	create("Repair the gate latch")
	page(next, "Inspect damaged pipe", false)
	mustStatus(t, read(token, "&cursor=invalid!"), 400)
	revoke()
	if r := read(token, next); r.status != 403 && r.status != 404 {
		t.Fatal("expected revoked access denial", source, r.status)
	}
}

func TestPropertyManagerRecordPagesOwnerRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListingOf(t, "pm-pages", "RENT_LONG_TERM", []string{"property.view", "maintenance.request"}, 0)
	checkPMRepairPages(t, p, m.mgrTok, "OWNER", m.mandateID, m.propertyID.String(), func(title string) {
		receipt := p.pmCommand(t, m, "MAINTENANCE_CREATE", map[string]any{"title": title, "description": "Maintenance found on inspection", "category": "PLUMBING", "priority": "NORMAL"}, "")
		if receipt["state"] != "COMMITTED" {
			t.Fatal("repair not accepted", receipt["reason_code"])
		}
	}, func() {
		mustStatus(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	})
}

func TestPropertyManagerRecordPagesBusinessRealProcess(t *testing.T) {
	p := startCrossPlatform(t)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	m := delegateToManager(t, p, b, "pm-pages@manager.cross", []string{"maintenance:write"})
	checkPMRepairPages(t, p.platformEnv, m.tok, "BUSINESS", m.mandate.String(), b.property.String(), func(title string) {
		m.committed(t, "MAINTENANCE_CREATE", map[string]any{"kind": "CORRECTIVE", "title": title}, "")
	}, func() {
		path := "/manager-assignments/" + m.assignment.ID.String()
		b.must(b.owner, "POST", path+"/revoke", map[string]any{"version": b.opsGet(path).Version, "reason": "Mandate ended"}, 200)
	})
}
