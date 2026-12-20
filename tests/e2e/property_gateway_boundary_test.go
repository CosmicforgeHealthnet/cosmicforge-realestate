package e2e

import (
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (p *platformEnv) checkPropertyGatewayBoundary(t *testing.T, legacy, canonical, origin, unscoped, scoped string, actor, workspace ids.ID) {
	t.Helper()
	mustStatus(t, p.asUser(origin, "GET", canonical, nil, ""), 403)
	mustStatus(t, p.asUser(scoped, "GET", legacy, nil, ""), 403)
	mustStatus(t, p.asUser(scoped, "GET", "/internal/v1/property-operations/business/channel-receipts", nil, ""), 404)

	// Raw context headers cannot add the missing workspace authorization.
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, p.gateway+canonical, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+unscoped)
	req.Header.Set("X-Actor-ID", actor.String())
	req.Header.Set("X-Workspace-ID", workspace.String())
	req.Header.Set("X-Organization-ID", workspace.String())
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden || res.Header.Get("X-Canonical-Property-ID") != "" {
		t.Fatalf("unscoped identity gained forwarded property authority (HTTP %d)", res.StatusCode)
	}
}
