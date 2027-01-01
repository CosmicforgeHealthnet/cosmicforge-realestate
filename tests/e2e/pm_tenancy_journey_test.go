package e2e

import (
	"bytes"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// TestPMJ08TenancyAgreementNoticeMoveOutRealProcess certifies J08 with real
// processes (Owner source): after the owner accepts a Marketplace tenant, the
// manager sends the rental agreement for signature only with the owner's
// approval of that exact action and a passwordless step-up; the owner and
// tenant sign and the owner activates the tenancy; the manager moves the
// tenant in and proposes an owner-approved, stepped-up renewal that the
// tenant declines (the tenancy stays ACTIVE); the manager drafts a termination notice (owner-approved), the
// owner issues it and the tenant acknowledges; the manager starts the
// move-out on that notice; the manager's report on the mandate is submitted
// and the owner reads it in the owner app. In the consolidated topology
// a second mandate collects the deposit and the first rent on the platform:
// unpaid rent blocks the move-in, settled rent allows it, then revocation.
func TestPMJ08TenancyAgreementNoticeMoveOutRealProcess(t *testing.T) {
	consolidated := consolidatePropertyOperations()
	p := startOwnerPlatformOpts(t, map[string]string{pmCanonicalFixture: "1", ownerDepositFixture: "1"}, true, true, consolidated)
	m := p.managedListing(t, "j08", []string{"property.view", "agreements.manage", "tenancy.manage", "notices.issue"})
	runManagerLease(t, p, m, "OFF_PLATFORM")
	if consolidated {
		platformLease := p.managedListing(t, "j08-rent", []string{"property.view", "agreements.manage", "tenancy.manage", "rent.view"})
		runManagerLease(t, p, platformLease, "PLATFORM")
	}
}

func runManagerLease(t *testing.T, p *platformEnv, m managedListing, collection string) {
	t.Helper()
	exerciseManagerLease(t, p, m, collection, false)
}

func exerciseManagerLease(t *testing.T, p *platformEnv, m managedListing, collection string, browser bool) {
	t.Helper()
	tok := m.tok
	pdf := func(s string) []byte { return append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte(s), 200)...) }
	deed := p.upload(t, tok, "DOCUMENT", "application/pdf", "DEED_OF_ASSIGNMENT", pdf("signed lease "))
	customer := serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: ids.New()}
	var email string
	if collection == "PLATFORM" {
		email = "tenant-" + ids.New().String()[24:] + "@example.com"
		_, customer.ActorID = p.domainAccount(platform.DomainMarketplace, email)
	}
	admin := serviceauth.Delegation{ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	committed := func(action string, payload map[string]any, approvalID string) map[string]any {
		t.Helper()
		rc := p.pmCommand(t, m, action, payload, approvalID)
		if rc["state"] != "COMMITTED" {
			t.Fatalf("%s was not committed by the owner: %v", action, rc)
		}
		res, _ := rc["result"].(map[string]any)
		return res
	}
	approved := func(action string, payload map[string]any, summary string) map[string]any {
		t.Helper()
		return p.pmApproved(t, m, action, payload, summary)
	}

	// The owner accepts a Marketplace tenant (as in the owner journey).
	a := p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/applications", map[string]any{"listing_id": m.listingID, "term_months": 12, "consent": true,
		"participants": []map[string]any{{"role": "PRIMARY", "display_name": "J08 Tenant"}}}), 201)
	p.ownerCommand(tok, "/applications/"+idOf(a)+"/decision", map[string]any{"decision": "APPROVED"})
	offer := p.checked(p.asUser(tok, "POST", "/api/v1/owner/applications/"+idOf(a)+"/offer", map[string]any{"start_date": time.Now().UTC().Format(time.DateOnly), "term_months": 12}, ids.New().String()), 201)
	p.ownerCommand(tok, "/offers/"+idOf(offer)+"/send", nil)
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/offers/"+idOf(offer)+"/response", map[string]any{"decision": "ACCEPT"}), 200)
	var agreements []map[string]any
	p.asUser(tok, "GET", "/api/v1/owner/agreements?property_id="+m.propertyID.String(), nil, "").data(t, &agreements)
	if len(agreements) != 1 {
		t.Fatalf("agreements %v", agreements)
	}
	agreement := agreements[0]
	ap := "/agreements/" + idOf(agreement)
	code := "TEST_J08_RENT"
	if collection == "PLATFORM" {
		code += "_PLATFORM"
	}
	tpl := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/agreement-templates", map[string]any{"code": code, "country": "NG", "agreement_kind": "RESIDENTIAL_LEASE",
		"title": "TEST fixture, not legally approved", "document_media_id": deed, "clauses": []any{}}), 201)
	terms := agreement["current_version"].(map[string]any)["terms"].(map[string]any)
	terms["rent_collection"] = collection
	if collection == "PLATFORM" {
		if terms["deposit_minor"] != float64(residentialDepositMinor) {
			t.Fatal("tenant did not accept the advertised annual lease deposit")
		}
		terms["deposit_handling"] = "PLATFORM"
	} else {
		terms["deposit_handling"], terms["deposit_minor"] = "NONE", 0
	}
	p.checked(p.ifMatch(tok, "PATCH", "/api/v1/owner"+ap, versionOf(agreement), map[string]any{"terms": terms, "template_id": idOf(tpl), "document_media_id": deed}), 200)
	p.ownerCommand(tok, ap+"/submit-review", nil)

	// The manager sends it for signature: owner approval of this exact action + step-up.
	sign := map[string]any{"agreement_id": idOf(agreement), "method": "OFFLINE"}
	if d := p.pmCommand(t, m, "AGREEMENT_SIGN", sign, ""); d["state"] == "COMMITTED" {
		t.Fatalf("sending for signature without the owner's approval: %v", d)
	}
	p.managerStepUp(t, m)
	approved("AGREEMENT_SIGN", sign, "Send the J08 lease for signature")
	agreement = p.checked(p.asUser(tok, "GET", "/api/v1/owner"+ap, nil, ""), 200)
	for _, item := range agreement["participants"].([]any) {
		p.ownerCommand(tok, ap+"/signatures", map[string]any{"participant_id": idOf(item.(map[string]any)), "evidence_media_id": deed, "signed_at": time.Now().UTC()})
	}
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", ap+"/customer-action", map[string]any{"action": "CONFIRM_SIGNATURE"}), 200)
	tenancyID := p.ownerCommand(tok, ap+"/activate", nil)["tenancy_id"].(string)

	if collection == "PLATFORM" {
		checkOwnerDeposit(t, p, m, tenancyID, agreement, customer, email)
		checkManagerRent(t, p, m, tenancyID, customer, email, browser)
		return
	}

	if browser {
		runTenancyBrowser(t, p, m, admin, customer, tenancyID)
		return
	}
	// The manager moves the tenant in.
	committed("TENANCY_MOVE_IN", map[string]any{"tenancy_id": tenancyID}, "")

	// Renewal: the manager proposes renewed terms (owner-approved, stepped
	// up); the owner's record shows the renewal; the tenant declines and the
	// tenancy stays ACTIVE for the notice below.
	renewal := approved("TENANCY_RENEW", map[string]any{"tenancy_id": tenancyID, "rent_minor": 400000000, "term_months": 12, "change_explanation": "TEST market adjustment"},
		"Renew the J08 tenancy for 12 months")
	if renewal["status"] != "PROPOSED" && renewal["state"] != "PROPOSED" {
		t.Fatalf("renewal proposed by the manager: %v", renewal)
	}
	if s := p.ownerCount(`SELECT count(*) FROM renewal_cases WHERE tenancy_id=$1 AND status='PROPOSED'`, tenancyID); s != 1 {
		t.Fatalf("the owner's record has no proposed renewal")
	}
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/renewals/"+idOf(renewal)+"/customer-response", map[string]any{"decision": "DECLINE"}), 200)
	if s := p.checked(p.asUser(tok, "GET", "/api/v1/owner/tenancies/"+tenancyID, nil, ""), 200)["status"]; s != "ACTIVE" {
		t.Fatalf("tenancy after the tenant declined the renewal: %v", s)
	}

	// Termination notice: drafted by the manager (owner-approved), issued by the owner.
	nt := p.checked(p.actor(platform.AdminService, admin, "POST", "/admin/notice-templates", map[string]any{"code": "TEST_J08_NOTICE", "country": "NG", "notice_type": "TERMINATION",
		"title": "TEST acceleration only", "min_notice_days": 0}), 201)
	notice := approved("TENANCY_NOTICE", map[string]any{"tenancy_id": tenancyID, "notice_type": "TERMINATION", "template_id": idOf(nt), "summary": "TEST termination",
		"delivery_channel": "PLATFORM"}, "Serve the J08 termination notice")
	p.ownerCommand(tok, "/notices/"+idOf(notice)+"/issue", nil)
	p.checked(p.actor(platform.MarketplaceService, customer, "POST", "/notices/"+idOf(notice)+"/customer-action", map[string]any{"action": "ACKNOWLEDGE"}), 200)

	// The manager starts the move-out on that notice.
	committed("TENANCY_MOVE_OUT", map[string]any{"tenancy_id": tenancyID, "action": "START", "move_out_date": time.Now().UTC().Format(time.DateOnly), "notice_id": idOf(notice)}, "")
	if s := p.checked(p.asUser(tok, "GET", "/api/v1/owner/tenancies/"+tenancyID, nil, ""), 200)["status"]; s == "ACTIVE" {
		t.Fatalf("tenancy after the manager started the move-out: %v", s)
	}

	// The manager's report on the mandate reaches the owner in the owner app.
	now := time.Now().UTC()
	rep := dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/reports", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "MONTHLY",
		"window_start": now.Add(-30 * 24 * time.Hour), "window_end": now, "summary": "Tenant moved in; termination notice served; move-out started"}, ids.New().String()), 201)
	rid := rep["id"].(string)
	dataMap(t, p.asUser(m.mgrTok, "POST", "/api/v1/property-manager/reports/"+rid+"/submit", map[string]any{"version": rep["version"]}, ids.New().String()), 200)
	reports := "/api/v1/owner/properties/" + m.propertyID.String() + "/manager-reports"
	var listed map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		r := p.asUser(tok, "GET", reports, nil, "")
		if r.status != 200 {
			return false
		}
		listed = firstItem(t, r)
		return listed != nil && listed["id"] == rid
	}, "the submitted report never reached the owner app")
	if got := p.checked(p.asUser(tok, "GET", reports+"/"+rid, nil, ""), 200); got["state"] != "SUBMITTED" {
		t.Fatalf("report read by the owner: %v", got["state"])
	}
	p.checked(p.asUser(tok, "POST", reports+"/"+rid+"/comments", map[string]any{"kind": "ACKNOWLEDGEMENT", "body": "Thanks, noted"}, ids.New().String()), 201)
}

