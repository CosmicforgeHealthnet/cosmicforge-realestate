package e2e

import (
	"bytes"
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
	// Drive the customer's own authenticated account in the test goroutine.
	// Neither browser receives the other account's credentials.
	type buyerAction struct {
		name string
		done chan struct{}
	}
	actions := make(chan buyerAction)
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && strings.HasPrefix(r.Host, "127.0.0.1:") && r.Header.Get("X-Browser-Test") == "customer" && r.Header.Get("Origin") == "" {
			a := buyerAction{r.URL.Path, make(chan struct{})}
			select {
			case actions <- a:
				select {
				case <-a.done:
					w.WriteHeader(204)
				case <-r.Context().Done():
				}
			case <-r.Context().Done():
			}
			return
		}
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
		var output bytes.Buffer
		browser.Stdout, browser.Stderr = &output, &output
		if err := browser.Start(); err != nil {
			t.Fatal(err)
		}
		exited := make(chan error, 1)
		go func() { exited <- browser.Wait() }()
		phase := 0
	run:
		for {
			select {
			case err := <-exited:
				if err != nil {
					t.Fatalf("PM browser: %v\n%s", err, output.String())
				}
				if suite == "signed-browser.mjs" && phase != 3 {
					t.Fatal("missing customer consent checks")
				}
				t.Logf("completed %s", suite)
				break run
			case a := <-actions:
				func() {
					defer close(a.done)
					if suite != "signed-browser.mjs" {
						t.Fatal("unexpected customer action")
					}
					switch {
					case phase == 0 && a.name == "/request":
						incoming := p.linkList(buyer, "/link-requests?direction=incoming")
						if len(incoming) != 1 || incoming[0]["state"] != "CANCELLED" {
							t.Fatal("customer request did not reflect cancellation")
						}
						manager := &linker{domain: platform.DomainPropertyManager, id: incoming[0]["ownesto_id"].(string)}
						p.link(buyer, "POST", "/link-requests", toOther(manager, "id"), 202)
						if len(p.linkList(buyer, "/account-links")) != 0 {
							t.Fatal("link before explicit consent")
						}
					case phase == 1 && a.name == "/verify":
						links := p.linkList(buyer, "/account-links")
						if len(links) != 1 || links[0]["state"] != "ACTIVE" {
							t.Fatal("approved link missing at customer")
						}
					case phase == 2 && a.name == "/ended":
						if len(p.linkList(buyer, "/account-links")) != 0 {
							t.Fatal("link active after revocation")
						}
						found := false
						for _, event := range p.linkList(buyer, "/account-links/history") {
							if event["action"] == "REVOKED" {
								found = true
							}
						}
						if !found {
							t.Fatal("revocation absent from customer history")
						}
					default:
						t.Fatal("invalid customer action order")
					}
					phase++
				}()
			}
		}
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

// Grant a single inspection, assign it to staff and require a second
// authenticated actor to review the resulting work.
func TestPropertyManagerStaffBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "staff-browser.mjs" {
		t.Skip("different browser scenario")
	}
	addr := freeAddr(t)
	firmJourney(t, startCrossPlatformWithStorage(t, true, "http://"+addr), addr)
}

