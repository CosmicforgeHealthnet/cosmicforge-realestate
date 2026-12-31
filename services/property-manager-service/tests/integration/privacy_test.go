package integration

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/workspace"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// TestPrivacyExportConsentRestrictionAndErasure covers S16-03: an export is
// answered with a PDF of the manager's own records stored in Media and
// downloaded through a short-lived URL; the consent register is append-only
// and withdrawing profile-publication consent withdraws the published
// profile; rectification, restriction and erasure become Admin
// PRIVACY_REQUEST cases decided only by admin-service; an approved erasure
// is refused under a legal hold and otherwise anonymises the account and
// profile, ends every session and closes the account.
func TestPrivacyExportConsentRestrictionAndErasure(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, _, _ := publishedManager(t, k, fake, "privacy@pm.test")
	ctx := context.Background()

	// Storage and Media doubles.
	var mu sync.Mutex
	var stored []byte
	media, status := ids.New(), "UPLOAD_PENDING"
	storage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		stored = b
		mu.Unlock()
	}))
	t.Cleanup(storage.Close)
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasSuffix(c.Path, "/uploads"):
			owner, _ := c.Body["owner"].(map[string]any)
			if owner["owner_type"] != "PRIVACY_EXPORT" || c.Body["access_classification"] != "PRIVATE" {
				return 400, map[string]any{"code": "BAD", "message": "bad upload"}
			}
			return 201, map[string]any{"media": map[string]any{"media_id": media}, "upload": map[string]any{"url": storage.URL + "/obj", "method": "PUT"}}
		case strings.HasSuffix(c.Path, "/complete"):
			status = "SCANNING"
			return 200, map[string]any{"media_id": media, "status": status}
		case strings.HasSuffix(c.Path, "/download-url"):
			return 200, map[string]any{"url": storage.URL + "/signed", "expires_at": time.Now().UTC().Add(5 * time.Minute)}
		default:
			return 200, map[string]any{"media_id": media, "status": status, "owner_domain": "property-manager", "media_class": "DOCUMENT", "access_classification": "PRIVATE"}
		}
	}
	ws := workspace.New(k.RT, nil)

	// Export: rendered from the manager's own records, fulfilled once scanned.
	exp := k.Actor(mgr, "POST", "/privacy-requests", "pv-exp", map[string]any{"kind": "EXPORT"})
	if exp.Status != 201 || exp.Data()["state"] != "RECEIVED" || exp.Data()["document_state"] != "PENDING" {
		t.Fatalf("export %d %s", exp.Status, exp.Raw)
	}
	eid := exp.Data()["id"].(string)
	if r := k.Actor(mgr, "POST", "/privacy-requests", "pv-exp2", map[string]any{"kind": "EXPORT"}); r.Status != 409 || errCode(r) != "PRIVACY_REQUEST_OPEN" {
		t.Fatalf("one open export at a time: %d %s", r.Status, r.Raw)
	}
	if err := ws.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	pdf := string(stored)
	mu.Unlock()
	if !strings.HasPrefix(pdf, "%PDF-1.4") || !strings.Contains(pdf, "privacy@pm.test") || !strings.Contains(pdf, `Public profile \(1\)`) {
		t.Fatalf("export PDF %q", pdf[:min(len(pdf), 200)])
	}
	if r := k.Actor(mgr, "GET", "/privacy-requests/"+eid+"/document", "", nil); r.Status != 409 {
		t.Fatalf("not ready while Media scans: %d %s", r.Status, r.Raw)
	}
	mu.Lock()
	status = "READY"
	mu.Unlock()
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE privacy_requests SET next_attempt_at=now() WHERE id=$1`, eid); err != nil {
		t.Fatal(err)
	}
	if err := ws.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if d := k.Actor(mgr, "GET", "/privacy-requests/"+eid+"/document", "", nil); d.Status != 200 || d.Data()["download"] == nil {
		t.Fatalf("export download %d %s", d.Status, d.Raw)
	}
	if r := k.Actor(k.Account("other@pm.test"), "GET", "/privacy-requests/"+eid+"/document", "", nil); r.Status != 404 {
		t.Fatalf("another account's export: %d", r.Status)
	}
	if s := k.scalar(`SELECT state FROM privacy_requests WHERE id=$1`, eid); s != "FULFILLED" {
		t.Fatalf("export fulfilled: %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM notification_requests WHERE account_id=$1 AND template_key='manager.privacy_request_updated'`, mgr).(int64); n != 1 {
		t.Fatalf("the manager is notified once: %d", n)
	}

	// Consent register: publishing recorded consent; withdrawing it withdraws the profile.
	consent := func(purpose string) map[string]any {
		for _, c := range k.Actor(mgr, "GET", "/consents", "", nil).Data()["items"].([]any) {
			if m := c.(map[string]any); m["purpose"] == purpose {
				return m
			}
		}
		return nil
	}
	if c := consent("PROFILE_PUBLICATION"); c["granted"] != true || c["source"] != "PROFILE_PUBLISH" {
		t.Fatalf("publication consent %v", c)
	}
	if r := k.Actor(mgr, "POST", "/consents", "pv-c1", map[string]any{"purpose": "MARKETING_COMMUNICATIONS", "granted": true}); r.Status != 201 {
		t.Fatalf("grant %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(mgr, "POST", "/consents", "pv-c2", map[string]any{"purpose": "PROFILE_PUBLICATION", "granted": false}); r.Status != 201 {
		t.Fatalf("withdraw %d %s", r.Status, r.Raw)
	}
	if s := k.scalar(`SELECT state FROM manager_profiles WHERE id=$1`, profile); s != "PAUSED" {
		t.Fatalf("withdrawn consent withdraws the profile: %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM outbox_events WHERE event_type='property_manager.profile.withdrawn.v1' AND aggregate_id=$1`, profile).(int64); n != 1 {
		t.Fatalf("projections are told: %d", n)
	}
	if c := consent("MARKETING_COMMUNICATIONS"); c["granted"] != true {
		t.Fatalf("marketing consent %v", c)
	}
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE account_consents SET granted=true WHERE account_id=$1`, mgr); err == nil {
		t.Fatal("the consent register is append-only")
	}

	// Rectification and erasure are Admin cases; only admin-service decides.
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	rect := k.Actor(mgr, "POST", "/privacy-requests", "pv-rect", map[string]any{"kind": "RECTIFICATION", "details": "My registered display name is misspelt."})
	if rect.Status != 201 || rect.Data()["state"] != "IN_REVIEW" {
		t.Fatalf("rectification %d %s", rect.Status, rect.Raw)
	}
	rid := rect.Data()["id"].(string)
	if n := k.scalar(`SELECT count(*) FROM admin_case_requests WHERE kind='PRIVACY_REQUEST' AND reference=$1`, "privacy_request:"+rid).(int64); n != 1 {
		t.Fatalf("an Admin case is raised: %d", n)
	}
	decide := func(id, key, decision string) domaintest.Response {
		return k.ServiceAs(platform.AdminService, admin, "POST", "/admin/privacy-requests/"+id+"/decision", key, map[string]any{"decision": decision, "note": "Reviewed by compliance"})
	}
	if r := ownerCall(k, ids.New(), "POST", "/admin/privacy-requests/"+rid+"/decision", "pv-own", map[string]any{"decision": "APPROVED"}); r.Status != 403 && r.Status != 404 {
		t.Fatalf("only admin-service decides: %d", r.Status)
	}
	if r := decide(rid, "pv-d1", "REJECTED"); r.Status != 200 || r.Data()["state"] != "REJECTED" {
		t.Fatalf("rectification decision %d %s", r.Status, r.Raw)
	}
	if r := decide(rid, "pv-d1b", "APPROVED"); r.Status != 409 || errCode(r) != "PRIVACY_REQUEST_DECIDED" {
		t.Fatalf("decided once: %d %s", r.Status, r.Raw)
	}

	// Erasure approved under a legal hold is blocked; released, it erases.
	session := ids.New()
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO auth_sessions(id,account_id,created_at,expires_at,last_refreshed_at) VALUES($1,$2,now(),now()+interval '1 day',now())`, session, mgr); err != nil {
		t.Fatal(err)
	}
	er := k.Actor(mgr, "POST", "/privacy-requests", "pv-er", map[string]any{"kind": "ERASURE"})
	if er.Status != 201 || er.Data()["state"] != "IN_REVIEW" {
		t.Fatalf("erasure %d %s", er.Status, er.Raw)
	}
	hold := k.ServiceAs(platform.AdminService, admin, "POST", "/legal-holds", "pv-lh", map[string]any{"account_id": mgr, "reason": "Regulator inquiry 2026-201"})
	if r := decide(er.Data()["id"].(string), "pv-d2", "APPROVED"); r.Status != 200 || r.Data()["state"] != "BLOCKED_LEGAL_HOLD" {
		t.Fatalf("erasure under a hold %d %s", r.Status, r.Raw)
	}
	if s := k.scalar(`SELECT email FROM domain_accounts WHERE id=$1`, mgr); s != "privacy@pm.test" {
		t.Fatalf("nothing erased under a hold: %v", s)
	}
	k.ServiceAs(platform.AdminService, admin, "POST", "/legal-holds/"+hold.Data()["id"].(string)+"/release", "pv-lhr", map[string]any{"reason": "Inquiry closed"})
	er2 := k.Actor(mgr, "POST", "/privacy-requests", "pv-er2", map[string]any{"kind": "ERASURE"})
	if r := decide(er2.Data()["id"].(string), "pv-d3", "APPROVED"); r.Status != 200 || r.Data()["state"] != "FULFILLED" {
		t.Fatalf("erasure %d %s", r.Status, r.Raw)
	}
	var email, name, status2, pname string
	if err := k.RT.Pool.QueryRow(ctx, `SELECT a.email,a.display_name,a.status,p.display_name FROM domain_accounts a JOIN manager_profiles p ON p.owner_id=a.id WHERE a.id=$1`, mgr).Scan(&email, &name, &status2, &pname); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(email, "@erased.invalid") || name != "Erased account" || status2 != "CLOSED" || pname != "Erased manager" {
		t.Fatalf("erased: %s %s %s %s", email, name, status2, pname)
	}
	if s := k.scalar(`SELECT revoke_reason FROM auth_sessions WHERE id=$1`, session); s != "ACCOUNT_ERASED" {
		t.Fatalf("sessions end: %v", s)
	}
	if n := k.scalar(`SELECT count(*) FROM privacy_requests WHERE account_id=$1`, mgr).(int64); n != 4 {
		t.Fatalf("records are retained: %d", n)
	}
}