// Only the deposit was funded. The annual rent still has no collection request.
// The Manager reads the live Owner schedule, without any Payment credentials,
// and cannot move the tenant in. Once the tenant's rent is collected, settled
// and allocated the Manager reads it as collected and the move-in succeeds.
func checkManagerRent(t *testing.T, p *platformEnv, m managedListing, tenancy string, tenant serviceauth.Delegation, email string, browser bool) {
	t.Helper()
	const rent = 360_000_000.0
	q := "?mandate_source=OWNER&mandate_id=" + m.mandateID
	manager := func(kind string) response {
		t.Helper()
		return p.asUser(m.mgrTok, "GET", "/api/v1/property-manager/"+kind+q, nil, "")
	}
	live := func(kind string) map[string]any {
		t.Helper()
		page := dataMap(t, manager(kind), 200)
		items, _ := page["items"].([]any)
		if page["mandate_source"] != "OWNER" || page["mandate_id"] != m.mandateID ||
			page["source"] != "individual-owner-service" || page["property_id"] != m.propertyID.String() || len(items) != 1 {
			t.Fatalf("unexpected scope or count for Manager %s", kind)
		}
		return items[0].(map[string]any)
	}
	lease := live("tenancies")
	if lease["id"] != tenancy || lease["property_id"] != m.propertyID.String() || lease["rent_collection"] != "PLATFORM" ||
		lease["rent_minor"] != rent || lease["currency"] != "NGN" || lease["status"] != "PENDING_MOVE_IN" {
		t.Fatal("Manager did not receive the exact pending annual tenancy")
	}
	owned := func() map[string]any {
		t.Helper()
		r := p.asUser(m.tok, "GET", "/api/v1/owner/tenancies/"+tenancy+"/rent-obligations", nil, "")
		obligations := dataOf[[]map[string]any](t, mustStatus(t, r, 200))
		if len(obligations) != 1 {
			t.Fatalf("expected one annual rent obligation, got %d", len(obligations))
		}
		return obligations[0]
	}
	// The rent falls due on the day the property counts. From 23:00 UTC that is
	// tomorrow in Lagos, and the worker goes on from DUE to OVERDUE at once: the
	// Manager is compared with an Owner record that did not move meanwhile.
	var source, delegated map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		source = owned()
		if source["status"] != "DUE" && source["status"] != "OVERDUE" {
			return false
		}
		delegated = live("rent-obligations")
		return owned()["status"] == source["status"]
	}, "Owner worker never opened the first unpaid rent obligation")
	if source["tenancy_id"] != tenancy || source["kind"] != "RENT" || source["amount_minor"] != rent ||
		source["currency"] != "NGN" || source["paid_minor"] != 0.0 || source["due_date"] != lease["start_date"] {
		t.Fatal("Owner obligation did not match the unpaid lease terms")
	}
	for _, field := range []string{"id", "tenancy_id", "kind", "amount_minor", "currency", "due_date", "status", "refunded_minor"} {
		if delegated[field] != source[field] {
			t.Fatalf("Manager rent %s differed from Owner", field)
		}
	}
	if _, exposed := delegated["payment_intent_ref"]; exposed || delegated["settled_minor"] != 0.0 || delegated["platform_collected"] != false || delegated["payment_readback"] != nil {
		t.Fatal("Manager rent readback exposed a payment reference or invented collection")
	}
	denied := p.pmCommand(t, m, "TENANCY_MOVE_IN", map[string]any{"tenancy_id": tenancy}, "")
	if denied["state"] != "DENIED" || denied["reason_code"] != "INITIAL_RENT_UNPAID" {
		t.Fatalf("unpaid move-in did not receive the Owner refusal: %v", denied)
	}
	current := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/tenancies/"+tenancy, nil, ""), 200)
	if current["status"] != "PENDING_MOVE_IN" || current["move_in_at"] != nil {
		t.Fatal("unpaid move-in changed the source tenancy")
	}
	payFirstRent(t, p, m, source, tenant, email)
	paid := live("rent-obligations")
	if paid["id"] != source["id"] || paid["status"] != "PAID" || paid["settled_minor"] != rent || paid["platform_collected"] != true || paid["payment_readback"] == nil {
		t.Fatalf("Manager did not read the settled rent: %v", paid)
	}
	if _, exposed := paid["payment_intent_ref"]; exposed {
		t.Fatal("Manager rent readback exposed a payment reference")
	}
	if browser {
		deposit := live("deposit-obligations")
		if deposit["status"] != "HELD" || deposit["settled_minor"] != float64(residentialDepositMinor) || deposit["released_minor"] != 0.0 {
			t.Fatal("incorrect deposit readback")
		}
		runWithCounterparties(t, p, m.mgrEmail, freeAddr(t), "tenancy-browser.mjs", nil, "PM_TEST_PROPERTY="+m.propertyID.String(), "PM_TEST_MODE=collections")
	}
	if in := p.pmCommand(t, m, "TENANCY_MOVE_IN", map[string]any{"tenancy_id": tenancy}, ""); in["state"] != "COMMITTED" {
		t.Fatalf("move-in after the rent was settled: %v", in)
	}
	if now := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/tenancies/"+tenancy, nil, ""), 200); now["status"] != "ACTIVE" {
		t.Fatalf("tenancy after move-in: %v", now["status"])
	}
	dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke",
		map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	for _, kind := range []string{"tenancies", "rent-obligations", "deposit-obligations"} {
		got := manager(kind)
		if (got.status != 403 && got.status != 404) || bytes.Contains(got.body, []byte(tenancy)) || bytes.Contains(got.body, []byte(idOf(source))) {
			t.Fatalf("revoked mandate returned %s (HTTP %d)", kind, got.status)
		}
	}
}
