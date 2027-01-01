package e2e

import (
	"bytes"
	"context"
	"fmt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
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

func startPMBrowser(t *testing.T, addr, origin, web, gateway string, options ...string) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	_, port, _ := net.SplitHostPort(addr)
	server := exec.CommandContext(ctx, "node", "server.mjs")
	server.Dir = web
	server.Env = append(os.Environ(), "PM_GATEWAY="+gateway, "PM_ORIGIN="+origin, "PM_HOST=127.0.0.1", "PORT="+port)
	server.Env = append(server.Env, options...)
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
	review := make(chan chan struct{})
	inbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/approve-key" && strings.HasPrefix(r.Host, "127.0.0.1:") && r.Header.Get("X-Staff-Test") == "owner" && r.Header.Get("Origin") == "" {
			done := make(chan struct{})
			select {
			case review <- done:
				select {
				case <-done:
					w.WriteHeader(http.StatusNoContent)
				case <-r.Context().Done():
				}
			case <-r.Context().Done():
			}
			return
		}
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
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	var approved bool
visit:
	for {
		select {
		case done := <-review:
			func() {
				defer close(done)
				if approved {
					t.Fatal("duplicate key decision")
				}
				checkOwnerKeyApproval(t, m, dataMap(t, p.as(staffToken, "GET", base+"/me", nil), 200)["id"])
				approved = true
			}()
		case err := <-exited:
			if err != nil {
				t.Fatalf("staff visit failed: %v\n%s", err, out.String())
			}
			break visit
		}
	}
	if !approved {
		t.Fatal("missing owner review")
	}
	t.Log(out.String())
	if len(assigned()) != 0 {
		t.Fatal("the revoked property is still visible")
	}
	var tasks struct{ Items []fields }
	mustStatus(t, m.pm("GET", "/field-tasks?firm_id="+firm, nil), 200).data(t, &tasks)
	var task fields
	cancelled := false
	for _, v := range tasks.Items {
		if v["state"] == "COMPLETED" {
			task = v
		}
		if v["state"] == "CANCELLED" && v["property_id"] == m.propertyID {
			cancelled = true
		}
		r := p.as(staffToken, "GET", base+"/field-tasks/"+idIn(v), nil)
		if r.status != 403 && r.status != 404 {
			t.Fatalf("employee still has assigned work access %d", r.status)
		}
	}
	if len(tasks.Items) != 2 || !cancelled {
		t.Fatal("expected one cancelled duplicate and one completed visit")
	}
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

func runManagerFinance(t *testing.T, full *crossEnv, m managedAgreement, fee, handover string, net int64) {
	t.Helper()
	email := dataMap(t, m.pm("GET", "/me", nil), 200)["email"].(string)
	runWithCounterparties(t, full.platformEnv, email, freeAddr(t), "finance-browser.mjs", []counterparty{{"approve", func() string {
		verifyManagerTransfer(t, full, m, fee, net)
		return ""
	}}}, fmt.Sprintf("PM_TEST_NET=%d", net))
	request := firstItem(t, m.pm("GET", "/payouts", nil))
	if request == nil || request["obligation_id"] != fee || request["state"] != "PAID" || request["currency"] != "NGN" || request["amount_minor"] != float64(net) {
		t.Fatal("confirmed transfer did not match released earnings")
	}
	if dataMap(t, m.pm("GET", "/handover-cases/"+handover, nil), 200)["state"] != "COMPLETED" {
		t.Fatal("missing completed handover")
	}
}

