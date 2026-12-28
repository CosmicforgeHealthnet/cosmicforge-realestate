package service

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight/oversighttest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Administration sees every list this service offers, and nobody else does.
func TestAdministrationLists(t *testing.T) {
	k := newWorld(t)
	get := func(caller platform.Service, d serviceauth.Delegation, path string) (int, []byte) {
		r := k.ServiceAs(caller, d, "GET", path[len("/internal/v1"):], "", nil)
		return r.Status, r.Raw
	}
	oversighttest.Every(t, get, "audit-events", "event-deliveries", "accounts", "professional-credentials", "professional-mandates")
}

// Administration can suspend an account; nobody else ends that.
func TestPlatformSuspension(t *testing.T) {
	w := newWorld(t)
	w.PlatformSuspension(w.Account, func(id ids.ID) domaintest.Response { return w.Actor(id, "GET", "/me", "", nil) })
}
