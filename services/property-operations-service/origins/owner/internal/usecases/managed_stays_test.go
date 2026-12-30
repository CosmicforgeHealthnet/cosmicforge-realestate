package usecases

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/authz"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestManagedReservationsLimitDisclosure(t *testing.T) {
	k := managedRecordKinds["reservations"]
	if k.cap != authz.CapShortletBookings {
		t.Fatal("requires authority to read bookings")
	}
	d := testkit.NewDatabase(t, nil, `create table shortlet_bookings(
 id uuid, listing_id int, property_id uuid, status text,version int,check_in date,check_out date,guests int,
 customer_ref_id text,payment_intent_ref text,access_grant_ref text);
 insert into shortlet_bookings select ('01900000-0000-7000-a000-'||lpad(n::text,12,'0'))::uuid,n,
 ('01900000-0000-7000-a001-'||lpad((n%2)::text,12,'0'))::uuid,'CONFIRMED',9,current_date,current_date+1,2,'guest','payment','lock' from generate_series(1,240) n`)
	s := Service{Deps: Deps{Pool: d.Pool}}
	property, err := ids.ParseV7("01900000-0000-7000-a001-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	cursor := ""
	n := 0
	for i, want := range []int{100, 20} {
		page, err := s.managedRecordPage(context.Background(), property, "reservations", cursor, 100)
		if err != nil || len(page.Data) != want || page.Page.HasMore != (i == 0) {
			t.Fatalf("page %d: read %d bookings, %v", i, len(page.Data), err)
		}
		for _, raw := range page.Data {
			var stay map[string]any
			if err := json.Unmarshal(raw, &stay); err != nil {
				t.Fatal(err)
			}
			if len(stay) != 7 || stay["id"] != fmt.Sprintf("01900000-0000-7000-a000-%012d", 239-2*n) || stay["version"] != float64(9) {
				t.Fatal("wrong projection, order or property")
			}
			for _, key := range []string{"id", "listing_id", "status", "version", "check_in", "check_out", "guests"} {
				if stay[key] == nil {
					t.Fatalf("missing %s", key)
				}
			}
			n++
		}
		if i == 0 {
			if page.Page.NextCursor == nil || *page.Page.NextCursor == "" {
				t.Fatal("next cursor required")
			}
			cursor = *page.Page.NextCursor
		} else if page.Page.NextCursor != nil {
			t.Fatal("unexpected continuation")
		}
	}
}
