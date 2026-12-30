package usecases

import (
	"context"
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
 id int, listing_id int, property_id int, status text,version int,check_in date,check_out date,guests int,
 customer_ref_id text,payment_intent_ref text,access_grant_ref text);
 insert into shortlet_bookings select n,n,n%2,'CONFIRMED',9,current_date,current_date+1,2,'guest','payment','lock' from generate_series(1,240) n`)
	rows, err := d.Pool.Query(context.Background(), k.sql, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var stay map[string]any
		if err := rows.Scan(&stay); err != nil {
			t.Fatal(err)
		}
		if len(stay) != 7 || stay["id"] != float64(239-2*n) || stay["version"] != float64(9) {
			t.Fatal("wrong projection, order or property")
		}
		for _, key := range []string{"id", "listing_id", "status", "version", "check_in", "check_out", "guests"} {
			if stay[key] == nil {
				t.Fatalf("missing %s", key)
			}
		}
		n++
	}
	if rows.Err() != nil || n != 100 {
		t.Fatalf("read %d bookings, %v", n, rows.Err())
	}
}
