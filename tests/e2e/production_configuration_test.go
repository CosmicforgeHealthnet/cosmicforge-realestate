package e2e

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/nats-io/nats-server/v2/server"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

const dockerDir = "../../infrastructure/docker"

// composeFile is the part of a resolved Compose file that this test needs.
type composeFile struct {
	Services map[string]struct {
		Image       string
		Command     []string
		Environment map[string]*string
		Volumes     []struct{ Source, Target string }
		DependsOn   map[string]struct{ Condition string } `json:"depends_on"`
	}
}

// Every program of the eleven production images starts with the production
// Compose file, its broker accounts and secrets laid out as the examples in
// service-env say, and becomes ready. The keys and databases belong to this test
// only; no image is pulled and nothing is promoted.
func TestProductionConfigurationStarts(t *testing.T) {
	testkit.PostgresAdminURL(t)
	if !consolidatePropertyOperations() {
		t.Skip("the eleven images hold the consolidated Property Operations program")
	}
	p := &platformEnv{t: t, internal: map[platform.Service]string{}}
	secrets := t.TempDir()
	p.productionSecrets(secrets)

	stack := productionCompose(t, secrets, "")
	images := map[string]bool{}
	for name, s := range stack.Services {
		if strings.Contains(s.Image, "/cosmicforge-realestate/") {
			images[s.Image] = true
			if !regexp.MustCompile(`@sha256:[0-9a-f]{64}$`).MatchString(s.Image) {
				t.Errorf("%s does not name its image by digest", name)
			}
		}
	}
	if len(images) != 11 {
		t.Fatalf("the production stack uses %d images, not eleven", len(images))
	}

	// What the stack brings along or expects outside, on this machine.
	at := map[string]string{"nats:4222": productionBroker(t, secrets), "redis:6379": productionRedis(t), "clamav:3310": quietScanner(t)}
	for name, s := range stack.Services {
		if s.Environment["HTTP_ADDR"] != nil {
			at[name+*s.Environment["HTTP_ADDR"]] = freeAddr(t)
		}
	}
	hosts := slices.Collect(maps.Keys(at))
	for i := range hosts {
		hosts[i] = regexp.QuoteMeta(hosts[i])
	}
	address := regexp.MustCompile(`\b(` + strings.Join(hosts, "|") + `)\b`)
	local := func(v string) string { return address.ReplaceAllStringFunc(v, func(h string) string { return at[h] }) }

	t.Cleanup(p.stop)
	environment := func(name string) map[string]string {
		s, env := stack.Services[name], map[string]string{}
		for k, v := range s.Environment {
			if v == nil {
				continue
			}
			value := *v
			for _, m := range s.Volumes {
				if value == m.Target || strings.HasPrefix(value, m.Target+"/") {
					value = m.Source + strings.TrimPrefix(value, m.Target)
				}
			}
			if path := value; strings.HasSuffix(k, "_FILE") && (path != "" || k != "MARKET_PARTNER_CONNECTIONS_FILE") {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("%s: %s names a file that the examples do not have: %v", name, k, err)
				}
				// The broker's address is inside the file.
				if text := local(string(raw)); text != string(raw) {
					value = filepath.Join(t.TempDir(), "value")
					writeSecret(t, value, text)
				}
			}
			env[k] = local(value)
		}
		if s.Environment["HTTP_ADDR"] != nil {
			env["HTTP_ADDR"] = at[name+*s.Environment["HTTP_ADDR"]]
		}
		if env["APP_ENV"] != "production" {
			t.Errorf("%s would run as %q", name, env["APP_ENV"])
		}
		return env
	}
	program := func(name string) (string, []string) {
		s := stack.Services[name]
		image, _, _ := strings.Cut(filepath.Base(s.Image), "@")
		if image == "vendor-artisan-service" {
			image = string(platform.ArtisanService) // the runtime name of that image
		}
		if len(s.Command) == 0 {
			return image + "-api", nil
		}
		return image + "-" + strings.TrimPrefix(s.Command[0], "/app/"), s.Command[1:]
	}
	order := slices.Sorted(maps.Keys(stack.Services))
	started := map[string]bool{}
	for len(started) < len(order) {
		before := len(started)
		for _, name := range order {
			s := stack.Services[name]
			waits := slices.ContainsFunc(slices.Collect(maps.Keys(s.DependsOn)), func(d string) bool {
				return !started[d]
			})
			if started[name] || waits {
				continue
			}
			started[name] = true
			if !strings.Contains(s.Image, "/cosmicforge-realestate/") {
				continue
			}
			bin, args := program(name)
			env := environment(name)
			if env["HTTP_ADDR"] == "" {
				p.run(bin, env, args...)
				continue
			}
			p.start(name, bin, env)
			if name == "api-gateway" {
				p.gateway = "http://" + env["HTTP_ADDR"]
				domaintest.ThroughGateway(p.gateway)
			}
		}
		if len(started) == before {
			t.Fatal("the services of the stack wait for each other")
		}
	}
	for name, s := range stack.Services {
		if s.Environment["HTTP_ADDR"] != nil {
			// Property Operations tries again after 30 seconds when the streams of
			// its neighbours do not exist yet, as on the very first start.
			url := "http://" + at[name+*s.Environment["HTTP_ADDR"]]
			testkit.Eventually(t, 90*time.Second, func() bool {
				resp, err := http.Get(url + "/ready")
				if err != nil {
					return false
				}
				_ = resp.Body.Close()
				return resp.StatusCode == 200
			}, "%s never became ready with the production configuration", name)
		}
	}
	// One question through the gateway to each service that has a public address.
	for _, path := range []string{"/api/v1/owner/auth/login", "/api/v1/business/auth/login", "/api/v1/marketplace/auth/login", "/api/v1/property-manager/auth/otp/request",
		"/api/v1/artisan/auth/login", "/api/v1/professional-services/auth/login", "/api/v1/admin/auth/login"} {
		resp, err := http.Post(p.gateway+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode < 400 || resp.StatusCode >= 500 || resp.StatusCode == http.StatusNotFound {
			t.Errorf("%s through the gateway: %d %s", path, resp.StatusCode, body)
		}
	}

	t.Run("refuses what production must not have", func(t *testing.T) {
		for _, c := range []struct{ service, name, value, says string }{
			{"verification-api", "VERIFICATION_PROVIDERS", "sandbox-kyc", "sandbox provider"},
			{"media-worker", "MEDIA_SCANNER", "dev", "MEDIA_SCANNER"},
			{"notification-worker", "NOTIFY_EMAIL_PROVIDER", "dev", "NOTIFY_"},
			{"payment-api", "PAYMENT_LIVE_COLLECTIONS_ENABLED", "true", "production financial capabilities are disabled"},
			{"payment-api", "PAYMENT_PROVIDER_CONFIG", testProviderConfig, ""},
			{"property-operations-api", "PROPERTY_OPERATIONS_OWNER_OWNER_CODE_PEPPER_FILE", "", "PEPPER"},
		} {
			env := environment(c.service)
			env[c.name] = c.value
			bin, _ := program(c.service)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			cmd := exec.CommandContext(ctx, binaryPath(binDir, bin))
			for k, v := range env {
				cmd.Env = append(cmd.Env, k+"="+v)
			}
			out, err := cmd.CombinedOutput()
			if err == nil || ctx.Err() != nil || !bytes.Contains(out, []byte(c.says)) {
				t.Errorf("%s started, or did not say why not, with %s=%q: %v %s", c.service, c.name, c.value, err, tail(string(out), 600))
			}
			cancel()
		}
	})
	t.Run("needs every digest and the cutover approval", func(t *testing.T) {
		raw, err := os.ReadFile(dockerDir + "/production/.env.example")
		if err != nil {
			t.Fatal(err)
		}
		needed := regexp.MustCompile(`(?m)^([A-Z_]+_DIGEST)=`).FindAllStringSubmatch(string(raw), -1)
		if len(needed) != 11 {
			t.Fatalf("the example lists %d digests", len(needed))
		}
		for _, n := range append(needed, []string{"", "PROPERTY_OPERATIONS_CUTOVER_CONFIRMATION"}, []string{"", "REDIS_PASSWORD"}) {
			productionCompose(t, secrets, n[1])
		}
	})
}

