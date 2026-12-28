package integration

import (
	"fmt"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Every figure of the command centre follows its written definition (Annex H),
// counts only the asked property and period, and is null without a source.
func TestBusinessCommandCenterKPIDefinitions(t *testing.T) {
	c := newCommercialHTTP(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := c.db.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(sql, err)
		}
	}
	// The records come from many workflows with tests of their own. Here only
	// the arithmetic counts, so copies of the tables without guards hold them.
	for _, table := range []string{"inventory_calendar", "reservations", "inbox_threads", "housekeeping_tasks", "work_orders", "service_recovery_cases", "channel_sync_jobs", "channel_financial_inputs", "content_quality_scores"} {
		exec("ALTER TABLE " + table + " RENAME TO " + table + "_guarded")
		exec("CREATE TABLE " + table + " AS SELECT * FROM " + table + "_guarded WITH NO DATA")
	}
	org, property, pool := c.owner.registered.OrganisationID, c.property.ID, c.pool.ID
	path := "/dashboards?date_from=2025-03-01&date_to=2025-03-10&property_id="
	read := func() map[string]any {
		t.Helper()
		return commercialData[map[string]any](t, c.must(c.owner, "GET", path+property.String(), nil, 200))
	}
	names := []string{"occupancy_bps", "adr_minor", "revpar_minor", "net_revpar_minor", "cancellation_rate_bps", "no_show_rate_bps", "booking_lead_time_days", "response_sla_seconds",
		"housekeeping_turnaround_seconds", "maintenance_cycle_seconds", "guest_recovery_rate_bps", "inventory_sync_freshness_seconds", "content_quality_score"}
	empty := read()
	for _, name := range names {
		if v, ok := empty[name]; !ok || v != nil {
			t.Errorf("%s is %v without any record", name, v)
		}
	}

	// Ten days with 10 rooms of which 1 is blocked: 90 nights to sell, 45 sold.
	exec(`INSERT INTO inventory_calendar(organisation_id,pool_id,day,capacity,blocked,committed)
		SELECT $1::uuid,$2::uuid,'2025-03-01'::date+g,10,1,CASE WHEN g<9 THEN 5 ELSE 0 END FROM generate_series(0,9) g`, org, pool)
	exec(`INSERT INTO inventory_calendar(organisation_id,pool_id,day,capacity,blocked,committed) VALUES($1,$2,'2025-03-11',10,0,10)`, org, pool)
	stay := func(o, p ids.ID, state, from, to, created string, amount int) {
		t.Helper()
		exec(`INSERT INTO reservations(organisation_id,property_id,id,state,date_from,date_to,created_at,amount_minor,currency) VALUES($1,$2,$3,$4,$5,$6,$7,$8,'NGN')`, o, p, ids.New(), state, from, to, created, amount)
	}
	stay(org, property, "COMPLETED", "2025-03-03", "2025-03-05", "2025-03-01T10:00:00Z", 600000)   // 2 days ahead
	stay(org, property, "CHECKED_OUT", "2025-03-09", "2025-03-13", "2025-03-03T10:00:00Z", 800000) // 6 days ahead, half inside
	stay(org, property, "NO_SHOW", "2025-03-06", "2025-03-07", "2025-03-02T10:00:00Z", 100000)     // 4 days ahead
	stay(org, property, "CANCELLED", "2025-03-06", "2025-03-07", "2025-03-02T10:00:00Z", 100000)
	stay(org, ids.New(), "CANCELLED", "2025-03-06", "2025-03-07", "2025-03-02T10:00:00Z", 100000)
	stay(ids.New(), property, "COMPLETED", "2025-03-06", "2025-03-07", "2025-03-02T10:00:00Z", 900000)
	for seconds, day := range map[int]string{60: "2025-03-02", 180: "2025-03-03", 9999: "2025-02-01"} {
		exec(`INSERT INTO inbox_threads(organisation_id,property_id,last_inbound_at,first_responded_at) VALUES($1,$2,$3::timestamptz,$3::timestamptz+make_interval(secs=>$4))`, org, property, day, seconds)
	}
	for _, x := range []struct {
		table, state string
		seconds      int
	}{{"housekeeping_tasks", "DONE", 1800}, {"housekeeping_tasks", "OPEN", 5}, {"work_orders", "VERIFIED", 7200}, {"work_orders", "COMPLETED", 5}} {
		exec(fmt.Sprintf(`INSERT INTO %s(organisation_id,property_id,state,created_at,closed_at) VALUES($1,$2,$3,'2025-03-04','2025-03-04'::timestamptz+make_interval(secs=>$4))`, x.table), org, property, x.state, x.seconds)
	}
	// Two of four guests were helped in time.
	for state, resolved := range map[string]string{"RESOLVED": "2025-03-05", "CLOSED": "2025-03-06", "IN_PROGRESS": "2025-03-05"} {
		exec(`INSERT INTO service_recovery_cases(organisation_id,property_id,state,created_at,resolved_at,sla_due_at) VALUES($1,$2,$3,'2025-03-04',$4,'2025-03-07')`, org, property, state, resolved)
	}
	exec(`INSERT INTO service_recovery_cases(organisation_id,property_id,state,created_at,resolved_at,sla_due_at) VALUES($1,$2,'RESOLVED','2025-03-04','2025-03-09','2025-03-07')`, org, property)
	exec(`INSERT INTO channel_sync_jobs(organisation_id,property_id,state,updated_at) VALUES($1,$2,'SUCCEEDED',now()-interval '1 hour'),($1,$2,'FAILED',now())`, org, property)
	for component, amount := range map[string]int{"GROSS_REVENUE": 1000000, "COMMISSION": 150000, "PAYMENT_FEE": 20000, "PROMOTION_COST": 30000, "OPERATIONAL_COST": 80000, "TAX": 500000} {
		exec(`INSERT INTO channel_financial_inputs(organisation_id,property_id,period_from,period_to,component,amount_minor) VALUES($1,$2,'2025-03-01','2025-03-11',$3,$4)`, org, property, component, amount)
	}

	got := read()
	want := map[string]float64{
		"available_room_nights": 90, "sold_room_nights": 45, "occupancy_bps": 5000,
		"contractual_accommodation_revenue_minor": 1000000, // 600,000 and two of the four nights of 800,000
		"adr_minor": 22222, "revpar_minor": 11111, "net_revpar_minor": 8000,
		"cancellation_rate_bps": 2500, "no_show_rate_bps": 3333, "booking_lead_time_days": 4,
		"response_sla_seconds": 120, "housekeeping_turnaround_seconds": 1800, "maintenance_cycle_seconds": 7200, "guest_recovery_rate_bps": 5000,
	}
	for name, value := range want {
		if got[name] != value {
			t.Errorf("%s is %v, want %v", name, got[name], value)
		}
	}
	if age, ok := got["inventory_sync_freshness_seconds"].(float64); !ok || age < 3600 || age > 3700 {
		t.Errorf("sync age %v", got["inventory_sync_freshness_seconds"])
	}
	if got["currency"] != "NGN" || got["definitions_version"] != "annex-h-v1" {
		t.Errorf("%v %v", got["currency"], got["definitions_version"])
	}

	c.must(c.owner, "GET", path+ids.New().String(), nil, 404)
	c.must(c.owner, "GET", "/dashboards?date_from=2025-03-10&date_to=2025-03-01&property_id="+property.String(), nil, 400)
	stranger := c.user()
	if status, _ := c.call(stranger, "GET", path+property.String(), nil, nil); status != 403 && status != 404 {
		t.Fatalf("another company reads the figures: %d", status)
	}
}
