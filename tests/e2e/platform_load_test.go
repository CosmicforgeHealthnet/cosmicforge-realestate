package e2e

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// loadStep is one request of the mixed load. A write is sent twice with the
// same key: the second answer must be the first record again.
type loadStep struct {
	name, method, path string
	body               func() any
}

type loadUser struct {
	token string
	steps []loadStep
	made  map[string]bool
}

// undelivered counts the events that wait in, or were given up by, every
// outbox of the platform.
func (p *crossEnv) undelivered(t *testing.T) (waiting, dead int) {
	t.Helper()
	for _, dsn := range p.dbs {
		db, err := sql.Open("pgx", dsn)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := db.QueryContext(t.Context(), `SELECT format('%I.%I',schemaname,tablename) FROM pg_tables WHERE tablename='outbox_events'`)
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		for rows.Next() {
			var name string
			if err = rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, name)
		}
		if err = rows.Err(); err != nil || len(tables) == 0 {
			t.Fatalf("outboxes %v: %v", tables, err)
		}
		for _, name := range tables {
			var w, d int
			if err = db.QueryRowContext(t.Context(), `SELECT count(*) FILTER (WHERE published_at IS NULL AND dead_at IS NULL),count(*) FILTER (WHERE dead_at IS NOT NULL) FROM `+name).Scan(&w, &d); err != nil {
				t.Fatal(err)
			}
			waiting, dead = waiting+w, dead+d
		}
		_ = db.Close()
	}
	return waiting, dead
}