func checkStaffVisit(t *testing.T, p *crossEnv, addr string, m managedAgreement, admin, employee, staffToken, firm string) {
	t.Helper()
	base := "/api/v1/property-manager"
	assigned := func() []fields {
		var d struct{ Items []fields }
		mustStatus(t, p.as(staffToken, "GET", base+"/portfolio?firm_id="+firm, nil), 200).data(t, &d)
		return d.Items
	}
	if len(assigned()) != 0 {
		t.Fatal("unassigned employee can view the property")
	}
	before := map[string]string{"/representative": p.lastCode(admin), "/inspector": p.lastCode(employee)}
	inbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		email, ok := map[string]string{"/representative": admin, "/inspector": employee}[r.URL.Path]
		if !ok || r.Method != "GET" || !strings.HasPrefix(r.Host, "127.0.0.1:") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if code := p.lastCode(email); code != before[r.URL.Path] {
			fmt.Fprint(w, code)
		}
	}))
	defer inbox.Close()
	web, err := filepath.Abs(filepath.Join("..", "..", "apps", "property-manager", "web"))
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + addr
	ctx := startPMBrowser(t, addr, origin, web, p.gateway)
	cmd := exec.CommandContext(ctx, "node", "staff-browser.mjs")
	cmd.Dir = web
	cmd.Env = append(os.Environ(), "PM_TEST_ORIGIN="+origin, "PM_TEST_OTP="+inbox.URL, "PM_TEST_REP="+admin, "PM_TEST_STAFF="+employee, "PM_TEST_PROPERTY="+m.propertyID)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("staff visit failed: %v\n%s", err, out)
	}
	t.Log(string(out))
	visible := assigned()
	if len(visible) != 1 || visible[0]["property_id"] != m.propertyID {
		t.Fatal("expected only the granted assignment")
	}
	task := firstItem(t, m.pm("GET", "/field-tasks?firm_id="+firm, nil))
	if task == nil || task["state"] != "COMPLETED" || task["property_id"] != m.propertyID || task["assignee_id"] == task["reviewer_id"] || task["reviewer_id"] != m.mgrID.String() {
		t.Fatal("inspector and reviewer must be distinct and task completed")
	}
}

func TestPropertyManagerAppointmentBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "appointment-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformOpts(t, map[string]string{pmCanonicalFixture: "1"}, true, true, true)
	p.managerFeePolicy(t)
	p.createManagedAgreement(t, "appointment", map[string]any{"model": "FIXED_PER_UNIT", "currency": "NGN", "interval": "MONTHLY", "unit_amount_minor": 5000000}, true)
}

// Exercise the manager side of the isolated J15 payment and J21 handover.
func TestPropertyManagerFinanceBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "finance-browser.mjs" {
		t.Skip("different browser scenario")
	}
	managerFeePaidByOwner(t, true)
}

func runManagerFinance(t *testing.T, p *platformEnv, m managedAgreement, fee, handover string, net int64) {
	t.Helper()
	email := dataMap(t, m.pm("GET", "/me", nil), 200)["email"].(string)
	runManagerClient(t, p, email, freeAddr(t), "finance-browser.mjs", fmt.Sprintf("PM_TEST_NET=%d", net))
	request := firstItem(t, m.pm("GET", "/payouts", nil))
	if request == nil || request["obligation_id"] != fee || request["state"] != "PENDING_APPROVAL" || request["currency"] != "NGN" || request["amount_minor"] != float64(net) {
		t.Fatal("request did not match released earnings or bypassed approval")
	}
	if dataMap(t, m.pm("GET", "/handover-cases/"+handover, nil), 200)["state"] != "COMPLETED" {
		t.Fatal("missing completed handover")
	}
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
	runManagerClient(t, p, m.mgrEmail, addr, "owner-browser.mjs", "PM_TEST_SOURCE="+source, "PM_TEST_PROPERTY="+m.propertyID.String())
	r := p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/field-tasks?mandate_id="+m.mandateID, nil, "")
	task := firstItem(t, r)
	if task == nil || task["state"] != "EVIDENCE_SUBMITTED" || task["property_id"] != m.propertyID.String() {
		t.Fatal("inspection not submitted on the approved property")
	}
}

func runManagerClient(t *testing.T, p *platformEnv, email, addr, script string, extra ...string) {
	t.Helper()
	runManagerWithReview(t, p, email, addr, script, nil, extra...)
}

