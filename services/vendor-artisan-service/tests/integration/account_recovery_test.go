package integration

import (
	"context"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestProviderAccountRecovery(t *testing.T) {
	r := domaintest.NewRecovery(domaintest.New(t, platform.ArtisanService, migrations.FS, usecases.New))
	account := r.Account("musa@recover.test")
	if _, err := r.RT.Pool.Exec(context.Background(), `UPDATE sign_in_codes SET created_at=created_at-interval '5 minutes'`); err != nil {
		t.Fatal(err)
	}
	// A code that the lost address already has must not work afterwards.
	old := r.Actor(ids.Nil, "POST", "/auth/login", "", map[string]any{"email": "musa@recover.test"})
	if old.Status != 202 {
		t.Fatalf("code %d %s", old.Status, old.Raw)
	}
	r.Complete("musa@recover.test", "musa.new@recover.test")
	var email string
	var open, live int
	if err := r.RT.Pool.QueryRow(context.Background(), `SELECT email,(SELECT count(*) FROM provider_email_challenges WHERE recipient_id=a.id AND inactive_at IS NULL)+(SELECT count(*) FROM sign_in_codes WHERE recipient_id=a.id AND closed_at IS NULL),
 (SELECT count(*) FROM auth_sessions WHERE account_id=a.id AND revoked_at IS NULL) FROM domain_accounts a WHERE id=$1 AND email_verified_at IS NOT NULL`, account).Scan(&email, &open, &live); err != nil || email != "musa.new@recover.test" || open != 0 || live != 0 {
		t.Fatalf("%s: %d open codes, %d sessions, %v", email, open, live, err)
	}
}
