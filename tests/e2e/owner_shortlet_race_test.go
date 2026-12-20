package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// POJ-11 runs through the source booking authority with two independently
// signed guest requests. The existing stay is off-platform. Cancellation
// releases both nights and housekeeping time without recording a refund.
func (p *platformEnv) raceOwnerShortlet(t *testing.T, owner string, listing ids.ID, now time.Time) {
	t.Helper()
	const bookings = "/customer-shortlet-bookings"
	checkIn := now.AddDate(0, 0, 10)
	checkOut := checkIn.AddDate(0, 0, 2)
	dates := "?from=" + checkIn.Format(time.DateOnly) + "&to=" + checkOut.Format(time.DateOnly)
	type day struct {
		Day, Status string
		Ref         *ids.ID `json:"ref_id"`
	}
	calendar := func(ref *ids.ID) {
		t.Helper()
		rows := dataOf[[]day](t, mustStatus(t, p.asUser(owner, "GET", "/api/v1/owner/listings/"+listing.String()+"/shortlet/calendar"+dates, nil, ""), 200))
		if len(rows) != 3 {
			t.Fatalf("want two nights and turnover, got %d days", len(rows))
		}
		for i, row := range rows {
			if row.Day != checkIn.AddDate(0, 0, i).Format(time.DateOnly) {
				t.Fatal("calendar range changed")
			}
			if ref == nil {
				if row.Status != "AVAILABLE" || row.Ref != nil {
					t.Fatal("night or turnover still reserved")
				}
				continue
			}
			status := "BOOKED"
			if i == 2 {
				status = "BLOCKED"
			}
			if row.Status != status || row.Ref == nil || *row.Ref != *ref {
				t.Fatal("calendar does not belong to winning stay")
			}
		}
	}
	calendar(nil)
	body, err := json.Marshal(map[string]any{
		"listing_id": listing, "check_in": checkIn.Format(time.DateOnly), "check_out": checkOut.Format(time.DateOnly),
		"guests": 1, "guest_list": []map[string]any{{"display_name": "TEST guest", "primary": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var guests [2]serviceauth.Delegation
	var reqs [2]*http.Request
	for i := range guests {
		guests[i] = serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
		jwt, err := p.signers[platform.MarketplaceService].TokenFor(string(platform.IndividualOwnerService), guests[i])
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), "POST", p.internal[platform.IndividualOwnerService]+"/internal/v1/owner"+bookings, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+jwt)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", ids.New().String())
		reqs[i] = req
	}
	var results [2]response
	var failures [2]error
	var ready, done sync.WaitGroup
	release := make(chan struct{})
	ready.Add(len(reqs))
	done.Add(len(reqs))
	client := http.Client{Timeout: 20 * time.Second}
	for i, req := range reqs {
		go func() {
			defer done.Done()
			ready.Done()
			<-release
			res, err := client.Do(req)
			if err != nil {
				failures[i] = err
				return
			}
			defer res.Body.Close()
			results[i].status = res.StatusCode
			results[i].body, failures[i] = io.ReadAll(res.Body)
		}()
	}
	ready.Wait()
	close(release)
	done.Wait()
	for _, err := range failures {
		if err != nil {
			t.Fatal(err)
		}
	}
	winner := 0
	if results[1].status == 201 {
		winner = 1
	}
	other := 1 - winner
	if results[winner].status != 201 || results[other].status != 409 || !bytes.Contains(results[other].body, []byte("DATES_UNAVAILABLE")) {
		t.Fatalf("expected exactly one reservation and one unavailable response, got %d and %d", results[0].status, results[1].status)
	}
	type stay struct {
		ID               ids.ID
		Guest            ids.ID `json:"customer_ref_id"`
		Status, Currency string
		Pricing          ids.ID `json:"pricing_version_id"`
		Total            int64  `json:"total_minor"`
		Method           string `json:"payment_collection"`
		Paid             int64  `json:"paid_minor"`
		RefundDue        int64  `json:"refund_due_minor"`
		CancelledBy      string `json:"cancelled_by"`
	}
	won := dataOf[stay](t, results[winner])
	if won.ID.ValidateV7() != nil || won.Status != "CONFIRMED" || won.Guest != guests[winner].ActorID || won.Method != "OFF_PLATFORM" ||
		won.Currency != "NGN" || won.Total != 2*5000000 || won.Pricing.ValidateV7() != nil || won.Paid != 0 {
		t.Fatal("wrong guest, booking state or nightly price snapshot")
	}
	cancel := func(i int, status int) response {
		return mustStatus(t, p.actor(platform.MarketplaceService, guests[i], "POST", bookings+"/"+won.ID.String()+"/action", map[string]string{"action": "CANCEL"}), status)
	}
	cancel(other, 404)
	calendar(&won.ID)
	cancelled := dataOf[stay](t, cancel(winner, 200))
	won.Status, won.CancelledBy = "CANCELLED", "GUEST"
	if cancelled != won || cancelled.RefundDue != 0 {
		t.Fatal("guest cancellation changed price or recorded a platform refund")
	}
	persisted := dataOf[stay](t, mustStatus(t, p.asUser(owner, "GET", "/api/v1/owner/shortlet/bookings/"+won.ID.String(), nil, ""), 200))
	if persisted != cancelled {
		t.Fatal("owner and guest disagree after cancellation")
	}
	calendar(nil)
}
