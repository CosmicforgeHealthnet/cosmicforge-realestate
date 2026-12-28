package integration

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

// PS-25: people outside the origin see the passport through a grant only,
// and Admin alone sets the publication policy.
func TestPS25SharedPassportAndPolicyAuthority(t *testing.T) {
	f := newFixture(t, func(rt *domainkit.Runtime) domainkit.App {
		a, err := app.Configure(rt)
		if err != nil {
			t.Fatal(err)
		}
		return a
	})
	const base = "/internal/v1/property-operations/passports"
	send := func(as platform.Service, who serviceauth.Delegation, method, path string, body any, want int) json.RawMessage {
		t.Helper()
		client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: f.server.URL, Audience: string(platform.PropertyOperationsService), Tokens: delegated{f.signers[as], who}, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		var out struct {
			Data json.RawMessage `json:"data"`
		}
		err = client.Do(t.Context(), httpx.Request{Method: method, Path: base + path, Body: body, IdempotencyKey: ids.New().String()}, &out)
		status := http.StatusOK
		if err != nil {
			var remote *httpx.RemoteError
			if !errors.As(err, &remote) {
				t.Fatal(err)
			}
			status = remote.Status
		}
		if status != want {
			t.Fatalf("%s %s %d, want %d: %v", method, path, status, want, err)
		}
		return out.Data
	}
	now := time.Now().UTC()
	policy := map[string]any{"source_domain": "individual-owner", "category": "SALE", "requirements": []map[string]any{{"code": "TITLE", "any_of": []string{"TITLE_REPORT"}, "max_age_days": 180}},
		"effective_from": now.Add(time.Hour), "applies_to_live_from": now.Add(30 * 24 * time.Hour), "reason": "Sales need a title search", "decision_reference": "ADMIN-1"}
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	send(platform.MarketplaceService, admin, "POST", "/policies", policy, 403)
	send(platform.AdminService, serviceauth.Delegation{}, "POST", "/policies", policy, 403)
	send(platform.AdminService, admin, "POST", "/policies", policy, 200)
	send(platform.AdminService, admin, "POST", "/policies", policy, 409)
	policy["decision_reference"], policy["applies_to_live_from"] = "ADMIN-2", nil
	send(platform.AdminService, admin, "POST", "/policies", policy, 400)
	send(platform.AdminService, admin, "GET", "/policies", nil, 200)
	if _, err := f.rt.Pool.Exec(t.Context(), `UPDATE property_operations.passport_policies SET category='*'`); err == nil {
		t.Fatal("a policy version was changed")
	}

	buyer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	home := passport.Holder{Property: passport.Property{Source: platform.DomainIndividualOwner, ID: ids.New()}, Actor: ids.New()}
	var g passport.Grant
	if err := database.WithTx(t.Context(), f.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		g, err = passport.Share(ctx, tx, home, passport.ShareInput{GranteeDomain: "marketplace", GranteeID: buyer.ActorID, Purpose: "Due diligence", ExpiresAt: now.Add(time.Hour)}, now)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// This database has no origin schema, so the property itself is unknown;
	// the guard before it is what is tested here. The hosted service runs the
	// whole path in tests/e2e.
	send(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}, "GET", "/shared/"+g.ID.String(), nil, 404)
	send(platform.PropertyManagerService, serviceauth.Delegation{ActorDomain: platform.DomainPropertyManager, ActorID: buyer.ActorID}, "GET", "/shared/"+g.ID.String(), nil, 404)
	send(platform.APIGateway, buyer, "GET", "/shared/"+g.ID.String(), nil, 403)
	send(platform.MarketplaceService, buyer, "GET", "/public/individual-owner/"+home.ID.String(), nil, 404)
	open := func(at time.Time) error {
		return database.WithTx(t.Context(), f.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			_, err := passport.Open(ctx, tx, g.ID, platform.DomainMarketplace, buyer.ActorID, nil, at)
			return err
		})
	}
	if err := open(now); err != nil {
		t.Fatal(err)
	}
	if open(now.Add(2*time.Hour)) == nil {
		t.Fatal("an expired grant still opens the passport")
	}
	var reads int
	if err := f.rt.Pool.QueryRow(t.Context(), `SELECT count(*) FROM property_operations.passport_reads WHERE grant_id=$1`, g.ID).Scan(&reads); err != nil || reads != 1 {
		t.Fatalf("reads %d %v", reads, err)
	}
}

// delegated signs calls for one named person.
type delegated struct {
	signer *serviceauth.Signer
	who    serviceauth.Delegation
}

func (d delegated) Token(_ context.Context, audience string) (string, error) {
	return d.signer.TokenFor(audience, d.who)
}
