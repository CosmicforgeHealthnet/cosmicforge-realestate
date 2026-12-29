package business

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/config"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The first two tests come from the earlier Business Operations service.
func TestRouterHealthAndUnimplementedRoutes(t *testing.T) {
	r := app.NewRouter(health.New("business-operations-service", "test", time.Second))
	for _, tc := range []struct {
		path string
		want int
	}{{"/health", http.StatusOK}, {"/ready", http.StatusOK}, {"/version", http.StatusOK}, {"/api/v1/business-operations/organisations", http.StatusNotFound}, {"/internal/v1/anything", http.StatusNotFound}} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.want {
			t.Errorf("GET %s status=%d want=%d body=%s", tc.path, w.Code, tc.want, w.Body.String())
		}
		if !requestcontext.ValidRequestID(w.Header().Get(requestcontext.HeaderRequestID)) {
			t.Errorf("GET %s did not return a valid request ID", tc.path)
		}
	}
}

func TestEventNamespaceRejectsWildcards(t *testing.T) {
	for _, prefix := range []string{">", "*", "realestate.>", "realestate *"} {
		if _, err := config.Load(sharedcfg.FromMap(map[string]string{"NATS_SUBJECT_PREFIX": prefix}), false); err == nil {
			t.Fatal("unsafe event namespace accepted", prefix)
		}
	}
}

// The company part opens its own schema of the Property Operations database
// and nothing else, whatever the settings claim and wherever they lead.
func TestOriginRefusesAnotherDatabase(t *testing.T) {
	db := testkit.NewDatabase(t, nil, "CREATE SCHEMA po_owner; CREATE SCHEMA po_business")
	for _, tc := range []struct{ claimed, path string }{
		{db.Name, config.Schema},                    // the database of another service
		{config.DatabaseName, "po_owner"},           // the schema of the owners
		{config.DatabaseName, "po_business,public"}, // a way around the schema
		{config.DatabaseName, config.Schema},        // right settings that lead to another database
	} {
		cfg, err := pgxpool.ParseConfig(db.URL)
		if err != nil {
			t.Fatal(err)
		}
		cfg.ConnConfig.Database = tc.claimed
		cfg.ConnConfig.RuntimeParams["search_path"] = tc.path
		cfg.BeforeConnect = func(_ context.Context, c *pgx.ConnConfig) error { c.Database = db.Name; return nil }
		pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		if err = pool.Ping(t.Context()); err != nil {
			t.Fatal("the refusal must not come from a lost connection", err)
		}
		if err = config.ValidatePool(t.Context(), pool); !errors.Is(err, config.ErrDatabaseBoundary) {
			t.Fatal("opened", tc, err)
		}
	}
}
