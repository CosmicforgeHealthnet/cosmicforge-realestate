package service

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// timing holds the durations of one kind of request.
type timing struct {
	mu   sync.Mutex
	name string
	all  []time.Duration
}

func (m *timing) of(fn func() domaintest.Response) domaintest.Response {
	start := time.Now()
	r := fn()
	d := time.Since(start)
	m.mu.Lock()
	m.all = append(m.all, d)
	m.mu.Unlock()
	return r
}

func (m *timing) at(share float64) time.Duration {
	slices.Sort(m.all)
	return m.all[min(int(share*float64(len(m.all))), len(m.all)-1)]
}

func (m *timing) under(t *testing.T, target, wall time.Duration) {
	t.Helper()
	t.Logf("%s: %d requests, p50 %v, p95 %v, p99 %v, %.0f/s", m.name, len(m.all), m.at(.5).Round(time.Millisecond), m.at(.95).Round(time.Millisecond), m.at(.99).Round(time.Millisecond), float64(len(m.all))/wall.Seconds())
	// The race detector slows the service many times over, so the limit
	// holds for the program as it is built; the workflow runs it that way too.
	if p := m.at(.95); p > target && !instrumented {
		t.Errorf("%s: p95 %v is over %v", m.name, p, target)
	}
}

// clone copies one row that the API made n times, for volume only. Nothing
// that this test decides rests on a copied row.
func (w *world) clone(table, id string, n int, change string) {
	w.T.Helper()
	// In parts, because the service's limit on one statement holds here too.
	for ; n > 0; n -= 5000 {
		w.exec(fmt.Sprintf(`INSERT INTO %[1]s SELECT (jsonb_populate_record(t,jsonb_build_object('id',gen_random_uuid())||%[2]s)).* FROM %[1]s t CROSS JOIN generate_series(1,$2) i WHERE t.id=$1`, table, change), id, min(n, 5000))
	}
}

func together(n int, fn func(i int)) time.Duration {
	start := time.Now()
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { fn(i) })
	}
	wg.Wait()
	return time.Since(start)
}

// PS-J58, and the worker half of PS-J56.
func TestPS32ScaleRecoveryAndConsistency(t *testing.T) {
	var pay payments
	w := aloneWorld(t, withPayment(&pay))
	const readers, writers = 100, 25
	p, _, m := w.solo("ins", "INSPECTOR", "BUILDING_INSPECTION")
	item := p.file(m, "BUILDING", nil)
	report := p.issue(m, "GENERAL_REPORT", "BUILDING_INSPECTION", nil)["id"].(string)

	// Volume: 10,000 assignments, 50,000 files and 50,000 report revisions
	// of one practice, beside the practices of 24 other people.
	w.clone("mandates", m, 9999, `jsonb_build_object('quote_id',NULL,'request_id',NULL,'origin_id',gen_random_uuid(),'source_fee',false)`)
	w.clone("evidence_items", item, 49999, `jsonb_build_object('media_id',gen_random_uuid())`)
	w.clone("reports", report, 49999, `jsonb_build_object('series_id',gen_random_uuid(),'state','SUPERSEDED')`)
	w.exec(`ANALYZE`)
	people := []*person{p}
	for i := range 24 {
		x, _, own := w.solo(fmt.Sprintf("p%02d", i), "INSPECTOR", "BUILDING_INSPECTION")
		x.file(own, "BUILDING", nil)
		people = append(people, x)
	}

	reads, big := &timing{name: "reads"}, &timing{name: "reads of the large practice"}
	paths := []string{"/mandates?limit=50", "/mandates/" + m, "/mandates/" + m + "/evidence?limit=50", "/reports?limit=50", "/session"}
	paths = slices.DeleteFunc(paths, func(s string) bool { return p.do("GET", s, nil).Status == 404 })
	if len(paths) < 3 {
		t.Fatalf("read paths %v", paths)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	wall := together(readers, func(i int) {
		x := people[i%len(people)]
		for k := range 10 {
			if x == p {
				if r := big.of(func() domaintest.Response { return x.do("GET", paths[k%len(paths)], nil) }); r.Status != 200 {
					t.Errorf("%s: %d", paths[k%len(paths)], r.Status)
				}
				continue
			}
			r := reads.of(func() domaintest.Response { return x.do("GET", "/mandates?limit=50", nil) })
			list, _ := r.Data()["items"].([]any)
			if r.Status != 200 || len(list) != 1 || list[0].(map[string]any)["lead_id"] != x.id.String() {
				t.Errorf("another practice is visible: %d %d", r.Status, len(list))
			}
			if r = reads.of(func() domaintest.Response { return x.do("GET", "/mandates/"+m, nil) }); r.Status != 404 {
				t.Errorf("a stranger read a mandate: %d", r.Status)
			}
		}
	})
	runtime.ReadMemStats(&after)
	reads.under(t, 500*time.Millisecond, wall)
	big.under(t, 500*time.Millisecond, wall)
	t.Logf("heap %d MiB before, %d MiB after; database pool of %d", before.HeapAlloc>>20, after.HeapAlloc>>20, w.RT.Pool.Config().MaxConns)

	// 25 people write at the same time.
	writes := &timing{name: "writes"}
	start := time.Now()
	for range 4 {
		together(writers, func(i int) {
			x := people[i%len(people)]
			own := x.do("GET", "/mandates?limit=1", nil).Data()["items"].([]any)[0].(map[string]any)["id"].(string)
			if x == p {
				own = m
			}
			if r := writes.of(func() domaintest.Response {
				return x.do("POST", "/mandates/"+own+"/evidence", obj{"category": "PHOTO", "label": "Photo", "confidentiality": "STANDARD", "media_id": ids.New(), "provenance": "Taken on site"})
			}); r.Status != 200 && r.Status != 201 {
				t.Errorf("write %d %s", r.Status, r.Raw)
			}
		})
	}
	writes.under(t, 1500*time.Millisecond, time.Since(start))

	// One hour, 25 requests for it: one is given.
	day := w.RT.Now().AddDate(0, 0, 7)
	won := counts{}
	together(writers, func(int) {
		won.add(p.do("POST", "/bookings", obj{"kind": "INTERNAL", "mode": "REMOTE", "title": "Team call", "local_start": day.Format(time.DateOnly) + "T10:00", "timezone": "Africa/Lagos", "minutes": 60}).Status)
	})
	if won.of(201) != 1 || won.of(409) != writers-1 {
		t.Errorf("one slot: %v", won.m)
	}

	// The same command 25 times has one effect.
	key, body := "burst-000001", obj{"category": "PHOTO", "label": "Burst", "confidentiality": "STANDARD", "media_id": ids.New(), "provenance": "Taken on site"}
	burst := counts{}
	together(writers, func(int) {
		burst.add(w.ActorSession(p.id, p.session, "POST", "/mandates/"+m+"/evidence", key, body).Status)
	})
	if n := w.scan(`SELECT count(*)::text FROM evidence_items WHERE label='Burst'`); n != "1" || burst.of(500) != 0 {
		t.Errorf("a repeated command: %s files, %v", n, burst.m)
	}

	// Ten simultaneous signatures give one signed report.
	p.stepUp()
	d := p.final(m, "GENERAL_REPORT", nil)
	signed := counts{}
	together(10, func(int) {
		signed.add(p.do("POST", "/reports/"+d["id"].(string)+"/sign", obj{"manifest_digest": d["manifest_digest"], "discipline": "BUILDING_INSPECTION"}).Status)
	})
	if n := w.scan(`SELECT count(*)::text FROM report_signatures WHERE report_id=$1`, d["id"]); n != "1" || signed.of(500) != 0 {
		t.Errorf("signatures: %s, %v", n, signed.m)
	}

	t.Run("batch", func(t *testing.T) { w.thousandRows(t, &pay) })
}

type counts struct {
	mu sync.Mutex
	m  map[int]int
}

func (c *counts) add(k int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[int]int{}
	}
	c.m[k]++
}

