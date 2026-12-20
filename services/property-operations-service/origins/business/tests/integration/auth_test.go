package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/originfixture"
	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	sharedauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/passwords"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"io/fs"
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
	hasher, err := passwords.NewHasher(passwords.Params{MemoryKiB: 8 * 1024, Iterations: 1, Parallelism: 1, SaltLength: 16, KeyLength: 32}, 2)
	if err != nil {
		t.Fatal(err)
	}
	service, err := businessauth.New(db.Pool, issuer, verifier, hasher, security.NewSecret("test-pepper-only-not-a-production-secret-123"), outbox.NewStore(db.Pool, "realestate"), time.Now)
	if err != nil {
		t.Fatal(err)
	}
	service.Sealer = sealer
	return service, db
}
