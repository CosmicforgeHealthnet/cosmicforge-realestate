// Package propertyfixture binds the retained Owner handlers to a fresh test database.
package propertyfixture

import (
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/app"
	origin "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/config"
	ownerhttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/logging"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func New(t *testing.T, settings map[string]string) (*testkit.Database, originfixture.Read) {
	t.Helper()
	db := originfixture.New(t, owner.Schema, migrations.FS)
	settings["DATABASE_URL"] = db.URL
	cfg, err := origin.Load(config.FromMap(settings), origin.ModeAPI)
	if err != nil {
		t.Fatal(err)
	}
	api, err := app.BuildOnPool(cfg, logging.Discard(), app.Overrides{}, db.Pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(api.Close)
	return db, func(w http.ResponseWriter, r *http.Request, account, session, _ ids.ID) {
		api.Router.ServeHTTP(w, r.WithContext(ownerhttp.WithCanonicalSession(r.Context(), account, session)))
	}
}
