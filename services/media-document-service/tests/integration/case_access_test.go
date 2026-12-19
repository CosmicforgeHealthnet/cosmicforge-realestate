package integration

import (
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestCaseEvidenceAccess(t *testing.T) {
	h := newHarness(t)
	media := h.ready(ids.New(), "IMAGE", "image/png", "inspection.png", pngBytes, "PRIVATE")
	base := "/internal/v1/media/" + media.String()
	source, other := platform.IndividualOwnerService, platform.MarketplaceService
	first, second := ids.New(), ids.New()
	check := func(r result, want int) {
		t.Helper()
		if r.status != want {
			t.Fatalf("expected %d, received %d (%s)", want, r.status, r.code())
		}
	}
	expires := h.clock.now().Add(90 * time.Second)
	grant := map[string]any{"grantee_type": "SERVICE", "service": string(other), "case_id": first}
	policy := func(entries ...map[string]any) result {
		return h.do(call{method: "PUT", path: base + "/access-policy", as: source, key: ids.New().String(), body: map[string]any{"access_classification": "PRIVATE", "grants": entries}})
	}
	download := func(id ids.ID) result {
		return h.do(call{method: "POST", path: base + "/download-url", as: other, body: map[string]any{"purpose": "CASE:" + id.String()}})
	}
	hold := func(as platform.Service, id ids.ID, action string) result {
		return h.do(call{method: "POST", path: base + "/case-holds", as: as, key: ids.New().String(), body: map[string]any{"case_id": id, "action": action}})
	}
	remove := func() result {
		return h.do(call{method: "POST", path: base + "/deletion", as: source, key: ids.New().String(), body: map[string]any{"reason": "RESOLVED"}})
	}
	check(policy(grant), 400)
	grant["expires_at"] = expires
	check(policy(grant), 200)
	check(download(second), 404)
	reply := download(first)
	check(reply, 200)
	var link struct {
		Expires time.Time `json:"expires_at"`
	}
	reply.data(t, &link)
	if link.Expires.After(expires) || link.Expires.IsZero() {
		t.Fatal("evidence grant outlived its case")
	}
	check(policy(), 200)
	check(download(first), 404)
	check(policy(grant), 200)
	h.clock.advance(2 * time.Minute)
	check(download(first), 404)
	for _, want := range []int{1, 0} {
		if n, e := h.app.Service.ExpireCaseGrants(t.Context()); e != nil || n != want {
			t.Fatalf("expired %d grants, expected %d: %v", n, want, e)
		}
	}
	check(hold(other, first, "PLACE"), 404)
	check(hold(source, first, "PLACE"), 200)
	check(hold(source, second, "PLACE"), 200)
	check(remove(), 409)
	check(hold(other, first, "RELEASE"), 404)
	check(hold(source, first, "RELEASE"), 200)
	check(hold(source, first, "RELEASE"), 409)
	check(remove(), 409)
	check(hold(source, second, "RELEASE"), 200)
	check(remove(), 202)
}
