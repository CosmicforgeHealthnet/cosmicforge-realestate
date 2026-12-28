package business

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// What canonical sign-in may do with company accounts. The person was already
// authenticated by their one identity; nothing here checks a credential except
// Factor, which proves an account that existed before that identity.

type (
	Person          = businessauth.Person
	Registered      = businessauth.Registered
	FactorChallenge = businessauth.FactorChallenge
)

func (a *API) CreateCompany(ctx context.Context, who Person, name, key string) (Registered, error) {
	return a.accounts.CreateCompany(ctx, who, name, key)
}

func (a *API) AcceptInvitation(ctx context.Context, token, client string, who Person) (map[string]any, error) {
	return a.invitations(ctx, token, client, who)
}

// Holder finds the active company account that has this address.
func (a *API) Holder(ctx context.Context, email string) (ids.ID, string, error) {
	return a.accounts.Holder(ctx, email)
}

// Created finds the active company account that was created for this person.
func (a *API) Created(ctx context.Context, person ids.ID) (ids.ID, error) {
	return a.accounts.Created(ctx, person)
}

func (a *API) BeginFactor(ctx context.Context, account ids.ID) (*FactorChallenge, error) {
	return a.accounts.BeginFactor(ctx, account)
}

func (a *API) CompleteFactor(ctx context.Context, token, code string, recovery bool) (ids.ID, error) {
	return a.accounts.CompleteFactor(ctx, token, code, recovery)
}

// OpenProven opens the session that records a proven account while it is linked.
func (a *API) OpenProven(ctx context.Context, account ids.ID, at time.Time) (ids.ID, error) {
	tokens, err := a.accounts.Open(ctx, account, ids.Nil, "Property Operations sign-in", &at)
	return tokens.SessionID, err
}

// OpenManaged opens a session for each company of a person whom canonical
// sign-in authenticated, and returns them by company.
func (a *API) OpenManaged(ctx context.Context, account ids.ID, companies []ids.ID, email string, at, expires time.Time) (map[ids.ID]ids.ID, error) {
	return a.accounts.OpenManaged(ctx, account, companies, email, at, expires)
}

// Contacted sends the account's notices to the person's new address.
func (a *API) Contacted(ctx context.Context, account ids.ID, email string) error {
	return a.accounts.Contacted(ctx, account, email)
}

// Recovered follows an identity check that gave a person their account back.
func Recovered(ctx context.Context, pool *pgxpool.Pool, account ids.ID, email string, now time.Time) error {
	return (&businessauth.Service{Pool: pool}).Recovered(ctx, account, email, now)
}

func (a *API) Confirmed(ctx context.Context, account ids.ID, sessions []ids.ID, at time.Time) error {
	return a.accounts.Confirmed(ctx, account, sessions, at)
}

func (a *API) Access(ctx context.Context, account, session ids.ID) (string, time.Time, error) {
	return a.accounts.Access(ctx, account, session)
}

func (a *API) CloseManaged(ctx context.Context, account ids.ID, sessions []ids.ID) error {
	return a.accounts.CloseManaged(ctx, account, sessions)
}
