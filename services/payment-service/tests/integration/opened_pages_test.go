package integration

import (
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// The provider's notice of a payment is lost. The payment is found by asking,
// is booked once, and a page that nobody paid on stays usable.
func TestOpenedPageIsAskedAboutWithoutANotice(t *testing.T) {
	f := setup(t)
	paid, _ := f.intent("notice-lost")
	age := func(id ids.ID, by time.Duration) {
		t.Helper()
		if _, e := f.db.Pool.Exec(system(), `UPDATE payment_intents SET created_at=now()-$2::interval WHERE intent_id=$1`, id, by.String()); e != nil {
			t.Fatal(e)
		}
	}
	state := func(id ids.ID) string {
		t.Helper()
		i, e := f.s.GetIntent(f.user, id)
		if e != nil {
			t.Fatal(e)
		}
		return i.State
	}
	check := func() {
		t.Helper()
		if e := f.s.CheckOpenedPages(system()); e != nil {
			t.Fatal(e)
		}
	}
	if e := f.s.CheckOpenedPages(f.user); e == nil {
		t.Fatal("another service ran the check")
	}
	check()
	var asked int
	if e := f.db.Pool.QueryRow(system(), `SELECT count(*) FROM collection_checks`).Scan(&asked); e != nil || asked != 0 {
		t.Fatal("a page was asked about while it opened", asked, e)
	}

	// Nobody paid yet. The provider calls that abandoned; the page stays.
	age(paid.ID, time.Hour)
	f.fake.success(paid)
	f.fake.mu.Lock()
	f.fake.charge.State = "VERIFIED_FAILURE"
	f.fake.mu.Unlock()
	check()
	if got := state(paid.ID); got != "INITIALIZED" {
		t.Fatal("an opened page was closed", got)
	}
	var wait time.Duration
	var checks int
	if e := f.db.Pool.QueryRow(system(), `SELECT next_at-now(),checks FROM collection_checks WHERE intent_id=$1`, paid.ID).Scan(&wait, &checks); e != nil || checks != 1 || wait < 14*time.Minute || wait > 16*time.Minute {
		t.Fatal("the next question after an hour comes in a quarter of an hour", wait, checks, e)
	}

	// The money arrived, and several workers ask at the same moment.
	f.fake.success(paid)
	check()
	if got := state(paid.ID); got != "INITIALIZED" {
		t.Fatal("asked again too early", got)
	}
	if _, e := f.db.Pool.Exec(system(), `UPDATE collection_checks SET next_at=now()-interval '1 second'`); e != nil {
		t.Fatal(e)
	}
	var all sync.WaitGroup
	for range 6 {
		all.Go(func() {
			if e := f.s.CheckOpenedPages(system()); e != nil {
				t.Error(e)
			}
		})
	}
	all.Wait()
	if got := state(paid.ID); got != "VERIFIED_SUCCESS" {
		t.Fatal("the payment stayed unnoticed", got)
	}
	var receipts int
	if e := f.db.Pool.QueryRow(system(), `SELECT (SELECT count(*) FROM collection_receipts),checks FROM collection_checks WHERE intent_id=$1`, paid.ID).Scan(&receipts, &checks); e != nil || receipts != 1 || checks != 2 || f.fake.initializes.Load() != 1 {
		t.Fatal("one payment was booked", receipts, "times after", checks, "questions", e)
	}

	// Old pages are left alone.
	old, _ := f.intent("forgotten")
	age(old.ID, 8*24*time.Hour)
	f.fake.success(old)
	check()
	if got := state(old.ID); got != "INITIALIZED" {
		t.Fatal("a page of last week was asked about", got)
	}
}
