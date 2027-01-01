package calendar

import (
	"encoding/json"
	"testing"
	"time"
)

func TestBookingWireUTC(t *testing.T) {
	local := time.FixedZone("delivery", 2*60*60)
	start := time.Date(2027, 10, 31, 2, 30, 0, 0, local)
	b := Booking{StartsAt: start, EndsAt: start.Add(30 * time.Minute), Timezone: "Europe/London"}
	for _, v := range []any{b, Detail{Booking: b, Grants: []VisitGrant{}, Records: []VisitRecord{}}} {
		data, err := json.Marshal(v)
		var row map[string]any
		if err != nil || json.Unmarshal(data, &row) != nil || row["starts_at"] != "2027-10-31T00:30:00Z" || row["ends_at"] != "2027-10-31T01:00:00Z" || row["timezone"] != b.Timezone {
			t.Fatal(string(data), err)
		}
		if _, ok := v.(Detail); ok && (row["grants"] == nil || row["records"] == nil) {
			t.Fatal("missing visit details")
		}
	}
}
