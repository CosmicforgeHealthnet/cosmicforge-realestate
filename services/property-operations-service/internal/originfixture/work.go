package originfixture

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// WorkCall is one signed call that an origin made.
type WorkCall struct {
	Method, Path, Key, Caller string
	Domain, Actor, Org        string
	Body                      map[string]any
}

// Work is a double of Professional Services and Payment for the client side
// of the work. It decides nothing: it answers with one charge and keeps
// whom each call was signed for.
type Work struct {
	Client *httpx.Client
	Charge ids.ID
	Digest string

	mu    sync.Mutex
	calls []WorkCall
}

func NewWork(t *testing.T, tokens httpx.TokenSource) *Work {
	t.Helper()
	w := &Work{Charge: ids.New(), Digest: strings.Repeat("a", 64)}
	srv := httptest.NewServer(w)
	t.Cleanup(srv.Close)
	var err error
	if w.Client, err = httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: string(platform.ProfessionalServicesService), Tokens: tokens, MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	return w
}

// Calls returns the calls whose path contains the text.
func (f *Work) Calls(part string) []WorkCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []WorkCall{}
	for _, c := range f.calls {
		if strings.Contains(c.Path, part) {
			out = append(out, c)
		}
	}
	return out
}

func (f *Work) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := WorkCall{Method: r.Method, Path: strings.TrimPrefix(r.URL.Path, "/internal/v1"), Key: r.Header.Get("Idempotency-Key")}
	if parts := strings.Split(r.Header.Get("Authorization"), "."); len(parts) == 3 {
		raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var claims map[string]any
		_ = json.Unmarshal(raw, &claims)
		text := func(k string) string { s, _ := claims[k].(string); return s }
		c.Caller, c.Domain, c.Actor, c.Org = text("iss"), text("actor_domain"), text("actor_id"), text("organization_id")
	}
	_ = json.NewDecoder(r.Body).Decode(&c.Body)
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	status, body := http.StatusOK, any(map[string]any{"data": map[string]any{"ok": true}})
	switch {
	case c.Path == "/wallets/ensure":
		status, body = http.StatusConflict, map[string]any{"error": map[string]any{"code": "WALLET_CLOSED", "message": "The double holds no money."}}
	case strings.HasSuffix(c.Path, "/payment-terms"):
		body = map[string]any{"data": map[string]any{"charge_id": f.Charge, "currency": "NGN", "amount_minor": 250000}}
	case strings.HasPrefix(c.Path, "/professionals/charges/") && r.Method == http.MethodGet:
		body = map[string]any{"data": map[string]any{"id": f.Charge, "state": "PROPOSED", "digest": f.Digest, "currency": "NGN", "amount_minor": 250000}}
	}
	httpx.WriteJSON(w, status, body)
}

// SameRoutes compares a router with the published contract.
func SameRoutes(t *testing.T, h http.Handler, prefix string) {
	t.Helper()
	_, here, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(here), "../../../../contracts/public/openapi/property-operations-professional-services.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]any `json:"paths"`
	}
	if err = json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	var served, published []string
	for path, ops := range spec.Paths {
		for method := range ops {
			if strings.HasPrefix(path, prefix+"/") {
				published = append(published, strings.ToUpper(method)+" "+path)
			}
		}
	}
	if err = chi.Walk(h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		served = append(served, method+" "+route)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	slices.Sort(served)
	slices.Sort(published)
	if len(served) == 0 || !slices.Equal(served, published) {
		t.Fatalf("served %v\npublished %v", served, published)
	}
}
