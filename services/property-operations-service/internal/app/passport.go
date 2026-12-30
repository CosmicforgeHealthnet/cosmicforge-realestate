package app

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

const passports = "/internal/v1/property-operations/passports"

// professionals is the client of Professional Services, or nil.
func professionals(rt *domainkit.Runtime) (*httpx.Client, error) {
	if rt.Cfg.Loader == nil {
		return nil, nil
	}
	url := rt.Cfg.Loader.String("PROFESSIONAL_SERVICES_SERVICE_URL", "")
	if url == "" || rt.Cfg.Identity == nil {
		return nil, rt.Cfg.Loader.Err()
	}
	return httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.ProfessionalServicesService), Tokens: rt.Cfg.Identity.Signer, Timeout: 8 * time.Second, MaxAttempts: 3, MaxResponseBytes: 8 << 20})
}

// mountPassports serves the passport to people outside the origin that
// holds the property, and takes publication policies from Admin.
func mountPassports(r chi.Router, rt *domainkit.Runtime, client *httpx.Client) {
	outside := serviceauth.RequireCaller(platform.MarketplaceService, platform.ProfessionalServicesService, platform.PropertyManagerService)
	admin := serviceauth.RequireCaller(platform.AdminService)
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), httpx.MaxBody(domainkit.MaxBody))
		r.With(outside).Get(passports+"/public/{source}/{property_id}", func(w http.ResponseWriter, r *http.Request) {
			id, err := ids.ParseV7(chi.URLParam(r, "property_id"))
			if err != nil {
				domainkit.Fail(w, r, apperrors.InvalidRequest("A property UUID is required."))
				return
			}
			v, err := passport.Read(r.Context(), rt.Pool, passport.Property{Source: platform.Domain(chi.URLParam(r, "source")), ID: id}, "PUBLIC", rt.Now())
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			domainkit.Data(w, http.StatusOK, v)
		})
		shared := func(component bool) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "private, no-store")
				p, _ := serviceauth.PrincipalFrom(r.Context())
				domain, _ := platform.DomainForService(p.Service)
				id, err := ids.ParseV7(chi.URLParam(r, "grant_id"))
				if err != nil || p.Delegation.ActorDomain != domain || p.Delegation.ActorID.IsZero() {
					domainkit.Fail(w, r, apperrors.NotFound("PASSPORT_GRANT_NOT_FOUND", "This access ended or was never given."))
					return
				}
				var file *ids.ID
				if component {
					c, err := ids.ParseV7(chi.URLParam(r, "component_id"))
					if err != nil {
						domainkit.Fail(w, r, apperrors.InvalidRequest("A component UUID is required."))
						return
					}
					file = &c
				}
				var g passport.Grant
				var v passport.View
				err = database.WithTx(r.Context(), rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
					var err error
					if g, err = passport.Open(ctx, tx, id, domain, p.Delegation.ActorID, file, rt.Now()); err != nil || component {
						return err
					}
					v, err = passport.Read(ctx, tx, g.Holder().Property, "BUYER", rt.Now())
					return err
				})
				if err != nil {
					domainkit.Fail(w, r, err)
					return
				}
				if !component {
					domainkit.Data(w, http.StatusOK, map[string]any{"grant": g, "passport": v})
					return
				}
				report, err := passport.Report(r.Context(), client, g.Holder(), *file, "BUYER", string(domain)+":"+p.Delegation.ActorID.String(), g.Purpose, "passport-read:"+ids.New().String())
				if err != nil {
					domainkit.Fail(w, r, err)
					return
				}
				domainkit.Data(w, http.StatusOK, report)
			}
		}
		r.With(outside).Get(passports+"/shared/{grant_id}", shared(false))
		r.With(outside).Get(passports+"/shared/{grant_id}/components/{component_id}/report", shared(true))
		mountDesk(r, rt)
		r.With(admin).Get(passports+"/policies", func(w http.ResponseWriter, r *http.Request) {
			list, err := passport.Policies(r.Context(), rt.Pool)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			domainkit.Data(w, http.StatusOK, map[string]any{"items": append([]passport.Policy{}, list...)})
		})
		r.With(admin).Post(passports+"/policies", func(w http.ResponseWriter, r *http.Request) {
			var in passport.Policy
			p, _ := serviceauth.PrincipalFrom(r.Context())
			rt.Command(w, r, "passport.policy", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				if p.Delegation.ActorDomain != platform.DomainAdmin || p.Delegation.ActorID.IsZero() {
					return domainkit.Change{}, apperrors.PermissionDenied("Name the administrator who decided.")
				}
				in.DecidedBy = p.Delegation.ActorID
				out, err := passport.SetPolicy(ctx, tx, in, rt.Now())
				return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "passport.policy_set", TargetType: "passport_policy", TargetID: out.ID, Changes: map[string]any{"source": out.Source, "category": out.Category, "version": out.Version, "decision_reference": out.DecisionReference}}}, err
			})
		})
	})
}

// followPassports keeps the standing of professional records current in the
// worker.
func followPassports(rt *domainkit.Runtime, a *domainkit.App) error {
	client, err := professionals(rt)
	if err != nil || client == nil {
		return err
	}
	a.Consumers = func(ctx context.Context, conn *jetstream.Conn) error {
		rt.ConsumeFrom(ctx, conn, "professional", platform.ProfessionalServicesService, passport.Durable, []string{passport.Changed}, passport.Handle)
		return nil
	}
	a.SweepEvery = 15 * time.Second
	a.Sweep = func(ctx context.Context) error { return passport.Reconcile(ctx, rt.Pool, client, 50) }
	return nil
}