// TestPlatformMixedLoadRealProcess has people of five kinds work through the
// gateway at the same time, while the worker that publishes the owners' events
// is killed and comes back. No request may fail, no repeated write may make a
// second record, and every event must arrive. The times are a measurement of
// the machine that ran the test, not a statement about production.
func TestPlatformMixedLoadRealProcess(t *testing.T) {
	if !consolidatePropertyOperations() {
		t.Skip("requires the consolidated owner and company sources")
	}
	// Every database is on one server here. Three connections a pool keep all
	// processes together below the 100 that PostgreSQL allows by default.
	t.Setenv("CF_E2E_DB_MAX_CONNS", "3")
	p := startCrossPlatform(t)
	const owner, manager, artisan, professional, market = "/api/v1/owner", "/api/v1/property-manager", "/api/v1/artisan", "/api/v1/professional-services", "/api/v1/marketplace"
	home := func() any {
		return fields{"category": "RESIDENTIAL", "property_type": "APARTMENT", "title": "Load home", "address": fields{"line1": ids.New().String() + " Load Road", "city": "Lagos", "state_region": "Lagos", "country_code": "NG"}}
	}
	search := loadStep{"marketplace search", "GET", market + "/listings?q=load", nil}
	var users []*loadUser
	add := func(token string, steps ...loadStep) {
		users = append(users, &loadUser{token: token, steps: append(steps, search), made: map[string]bool{}})
	}
	for i := range 4 {
		tok, _ := p.activeOwner(t)
		add(tok, loadStep{"owner registers a property", "POST", owner + "/properties", home}, loadStep{"owner properties", "GET", owner + "/properties?limit=20", nil},
			loadStep{"owner dashboard", "GET", owner + "/dashboard", nil}, loadStep{"message preferences", "GET", "/api/v1/notifications/preferences", nil})
		tok, _ = p.domainAccount(platform.DomainPropertyManager, fmt.Sprintf("load%d@pm.cross", i))
		add(tok, loadStep{"manager cases", "GET", manager + "/verification-cases", nil}, loadStep{"manager account", "GET", manager + "/me", nil})
		tok, _ = p.domainAccount(platform.DomainArtisan, fmt.Sprintf("load%d@artisan.cross", i))
		add(tok, loadStep{"artisan open repairs", "GET", artisan + "/owner-work-requests", nil}, loadStep{"artisan account", "GET", artisan + "/me", nil})
		tok, _ = p.domainAccount(platform.DomainProfessionalServices, fmt.Sprintf("load%d@pro.cross", i))
		add(tok, loadStep{"professional workspaces", "GET", professional + "/workspaces", nil}, loadStep{"professional account", "GET", professional + "/me", nil})
	}
	b, _ := prepareBusinessWithApprover(t, p, "Load Homes")

	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 64}}
	ask := func(token string, s loadStep, body []byte, key string) (int, []byte, error) {
		req, err := http.NewRequest(s.method, p.gateway+s.path, bytes.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		if s.name != search.name { // anybody may search; no sign-in is sent
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		res, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		return res.StatusCode, raw, err
	}
	record := func(raw []byte) string {
		var v struct {
			Data struct {
				ID       string `json:"id"`
				Property struct {
					ID string `json:"id"`
				} `json:"property"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &v)
		return v.Data.ID + v.Data.Property.ID
	}

	const each, running = 2, 15 * time.Second
	var mu sync.Mutex
	times := map[string][]time.Duration{}
	var failed []string
	stop := time.Now().Add(running)
	began := time.Now()
	var wg sync.WaitGroup
	for _, u := range users {
		for range each {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; time.Now().Before(stop); i++ {
					s := u.steps[i%len(u.steps)]
					var body []byte
					key, attempts := "", 1
					if s.body != nil {
						body, _ = json.Marshal(s.body())
						key, attempts = ids.New().String(), 2
					}
					var first string
					for n := range attempts {
						at := time.Now()
						status, raw, err := ask(u.token, s, body, key)
						took := time.Since(at)
						mu.Lock()
						times[s.name] = append(times[s.name], took)
						if err != nil || status >= 300 {
							failed = append(failed, fmt.Sprintf("%s: %d %.300s %v", s.name, status, raw, err))
						} else if attempts == 2 {
							id := record(raw)
							if n == 0 {
								first = id
								u.made[id] = true
							}
							if id == "" || id != first {
								failed = append(failed, fmt.Sprintf("%s: repeated as %q, first %q", s.name, id, first))
							}
						}
						mu.Unlock()
					}
				}
			}()
		}
	}
	time.Sleep(running / 3)
	p.killWorker(platform.PropertyOperationsService)
	time.Sleep(running / 3)
	p.restartWorker(platform.PropertyOperationsService)
	wg.Wait()
	elapsed, total := time.Since(began), 0
	if len(failed) > 0 {
		t.Fatalf("%d failed requests, first: %s", len(failed), failed[0])
	}
	for _, name := range slices.Sorted(maps.Keys(times)) {
		d := times[name]
		total += len(d)
		slices.Sort(d)
		at := func(q int) time.Duration { return d[(len(d)-1)*q/100].Round(time.Millisecond) }
		t.Logf("load %-28s requests=%d p50=%s p95=%s p99=%s max=%s", name, len(d), at(50), at(95), at(99), at(100))
		if at(95) > 10*time.Second {
			t.Errorf("%s: p95 %s", name, at(95))
		}
	}
	made := 0
	for _, u := range users {
		if len(u.made) == 0 {
			continue
		}
		made += len(u.made)
		// Every record is there once, across all pages.
		seen, cursor := map[string]bool{}, ""
		for {
			status, raw, err := ask(u.token, loadStep{method: "GET", path: owner + "/properties?limit=50&cursor=" + cursor}, nil, "")
			var page struct {
				Data []struct {
					ID string `json:"id"`
				} `json:"data"`
				Page struct {
					Next string `json:"next_cursor"`
				} `json:"page"`
			}
			if err != nil || status != 200 || json.Unmarshal(raw, &page) != nil {
				t.Fatalf("properties: %d %s %v", status, raw, err)
			}
			for _, x := range page.Data {
				if seen[x.ID] {
					t.Fatalf("property %s is on two pages", x.ID)
				}
				seen[x.ID] = true
			}
			if cursor = page.Page.Next; cursor == "" {
				break
			}
		}
		if !maps.Equal(seen, u.made) {
			t.Fatalf("%d properties made, %d found", len(u.made), len(seen))
		}
	}
	if r := b.call(b.owner, "GET", "/properties", nil); bytes.Contains(r.body, []byte("Load Road")) {
		t.Fatal("a company sees the homes of others")
	}
	eventually(t, 120*time.Second, "every event is published", func() bool {
		waiting, dead := p.undelivered(t)
		if dead > 0 {
			t.Fatalf("%d events were given up", dead)
		}
		return waiting == 0
	})
	t.Logf("load total: %d requests, %d writes made %d properties, %d people, %d at once, %.1f requests/s in %s, all events delivered; %s/%s, %d CPUs shared with every service and database",
		total, len(times["owner registers a property"]), made, len(users), len(users)*each, float64(total)/elapsed.Seconds(), elapsed.Round(time.Millisecond), runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
}
