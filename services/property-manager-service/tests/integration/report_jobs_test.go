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

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestScheduledReportsRenderedToMedia covers S14-02: the schedule drafts the
// last complete period's report once per mandate (owner schedule MONTHLY)
// with its deadline; a submitted snapshot is rendered to a PDF uploaded to
// Media (only the reference is kept), confirmed once Media marks it READY;
// downloads are short-lived Media URLs for the manager and the owner source,
// never for another source; drafts are not rendered.
func TestScheduledReportsRenderedToMedia(t *testing.T) {
	k := newKit(t)
	mgr := k.Account("sched@pm.test")
	assignment, property := ids.New(), ids.New()
	p := assignmentPayload(assignment, property, mgr, "ACTIVE", 1, time.Now().UTC().Add(120*24*time.Hour))
	p["starts_at"] = time.Now().UTC().AddDate(0, -3, 0)
	if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", assignment, p)); err != nil {
		t.Fatal(err)
	}
	mandate := k.scalar(`SELECT id::text FROM owner_mandates WHERE owner_assignment_id=$1`, assignment).(string)

	// Storage and Media doubles: the upload lands in storage; Media scans it.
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
			if owner["owner_domain"] != "property-manager" || c.Body["mime_type"] != "application/pdf" {
				return 400, map[string]any{"code": "BAD", "message": "bad upload"}
			}
			return 201, map[string]any{"media": map[string]any{"media_id": media}, "upload": map[string]any{"url": storage.URL + "/obj", "method": "PUT", "headers": map[string]string{"Content-Type": "application/pdf"}}}
		case strings.HasSuffix(c.Path, "/complete"):
			status = "SCANNING"
			return 200, map[string]any{"media_id": media, "status": status}
		case strings.HasSuffix(c.Path, "/download-url"):
			return 200, map[string]any{"url": storage.URL + "/signed", "expires_at": time.Now().UTC().Add(5 * time.Minute)}
		default:
			return 200, map[string]any{"media_id": media, "status": status, "owner_domain": "property-manager", "media_class": "DOCUMENT", "access_classification": "PRIVATE"}
		}
	}
	m := reports.New(k.RT)
	ctx := context.Background()
	for i := 0; i < 2; i++ { // idempotent per period
		if err := m.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	list := k.Actor(mgr, "GET", "/reports?mandate_id="+mandate, "", nil)
	if n := k.scalar(`SELECT count(*) FROM manager_reports WHERE mandate_id=$1 AND kind='MONTHLY' AND state='DRAFT' AND due_at IS NOT NULL`, mandate).(int64); n != 1 {
		t.Fatalf("one scheduled monthly draft with a deadline, got %d (%s)", n, list.Raw)
	}
	rid := k.scalar(`SELECT id::text FROM manager_reports WHERE mandate_id=$1`, mandate).(string)
	if r := k.Actor(mgr, "GET", "/reports/"+rid+"/document", "", nil); r.Status != 404 {
		t.Fatalf("a draft is not rendered: %d", r.Status)
	}
	rep := k.Actor(mgr, "GET", "/reports/"+rid, "", nil).Data()
	if r := k.Actor(mgr, "POST", "/reports/"+rid+"/submit", "sub-1", map[string]any{"version": rep["version"]}); r.Status != 200 {
		t.Fatalf("submit %d %s", r.Status, r.Raw)
	}
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	pdf := string(stored)
	mu.Unlock()
	if !strings.HasPrefix(pdf, "%PDF-1.4") || !strings.Contains(pdf, "Ownesto Property Manager report") || !strings.Contains(pdf, "Content digest") || !strings.HasSuffix(strings.TrimSpace(pdf), "%%EOF") {
		t.Fatalf("rendered PDF %q", pdf[:min(len(pdf), 80)])
	}
	if r := k.Actor(mgr, "GET", "/reports/"+rid+"/document", "", nil); r.Status != 409 || !strings.Contains(string(r.Raw), "DOCUMENT_NOT_READY") {
		t.Fatalf("not ready while Media scans: %d %s", r.Status, r.Raw)
	}
	mu.Lock()
	status = "READY"
	mu.Unlock()
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE report_documents SET next_attempt_at=now() WHERE report_id=$1`, rid); err != nil {
		t.Fatal(err)
	}
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	d := k.Actor(mgr, "GET", "/reports/"+rid+"/document", "", nil)
	if d.Status != 200 || d.Data()["state"] != "READY" || d.Data()["download"] == nil {
		t.Fatalf("manager download %d %s", d.Status, d.Raw)
	}
	if r := ownerCall(k, ids.New(), "GET", "/manager-reports/"+rid+"/document", "", nil); r.Status != 200 {
		t.Fatalf("owner source download %d %s", r.Status, r.Raw)
	}
	if r := k.Service(platform.BusinessOperationsService, ids.New(), "GET", "/manager-reports/"+rid+"/document", "", nil); r.Status != 404 {
		t.Fatalf("another source: %d", r.Status)
	}
	if n := k.scalar(`SELECT count(*) FROM information_schema.columns WHERE table_name='report_documents' AND data_type='bytea'`).(int64); n != 0 {
		t.Fatal("no document bytes in PM")
	}
	if _, err := k.RT.Pool.Exec(ctx, "UPDATE report_documents SET state='FAILED',media_id=NULL WHERE report_id=$1", rid); err != nil {
		t.Fatal(err)
	}
	if r := k.Actor(mgr, "GET", "/reports/"+rid+"/document", "", nil); r.Status != 409 || !strings.Contains(string(r.Raw), "DOCUMENT_FAILED") || strings.Contains(string(r.Raw), "download") {
		t.Fatal("terminal failure must not return a download or a transient error")
	}

}
