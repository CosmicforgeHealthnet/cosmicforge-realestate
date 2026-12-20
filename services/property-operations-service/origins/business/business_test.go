package business

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/app"
	origin "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/health"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOriginRejectsUnboundPool(t *testing.T) {
	if _, err := NewAPI(t.Context(), nil, config.FromMap(nil), slog.Default()); !errors.Is(err, origin.ErrDatabaseBoundary) {
		t.Fatalf("unbound API %v", err)
	}
	if _, err := NewWorker(t.Context(), nil, config.FromMap(map[string]string{"NATS_URL": "nats://invalid.test"}), slog.Default()); !errors.Is(err, origin.ErrDatabaseBoundary) {
		t.Fatalf("unbound worker %v", err)
	}
}

func TestOriginWorkerStopsSiblings(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stopped atomic.Int32
	wait := func(ctx context.Context) error { <-ctx.Done(); stopped.Add(1); return ctx.Err() }
	cause := errors.New("relay failed")
	got := supervise(ctx, cancel, wait, func(context.Context) error { return cause }, wait)
	if !errors.Is(got, cause) || stopped.Load() != 2 {
		t.Fatalf("stopped %d %v", stopped.Load(), got)
	}
}

func testIdentity(t *testing.T) (*config.Loader, *serviceauth.Signer) {
	t.Helper()
	gw := testkit.SigningKey(t, "gateway")
	service := testkit.SigningKey(t, "business-service")
	access := testkit.SigningKey(t, "business-account")
	registry, err := json.Marshal([]any{map[string]any{"service": platform.APIGateway, "keys": []any{map[string]any{"kid": gw.KID, "public_key": base64.RawURLEncoding.EncodeToString(gw.PublicKey())}}}})
	if err != nil {
		t.Fatal(err)
	}
	loader := config.FromMap(map[string]string{
		"APP_ENV": "test", "SERVICE_AUTH_KEY_ID": service.KID, "SERVICE_AUTH_PRIVATE_KEY": base64.StdEncoding.EncodeToString(service.PrivateKey.Seed()),
		"SERVICE_AUTH_TRUSTED_KEYS": string(registry), "BUSINESS_ACCESS_KEY_ID": access.KID, "BUSINESS_ACCESS_PRIVATE_KEY": base64.StdEncoding.EncodeToString(access.PrivateKey.Seed()),
		"BUSINESS_CODE_PEPPER": strings.Repeat("x", 40), "BUSINESS_MFA_KEY_ID": "test", "BUSINESS_MFA_KEY": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("y", 32))),
		"NOTIFICATION_SERVICE_URL": "http://notification.invalid", "VERIFICATION_SERVICE_URL": "http://verification.invalid",
	})
	signed, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: platform.APIGateway, Key: gw})
	if err != nil {
		t.Fatal(err)
	}
	return loader, signed
}

// Assemble the real routers with disposable keys and stop every request at
// authentication or input decoding. This fixture never opens a database or
// reaches a remote service. DB binding is checked separately.
func TestBusinessOriginAudienceAndAliases(t *testing.T) {
	loader, signed := testIdentity(t)
	pool := new(pgxpool.Pool)
	a := app.App{Pool: pool, Outbox: outbox.NewStore(pool, "realestate"), Health: health.New(string(platform.BusinessOperationsService), "test", time.Second)}
	if err := a.EnableIdentity(loader); err != nil {
		t.Fatal(err)
	}
	check := func(method, path, header string, receiver platform.Service, want int) {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader("{"))
		r.Header.Set("Content-Type", "application/json")
		if receiver != "" {
			token, err := signed.Token(t.Context(), string(receiver))
			if err != nil {
				t.Fatal(err)
			}
			r.Header.Set(header, "Bearer "+token)
		}
		w := httptest.NewRecorder()
		a.Router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s got %d want %d %s", path, receiver, w.Code, want, w.Body.String())
		}
	}
	for _, base := range []string{"/api/v1/business", "/api/v1/business-operations"} {
		path := base + "/auth/login"
		check("POST", path, serviceauth.HeaderServiceAuthorization, "", 401)
		check("POST", path, serviceauth.HeaderServiceAuthorization, platform.IndividualOwnerService, 401)
		check("POST", path, serviceauth.HeaderServiceAuthorization, platform.BusinessOperationsService, 400)
	}
	check("GET", "/internal/v1/business-supply/manager-authorizations/any", serviceauth.HeaderAuthorization, platform.BusinessOperationsService, 403)
	check("POST", "/api/v1/owner/auth/login", serviceauth.HeaderServiceAuthorization, platform.BusinessOperationsService, 404)
}

func TestOriginWorkerCancellationRequiresParentShutdown(t *testing.T) {
	for _, external := range []bool{false, true} {
		for _, failure := range []error{nil, context.Canceled} {
			ctx, cancel := context.WithCancel(t.Context())
			if external {
				cancel()
			}
			err := supervise(ctx, cancel, func(context.Context) error { return failure })
			cancel()
			if external != (err == nil) || errors.Is(err, context.Canceled) {
				t.Fatalf("parent stopping=%t loop=%v got %v", external, failure, err)
			}
		}
	}
}
