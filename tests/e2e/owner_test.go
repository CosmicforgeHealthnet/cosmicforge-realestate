package e2e

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/auth"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// startOwnerPlatform runs individual-owner-service (api + worker) with the
// real notification-service and the real gateway. The gateway trusts owner
// access tokens only through the owner service's published JWKS. With
// producers, the real verification-service and media-document-service run
// too and the owner consumes their events from JetStream.
func startOwnerPlatform(t *testing.T, producers ...bool) *platformEnv {
	return startOwnerPlatformConfigured(t, nil, producers...)
}

func startOwnerPlatformConfigured(t *testing.T, overrides map[string]string, producers ...bool) *platformEnv {
	t.Helper()
	return startOwnerPlatformWith(t, overrides, len(producers) > 0 && producers[0], false)
}

// startOwnerPlatformWith optionally (withDomains, implies withProducers)
// also runs the real property-manager, artisan, professional-services and
// marketplace services (api + worker, own databases), routed by the gateway
// with their own user-token issuers, before the owner starts.
func startOwnerPlatformWith(t *testing.T, overrides map[string]string, withProducers, withDomains bool) *platformEnv {
	t.Helper()
	return startOwnerPlatformOpts(t, overrides, withProducers, withDomains, false)
}

// startOwnerPlatformWithPayment is the owner platform with domains plus the
// real payment-service (provider double for checkout and settlement): owners
// pay through payment-service, verification-service attests financial
// identities to it and property-manager-service reads allocations back.
func startOwnerPlatformWithPayment(t *testing.T) *platformEnv {
	t.Helper()
	return startOwnerPlatformOpts(t, nil, true, true, true)
}

func startOwnerPlatformOpts(t *testing.T, overrides map[string]string, withProducers, withDomains, withPayment bool) *platformEnv {
	t.Helper()
	return startOwnerPlatformWithRefunds(t, overrides, withProducers, withDomains, withPayment, false)
}

