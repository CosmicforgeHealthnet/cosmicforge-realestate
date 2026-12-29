package e2e

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Run explicitly with a built Ownesto web app, a local Chromium install and
// the signed cross-service process fixture. The OTP reader is loopback-only
// and is scoped to the disposable account created by this test.
func TestOwnestoBrowserRegistrationRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_OWNESTO_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires CF_E2E_OWNESTO_BROWSER=1 and consolidated Property Operations")
	}

	web, err := filepath.Abs(filepath.Join("..", "..", "apps", "property-operations", "web"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(web, ".next", "BUILD_ID")); err != nil {
		t.Fatal("build the Ownesto Next.js app before running its signed-gateway browser test")
	}
	addr := freeAddr(t)
	origin := "http://" + addr
	p := startCrossPlatformWithStorage(t, false, origin)
	email := "ownesto-" + ids.New().String() + "@browser.cross"
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/otp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		code := p.lastCode(email)
		if code == "" || code == r.URL.Query().Get("previous") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		fmt.Fprint(w, code)
	}))
	t.Cleanup(otp.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	_, port, _ := net.SplitHostPort(addr)
	logFile, err := os.Create(filepath.Join(t.TempDir(), "ownesto-next.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	next := exec.CommandContext(ctx, "node", filepath.Join("node_modules", "next", "dist", "bin", "next"), "start", "-H", "127.0.0.1", "-p", port)
	next.Dir = web
	next.Env = append(os.Environ(), "PO_GATEWAY_URL="+p.gateway, "OWNESTO_WEB_ORIGIN="+origin, "NEXT_TELEMETRY_DISABLED=1")
	next.Stdout, next.Stderr = logFile, logFile
	if err := next.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cancel()
		_ = next.Wait()
	}()
	client := &http.Client{Timeout: time.Second}
	eventually(t, 30*time.Second, "Ownesto production web app", func() bool {
		r, err := client.Get(origin)
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == http.StatusOK
	})
	browser := exec.CommandContext(ctx, "node", filepath.Join("e2e", "signed-gateway-registration.mjs"))
	browser.Dir = web
	browser.Env = append(os.Environ(), "OWNESTO_TEST_ORIGIN="+origin, "OWNESTO_TEST_OTP="+otp.URL, "OWNESTO_TEST_EMAIL="+email, "OWNESTO_TEST_PHONE="+testPhone(email))
	if output, err := browser.CombinedOutput(); err != nil {
		t.Fatalf("production browser flow: %v\n%s", err, output)
	}
	t.Log("Browser registration, identity evidence, personal dashboard, property draft and company creation passed through the signed gateway")
}