// The signed personal origin publishes a real rental. Only the manager's
// browser accepts the appointment, plans the inspection and submits it.
func TestPropertyManagerDeclineBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "decline-browser" {
		t.Skip("different browser scenario")
	}
	t.Run("Owner", func(t *testing.T) {
		p := startOwnerPlatformWith(t, nil, true, true)
		m, _ := p.listingWithOffer(t, "decline", "RENT_LONG_TERM", []string{"property.view", "listing.manage"}, 0, false)
		runManagerClient(t, p, m.mgrEmail, freeAddr(t), "owner-browser.mjs", "PM_TEST_MODE=decline", "PM_TEST_SOURCE=OWNER", "PM_TEST_PROPERTY="+m.propertyID.String())
		path := "/api/v1/property-manager/owner-mandates/" + m.mandateID
		testkit.Eventually(t, 45*time.Second, func() bool {
			row := dataMap(t, p.asUser(m.mgrTok, "GET", path, nil, ""), 200)["mandate"].(map[string]any)
			return row["response"] == "DECLINE" && row["owner_status"] == "TERMINATED" && row["can_respond"] == false
		}, "Owner did not confirm the end of the proposed assignment")
		row := dataMap(t, p.asUser(m.mgrTok, "GET", path, nil, ""), 200)["mandate"].(map[string]any)
		if r := p.asUser(m.mgrTok, "POST", path+"/accept", map[string]any{"version": row["version"]}, ids.New().String()); r.status != 409 {
			t.Fatalf("decline was not final: %d", r.status)
		}
	})
	t.Run("Business", func(t *testing.T) {
		p := startCrossPlatform(t)
		b := onboardBusiness(t, p)
		b.supplyBusiness()
		m := offerToManager(t, p, b, "decline@business.cross", []string{"listings:read", "content:write"})
		runManagerClient(t, p.platformEnv, m.email, freeAddr(t), "owner-browser.mjs", "PM_TEST_MODE=decline", "PM_TEST_SOURCE=BUSINESS", "PM_TEST_PROPERTY="+b.property.String())
		path := "/api/v1/property-manager/mandates/" + m.mandate.String()
		row := dataMap(t, p.as(m.tok, "GET", path, nil), 200)["mandate"].(map[string]any)
		if row["state"] != "DECLINED" {
			t.Fatal("Business offer did not remain declined")
		}
		mustStatus(t, p.as(m.tok, "POST", path+"/accept", map[string]any{"version": row["version"]}), 409)
	})
}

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
	args := []string{"PM_TEST_SOURCE=" + source, "PM_TEST_PROPERTY=" + m.propertyID.String()}
	if source == "OWNER" {
		args = append(args, "PM_TEST_PARTY="+m.ownerID.String())
	}
	runManagerClient(t, p, m.mgrEmail, addr, "owner-browser.mjs", args...)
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
	var interactions []counterparty
	if review != nil {
		interactions = append(interactions, counterparty{"listing", func() string { review(); return "" }})
	}
	runWithCounterparties(t, p, email, addr, script, interactions, extra...)
}

// Each loopback request can only advance the prescribed sequence. The browser
// never supplies a customer id, an application id, a code or an approval.
type counterparty struct {
	phase string
	run   func() string
}

