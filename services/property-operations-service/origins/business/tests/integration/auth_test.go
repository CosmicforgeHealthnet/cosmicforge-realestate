package integration

import (
	"context"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"io/fs"
	"sync"
	"testing"
	"time"
)

func newBusinessAuth(t *testing.T, schemas ...fs.FS) (*businessauth.Service, *testkit.Database) {
	var schema fs.FS = migrations.FS
	if len(schemas) > 0 {
		schema = schemas[0]
	}
	db := originfixture.New(t, "po_business", schema)
	key := testkit.SigningKey(t, "business-auth-1")
	issuer, err := sharedauth.NewIssuer(sharedauth.IssuerConfig{Issuer: string(platform.BusinessOperationsService), Key: key})
	if err != nil {
		t.Fatal(err)
	}
	sealer, err := credentials.NewSealer("test-protection", []byte("01234567890123456789012345678901"), nil)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := sharedauth.NewVerifier(sharedauth.VerifierConfig{Issuers: []sharedauth.TrustedIssuer{{Issuer: string(platform.BusinessOperationsService), Domain: platform.DomainBusinessOperations, Keys: jwt.NewStaticKeys().Add(string(platform.BusinessOperationsService), key.KID, key.PublicKey())}}})
	if err != nil {
		t.Fatal(err)
	}
	service, err := businessauth.New(db.Pool, issuer, verifier, security.NewSecret("test-pepper-only-not-a-production-secret-123"), outbox.NewStore(db.Pool, "realestate"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	service.Sealer = sealer
	return service, db
}

func TestBusinessAccountsSessionRotationAndReuse(t *testing.T) {
	service, db := newBusinessAuth(t)
	ctx := context.Background()
	who := businessauth.Person{ID: ids.New(), Email: "owner@example.test", DisplayName: "Owner"}
	registered, err := service.CreateCompany(ctx, who, "Business Test", "register-one")
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := service.CreateCompany(ctx, who, "Business Test", "register-one")
	if err != nil || repeated != registered {
		t.Fatalf("registration retry: %+v %v", repeated, err)
	}
	if _, err := service.CreateCompany(ctx, who, "Different", "register-one"); err == nil {
		t.Fatal("conflicting retry accepted")
	}
	other := businessauth.Person{ID: ids.New(), Email: who.Email, DisplayName: "Somebody else"}
	if _, err := service.CreateCompany(ctx, other, "Business Test", "register-two"); err == nil {
		t.Fatal("another person took over the company account")
	}
	var state string
	if err := db.Pool.QueryRow(ctx, `SELECT state FROM organisations WHERE id=$1`, registered.OrganisationID).Scan(&state); err != nil || state != "DRAFT" {
		t.Fatalf("registration falsely verified: %s %v", state, err)
	}
	if _, err := service.Open(ctx, ids.New(), registered.OrganisationID, "test-client", nil); err == nil {
		t.Fatal("session opened for an unknown account")
	}
	if _, err := service.Open(ctx, registered.AccountID, ids.New(), "test-client", nil); err == nil {
		t.Fatal("session opened for somebody else's company")
	}
	logged, err := service.Open(ctx, registered.AccountID, registered.OrganisationID, "test-client", nil)
	if err != nil {
		t.Fatalf("login: %+v %v", logged, err)
	}
	if _, _, err := service.Authenticate(ctx, logged.AccessToken); err != nil {
		t.Fatal(err)
	}
	rotated, err := service.Refresh(ctx, logged.RefreshToken)
	if err != nil || rotated.RefreshToken == logged.RefreshToken {
		t.Fatalf("rotation: %v", err)
	}
	if _, err := service.Refresh(ctx, logged.RefreshToken); err == nil {
		t.Fatal("refresh reuse accepted")
	}
	if _, _, err := service.Authenticate(ctx, rotated.AccessToken); err == nil {
		t.Fatal("reuse did not invalidate family access")
	}
	var misuse int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM security_events WHERE event_type='REFRESH_TOKEN_REUSE'`).Scan(&misuse); err != nil || misuse != 1 {
		t.Fatalf("reuse audit: %d %v", misuse, err)
	}
	logged, err = service.Open(ctx, registered.AccountID, registered.OrganisationID, "test-client", nil)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var results [2]businessauth.Tokens
	var failures [2]error
	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], failures[i] = service.Refresh(ctx, logged.RefreshToken)
		}(i)
	}
	wg.Wait()
	success := 0
	for i := range results {
		if failures[i] == nil {
			success++
			if _, _, err := service.Authenticate(ctx, results[i].AccessToken); err == nil {
				t.Fatal("concurrent reuse did not revoke winning token")
			}
		}
	}
	if success != 1 {
		t.Fatalf("concurrent refresh winners=%d errors=%v", success, failures)
	}
	logged, err = service.Open(ctx, registered.AccountID, registered.OrganisationID, "test-client", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Revoke(ctx, registered.AccountID, logged.SessionID, false); err != nil {
		t.Fatal(err)
	}
	if _, _, err := service.Authenticate(ctx, logged.AccessToken); err == nil {
		t.Fatal("revoked session access accepted")
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE business_accounts SET status='DISABLED' WHERE id=$1`, registered.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Open(ctx, registered.AccountID, registered.OrganisationID, "test-client", nil); err == nil {
		t.Fatal("disabled account login accepted")
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE security_events SET event_type='TAMPERED'`); err == nil {
		t.Fatal("security history mutable")
	}
	if _, err := db.Pool.Exec(ctx, `DELETE FROM audit_events`); err == nil {
		t.Fatal("audit history mutable")
	}
}
