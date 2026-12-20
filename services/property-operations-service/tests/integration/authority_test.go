package integration

import (
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestPropertyOperationsWorkspaceAndPropertyAuthority(t *testing.T) {
	f := newFixture(t)
	d := f.seedWorkspaces()
	actor := serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: d.person, ActorSessionID: d.session}
	path := app.Prefix + "/workspaces"
	f.request(http.MethodGet, path, nil, actor, 401)
	f.request(http.MethodGet, path, f.foreign, serviceauth.Delegation{}, 403)
	wrongDomain := actor
	wrongDomain.ActorDomain = platform.DomainIndividualOwner
	f.request(http.MethodGet, path, f.gateway, wrongDomain, 401)
	data := f.request(http.MethodGet, path, f.gateway, actor, 200)
	if rows, ok := data["items"].([]any); !ok || len(rows) != 2 {
		t.Fatalf("expected two member workspaces: %v", data)
	}
	f.request(http.MethodPost, path+"/"+d.other.String()+"/switch", f.gateway, actor, 404)
	tokens := f.request(http.MethodPost, path+"/"+d.personal.String()+"/switch", f.gateway, actor, 200)
	key := f.rt.Cfg.TokenKey
	verifier, err := auth.NewVerifier(auth.VerifierConfig{Issuers: []auth.TrustedIssuer{{
		Issuer: string(platform.PropertyOperationsService), Domain: platform.DomainPropertyOperations,
		Keys: jwt.NewStaticKeys().Add(string(platform.PropertyOperationsService), key.KID, key.PublicKey()),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, ok := tokens["access_token"].(string)
	if !ok {
		t.Fatal("missing scoped access token")
	}
	claims, err := verifier.Verify(t.Context(), raw)
	if err != nil || claims.ActorID != d.person || claims.SessionID != d.session || claims.OrganizationID != d.personal {
		t.Fatalf("incorrect scope binding: %v %v", claims, err)
	}
	f.request(http.MethodGet, app.Prefix+"/properties/"+d.property.String(), f.gateway, actor, 403)
	actor.OrganizationID = claims.OrganizationID
	f.request(http.MethodGet, app.Prefix+"/properties/"+d.property.String(), f.gateway, actor, 200)
	f.request(http.MethodGet, app.Prefix+"/properties/"+d.businessProperty.String(), f.gateway, actor, 404)
	f.exec("UPDATE property_operations.memberships SET state='REVOKED',version=version+1 WHERE workspace_id=$1 AND account_id=$2", d.personal, d.person)
	f.request(http.MethodGet, app.Prefix+"/properties/"+d.property.String(), f.gateway, actor, 404)
	f.request(http.MethodPost, path+"/"+d.personal.String()+"/switch", f.gateway, actor, 404)
	f.exec("UPDATE property_operations.sessions SET revoked_at=now() WHERE id=$1", d.session)
	f.request(http.MethodGet, path, f.gateway, actor, 401)
}

func TestPropertyOperationsMigrationRoundTripAndPopulatedDownGuard(t *testing.T) {
	testkit.MigrationRoundTrip(t, migrations.FS)
	db := testkit.NewDatabase(t, migrations.FS)
	h, err := migrate.Open(db.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if _, err = db.Pool.Exec(t.Context(), "INSERT INTO property_operations.accounts(id,state) VALUES($1,'ACTIVE')", ids.New()); err != nil {
		t.Fatal(err)
	}
	if err = migrate.DownTo(t.Context(), h, migrations.FS, 0); err == nil {
		t.Fatal("populated canonical authority was allowed to downgrade")
	}
}

func TestScopedPropertyReadsUnderConcurrentRequests(t *testing.T) {
	f := newFixture(t)
	d := f.seedWorkspaces()
	session := serviceauth.Delegation{ActorDomain: platform.DomainPropertyOperations, ActorID: d.person,
		ActorSessionID: d.session, OrganizationID: d.personal}
	const requests = 100
	start := time.Now()
	var done sync.WaitGroup
	for i := 0; i < requests; i++ {
		property, status := d.property, http.StatusOK
		if i%2 != 0 {
			property, status = d.businessProperty, http.StatusNotFound
		}
		done.Go(func() {
			f.request(http.MethodGet, app.Prefix+"/properties/"+property.String(), f.gateway, session, status)
		})
	}
	done.Wait()
	t.Logf("%d simultaneous scoped HTTP reads completed in %s, split between granted and denied properties", requests, time.Since(start))
}
