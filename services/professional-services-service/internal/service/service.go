// Package service composes professional-services-service: the original
// practice routes and the modules of the full specification run on one
// router, one database and one account authority.
package service

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/accounts"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/assist"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/calendar"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/casework"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/commercial"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/contact"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/continuity"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/directory"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/enterprise"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/evidence"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/firmops"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/learning"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/operations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/quality"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/tenders"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/timeline"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/workspaces"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/oversight"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/totp"
)

// callers may use the internal API; every route also names its own callers.
var callers = []platform.Service{platform.ArtisanService, platform.BusinessOperationsService, platform.AdminService, platform.PropertyManagerService, platform.IndividualOwnerService,
	platform.PropertyOperationsService, platform.MarketplaceService, platform.VerificationService, platform.PaymentService}

// modules are the parts of the service; they share one database and router.
type modules struct {
	accounts    *accounts.Module
	workspaces  *workspaces.Module
	credentials *credentials.Module
	directory   *directory.Module
	engagements *engagements.Module
	calendar    *calendar.Module
	evidence    *evidence.Module
	reports     *reports.Module
	casework    *casework.Module
	firmops     *firmops.Module
	finance     *finance.Module
	tenders     *tenders.Module
	quality     *quality.Module
	contact     *contact.Module
	continuity  *continuity.Module
	passport    *passport.Module
	learning    *learning.Module
	enterprise  *enterprise.Module
	commercial  *commercial.Module
	assist      *assist.Module
}

func build(a *accounts.Module, loader *config.Loader) modules {
	m := modules{accounts: a, workspaces: &workspaces.Module{}, credentials: &credentials.Module{}, directory: &directory.Module{}, engagements: &engagements.Module{}}
	m.calendar = &calendar.Module{Engagements: m.engagements}
	m.credentials.Restricted = append(m.credentials.Restricted, directory.Withdrawn, m.engagements.Restricted)
	m.workspaces.Removed = append(m.workspaces.Removed, m.engagements.MemberRemoved)
	m.workspaces.Blockers = append(m.workspaces.Blockers, m.engagements.Blockers)
	if a != nil {
		a.Blockers = append(a.Blockers, m.engagements.Blockers)
	}
	m.evidence, m.reports = &evidence.Module{}, &reports.Module{}
	m.casework = &casework.Module{}
	m.reports.Snapshot = m.casework.Snapshot
	m.tenders = &tenders.Module{Engagements: m.engagements}
	m.firmops, m.finance = &firmops.Module{Calendar: m.calendar}, &finance.Module{}
	m.workspaces.Removed = append(m.workspaces.Removed, m.firmops.MemberRemoved)
	m.quality, m.contact = &quality.Module{Evidence: m.evidence}, contact.New(loader)
	m.workspaces.Blockers = append(m.workspaces.Blockers, m.finance.Blockers, m.quality.Blockers, m.evidence.Blockers, m.tenders.Blockers)
	if a != nil {
		a.Blockers = append(a.Blockers, m.finance.Blockers, m.quality.Blockers, m.evidence.Blockers, m.tenders.Blockers)
		m.quality.Limit = a.Limit
	}
	m.continuity = &continuity.Module{Removed: m.workspaces.MemberRemoved, Firm: m.workspaces.Open}
	if a != nil {
		a.Left, m.continuity.Account = m.workspaces.MemberRemoved, a.Open
	}
	m.engagements.Ended = append(m.engagements.Ended, m.calendar.Ended, m.evidence.Ended)
	m.engagements.Left = append(m.engagements.Left, m.evidence.Left)
	m.passport = &passport.Module{Reports: m.reports}
	m.reports.Ended = append(m.reports.Ended, passport.Ended)
	m.learning = &learning.Module{Engagements: m.engagements, Finance: m.finance}
	m.workspaces.Blockers = append(m.workspaces.Blockers, m.learning.Blockers)
	if a != nil {
		a.Blockers = append(a.Blockers, m.learning.Blockers)
	}
	m.enterprise = enterprise.New(loader)
	m.enterprise.Meter, m.commercial = commercial.Meter, &commercial.Module{Finance: m.finance}
	m.assist = &assist.Module{Meter: commercial.Meter}
	m.enterprise.Engagements, m.enterprise.Finance = m.engagements, m.finance
	m.workspaces.Blockers = append(m.workspaces.Blockers, m.enterprise.Blockers, commercial.Blockers)
	if a != nil {
		a.Blockers = append(a.Blockers, commercial.Blockers)
	}
	return m
}

func (m modules) routes() []core.Route {
	return slices.Concat(m.accounts.Routes(), m.workspaces.Routes(), m.credentials.Routes(), m.directory.Routes(), m.engagements.Routes(), m.calendar.Routes(), m.evidence.Routes(), m.reports.Routes(), m.casework.Routes(), m.firmops.Routes(), m.finance.Routes(), m.tenders.Routes(), m.quality.Routes(), m.contact.Routes(), m.continuity.Routes(), m.passport.Routes(), m.learning.Routes(), m.enterprise.Routes(), m.commercial.Routes(), m.assist.Routes(), timeline.Routes(), operations.Routes())
}

// Routes declares every module route for the contract inventory.
func Routes() []core.Route { return build(&accounts.Module{}, nil).routes() }

