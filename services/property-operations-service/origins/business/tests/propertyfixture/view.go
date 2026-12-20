// Package propertyfixture binds the retained Business handlers to a fresh test database.
package propertyfixture

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	origin "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/go-chi/chi/v5"
)

func New(t *testing.T, settings map[string]string) (*testkit.Database, originfixture.Read) {
	t.Helper()
	db := originfixture.New(t, business.Schema, migrations.FS)
	loader := config.FromMap(settings)
	cfg, err := origin.Load(loader, false)
	if err != nil {
		t.Fatal(err)
	}
	api := &app.App{Pool: db.Pool, Outbox: outbox.NewStore(db.Pool, cfg.SubjectPrefix), Health: health.New(string(platform.BusinessOperationsService), cfg.Environment, 2*time.Second)}
	if err := api.EnableIdentity(loader); err != nil {
		t.Fatal(err)
	}
	if err := loader.Err(); err != nil {
		t.Fatal(err)
	}
	return db, func(w http.ResponseWriter, r *http.Request, account, session, org ids.ID) {
		ctx, ok := businessauth.BindGateway(r, account, session, org)
		if !ok {
			t.Fatal("missing verified Business gateway identity")
		}
		req := r.Clone(context.WithValue(ctx, chi.RouteCtxKey, chi.NewRouteContext()))
		req.Header.Del(serviceauth.HeaderServiceAuthorization)
		req.Header.Del(serviceauth.HeaderAuthorization)
		api.Router.ServeHTTP(w, req)
	}
}
