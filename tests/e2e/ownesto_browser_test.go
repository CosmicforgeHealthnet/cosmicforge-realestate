package e2e

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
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
	schema, err := os.ReadFile(filepath.Join(web, "db", "001_browser_sessions.sql"))
	if err != nil {
		t.Fatal(err)
	}
	sessions := testkit.NewDatabase(t, nil, string(schema))
	secret := hex.EncodeToString(security.RandomBytes(32))
	email := "ownesto-" + ids.New().String() + "@browser.cross"
	market := p.linker(platform.DomainMarketplace, "linked-"+email)
	manager, _ := p.domainUser(platform.DomainPropertyManager, "pm-"+email)
	publishManagerProfile(t, p, manager, "Ikeja Lettings")
	visitor := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	// Only the isolated administrative fixture can publish a template. The
	// browser must still upload a scanned document for the draft and each signer.
	p.checked(p.actor(platform.AdminService, serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}, "POST", "/admin/agreement-templates", map[string]any{
		"code": "TEST_BROWSER_RENT", "country": "NG", "agreement_kind": "RESIDENTIAL_LEASE",
		"title": "Test lease for browser journey only", "document_media_id": ids.New(), "clauses": []any{},
	}), 201)
	// A separate test principal supplies the issued quote. Its token stays in Go.
	law := p.expert("law-" + email)
	law.qualify("LAWYER")
	offering := law.draft("TITLE_SEARCH")
	law.ok("POST", "/offerings/"+offering+"/publish", nil)
	successor := p.expert("successor-" + email)
	successor.qualify("LAWYER")
	nextOffering := idIn(successor.ok("POST", "/offerings", fields{"service": "TITLE_SEARCH", "title": "Independent successor review", "description": "An independent second review of the property title.", "jurisdictions": []string{"NG"}, "languages": []string{"en"}, "fee_basis": "FIXED", "fee_from_minor": 5000000, "currency": "NGN", "turnaround_days": 10}))
	successor.ok("POST", "/offerings/"+nextOffering+"/publish", nil)
	type professionalStep struct {
		path string
		id   string
		done chan struct{}
	}
	proposal := make(chan professionalStep)
	otp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (r.URL.Path == "/professional-offer" || r.URL.Path == "/professional-change" || r.URL.Path == "/successor-offer" || r.URL.Path == "/successor-begin" || r.URL.Path == "/manager-sign" || r.URL.Path == "/manager-amend" || r.URL.Path == "/manager-report") {
			raw, err := io.ReadAll(io.LimitReader(r.Body, 37))
			id, parseErr := ids.ParseV7(string(raw))
			if err != nil || parseErr != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			step := professionalStep{r.URL.Path, id.String(), make(chan struct{})}
			select {
			case proposal <- step:
			case <-r.Context().Done():
				return
			}
			select {
			case <-step.done:
				w.WriteHeader(http.StatusCreated)
			case <-r.Context().Done():
			}
			return
		}
		// Only the inbound customer action is simulated by the signed
		// Marketplace fixture. The browser has no service credentials.
		if r.Method == http.MethodPost && r.URL.Path == "/marketplace-link" {
			body, err := io.ReadAll(io.LimitReader(r.Body, 11))
			if err != nil || len(body) != 10 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			form := toOther(&linker{domain: platform.DomainPropertyOperations, id: string(body)}, "id")
			res := p.linkCall(market, "POST", "/link-requests", form, "e2e-"+ids.New().String())
			w.WriteHeader(res.status)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/marketplace-buy" || r.URL.Path == "/marketplace-balance" || r.URL.Path == "/marketplace-works" || r.URL.Path == "/marketplace-conversation" || r.URL.Path == "/marketplace-application" || r.URL.Path == "/marketplace-accept" || r.URL.Path == "/marketplace-confirm-signature") {
			body, err := io.ReadAll(io.LimitReader(r.Body, 37))
			id, invalid := ids.Parse(string(body))
			if err != nil || invalid != nil || len(body) != 36 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/marketplace-conversation" || r.URL.Path == "/marketplace-works" {
				token, authErr := p.signers[platform.MarketplaceService].TokenFor(string(platform.PropertyOperationsService), visitor)
				if authErr != nil {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				desk := p.internal[platform.PropertyOperationsService] + "/internal/v1/property-operations/desk/"
				if r.URL.Path == "/marketplace-works" {
					request := send(t, "POST", desk+"works-permissions", token, "", map[string]any{
						"tenancy_id": id, "works": "Fit reversible shelves in the study.",
					}, ids.New().String())
					w.WriteHeader(request.status)
					return
				}
				opened := send(t, "POST", desk+"conversations", token, "", map[string]any{
					"source_domain": "individual-owner", "kind": "viewing", "record_id": id,
					"customer_name": "Test Visitor", "text": "Could you confirm the floor plan?",
				}, ids.New().String())
				if opened.status != http.StatusCreated {
					t.Logf("Marketplace conversation creation returned %d", opened.status)
					w.WriteHeader(opened.status)
					return
				}
				review := send(t, "POST", desk+"reviews", token, "", map[string]any{
					"source_domain": "individual-owner", "kind": "viewing", "record_id": id,
					"overall": 4, "accuracy": 5, "body": "Helpful viewing and clear directions.",
				}, ids.New().String())
				w.WriteHeader(review.status)
				return
			}
			if r.URL.Path == "/marketplace-buy" {
				res := p.actor(platform.MarketplaceService, visitor, "POST", "/sale-offers", map[string]any{
					"listing_id": id, "buyer_display_name": "Test Buyer", "amount_minor": 9000000000,
					"currency": "NGN", "financing": "CASH", "proof_of_funds_ref": "Synthetic test only",
				})
				w.WriteHeader(res.status)
				return
			}
			if r.URL.Path == "/marketplace-balance" {
				res := p.actor(platform.MarketplaceService, visitor, "POST", "/transactions/sales/"+id.String()+"/customer-action", map[string]any{"action": "CONFIRM_MILESTONE", "milestone_code": "BALANCE_PAYMENT"})
				w.WriteHeader(res.status)
				return
			}
			if r.URL.Path == "/marketplace-confirm-signature" {
				res := p.actor(platform.MarketplaceService, visitor, "POST", "/agreements/"+id.String()+"/customer-action", map[string]any{"action": "CONFIRM_SIGNATURE"})
				w.WriteHeader(res.status)
				return
			}
			if r.URL.Path == "/marketplace-accept" {
				res := p.actor(platform.MarketplaceService, visitor, "POST", "/offers/"+id.String()+"/response", map[string]any{"decision": "ACCEPT"})
				w.WriteHeader(res.status)
				return
			}
			res := p.actor(platform.MarketplaceService, visitor, "POST", "/applications", map[string]any{
				"listing_id": id, "consent": true, "term_months": 12,
				"participants": []map[string]any{{"role": "PRIMARY", "display_name": "Test Applicant"}},
			})
			w.WriteHeader(res.status)
			return
		}
		if r.Method == http.MethodPost && (r.URL.Path == "/marketplace-visit" || r.URL.Path == "/marketplace-arrival") {
			body, err := io.ReadAll(io.LimitReader(r.Body, 37))
			id, invalid := ids.Parse(string(body))
			if err != nil || invalid != nil || len(body) != 36 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/marketplace-arrival" {
				res := p.actor(platform.MarketplaceService, visitor, "GET", "/viewings/"+id.String()+"/access", nil)
				var access struct {
					Data struct {
						Code string `json:"access_code"`
					} `json:"data"`
				}
				if res.status != http.StatusOK || json.Unmarshal(res.body, &access) != nil || len(access.Data.Code) != 6 {
					w.WriteHeader(http.StatusConflict)
					return
				}
				w.Header().Set("Cache-Control", "no-store")
				fmt.Fprint(w, access.Data.Code)
				return
			}
			start := time.Now().UTC().Add(72 * time.Hour).Truncate(time.Hour)
			request := p.actor(platform.MarketplaceService, visitor, "POST", "/viewings", map[string]any{
				"listing_id": id, "customer_display_name": "Test Visitor", "mode": "PHYSICAL",
				"starts_at": start, "ends_at": start.Add(time.Hour),
			})
			w.WriteHeader(request.status)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/marketplace-stay" {
			body, err := io.ReadAll(io.LimitReader(r.Body, 37))
			listing, invalid := ids.Parse(string(body))
			if err != nil || invalid != nil || len(body) != 36 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			// This fixture represents only the inbound guest. All host actions run through the browser.
			today := time.Now().In(time.FixedZone("Lagos", 3600))
			request := p.actor(platform.MarketplaceService, visitor, "POST", "/customer-shortlet-bookings", map[string]any{
				"listing_id": listing, "check_in": today.Format(time.DateOnly), "check_out": today.AddDate(0, 0, 2).Format(time.DateOnly), "guests": 1,
				"guest_list": []map[string]any{{"display_name": "Test Stay Guest", "primary": true}},
			})
			w.WriteHeader(request.status)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/marketplace-inquiry" {
			body, err := io.ReadAll(io.LimitReader(r.Body, 37))
			listing, invalid := ids.Parse(string(body))
			if err != nil || invalid != nil || len(body) != 36 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
			created := p.actor(platform.MarketplaceService, customer, "POST", "/inquiries", map[string]any{
				"listing_id": listing, "customer_display_name": "Test Tenant", "external_ref": ids.New().String(), "occupants": 1,
			})
			w.WriteHeader(created.status)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/rotate" {
			affected, err := sessions.Pool.Exec(r.Context(), "UPDATE ownesto_browser_sessions SET refresh_after = now() WHERE version=0 AND refreshing_at IS NULL")
			if err != nil || affected.RowsAffected() != 1 {
				w.WriteHeader(http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodGet || r.URL.Path != "/otp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		recipient := email
		if r.URL.Query().Get("purpose") == "link" {
			recipient = "alternate-" + email
		} else if r.URL.Query().Get("purpose") == "recover" {
			recipient = "recovered-" + email
		} else if r.URL.Query().Get("purpose") == "phone" {
			recipient = testPhone(email)
		}
		code := p.lastCode(recipient)
		if code == "" || code == r.URL.Query().Get("previous") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		fmt.Fprint(w, code)
	}))
	t.Cleanup(otp.Close)

	// The single browser exercises account recovery and cross-service lifecycles
	// on two Next workers. Bound the entire suite independently of the shorter
	// deadlines on each interaction and service call.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	logFile, err := os.Create(filepath.Join(t.TempDir(), "ownesto-next.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer logFile.Close()
	replica := freeAddr(t)
	for _, address := range []string{addr, replica} {
		_, port, _ := net.SplitHostPort(address)
		base := "http://" + address
		next := exec.CommandContext(ctx, "node", filepath.Join("node_modules", "next", "dist", "bin", "next"), "start", "-H", "127.0.0.1", "-p", port)
		next.Dir = web
		next.Env = append(os.Environ(), "PO_GATEWAY_URL="+p.gateway, "OWNESTO_WEB_ORIGIN="+base, "OWNESTO_SESSION_DATABASE_URL="+sessions.URL, "OWNESTO_SESSION_KEY="+secret, "NEXT_TELEMETRY_DISABLED=1", "OWNESTO_PRIVACY_VERSION=test-v1", "OWNESTO_PRIVACY_NOTICE=Synthetic notice for isolated process tests. No marketing or analytics provider runs in this test.")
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
			r, err := client.Get(base)
			if err != nil {
				return false
			}
			r.Body.Close()
			return r.StatusCode == http.StatusOK
		})

	}
	browser := exec.CommandContext(ctx, "node", filepath.Join("e2e", "signed-gateway-registration.mjs"))
	browser.Dir = web
	browser.Env = append(os.Environ(), "OWNESTO_TEST_ORIGIN="+origin, "OWNESTO_TEST_REPLICA=http://"+replica, "OWNESTO_TEST_OTP="+otp.URL, "OWNESTO_TEST_EMAIL="+email, "OWNESTO_TEST_PHONE="+testPhone(email), "OWNESTO_TEST_VISITOR="+visitor.ActorID.String(), "OWNESTO_TEST_CONTRACTOR="+ids.New().String(), "OWNESTO_TEST_INSPECTOR="+ids.New().String())
	type outcome struct {
		output []byte
		err    error
	}
	finished := make(chan outcome, 1)
	go func() {
		output, err := browser.CombinedOutput()
		finished <- outcome{output, err}
	}()
	// Keep test assertions on the test goroutine and issue exactly one quote.
	didQuote, didChange := false, false
	var successorRequest, successorMandate, managerAgreement string
	pm := func(method, path string, body any) map[string]any {
		return dataMap(t, p.as(manager, method, "/api/v1/property-manager"+path, body), http.StatusOK)
	}
	for browser != nil {
		select {
		case result := <-finished:
			if result.err != nil {
				t.Fatalf("production browser flow: %v\n%s", result.err, result.output)
			}
			browser = nil
		case step := <-proposal:
			if step.path == "/manager-sign" {
				if managerAgreement != "" {
					t.Fatal("duplicate manager acceptance")
				}
				path := "/appointment-requests/" + step.id
				request := pm("GET", path, nil)
				accepted := pm("POST", path+"/accept", fields{"version": request["version"]})
				managerAgreement = accepted["agreement_id"].(string)
				agreement := pm("GET", "/agreements/"+managerAgreement, nil)
				pm("POST", "/agreements/"+managerAgreement+"/accept", fields{"digest": agreement["digest"]})
			} else if step.path == "/manager-report" {
				if managerAgreement == "" || step.id != managerAgreement {
					t.Fatal("manager agreement mismatch")
				}
				var mandate map[string]any
				testkit.Eventually(t, 45*time.Second, func() bool {
					mandate = firstItem(t, p.as(manager, "GET", "/api/v1/property-manager/owner-mandates", nil))
					return mandate != nil && mandate["agreement_id"] == managerAgreement
				}, "active mandate did not reach the manager")
				now := time.Now().UTC()
				report := dataMap(t, p.as(manager, "POST", "/api/v1/property-manager/reports", fields{"mandate_source": "OWNER", "mandate_id": mandate["id"], "kind": "MONTHLY",
					"window_start": now.Add(-30 * 24 * time.Hour), "window_end": now, "summary": "Review the synthetic inspection record"}), 201)
				pm("POST", "/reports/"+report["id"].(string)+"/submit", fields{"version": report["version"]})
				dataMap(t, p.as(manager, "POST", "/api/v1/property-manager/fees/additional-services", fields{"agreement_id": managerAgreement, "description": "Synthetic inspection", "currency": "NGN", "amount_minor": 300000}), 201)
			} else if step.path == "/manager-amend" {
				if managerAgreement == "" {
					t.Fatal("missing manager agreement")
				}
				path := "/agreements/" + managerAgreement + "/amendments/" + step.id
				change := pm("GET", path, nil)
				pm("POST", path+"/accept", fields{"digest": change["digest"]})
			} else if step.path == "/successor-offer" {
				if !didChange || successorRequest != "" {
					t.Fatal("unexpected successor request")
				}
				successor.quote(step.id, 5000000)
				successorRequest = step.id
			} else if step.path == "/successor-begin" {
				if successorRequest == "" || successorMandate != "" {
					t.Fatal("unexpected successor mandate")
				}
				record := successor.ok("GET", "/mandates/"+step.id, nil)
				if record["request_id"] != successorRequest {
					t.Fatal("wrong successor request")
				}
				successorMandate = successor.begins(record)
				successor.ok("POST", "/bookings", fields{"mandate_id": successorMandate, "kind": "SITE_VISIT", "mode": "IN_PERSON", "title": "Review site boundaries", "local_start": time.Now().UTC().AddDate(0, 0, 14).Format(time.DateOnly) + "T10:00", "timezone": "Africa/Lagos", "minutes": 45})
			} else if step.path == "/professional-offer" {
				if didQuote {
					t.Fatal("duplicate professional quote request")
				}
				law.quote(step.id, 5000000)
				didQuote = true
			} else {
				if !didQuote || didChange {
					t.Fatal("unexpected professional change request")
				}
				mandate := law.ok("GET", "/mandates/"+step.id, nil)
				active := law.begins(mandate)
				law.invoice(active, 5000000)
				law.ok("POST", "/mandates/"+active+"/evidence/requests", fields{"from": "CLIENT", "items": []any{fields{"category": "SURVEY", "label": "Survey drawing", "confidentiality": "STANDARD", "required": true}}})
				law.report(active, "TITLE_REPORT", "TITLE_SEARCH", fields{"case_id": law.title(active)})
				law.ok("POST", "/mandates/"+active+"/questions", fields{"question": "Which registry should we check first?"})
				law.ok("POST", "/mandates/"+active+"/changes", fields{"kind": "SCOPE", "description": "Include a separate registry index in the signed report."})
				didChange = true
			}
			close(step.done)
		}
	}
	if managerAgreement == "" {
		t.Fatal("manager signature path was not exercised")
	}
	if !didQuote || !didChange || successorMandate == "" {
		t.Fatal("professional appointment and change path was not exercised")
	}
	var count int
	if err := sessions.Pool.QueryRow(ctx, "SELECT count(*) FROM ownesto_browser_sessions").Scan(&count); err != nil || count != 0 {
		t.Fatal("web session still present after logout")
	}
	t.Log("Browser registration, cross-worker session rotation, identity evidence, personal dashboard, listings, maintenance, tenancy, short-let checkout, turnover, damage claim, professional quote and mandate, company creation, verified phone sign-in and recovery cancellation passed through the signed gateway")
}
