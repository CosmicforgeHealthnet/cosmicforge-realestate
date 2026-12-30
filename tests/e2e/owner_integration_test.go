package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Owner consumer durable names (individual-owner-service §10.1).
const (
	ownerManagerConsumer      = "individual-owner-service--property-manager"
	ownerArtisanConsumer      = "individual-owner-service--artisan"
	ownerProfessionalConsumer = "individual-owner-service--professional-services"
	ownerMarketplaceConsumer  = "individual-owner-service--marketplace"
)

// domainAccount registers an account of a domain service through the gateway
// (its own issuer) and returns its access token and account id.
func (p *platformEnv) domainAccount(domain platform.Domain, email string) (string, ids.ID) {
	p.t.Helper()
	switch domain {
	case platform.DomainPropertyManager:
		return p.managerSignUp(email)
	case platform.DomainProfessionalServices:
		return p.codeSignUp("/api/v1/professional-services", email)
	}
	return p.codeSignUp("/api/v1/"+string(domain), email)
}

// testPhone derives a distinct, well-formed number from an address.
func testPhone(email string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(email))
	return fmt.Sprintf("+23480%08d", h.Sum32()%100_000_000)
}

// codeSignUp registers with email and phone; the one-time code is read from
// the real notification-service delivery capture.
func (p *platformEnv) codeSignUp(prefix, email string) (string, ids.ID) {
	p.t.Helper()
	old := p.lastCode(email) // the address may have an account in another application
	r := send(p.t, "POST", p.gateway+prefix+"/auth/register", "", "", map[string]any{"email": email, "phone": testPhone(email), "display_name": "E2E " + strings.Split(email, "@")[0]}, "reg-"+ids.New().String())
	if r.status != 202 {
		p.t.Fatalf("register %s %d %s", email, r.status, r.body)
	}
	return p.enterCode(prefix, r, p.freshCode(email, old))
}

// codeSignIn signs in to an existing account with a fresh code.
func (p *platformEnv) codeSignIn(prefix, email string) (string, ids.ID) {
	p.t.Helper()
	old := p.capturedCode(email)
	var r response
	// The address may still be inside its resend cooldown.
	eventually(p.t, 90*time.Second, "sign-in code accepted for "+email, func() bool {
		r = send(p.t, "POST", p.gateway+prefix+"/auth/login", "", "", map[string]any{"email": email}, "")
		if r.status != 202 && r.status != 429 {
			p.t.Fatalf("login %s %d %s", email, r.status, r.body)
		}
		return r.status == 202
	})
	return p.enterCode(prefix, r, p.freshCode(email, old))
}

// freshCode waits for a code that replaces old.
func (p *platformEnv) freshCode(destination, old string) (code string) {
	p.t.Helper()
	eventually(p.t, 30*time.Second, "a fresh code for "+destination, func() bool { code = p.capturedCode(destination); return code != old })
	return code
}

func (p *platformEnv) enterCode(prefix string, r response, code string) (string, ids.ID) {
	p.t.Helper()
	var ch struct {
		ChallengeID ids.ID `json:"challenge_id"`
	}
	r.data(p.t, &ch)
	v := send(p.t, "POST", p.gateway+prefix+"/auth/otp/verify", "", "", map[string]any{"challenge_id": ch.ChallengeID, "code": code}, "")
	if v.status != 200 {
		p.t.Fatalf("verify %d %s", v.status, v.body)
	}
	var tok struct {
		AccountID   ids.ID `json:"account_id"`
		AccessToken string `json:"access_token"`
	}
	v.data(p.t, &tok)
	return tok.AccessToken, tok.AccountID
}

// managerSignUp registers a property manager through the gateway with the
// passwordless flow: the one-time code is read from the real
// notification-service delivery capture.
func (p *platformEnv) managerSignUp(email string) (string, ids.ID) {
	p.t.Helper()
	base := p.gateway + "/api/v1/property-manager"
	old := p.lastCode(email) // the address may have an account in another application
	r := send(p.t, "POST", base+"/auth/register", "", "", map[string]any{"email": email, "phone": testPhone(email), "display_name": "E2E " + strings.Split(email, "@")[0], "account_type": "INDEPENDENT_MANAGER"}, "")
	if r.status != 202 {
		p.t.Fatalf("register %s %d %s", email, r.status, r.body)
	}
	var ch struct {
		ChallengeID ids.ID `json:"challenge_id"`
	}
	r.data(p.t, &ch)
	v := send(p.t, "POST", base+"/auth/otp/verify", "", "", map[string]any{"challenge_id": ch.ChallengeID, "code": p.freshCode(email, old)}, "")
	if v.status != 200 {
		p.t.Fatalf("verify %s %d %s", email, v.status, v.body)
	}
	var tok struct {
		AccountID   ids.ID `json:"account_id"`
		AccessToken string `json:"access_token"`
	}
	v.data(p.t, &tok)
	return tok.AccessToken, tok.AccountID
}