func startOwnerPlatformWithRefunds(t *testing.T, overrides map[string]string, withProducers, withDomains, withPayment, originalRefund bool) *platformEnv {
	t.Helper()
	consolidated := consolidatePropertyOperations()
	withProducers = withProducers || withDomains || withPayment || consolidated
	testkit.PostgresAdminURL(t)
	p := &platformEnv{t: t, internal: map[platform.Service]string{}, signers: map[platform.Service]*serviceauth.Signer{}}
	keys := map[platform.Service]key{}
	var registry []map[string]any
	services := []platform.Service{platform.APIGateway, platform.NotificationService, platform.IndividualOwnerService, platform.AdminService}
	if withProducers {
		// With domains enabled, Marketplace also runs its API and consumers.
		services = append(services, platform.VerificationService, platform.MediaDocumentService, platform.MarketplaceService, platform.PropertyManagerService)
	}
	domainServices := []platform.Service{platform.PropertyManagerService, platform.ArtisanService, platform.ProfessionalServicesService, platform.MarketplaceService}
	if withDomains {
		services = append(services, platform.ArtisanService, platform.ProfessionalServicesService)
	}
	if withPayment {
		services = append(services, platform.PaymentService)
	}
	if consolidated {
		services = append(services, platform.BusinessOperationsService, platform.PropertyOperationsService)
	}
	for _, s := range services {
		k := newKey(string(s) + "-e2e")
		keys[s] = k
		registry = append(registry, map[string]any{"service": s, "keys": []map[string]string{{"kid": k.kid, "public_key": security.EncodeEd25519PublicKey(k.priv.Public().(ed25519.PublicKey))}}})
		p.signers[s], _ = serviceauth.NewSigner(serviceauth.SignerConfig{Service: s, Key: k.signing()})
	}
	trusted, _ := json.Marshal(registry)
	p.nats = testkit.StartNATS(t)
	redisAddr := os.Getenv("CF_TEST_REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = miniredis.RunT(t).Addr()
	}
	base := func(s platform.Service) map[string]string {
		k := keys[s]
		m := map[string]string{"APP_ENV": "test", "LOG_LEVEL": "warn", "NATS_URL": p.nats.URL, "NATS_SUBJECT_PREFIX": "realestate",
			"SERVICE_AUTH_KEY_ID": k.kid, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(k.priv), "SERVICE_AUTH_TRUSTED_KEYS": string(trusted),
			"OUTBOX_POLL_INTERVAL": "100ms", "DISPATCH_POLL_INTERVAL": "100ms"}
		for k, v := range overrides {
			if k != pmCanonicalFixture && k != ownerDepositFixture && k != artisanCanonicalFixture {
				m[k] = v
			}
		}
		return m
	}
	dbs := map[platform.Service]string{}
	if consolidated {
		dsn := propertyOperationsTestDatabase(t)
		dbs[platform.PropertyOperationsService] = dsn
		ownerURL := originTestDatabase(t, dsn, "OWNER")
		pool, err := pgxpool.New(context.Background(), ownerURL)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		p.ownerDB = &testkit.Database{Name: platform.PropertyOperationsDatabase, URL: ownerURL, Pool: pool}
	}
	for _, s := range services[1:] {
		if consolidated && (propertyOrigin(s) != "" || s == platform.PropertyOperationsService) {
			continue
		}
		if s == platform.AdminService || !withDomains && (s == platform.MarketplaceService || s == platform.PropertyManagerService) {
			continue
		}
		db := testkit.NewDatabase(t, nil)
		dbs[s] = db.URL
		if s == platform.IndividualOwnerService {
			p.ownerDB = db
		}
		if s == platform.MediaDocumentService {
			p.mediaDB = db
		}
		if s == platform.MarketplaceService {
			p.marketDB = db
		}
		if s == platform.PropertyManagerService {
			p.pmDB = db
		}
		if s == platform.PaymentService {
			p.paymentDB = db
		}
	}
	t.Cleanup(p.stop)
	// The owner's address is reserved up front so services started before it
	// (property-manager-service sends it delegated commands) can be told.
	reserved := map[platform.Service]string{platform.IndividualOwnerService: freeAddr(t), platform.ArtisanService: freeAddr(t), platform.ProfessionalServicesService: freeAddr(t)}
	ownerKey := newKey("io-at-e2e")
	var businessKey, candidateKey key
	var sourceTrust []byte
	issuer := func(service platform.Service, k key) map[string]any {
		domain, _ := platform.DomainForService(service)
		return map[string]any{"issuer": service, "domain": domain, "keys": []map[string]string{
			{"kid": k.kid, "public_key": security.EncodeEd25519PublicKey(k.priv.Public().(ed25519.PublicKey))},
		}}
	}
	if consolidated {
		businessKey, candidateKey = newKey("business-users-owner-fixture"), newKey("po-users-owner-fixture")
		var err error
		sourceTrust, err = json.Marshal([]map[string]any{issuer(platform.IndividualOwnerService, ownerKey), issuer(platform.BusinessOperationsService, businessKey)})
		if err != nil {
			t.Fatal(err)
		}
	}
	launch := func(s platform.Service, extra ...string) {
		runtimeService := processService(s)
		p.run(string(runtimeService)+"-migrate", map[string]string{"DATABASE_URL": dbs[runtimeService]}, "up")
		apiAddr, workerAddr := freeAddr(t), freeAddr(t)
		if r, ok := reserved[s]; ok {
			apiAddr = r
		}
		p.internal[s] = "http://" + apiAddr
		env := func(addr string) map[string]string {
			m := base(s)
			m["DATABASE_URL"], m["HTTP_ADDR"] = dbs[s], addr
			for i := 0; i < len(extra); i += 2 {
				m[extra[i]] = extra[i+1]
			}
			if runtimeService != s {
				host := base(runtimeService)
				host["DATABASE_URL"], host["HTTP_ADDR"] = dbs[runtimeService], addr
				host["USER_TOKEN_KEY_ID"], host["USER_TOKEN_PRIVATE_KEY"] = candidateKey.kid, security.EncodeEd25519Seed(candidateKey.priv)
				host["PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS"] = string(sourceTrust)
				host["PROPERTY_OPERATIONS_RUN_ORIGINS"] = "true"
				scopePropertyOrigin(host, "OWNER", m)
				business := base(platform.BusinessOperationsService)
				business["BUSINESS_ACCESS_KEY_ID"], business["BUSINESS_ACCESS_PRIVATE_KEY"] = businessKey.kid, security.EncodeEd25519Seed(businessKey.priv)
				business["BUSINESS_MFA_KEY_ID"], business["BUSINESS_MFA_KEY"] = "mfa-owner-fixture", base64.StdEncoding.EncodeToString(make([]byte, 32))
				business["BUSINESS_CODE_PEPPER"] = strings.Repeat("business-owner-fixture", 2)
				for env, peer := range map[string]platform.Service{
					"NOTIFICATION_SERVICE_URL": platform.NotificationService,
					"VERIFICATION_SERVICE_URL": platform.VerificationService,
					"MEDIA_SERVICE_URL":        platform.MediaDocumentService,
				} {
					business[env] = p.internal[peer]
				}
				scopePropertyOrigin(host, "BUSINESS", business)
				return host
			}
			return m
		}
		p.start(string(runtimeService)+" api", string(runtimeService)+"-api", env(apiAddr))
		p.start(string(runtimeService)+" worker", string(runtimeService)+"-worker", env(workerAddr))
		waitReady(t, "http://"+apiAddr)
		if s == platform.IndividualOwnerService {
			if err := checkListener(p.internal[s], runtimeService); err != nil {
				t.Fatal(err)
			}
		}
		waitReady(t, "http://"+workerAddr)
	}
	p.captureFile = filepath.Join(t.TempDir(), "notifications.jsonl")
	if runtime.GOOS == "windows" {
		p.smtp = startSMTPCapture(t)
		host, port, _ := net.SplitHostPort(p.smtp.addr)
		launch(platform.NotificationService, "NOTIFY_EMAIL_PROVIDER", "smtp", "SMTP_HOST", host, "SMTP_PORT", port, "SMTP_FROM", "test@cosmicforge.example", "SMTP_REQUIRE_TLS", "false")
	} else {
		launch(platform.NotificationService, "NOTIFY_DEV_CAPTURE_FILE", p.captureFile)
	}
	var producerEnv []string
	gatewayUpstreams := map[string]string{}
	if withProducers {
		s3 := s3mem.New()
		_ = s3.CreateBucket("cf-media")
		s3srv := httptest.NewServer(gofakes3.New(s3).Server())
		t.Cleanup(s3srv.Close)
		launch(platform.MediaDocumentService, "STORAGE_ENDPOINT", s3srv.URL, "STORAGE_REGION", "us-east-1", "STORAGE_BUCKET", "cf-media",
			"STORAGE_PATH_STYLE", "true", "STORAGE_ACCESS_KEY_ID", "e2e-access", "STORAGE_SECRET_ACCESS_KEY", "e2e-secret",
			"MEDIA_SCANNER", "dev", "SCAN_POLL_INTERVAL", "100ms")
		var verificationPayment []string
		if withPayment {
			p.paystack, p.providerAccount = newPaystackDouble(t), ids.New()
			providerConfig := fmt.Sprintf(`[{"provider_account_id":"%s","pool_id":"%s","provider":"paystack","legal_entity":"cosmicforge-ng","merchant_ref":"%d","mode":"test","countries":["NG"],"currencies":["NGN"],"categories":["MANAGER_FEE","RENT","MAINTENANCE","SHORT_LET"],"capabilities":["COLLECTION"],"approved":true,"operational":true,"min_minor":100,"max_minor":100000000000,"priority":0,"available_liquidity_minor":0,"policy_version":"e2e-v1","credentials_ref":"PAYSTACK_E2E_SECRET","approval_ref":"e2e-provider-approval"}]`, p.providerAccount, ids.New(), p.paystack.merchant)
			if consolidated && overrides[ownerDepositFixture] == "1" {
				providerConfig = strings.Replace(providerConfig, `"SHORT_LET"`, `"SHORT_LET","RESIDENTIAL_DEPOSIT"`, 1)
			}
			if originalRefund {
				providerConfig = originalInstrumentRefundConfig(p.paystack, providerConfig, "test-only-owner")
			}
			launch(platform.PaymentService, "PAYSTACK_BASE_URL", p.paystack.server.URL, "PAYSTACK_E2E_SECRET", "sk_test_cross_e2e",
				"PAYMENT_PROVIDER_CONFIG", providerConfig)
			verificationPayment = []string{"PAYMENT_SERVICE_URL", p.internal[platform.PaymentService]}
			producerEnv = append(producerEnv, "PAYMENT_WALLET_SERVICE_URL", p.internal[platform.PaymentService], "PAYMENT_LEGAL_ENTITY", "cosmicforge-ng")
			gatewayUpstreams["GATEWAY_UPSTREAM_PAYMENT_SERVICE_URL"] = p.internal[platform.PaymentService]
			gatewayUpstreams["GATEWAY_WEBHOOK_ROUTES"] = "paystack=payment-service"
		}
		launch(platform.VerificationService, append([]string{"MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService],
			"SANDBOX_KYC_CALLBACK_SECRET", "e2e-sandbox-secret", "PROVIDER_POLL_INTERVAL", "200ms"}, verificationPayment...)...)
		producerEnv = append(producerEnv, "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService], "MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService],
			"DOMAIN_WORKER_INTERVAL", "1s")
		gatewayUpstreams["GATEWAY_UPSTREAM_MEDIA_DOCUMENT_SERVICE_URL"] = p.internal[platform.MediaDocumentService]
	}
	var domainIssuers []map[string]any
	if withDomains {
		// Producers start first: their streams exist when the owner worker
		// attaches its consumers, and they wait for the owner stream.
		for _, s := range domainServices {
			d, _ := platform.DomainForService(s)
			k := newKey(string(d) + "-users-e2e")
			domainIssuers = append(domainIssuers, issuer(s, k))
			extra := []string{"USER_TOKEN_KEY_ID", k.kid, "USER_TOKEN_PRIVATE_KEY", security.EncodeEd25519Seed(k.priv)}
			if s == platform.ArtisanService {
				extra = append(extra, "INDIVIDUAL_OWNER_SERVICE_URL", "http://"+reserved[platform.IndividualOwnerService])
				if consolidated && overrides[artisanCanonicalFixture] == "1" {
					extra = append(extra, "PROPERTY_OPERATIONS_SERVICE_URL", "http://"+reserved[platform.IndividualOwnerService])
				}
			}
			if s == platform.PropertyManagerService {
				// Passwordless sign-in codes go through the real notification-service;
				// delegated commands go to the real owner service.
				extra = append(extra, "NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService],
					"INDIVIDUAL_OWNER_SERVICE_URL", "http://"+reserved[platform.IndividualOwnerService], "PM_SWEEP_INTERVAL", "1s")
				if consolidated && overrides[pmCanonicalFixture] == "1" {
					extra = append(extra, "PROPERTY_OPERATIONS_SERVICE_URL", "http://"+reserved[platform.IndividualOwnerService])
				}
				if v := p.internal[platform.VerificationService]; v != "" {
					extra = append(extra, "VERIFICATION_SERVICE_URL", v)
				}
				// Provider directories (PM-08 discovery).
				if withDomains {
					extra = append(extra, "ARTISAN_SERVICE_URL", "http://"+reserved[platform.ArtisanService], "PROFESSIONAL_SERVICES_SERVICE_URL", "http://"+reserved[platform.ProfessionalServicesService])
				}
				// Evidence references are checked with the real media-document-service.
				if v := p.internal[platform.MediaDocumentService]; v != "" {
					extra = append(extra, "MEDIA_SERVICE_URL", v)
				}
				// Manager earnings live at the real payment-service.
				if v := p.internal[platform.PaymentService]; v != "" {
					extra = append(extra, "PAYMENT_SERVICE_URL", v, "PAYMENT_LEGAL_ENTITY", "cosmicforge-ng")
				}
			}
			if s == platform.ArtisanService || s == platform.ProfessionalServicesService {
				// Trade and professional credentials are decided by Verification.
				if v := p.internal[platform.VerificationService]; v != "" {
					extra = append(extra, "VERIFICATION_SERVICE_URL", v)
				}
				// Both domains verify the original uploader at Media.
				if v := p.internal[platform.MediaDocumentService]; v != "" {
					extra = append(extra, "MEDIA_SERVICE_URL", v)
				}
			}
			if consolidated && s == platform.MarketplaceService {
				extra = append(extra, "PROPERTY_OPERATIONS_SERVICE_URL", "http://"+reserved[platform.IndividualOwnerService])
			}
			launch(s, extra...)
			gatewayUpstreams["GATEWAY_UPSTREAM_"+strings.ToUpper(strings.ReplaceAll(string(s), "-", "_"))+"_URL"] = p.internal[s]
		}
	}
	if consolidated && withDomains {
		producerEnv = append(producerEnv, "PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService])
	}
	launch(platform.IndividualOwnerService, append([]string{
		"NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService],
		"OWNER_ACCESS_TOKEN_KEY_ID", ownerKey.kid, "OWNER_ACCESS_TOKEN_PRIVATE_KEY", security.EncodeEd25519Seed(ownerKey.priv),
		"OWNER_CODE_PEPPER", strings.Repeat("e2e-pepper-", 4), "OWNER_MFA_ENCRYPTION_KEY_ID", "mfa-e2e",
		"OWNER_MFA_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)), "CLOSURE_POLL_INTERVAL", "1s"}, append(producerEnv, managerEnv(p)...)...)...)

	ownerJWKS := "/.well-known/jwks.json"
	if consolidated {
		ownerJWKS = "/api/v1/owner" + ownerJWKS
		domainIssuers = append(domainIssuers,
			issuer(platform.BusinessOperationsService, businessKey),
			issuer(platform.PropertyOperationsService, candidateKey),
		)
	}
	issuers, _ := json.Marshal(append([]map[string]any{{"issuer": platform.IndividualOwnerService, "domain": platform.DomainIndividualOwner,
		"jwks_url": p.internal[platform.IndividualOwnerService] + ownerJWKS}}, domainIssuers...))
	gwAddr := freeAddr(t)
	p.gateway = "http://" + gwAddr
	gk := keys[platform.APIGateway]
	gwEnv := map[string]string{"APP_ENV": "test", "LOG_LEVEL": "warn", "HTTP_ADDR": gwAddr,
		"REDIS_ADDR": redisAddr, "GATEWAY_TRUSTED_ISSUERS": string(issuers),
		"SERVICE_AUTH_KEY_ID": gk.kid, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(gk.priv),
		"GATEWAY_UPSTREAM_INDIVIDUAL_OWNER_SERVICE_URL": p.internal[platform.IndividualOwnerService],
		"GATEWAY_UPSTREAM_NOTIFICATION_SERVICE_URL":     p.internal[platform.NotificationService]}
	if consolidated {
		delete(gwEnv, "GATEWAY_UPSTREAM_INDIVIDUAL_OWNER_SERVICE_URL")
		gwEnv["GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL"] = p.internal[platform.IndividualOwnerService]
		gwEnv["GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS"] = "true"
	}
	for k, v := range overrides {
		if k != ownerDepositFixture && k != artisanCanonicalFixture {
			gwEnv[k] = v
		}
	}
	for k, v := range gatewayUpstreams {
		gwEnv[k] = v
	}
	if withDomains {
		// The cross-service journey polls through the edge.
		gwEnv["GATEWAY_RATE_LIMIT_AUTH_SENSITIVE"], gwEnv["GATEWAY_RATE_LIMIT_PUBLIC"], gwEnv["GATEWAY_RATE_LIMIT_AUTHENTICATED"] = "1000/1m", "5000/1m", "5000/1m"
	}
	p.start("api-gateway", "api-gateway-api", gwEnv)
	waitReady(t, p.gateway)
	return p
}

// TestOwnerAccountJourneyThroughGateway is critical E2E scenario A/C (account
// part): register via the gateway, use the session, rotate tokens, detect
// reuse, admin restriction propagated as an event, logout — across real
// processes and the real notification-service contract.
func TestOwnerAccountJourneyThroughGateway(t *testing.T) {
	p := startOwnerPlatform(t)
	email := "e2e-" + ids.New().String()[24:] + "@example.com"
	r := send(t, "POST", p.gateway+"/api/v1/owner/auth/register", "", "", map[string]any{
		"email": email, "password": "correct horse battery", "display_name": "E2E Owner"}, "")
	if r.status != 201 {
		t.Fatalf("register: %d %s", r.status, r.body)
	}
	var reg struct {
		Account struct {
			AccountID ids.ID `json:"account_id"`
			Status    string `json:"status"`
		} `json:"account"`
		Tokens struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"tokens"`
		EmailVerification struct {
			DeliveryStatus string `json:"delivery_status"`
		} `json:"email_verification"`
	}
	r.data(t, &reg)
	// The real notification-service accepted the code (acceptance, not delivery).
	if reg.Account.Status != "PENDING_VERIFICATION" || reg.EmailVerification.DeliveryStatus != "ACCEPTED" {
		t.Fatalf("%s", r.body)
	}
	// The gateway verifies the owner token via JWKS; the owner service re-verifies.
	if r := p.asUser(reg.Tokens.AccessToken, "GET", "/api/v1/owner/me", nil, ""); r.status != 200 {
		t.Fatalf("me: %d %s", r.status, r.body)
	}
	// A token from an untrusted issuer never reaches the owner service.
	foreign, _ := auth.NewIssuer(auth.IssuerConfig{Issuer: string(platform.ArtisanService), Key: newKey("ar").signing()})
	ft, _, _ := foreign.Issue(auth.IssueRequest{Subject: reg.Account.AccountID, SessionID: ids.New()})
	if r := p.asUser(ft, "GET", "/api/v1/owner/me", nil, ""); r.status != 401 {
		t.Fatalf("foreign token: %d", r.status)
	}
	// Internal routes are not reachable through the edge.
	if r := p.asUser(reg.Tokens.AccessToken, "GET", "/internal/v1/owner/accounts/"+reg.Account.AccountID.String(), nil, ""); r.status != 404 {
		t.Fatalf("internal via edge: %d", r.status)
	}
	// Refresh rotation and reuse detection through the gateway.
	r = send(t, "POST", p.gateway+"/api/v1/owner/auth/refresh", "", "", map[string]any{"refresh_token": reg.Tokens.RefreshToken}, "")
	if r.status != 200 {
		t.Fatalf("refresh: %d %s", r.status, r.body)
	}
	if r := send(t, "POST", p.gateway+"/api/v1/owner/auth/refresh", "", "", map[string]any{"refresh_token": reg.Tokens.RefreshToken}, ""); r.status != 401 {
		t.Fatalf("reuse: %d", r.status)
	}
	if r := p.asUser(reg.Tokens.AccessToken, "GET", "/api/v1/owner/me", nil, ""); r.status != 401 {
		t.Fatalf("session must be revoked after reuse: %d", r.status)
	}
	// Sign in again.
	r = send(t, "POST", p.gateway+"/api/v1/owner/auth/login", "", "", map[string]any{"email": email, "password": "correct horse battery"}, "")
	if r.status != 200 {
		t.Fatalf("login: %d %s", r.status, r.body)
	}
	var login struct {
		Tokens struct {
			AccessToken string `json:"access_token"`
		} `json:"tokens"`
	}
	r.data(t, &login)

	// Logout ends the session immediately.
	if r := p.asUser(login.Tokens.AccessToken, "POST", "/api/v1/owner/auth/logout", nil, ""); r.status != 204 {
		t.Fatalf("logout: %d %s", r.status, r.body)
	}
	if r := p.asUser(login.Tokens.AccessToken, "GET", "/api/v1/owner/me", nil, ""); r.status != 401 {
		t.Fatalf("after logout: %d", r.status)
	}
	r = send(t, "POST", p.gateway+"/api/v1/owner/auth/login", "", "", map[string]any{"email": email, "password": "correct horse battery"}, "")
	r.data(t, &login)

	// Admin suspension (admin-service with an attributable admin actor) is
	// guarded by the account state machine (a PENDING_VERIFICATION account
	// cannot be RESTRICTED), revokes sessions and is published to JetStream
	// by the owner worker.
	nc, err := nats.Connect(p.nats.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, _ := jetstream.New(nc)
	tok, _ := p.signers[platform.AdminService].TokenFor(string(platform.IndividualOwnerService),
		serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()})
	accountPath := p.internal[platform.IndividualOwnerService] + "/internal/v1/owner/accounts/" + reg.Account.AccountID.String()
	if r := send(t, "POST", accountPath+"/restrict", tok, "", map[string]any{"reason_code": "FRAUD_REVIEW"}, "e2e-restrict-1"); r.status != 409 {
		t.Fatalf("restrict pending account: %d %s", r.status, r.body)
	}
	r = send(t, "POST", accountPath+"/suspend", tok, "", map[string]any{"reason_code": "FRAUD_REVIEW"}, "e2e-suspend-1")
	if r.status != 200 {
		t.Fatalf("suspend: %d %s", r.status, r.body)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var got string
	testkit.Eventually(t, 20*time.Second, func() bool {
		st, err := js.Stream(ctx, "REALESTATE_OWNER")
		if err != nil {
			return false
		}
		cons, err := st.OrderedConsumer(ctx, jetstream.OrderedConsumerConfig{FilterSubjects: []string{"realestate.owner.account.restricted.v1"}})
		if err != nil {
			return false
		}
		m, err := cons.Next(jetstream.FetchMaxWait(time.Second))
		if err != nil {
			return false
		}
		got = string(m.Data())
		return true
	}, "owner.account.restricted.v1 published")
	if !strings.Contains(got, reg.Account.AccountID.String()) || !strings.Contains(got, `"SUSPENDED"`) || strings.Contains(got, email) {
		t.Fatalf("event: %s", got)
	}
	if r := p.asUser(login.Tokens.AccessToken, "GET", "/api/v1/owner/me", nil, ""); r.status != 401 {
		t.Fatalf("suspended session still usable: %d %s", r.status, r.body)
	}
	if r := send(t, "POST", p.gateway+"/api/v1/owner/auth/login", "", "", map[string]any{"email": email, "password": "correct horse battery"}, ""); r.status != 403 {
		t.Fatalf("suspended login: %d %s", r.status, r.body)
	}
}

// managerEnv points the owner service at property-manager-service when it
// runs (manager discovery, quotes, appointments and agreements).
func managerEnv(p *platformEnv) []string {
	if u := p.internal[platform.PropertyManagerService]; u != "" {
		return []string{"PROPERTY_MANAGER_SERVICE_URL", u}
	}
	return nil
}
