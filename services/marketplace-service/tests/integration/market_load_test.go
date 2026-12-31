package integration

import (
	"context"
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// One hundred customers at once search one hundred thousand live places and
// open their dashboards. One process and one PostgreSQL answer them; the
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
	if _, err := m.RT.Pool.Exec(ctx, `INSERT INTO market_properties(id,source,listing_id,property_id,version,occurred_at,state,journey,deal,category,property_type,title,description,city,state_region,country_code,area_label,latitude,longitude,
 bedrooms,bathrooms,floor_area_sqm,currency,price_minor,price_period,monthly_minor,upfront_minor,price_sqm_minor,features,furnishing,pets_allowed,parking_spaces,min_term_months,availability,confirmed_at,verified,verified_at,verified_until,verification_level,published_at,detail)
SELECT overlay(gen_random_uuid()::text placing '7' from 15 for 1)::uuid,source,gen_random_uuid(),gen_random_uuid(),1,occurred_at,'LIVE',(ARRAY['RENT','RENT','BUY'])[1+n%3],(ARRAY['RENT','RENT','SALE'])[1+n%3],category,property_type,
 (ARRAY['Bright','Quiet','Large','Small','Modern'])[1+n%5]||' home '||n,description,(ARRAY['Ibadan','Lagos','Abuja','Enugu','Kano','Jos','Benin','Uyo'])[1+n%8],state_region,country_code,(ARRAY['Bodija','Lekki','Wuse','Yaba'])[1+n%4],4+(n%900)/100.0,3+(n%1100)/100.0,
 1+n%5,1+n%4,40+n%200,currency,(500000+n%5000*1000)*100::bigint,price_period,(50000+n%5000*90)*100::bigint,(600000+n%5000*1100)*100::bigint,(10000+n%700)*100::bigint,CASE WHEN n%2=0 THEN features ELSE '{borehole}' END,(ARRAY['FURNISHED','UNFURNISHED'])[1+n%2],n%2=0,n%4,12,availability,
 now()-n%500*interval '1 hour',verified,verified_at,now()+interval '1 year',verification_level,now()-n*interval '1 minute',detail FROM market_properties,generate_series(1,$1::int) n`, places); err != nil {
		t.Fatal(err)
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
	run := func(name string, limit time.Duration, path func(int) string) {
		t.Helper()
		var mu sync.Mutex
		var wg sync.WaitGroup
		took, failed := []time.Duration{}, 0
		began := time.Now()
		for c, account := range accounts {
			wg.Go(func() {
				for n := range rounds {
					start := time.Now()
					r := m.Actor(account, "GET", path(c+n), "", nil)
					d := time.Since(start)
					mu.Lock()
					took = append(took, d)
					if r.Status != 200 {
						failed++
					}
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		slices.Sort(took)
		at := func(p int) time.Duration { return took[(len(took)-1)*p/100].Round(time.Millisecond) }
		t.Logf("LOAD %s: %d places, %d customers at once, %d requests, %d errors, %.0f a second, p50 %s, p95 %s, p99 %s", name, places+1, customers, len(took), failed, float64(len(took))/time.Since(began).Seconds(), at(50), at(95), at(99))
		if failed > 0 {
			t.Errorf("%s: %d requests failed", name, failed)
		}
		if os.Getenv("CF_LOAD_TARGETS") != "1" {
			limit = max(limit, 5*time.Second)
		}
		if at(95) > limit {
			t.Errorf("%s: p95 is %s, the target is %s", name, at(95), limit)
		}
	}
	for _, q := range queries {
		start := time.Now()
		m.get(accounts[0], "/properties/search?"+q, 200)
		t.Log(fmt.Sprintf("one at a time %-90s %s", q, time.Since(start).Round(time.Millisecond)))
	}
	run("search", 800*time.Millisecond, func(n int) string { return "/properties/search?" + queries[n%len(queries)] })
	run("dashboard", 1500*time.Millisecond, func(int) string { return "/home" })
}