func (c *counts) of(k int) int { return c.m[k] }

// thousandRows imports 1,000 rows, lets two workers assign them at the same
// time without the lease that normally separates them, and breaks one off.
func (w *world) thousandRows(t *testing.T, _ *payments) {
	bank := w.institution("Large", 9000000000)
	for i := range 4 {
		x := w.signUp(fmt.Sprintf("panel%d", i))
		x.qualify("INSPECTOR", "NG")
		bank.agree(x, x.offer("BUILDING_INSPECTION", "NG"), 4000000, 1000)
	}
	rows := make([]any, 1000)
	for i := range rows {
		rows[i] = line(fmt.Sprintf("R%04d", i), nil)
	}
	start := time.Now()
	b := bank.ana.ok("POST", "/portfolios/"+bank.folder+"/batches", batch("BIG-1", rows...))["batch"].(map[string]any)
	accepted := time.Since(start)
	if accepted > 5*time.Second {
		t.Errorf("the import took %v", accepted)
	}
	bank.ben.stepUp()
	bank.ben.ok("POST", "/batches/"+b["id"].(string)+"/approve", obj{"digest": b["digest"], "accept_partial": false})
	start = time.Now()
	cut, stop := context.WithTimeout(t.Context(), 300*time.Millisecond)
	_ = w.App.Sweep(cut) // a worker that is stopped in the middle
	stop()
	for range 12 {
		together(2, func(int) {
			if err := w.App.Sweep(context.Background()); err != nil {
				t.Error(err)
			}
		})
		if w.scan(`SELECT count(*)::text FROM batch_rows WHERE state='QUEUED'`) == "0" {
			break
		}
	}
	took := time.Since(start)
	if s := w.scan(`SELECT count(*)||' '||count(DISTINCT mandate_id)||' '||(SELECT count(*) FROM mandates WHERE party_id='` + bank.space + `' OR party_org='` + bank.space + `') FROM batch_rows WHERE state='ASSIGNED'`); s != "1000 1000 1000" {
		t.Errorf("rows, their mandates, all mandates of the batch: %s", s)
	}
	t.Logf("1,000 rows: accepted in %v, assigned by two workers in %v", accepted.Round(time.Millisecond), took.Round(time.Millisecond))
	want(t, w.admin(ids.New(), "GET", "/professionals/operations", nil), 200, "")
}
