package integration

import (
	"fmt"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
)

// Devices can read the same profile revision while verification is pending.
// A losing update must roll back both the name and the preferences.
func TestOneProfileEditPerRevision(t *testing.T) {
	k := newKit(t)
	actor := k.Account("profile@pm.test")
	read := func() map[string]any { return k.Actor(actor, "GET", "/me", "", nil).Data() }
	before := read()
	const attempts = 6
	results := make(chan domaintest.Response, attempts)
	start := make(chan struct{})
	for i := range attempts {
		go func() {
			<-start
			results <- k.Actor(actor, "PATCH", "/me", fmt.Sprintf("profile-race-%d", i), map[string]any{"version": before["version"], "display_name": fmt.Sprintf("Manager %d", i), "timezone": fmt.Sprintf("Etc/GMT+%d", i+1)})
		}()
	}
	close(start)
	var winner map[string]any
	for range attempts {
		r := <-results
		switch r.Status {
		case 200:
			if winner != nil {
				t.Error("multiple accepted edits at the same revision")
			}
			winner = r.Data()
		case 409:
			if errCode(r) != "VERSION_CONFLICT" {
				t.Errorf("unexpected refusal: %s", errCode(r))
			}
		default:
			t.Errorf("unexpected status: %d", r.Status)
		}
	}
	if winner == nil {
		t.Fatal("no successful edit")
	}
	after := read()
	for _, key := range []string{"display_name", "timezone", "version"} {
		if after[key] != winner[key] {
			t.Fatalf("%s changed after the winning edit", key)
		}
	}
	if after["version"] == before["version"] {
		t.Fatal("revision did not advance")
	}
}
