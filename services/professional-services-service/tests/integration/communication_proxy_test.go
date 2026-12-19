package integration

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestCommunicationProxyScope(t *testing.T) {
	k := domaintest.New(t, platform.ProfessionalServicesService, migrations.FS, usecases.New)
	caller := k.Account("contractor@example.test")
	contextID, grant, peer, cursor := ids.New(), ids.New(), ids.New(), ids.New()
	const base = "/communications/contexts"
	const remote = "/internal/v1/vendor-artisan" + base
	path := "/" + contextID.String() + "/consent"
	k.Provider.Reply = func(call domaintest.Call) (int, any) {
		if call.Actor != caller || call.Caller != platform.ProfessionalServicesService || !call.Org.IsZero() {
			t.Errorf("delegation %+v", call)
		}
		switch call.Method + " " + call.Path {
		case "GET " + remote:
			if call.Query != "before="+cursor.String() {
				t.Errorf("query %q", call.Query)
			}
			return 200, map[string]any{"items": []any{map[string]any{"id": contextID}}}
		case "POST " + remote + path:
			if call.Key == "" || call.Body["grant_id"] != grant.String() || call.Body["peer_grant_id"] != peer.String() || call.Body["consent_version"] != float64(0) || call.Body["voice"] != true || call.Body["video"] != false || call.Body["direct_exchange"] != false {
				t.Errorf("bad consent %+v", call)
			}
			return 202, map[string]any{"id": contextID, "grant_id": grant, "consent_version": 1}
		default:
			t.Errorf("unexpected call %+v", call)
			return 404, nil
		}
	}
	if r := k.Actor(caller, "GET", base+"?before=invalid", "", nil); r.Status != 400 {
		t.Fatalf("invalid cursor %d %s", r.Status, r.Raw)
	}
	if r := k.Actor(caller, "GET", base+"?before="+cursor.String()+"&member_id="+peer.String(), "", nil); r.Status != 200 || len(r.Data()["items"].([]any)) != 1 {
		t.Fatalf("history %d %s", r.Status, r.Raw)
	}
	key := ids.New().String()
	input := map[string]any{"grant_id": grant, "peer_grant_id": peer, "consent_version": 0, "voice": true, "video": false, "direct_exchange": false}
	for range 2 {
		if r := k.Actor(caller, "POST", base+path, key, input); r.Status != 202 || r.Data()["consent_version"] != float64(1) {
			t.Fatalf("consent %d %s", r.Status, r.Raw)
		}
	}
	if n := len(k.Provider.Calls()); n != 2 {
		t.Fatalf("unexpected forwarded calls %d", n)
	}
}
