package integration

import (
	"log/slog"
	"testing"
	"time"

	servicehttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight/oversighttest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Administration sees every list this service offers, and nobody else does.
func TestAdministrationLists(t *testing.T) {
	verifier, over := oversighttest.Signed(t, platform.PaymentService)
	f := setup(t)
	router := servicehttp.NewRouter(servicehttp.Config{Service: f.s, Pool: f.s.DB, Verifier: verifier, Logger: slog.New(slog.DiscardHandler), Health: health.New("payment-service", "test", time.Second)})
	oversighttest.Every(t, over(router), "event-deliveries", "payment-intents", "refunds", "payouts", "reconciliation-exceptions")
}
