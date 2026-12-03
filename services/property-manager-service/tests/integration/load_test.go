package integration

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// measure runs fn n times with the given concurrency and returns the
// latencies, sorted.
func measure(n, concurrency int, fn func(i int) int, want int, t *testing.T) []time.Duration {
	t.Helper()
	out := make([]time.Duration, n)
	var mu sync.Mutex
	var bad []int
	jobs := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				start := time.Now()
				status := fn(i)
				d := time.Since(start)
				mu.Lock()
				out[i] = d
				if status != want {
					bad = append(bad, status)
				}
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < n; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if len(bad) > 0 {
		t.Fatalf("%d of %d calls returned %v instead of %d", len(bad), n, bad[:min(5, len(bad))], want)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func pct(d []time.Duration, p float64) time.Duration { return d[int(float64(len(d)-1)*p)] }

func report(t *testing.T, name string, d []time.Duration, concurrency int) {
	t.Helper()
	t.Logf("LOAD %-34s n=%-4d c=%-3d p50=%-10s p95=%-10s max=%s", name, len(d), concurrency, pct(d, 0.5).Round(100*time.Microsecond), pct(d, 0.95).Round(100*time.Microsecond), d[len(d)-1].Round(100*time.Microsecond))
	if p95 := pct(d, 0.95); p95 > 3*time.Second {
		t.Fatalf("%s p95 %s exceeds the 3s bound", name, p95)
	}
}

// TestLoadDirectoryQuoteDashboardAndLastCapacity is the S26-03 load test
// (one service process against real PostgreSQL; measured, not projected):
// directory search over 25 published managers, 120-unit locked quotes, the
// dashboard of a manager with 60 live mandates, and 20 owners racing for
// the last unit of capacity (exactly one wins). Results are logged as LOAD
// lines and recorded in docs/implementation/property-manager-load-results.md.
func TestLoadDirectoryQuoteDashboardAndLastCapacity(t *testing.T) {
	if testing.Short() {
		t.Skip("load test")
	}
	k, fake := firmKit(t)
	var profile, book string
	for i := 0; i < 25; i++ {
		_, p, b, _ := publishedManager(t, k, fake, fmt.Sprintf("load%02d@pm.test", i))
		if i == 0 {
			profile, book = p, b
		}
	}

	// Directory search.
	report(t, "directory search (sequential)", measure(200, 1, func(int) int {
		return k.Public("GET", "/directory?region_code=NG-LA&service_code=LONG_LET_MANAGEMENT&limit=20", nil, nil).Status
	}, 200, t), 1)
	report(t, "directory search (concurrent)", measure(200, 20, func(int) int {
		return k.Public("GET", "/directory?region_code=NG-LA&capacity_available=true", nil, nil).Status
	}, 200, t), 20)

	// 120-unit quotes (capacity raised for the scenario).
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE capacity_rules SET max_units=1000,version=version+1 WHERE owner_id=(SELECT owner_id FROM manager_profiles WHERE id=$1)`, profile); err != nil {
		t.Fatal(err)
	}
	owner := ids.New()
	quote := func(i, n int) domaintest.Response {
		return ownerCall(k, owner, "POST", "/manager-quotes", fmt.Sprintf("load-q-%d-%d", n, i), map[string]any{"profile_id": profile, "price_book_id": book,
			"billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12,
			"scope": []map[string]any{{"property_id": ids.New(), "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": units(n)}}})
	}
	report(t, "120-unit locked quote", measure(40, 4, func(i int) int { return quote(i, 120).Status }, 201, t), 4)

	// Dashboard with 60 live owner mandates.
	mgr := k.Account("busy@pm.test")
	for i := 0; i < 60; i++ {
		a := ids.New()
		if err := k.Deliver(delegationConsumer(), delegationHandler(k.Kit), ownerEvent(t, "manager.assignment.created.v1", a, assignmentPayload(a, ids.New(), mgr, "ACTIVE", 1, time.Now().UTC().Add(90*24*time.Hour)))); err != nil {
			t.Fatal(err)
		}
	}
	report(t, "dashboard (60 mandates)", measure(100, 10, func(int) int { return k.Actor(mgr, "GET", "/dashboard", "", nil).Status }, 200, t), 10)

	// The last unit of capacity: 39 of 40 held, 20 owners race for 1.
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE capacity_rules SET max_units=40,version=version+1 WHERE owner_id=(SELECT owner_id FROM manager_profiles WHERE id=$1)`, profile); err != nil {
		t.Fatal(err)
	}
	if _, err := k.RT.Pool.Exec(context.Background(), `UPDATE capacity_reservations SET state='RELEASED',updated_at=now() WHERE state IN ('HELD','CONFIRMED')`); err != nil {
		t.Fatal(err)
	}
	big := quote(0, 39)
	if big.Status != 201 {
		t.Fatalf("39-unit quote %d %s", big.Status, big.Raw)
	}
	if r := ownerCall(k, owner, "POST", "/manager-appointments", "load-ap-big", map[string]any{"quote_id": big.Data()["id"]}); r.Status != 201 {
		t.Fatalf("39-unit appointment %d %s", r.Status, r.Raw)
	}
	quotes := make([]string, 20)
	owners := make([]ids.ID, 20)
	for i := range quotes {
		owners[i] = ids.New()
		q := ownerCall(k, owners[i], "POST", "/manager-quotes", fmt.Sprintf("load-last-%d", i), map[string]any{"profile_id": profile, "price_book_id": book,
			"billing_start": time.Now().UTC().Format("2006-01-02"), "term_months": 12,
			"scope": []map[string]any{{"property_id": ids.New(), "property_category": "RESIDENTIAL", "region_code": "NG-LA", "unit_ids": units(1)}}})
		if q.Status != 201 {
			t.Fatalf("1-unit quote %d %s", q.Status, q.Raw)
		}
		quotes[i] = q.Data()["id"].(string)
	}
	statuses := make([]int, 20)
	start := make(chan struct{})
	var wg sync.WaitGroup
	began := time.Now()
	for i := range quotes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			statuses[i] = ownerCall(k, owners[i], "POST", "/manager-appointments", fmt.Sprintf("load-last-ap-%d", i), map[string]any{"quote_id": quotes[i]}).Status
		}(i)
	}
	close(start)
	wg.Wait()
	won, lost := 0, 0
	for _, s := range statuses {
		switch s {
		case 201:
			won++
		case 409:
			lost++
		}
	}
	t.Logf("LOAD %-34s n=20   c=20  winners=%d refused=%d elapsed=%s", "last-capacity race", won, lost, time.Since(began).Round(100*time.Microsecond))
	if won != 1 || lost != 19 {
		t.Fatalf("exactly one owner wins the last unit: %v", statuses)
	}
	var held int
	if err := k.RT.Pool.QueryRow(context.Background(), `SELECT coalesce(sum(units),0) FROM capacity_reservations WHERE state IN ('HELD','CONFIRMED')`).Scan(&held); err != nil || held != 40 {
		t.Fatalf("capacity never oversold: held %d %v", held, err)
	}
}
