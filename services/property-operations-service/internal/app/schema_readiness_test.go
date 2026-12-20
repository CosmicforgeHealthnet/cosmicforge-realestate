package app

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestReadinessRequiresProjectChargeSchema(t *testing.T) {
	db := testkit.NewDatabase(t, migrations.FS)
	h, err := migrate.Open(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := migrate.DownTo(t.Context(), h, migrations.FS, 6); err != nil {
		t.Fatal(err)
	}

	cfg := &domainkit.Config{Service: platform.PropertyOperationsService, Environment: "test"}
	api := &domainkit.Runtime{Cfg: cfg, Pool: db.Pool}
	worker := &domainkit.Runtime{Cfg: cfg, Pool: db.Pool}
	if _, err := bindOrigins(api, domainkit.App{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := ConfigureWorker(worker); err != nil {
		t.Fatal(err)
	}
	if len(worker.AdditionalReadiness) != 1 || worker.AdditionalReadiness[0].Name != "canonical_schema" {
		t.Fatal("missing canonical worker readiness check")
	}

	check := func(status int) {
		t.Helper()
		var present bool
		if err := db.Pool.QueryRow(t.Context(), "SELECT to_regclass('property_operations.project_charges') IS NOT NULL").Scan(&present); err != nil {
			t.Fatal(err)
		}
		if present != (status == http.StatusOK) {
			t.Fatalf("unexpected project charge schema presence: %t", present)
		}
		response := httptest.NewRecorder()
		api.Health.Ready(response, httptest.NewRequest(http.MethodGet, "/ready", nil))
		if response.Code != status {
			t.Fatalf("API readiness returned %d, want %d", response.Code, status)
		}
		if err := worker.AdditionalReadiness[0].Fn(t.Context()); (err == nil) != present {
			t.Fatalf("worker readiness disagrees with project charge schema: %v", err)
		}
	}
	check(http.StatusServiceUnavailable)
	if err := migrate.Up(t.Context(), h, migrations.FS); err != nil {
		t.Fatal(err)
	}
	check(http.StatusOK)
}
