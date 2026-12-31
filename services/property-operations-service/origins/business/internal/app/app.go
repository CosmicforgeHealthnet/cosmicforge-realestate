// Package app composes the retained Business handlers. The parent owns the
// connection pool, process lifetime, observability and readiness endpoint.
package app

import (
	"context"
	"net/http"
	"time"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/config"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5/pgxpool"
)

type App struct {
	Pool   *pgxpool.Pool
	Outbox *outbox.Store
	Health *health.Handler
	Router http.Handler
	// Professionals builds the router of the company's work with
	// Professional Services, once the identity is enabled.
	Professionals func(prefix string) http.Handler
	// Accounts opens and closes the company sessions of canonical sign-in.
	Accounts *businessauth.Service
	// Invitations accepts a staff invitation for a signed-in person.
	Invitations func(ctx context.Context, token, client string, who businessauth.Person) (map[string]any, error)
	// May answers whether a member may do something at a property.
	May func(ctx context.Context, account, session, organisation ids.ID, capability string, property ids.ID) error
	// Bills shows customers what they owe the company and lets them pay.
	Bills Bills
}

// Bills are what customers owe a company.
type Bills interface {
	CustomerBill(ctx context.Context, customer ids.ID, kind string, id ids.ID) (businesshttp.CustomerBill, error)
	StartCustomerPayment(ctx context.Context, customer ids.ID, kind string, id ids.ID, in businesshttp.CustomerCheckout) (businesshttp.CustomerBill, error)
}

// Bind never creates or closes a second database. NewRouter is installed
// only after EnableIdentity validates the complete origin identity.
func Bind(ctx context.Context, pool *pgxpool.Pool, cfg *config.Config) (*App, error) {
	if err := config.ValidatePool(ctx, pool); err != nil {
		return nil, err
	}
	a := &App{Pool: pool, Outbox: outbox.NewStore(pool, cfg.SubjectPrefix)}
	a.Health = health.New(string(platform.BusinessOperationsService), cfg.Environment, 2*time.Second, health.Check{Name: "postgres", Fn: database.Ping(pool)})
	return a, nil
}
