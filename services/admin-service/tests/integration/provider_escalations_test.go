package integration

import (
	"encoding/base32"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

func TestProviderReviewEscalations(t *testing.T) {
	ctx := t.Context()
	clk := &clock{now: time.Now().UTC()}
	sealer, _ := totp.NewSealer("escalation", []byte("0123456789abcdef0123456789abcdef"))
	var calls atomic.Int32
	var sup, rev ids.ID
	var reference atomic.Value
	receipt := ids.New()
	alert := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned deadline alert")
		}
		status := "SENT"
		who := sup
		if r.Method == "POST" {
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			ref, _ := body["caller_reference"].(string)
			data, _ := json.Marshal(body)
			if r.URL.Path != "/internal/v1/notifications" || !strings.HasPrefix(ref, "case-alert:") || r.Header.Get("Idempotency-Key") != ref || body["template_key"] != "admin.provider_escalation" || strings.Contains(string(data), "testimony") || strings.Contains(string(data), rev.String()) || !strings.Contains(string(data), sup.String()) {
				t.Error("unscoped alert", body)
			}
			if n := calls.Add(1); n == 1 {
				reference.Store(ref)
				http.Error(w, "offline", http.StatusServiceUnavailable)
				return
			} else if n == 2 {
				who = rev
			}
			if reference.Load() != ref {
				t.Error("changed retry identity")
			}
			status = "QUEUED"
		} else if r.Method != "GET" || r.URL.Path != "/internal/v1/notifications/"+receipt.String() {
			t.Error(r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{
			"notification_id": receipt, "caller_reference": reference.Load(), "requested_by_service": platform.AdminService, "template_key": "admin.provider_escalation", "category": "TRANSACTIONAL",
			"recipient": map[string]any{"recipient_domain": platform.DomainAdmin, "recipient_id": who}, "deliveries": []any{map[string]any{"channel": "PUSH", "status": status}}}})
	}))
	defer alert.Close()
	k := domaintest.New(t, platform.AdminService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = clk.Now
		client, e := httpx.NewClient(httpx.ClientConfig{BaseURL: alert.URL, Audience: string(platform.NotificationService), Tokens: rt.Cfg.Identity.Signer, MaxAttempts: 1})
		if e != nil {
			t.Fatal(e)
		}
		return usecases.NewWith(rt, usecases.Deps{Notifications: client, Sealer: sealer})
	})
	sup, rev = k.Account("supervisor@admin.test"), k.Account("reviewer@admin.test")
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, received %d %s", want, r.Status, r.Raw)
		}
		if want >= 300 {
			return nil
		}
		return r.Data()
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(expect(k.Actor(sup, "POST", "/mfa/enrol", "", nil), 201)["secret"].(string))
	expect(k.Actor(sup, "POST", "/mfa/confirm", "", map[string]any{"code": clk.code(secret)}), 200)
	step := func(p string, b any) domaintest.Response {
		return k.ActorWithHeaders(sup, "POST", p, ids.New().String(), b, map[string]string{usecases.HeaderMFA: clk.code(secret)})
	}
	expect(step("/accounts/"+rev.String()+"/roles", map[string]any{"roles": []string{"REVIEWER"}, "reason": "Independent maker"}), 200)
	report := func(severity string) string {
		body := map[string]any{"kind": "HIGH_RISK", "source_reference": "feedback:" + ids.New().String(), "title": "Incident testimony", "summary": "Private information", "attributes": map[string]any{"digest": strings.Repeat("a", 64), "facts": map[string]any{"role": "ARTISAN", "signal": "INJURY", "source_kind": "BOOKING", "provenance": map[string]any{"severity": severity}}}}
		return expect(k.Service(platform.ArtisanService, ids.Nil, "POST", "/cases", ids.New().String(), body), 201)["id"].(string)
	}
	// Seed the age of new cases without mutating their immutable creation time.
	exec("ALTER TABLE review_cases ALTER COLUMN created_at SET DEFAULT now()-interval '5 hours'")
	urgent, standard := report("URGENT"), report("STANDARD")
	exec("ALTER TABLE review_cases ALTER COLUMN created_at SET DEFAULT now()-interval '4 days'")
	withdrawn := report("STANDARD")
	exec("UPDATE review_cases SET state='WITHDRAWN',version=version+1 WHERE id=$1", withdrawn)
	exec("ALTER TABLE review_cases ALTER COLUMN created_at SET DEFAULT now()")
	sweep := func() {
		t.Helper()
		exec("UPDATE admin_provider_alerts SET next_attempt=now() WHERE next_attempt IS NOT NULL")
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	base := "/vendor-artisan/escalations"
	expect(k.Actor(rev, "GET", base, "", nil), 403)
	read := func(state, delivery string) {
		t.Helper()
		r := k.Actor(sup, "GET", base, "", nil)
		expect(r, 200)
		if len(r.Items()) != 1 || strings.Contains(string(r.Raw), "Private information") || strings.Contains(string(r.Raw), "testimony") || strings.Contains(string(r.Raw), standard) {
			t.Fatalf("disclosed or mistimed escalation %s", r.Raw)
		}
		item := r.Items()[0].(map[string]any)
		if item["case_id"] != urgent || item["state"] != state || item["delivery"] != delivery {
			t.Fatal(item)
		}
	}
	for _, state := range []string{"PENDING", "PENDING", "ACCEPTED", "SENT", "SENT"} {
		sweep()
		read("OPEN", state)
	}
	if calls.Load() != 3 {
		t.Fatal("duplicate physical dispatch", calls.Load())
	}
	ack := base + "/" + urgent + "/acknowledge"
	expect(k.Actor(rev, "POST", ack, ids.New().String(), map[string]any{"version": 1}), 403)
	expect(k.Actor(sup, "POST", ack, ids.New().String(), map[string]any{"version": 1}), 403)
	expect(k.Actor(rev, "POST", "/cases/"+urgent+"/claim", ids.New().String(), map[string]any{}), 200)
	expect(step(ack, map[string]any{"version": 1}), 409)
	expect(step(ack, map[string]any{"version": 2}), 200)
	expect(step(ack, map[string]any{"version": 2}), 409)
	read("ACKNOWLEDGED", "SENT")
	expect(k.Actor(sup, "GET", "/cases/"+urgent, "", nil), 403)
	var exact bool
	err := k.RT.Pool.QueryRow(ctx, `SELECT count(*)=2 AND bool_and(c.state='IN_REVIEW' AND c.version=2 AND c.outcome IS NULL AND c.assignee_id=$2)
 FROM outbox_events ev JOIN review_cases c ON c.id=ev.aggregate_id WHERE ev.aggregate_id=$1 AND event_type='admin.provider_escalation.changed.v1'`, urgent, rev).Scan(&exact)
	if err != nil || !exact {
		t.Fatal("acknowledgement altered decision", err)
	}
	reportPath := "/vendor-artisan/queue-report"
	expect(k.Actor(sup, "GET", reportPath, "", nil), 400)
	reportPath += "?from=" + time.Now().UTC().Add(-120*time.Hour).Format(time.RFC3339) + "&until=" + time.Now().UTC().Format(time.RFC3339)
	expect(k.Actor(rev, "GET", reportPath, "", nil), 403)
	counts := k.Actor(sup, "GET", reportPath, "", nil)
	expect(counts, 200)
	if len(counts.Items()) != 2 || strings.Contains(string(counts.Raw), urgent) || strings.Contains(string(counts.Raw), "testimony") {
		t.Fatalf("unscoped report %s", counts.Raw)
	}
	hit := counts.Items()[0].(map[string]any)
	for _, key := range []string{"received", "claimed", "overdue", "escalated", "acknowledged", "alerted"} {
		if hit[key] != 1.0 {
			t.Fatal(key, hit)
		}
	}
	// A second overdue case with a dual-role maker cannot alert that maker.
	exec("ALTER TABLE review_cases ALTER COLUMN created_at SET DEFAULT now()-interval '4 days'")
	assigned := report("STANDARD")
	exec("ALTER TABLE review_cases ALTER COLUMN created_at SET DEFAULT now()")
	exec("UPDATE review_cases SET state='IN_REVIEW',version=version+1,assignee_id=$2 WHERE id=$1", assigned, sup)
	sweep()
	read("ACKNOWLEDGED", "SENT")
	if calls.Load() != 3 {
		t.Fatal("maker received independent alert")
	}
}
