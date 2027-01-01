package e2e

// Cross-service certification platform: every owning service runs as its own
// process(es) with its own PostgreSQL database, one NATS JetStream broker and
// the api-gateway. The only non-platform party is the external payment
// provider, represented by a loopback Paystack contract double (the Payment
// Service accepts http loopback provider URLs only in test mode). Nothing in
// this file imports service code.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha512"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// paystackDouble is the external payment provider (not a platform service):
// it initialises a hosted checkout, lets the test "pay" a reference, and
// answers verification and customer reads like the provider API.
type paystackDouble struct {
	mu           sync.Mutex
	vendorPayout *vendorTransferDouble
	refunds      map[string]testOriginalRefund
	merchant     int64
	charges      map[string]map[string]any
	settlements  []map[string]any
	settled      map[string][]string
	server       *httptest.Server
}

// legalReview is off for the journeys that are about something else. The
// journeys of the Marketplace assignment switch the rule on themselves and
// pass the review as an administrator (requireLegalReview).
const legalReview = "false"

func newPaystackDouble(t *testing.T) *paystackDouble {
	d := &paystackDouble{merchant: 424242, charges: map[string]map[string]any{}, settled: map[string][]string{}}
	d.server = httptest.NewServer(http.HandlerFunc(d.serve))
	t.Cleanup(d.server.Close)
	return d
}

func (d *paystackDouble) serve(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sk_test_") {
		w.WriteHeader(401)
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"status": true, "data": v}) }
	if d.vendorPayout != nil && d.vendorPayout.serve(r, d.merchant, reply) {
		return
	}
	if d.refunds != nil && d.serveOriginalRefund(w, r, reply) {
		return
	}
	switch {
	case r.Method == "POST" && r.URL.Path == "/transaction/initialize":
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		ref := in["reference"].(string)
		amount := int64(0)
		fmt.Sscan(fmt.Sprint(in["amount"]), &amount)
		md, _ := json.Marshal(in["metadata"])
		d.charges[ref] = map[string]any{"id": len(d.charges) + 1, "reference": ref, "status": "ongoing", "currency": in["currency"], "domain": "test", "amount": amount, "fees": 0, "metadata": string(md),
			"customer": map[string]any{"integration": d.merchant, "customer_code": "CUS_e2e"}}
		reply(map[string]any{"reference": ref, "authorization_url": "https://checkout.paystack.test/" + ref, "access_code": "ac_" + ref})
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/transaction/verify/"):
		c, ok := d.charges[strings.TrimPrefix(r.URL.Path, "/transaction/verify/")]
		if !ok {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"status": false})
			return
		}
		reply(c)
	case r.Method == "GET" && r.URL.Path == "/balance":
		var total int64
		for _, st := range d.settlements {
			total += st["total_amount"].(int64)
		}
		if d.vendorPayout != nil && d.vendorPayout.paid {
			total -= d.vendorPayout.amount
		}
		for _, refund := range d.refunds {
			if refund.Confirmed {
				total -= refund.Amount
			}
		}
		reply([]map[string]any{{"currency": "NGN", "balance": total}})
	case r.Method == "GET" && r.URL.Path == "/settlement":
		reply(d.settlements)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/settlement/") && strings.HasSuffix(r.URL.Path, "/transactions"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/settlement/"), "/transactions")
		out := []map[string]any{}
		if r.URL.Query().Get("page") == "1" {
			for _, ref := range d.settled[id] {
				out = append(out, d.charges[ref])
			}
		}
		reply(out)
	case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/customer/"):
		reply(map[string]any{"customer_code": "CUS_e2e", "email": "guest@example.com", "identified": true, "integration": d.merchant, "domain": "test"})
	default:
		w.WriteHeader(404)
		_ = json.NewEncoder(w).Encode(map[string]any{"status": false})
	}
}

// webhook delivers the provider's signed charge event through the gateway.
func (d *paystackDouble) webhook(t *testing.T, gateway string, account ids.ID, event, ref string) response {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"event": event, "data": map[string]any{"reference": ref}})
	mac := hmac.New(sha512.New, []byte("sk_test_cross_e2e"))
	mac.Write(body)
	req, _ := http.NewRequest("POST", gateway+"/webhooks/v1/paystack/"+account.String()+"/callbacks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Paystack-Signature", hex.EncodeToString(mac.Sum(nil)))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return response{status: res.StatusCode, body: raw}
}