// restartProcess kills a process (crash, no graceful shutdown) and starts
// it again with the same binary and environment.
func (p *platformEnv) restartProcess(name, readyURL string) {
	p.t.Helper()
	for i, pr := range p.procs {
		if pr.name != name {
			continue
		}
		_ = pr.cmd.Process.Kill()
		_ = pr.cmd.Wait()
		cmd := exec.Command(pr.cmd.Path, pr.cmd.Args[1:]...)
		cmd.Env = pr.cmd.Env
		cmd.Stdout, cmd.Stderr = lockedWriter{pr.mu, pr.out}, lockedWriter{pr.mu, pr.out}
		if err := cmd.Start(); err != nil {
			p.t.Fatal(err)
		}
		pr.cmd = cmd
		p.procs[i] = pr
		if readyURL != "" {
			waitReady(p.t, readyURL)
		}
		return
	}
	p.t.Fatalf("process %s missing", name)
}

// killProcess crashes a process; restartProcess starts it again.
func (p *platformEnv) killProcess(name string) {
	p.t.Helper()
	for _, pr := range p.procs {
		if pr.name == name {
			_ = pr.cmd.Process.Kill()
			_ = pr.cmd.Wait()
			return
		}
	}
	p.t.Fatalf("process %s missing", name)
}

// workerAddr returns the HTTP_ADDR of a running worker process.
func (p *platformEnv) workerAddr(name string) string {
	for _, pr := range p.procs {
		if pr.name == name {
			for _, kv := range pr.cmd.Env {
				if v, ok := strings.CutPrefix(kv, "HTTP_ADDR="); ok {
					return "http://" + v
				}
			}
		}
	}
	p.t.Fatalf("process %s missing", name)
	return ""
}

func (p *platformEnv) ownerCount(query string, args ...any) int {
	p.t.Helper()
	var n int
	if err := p.ownerDB.Pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		p.t.Fatal(err)
	}
	return n
}

// marketListingStatus is Marketplace's own projection of an owner listing
// ("" while it has not arrived).
func (p *platformEnv) marketListingStatus(listingID any) string {
	p.t.Helper()
	var s string
	err := p.marketDB.Pool.QueryRow(context.Background(), `SELECT status FROM owner_listings WHERE listing_id=$1`, listingID).Scan(&s)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		p.t.Fatal(err)
	}
	return s
}

func dataMap(t *testing.T, r response, want int) map[string]any {
	t.Helper()
	if r.status != want {
		t.Fatalf("HTTP want %d got %d: %s", want, r.status, r.body)
	}
	var env struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(r.body, &env); err != nil {
		t.Fatal(err)
	}
	return env.Data
}

func firstItem(t *testing.T, r response) map[string]any {
	t.Helper()
	items, _ := dataMap(t, r, 200)["items"].([]any)
	if len(items) == 0 {
		return nil
	}
	return items[0].(map[string]any)
}

