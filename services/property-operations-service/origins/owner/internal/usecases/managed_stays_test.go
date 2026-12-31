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

func TestProfessionalAppointmentAccessIsCurrentAndScoped(t *testing.T) {
	ctx := context.Background()
	d := testkit.NewDatabase(t, nil, `
 create table sale_transactions (id int,property_id uuid);
 create table data_rooms(id int,sale_id int,property_id uuid,status text);
 create table data_room_grants(id int,data_room_id int,grantee_domain text,grantee_ref_id int,purpose text,categories text[],revoked_at timestamptz,expires_at timestamptz);
 create table professional_appointments(id uuid,purpose text,scope text,professional_ref int,professional_label text,status text,
 quote_amount_minor bigint,quote_valid_until timestamptz,currency text,due_by date,report_submitted_at timestamptz,version int,
 created_at timestamptz,data_room_grant_id int,sale_id int,property_id uuid,report_media_id int,conflict_note text);
 insert into sale_transactions values(1,'01900000-0000-7000-a001-000000000001');
 insert into data_rooms select 2,id,property_id,'OPEN' from sale_transactions;
 insert into professional_appointments values('01900000-0000-7000-a001-000000000004','SURVEY','Boundary',3,'Surveyor','APPOINTED',1000,now(),'NGN',null,null,1,now(),4,1,null,42,'private');
 insert into data_room_grants select 4,2,'professional-services',3,'professional_appointment:'||id::text,'{SURVEY}',null,now()+interval '1 hour' from professional_appointments;`)
	s := Service{Deps: Deps{Pool: d.Pool}}
	property, err := ids.ParseV7("01900000-0000-7000-a001-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	for i, q := range []string{"", "update data_room_grants set expires_at=now()",
		"update data_room_grants set expires_at=now()+interval '1 hour', revoked_at=now()",
		"update data_room_grants set revoked_at=null,grantee_ref_id=7",
		"update data_room_grants set grantee_ref_id=3;update data_rooms set status='CLOSED'",
		"update data_rooms set status='OPEN';update data_room_grants set purpose='another_appointment'"} {
		if q != "" {
			if _, err := d.Pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		page, err := s.managedRecordPage(ctx, property, "professional-appointments", "", 25)
		if err != nil || len(page.Data) != 1 {
			t.Fatalf("appointment %d: %v", i, err)
		}
		var item map[string]any
		if err := json.Unmarshal(page.Data[0], &item); err != nil {
			t.Fatal(err)
		}
		live := i == 0
		if item["access_granted"] != live || (item["shared_categories"] != nil) != live || (item["grant_expires_at"] != nil) != live ||
			item["quote_valid_until"] == nil || item["conflict_note"] != nil || item["report_media_id"] != nil {
			t.Fatalf("incorrect access projection at step %d", i)
		}
	}
}
