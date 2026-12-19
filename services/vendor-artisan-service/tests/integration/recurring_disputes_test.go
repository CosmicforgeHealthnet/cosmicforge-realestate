package integration

import (
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func exerciseRecurringDispute(t *testing.T, k *domaintest.Kit, buyer, id ids.ID, status *atomic.Value) {
	t.Helper()
	q := status.Load().(domainkit.BookingBacking)
	if q.Booking != id || q.Model != "SERVICE_PERIOD" || !q.Funded || !q.Protected {
		t.Fatal("missing recurring payment")
	}
	path := "contracts/" + id.String() + "/occurrences"
	quotedServiceCall(t, k, ids.New(), path, "", nil, 404)
	check := func(expected string, amount int64) {
		t.Helper()
		status.Store(q)
		if _, e := k.RT.Pool.Exec(t.Context(), "UPDATE artisan_booking_payments SET next_check=now() WHERE id=$1", q.Quote); e != nil {
			t.Fatal(e)
		}
		if e := k.App.Sweep(t.Context()); e != nil {
			t.Fatal(e)
		}
		r := quotedServiceCall(t, k, buyer, path, "", nil, 200)
		var out struct{ Data domainkit.ServiceContracts }
		if err := json.Unmarshal(r.Raw, &out); err != nil || len(out.Data.Items) != 1 || strings.Contains(string(r.Raw), q.Allocation.String()) || strings.Contains(string(r.Raw), q.Intent.String()) {
			t.Fatal("excessive or missing contract evidence", err)
		}
		c := out.Data.Items[0]
		if len(c.Visits) != 3 || c.State != "TERMINATED" {
			t.Fatal("reopened schedule")
		}
		var gross, refund int64
		var reviews, n int
		for _, row := range c.Statements {
			gross += row.Invoiced
			refund += row.Refunded
			reviews += row.InReview
		}
		for _, v := range c.Visits {
			if v.ID != id {
				if v.State != "CANCELLED" || v.Refunded != 0 || v.PaymentAmount != 0 || v.Invoice != nil {
					t.Fatal("affected another occurrence")
				}
				continue
			}
			n++
			if v.Funds != expected || v.Refunded != amount || v.PaymentAmount != q.Amount || v.Invoice == nil || v.Invoice.Amount != q.Amount {
				t.Fatal("incorrect financial outcome", v.Funds, v.Refunded)
			}
		}
		if n != 1 || gross != q.Amount || refund != amount || (reviews == 1) != (expected == "REVIEW") {
			t.Fatal("incorrect statement", n, gross, refund, reviews)
		}
	}
	check("FUNDED", 0)
	q.Protected = false
	check("REVIEW", 0)
	q.Refunded = 10000
	check("REVIEW", 10000)
	q.Refunded = q.Amount
	check("REFUNDED", q.Amount)
	check("REFUNDED", q.Amount)
	var attempts int
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT count(*) FROM artisan_booking_payments WHERE booking_id=$1", id).Scan(&attempts); e != nil || attempts != 1 {
		t.Fatal("duplicated recurring obligation", attempts, e)
	}
}
