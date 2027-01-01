package integration

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

// One hundred customers at once search one hundred thousand live places, open
// one, and read and change their own lists, which are long. One process and one PostgreSQL answer them; the
// figures are measured here and never projected. With CF_LOAD_TARGETS=1, on a
// machine that does nothing else, the targets of the specification must hold;
// elsewhere a shared runner only has to stay far from a standstill.
func TestMarketplaceLoad(t *testing.T) {
	if testing.Short() {
		t.Skip("load test")
	}
	const places, customers, rounds = 100_000, 100, 6
	m := newMarket(t)
	ctx := context.Background()
	m.ownerSays("PUBLISHED", home(ids.New(), 1, 200_000_000))
	var one ids.ID
	if err := m.RT.Pool.QueryRow(ctx, `SELECT id FROM market_properties`).Scan(&one); err != nil {
		t.Fatal(err)
	}
	// In parts, as the connection ends a statement that takes too long.
	for first := 1; first <= places; first += 10_000 {
		if _, err := m.RT.Pool.Exec(ctx, `INSERT INTO market_properties(id,source,listing_id,property_id,version,occurred_at,state,journey,deal,category,property_type,title,description,city,state_region,country_code,area_label,latitude,longitude,
 bedrooms,bathrooms,floor_area_sqm,currency,price_minor,price_period,monthly_minor,upfront_minor,price_sqm_minor,features,furnishing,pets_allowed,parking_spaces,min_term_months,availability,confirmed_at,verified,verified_at,verified_until,verification_level,published_at,detail)
SELECT overlay(gen_random_uuid()::text placing '7' from 15 for 1)::uuid,source,gen_random_uuid(),gen_random_uuid(),1,occurred_at,'LIVE',(ARRAY['RENT','RENT','BUY'])[1+n%3],(ARRAY['RENT','RENT','SALE'])[1+n%3],category,property_type,
 (ARRAY['Bright','Quiet','Large','Small','Modern'])[1+n%5]||' home '||n,description,(ARRAY['Ibadan','Lagos','Abuja','Enugu','Kano','Jos','Benin','Uyo'])[1+n%8],state_region,country_code,(ARRAY['Bodija','Lekki','Wuse','Yaba'])[1+n%4],4+(n%900)/100.0,3+(n%1100)/100.0,
 1+n%5,1+n%4,40+n%200,currency,(500000+n%5000*1000)*100::bigint,price_period,(50000+n%5000*90)*100::bigint,(600000+n%5000*1100)*100::bigint,(10000+n%700)*100::bigint,CASE WHEN n%2=0 THEN features ELSE '{borehole}' END,(ARRAY['FURNISHED','UNFURNISHED'])[1+n%2],n%2=0,n%4,12,availability,
 now()-n%500*interval '1 hour',verified,verified_at,now()+interval '1 year',verification_level,now()-n*interval '1 minute',detail FROM market_properties,generate_series($1::int,$1::int+9999) n WHERE id=$2`, first, one); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := m.RT.Pool.Exec(ctx, `VACUUM ANALYZE market_properties`); err != nil {
		t.Fatal(err)
	}
	accounts := make([]ids.ID, customers)
	for i := range accounts {
		accounts[i] = m.Account(fmt.Sprintf("load%03d@market.test", i))
	}
	queries := []string{
		"journey=RENT&city=Lagos&limit=20", "journey=RENT&bedrooms_min=3&features=borehole&limit=20", "q=quiet%20home%20lekki&limit=20", "journey=BUY&currency=NGN&price_max=300000000&sort=price&limit=20",
		"journey=RENT&currency=NGN&sort=total&total_max=400000000&limit=20", "bounds=3.2,6.2,3.6,6.6&limit=20", "near=6.5,3.4&radius_km=30&sort=distance&limit=20", "journey=RENT&city=Abuja&facets=true&limit=20",
	}
	lives(t, m, accounts)
	opened := make([]string, 0, 1000)
	rows, err := m.RT.Pool.Query(ctx, `SELECT id::text FROM market_properties ORDER BY id LIMIT 1000`)
	if err != nil {
		t.Fatal(err)
	}
	if opened, err = pgx.AppendRows(opened, rows, pgx.RowTo[string]); err != nil {
		t.Fatal(err)
	}
	type ask struct {
		method, path string
		body         any
	}
	each := func(name string, limit time.Duration, next func(int) ask) {
		t.Helper()
		var mu sync.Mutex
		var wg sync.WaitGroup
		took, failed, refused := []time.Duration{}, 0, ""
		before, began := usage(t, m), time.Now()
		for c, account := range accounts {
			wg.Go(func() {
				for n := range rounds {
					x, key := next(c*rounds+n), ""
					if x.method != "GET" {
						key = ids.New().String()
					}
					start := time.Now()
					r := m.Actor(account, x.method, x.path, key, x.body)
					d := time.Since(start)
					mu.Lock()
					took = append(took, d)
					if r.Status/100 != 2 {
						failed++
						refused = fmt.Sprintf("%s %s %d %.200s", x.method, x.path, r.Status, r.Raw)
					}
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		lasted := time.Since(began)
		used := usage(t, m).since(before)
		slices.Sort(took)
		at := func(p int) time.Duration { return took[(len(took)-1)*p/100].Round(time.Millisecond) }
		t.Logf("LOAD %s: %d places, %d customers at once, %d requests in %s, %d errors, %.0f a second, p50 %s, p95 %s, p99 %s; %s", name, places+1, customers, len(took), lasted.Round(time.Millisecond), failed, float64(len(took))/lasted.Seconds(), at(50), at(95), at(99), used)
		if failed > 0 {
			t.Errorf("%s: %d requests failed, such as %s", name, failed, refused)
		}
		if os.Getenv("CF_LOAD_TARGETS") != "1" {
			limit = max(limit, 5*time.Second)
		}
		if at(95) > limit {
			t.Errorf("%s: p95 is %s, the target is %s", name, at(95), limit)
		}
	}
	run := func(name string, limit time.Duration, path func(int) string) {
		t.Helper()
		each(name, limit, func(n int) ask { return ask{"GET", path(n), nil} })
	}
	for _, q := range queries {
		start := time.Now()
		m.get(accounts[0], "/properties/search?"+q, 200)
		t.Logf("one at a time %-90s %s", q, time.Since(start).Round(time.Millisecond))
	}
	run("search", 800*time.Millisecond, func(n int) string { return "/properties/search?" + queries[n%len(queries)] })
	run("dashboard", 1500*time.Millisecond, func(int) string { return "/home" })
	of := func(n int) string { return opened[n%len(opened)] }
	run("places like this one", 800*time.Millisecond, func(n int) string { return "/properties/" + of(n) + "/similar" })
	run("price history", 800*time.Millisecond, func(n int) string { return "/properties/" + of(n) + "/price-history" })
	run("cost of a place", 800*time.Millisecond, func(n int) string { return "/properties/" + of(n) + "/cost" })
	run("alerts", 800*time.Millisecond, func(int) string { return "/alerts?limit=50" })
	run("saved searches", 800*time.Millisecond, func(int) string { return "/saved-searches" })
	run("saved places", 800*time.Millisecond, func(int) string { return "/saved-properties" })
	run("transactions", 800*time.Millisecond, func(int) string { return "/transactions?limit=50" })
	run("activity", 800*time.Millisecond, func(int) string { return "/activity?limit=50" })
	run("account", 800*time.Millisecond, func(int) string { return "/me" })
	// Everybody does something with the same few places at the same time.
	each("saving the same places", 800*time.Millisecond, func(n int) ask {
		return ask{"PUT", "/saved-properties/" + opened[n%5], map[string]any{"note": "Seen"}}
	})
	each("saving searches", 800*time.Millisecond, func(n int) ask {
		return ask{"POST", "/saved-searches", map[string]any{"name": fmt.Sprintf("Search %d", n), "filters": map[string]string{"journey": "RENT", "city": "Lagos"}, "alerts": []string{"NEW"}}}
	})
	var twice int
	if err = m.RT.Pool.QueryRow(ctx, `SELECT count(*) FROM (SELECT 1 FROM market_saved_properties WHERE property_id=ANY($1) GROUP BY account_id,property_id HAVING count(*)>1) x`, opened[:5]).Scan(&twice); err != nil || twice != 0 {
		t.Fatalf("%d places saved twice: %v", twice, err)
	}
}

// lives gives every customer a long past: transactions, alerts, saved places
// and saved searches.
func lives(t *testing.T, m *marketKit, accounts []ids.ID) {
	t.Helper()
	const id = `overlay(gen_random_uuid()::text placing '7' from 15 for 1)::uuid`
	for _, sql := range []string{
		`INSERT INTO market_records(id,account_id,source,kind,source_id,family,state,title,version,created_at,changed_at) SELECT ` + id + `,a,'OWNER','tenancy',` + id + `,'TENANCY','ENDED','Flat '||n,1,now()-n*interval '1 day',now()-n*interval '1 day' FROM unnest($1::uuid[]) a,generate_series(1,300) n`,
		`INSERT INTO market_alerts(id,account_id,kind,dedupe_key,title,push_state,next_attempt,created_at) SELECT ` + id + `,a,'PRICE_DROP','load-'||n,'Price of flat '||n,'SKIPPED',NULL,now()-n*interval '1 hour' FROM unnest($1::uuid[]) a,generate_series(1,500) n`,
		`INSERT INTO market_saved_properties(account_id,property_id) SELECT a,p.id FROM unnest($1::uuid[]) a,(SELECT id FROM market_properties ORDER BY id DESC LIMIT 100) p`,
		`INSERT INTO market_saved_searches(id,account_id,name,filters) SELECT ` + id + `,a,'Search '||n,'{"journey":"RENT"}' FROM unnest($1::uuid[]) a,generate_series(1,10) n`,
		`ANALYZE`,
	} {
		args := []any{accounts}
		if sql == "ANALYZE" {
			args = nil
		}
		if _, err := m.RT.Pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
}

// used is the work of the database and of this process, which is the
// service and its customers together.
type used struct {
	commits, fetched, hit, read int64
	cpu                         time.Duration
	heap                        uint64
}

func usage(t *testing.T, m *marketKit) (u used) {
	t.Helper()
	if err := m.RT.Pool.QueryRow(context.Background(), `SELECT xact_commit,tup_fetched,blks_hit,blks_read FROM pg_stat_database WHERE datname=current_database()`).Scan(&u.commits, &u.fetched, &u.hit, &u.read); err != nil {
		t.Fatal(err)
	}
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	u.cpu = time.Duration(r.Utime.Nano() + r.Stime.Nano())
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	u.heap = mem.HeapAlloc
	return u
}

func (u used) since(b used) string {
	u = used{u.commits - b.commits, u.fetched - b.fetched, u.hit - b.hit, u.read - b.read, u.cpu - b.cpu, u.heap}
	return fmt.Sprintf("database %d transactions, %d rows, %d pages from memory, %d from disk; process %s of CPU, %d MiB of memory", u.commits, u.fetched, u.hit, u.read, u.cpu.Round(time.Millisecond), u.heap>>20)
}
