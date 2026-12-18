//go:build cf_carrier_e2e

package usecases

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestCarrierFixtureIsolation(t *testing.T) {
	key := security.RandomBytes(32)
	encoded := base64.RawURLEncoding.EncodeToString(key)
	build := func(environment, addr, secret string) CarrierPort {
		loader := config.FromMap(map[string]string{"CF_TEST_CARRIER_ADDR": addr, "CF_TEST_CARRIER_KEY": secret})
		port, _ := fixtureCarrier(&domainkit.Runtime{Cfg: &domainkit.Config{Environment: environment, Loader: loader}})
		return port
	}
	for _, bad := range []string{"", "localhost:4444", "0.0.0.0:4444", "192.0.2.1:4444", "[::1]:0", "[::1%lo0]:4444", "127.0.0.1:4444/redirect"} {
		if build("test", bad, encoded) != nil {
			t.Fatalf("invalid fixture endpoint accepted %s", bad)
		}
	}
	called := false
	redir := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("redirect followed") }))
	defer redir.Close()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, e := io.ReadAll(r.Body)
		var in CarrierRequest
		if e != nil || r.URL.Path != "/exchange" || r.Method != "POST" || !security.VerifyHMACSHA256Hex(key, raw, r.Header.Get("X-Contract-Signature")) || json.Unmarshal(raw, &in) != nil {
			t.Error("unsigned request")
			w.WriteHeader(401)
			return
		}
		if in.Operation == "REDIRECT" {
			http.Redirect(w, r, redir.URL, http.StatusTemporaryRedirect)
			return
		}
		payload, _ := json.Marshal(CarrierStatus{State: "QUOTED"})
		if in.Operation == "QUOTE" {
			w.Header().Set("X-Contract-Signature", security.HMACSHA256Hex(key, payload))
		}
		_, _ = w.Write(payload)
	}))
	defer peer.Close()
	addr := strings.TrimPrefix(peer.URL, "http://")
	if build("staging", addr, encoded) != nil || build("production", addr, encoded) != nil || build("test", addr, "") != nil || build("test", addr, encoded[:36]) != nil {
		t.Fatal("unexpected carrier activation")
	}
	port := build("test", addr, encoded)
	if port == nil {
		t.Fatal("local fixture unavailable")
	}
	for _, op := range []string{"REDIRECT", "UNSIGNED", "QUOTE"} {
		status, _, err := port.Exchange(t.Context(), CarrierRequest{Operation: op})
		if op != "QUOTE" && err == nil {
			t.Fatal("invalid carrier reply accepted")
		}
		if op == "QUOTE" {
			called = err == nil && status.State == "QUOTED"
		}
	}
	if !called {
		t.Fatal("signed response rejected")
	}
}
