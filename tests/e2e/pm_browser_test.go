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
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "signed-browser.mjs" && only != "company-browser.mjs" {
		t.Skip("different browser scenario")
	}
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
	ctx := startPMBrowser(t, addr, origin, web, p.gateway)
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

func startPMBrowser(t *testing.T, addr, origin, web, gateway string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	_, port, _ := net.SplitHostPort(addr)
	server := exec.CommandContext(ctx, "node", "server.mjs")
	server.Dir = web
	server.Env = append(os.Environ(), "PM_GATEWAY="+gateway, "PM_ORIGIN="+origin, "PM_HOST=127.0.0.1", "PORT="+port)
	if err := server.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = server.Wait() })
	client := &http.Client{Timeout: time.Second}
	eventually(t, 20*time.Second, "PM web listening", func() bool {
		r, err := client.Get(origin)
		if err != nil {
			return false
		}
		r.Body.Close()
		return r.StatusCode == 200
	})

	return ctx
}

// The signed personal origin publishes a real rental. Only the manager's
// browser accepts the appointment, plans the inspection and submits it.
func TestPropertyManagerOwnerBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "owner-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformWith(t, nil, true, true)
	m, _ := p.listingWithOffer(t, "visit", "RENT_LONG_TERM", []string{"property.view", "listing.manage", "listing.pause", "maintenance.request", "offers.manage", "access.grant", "access.revoke", "property.edit"}, 0, false)
	runManagerVisit(t, p, m, "OWNER", freeAddr(t))
	listing := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/listings/"+m.listingID.String(), nil, ""), 200)
	if listing["status"] != "PAUSED" {
		t.Fatal("owner did not confirm the paused listing")
	}
	if p.ownerCount(`SELECT count(*) FROM maintenance_requests WHERE property_id=$1 AND title='Kitchen leak'`, m.propertyID) != 1 {
		t.Fatal("expected exactly one maintenance request on the owner property")
	}
}

func TestPropertyManagerBusinessBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "business-browser" {
		t.Skip("different browser scenario")
	}
	addr := freeAddr(t)
	p := startCrossPlatformWithStorage(t, false, "http://"+addr)
	b := onboardBusiness(t, p)
	b.supplyBusiness()
	m := offerToManager(t, p, b, "manager-visit@business.cross", []string{"listings:read", "content:write", "maintenance:write"})
	runManagerVisit(t, p.platformEnv, managedListing{mgrEmail: m.email, mgrTok: m.tok, propertyID: b.property, mandateID: m.mandate.String()}, "BUSINESS", addr)
}

func runManagerVisit(t *testing.T, p *platformEnv, m managedListing, source, addr string) {
	t.Helper()
	last := p.capturedCode(m.mgrEmail)
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || !strings.HasPrefix(r.Host, "127.0.0.1:") || r.URL.Path != "/otp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if current := p.lastCode(m.mgrEmail); current != last {
			fmt.Fprint(w, current)
		}
	}))
	defer otp.Close()
	origin := "http://" + addr
	web, err := filepath.Abs(filepath.Join("..", "..", "apps", "property-manager", "web"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := startPMBrowser(t, addr, origin, web, p.gateway)
	browser := exec.CommandContext(ctx, "node", "owner-browser.mjs")
	browser.Dir = web
	browser.Env = append(os.Environ(), "PM_TEST_ORIGIN="+origin, "PM_TEST_EMAIL="+m.mgrEmail, "PM_TEST_OTP="+otp.URL, "PM_TEST_SOURCE="+source, "PM_TEST_PROPERTY="+m.propertyID.String())
	output, err := browser.CombinedOutput()
	if err != nil {
		t.Fatalf("%s browser: %v\n%s", source, err, output)
	}
	r := p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/field-tasks?mandate_id="+m.mandateID, nil, "")
	task := firstItem(t, r)
	if task == nil || task["state"] != "EVIDENCE_SUBMITTED" || task["property_id"] != m.propertyID.String() {
		t.Fatal("inspection not submitted on the approved property")
	}
	t.Log(string(output))
}