// TestOwnerConsumedFamiliesLiveAcrossRealProducers certifies Individual
// Owner consumed event families 4-7 with real processes: the owner, the
// real property-manager, artisan, professional-services and marketplace
// services (each api + worker with its own PostgreSQL database), the real
// verification, media and notification services, the gateway and one
// JetStream broker. Every effect crosses JetStream in both directions; no
// signed simulator stands in for a producer.
func TestOwnerConsumedFamiliesLiveAcrossRealProducers(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	ctx := context.Background()
	tok, _ := p.activeOwner(t)
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }

	// Domain accounts exist before the owner names them.
	mgrTok, mgrID := p.domainAccount(platform.DomainPropertyManager, "mgr-"+ids.New().String()[24:]+"@pm.e2e")
	artTok, artID := p.domainAccount(platform.DomainArtisan, "ade-"+ids.New().String()[24:]+"@artisan.e2e")
	art2Tok, _ := p.domainAccount(platform.DomainArtisan, "bola-"+ids.New().String()[24:]+"@artisan.e2e")
	proTok, proID := p.domainAccount(platform.DomainProfessionalServices, "valuer-"+ids.New().String()[24:]+"@pro.e2e")
	custTok, _ := p.domainAccount(platform.DomainMarketplace, "cust-"+ids.New().String()[24:]+"@market.e2e")

	// A verified owner with a published listing (identity and property
	// authority decided by the real verification-service).
	idDoc := p.upload(t, tok, "VERIFICATION_DOCUMENT", "application/pdf", "NATIONAL_ID", pdf("identity "))
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/verification", map[string]any{"evidence": []map[string]any{{"media_id": idDoc, "evidence_type": "ID_DOCUMENT_FRONT"}}}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(tok, "GET", "/api/v1/owner/verification", nil, "")
		return r.status == 200 && strings.Contains(string(r.body), `"status":"VERIFIED"`)
	}, "identity never verified")
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("deed "))
	propertyID, listingID := p.primaryListing(tok, "RESIDENTIAL", "APARTMENT", "RENT_LONG_TERM", map[string]any{"furnishing": "SEMI_FURNISHED", "min_term_months": 12},
		map[string]any{"currency": "NGN", "base_amount_minor": 360000000, "base_period": "YEAR", "payment_cycle": "ANNUAL", "deposit_amount_minor": 50000000}, 3, deed)
	p.secureOwnerFixture(tok)

	if consolidatePropertyOperations() {
		// POJ-22. Search starts from an actual personal publication and must
		// read back the same version from the shared host before displaying it.
		testkit.Eventually(t, 45*time.Second, func() bool { return p.marketListingStatus(listingID) == "PUBLISHED" }, "personal listing never projected")
		const public = "/api/v1/marketplace/listings"
		search := dataMap(t, p.asUser("", "GET", public+"?source=OWNER&q=journey", nil, ""), 200)
		items := search["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("expected one personal publication, got %d", len(items))
		}
		detail := dataMap(t, p.asUser("", "GET", public+"/"+listingID.String()+"?source=OWNER", nil, ""), 200)
		item := items[0].(map[string]any)
		if item["listing_id"] != listingID.String() || detail["listing_id"] != item["listing_id"] || detail["title"] != "TEST complete journey" ||
			detail["source"] != "OWNER" || detail["price_authority"] != string(platform.IndividualOwnerService) || detail["base_amount_minor"] != 360000000.0 ||
			detail["currency"] != "NGN" || detail["base_period"] != "YEAR" || detail["pricing_version_id"] == nil ||
			detail["pricing_version_id"] != item["pricing_version_id"] || detail["property_id"] != nil || detail["media"] != nil {
			t.Fatal("personal discovery changed the publication, price version or public scope")
		}
		mustStatus(t, p.asUser("", "GET", public+"/"+listingID.String(), nil, ""), 404)
	}

	// ---- Family 4: owner mandate -> manager accept -> owner ACTIVE; activity.
	prop := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-proposals", map[string]any{"property_id": propertyID, "manager_domain": "property-manager",
		"manager_ref_id": mgrID, "manager_display_name": "E2E Managers", "role_type": "MAINTENANCE_ONLY", "fee_type": "NONE"}, ids.New().String()), 201)
	now := time.Now().UTC()
	assignment := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-assignments", map[string]any{"proposal_id": prop["id"], "starts_at": now,
		"ends_at": now.Add(60 * 24 * time.Hour), "currency": "NGN", "spend_limit_minor": 5000000}, ids.New().String()), 201)
	assignmentID := assignment["id"].(string)
	var mandate map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		mandate = firstItem(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates", nil, ""))
		return mandate != nil && mandate["owner_assignment_id"] == assignmentID
	}, "owner mandate never reached property-manager-service")
	if mandate["owner_status"] != "PROPOSED" || mandate["can_respond"] != true {
		t.Fatalf("mandate %v", mandate)
	}
	mid := mandate["id"].(string)
	dataMap(t, p.asUser(mgrTok, "POST", "/api/v1/property-manager/owner-mandates/"+mid+"/accept", map[string]any{"version": mandate["version"]}, ids.New().String()), 200)
	testkit.Eventually(t, 45*time.Second, func() bool {
		a := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/manager-assignments/"+assignmentID, nil, ""), 200)
		return a["status"] == "ACTIVE"
	}, "owner assignment never became ACTIVE from manager.mandate.responded.v1")
	testkit.Eventually(t, 45*time.Second, func() bool {
		m := dataMap(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates/"+mid, nil, ""), 200)["mandate"].(map[string]any)
		return m["owner_status"] == "ACTIVE" && m["can_record_activity"] == true
	}, "owner ACTIVE status never projected back to the manager")
	dataMap(t, p.asUser(mgrTok, "POST", "/api/v1/property-manager/owner-mandates/"+mid+"/activities", map[string]any{"activity_type": "KEYS_COLLECTED", "summary": "Collected the keys"}, ids.New().String()), 201)
	activityCount := func() int {
		return p.ownerCount(`SELECT count(*) FROM manager_activity_refs WHERE assignment_id=$1 AND activity_type='KEYS_COLLECTED'`, assignmentID)
	}
	testkit.Eventually(t, 45*time.Second, func() bool { return activityCount() == 1 }, "manager activity never reached the owner")
	if r := p.asUser(tok, "GET", "/api/v1/owner/manager-assignments/"+assignmentID+"/activity", nil, ""); r.status != 200 || !strings.Contains(string(r.body), "KEYS_COLLECTED") {
		t.Fatalf("owner activity history: %d %s", r.status, r.body)
	}

	// Duplicate redelivery (same envelope, re-published without a broker
	// dedupe header) has one effect; a forged producer and a wrong
	// manager reference never apply.
	nc, err := nats.Connect(p.nats.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, _ := jetstream.New(nc)
	lastOn := func(stream, subject string) map[string]any {
		st, err := js.Stream(ctx, stream)
		if err != nil {
			t.Fatal(err)
		}
		m, err := st.GetLastMsgForSubject(ctx, subject)
		if err != nil {
			t.Fatalf("%s %s: %v", stream, subject, err)
		}
		var env map[string]any
		if err := json.Unmarshal(m.Data, &env); err != nil {
			t.Fatal(err)
		}
		return env
	}
	republish := func(subject string, env map[string]any) {
		raw, _ := json.Marshal(env)
		if err := nc.Publish(subject, raw); err != nil {
			t.Fatal(err)
		}
		_ = nc.Flush()
	}
	activitySubject := "realestate.manager.activity.recorded.v1"
	activity := lastOn("REALESTATE_PROPERTY_MANAGER", activitySubject)
	republish(activitySubject, activity)
	forged := map[string]any{}
	for k, v := range activity {
		forged[k] = v
	}
	forged["event_id"], forged["producer"] = ids.New().String(), string(platform.ArtisanService)
	republish(activitySubject, forged)
	wrongRef := map[string]any{}
	for k, v := range activity {
		wrongRef[k] = v
	}
	payload := map[string]any{}
	for k, v := range activity["payload"].(map[string]any) {
		payload[k] = v
	}
	payload["manager_ref_id"] = ids.New().String()
	wrongRef["event_id"], wrongRef["payload"] = ids.New().String(), payload
	republish(activitySubject, wrongRef)
	time.Sleep(5 * time.Second)
	if n := activityCount(); n != 1 {
		t.Fatalf("duplicate/forged/wrong-ref activity applied: %d", n)
	}
	if n := p.processed(t, ownerManagerConsumer, "manager.activity.recorded.v1"); n != 1 {
		t.Fatalf("manager.activity.recorded.v1 processed %d times", n)
	}

	// ---- Family 5: owner maintenance -> artisan quote -> owner; job events.
	mr := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/maintenance", map[string]any{"property_id": propertyID, "title": "Leaking kitchen pipe", "description": "Water under the sink.",
		"category": "PLUMBING", "priority": "HIGH", "budget_minor": 5000000}, ids.New().String()), 201)
	maintenanceID := mr["id"].(string)
	dataMap(t, p.ifMatch(tok, "PATCH", "/api/v1/owner/maintenance/"+maintenanceID, versionOf(mr), map[string]any{"priority": "HIGH", "responsibility": "OWNER", "budget_minor": 5000000}), 200)
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/maintenance/"+maintenanceID+"/request-quotes", map[string]any{"sourcing": "PLATFORM"}, ids.New().String()), 200)
	var work map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		work = firstItem(t, p.asUser(artTok, "GET", "/api/v1/artisan/owner-work-requests", nil, ""))
		return work != nil && work["owner_request_id"] == maintenanceID && work["accepting_quotes"] == true
	}, "owner maintenance request never reached artisan-service")
	if other := firstItem(t, p.asUser(art2Tok, "GET", "/api/v1/artisan/owner-work-requests", nil, "")); other == nil {
		t.Fatal("an open owner request must be visible to every artisan")
	}
	wid := work["id"].(string)
	dataMap(t, p.asUser(artTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/quotes", map[string]any{"scope": "Replace trap and seal", "amount_minor": 1500000,
		"currency": "NGN", "warranty_days": 90, "valid_until": time.Now().UTC().Add(72 * time.Hour)}, ids.New().String()), 201)
	var quoteID string
	testkit.Eventually(t, 45*time.Second, func() bool {
		m := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/maintenance/"+maintenanceID, nil, ""), 200)
		quotes, _ := m["quotes"].([]any)
		if len(quotes) != 1 {
			return false
		}
		q := quotes[0].(map[string]any)
		quoteID = q["id"].(string)
		return q["provider_ref"] == artID.String() && q["amount_minor"].(float64) == 1500000 && m["status"] == "APPROVAL_PENDING"
	}, "artisan quote never reached the owner")
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/maintenance/"+maintenanceID+"/approve", map[string]any{"decision": "APPROVE", "quote_id": quoteID, "payment_collection": "OFF_PLATFORM"}, ids.New().String()), 200)
	testkit.Eventually(t, 45*time.Second, func() bool {
		w := dataMap(t, p.asUser(artTok, "GET", "/api/v1/artisan/owner-work-requests/"+wid, nil, ""), 200)["work_request"].(map[string]any)
		return w["assigned_to_me"] == true && w["job_id"] != nil
	}, "owner job assignment never reached the artisan")
	if r := p.asUser(art2Tok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/job-events", map[string]any{"event_type": "ATTENDED"}, ids.New().String()); r.status != 404 {
		// An assigned request is no longer visible to an artisan who did not quote.
		t.Fatalf("another artisan recorded a job event: %d %s", r.status, r.body)
	}
	dataMap(t, p.asUser(artTok, "POST", "/api/v1/artisan/owner-work-requests/"+wid+"/job-events", map[string]any{"event_type": "ATTENDED", "note": "On site"}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		m := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/maintenance/"+maintenanceID, nil, ""), 200)
		job, _ := m["job"].(map[string]any)
		return job != nil && job["status"] == "IN_PROGRESS" && m["status"] == "IN_PROGRESS"
	}, "artisan job event never moved the owner job")
	jobSubject := "realestate.artisan.job.event_recorded.v1"
	jobEnv := lastOn("REALESTATE_ARTISAN", jobSubject)
	republish(jobSubject, jobEnv)
	wrongProvider := map[string]any{}
	for k, v := range jobEnv {
		wrongProvider[k] = v
	}
	jp := map[string]any{}
	for k, v := range jobEnv["payload"].(map[string]any) {
		jp[k] = v
	}
	jp["provider_ref"], jp["event_id"], jp["event_type"] = ids.New().String(), ids.New().String(), "WITHDRAWN"
	wrongProvider["event_id"], wrongProvider["payload"] = ids.New().String(), jp
	republish(jobSubject, wrongProvider)
	time.Sleep(5 * time.Second)
	if m := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/maintenance/"+maintenanceID, nil, ""), 200); m["status"] != "IN_PROGRESS" || len(m["job"].(map[string]any)["events"].([]any)) != 1 {
		t.Fatalf("duplicate or wrong-provider job event applied: %v", m)
	}

	// ---- Family 6: owner professional appointment -> professional update.
	ap := dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/professional-appointments", map[string]any{"property_id": propertyID, "purpose": "VALUATION",
		"scope": "Market valuation", "professional_ref": proID, "professional_label": "E2E Valuers"}, ids.New().String()), 201)
	appointmentID := ap["id"].(string)
	var eng map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		eng = firstItem(t, p.asUser(proTok, "GET", "/api/v1/professional-services/owner-engagements", nil, ""))
		return eng != nil && eng["owner_appointment_id"] == appointmentID
	}, "owner appointment never reached professional-services-service")
	dataMap(t, p.asUser(proTok, "POST", "/api/v1/professional-services/owner-engagements/"+eng["id"].(string)+"/updates", map[string]any{"type": "QUOTE", "quote_amount_minor": 25000000,
		"quote_valid_until": time.Now().UTC().Add(72 * time.Hour)}, ids.New().String()), 201)
	testkit.Eventually(t, 45*time.Second, func() bool {
		a := dataMap(t, p.asUser(tok, "GET", "/api/v1/owner/professional-appointments/"+appointmentID, nil, ""), 200)
		amt, _ := a["quote_amount_minor"].(float64)
		return a["status"] == "QUOTING" && amt == 25000000
	}, "professional quote never reached the owner")
	testkit.Eventually(t, 45*time.Second, func() bool {
		g := firstItem(t, p.asUser(proTok, "GET", "/api/v1/professional-services/owner-engagements", nil, ""))
		return g["status"] == "QUOTING"
	}, "owner QUOTING status never projected back to the professional")

	// ---- Family 7: marketplace customer report -> owner listing report.
	reportPath := "/api/v1/marketplace/listings/" + listingID.String() + "/reports"
	var report map[string]any
	testkit.Eventually(t, 45*time.Second, func() bool {
		r := p.asUser(custTok, "POST", reportPath, map[string]any{"report_type": "STALE"}, ids.New().String())
		if r.status == 404 {
			return false // listing projection not yet consumed
		}
		report = dataMap(t, r, 201)
		return true
	}, "owner listing never projected into marketplace-service")
	reported := func() int {
		return p.ownerCount(`SELECT count(*) FROM listing_publication WHERE listing_id=$1 AND action='REPORTED'`, listingID)
	}
	testkit.Eventually(t, 45*time.Second, func() bool { return reported() == 1 }, "listing report never reached the owner")
	if dup := dataMap(t, p.asUser(custTok, "POST", reportPath, map[string]any{"report_type": "STALE"}, ids.New().String()), 200); dup["duplicate"] != true || dup["id"] != report["id"] {
		t.Fatalf("duplicate report: %v", dup)
	}

	// ---- Broker outage and consumer crash: applied exactly once after recovery.
	p.nats.Shutdown()
	dataMap(t, p.asUser(mgrTok, "POST", "/api/v1/property-manager/owner-mandates/"+mid+"/activities", map[string]any{"activity_type": "INSPECTION_COMPLETED", "summary": "Inspection during outage"}, ids.New().String()), 201)
	time.Sleep(2 * time.Second)
	p.nats.Restart()
	worker := string(processService(platform.IndividualOwnerService)) + " worker"
	p.restartProcess(worker, p.workerAddr(worker))
	testkit.Eventually(t, 120*time.Second, func() bool {
		return p.ownerCount(`SELECT count(*) FROM manager_activity_refs WHERE assignment_id=$1 AND activity_type='INSPECTION_COMPLETED'`, assignmentID) == 1
	}, "activity recorded during the broker outage never reached the owner")
	time.Sleep(3 * time.Second)
	if n := p.processed(t, ownerManagerConsumer, "manager.activity.recorded.v1"); n != 2 {
		t.Fatalf("manager.activity.recorded.v1 processed %d times after recovery, want 2", n)
	}
	for consumer, typ := range map[string]string{ownerArtisanConsumer: "artisan.quote.submitted.v1", ownerProfessionalConsumer: "professional.engagement.updated.v1",
		ownerMarketplaceConsumer: "marketplace.listing.reported.v1", ownerManagerConsumer: "manager.mandate.responded.v1"} {
		if n := p.processed(t, consumer, typ); n != 1 {
			t.Fatalf("%s processed %s %d times", consumer, typ, n)
		}
	}
	// Revocation from the owner immediately blocks further manager activity.
	dataMap(t, p.asUser(tok, "POST", "/api/v1/owner/manager-assignments/"+assignmentID+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	testkit.Eventually(t, 60*time.Second, func() bool {
		m := dataMap(t, p.asUser(mgrTok, "GET", "/api/v1/property-manager/owner-mandates/"+mid, nil, ""), 200)["mandate"].(map[string]any)
		return m["owner_status"] == "REVOKED"
	}, "owner revocation never reached the manager")
	if r := p.asUser(mgrTok, "POST", "/api/v1/property-manager/owner-mandates/"+mid+"/activities", map[string]any{"activity_type": "KEYS_RETURNED", "summary": "After revocation"}, ids.New().String()); r.status != 409 {
		t.Fatalf("activity after owner revocation: %d %s", r.status, r.body)
	}
}