// Configure builds the application for the API and worker processes.
func Configure(rt *domainkit.Runtime) (domainkit.App, error) {
	legacy, err := usecases.Configure(rt)
	if err != nil {
		return domainkit.App{}, err
	}
	return Compose(rt, legacy)
}

func sealer(rt *domainkit.Runtime) *totp.Sealer {
	if rt.Cfg.Loader == nil {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(rt.Cfg.Loader.Secret("PROFESSIONAL_MFA_ENCRYPTION_KEY", false).Reveal())
	if err == nil {
		var s *totp.Sealer
		if s, err = totp.NewSealer(rt.Cfg.Loader.String("PROFESSIONAL_MFA_ENCRYPTION_KEY_ID", "mfa-1"), key); err == nil {
			return s
		}
	}
	rt.Log.Error("PROFESSIONAL_MFA_ENCRYPTION_KEY is missing or invalid; signing and approvals that need a second factor are disabled")
	return nil
}

// Compose adds the modules to the original application.
func Compose(rt *domainkit.Runtime, legacy domainkit.App) (domainkit.App, error) {
	e := core.NewEnv(rt)
	app := legacy
	rt.EnableRecovery(accounts.Recovered)
	rt.EnableAccountLinks("step_up_at", "a.email_verified_at IS NOT NULL")
	app.Oversight = []oversight.Source{{Pool: rt.Pool, Views: views}}
	mods := build(nil, rt.Cfg.Loader)
	system := func(f func(*core.C) error) func(context.Context) error {
		return func(ctx context.Context) error { return f(core.NewSystem(ctx, e, nil)) }
	}
	task := func(name string, f func(*core.C) error) operations.Task {
		return operations.Task{Name: name, Run: system(f)}
	}
	tasks := []operations.Task{
		{Name: "original", Run: legacy.Sweep},
		task("credentials", mods.credentials.Sweep),
		task("workspaces", mods.workspaces.Sweep),
		task("engagements", mods.engagements.Sweep),
		task("calendar", mods.calendar.Sweep),
		task("reports", mods.reports.Sweep),
		task("casework", mods.casework.Sweep),
		task("finance", mods.finance.Sweep),
		task("tenders", mods.tenders.Sweep),
		task("quality", mods.quality.Sweep),
		task("contact", mods.contact.Sweep),
		task("continuity", mods.continuity.Sweep),
		task("passport", mods.passport.Sweep),
		task("learning", mods.learning.Sweep),
		task("enterprise", mods.enterprise.Sweep),
		task("commercial", mods.commercial.Sweep),
		task("assist", mods.assist.Sweep),
		{Name: "legal_holds", Run: evidence.SyncHolds(e)}, {Name: "notices", Run: e.DeliverNotices}, {Name: "deliveries", Run: e.ReadDeliveries},
	}
	if rt.Accounts == nil { // worker: one process measures
		if _, err := operations.Register(rt.Pool); err != nil {
			return app, err
		}
	}
	if rt.Accounts != nil { // API process
		m, err := accounts.New(e, usecases.Role, sealer(rt))
		if err != nil {
			return app, err
		}
		rt.Accounts.ExternalRoutes = true
		mods = build(m, rt.Cfg.Loader)
		if rt.Cfg.Loader != nil {
			if mods.reports.Signer, err = reports.NewSigner(rt.Cfg.Loader.String("PROFESSIONAL_REPORT_SIGNING_KEY_ID", ""), rt.Cfg.Loader.String("PROFESSIONAL_REPORT_SIGNING_KEY", "")); err != nil {
				return app, err
			}
			mods.learning.Signer, mods.enterprise.Signer = mods.reports.Signer, mods.reports.Signer
		}
		e.ClientAuth, rt.BodyLimit = mods.enterprise.Authenticate, core.MaxImport
		routes := mods.routes()
		app.ActorMiddleware = m.Guard
		app.Public = func(r chi.Router) { core.Mount(e, r, routes, core.Public, core.Client) }
		app.Actor = func(r chi.Router) {
			r.Group(legacy.Actor)
			core.Mount(e, r, routes, core.Actor)
		}
		app.InternalCallers = callers
		app.Internal = func(r chi.Router) {
			r.Group(func(r chi.Router) {
				r.Use(serviceauth.RequireCaller(legacy.InternalCallers...))
				legacy.Internal(r)
			})
			core.Mount(e, r, routes, core.Internal)
		}
		ctx, stop := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			defer close(done)
			t := time.NewTicker(20 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
				// Codes are hashed with the API's token key, so the API resends them.
				if _, err := rt.Leased(ctx, "identity", m.Sweep); err != nil && !errors.Is(err, context.Canceled) {
					rt.Log.Warn("identity sweep failed", "error", err)
				}
				// Only the API holds the key that signs callbacks.
				if _, err := rt.Leased(ctx, "webhooks", system(mods.enterprise.Deliver)); err != nil && !errors.Is(err, context.Canceled) {
					rt.Log.Warn("webhook delivery failed", "error", err)
				}
			}
		}()
		app.Close = func() {
			stop()
			<-done
			m.Close()
			if legacy.Close != nil {
				legacy.Close()
			}
		}
	}
	app.Sweep = func(ctx context.Context) error { return operations.Run(ctx, rt.Pool, tasks) }
	return app, nil
}