// settle records a provider settlement containing the paid charge and
// returns its reference (what finance attests when confirming funding).
func (d *paystackDouble) settle(ref string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := d.charges[ref]
	id := len(d.settlements) + 9001
	at := time.Now().UTC().Add(-time.Minute)
	d.settlements = append(d.settlements, map[string]any{"id": id, "integration": d.merchant, "domain": "test", "total_amount": c["amount"], "total_fees": 0, "currency": c["currency"],
		"status": "success", "settlement_date": at})
	key := fmt.Sprint(id)
	d.settled[key] = append(d.settled[key], ref)
	return key
}

// pay marks the hosted checkout for an intent reference as paid.
func (d *paystackDouble) pay(ref, status string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	c, ok := d.charges[ref]
	if ok {
		c["status"] = status
	}
	return ok
}

// crossEnv is the running cross-service platform.
type crossEnv struct {
	*platformEnv
	keys        map[platform.Service]key
	userKeys    map[platform.Domain]key
	dbs         map[platform.Service]string
	businessDB  string
	paystack    *paystackDouble
	adminMFAKey []byte
	// providerAccount is the Payment provider account the double serves.
	providerAccount ids.ID
	env             map[platform.Service]map[string]string
	apiEnv          map[platform.Service]map[string]string
	// policyOps are the bootstrapped Admin finance-policy identities.
	policyOps *policyAdminSet
}

// business_operations_db is a fixed name (Business refuses any other).
func createNamedDatabase(t *testing.T, name string) string {
	t.Helper()
	admin := testkit.PostgresAdminURL(t)
	db, err := sql.Open("pgx", admin)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, err := sql.Open("pgx", admin)
		if err == nil {
			_, _ = c.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
			c.Close()
		}
	})
	u, _ := url.Parse(admin)
	u.Path = "/" + name
	return u.String()
}

func startCrossPlatform(t *testing.T) *crossEnv {
	t.Helper()
	return startCrossPlatformWithOwner(t, false)
}

// The Owner supply journey needs the same seller, pricing and financial
// review authorities as Marketplace, plus a separate paying principal.
func startCrossPlatformWithOwner(t *testing.T, withOwner bool) *crossEnv {
	t.Helper()
	return startCrossPlatformWithStorage(t, withOwner, "")
}

func startCrossPlatformWithStorage(t *testing.T, withOwner bool, browserOrigin string) *crossEnv {
	t.Helper()
	return startCrossPlatformWithDelivery(t, withOwner, browserOrigin, browserOrigin != "")
}

