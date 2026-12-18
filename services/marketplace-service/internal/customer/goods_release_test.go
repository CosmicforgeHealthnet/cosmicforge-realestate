package customer

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestGoodsEvidenceRenewal(t *testing.T) {
	for _, test := range []struct {
		err   error
		renew bool
	}{
		{context.DeadlineExceeded, false},
		{&httpx.RemoteError{Status: 403, Code: "SOURCE_NOT_AUTHORIZED"}, false},
		{&httpx.RemoteError{Status: 403, Code: "CURRENT_BENEFICIARY_AUTHORITY_REQUIRED"}, false},
		{&httpx.RemoteError{Status: 409, Code: "IDEMPOTENCY_CONFLICT"}, false},
		{&httpx.RemoteError{Status: 403, Code: "STALE_RELEASE_EVIDENCE"}, true},
		{&httpx.RemoteError{Status: 404, Code: "FINANCIAL_RECORD_NOT_FOUND"}, true},
	} {
		if renewGoodsProof(test.err, false) || renewGoodsProof(test.err, true) != test.renew {
			t.Fatal("unsafe evidence renewal", test.err)
		}
	}
}

func TestGoodsEvidenceBindsInspection(t *testing.T) {
	when := time.Now().UTC()
	buyer, accepted, order, line := ids.New(), ids.New(), ids.New(), ids.New()
	s := domainkit.Shipment{ID: ids.New(), Line: ids.New(), Window: ids.New(), Quantity: "1", State: "ACCEPTED", Inspected: &when, SellerAmount: 900}
	digest := func() string {
		t.Helper()
		value, err := goodsProof(buyer, accepted, "locked", order, s, line, 900)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	original := digest()
	s.Delivery = &domainkit.DeliveryProgress{State: "DELIVERED"}
	s.Warranty = &domainkit.ProductWarranty{State: "EXPIRED"}
	s.Released = true
	if digest() != original {
		t.Fatal("readback changed accepted goods")
	}
	s.Quantity = "2"
	if digest() == original {
		t.Fatal("quantity substitution")
	}
	s.Quantity = "1"
	replacement := when.Add(time.Minute)
	s.Inspected = &replacement
	if digest() == original {
		t.Fatal("inspection substitution")
	}
	s.Inspected = &when
	line = ids.New()
	if digest() == original {
		t.Fatal("line substitution")
	}
}
