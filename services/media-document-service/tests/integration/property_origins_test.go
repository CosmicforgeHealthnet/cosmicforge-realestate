package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestPropertyOriginMediaIsolation(t *testing.T) {
	h := newHarness(t)
	id := ids.New()
	img := h.ready(id, "IMAGE", "image/png", "a.png", pngBytes, "PRIVATE")
	const base = "/internal/v1/media/"
	path := base + img.String()
	for _, svc := range []platform.Service{platform.BusinessOperationsService, platform.PropertyOperationsService} {
		want := 404
		if svc == platform.PropertyOperationsService {
			want = 403
		}
		if r := h.do(call{method: "GET", path: path, as: svc}); r.status != want {
			t.Fatalf("private Owner metadata returned %d for %s", r.status, svc)
		}
	}
	set := func(grant map[string]any, want int) {
		t.Helper()
		r := h.do(call{method: "PUT", path: path + "/access-policy", as: platform.IndividualOwnerService,
			key: ids.New().String(), body: map[string]any{"access_classification": "PRIVATE", "grants": []map[string]any{grant}}})
		if r.status != want {
			t.Fatalf("grant: %d %s", r.status, r.body)
		}
	}
	set(map[string]any{"grantee_type": "SERVICE", "service": platform.BusinessOperationsService}, 200)
	set(map[string]any{"grantee_type": "SERVICE", "service": platform.PropertyOperationsService}, 400)
	set(map[string]any{"grantee_type": "ACTOR", "actor_domain": platform.DomainPropertyOperations, "actor_id": id}, 400)
	if r := h.do(call{method: "POST", path: path + "/download-url", as: platform.BusinessOperationsService}); r.status != 200 {
		t.Fatalf("rejected replacements revoked the original grant: %d", r.status)
	}
	if r := h.do(call{method: "GET", path: base + "?owner_domain=property-operations&owner_type=USER&owner_id=" + id.String(), as: platform.IndividualOwnerService}); r.status != 400 {
		t.Fatalf("canonical owner filter returned %d", r.status)
	}
	body := map[string]any{"media_class": "IMAGE", "filename": "a.png", "mime_type": "image/png",
		"size_bytes": len(pngBytes), "checksum_sha256": sum(pngBytes)}
	if r := h.do(call{method: "POST", path: "/api/v1/media/uploads", gateway: true, as: platform.APIGateway,
		key: ids.New().String(), body: body, actor: &serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: id}}); r.status != 400 {
		t.Fatalf("gateway delegated unsupported owner: %d", r.status)
	}
}
