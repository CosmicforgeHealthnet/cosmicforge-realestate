package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestLargeMandatePortfolio(t *testing.T) {
	k, _ := firmKit(t)
	actor := k.Account("portfolio@pm.test")
	stranger := k.Account("other@pm.test")
	for _, size := range []int{100, 1000} {
		start := 1
		if size == 1000 {
			start = 101
		}
		// Two distinct properties per ten are stale or suspended. Use v7 fixture
		// ids so the query works on PostgreSQL versions without uuidv7().
		_, err := k.RT.Pool.Exec(context.Background(), `INSERT INTO owner_mandates(id,owner_assignment_id,property_id,manager_account_id,role_type,owner_status,owner_version,starts_at,ends_at,updated_at)
  SELECT ('01900000-0000-7000-8000-'||lpad(n::text,12,'0'))::uuid,gen_random_uuid(),
   ('01900000-0000-7000-9000-'||lpad(n::text,12,'0'))::uuid,$1,'MANAGER',CASE WHEN n%10=1 THEN 'SUSPENDED' ELSE 'ACTIVE' END,1,
   now()-interval '10 days',now()+interval '10 days',CASE WHEN n%10=0 THEN now()-interval '4 days' ELSE now() END
  FROM generate_series($2::int,$3::int) n`, actor, start, size)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		began := time.Now()
		for offset := 0; offset <= size; offset += 50 {
			r := k.Actor(actor, "GET", fmt.Sprintf("/portfolio?limit=50&source=OWNER&offset=%d", offset), "", nil)
			if r.Status != 200 {
				t.Fatalf("page %d: %s", offset, r.Raw)
			}
			if len(r.Items()) != min(50, size-offset) || r.Data()["total"] != float64(size) || r.Data()["has_more"] != (offset+50 < size) {
				t.Fatalf("bad page %d", offset)
			}
			for _, v := range r.Items() {
				row := v.(map[string]any)
				ref := row["property_id"].(string)
				if _, ok := row["staff"]; ok || seen[ref] {
					t.Fatal("internal fields or repeated property")
				}
				seen[ref] = true
			}
		}
		t.Logf("portfolio size=%d traversal including empty page=%v", size, time.Since(began))
		if len(seen) != size {
			t.Fatal("incomplete traversal")
		}
		for _, c := range []struct {
			q     string
			total int
		}{{"freshness=STALE", size / 10}, {"freshness=NOT_LIVE", size / 10}, {"freshness=FRESH", size * 8 / 10}, {"q=9000-000000000057", 1}, {"firm_id=" + ids.New().String(), 0}} {
			r := k.Actor(actor, "GET", "/portfolio?limit=5&"+c.q, "", nil)
			if r.Status != 200 || r.Data()["total"] != float64(c.total) {
				t.Fatal(c.q, r.Status, r.Data()["total"])
			}
		}
		if r := k.Actor(stranger, "GET", "/portfolio?limit=5", "", nil); r.Status != 200 || r.Data()["total"] != float64(0) {
			t.Fatal("foreign properties visible")
		}
		began = time.Now()
		a := k.Actor(actor, "GET", "/dashboard", "", nil)
		if a.Status != 200 {
			t.Fatalf("dashboard: %s", a.Raw)
		}
		counts := a.Data()["mandates"].(map[string]any)
		if counts["total"] != float64(size) || counts["fresh"] != float64(size*8/10) || counts["stale"] != float64(size/10) || counts["not_live"] != float64(size/10) || len(a.Data()["quick_actions"].([]any)) != 50 {
			t.Fatal(counts)
		}
		t.Logf("portfolio size=%d dashboard=%v", size, time.Since(began))
	}
}
