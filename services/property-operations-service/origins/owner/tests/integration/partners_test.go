package integration

import (
	"context"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/financing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/smartaccess"
	"sync"
	"time"
)

type fakeFinancing struct {
	mu              sync.Mutex
	decisions       []string
	failAfterAccept bool
	beforeDecision  func(context.Context)
}

func (f *fakeFinancing) Options(_ context.Context, req financing.OptionsRequest, _ string) ([]financing.Offer, error) {
	exp := time.Now().Add(72 * time.Hour)
	return []financing.Offer{
		{PartnerRef: "partner-a", ExternalOfferRef: "o-1-" + req.ListingID.String()[30:], ProductType: "RENT_ADVANCE", ExpiresAt: &exp,
			Disclosure: map[string]any{"total_cost_minor": req.PriceMinor * 12, "fee_bps": 250, "term_months": 12}},
		{PartnerRef: "partner-a", ExternalOfferRef: "bad", ProductType: "CRYPTO_LOAN", Disclosure: map[string]any{"x": 1}},
	}, nil
}

func (f *fakeFinancing) Decide(ctx context.Context, partnerRef, offerRef, decision, payout, _ string) error {
	if f.beforeDecision != nil {
		f.beforeDecision(ctx)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.decisions = append(f.decisions, offerRef+":"+decision+":"+payout)
	if f.failAfterAccept {
		return fmt.Errorf("TEST timeout after partner accepted original decision")
	}
	return nil
}

type fakeSmartAccess struct {
	mu              sync.Mutex
	issued          map[string]string // credential -> device
	revoked         []string
	requests        map[string]smartaccess.ProvisionRequest
	creates         int
	failAfterCreate bool
	lookupDown      bool
}

func (f *fakeSmartAccess) Provision(_ context.Context, req smartaccess.ProvisionRequest, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.issued == nil {
		f.issued = map[string]string{}
	}
	ref := "cred-" + key
	f.creates++
	f.issued[ref] = req.DeviceRef
	if f.requests == nil {
		f.requests = map[string]smartaccess.ProvisionRequest{}
	}
	f.requests[key] = req
	if f.failAfterCreate {
		f.failAfterCreate = false
		return "", fmt.Errorf("simulated timeout after provider accepted original operation")
	}
	return ref, nil
}

func (f *fakeSmartAccess) LookupProvision(_ context.Context, req smartaccess.ProvisionRequest, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lookupDown {
		return "", false, fmt.Errorf("simulated unavailable original-operation readback")
	}
	stored, ok := f.requests[key]
	if !ok {
		return "", false, nil
	}
	if stored != req {
		return "", false, fmt.Errorf("original request differs")
	}
	return "cred-" + key, true, nil
}

func (f *fakeSmartAccess) Revoke(_ context.Context, _, cred, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, cred)
	return nil
}
