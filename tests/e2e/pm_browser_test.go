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
	"regexp"
	"strings"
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
	representative, employee := "rep-"+email, "staff-"+email
	invitation := regexp.MustCompile(`invitation_id=([0-9a-f-]{36})(?:&|&amp;|\\u0026)token=([A-Za-z0-9_-]+)`)
	buyer := p.linker(platform.DomainMarketplace, "customer-"+email)
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || !strings.HasPrefix(r.Host, "127.0.0.1:") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		switch r.URL.Path {
		case "/otp":
			fmt.Fprint(w, p.lastCode(email))
		case "/representative":
			fmt.Fprint(w, p.lastCode(representative))
		case "/recovery":
			fmt.Fprint(w, p.lastCode("new-"+email))
		case "/employee":
			fmt.Fprint(w, p.lastCode(employee))
		case "/invite":
			var match []string
			if p.smtp != nil {
				match = p.smtp.latestMatch(employee, invitation)
			} else if data, err := os.ReadFile(p.captureFile); err == nil {
				for _, line := range strings.Split(string(data), "\n") {
					if strings.Contains(line, employee) {
						if m := invitation.FindStringSubmatch(line); m != nil {
							match = m
						}
					}
				}
			}
			if len(match) == 3 {
				fmt.Fprintf(w, "invitation_id=%s&token=%s", match[1], match[2])
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer otp.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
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
	for _, suite := range []string{"signed-browser.mjs", "company-browser.mjs"} {
		if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != suite {
			continue
		}
		browser := exec.CommandContext(ctx, "node", suite)
		browser.Dir = web
		browser.Env = append(os.Environ(), "PM_TEST_ORIGIN="+origin, "PM_TEST_EMAIL="+email, "PM_TEST_PHONE="+testPhone(email), "PM_TEST_CUSTOMER="+buyer.id, "PM_TEST_OTP="+otp.URL, "PM_REP="+representative, "PM_REP_PHONE="+testPhone(representative), "PM_STAFF="+employee, "PM_STAFF_PHONE="+testPhone(employee))
		if output, err := browser.CombinedOutput(); err != nil {
			t.Fatalf("PM browser: %v\n%s", err, output)
		}
	}
	if os.Getenv("CF_E2E_PM_SUITE") == "company-browser.mjs" {
		return
	}
	incoming := p.linkList(buyer, "/link-requests?direction=incoming")
	if len(incoming) != 1 || incoming[0]["state"] != "CANCELLED" {
		t.Fatal("customer request did not reflect cancellation")
	}
	if len(p.linkList(buyer, "/account-links")) != 0 {
		t.Fatal("link before explicit consent")
	}
}