// The separate owner account must review the draft in its own application.
// Run the callback on the test goroutine and accept no content from the client.
func runManagerWithReview(t *testing.T, p *platformEnv, email, addr, script string, review func(), extra ...string) {
	request, ready := make(chan struct{}), make(chan struct{})
	scope, cancel := context.WithCancel(context.Background())

	t.Helper()
	last := p.capturedCode(email)
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if review != nil && r.URL.Path == "/review" && r.Method == "POST" && strings.HasPrefix(r.Host, "127.0.0.1:") && r.Header.Get("X-PM-Test") == "listing" {
			select {
			case request <- struct{}{}:
			case <-ready:
				w.WriteHeader(409)
				return
			case <-scope.Done():
				w.WriteHeader(503)
				return
			}
			select {
			case <-ready:
				w.WriteHeader(204)
			case <-scope.Done():
				w.WriteHeader(503)
			}
			return
		}
		if r.Method != "GET" || !strings.HasPrefix(r.Host, "127.0.0.1:") || r.URL.Path != "/otp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if current := p.lastCode(email); current != last {
			fmt.Fprint(w, current)
		}
	}))
	defer otp.Close()
	origin := "http://" + addr
	web, err := filepath.Abs(filepath.Join("..", "..", "apps", "property-manager", "web"))
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	ctx := startPMBrowser(t, addr, origin, web, p.gateway)
	browser := exec.CommandContext(ctx, "node", script)
	browser.Dir = web
	browser.Env = append(os.Environ(), "PM_TEST_ORIGIN="+origin, "PM_TEST_EMAIL="+email, "PM_TEST_OTP="+otp.URL)
	browser.Env = append(browser.Env, extra...)
	var output []byte
	finished := make(chan struct{})
	go func() { output, err = browser.CombinedOutput(); close(finished) }()
	select {
	case <-request:
		review()
		close(ready)
		<-finished
	case <-finished:
	}
	if err != nil {
		t.Fatalf("%s browser: %v\n%s", script, err, output)
	}
	t.Log(string(output))
}

func TestPropertyManagerListingBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "listing-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "exposure", []string{"property.view", "listing.manage", "listing.publish", "availability.manage", "listing.pause"})
	base := "/api/v1/owner/listings/"
	read := func(id string) map[string]any { return dataMap(t, p.asUser(m.tok, "GET", base+id, nil, ""), 200) }
	original := read(m.listingID.String())
	p.ownerCommand(m.tok, "/listings/"+m.listingID.String()+"/pause", map[string]any{"reason_code": "VIEWINGS_FULL"})
	var listing string
	runManagerWithReview(t, p, m.mgrEmail, freeAddr(t), "listing-browser.mjs", func() {
		history := firstItem(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/delegated-commands?action=LISTING_CREATE&workspace=PERSONAL", nil, ""))
		if history == nil || history["state"] != "COMMITTED" {
			t.Fatal("missing committed listing draft")
		}
		listing = history["result"].(map[string]any)["id"].(string)
		draft := read(listing)
		if draft["property_id"] != m.propertyID.String() || draft["status"] != "DRAFT" || draft["title"] != "Garden flat with study" || draft["details"].(map[string]any)["min_term_months"] != float64(12) {
			t.Fatal("draft details do not match review")
		}
		var selected []map[string]any
		for n, r := range original["media"].([]any) {
			selected = append(selected, map[string]any{"media_id": r.(map[string]any)["media_id"], "position": n, "is_cover": n == 0})
		}
		dataMap(t, p.ifMatch(m.tok, "PATCH", base+listing, int64(draft["version"].(float64)), map[string]any{"media": selected}), 200)
		dataMap(t, p.ifMatch(m.tok, "PUT", base+listing+"/pricing", 0, map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}), 200)
	}, "PM_TEST_PROPERTY="+m.propertyID.String())
	if listing == "" || read(listing)["status"] != "PUBLISHED" || read(m.listingID.String())["status"] != "PAUSED" {
		t.Fatal("wrong listing published")
	}
	if p.ownerCount(`SELECT count(*) FROM listings WHERE property_id=$1`, m.propertyID) != 2 {
		t.Fatal("a lost response duplicated the draft")
	}
}