const testProviderConfig = `[{"id":"01890a5d-ac96-774b-bcce-b302099a8057","provider":"paystack","mode":"test","legal_entity":"cosmicforge-ng","merchant_ref":"m","credentials_ref":"PAYSTACK_TEST"}]`

// productionCompose resolves the production file as the server would. Without a
// variable named in missing, Compose must refuse.
func productionCompose(t *testing.T, secrets, missing string) (out composeFile) {
	t.Helper()
	docker, err := exec.LookPath("docker")
	if err != nil {
		if os.Getenv("CF_REQUIRE_INTEGRATION") == "1" {
			t.Fatal("docker compose is needed to read the production file")
		}
		t.Skip("docker compose is needed to read the production file")
	}
	raw, err := os.ReadFile(dockerDir + "/production/.env.example")
	if err != nil {
		t.Fatal(err)
	}
	var env strings.Builder
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSpace(line)
		k, _, ok := strings.Cut(line, "=")
		if !ok || strings.HasPrefix(line, "#") || k == missing {
			continue
		}
		switch {
		case strings.HasSuffix(k, "_DIGEST"):
			line = k + "=sha256:" + strings.Repeat("0", 64-len(k)) + strings.Repeat("a", len(k))
		case k == "SECRETS_DIR":
			line = k + "=" + secrets
		case k == "REDIS_PASSWORD":
			line = k + "=" + redisPassword
		case k == "PROPERTY_OPERATIONS_CUTOVER_CONFIRMATION":
			line = k + "=synthetic-test-only"
		}
		env.WriteString(line + "\n")
	}
	file := filepath.Join(t.TempDir(), "production.env")
	writeSecret(t, file, env.String())
	cmd := exec.Command(docker, "compose", "--env-file", file, "-f", dockerDir+"/production/docker-compose.yml", "config", "--format", "json")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	resolved, err := cmd.Output()
	if missing != "" {
		if err == nil || !strings.Contains(stderr.String(), missing) {
			t.Errorf("the stack resolves without %s: %v %s", missing, err, stderr.String())
		}
		return out
	}
	if err != nil {
		t.Fatalf("docker compose config: %v %s", err, stderr.String())
	}
	if err = json.Unmarshal(resolved, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

const redisPassword = "synthetic-redis"

func writeSecret(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
		t.Fatal(err)
	}
}

