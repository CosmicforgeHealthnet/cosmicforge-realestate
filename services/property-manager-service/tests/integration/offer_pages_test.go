package integration

import (
	"fmt"
	"net/url"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestMandateOfferPages(t *testing.T) {
	k := newKit(t)
	manager := k.Account("offers@pm.test")
	outsider := k.Account("second@pm.test")
	for _, path := range []string{"/mandates", "/owner-mandates"} {
		// All offers on a page boundary have exactly the same timestamp.
		batch := k.RT.Pool
		tx, err := batch.Begin(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		expected := map[string]bool{}
		for i := 0; i < 203; i++ {
			actor := manager
			if i == 101 {
				actor = outsider
			}
			id := ids.New()
			if actor == manager {
				expected[id.String()] = true
			}
			if path == "/mandates" {
				_, err = tx.Exec(t.Context(), `INSERT INTO mandates (id,business_assignment_id,organisation_id,property_id,manager_account_id,kind,title,state,business_state,business_version) VALUES ($1,$2,$3,$4,$5,'PROPERTY_MANAGER','Delegated management','OFFERED','PROPOSED',1)`, id, ids.New(), ids.New(), ids.New(), actor)
			} else {
				_, err = tx.Exec(t.Context(), `INSERT INTO owner_mandates(id,owner_assignment_id,property_id,manager_account_id,role_type,owner_status,owner_version,starts_at,ends_at) VALUES ($1,$2,$3,$4,'FULL_MANAGEMENT','PROPOSED',1,now(),now()+interval '30 days')`, id, ids.New(), ids.New(), actor)
			}
			if err != nil {
				_ = tx.Rollback(t.Context())
				t.Fatal(err)
			}
		}
		if err = tx.Commit(t.Context()); err != nil {
			t.Fatal(err)
		}
		endpoint := path
		for i, want := range []int{200, 1, 1} {
			res := k.Actor(manager, "GET", endpoint, "", nil)
			if res.Status != 200 {
				t.Fatalf("%s page %d: %d", path, i, res.Status)
			}
			data := res.Data()
			rows := data["items"].([]any)
			if len(rows) != want {
				t.Fatalf("page %d: %d rows", i, len(rows))
			}
			for _, r := range rows {
				id := r.(map[string]any)["id"].(string)
				if !expected[id] {
					t.Fatalf("duplicate or unrelated offer: %s", id)
				}
				delete(expected, id)
			}
			cursor := data["next_cursor"]
			if i == 2 {
				if cursor != nil || len(expected) != 0 {
					t.Fatal("incorrect last page")
				}
				break
			}
			endpoint = fmt.Sprintf("%s?limit=1&cursor=%s", path, url.QueryEscape(cursor.(string)))
			other := k.Actor(outsider, "GET", endpoint, "", nil).Data()
			for _, r := range other["items"].([]any) {
				id := r.(map[string]any)["id"].(string)
				if expected[id] {
					t.Fatal("cursor leaked another account's offer")
				}
			}
		}
		for _, q := range []string{"?limit=201", "?cursor=no", "?limit=1&limit=2"} {
			if k.Actor(manager, "GET", path+q, "", nil).Status != 400 {
				t.Fatalf("invalid page accepted %s", q)
			}
		}
	}
}

func TestFutureOwnerActivityRejected(t *testing.T) {
	k := newKit(t)
	manager := k.Account("future-activity@pm.test")
	id := ids.New()
	_, err := k.RT.Pool.Exec(t.Context(), `INSERT INTO owner_mandates(id,owner_assignment_id,property_id,manager_account_id,role_type,owner_status,owner_version,starts_at,ends_at) VALUES ($1,$2,$3,$4,'FULL_MANAGEMENT','ACTIVE',1,now()+interval '1 day',now()+interval '30 days')`, id, ids.New(), ids.New(), manager)
	if err != nil {
		t.Fatal(err)
	}
	path := "/owner-mandates/" + id.String()
	if v := k.Actor(manager, "GET", path, "", nil).Data()["mandate"].(map[string]any)["can_record_activity"]; v != false {
		t.Fatal("future mandate offered an action")
	}
	if r := k.Actor(manager, "POST", path+"/activities", "early-update", map[string]string{"activity_type": "SITE_VISIT", "summary": "Attempt before term"}); r.Status != 409 || errCode(r) != "MANDATE_NOT_ACTIVE" {
		t.Fatalf("expected inactive mandate, got %d", r.Status)
	}
}
