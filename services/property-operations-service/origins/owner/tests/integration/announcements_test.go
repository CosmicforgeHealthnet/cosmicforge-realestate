package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/integrations/customernotify"
	"sync"
)

type fakeRecipientDomain struct {
	mu        sync.Mutex
	noConsent map[string]bool
	accepted  []customernotify.Request
	keys      map[string]bool
}

func (f *fakeRecipientDomain) Notify(_ context.Context, req customernotify.Request, key string) (customernotify.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.keys == nil {
		f.keys = map[string]bool{}
	}
	if f.noConsent[req.RecipientRef.String()] {
		return customernotify.Result{Status: customernotify.StatusSuppressed, Reason: "NO_CONSENT"}, nil
	}
	if !f.keys[key] {
		f.keys[key] = true
		f.accepted = append(f.accepted, req)
	}
	return customernotify.Result{Status: customernotify.StatusAccepted, Channels: []string{"PUSH"}, Ref: "mk-" + req.NotificationID.String()}, nil
}