func random(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

// productionSecrets fills every example in service-env and every file it names
// with values made for this run. A name that has no value here stays as the
// example has it, so an example that forgets something fails the start.
func (p *platformEnv) productionSecrets(dir string) {
	t := p.t
	t.Helper()
	services := []platform.Service{platform.APIGateway, platform.VerificationService, platform.MediaDocumentService, platform.NotificationService, platform.PaymentService,
		platform.PropertyOperationsService, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.MarketplaceService,
		platform.PropertyManagerService, platform.ArtisanService, platform.ProfessionalServicesService, platform.AdminService}
	signing, users := map[platform.Service]key{}, map[platform.Service]key{}
	var peers, issuers, origins []map[string]any
	public := func(k key) []map[string]string {
		return []map[string]string{{"kid": k.kid, "public_key": security.EncodeEd25519PublicKey(k.priv.Public().(ed25519.PublicKey))}}
	}
	for _, s := range services {
		signing[s] = newKey(string(s) + "-signing")
		peers = append(peers, map[string]any{"service": s, "keys": public(signing[s])})
		if d, ok := platform.DomainForService(s); ok {
			users[s] = newKey(string(s) + "-users")
			issuer := map[string]any{"issuer": s, "domain": d, "keys": public(users[s])}
			issuers = append(issuers, issuer)
			if propertyOrigin(s) != "" {
				origins = append(origins, issuer)
			}
		}
	}
	text := func(v any) string { raw, _ := json.Marshal(v); return string(raw) }

	bucket := s3mem.New()
	_ = bucket.CreateBucket("cf-production-check")
	store := httptest.NewServer(gofakes3.New(bucket).Server())
	t.Cleanup(store.Close)

	broker := map[string]string{}
	examples, err := filepath.Glob(dockerDir + "/service-env/*.env.example")
	if err != nil || len(examples) == 0 {
		t.Fatal("no examples", err)
	}
	databases := map[string]string{}
	for _, example := range examples {
		file := strings.TrimSuffix(filepath.Base(example), ".example")
		service := platform.Service(strings.TrimSuffix(file, ".env"))
		folder := strings.TrimSuffix(string(service), "-service")
		switch {
		case service == "vendor-artisan-service":
			service = platform.ArtisanService
		case strings.HasPrefix(string(service), "property-operations"):
			folder = strings.Replace(string(service), "property-operations-", "property-operations/", 1)
			service = platform.PropertyOperationsService
		case strings.HasPrefix(string(service), "individual-owner"), strings.HasPrefix(string(service), "business-operations"):
			continue // the separate programs of before
		}
		raw, err := os.ReadFile(example)
		if err != nil {
			t.Fatal(err)
		}
		if databases[string(service)] == "" && service != platform.APIGateway && file != "broker.env" {
			if service == platform.PropertyOperationsService {
				databases[string(service)] = createNamedDatabase(t, "property_operations_db")
			} else {
				databases[string(service)] = testkit.NewDatabase(t, nil).URL
			}
		}
		value := func(name string) (string, bool) {
			of := service
			for prefix, origin := range map[string]platform.Service{"PROPERTY_OPERATIONS_OWNER_": platform.IndividualOwnerService, "PROPERTY_OPERATIONS_BUSINESS_": platform.BusinessOperationsService} {
				if rest, ok := strings.CutPrefix(name, prefix); ok {
					name, of = rest, origin
				}
			}
			switch name {
			case "DATABASE_URL":
				return databases[string(service)], true
			case "NATS_URL":
				account := "NATS_" + strings.ToUpper(strings.ReplaceAll(strings.TrimSuffix(string(of), "-service"), "-", "_")) + "_PASSWORD"
				if broker[account] == "" {
					broker[account] = "synthetic-" + strings.ToLower(account)
				}
				return "nats://" + string(of) + ":" + broker[account] + "@nats:4222", true
			case "SERVICE_AUTH_KEY_ID":
				return signing[of].kid, true
			case "SERVICE_AUTH_PRIVATE_KEY":
				return security.EncodeEd25519Seed(signing[of].priv), true
			case "SERVICE_AUTH_TRUSTED_KEYS":
				return text(peers), true
			case "USER_TOKEN_KEY_ID", "OWNER_ACCESS_TOKEN_KEY_ID", "BUSINESS_ACCESS_KEY_ID":
				return users[of].kid, true
			case "USER_TOKEN_PRIVATE_KEY", "OWNER_ACCESS_TOKEN_PRIVATE_KEY", "BUSINESS_ACCESS_PRIVATE_KEY":
				return security.EncodeEd25519Seed(users[of].priv), true
			case "PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS":
				return text(origins), true
			case "GATEWAY_TRUSTED_ISSUERS":
				return text(issuers), true
			case "REDIS_PASSWORD":
				return redisPassword, true
			case "OWNER_MFA_ENCRYPTION_KEY", "BUSINESS_MFA_KEY", "ADMIN_MFA_ENCRYPTION_KEY", "PROFESSIONAL_MFA_ENCRYPTION_KEY", "PROFESSIONAL_REPORT_SIGNING_KEY",
				"PROFESSIONAL_WEBHOOK_SECRET_KEY", "VENDOR_ARTISAN_OTP_KEY", "OWNER_CODE_PEPPER", "BUSINESS_CODE_PEPPER", "OWNESTO_LOOKUP_KEY":
				return random(32), true
			case "ADMIN_MFA_ENCRYPTION_KEY_ID", "PROFESSIONAL_REPORT_SIGNING_KEY_ID":
				return "production-check-1", true
			case "PAYMENT_LEGAL_ENTITY":
				return "cosmicforge-ng", true
			case "PM_INVITATION_ACCEPT_URL":
				return "https://manager.example.com/invitations/accept", true
			case "VERIFICATION_PROVIDERS":
				return "manual-review", true
			case "STORAGE_ENDPOINT", "STORAGE_PUBLIC_ENDPOINT":
				return store.URL, true
			case "STORAGE_REGION":
				return "eu-west-1", true
			case "STORAGE_BUCKET":
				return "cf-production-check", true
			case "STORAGE_PATH_STYLE":
				return "true", true
			case "STORAGE_ACCESS_KEY_ID", "STORAGE_SECRET_ACCESS_KEY":
				return "synthetic", true
			}
			return "", false
		}
		var out strings.Builder
		for line := range strings.Lines(string(raw)) {
			line = strings.TrimSpace(line)
			k, v, ok := strings.Cut(line, "=")
			if !ok || strings.HasPrefix(line, "#") || file == "broker.env" {
				continue
			}
			name, inFile := strings.CutSuffix(k, "_FILE")
			made, known := value(name)
			if inFile && name == "MARKET_PARTNER_CONNECTIONS" && v == "" {
				// Optional: stays empty until a partner agreement exists.
			} else if inFile {
				if !known {
					t.Fatalf("%s names the file %s, for which this test makes no value", file, k)
				}
				// The example's path is the one inside the container.
				writeSecret(t, filepath.Join(dir, folder, filepath.Base(v)), made)
			} else if known {
				v = made
			}
			out.WriteString(k + "=" + strings.ReplaceAll(v, "$", "$$") + "\n")
		}
		if file != "broker.env" {
			writeSecret(t, filepath.Join(dir, file), out.String())
		}
	}
	var accounts strings.Builder
	raw, err := os.ReadFile(dockerDir + "/service-env/broker.env.example")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`(?m)^(NATS_[A-Z_]+)=`).FindAllStringSubmatch(string(raw), -1) {
		if broker[m[1]] == "" {
			t.Errorf("no service uses the broker account %s", m[1])
		}
		accounts.WriteString(m[1] + "=" + broker[m[1]] + "\n")
		delete(broker, m[1])
	}
	if len(broker) > 0 {
		t.Errorf("broker.env.example lacks %v", slices.Collect(maps.Keys(broker)))
	}
	writeSecret(t, filepath.Join(dir, "broker.env"), accounts.String())
	for _, folder := range []string{"payment"} { // read by its migration only
		writeSecret(t, filepath.Join(dir, folder, "database-url"), databases[folder+"-service"])
	}
}

// productionBroker runs the broker with the production accounts.
func productionBroker(t *testing.T, secrets string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(secrets, "broker.env"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
			t.Setenv(k, v)
		}
	}
	opts, err := server.ProcessConfigFile(dockerDir + "/production/broker.conf")
	if err != nil {
		t.Fatal(err)
	}
	opts.Host, opts.Port, opts.JetStream, opts.StoreDir, opts.NoSigs, opts.NoLog = "127.0.0.1", server.RANDOM_PORT, true, t.TempDir(), true, true
	srv, err := server.NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	go srv.Start()
	t.Cleanup(func() { srv.Shutdown(); srv.WaitForShutdown() })
	if !srv.ReadyForConnections(10 * time.Second) {
		t.Fatal("the broker does not start with the production accounts")
	}
	return srv.Addr().String()
}

func productionRedis(t *testing.T) string {
	t.Helper()
	r := miniredis.RunT(t)
	r.RequireAuth(redisPassword)
	return r.Addr()
}

// quietScanner answers ClamAV's PING. No file is scanned in this test.
func quietScanner(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = c.Read(make([]byte, 64))
				_, _ = c.Write([]byte("PONG\x00"))
			}()
		}
	}()
	return l.Addr().String()
}