func startCrossPlatformWithDelivery(t *testing.T, withOwner bool, browserOrigin string, captureSMS bool) *crossEnv {
	t.Helper()
	testkit.PostgresAdminURL(t)
	consolidated := consolidatePropertyOperations()
	if consolidated {
		withOwner = true
	}
	p := &crossEnv{platformEnv: &platformEnv{t: t, internal: map[platform.Service]string{}, signers: map[platform.Service]*serviceauth.Signer{}},
		keys: map[platform.Service]key{}, userKeys: map[platform.Domain]key{}, dbs: map[platform.Service]string{}, env: map[platform.Service]map[string]string{}, apiEnv: map[platform.Service]map[string]string{}}
	services := []platform.Service{platform.APIGateway, platform.VerificationService, platform.MediaDocumentService, platform.NotificationService, platform.PaymentService,
		platform.BusinessOperationsService, platform.MarketplaceService, platform.PropertyManagerService, platform.ArtisanService, platform.ProfessionalServicesService, platform.AdminService}
	if withOwner {
		services = append(services, platform.IndividualOwnerService)
	}
	if consolidated {
		services = append(services, platform.PropertyOperationsService)
	}
	var registry []map[string]any
	for _, s := range services {
		k := newKey(string(s) + "-cross")
		p.keys[s] = k
		registry = append(registry, map[string]any{"service": s, "keys": []map[string]string{{"kid": k.kid, "public_key": security.EncodeEd25519PublicKey(k.priv.Public().(ed25519.PublicKey))}}})
		p.signers[s], _ = serviceauth.NewSigner(serviceauth.SignerConfig{Service: s, Key: k.signing()})
	}
	trusted, _ := json.Marshal(registry)
	var issuers []map[string]any
	issuerServices := []platform.Service{platform.BusinessOperationsService, platform.MarketplaceService, platform.PropertyManagerService, platform.ArtisanService, platform.ProfessionalServicesService, platform.AdminService}
	if withOwner {
		issuerServices = append(issuerServices, platform.IndividualOwnerService)
	}
	if consolidated {
		issuerServices = append(issuerServices, platform.PropertyOperationsService)
	}
	for _, s := range issuerServices {
		d, _ := platform.DomainForService(s)
		k := newKey(string(d) + "-users")
		p.userKeys[d] = k
		issuers = append(issuers, map[string]any{"issuer": s, "domain": d, "keys": []map[string]string{{"kid": k.kid, "public_key": security.EncodeEd25519PublicKey(k.priv.Public().(ed25519.PublicKey))}}})
	}
	issuersJSON, _ := json.Marshal(issuers)

	p.nats = testkit.StartNATS(t)
	redisAddr := os.Getenv("CF_TEST_REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = miniredis.RunT(t).Addr()
	}
	s3 := s3mem.New()
	_ = s3.CreateBucket("cf-media")
	storage := gofakes3.New(s3).Server()
	storage = allowBrowserUpload(storage, browserOrigin)
	s3srv := httptest.NewServer(storage)
	t.Cleanup(s3srv.Close)
	p.paystack = newPaystackDouble(t)
	p.providerAccount = ids.New()
	p.captureFile = filepath.Join(t.TempDir(), "notifications.jsonl")

	if consolidated {
		dsn := propertyOperationsTestDatabase(t)
		p.dbs[platform.PropertyOperationsService] = dsn
		for _, origin := range []platform.Service{platform.IndividualOwnerService, platform.BusinessOperationsService} {
			p.dbs[origin] = originTestDatabase(t, dsn, propertyOrigin(origin))
		}
		p.businessDB = p.dbs[platform.BusinessOperationsService]
	}
	for _, s := range services[1:] {
		if _, present := p.dbs[s]; present {
			continue
		}
		if s == platform.BusinessOperationsService {
			p.businessDB = createNamedDatabase(t, "business_operations_db")
			p.dbs[s] = p.businessDB
			continue
		}
		db := testkit.NewDatabase(t, nil)
		if p.dbs[s] = db.URL; s == platform.PaymentService {
			p.paymentDB = db
		}
	}
	t.Cleanup(p.stop)
	base := func(s platform.Service) map[string]string {
		k := p.keys[s]
		return map[string]string{"APP_ENV": "test", "LOG_LEVEL": "warn", "NATS_URL": p.nats.URL, "NATS_SUBJECT_PREFIX": "realestate",
			"SERVICE_AUTH_KEY_ID": k.kid, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(k.priv), "SERVICE_AUTH_TRUSTED_KEYS": string(trusted),
			"OUTBOX_POLL_INTERVAL": "100ms", "DISPATCH_POLL_INTERVAL": "100ms", "ACCOUNT_RECOVERY_WAIT": "10s", "DATABASE_URL": p.dbs[s],
			"DB_MAX_CONNS": cmp.Or(os.Getenv("CF_E2E_DB_MAX_CONNS"), "10"),
			// The longest lifetime the services accept: a journey may outlast
			// the default 15 minutes. The sign-in suites certify expiry.
			"USER_ACCESS_TOKEN_TTL": "60m", "OWNER_ACCESS_TOKEN_TTL": "60m"}
	}
	reserve := func() string { return freeAddr(t) }
	addrs := map[platform.Service][2]string{}
	for _, s := range services[1:] {
		addrs[s] = [2]string{reserve(), reserve()}
		p.internal[s] = "http://" + addrs[s][0]
	}
	if consolidated {
		for _, origin := range []platform.Service{platform.IndividualOwnerService, platform.BusinessOperationsService} {
			addrs[origin] = addrs[platform.PropertyOperationsService]
			p.internal[origin] = p.internal[platform.PropertyOperationsService]
		}
	}
	gwAddr := reserve()
	userTokens := func(s platform.Service) []string {
		d, _ := platform.DomainForService(s)
		k := p.userKeys[d]
		return []string{"USER_TOKEN_KEY_ID", k.kid, "USER_TOKEN_PRIVATE_KEY", security.EncodeEd25519Seed(k.priv), "BUSINESS_OPERATIONS_SERVICE_URL", p.internal[platform.BusinessOperationsService]}
	}
	bk := p.userKeys[platform.DomainBusinessOperations]
	p.adminMFAKey = make([]byte, 32)
	copy(p.adminMFAKey, "cross-e2e-admin-mfa-sealing-key!")
	extra := map[platform.Service][]string{
		platform.MediaDocumentService: {"STORAGE_ENDPOINT", s3srv.URL, "STORAGE_REGION", "us-east-1", "STORAGE_BUCKET", "cf-media", "STORAGE_PATH_STYLE", "true",
			"STORAGE_ACCESS_KEY_ID", "e2e-access", "STORAGE_SECRET_ACCESS_KEY", "e2e-secret", "MEDIA_SCANNER", "dev", "SCAN_POLL_INTERVAL", "100ms"},
		platform.VerificationService: {"MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService], "SANDBOX_KYC_CALLBACK_SECRET", "e2e-sandbox-secret", "OWNESTO_LOOKUP_KEY", strings.Repeat("e2e-lookup-", 4), "PROVIDER_POLL_INTERVAL", "200ms", "PAYMENT_SERVICE_URL", p.internal[platform.PaymentService]},
		platform.NotificationService: notificationCapture(p.platformEnv, captureSMS),
		platform.PaymentService: {"PAYSTACK_BASE_URL", p.paystack.server.URL, "PAYSTACK_E2E_SECRET", "sk_test_cross_e2e",
			"PAYMENT_PROVIDER_CONFIG", fmt.Sprintf(`[{"provider_account_id":"%s","pool_id":"%s","provider":"paystack","legal_entity":"cosmicforge-ng","merchant_ref":"%d","mode":"test","countries":["NG"],"currencies":["NGN"],"categories":["HOTEL","SHORT_LET","MANAGER_FEE","PROFESSIONAL_SERVICE"],"capabilities":["COLLECTION"],"approved":true,"operational":true,"min_minor":100,"max_minor":100000000,"priority":0,"available_liquidity_minor":0,"policy_version":"e2e-v1","credentials_ref":"PAYSTACK_E2E_SECRET","approval_ref":"e2e-provider-approval"}]`, p.providerAccount, ids.New(), p.paystack.merchant)},
		platform.BusinessOperationsService: {"BUSINESS_ACCESS_KEY_ID", bk.kid, "BUSINESS_ACCESS_PRIVATE_KEY", security.EncodeEd25519Seed(bk.priv), "BUSINESS_CODE_PEPPER", strings.Repeat("cross-e2e-pepper", 2),
			"BUSINESS_MFA_KEY_ID", "mfa-cross", "BUSINESS_MFA_KEY", base64.StdEncoding.EncodeToString([]byte("cross-e2e-business-mfa-key-32byt")),
			"VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService], "NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService],
			"PAYMENT_SERVICE_URL", p.internal[platform.PaymentService], "MARKETPLACE_SERVICE_URL", p.internal[platform.MarketplaceService], "MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService],
			"BUSINESS_INVITATION_ACCEPT_URL", "https://business.cosmicforge.test/invitations/accept", "PROPERTY_MANAGER_SERVICE_URL", p.internal[platform.PropertyManagerService],
			"PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService]},
		platform.MarketplaceService: append(userTokens(platform.MarketplaceService), "MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService], "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService], "NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService], "PAYMENT_SERVICE_URL", p.internal[platform.PaymentService], "PAYMENT_LEGAL_ENTITY", "cosmicforge-ng",
			"PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService]),
		platform.PropertyManagerService: append(userTokens(platform.PropertyManagerService), "PM_VISITOR_KEYS", security.RandomToken(32), "NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService],
			"ARTISAN_SERVICE_URL", p.internal[platform.ArtisanService], "PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService],
			"ADMIN_SERVICE_URL", p.internal[platform.AdminService], "PM_SWEEP_INTERVAL", "1s", "PM_INVITATION_ACCEPT_URL", "https://manager.cross.test/invitations/accept", "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService],
			"MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService], "PAYMENT_SERVICE_URL", p.internal[platform.PaymentService], "PAYMENT_LEGAL_ENTITY", "cosmicforge-ng"),
		platform.ArtisanService: append(userTokens(platform.ArtisanService), "NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService], "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService], "MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService]),
		platform.ProfessionalServicesService: append(userTokens(platform.ProfessionalServicesService), "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService],
			"NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService], "PAYMENT_SERVICE_URL", p.internal[platform.PaymentService], "MARKETPLACE_SERVICE_URL", p.internal[platform.MarketplaceService],
			"MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService], "PROFESSIONAL_MFA_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
			"PROFESSIONAL_REPORT_SIGNING_KEY_ID", "reports-cross", "PROFESSIONAL_REPORT_SIGNING_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)),
			"PROFESSIONAL_WEBHOOK_SECRET_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32))),
		platform.AdminService: append(userTokens(platform.AdminService), "NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService], "ADMIN_MFA_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(p.adminMFAKey), "ADMIN_MFA_ENCRYPTION_KEY_ID", "mfa-cross",
			// Test bootstrap of admin identities only (roles granted at
			// registration); every financial-policy action goes through the
			// Admin API with maker-checker and MFA.
			"BOOTSTRAP_ROLE_GRANTS", "supervisor@admin.cross=SUPERVISOR,reviewer@admin.cross=REVIEWER,policy-author@admin.cross=FINANCE_POLICY_AUTHOR,policy-approver@admin.cross=FINANCE_POLICY_APPROVER,policy-approver2@admin.cross=FINANCE_POLICY_APPROVER|FINANCE_POLICY_AUTHOR,platform1@admin.cross=PLATFORM_ADMIN,platform2@admin.cross=PLATFORM_ADMIN,fraud1@admin.cross=FRAUD_ANALYST,fraud2@admin.cross=FRAUD_ANALYST,fraud3@admin.cross=FRAUD_ANALYST,support@admin.cross=SUPPORT,moderator@admin.cross=MODERATOR,moderator2@admin.cross=MODERATOR,support2@admin.cross=SUPPORT",
			"PAYMENT_SERVICE_URL", p.internal[platform.PaymentService], "FINANCIAL_POLICY_SWEEP_INTERVAL", "1s",
			"MARKETPLACE_SERVICE_URL", p.internal[platform.MarketplaceService], "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService], "MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService],
			"PROPERTY_OPERATIONS_SERVICE_URL", p.internal[platform.PropertyOperationsService], "INDIVIDUAL_OWNER_SERVICE_URL", p.internal[platform.IndividualOwnerService], "BUSINESS_OPERATIONS_SERVICE_URL", p.internal[platform.BusinessOperationsService],
			"ARTISAN_SERVICE_URL", p.internal[platform.ArtisanService], "PROPERTY_MANAGER_SERVICE_URL", p.internal[platform.PropertyManagerService], "PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService]),
	}
	if withOwner {
		k := p.userKeys[platform.DomainIndividualOwner]
		extra[platform.IndividualOwnerService] = []string{
			"OWNER_ACCESS_TOKEN_KEY_ID", k.kid, "OWNER_ACCESS_TOKEN_PRIVATE_KEY", security.EncodeEd25519Seed(k.priv),
			"OWNER_CODE_PEPPER", strings.Repeat("e2e-pepper-", 4), "OWNER_MFA_ENCRYPTION_KEY_ID", "mfa-e2e",
			"OWNER_MFA_ENCRYPTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)),
			"NOTIFICATION_SERVICE_URL", p.internal[platform.NotificationService],
			"MEDIA_SERVICE_URL", p.internal[platform.MediaDocumentService],
			"PAYMENT_WALLET_SERVICE_URL", p.internal[platform.PaymentService], "PAYMENT_LEGAL_ENTITY", "cosmicforge-ng",
			"VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService],
			"PROPERTY_MANAGER_SERVICE_URL", p.internal[platform.PropertyManagerService],
			"VENDOR_ARTISAN_SERVICE_URL", p.internal[platform.ArtisanService],
			"PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService],
		}
		extra[platform.ArtisanService] = append(extra[platform.ArtisanService], "INDIVIDUAL_OWNER_SERVICE_URL", p.internal[platform.IndividualOwnerService])
		extra[platform.MarketplaceService] = append(extra[platform.MarketplaceService], "INDIVIDUAL_OWNER_SERVICE_URL", p.internal[platform.IndividualOwnerService])
	}
	with := func(m map[string]string, kv ...string) map[string]string {
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	if consolidated {
		// Business remains the signed company review source in the consolidated fixture.
		extra[platform.BusinessOperationsService] = append(extra[platform.BusinessOperationsService], "ADMIN_SERVICE_URL", p.internal[platform.AdminService])
		extra[platform.PaymentService] = append(extra[platform.PaymentService],
			"INDIVIDUAL_OWNER_SERVICE_URL", p.internal[platform.PropertyOperationsService],
			"BUSINESS_OPERATIONS_SERVICE_URL", p.internal[platform.PropertyOperationsService])
		keys := p.userKeys[platform.DomainPropertyOperations]
		var sourceIssuers []map[string]any
		for _, issuer := range issuers {
			switch issuer["issuer"] {
			case platform.IndividualOwnerService, platform.BusinessOperationsService:
				sourceIssuers = append(sourceIssuers, issuer)
			}
		}
		sourceTrust, err := json.Marshal(sourceIssuers)
		if err != nil {
			t.Fatal(err)
		}
		extra[platform.PropertyOperationsService] = []string{
			"PROPERTY_OPERATIONS_RUN_ORIGINS", "true", "LEGAL_REVIEW_REQUIRED", legalReview,
			"PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS", string(sourceTrust),
			"USER_TOKEN_KEY_ID", keys.kid, "USER_TOKEN_PRIVATE_KEY", security.EncodeEd25519Seed(keys.priv),
			"PROFESSIONAL_SERVICES_SERVICE_URL", p.internal[platform.ProfessionalServicesService], "VERIFICATION_SERVICE_URL", p.internal[platform.VerificationService],
		}
		for _, caller := range []platform.Service{platform.PropertyManagerService, platform.MarketplaceService, platform.ArtisanService, platform.ProfessionalServicesService, platform.PaymentService} {
			extra[caller] = append(extra[caller], "PROPERTY_OPERATIONS_SERVICE_URL", p.internal[platform.PropertyOperationsService])
		}
	}
	// Migrate everything first, then start every API and worker, then wait.
	for _, s := range services[1:] {
		if processService(s) != s {
			continue
		}
		p.run(string(s)+"-migrate", map[string]string{"DATABASE_URL": p.dbs[s]}, "up")
	}
	for _, s := range services[1:] {
		if processService(s) != s {
			continue
		}
		apiEnv := with(base(s), append(extra[s], "HTTP_ADDR", addrs[s][0])...)
		workerEnv := with(base(s), append(extra[s], "HTTP_ADDR", addrs[s][1])...)
		if s == platform.PropertyOperationsService {
			for _, origin := range []platform.Service{platform.IndividualOwnerService, platform.BusinessOperationsService} {
				originEnv := with(base(origin), extra[origin]...)
				scopePropertyOrigin(apiEnv, propertyOrigin(origin), originEnv)
				scopePropertyOrigin(workerEnv, propertyOrigin(origin), originEnv)
			}
		}
		p.env[s] = workerEnv
		p.apiEnv[s] = apiEnv
		p.start(string(s)+" api", string(s)+"-api", apiEnv)
		p.start(string(s)+" worker", string(s)+"-worker", workerEnv)
	}
	for _, s := range services[1:] {
		if processService(s) != s {
			continue
		}
		waitReady(t, "http://"+addrs[s][0])
		waitReady(t, "http://"+addrs[s][1])
	}
	p.gateway = "http://" + gwAddr
	domaintest.ThroughGateway(p.gateway)
	gk := p.keys[platform.APIGateway]
	gw := map[string]string{"APP_ENV": "test", "LOG_LEVEL": "warn", "HTTP_ADDR": gwAddr, "REDIS_ADDR": redisAddr, "GATEWAY_TRUSTED_ISSUERS": string(issuersJSON),
		"SERVICE_AUTH_KEY_ID": gk.kid, "SERVICE_AUTH_PRIVATE_KEY": security.EncodeEd25519Seed(gk.priv),
		"GATEWAY_WEBHOOK_ROUTES": "paystack=payment-service", "GATEWAY_RATE_LIMIT_AUTH_SENSITIVE": "1000/1m", "GATEWAY_RATE_LIMIT_PUBLIC": "5000/1m", "GATEWAY_RATE_LIMIT_AUTHENTICATED": "5000/1m"}
	for _, s := range services[1:] {
		gw["GATEWAY_UPSTREAM_"+strings.ToUpper(strings.ReplaceAll(string(s), "-", "_"))+"_URL"] = p.internal[s]
	}
	if consolidated {
		gw["GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS"] = "true"
	}
	p.start("api-gateway", "api-gateway-api", gw)
	waitReady(t, p.gateway)
	return p
}

// killWorker crashes a service worker (no graceful shutdown).
func (p *crossEnv) killWorker(s platform.Service) {
	s = processService(s)
	p.t.Helper()
	name := string(s) + " worker"
	for i, pr := range p.procs {
		if pr.name != name {
			continue
		}
		_ = pr.cmd.Process.Kill()
		_ = pr.cmd.Wait()
		p.procs = append(p.procs[:i], p.procs[i+1:]...)
		return
	}
}

// restartWorker starts a (crashed or stopped) service worker again.
func (p *crossEnv) restartWorker(s platform.Service) {
	s = processService(s)
	p.t.Helper()
	p.killWorker(s)
	name := string(s) + " worker"
	p.start(name, string(s)+"-worker", p.env[s])
	waitReady(p.t, "http://"+p.env[s]["HTTP_ADDR"])
}

// stopAPI crashes a service API process (simulates an outage).
func (p *crossEnv) stopAPI(s platform.Service) {
	s = processService(s)
	p.t.Helper()
	name := string(s) + " api"
	for i, pr := range p.procs {
		if pr.name != name {
			continue
		}
		_ = pr.cmd.Process.Kill()
		_ = pr.cmd.Wait()
		p.procs = append(p.procs[:i], p.procs[i+1:]...)
		return
	}
}

// startAPI starts a stopped service API process on its original address.
func (p *crossEnv) startAPI(s platform.Service) {
	s = processService(s)
	p.t.Helper()
	p.stopAPI(s)
	p.start(string(s)+" api", string(s)+"-api", p.apiEnv[s])
	waitReady(p.t, p.internal[s])
}

// signedCall calls an internal API as caller with an explicit delegation.
func (p *crossEnv) signedCall(caller, target platform.Service, d serviceauth.Delegation, method, path string, body any, key string) response {
	p.t.Helper()
	tok, err := p.signers[caller].TokenFor(string(target), d)
	if err != nil {
		p.t.Fatal(err)
	}
	return send(p.t, method, p.internal[target]+path, tok, "", body, key)
}

func eventually(t *testing.T, timeout time.Duration, msg string, cond func() bool) {
	t.Helper()
	testkit.Eventually(t, timeout, cond, "%s", msg)
}

func TestCrossPlatformBootsEveryOwningService(t *testing.T) {
	p := startCrossPlatform(t)
	if consolidatePropertyOperations() {
		checkConsolidatedTopology(t, p)
	}
	for s, base := range p.internal {
		r := send(t, "GET", base+"/ready", "", "", nil, "")
		if r.status != 200 {
			t.Fatalf("%s not ready: %d %s", s, r.status, r.body)
		}
	}
	_ = context.Background()
}

func serviceDelegation() serviceauth.Delegation { return serviceauth.Delegation{} }

// Permit direct PUT only for the specific local browser used by this test.
func allowBrowserUpload(storage http.Handler, browserOrigin string) http.Handler {
	if browserOrigin != "" {
		handler := storage
		storage = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Origin") == browserOrigin {
				w.Header().Set("Access-Control-Allow-Origin", browserOrigin)
				w.Header().Set("Vary", "Origin")
				if r.Method == http.MethodOptions {
					w.Header().Set("Access-Control-Allow-Methods", "PUT")
					w.Header().Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
			handler.ServeHTTP(w, r)
		})
	}
	return storage
}
