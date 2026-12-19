package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestProviderActivityNotices(t *testing.T) {
	ctx := t.Context()
	var mu sync.Mutex
	attempts := map[string]int{}
	receipts := map[string]map[string]any{}
	roleFails, forged, disabled := true, true, false
	var quiet any
	notify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned command")
		}
		w.Header().Set("Content-Type", "application/json")
		respond := func(d any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": d}) }
		prefix := "/internal/v1/notifications"
		if strings.HasPrefix(r.URL.Path, prefix+"/recipients/artisan/") {
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, prefix+"/recipients/artisan/"), "/preferences")
			if _, e := ids.ParseV7(id); e != nil {
				t.Error(r.URL.Path)
			}
			if r.Method == "PUT" {
				var d map[string]any
				if e := json.NewDecoder(r.Body).Decode(&d); e != nil {
					t.Error(e)
					return
				}
				if prefs, ok := d["preferences"].([]any); ok {
					disabled = !prefs[0].(map[string]any)["enabled"].(bool)
				}
				quiet = d["quiet_hours"]
			}
			var matrix []any
			for _, cat := range []string{"ACCOUNT", "ACTIVITY", "TRANSACTIONAL"} {
				for _, ch := range []string{"EMAIL", "SMS", "PUSH", "WHATSAPP"} {
					matrix = append(matrix, map[string]any{"category": cat, "channel": ch, "enabled": !(cat == "ACTIVITY" && ch == "EMAIL" && disabled)})
				}
			}
			if forged {
				id = ids.New().String()
			}
			respond(map[string]any{"recipient": map[string]any{"recipient_domain": "artisan", "recipient_id": id}, "preferences": matrix, "quiet_hours": quiet, "always_on_categories": []string{"SECURITY"}})
			return
		}
		if r.Method == "GET" {
			receipt := receipts[strings.TrimPrefix(r.URL.Path, prefix+"/")]
			if receipt == nil {
				t.Error(r.URL.Path)
				return
			}
			d := map[string]any{}
			for k, v := range receipt {
				d[k] = v
			}
			if forged {
				d["caller_reference"] = "another-actor"
			}
			state := "SENT"
			if d["template_key"] == "artisan.provider_job" {
				state = "FAILED_FINAL"
			}
			d["deliveries"] = []any{map[string]string{"channel": "EMAIL", "status": state}}
			respond(d)
			return
		}
		var d map[string]any
		if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
			t.Error(err)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		raw, _ := json.Marshal(d)
		if key == "" || key != d["caller_reference"] || len(d["variables"].(map[string]any)) != 0 || strings.Contains(string(raw), "private fault") || len(d) != 6 {
			t.Error("unsafe notice", string(raw))
		}
		attempts[key]++
		template := d["template_key"].(string)
		if template == "artisan.provider_role" && roleFails {
			w.WriteHeader(503)
			return
		}
		category := map[string]string{"artisan.provider_recall": "SECURITY", "artisan.provider_incident": "SECURITY", "artisan.provider_role": "ACCOUNT", "artisan.provider_job": "TRANSACTIONAL"}[template]
		if category == "" {
			t.Error("unexpected dispatch", template)
		}
		id := ids.New().String()
		d["notification_id"], d["category"], d["critical"], d["requested_by_service"] = id, category, category == "SECURITY", "artisan-service"
		d["deliveries"] = []any{map[string]string{"channel": "EMAIL", "status": "QUEUED"}}
		receipts[id] = d
		respond(d)
	}))
	defer notify.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", notify.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { rt.Cfg.Loader = config.New(); return usecases.New(rt) })
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	actor, ws, product, _, _ := seedRentalProduct(t, k, map[string]map[string]any{})
	booking := seedRentalOperator(t, k, ids.New(), time.Now().UTC().Add(time.Hour), map[string]map[string]any{})
	exec := func(q string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, q, args...); e != nil {
			t.Fatal(e)
		}
	}
	issue := func(kind string, agg ids.ID, payload map[string]any) ids.ID {
		id := ids.New()
		var aggregate string
		switch kind {
		case "role.state_changed":
			aggregate = "role_grant"
			payload["role_id"], payload["role"], payload["version"], payload["state"], payload["reason"] = agg, "VENDOR", 1, "ACTIVE", "private fault"
		case "booking.changed":
			aggregate = "service_booking"
			payload["id"], payload["version"], payload["service_id"] = agg, 1, ids.New()
		case "field.changed":
			aggregate = "field_record"
			payload["id"] = agg
		case "warehouse.transfer_changed":
			aggregate = "warehouse_transfer"
			payload["transfer_id"], payload["state"], payload["version"] = agg, "PENDING", 1
		case "product.changed":
			aggregate = "product"
			payload["id"], payload["version"], payload["variant_ids"] = agg, 1, []ids.ID{ids.New()}
		case "product_recall.changed":
			aggregate = "product_recall"
			payload["product_version"], payload["state"] = 1, "RECALLED"
		}
		exec(`INSERT INTO outbox_events(event_id,event_type,producer,aggregate_id,aggregate_type,payload,subject,occurred_at) VALUES($1,$2,'artisan-service',$3,$5,$4,'realestate.'||$2,now()) ON CONFLICT DO NOTHING`, id, "artisan."+kind+".v1", agg, payload, aggregate)
		return id
	}
	sweep := func() {
		t.Helper()
		exec("UPDATE provider_activity_notices SET next_attempt=now() WHERE next_attempt IS NOT NULL")
		if err := k.App.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id ids.ID, want string) {
		t.Helper()
		var state string
		if err := k.RT.Pool.QueryRow(ctx, "SELECT state FROM provider_activity_notices WHERE event_id=$1", id).Scan(&state); err != nil || state != want {
			t.Fatal(id, state, want, err)
		}
	}
	role := issue("role.state_changed", ids.New(), map[string]any{"state": "ACTIVE", "workspace_id": ws, "reason": "private fault"})
	stock := issue("warehouse.transfer_changed", ids.New(), map[string]any{"workspace_id": ws})
	visit := issue("booking.changed", booking, map[string]any{"state": "CONFIRMED"})
	stop := ids.New()
	exec("INSERT INTO artisan_work_stops(id,booking_id,actor_id,reason) VALUES($1,$2,$3,'private fault')", stop, booking, actor)
	safety := issue("field.changed", stop, map[string]any{"action": "STOPPED"})
	sweep()
	check(role, "PENDING")
	check(stock, "SUPPRESSED")
	check(visit, "ACCEPTED")
	check(safety, "ACCEPTED")
	sweep()
	check(safety, "ACCEPTED")
	path := "/notifications/preferences"
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	expect(k.Actor(actor, "GET", path, "", nil), 503)
	mu.Lock()
	forged = false
	mu.Unlock()
	pref := map[string]any{"preferences": []map[string]any{{"category": "ACTIVITY", "channel": "EMAIL", "enabled": false}}, "quiet_hours": map[string]any{"start": "22:00", "end": "06:00", "timezone": "Africa/Lagos"}}
	expect(k.Actor(actor, "PUT", path, ids.New().String(), pref), 200)
	if expect(k.Actor(actor, "GET", path, "", nil), 200)["quiet_hours"] == nil {
		t.Fatal("missing quiet hours")
	}
	pref["preferences"].([]map[string]any)[0]["category"] = "SECURITY"
	expect(k.Actor(actor, "PUT", path, ids.New().String(), pref), 400)
	expect(k.Actor(actor, "PUT", path, ids.New().String(), map[string]any{"clear_quiet_hours": true}), 200)
	for range 4 {
		sweep()
	}
	check(safety, "SENT")
	check(visit, "FAILED_FINAL")
	check(role, "EXHAUSTED")
	outsider := k.Account("foreign@example.test")
	retry := "/notifications/" + role.String() + "/retry"
	expect(k.Actor(outsider, "POST", retry, ids.New().String(), map[string]any{"generation": 1}), 409)
	expect(k.Actor(actor, "POST", retry, ids.New().String(), map[string]any{"generation": 1}), 200)
	mu.Lock()
	roleFails = false
	mu.Unlock()
	sweep()
	sweep()
	check(role, "SENT")
	exec("INSERT INTO provider_privacy_preferences(account_id,restricted) VALUES($1,true) ON CONFLICT(account_id) DO UPDATE SET restricted=true", actor)
	restricted := issue("role.state_changed", ids.New(), map[string]any{"workspace_id": ws})
	recall := issue("product_recall.changed", ids.New(), map[string]any{"product_id": product})
	sweep()
	sweep()
	check(restricted, "SUPPRESSED")
	check(recall, "SENT")
	if list := k.Actor(actor, "GET", "/notification-status", "", nil); list.Status != 200 || len(list.Items()) != 4 || strings.Contains(string(list.Raw), "private fault") || strings.Contains(string(list.Raw), "@") {
		t.Fatal(string(list.Raw))
	}
	if list := k.Actor(outsider, "GET", "/notification-status", "", nil); list.Status != 200 || len(list.Items()) != 0 {
		t.Fatal("foreign notices")
	}
	var ownerCount, otherCount int
	listing := issue("product.changed", product, map[string]any{"state": "PUBLISHED"})
	draft := issue("product.changed", product, map[string]any{"state": "DRAFT"})
	missing := issue("product.changed", ids.New(), map[string]any{"state": "PUBLISHED"})
	if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE event_id=$1 AND recipient_id=$2 AND workspace_id=$3 AND template_key='artisan.provider_publication' AND category='TRANSACTIONAL'),
        count(*) FILTER(WHERE event_id IN ($4,$5) OR (event_id=$1 AND recipient_id<>$2))
        FROM provider_activity_notices`, listing, actor, ws, draft, missing).Scan(&ownerCount, &otherCount); err != nil || ownerCount != 1 || otherCount != 0 {
		t.Fatal("listing notice scope", ownerCount, otherCount, err)
	}
	sweep()
	check(listing, "SUPPRESSED")
	mu.Lock()
	defer mu.Unlock()
	if attempts["activity:"+role.String()+":"+actor.String()] != 6 || len(receipts) != 4 {
		t.Fatal(attempts, len(receipts))
	}
}
