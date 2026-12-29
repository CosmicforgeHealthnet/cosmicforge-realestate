package integration

import (
	"testing"
	"time"

	businessauth "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth/credentials"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5/pgxpool"
)

// earlierFactor records the second factor of a company sign-in as it was stored
// before people had one identity: protected material and hashed recovery codes.
func earlierFactor(t *testing.T, service *businessauth.Service, pool *pgxpool.Pool, account ids.ID, kind string, material []byte, recovery ...string) ids.ID {
	t.Helper()
	method := ids.New()
	cipher := service.Sealer.Seal(material, []byte(account.String()+":"+method.String()))
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO business_mfa_methods(id,account_id,kind,status,key_id,encrypted_secret,confirmed_at) VALUES($1,$2,$3,'ACTIVE',$4,$5,now())`, method, account, kind, service.Sealer.KeyID(), cipher)
	for _, code := range recovery {
		exec(`INSERT INTO business_mfa_recovery_codes(id,method_id,code_hash) VALUES($1,$2,$3)`, ids.New(), method,
			security.HMACSHA256Hex([]byte(service.Pepper.Reveal()), []byte("recovery:"+method.String()+"\x00"+credentials.NormalizeRecoveryCode(code))))
	}
	return method
}

func earlierCompany(t *testing.T, service *businessauth.Service, email string) businessauth.Registered {
	t.Helper()
	reg, err := service.CreateCompany(t.Context(), businessauth.Person{ID: ids.New(), Email: email, DisplayName: "MFA Owner"}, "MFA Test", "register-mfa")
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// Companies enrol no factor of their own any more. One that a company sign-in
// already had is still asked for before the account joins an identity, with
// every earlier protection.
func TestBusinessMFAProtectedEnrolmentRecoveryAndReplay(t *testing.T) {
	service, db := newBusinessAuth(t)
	ctx := t.Context()
	reg := earlierCompany(t, service, "mfa@example.test")
	if none, err := service.BeginFactor(ctx, reg.AccountID); err != nil || none != nil {
		t.Fatalf("factor asked for although there is none: %+v %v", none, err)
	}
	secret := []byte("01234567890123456789")
	recovery := []string{"aaaa-1111", "bbbb-2222", "cccc-3333"}
	method := earlierFactor(t, service, db.Pool, reg.AccountID, "TOTP", secret, recovery...)
	var stored []byte
	if err := db.Pool.QueryRow(ctx, `SELECT encrypted_secret FROM business_mfa_methods WHERE id=$1`, method).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) == string(secret) {
		t.Fatal("MFA seed stored as plaintext")
	}
	begin := func() *businessauth.FactorChallenge {
		t.Helper()
		c, err := service.BeginFactor(ctx, reg.AccountID)
		if err != nil || c == nil || c.Kind != "TOTP" || c.Queued || c.Token == "" {
			t.Fatalf("challenge: %+v %v", c, err)
		}
		return c
	}
	code := (credentials.TOTP{}).Code(secret, credentials.Step(service.Now()))
	first := begin()
	if account, err := service.CompleteFactor(ctx, first.Token, code, false); err != nil || account != reg.AccountID {
		t.Fatalf("factor: %s %v", account, err)
	}
	if _, err := service.CompleteFactor(ctx, first.Token, recovery[0], true); err == nil {
		t.Fatal("challenge reuse accepted")
	}
	second := begin()
	if _, err := service.CompleteFactor(ctx, second.Token, code, false); err == nil {
		t.Fatal("TOTP replay accepted")
	}
	if account, err := service.CompleteFactor(ctx, second.Token, recovery[0], true); err != nil || account != reg.AccountID {
		t.Fatalf("recovery code: %s %v", account, err)
	}
	third := begin()
	if _, err := service.CompleteFactor(ctx, third.Token, recovery[0], true); err == nil {
		t.Fatal("recovery code reused")
	}
	for i := 0; i < 4; i++ {
		if _, err := service.CompleteFactor(ctx, third.Token, "invalid-backup", true); err == nil {
			t.Fatal("invalid code accepted")
		}
	}
	if _, err := service.CompleteFactor(ctx, third.Token, recovery[1], true); err == nil {
		t.Fatal("exhausted challenge accepted")
	}
	var unused int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM business_mfa_recovery_codes WHERE method_id=$1 AND consumed_at IS NULL`, method).Scan(&unused); err != nil || unused != 2 {
		t.Fatalf("%d unused recovery codes: %v", unused, err)
	} // Joining an identity retires the factor and its secret.
	if _, err := service.OpenManaged(ctx, reg.AccountID, []ids.ID{reg.OrganisationID}, "mfa@example.test", time.Now().Add(-time.Second), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if none, err := service.BeginFactor(ctx, reg.AccountID); err != nil || none != nil {
		t.Fatalf("a retired factor is still asked for: %+v %v", none, err)
	}
	if err := db.Pool.QueryRow(ctx, `SELECT encrypted_secret FROM business_mfa_methods WHERE id=$1 AND status='REMOVED'`, method).Scan(&stored); err != nil || len(stored) != 0 {
		t.Fatalf("the retired secret was kept: %v", err)
	}
}
