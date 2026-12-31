package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Each origin reads only its named environment, plus shared deployment settings.
// URLs for databases cannot be supplied by an origin.
func originLoader(cfg *domainkit.Config, origin string) *config.Loader {
	values := make(map[string]string)
	prefix := "PROPERTY_OPERATIONS_" + origin + "_"
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if name, ok := strings.CutPrefix(key, prefix); ok && name != "DATABASE_URL" && name != "DATABASE_URL_FILE" {
			values[name] = value
		}
	}
	values["DATABASE_URL"] = cfg.DatabaseURL.Reveal()
	values["APP_ENV"] = cfg.Environment
	values["NATS_SUBJECT_PREFIX"] = cfg.SubjectPrefix
	return config.FromMap(values)
}

type originPools struct {
	owner    *pgxpool.Pool
	business *pgxpool.Pool
}

func openOrigins(ctx context.Context, cfg *domainkit.Config) (originPools, error) {
	base := database.Config{URL: cfg.DatabaseURL, ApplicationName: "property-operations-owner", MaxConns: cfg.DBMaxConns, SearchPath: owner.Schema}
	personal, err := database.Open(ctx, base)
	if err != nil {
		return originPools{}, fmt.Errorf("open Owner origin pool: %w", err)
	}
	base.ApplicationName, base.SearchPath = "property-operations-business", business.Schema
	enterprise, err := database.Open(ctx, base)
	if err != nil {
		personal.Close()
		return originPools{}, fmt.Errorf("open Business origin pool: %w", err)
	}
	return originPools{owner: personal, business: enterprise}, nil
}

func (p originPools) close() {
	p.business.Close()
	p.owner.Close()
}

func originsEnabled(cfg *domainkit.Config) (bool, error) {
	if cfg.Loader == nil {
		return false, nil
	}
	enabled := cfg.Loader.Bool("PROPERTY_OPERATIONS_RUN_ORIGINS", false)
	return enabled, cfg.Loader.Err()
}

