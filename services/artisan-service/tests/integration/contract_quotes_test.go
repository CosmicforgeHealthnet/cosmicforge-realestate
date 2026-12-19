package integration

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func quotedServiceCall(t *testing.T, k *domaintest.Kit, buyer ids.ID, path, key string, body any, want int) domaintest.Response {
	t.Helper()
	verb := "GET"
	if body != nil {
		verb = "POST"
	}
	r := k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, verb, "/vendor-artisan/"+path, key, body)
	if r.Status != want {
		t.Fatalf("%s expected %d received %d %s", path, want, r.Status, r.Raw)
	}
	return r
}

func exerciseContractQuote(t *testing.T, k *domaintest.Kit, owner, buyer, id ids.ID, digest string) {
	t.Helper()
	path := "contracts/" + id.String() + "/"
	in := domainkit.ContractProposal{Booking: id, Version: 1, Digest: digest, Cycle: "DAILY"}
	quote := func(actor ids.ID, key string, want int) domaintest.Response {
		t.Helper()
		r := k.Actor(actor, "POST", "/artisan/contracts/quote", key, in)
		if r.Status != want {
			t.Fatalf("quote expected %d received %d %s", want, r.Status, r.Raw)
		}
		return r
	}
	quote(owner, ids.New().String(), 400)
	in.Cycle = "MONTHLY"
	quote(k.Account("other-contractor@example.test"), ids.New().String(), 404)
	in.Digest = strings.Repeat("b", 64)
	quote(owner, ids.New().String(), 409)
	in.Digest = digest
	key := ids.New().String()
	first := quote(owner, key, 201)
	if quote(owner, key, 201).Data()["digest"] != first.Data()["digest"] {
		t.Fatal("quote replay changed")
	}
	quote(owner, ids.New().String(), 409)
	quotedServiceCall(t, k, ids.New(), path+"quote", "", nil, 404)
	got := quotedServiceCall(t, k, buyer, path+"quote", "", nil, 200)
	var reply struct{ Data domainkit.ContractQuote }
	if e := json.Unmarshal(got.Raw, &reply); e != nil || !reply.Data.Matches(id) || reply.Data.Terms.ContractProposal != in || reply.Data.Digest != first.Data()["digest"] || strings.Contains(string(got.Raw), owner.String()) {
		t.Fatal("wrong schedule proof", e, string(got.Raw))
	}
	input := domainkit.BuyerBooking{BookingInput: domainkit.BookingInput{Version: 1, Digest: digest}, Buyer: buyer}
	quotedServiceCall(t, k, buyer, "bookings/"+id.String()+"/accept", ids.New().String(), input, 409)
	input.ContractQuote = strings.Repeat("d", 64)
	quotedServiceCall(t, k, buyer, path+"accept", ids.New().String(), input, 409)
	input.ContractQuote = reply.Data.Digest
	quotedServiceCall(t, k, ids.New(), path+"accept", ids.New().String(), input, 404)
	key = ids.New().String()
	for range 2 {
		if r := quotedServiceCall(t, k, buyer, path+"accept", key, input, 200); r.Data()["state"] != "CONFIRMED" {
			t.Fatal("missing confirmation")
		}
	}
	quotedServiceCall(t, k, buyer, path+"quote", "", nil, 404)
	r := quotedServiceCall(t, k, buyer, path+"occurrences", "", nil, 200)
	if !strings.Contains(string(r.Raw), reply.Data.Digest) || !strings.Contains(string(r.Raw), "statements") || strings.Contains(string(r.Raw), buyer.String()) {
		t.Fatal("approval missing or actor exposed", string(r.Raw))
	}
}

func exerciseQuotedTermination(t *testing.T, k *domaintest.Kit, buyer, id ids.ID, digest string) {
	t.Helper()
	path := "contracts/" + id.String() + "/"
	body := domainkit.ContractDecision{Buyer: buyer, ContractAction: domainkit.ContractAction{Version: 1, Digest: digest, Reason: "No further work required"}}
	quotedServiceCall(t, k, buyer, path+"terminate", ids.New().String(), body, 409)
	body.Version = 2 // Renewal linked this contract to its predecessor.
	key := ids.New().String()
	for range 2 {
		if r := quotedServiceCall(t, k, buyer, path+"terminate", key, body, 200); r.Data()["state"] != "TERMINATED" {
			t.Fatal("failed to terminate")
		}
	}
	result := quotedServiceCall(t, k, buyer, path+"occurrences", "", nil, 200)
	var out struct{ Data domainkit.ServiceContracts }
	if e := json.Unmarshal(result.Raw, &out); e != nil || len(out.Data.Items) != 1 {
		t.Fatal(e, string(result.Raw))
	}
	c := out.Data.Items[0]
	var total int64
	var count, n int
	for _, s := range c.Statements {
		total += s.Invoiced
		count += len(s.Invoices)
		n += len(s.Visits)
	}
	if c.State != "TERMINATED" || c.Approval == nil || !c.Approval.Matches(id) || c.Approval.Terms.Cycle != "MONTHLY" || total != 153500 || count != 1 || n != 3 || len(c.Visits) != 3 {
		t.Fatal("statement lost its approved terms or invoice", string(result.Raw))
	}
	var leaked bool
	if e := k.RT.Pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM artisan_service_bookings b
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_return_visits r ON r.replacement_slot=t.id
 WHERE b.contract_id=$1 AND b.state='CANCELLED' AND r.reschedule AND t.closed_at IS NULL)`, id).Scan(&leaked); e != nil || leaked {
		t.Fatal("cancelled private date exposed", e)
	}
	for _, v := range c.Visits {
		if (v.ID == id && (v.State != "CONFIRMED" || v.Visit != "COMPLETED" || v.Invoice == nil)) || (v.ID != id && v.State != "CANCELLED") {
			t.Fatal("termination affected history", v)
		}
	}
}
