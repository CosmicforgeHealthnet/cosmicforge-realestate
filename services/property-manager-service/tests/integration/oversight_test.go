package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/identity"

	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight/oversighttest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// Administration sees every list this service offers, and nobody else does.
func TestAdministrationLists(t *testing.T) {
	k := domaintest.New(t, platform.PropertyManagerService, migrations.FS, app.New)
	get := func(caller platform.Service, d serviceauth.Delegation, path string) (int, []byte) {
		r := k.ServiceAs(caller, d, "GET", path[len("/internal/v1"):], "", nil)
		return r.Status, r.Raw
	}
	oversighttest.Every(t, get, "audit-events", "event-deliveries", "accounts", "manager-firms", "manager-complaints")
}

// Administration can suspend an account; nobody else ends that.
func TestPlatformSuspension(t *testing.T) {
	k := newKit(t)
	k.PlatformSuspension(k.Account, func(id ids.ID) domaintest.Response {
		r := k.Actor(id, "GET", "/me", "", nil)
		var email, status string
		if err := k.RT.Pool.QueryRow(t.Context(), "SELECT email,status FROM domain_accounts WHERE id=$1", id).Scan(&email, &status); err != nil {
			t.Fatal(err)
		}
		if r.Status != 401 || status != "ACTIVE" {
			return r
		}
		// The suspension ended every session for good: the manager signs in again.
		n := len(k.Mail.Messages(email, identity.TemplateVerificationCode))
		asked := k.Public("POST", "/auth/otp/request", map[string]any{"email": email}, nil)
		in := k.Public("POST", "/auth/otp/verify", map[string]any{"challenge_id": asked.Data()["challenge_id"], "code": k.Mail.Code(t, email, n+1)}, nil)
		if in.Status != 200 {
			t.Fatalf("sign in after reinstatement: %d %s", in.Status, in.Raw)
		}
		k.Tokens[id] = in.Data()
		return k.Actor(id, "GET", "/me", "", nil)
	})
}