func bindOrigins(rt *domainkit.Runtime, a domainkit.App, worker bool, signIn ...API) (domainkit.App, error) {
	rt.AdditionalReadiness = []health.Check{{Name: "canonical_schema", Fn: checkSchema(rt.Pool, 16)}}
	enabled, err := originsEnabled(rt.Cfg)
	if err != nil {
		return domainkit.App{}, err
	}
	if !enabled {
		if !worker {
			apiReadiness(rt)
		}
		return a, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pools, err := openOrigins(ctx, rt.Cfg)
	if err != nil {
		return domainkit.App{}, err
	}
	rt.AdditionalReadiness = append(rt.AdditionalReadiness,
		health.Check{Name: "owner_schema", Fn: checkSchema(pools.owner, 45)},
		health.Check{Name: "business_schema", Fn: checkSchema(pools.business, 62)})
	a.Databases = []vitals.Source{{Database: "owner", Pool: pools.owner, Measures: ownerMeasures}, {Database: "business", Pool: pools.business, Measures: businessMeasures}}
	po := originLoader(rt.Cfg, "OWNER")
	bo := originLoader(rt.Cfg, "BUSINESS")
	if worker {
		if err := publicationRule(ctx, rt); err != nil {
			pools.close()
			return domainkit.App{}, err
		}
		ownerWorker, err := owner.NewWorker(ctx, pools.owner, po, rt.Log)
		if err != nil {
			pools.close()
			return domainkit.App{}, err
		}
		businessWorker, err := business.NewWorker(ctx, pools.business, bo, rt.Log)
		if err != nil {
			ownerWorker.Close()
			pools.close()
			return domainkit.App{}, err
		}
		if err = rt.EnableRecoveryFor(po, platform.IndividualOwnerService, pools.owner, onePerson{ownerWorker, pools.business, rt.Now}); err != nil {
			ownerWorker.Close()
			pools.close()
			return domainkit.App{}, err
		}
		if err = enableLinks(rt, po); err != nil {
			ownerWorker.Close()
			pools.close()
			return domainkit.App{}, err
		}
		a.Close = func() {
			ownerWorker.Close()
			pools.close()
		}
		a.WorkerLoops = []func(context.Context) error{ownerWorker.Run, businessWorker.Run}
		finishProfessionalPayments(rt, &a, ownerWorker, businessWorker)
		purchases, access, before := sweepPurchases(rt), sweepAccess(rt), a.Sweep
		a.Sweep = func(ctx context.Context) error {
			if before == nil {
				return errors.Join(purchases(ctx), access(ctx))
			}
			return errors.Join(before(ctx), purchases(ctx), access(ctx))
		}
		if a.SweepEvery == 0 {
			a.SweepEvery = 15 * time.Second
		}
		rt.AdditionalReadiness = append(rt.AdditionalReadiness,
			health.Check{Name: "owner_broker", Fn: ownerWorker.WorkerReady},
			health.Check{Name: "business_broker", Fn: businessWorker.Ready})
		return a, nil
	}
	ownerCase, err := loadCaseReader(po, platform.IndividualOwnerService)
	if err != nil {
		pools.close()
		return domainkit.App{}, err
	}
	businessCase, err := loadCaseReader(bo, platform.BusinessOperationsService)
	if err != nil {
		pools.close()
		return domainkit.App{}, err
	}
	personal, err := owner.NewAPI(ctx, pools.owner, po, rt.Log)
	if err != nil {
		pools.close()
		return domainkit.App{}, err
	}
	enterprise, err := business.NewAPI(ctx, pools.business, bo, rt.Log)
	if err != nil {
		personal.Close()
		pools.close()
		return domainkit.App{}, err
	}
	if err = rt.EnableRecoveryFor(po, platform.IndividualOwnerService, pools.owner, onePerson{personal, pools.business, rt.Now}); err != nil {
		personal.Close()
		pools.close()
		return domainkit.App{}, err
	}
	if err = enableLinks(rt, po); err != nil {
		personal.Close()
		pools.close()
		return domainkit.App{}, err
	}
	a.Close = func() {
		rt.Recovery.Drain()
		rt.Links.Drain()
		personal.Close()
		pools.close()
	}
	apiReadiness(rt)
	a.Oversight = append(a.Oversight, oversight.Source{Pool: pools.owner, Views: ownerViews}, oversight.Source{Pool: pools.business, Views: businessViews})
	projectsAPI, err := newCustomerProjects(rt, recordBuilt(personal, enterprise))
	if err != nil {
		a.Close()
		return domainkit.App{}, err
	}
	files, err := loadOriginFiles(po, bo)
	if err != nil {
		a.Close()
		return domainkit.App{}, err
	}
	mount := a.Raw
	a.Raw = func(r chi.Router) {
		mount(r)
		projectsAPI.mount(r)
		mountCustomerRelations(r, rt)
		mountCustomerAccess(r, rt, personal)
		mountCustomerDeals(r, rt)
		mountCustomerBills(r, rt, personal, enterprise)
		mountProfessionalWork(r, rt, personal, legacyview.Personal, authority.Owner)
		mountProfessionalWork(r, rt, enterprise, legacyview.Business, authority.Business)
		mountFeatureViews(r, rt, personal, enterprise)
		for _, api := range signIn {
			mountSignIn(r, rt, api, personal, enterprise)
			mountPropertyClaims(r, rt, api, personal, enterprise, files)
		}
		mountWorkspaceImport(r, rt, ownerCase, businessCase)
		mountProfessionals(r, personal, "/api/v1/owner"+professionalWork)
		mountProfessionals(r, enterprise, "/api/v1/business"+professionalWork)
		mountOrigin(r, personal, "/api/v1/owner", "/internal/v1/owner")
		mountOrigin(r, enterprise, "/api/v1/business", "/api/v1/business-operations", "/internal/v1/business-supply", "/webhooks/v1/business-channels")
		r.Get("/api/v1/owner/.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
			req := r.Clone(r.Context())
			req.URL.Path, req.URL.RawPath = "/.well-known/jwks.json", ""
			serveOrigin(personal, w, req)
		})
	}
	return a, nil
}

func mountOrigin(r chi.Router, h http.Handler, prefixes ...string) {
	for _, prefix := range prefixes {
		forward := func(w http.ResponseWriter, r *http.Request) {
			serveOrigin(h, w, r)
		}
		r.HandleFunc(prefix, forward)
		r.HandleFunc(prefix+"/*", forward)
	}
}

// A standalone origin router matches the untouched original path and installs
// its exact audience, caller and actor checks.
func serveOrigin(h http.Handler, w http.ResponseWriter, r *http.Request) {
	h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, chi.NewRouteContext())))
}

func ConfigureWorker(rt *domainkit.Runtime) (domainkit.App, error) {
	var a domainkit.App
	if err := followPassports(rt, &a); err != nil {
		return a, err
	}
	return bindOrigins(rt, a, true)
}

func checkSchema(pool *pgxpool.Pool, minimum int64) func(context.Context) error {
	return func(ctx context.Context) error {
		var head int64
		if err := pool.QueryRow(ctx, "SELECT COALESCE(max(version_id),0) FROM goose_db_version WHERE is_applied").Scan(&head); err != nil {
			return err
		}
		if head < minimum {
			return fmt.Errorf("required migrations have not been applied")
		}
		return nil
	}
}

func apiReadiness(rt *domainkit.Runtime) {
	checks := []health.Check{{Name: "postgres", Fn: database.Ping(rt.Pool)}}
	rt.Health = health.New(string(rt.Cfg.Service), rt.Cfg.Environment, 2*time.Second, append(checks, rt.AdditionalReadiness...)...)
}
