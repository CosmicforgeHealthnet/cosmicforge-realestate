package integration

import (
	"log/slog"
	"testing"
	"time"

	servicehttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/notification-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight/oversighttest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Administration sees every list this service offers, and nobody else does.
func TestAdministrationLists(t *testing.T) {
	verifier, over := oversighttest.Signed(t, platform.NotificationService)
	db := testkit.NewDatabase(t, migrations.FS)
	router := servicehttp.NewRouter(servicehttp.Config{Pool: db.Pool, Verifier: verifier, Logger: slog.New(slog.DiscardHandler), Health: health.New("notification-service", "test", time.Second)})
	oversighttest.Every(t, over(router), "event-deliveries", "notification-deliveries")
}
