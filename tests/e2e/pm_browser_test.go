package e2e

import (
	"context"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestPropertyManagerBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	web, err := filepath.Abs(filepath.Join("..", "..", "apps", "property-manager", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(web, "dist", "index.html")); err != nil {
		t.Fatal("build property-manager web first")
	}
	addr := freeAddr(t)
	origin := "http://" + addr
	p := startCrossPlatformWithStorage(t, false, origin)
	email := "pm-" + ids.New().String() + "@browser.cross"
	buyer := p.linker(platform.DomainMarketplace, "customer-"+email)
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/otp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, p.lastCode(email))
	}))
	defer otp.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	_, port, _ := net.SplitHostPort(addr)
	server := exec.CommandContext(ctx, "node", "server.mjs")
	server.Dir = web
	server.Env = append(os.Environ(), "PM_GATEWAY="+p.gateway, "PM_ORIGIN="+origin, "PM_HOST=127.0.0.1", "PORT="+port)
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); _ = server.Wait() }()
	client := &http.Client{Timeout: time.Second}
	eventually(t, 20*time.Second, "PM web listening", func() bool {
		r, err := client.Get(origin)
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	})
	browser := exec.CommandContext(ctx, "node", "signed-browser.mjs")
	browser.Dir = web
	browser.Env = append(os.Environ(), "PM_TEST_ORIGIN="+origin, "PM_TEST_EMAIL="+email, "PM_TEST_PHONE="+testPhone(email), "PM_TEST_CUSTOMER="+buyer.id, "PM_TEST_OTP="+otp.URL)
	if output, err := browser.CombinedOutput(); err != nil {
		t.Fatalf("PM browser: %v\n%s", err, output)
	}

	incoming := p.linkList(buyer, "/link-requests?direction=incoming")
	if len(incoming) != 1 || incoming[0]["state"] != "CANCELLED" {
		t.Fatal("customer request did not reflect cancellation")
	}
	if len(p.linkList(buyer, "/account-links")) != 0 {
		t.Fatal("link before explicit consent")
	}
}