func runWithCounterparties(t *testing.T, p *platformEnv, email, addr, script string, interactions []counterparty, extra ...string) {
	type exchange struct {
		phase string
		done  chan string
	}
	request := make(chan exchange)
	scope, cancel := context.WithCancel(context.Background())

	t.Helper()
	// The replacement address has never received a sign-in code.
	last := p.lastCode(email)
	if script != "recovery-browser.mjs" && last == "" {
		last = p.capturedCode(email)
	}
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/review" && r.Method == "POST" && strings.HasPrefix(r.Host, "127.0.0.1:") && r.Header.Get("X-PM-Test") != "" {
			w.Header().Set("Cache-Control", "no-store")
			e := exchange{r.Header.Get("X-PM-Test"), make(chan string, 1)}
			select {
			case request <- e:
			case <-scope.Done():
				w.WriteHeader(503)
				return
			}
			select {
			case answer, ok := <-e.done:
				if !ok {
					w.WriteHeader(409)
				} else if answer == "" {
					w.WriteHeader(204)
				} else {
					fmt.Fprint(w, answer)
				}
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
loop:
	for {
		select {
		case e := <-request:
			if len(interactions) == 0 || e.phase != interactions[0].phase {
				close(e.done)
				continue
			}
			e.done <- interactions[0].run()
			interactions = interactions[1:]
		case <-finished:
			break loop
		}
	}
	if err == nil && len(interactions) > 0 {
		t.Fatal("missing counterparty step", interactions[0].phase)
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

func TestPropertyManagerViewingBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "viewing-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "admission", []string{"property.view", "listing.manage", "viewings.manage", "applications.review", "applications.decide"})
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	signed := func(method, path string, body any, status int) map[string]any {
		return p.checked(p.actor(platform.MarketplaceService, customer, method, path, body), status)
	}
	policy := map[string]any{"criteria": []map[string]any{{"type": "MAX_OCCUPANTS", "int_value": 3}}}
	p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/properties/"+m.propertyID.String()+"/screening-policies", policy, ids.New().String()), 201)
	inquiry := idOf(signed("POST", "/inquiries", map[string]any{"listing_id": m.listingID, "customer_display_name": "Test Tenant", "external_ref": ids.New().String(), "occupants": 2}, 201))
	p.ownerCommand(m.tok, "/inquiries/"+inquiry+"/qualify", map[string]any{"outcome": "QUALIFIED", "budget_within_range": true, "term_months": 12})
	start := time.Now().UTC().Add(48 * time.Hour).Truncate(time.Hour)
	slot := p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/viewing-slots", map[string]any{"listing_id": m.listingID, "starts_at": start, "ends_at": start.Add(time.Hour), "mode": "PHYSICAL", "capacity": 1}, ids.New().String()), 201)
	visit := idOf(signed("POST", "/viewings", map[string]any{"listing_id": m.listingID, "inquiry_id": inquiry, "customer_display_name": "Test Tenant", "mode": "PHYSICAL", "slot_id": idOf(slot)}, 201))
	var application string
	read := func(path string) map[string]any {
		return dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/"+path, nil, ""), 200)
	}
	runWithCounterparties(t, p, m.mgrEmail, freeAddr(t), "viewing-browser.mjs", []counterparty{
		{"admission", func() string {
			access := signed("GET", "/viewings/"+visit+"/access", nil, 200)
			code, _ := access["access_code"].(string)
			if len(code) != 6 || access["status"] != "CONFIRMED" {
				t.Fatal("missing confirmed customer admission")
			}
			return code
		}},
		{"apply", func() string {
			current := read("viewings/" + visit)
			if current["status"] != "COMPLETED" || current["access_code_issued"] != false || current["inquiry_id"] != inquiry {
				t.Fatal("viewing was not completed for this inquiry")
			}
			for _, action := range []string{"VIEWING_CONFIRM", "VIEWING_ATTEND"} {
				c := firstItem(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/delegated-commands?action="+action+"&workspace=PERSONAL", nil, ""))
				if c["state"] != "COMMITTED" || c["payload"].(map[string]any)["access_code"] != nil || c["result"].(map[string]any)["access_code"] != nil {
					t.Fatal("invalid receipt or visitor code retained")
				}
			}
			application = idOf(signed("POST", "/applications", map[string]any{"listing_id": m.listingID, "inquiry_id": inquiry, "term_months": 12, "consent": true, "occupants": 2, "participants": []map[string]any{{"role": "PRIMARY", "display_name": "Test Tenant"}}}, 201))
			return ""
		}},
		{"approve", func() string {
			a := read("applications/" + application)
			if a["status"] != "UNDER_REVIEW" || a["inquiry_id"] != inquiry || len(a["screening_results"].([]any)) != 2 {
				t.Fatal("missing screening review")
			}
			stale := p.pmCommand(t, m, "APPLICATION_RECOMMEND", map[string]any{"application_id": application, "version": a["version"], "screening_count": 1, "criterion": "MAX_OCCUPANTS", "outcome": "UNKNOWN"}, "")
			if stale["state"] != "CONFLICT" || stale["reason_code"] != "VERSION_CONFLICT" {
				t.Fatal("stale screening update accepted")
			}
			var pending map[string]any
			testkit.Eventually(t, 30*time.Second, func() bool {
				var list []map[string]any
				p.asUser(m.tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "").data(t, &list)
				if len(list) == 1 && list[0]["action"] == "APPLICATION_DECIDE" {
					pending = list[0]
				}
				return pending != nil
			}, "owner did not receive decision request")
			terms := pending["payload"].(map[string]any)
			if terms["decision"] != "APPROVED" || terms["application_id"] != application || terms["version"] != a["version"] || terms["screening_count"] != float64(2) {
				t.Fatal("approval was not bound to the reviewed record")
			}
			id := idOf(pending)
			p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/manager-approval-requests/"+id+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}, ids.New().String()), 200)
			testkit.Eventually(t, 30*time.Second, func() bool {
				return dataMap(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/approval-requests/"+id, nil, ""), 200)["state"] == "APPROVED"
			}, "approval readback missing")
			if read("applications/" + application)["status"] != "UNDER_REVIEW" {
				t.Fatal("approval executed decision")
			}
			return ""
		}},
	}, "PM_TEST_PROPERTY="+m.propertyID.String())
	a := read("applications/" + application)
	if a["status"] != "APPROVED" || len(a["decisions"].([]any)) != 1 {
		t.Fatal("application decision not recorded exactly once")
	}
	late := p.pmCommand(t, m, "APPLICATION_RECOMMEND", map[string]any{"application_id": application, "version": a["version"], "screening_count": 2, "criterion": "MAX_OCCUPANTS", "outcome": "NOT_MET"}, "")
	if late["state"] != "CONFLICT" || late["reason_code"] != "INVALID_TRANSITION" {
		t.Fatal("closed application accepted screening changes")
	}
	if p.ownerCount("SELECT count(*) FROM delegated_command_receipts WHERE property_id=$1 AND result ? 'access_code'", m.propertyID) != 0 {
		t.Fatal("source receipt retained a visitor code")
	}
}

func TestPropertyManagerCollectionsBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "tenancy-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformOpts(t, map[string]string{pmCanonicalFixture: "1", ownerDepositFixture: "1"}, true, true, true)
	m := p.managedListing(t, "rental", []string{"property.view", "agreements.manage", "tenancy.manage", "rent.view"})
	exerciseManagerLease(t, p, m, "PLATFORM", true)
}

func TestPropertyManagerTenancyBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "tenancy-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformOpts(t, map[string]string{pmCanonicalFixture: "1", ownerDepositFixture: "1"}, true, true, true)
	m := p.managedListing(t, "rental", []string{"property.view", "agreements.manage", "tenancy.manage", "notices.issue", "rent.view"})
	exerciseManagerLease(t, p, m, "OFF_PLATFORM", true)
}

func runTenancyBrowser(t *testing.T, p *platformEnv, m managedListing, admin, customer serviceauth.Delegation, tenancy string) {
	path := "/tenancies/" + tenancy
	nt := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/notice-templates", map[string]any{"code": "PM_TEST_BROWSER", "country": "NG", "notice_type": "TERMINATION", "title": "Test notice for this journey only", "min_notice_days": 0}), 201)
	owner := func(uri string) map[string]any {
		return dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner"+uri, nil, ""), 200)
	}
	photo := owner("/listings/" + m.listingID.String())["media"].([]any)[0].(map[string]any)["media_id"]
	checklist := func(phase string) {
		base := path + "/" + phase + "-checklist"
		p.ownerCommand(m.tok, base+"/items", map[string]any{"items": []map[string]any{{"room": "Entry", "item": "Door", "condition": "GOOD", "media_ids": []any{photo}}}})
		p.ownerCommand(m.tok, base+"/submit", nil)
		p.checked(p.actor(platform.MarketplaceService, customer, "POST", base+"/customer-response", map[string]any{"decision": "ACKNOWLEDGE"}), 200)
	}
	var notice string
	approve := func(action, stage string) string {
		var pending map[string]any
		testkit.Eventually(t, 30*time.Second, func() bool {
			var list []map[string]any
			p.asUser(m.tok, "GET", "/api/v1/owner/manager-approval-requests?property_id="+m.propertyID.String(), nil, "").data(t, &list)
			for _, a := range list {
				if a["action"] == action && a["state"] == "PENDING" {
					pending = a
				}
			}
			return pending != nil
		}, "owner approval missing for %s", stage)
		terms := pending["payload"].(map[string]any)
		if terms["tenancy_id"] != tenancy || terms["version"] != owner(path)["version"] {
			t.Fatal("unbound tenancy approval")
		}
		if stage == "COMPLETE" {
			if terms["return_to_market"] != false || terms["action"] != "COMPLETE" || terms["move_out_version"] == nil {
				t.Fatal("unexpected availability request")
			}
			r := p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/delegated-commands", map[string]any{"action": action, "mandate_source": "OWNER", "mandate_id": m.mandateID, "payload": terms}, ids.New().String())
			mustStatus(t, r, 409)
		} else if terms["stage"] != stage || terms["notice_type"] != "TERMINATION" || terms["template_id"] != idOf(nt) || terms["summary"] != "Test tenancy notice" {
			t.Fatal("incorrect notice review")
		}
		if stage == "ISSUE" {
			notice = terms["notice_id"].(string)
			if p.ownerCount("SELECT count(*) FROM notices WHERE id=$1 AND tenancy_id=$2 AND status='DRAFT'", notice, tenancy) != 1 {
				t.Fatal("draft was issued before separate approval")
			}
		}
		id := idOf(pending)
		p.checked(p.asUser(m.tok, "POST", "/api/v1/owner/manager-approval-requests/"+id+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}, ids.New().String()), 200)
		testkit.Eventually(t, 30*time.Second, func() bool {
			return dataMap(t, p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/approval-requests/"+id, nil, ""), 200)["state"] == "APPROVED"
		}, "missing approval readback")
		return ""
	}
	runWithCounterparties(t, p, m.mgrEmail, freeAddr(t), "tenancy-browser.mjs", []counterparty{
		{"entry", func() string {
			if owner(path)["status"] != "ACTIVE" {
				t.Fatal("tenancy not active")
			}
			checklist("move-in")
			return ""
		}},
		{"draft", func() string { return approve("TENANCY_NOTICE", "DRAFT") }},
		{"issue", func() string { return approve("TENANCY_NOTICE", "ISSUE") }},
		{"acknowledge", func() string {
			p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/notices/"+notice+"/customer-action", map[string]any{"action": "ACKNOWLEDGE"}), 200)
			if owner(path)["status"] != "TERMINATION_PENDING" {
				t.Fatal("notice did not take effect")
			}
			return ""
		}},
		{"inspection", func() string {
			if owner(path)["status"] != "MOVE_OUT_PENDING" {
				t.Fatal("move-out not started")
			}
			checklist("move-out")
			return ""
		}},
		{"complete", func() string { return approve("TENANCY_MOVE_OUT", "COMPLETE") }},
	}, "PM_TEST_PROPERTY="+m.propertyID.String())
	if owner(path)["status"] != "ENDED" || p.ownerCount("SELECT count(*) FROM move_out_cases WHERE tenancy_id=$1 AND status='COMPLETED' AND owner_confirmed_at IS NOT NULL AND return_to_market=false AND keys_returned_at IS NOT NULL", tenancy) != 1 {
		t.Fatal("final occupancy or availability choice was lost")
	}
}

// The owner acts in a separate signed session. The manager browser gets
// neither the owner's credentials nor a way to choose the approved terms.
func checkOwnerKeyApproval(t *testing.T, m managedAgreement, recipient any) {
	t.Helper()
	var pending map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		var list []map[string]any
		mustStatus(t, m.owner("GET", "/manager-approval-requests?property_id="+m.propertyID, nil), 200).data(t, &list)
		var withdrawn bool
		pending = nil
		for _, a := range list {
			if a["action"] != "ACCESS_KEY_TRANSFER" {
				continue
			}
			switch a["state"] {
			case "WITHDRAWN":
				withdrawn = true
			case "PENDING":
				if pending != nil {
					t.Fatal("duplicate pending transfer")
				}
				pending = a
			}
		}
		return pending != nil && withdrawn
	}, "owner must see the withdrawn request and its replacement")
	key := firstItem(t, m.pm("GET", "/keys", nil))
	payload := pending["payload"].(map[string]any)
	if key == nil || key["property_id"] != m.propertyID || key["state"] != "IN_CUSTODY" || key["label"] != "Balcony access card" || key["custodian_id"] != m.mgrID.String() || payload["key_id"] != key["id"] || payload["version"] != key["version"] || recipient == nil || payload["to"] != recipient {
		t.Fatal("wrong key, version or recipient")
	}
	id := idOf(pending)
	mustStatus(t, m.owner("POST", "/manager-approval-requests/"+id+"/decision", map[string]any{"decision": "APPROVE", "version": pending["version"]}), 200)
	testkit.Eventually(t, 30*time.Second, func() bool {
		return dataMap(t, m.pm("GET", "/approval-requests/"+id, nil), 200)["state"] == "APPROVED"
	}, "approval not visible in PM")
}
