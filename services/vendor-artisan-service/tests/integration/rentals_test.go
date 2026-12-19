package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

func TestProjectEquipmentHire(t *testing.T)         { exerciseEquipmentRental(t, "project") }
func TestManagedRentalInvoice(t *testing.T)         { exerciseEquipmentRental(t, "managed") }
func TestEarlyRentalTermination(t *testing.T)       { exerciseEquipmentRental(t, "early") }
func TestRentalReservationContention(t *testing.T)  { exerciseEquipmentRental(t, "contention") }
func TestEquipmentRental(t *testing.T)              { exerciseEquipmentRental(t, "depot") }
func TestSiteDeliveredEquipmentRental(t *testing.T) { exerciseEquipmentRental(t, "site") }
func TestFailedRentalDelivery(t *testing.T)         { exerciseEquipmentRental(t, "failed") }
func TestReferredPartialRentalRefund(t *testing.T)  { exerciseEquipmentRental(t, "partial") }
func TestOperatorPackage(t *testing.T)              { exerciseEquipmentRental(t, "package") }
func TestMandatoryRentalOperator(t *testing.T)      { exerciseEquipmentRental(t, "operator") }
func exerciseEquipmentRental(t *testing.T, mode string) {
	required := mode == "operator" || mode == "package"
	site := mode == "site" || mode == "failed"
	partial := mode == "partial"
	wantAmount, wantAssessment := 5000.0, 1500.0
	if partial {
		wantAmount, wantAssessment = 4000.0, 1000.0
	}
	ctx := t.Context()
	proofs := map[string]map[string]any{}
	var funding, extraFunding, referral atomic.Value
	var forged atomic.Bool
	adminCase := ids.New()
	wallet, identity := ids.New(), ids.New()
	var revoked, licenseLost, expiredCover atomic.Bool
	var policyProof atomic.Value
	policyCheck, policyDocument := ids.New(), ids.New()
	privacy := new(privacyAuthorities).handler(t)
	verify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "early" && (strings.HasPrefix(r.URL.Path, "/internal/v1/cases") || strings.HasPrefix(r.URL.Path, "/internal/v1/provider-clearance/") || r.URL.Path == "/internal/v1/vendor-artisan/holds") {
			privacy.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned readback")
		}
		w.Header().Set("Content-Type", "application/json")
		if required && strings.HasPrefix(r.URL.Path, "/internal/v1/verifications") {
			switch {
			case r.Method == "POST" && r.URL.Path == "/internal/v1/verifications":
				var d map[string]any
				if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
					t.Error(err)
					return
				}
				d["verification_id"] = policyCheck
				policyProof.Store(d)
				_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
				return
			case r.Method == "POST":
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{}})
				return
			case r.URL.Path == "/internal/v1/verifications/"+policyCheck.String():
				d := map[string]any{}
				for k, v := range policyProof.Load().(map[string]any) {
					d[k] = v
				}
				d["status"], d["expires_at"] = "VERIFIED", time.Now().UTC().AddDate(0, 1, 0)
				if expiredCover.Load() {
					d["expires_at"] = time.Now().UTC().Add(-time.Hour)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
				return
			}
		}
		if r.Method == "POST" {
			var d map[string]any
			if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
				t.Error(err)
				return
			}
			switch r.URL.Path {
			case "/internal/v1/rental-return-reviews":
				if d["amount_minor"] != wantAmount || d["rental_id"] != d["quote_id"] || len(d["digest"].(string)) != 64 {
					t.Error("wrong dispute", d)
				}
				referral.Store(d)
			case "/internal/v1/cases":
				req := referral.Load().(map[string]any)
				attrs := d["attributes"].(map[string]any)
				if d["source_reference"] != "rental-deposit:"+req["return_id"].(string) || attrs["digest"] != req["digest"] || attrs["inspection"].(map[string]any)["assessment_minor"] != wantAssessment {
					t.Error("unbound review", d)
				}
				d["id"] = adminCase
				d["source_service"] = string(platform.ArtisanService)
			case "/internal/v1/financial-policies/resolve":
				if mode != "managed" || d["policy_key"] != "VENDOR_RENTAL" || d["product"] != "RENTAL" || d["contract_type"] != "EQUIPMENT" {
					t.Error("wrong rental policy")
				}
				d["policy_id"], d["version"], d["active"], d["effective_from"] = ids.New(), "rental-1", true, time.Now().UTC().Add(-time.Hour)
				d["schedules"] = []string{"ONE_TIME"}
				d["component_taxes"] = []any{map[string]any{"component": "RENTAL", "base": "COMPONENT_GROSS", "bearer": "PAYER", "rate": map[string]any{"bps": 100, "rounding": "DOWN"}}}
			case "/internal/v1/wallets/ensure":
				d["wallet_id"] = wallet
				d["identity_id"] = identity
				d["state"] = "ACTIVE"
			case "/internal/v1/financial-attestations":
				d["state"] = "ATTESTED"
				d["attestation_id"] = ids.New()
				d["expires_at"] = time.Now().UTC().AddDate(0, 1, 0)
			case "/internal/v1/beneficiary-authorities":
				if d["max_minor"] != float64(8000) && d["max_minor"] != float64(4000) {
					t.Error("deposit included in earnings")
				}
			default:
				t.Error(r.URL.Path)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/internal/v1/rental-return-reviews/") {
			d := map[string]any{}
			for k, v := range referral.Load().(map[string]any) {
				d[k] = v
			}
			d["decision"] = "APPROVED"
			d["admin_case_id"] = adminCase
			if forged.Load() {
				d["admin_case_id"] = ids.New()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": d})
			return
		}
		if strings.HasPrefix(r.URL.Path, "/internal/v1/rental-backing/") {
			data := funding.Load()
			if extra, ok := extraFunding.Load().(domainkit.RentalBacking); ok && strings.HasSuffix(r.URL.Path, extra.Quote.String()) {
				data = extra
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
			return
		}
		p := proofs[strings.TrimPrefix(r.URL.Path, "/internal/v1/verifications/")]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		data := map[string]any{"expires_at": time.Now().UTC().Add(60 * 24 * time.Hour), "status": "VERIFIED"}
		if revoked.Load() || licenseLost.Load() && p["verification_type"] == "PROFESSIONAL_CREDENTIAL" {
			data["status"] = "REVOKED"
		}
		for key, val := range p {
			data[key] = val
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer verify.Close()
	if site || partial || mode == "early" {
		t.Setenv("ADMIN_SERVICE_URL", verify.URL)
	}
	t.Setenv("PAYMENT_SERVICE_URL", verify.URL)
	t.Setenv("VERIFICATION_SERVICE_URL", verify.URL)
	var project *atomic.Pointer[domainkit.ProjectSchedule]
	if mode == "project" {
		project = &atomic.Pointer[domainkit.ProjectSchedule]{}
		mode = "managed"
		pro := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := project.Load()
			if p == nil || r.Method != "GET" || r.URL.Path != "/internal/v1/professionals/project-contracts/"+p.Grant.Contract.String()+"/schedule" || r.Header.Get("Authorization") == "" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": p})
		}))
		t.Cleanup(pro.Close)
		t.Setenv("PROFESSIONAL_SERVICES_SERVICE_URL", pro.URL)
	}
	var offset atomic.Int64
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App {
		rt.Now = func() time.Time { return time.Now().UTC().Add(time.Duration(offset.Load())) }
		rt.Cfg.Loader = config.New()
		return usecases.New(rt)
	})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	owner, workspace, product, depot, packageSKU := seedRentalProduct(t, k, proofs, required)
	k.Media.Reply = func(c domaintest.Call) (int, any) {
		if c.Path == "/internal/v1/media/"+policyDocument.String() {
			return 200, map[string]any{"media_id": policyDocument, "owner_domain": "artisan", "owner_type": "USER", "owner_id": owner, "media_class": "VERIFICATION_DOCUMENT", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
		}
		return 200, map[string]any{"media_id": strings.TrimPrefix(c.Path, "/internal/v1/media/"), "owner_domain": "artisan", "owner_type": "USER", "owner_id": owner, "media_class": "IMAGE", "access_classification": "DOMAIN_RESTRICTED", "status": "READY", "scan_status": "CLEAN"}
	}
	photo := func() ids.ID {
		id := ids.New()
		exec("INSERT INTO vendor_product_uploads(media_id,workspace_id,created_by,purpose) VALUES($1,$2,$3,'IMAGE')", id, workspace, owner)
		return id
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	vendor := func(path string, data any) domaintest.Response {
		return k.Actor(owner, "POST", "/vendor/"+path, ids.New().String(), data)
	}
	call := func(who ids.ID, path string, data any) domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: who}, "POST", "/vendor-artisan/rentals/"+path, ids.New().String(), data)
	}
	buyer, other := ids.New(), ids.New()
	registration := map[string]any{"product_id": product, "product_version": 1, "warehouse_id": depot, "serial": "M-20", "rate_unit": "DAY", "rate_minor": 4000, "minimum_units": 1, "maximum_units": 5, "deposit_minor": 5000, "currency": "NGN", "collection_terms": "Collect during opening hours"}
	destination := ids.New()
	if site {
		registration["site_delivery_terms"] = "Vendor delivers locally at the agreed rate"
	}
	equipment := expect(vendor("equipment", registration), 201)["id"].(string)
	expect(vendor("equipment", registration), 409)
	start := time.Now().UTC().Add(5 * time.Minute)
	quote := map[string]any{"equipment_id": equipment, "starts_at": start, "units": 1}
	expect(call(buyer, "quote", quote), 404)
	browse := func(query string, want int) []any {
		t.Helper()
		r := k.Service(platform.MarketplaceService, ids.Nil, "GET", "/vendor-artisan/rental-catalogue?"+query, "", nil)
		d := expect(r, want)
		if want != 200 {
			return nil
		}
		for _, raw := range []string{"M-20", workspace, owner.String(), "Collect during opening hours", depot.String()} {
			if strings.Contains(string(r.Raw), raw) {
				t.Fatal("private rental data")
			}
		}
		return d["items"].([]any)
	}
	period := func(t time.Time) string { return "rate_unit=DAY&units=1&starts_at=" + t.UTC().Format(time.RFC3339Nano) }
	if len(browse(period(start), 200)) != 0 {
		t.Fatal("uninspected equipment")
	}
	base := "equipment/" + equipment
	check := map[string]any{"version": 1, "media_id": photo(), "safe": true, "ends_at": start.AddDate(0, 0, 9), "detail": "Engine and blade inspected"}
	expect(vendor(base+"/inspections", check), 200)
	maintenance := map[string]any{"version": 2, "starts_at": start.AddDate(0, 0, 3), "ends_at": start.AddDate(0, 0, 4), "detail": "Change blade"}
	expect(vendor(base+"/maintenance", maintenance), 200)
	if mode == "depot" {
		options := period(start) + "&q=mower&region=NG-LA&site_delivery=false&operator_required=false&min_price_minor=4000&max_price_minor=4000"
		items := browse(options, 200)
		if len(items) != 1 || items[0].(map[string]any)["id"] != equipment {
			t.Fatal("available equipment missing", items)
		}
		for _, f := range []string{period(start.AddDate(0, 0, 3)), period(start.AddDate(0, 0, 5)), "site_delivery=true", "operator_required=true", "max_price_minor=3999", "q=unknown", options + "&cursor=" + equipment} {
			if len(browse(f, 200)) != 0 {
				t.Fatal("wrong rental filter", f)
			}
		}
		for _, f := range []string{"units=1", "starts_at=x", "rate_unit=BAD", "site_delivery=x", "operator_required=x", "units=1&starts_at=2020-01-01T00:00:00Z&rate_unit=DAY"} {
			browse(f, 400)
		}
		expect(k.Service(platform.BusinessOperationsService, ids.Nil, "GET", "/vendor-artisan/rental-catalogue", "", nil), 403)
	}
	quote["starts_at"] = start.AddDate(0, 0, 3)
	expect(call(buyer, "quote", quote), 409)
	quote["starts_at"] = start
	if required {
		assertCode := func(code string) {
			t.Helper()
			denied := call(buyer, "quote", quote)
			expect(denied, 409)
			if !strings.Contains(string(denied.Raw), code) {
				t.Fatalf("expected %s: %s", code, denied.Raw)
			}
		}
		assertCode("COVERAGE_REQUIRED")
		evidence := map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": "vendor/garden-outdoor-property-exterior/gardening-tools", "cover_kind": "EQUIPMENT", "issuer": "Insurance Test", "policy_number": "ABC-123", "limit_minor": 30000, "currency": "NGN", "exclusions": "Commercial use", "starts_at": time.Now().UTC().Add(-time.Hour), "ends_at": time.Now().UTC().AddDate(0, 1, 0), "media_id": policyDocument}
		expect(k.Actor(owner, "POST", "/insurance/policies", ids.New().String(), evidence), 202)
		assertCode("WORKER_UNAVAILABLE")
	}
	quote["operator_booking_id"] = ids.New()
	expect(call(buyer, "quote", quote), 409)
	operator := seedRentalOperator(t, k, buyer, start, proofs)
	quote["operator_booking_id"] = operator
	expect(call(other, "quote", quote), 409)
	if mode == "package" {
		exerciseOperatorPackage(t, k, owner, ids.MustParse(workspace), product, packageSKU, buyer, operator, quote, call, &licenseLost)
		return
	}
	withOperator := expect(call(buyer, "quote", quote), 200)
	licenseLost.Store(true)
	operatorBooking := withOperator["id"].(string)
	operatorTerms := map[string]any{"digest": withOperator["digest"], "version": 1}
	expect(call(buyer, operatorBooking+"/reserve", operatorTerms), 409)
	licenseLost.Store(false)
	if required {
		expiredCover.Store(true)
		result := call(buyer, operatorBooking+"/reserve", operatorTerms)
		expect(result, 409)
		if !strings.Contains(string(result.Raw), "COVERAGE_REQUIRED") {
			t.Fatal(string(result.Raw))
		}
		expiredCover.Store(false)
	}
	expect(call(buyer, operatorBooking+"/reserve", operatorTerms), 200)
	cancelOperator := func() domaintest.Response {
		return k.ServiceAs(platform.MarketplaceService, serviceauth.Delegation{ActorDomain: platform.DomainMarketplace, ActorID: buyer}, "POST", "/vendor-artisan/bookings/"+operator.String()+"/cancel", ids.New().String(), domainkit.BuyerBooking{BookingInput: domainkit.BookingInput{Version: 1, Digest: strings.Repeat("c", 64)}, Buyer: buyer})
	}
	expect(cancelOperator(), 409)
	if required {
		var supervisor ids.ID
		if err := k.RT.Pool.QueryRow(ctx, "SELECT t.worker_id FROM artisan_service_bookings b JOIN artisan_service_slots t ON t.id=b.slot_id WHERE b.id=$1", operator).Scan(&supervisor); err != nil {
			t.Fatal(err)
		}
		session := ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", session, supervisor)
		unassign := func() domaintest.Response {
			return k.ActorSession(supervisor, session, "POST", "/artisan/bookings/"+operator.String()+"/assign-crew", ids.New().String(), map[string]any{"version": 1, "shift_ids": []ids.ID{}, "reason": "Release the operator for reassignment"})
		}
		expect(unassign(), 409)
		operatorTerms["version"] = 2
		expect(call(buyer, operatorBooking+"/cancel", operatorTerms), 200)
		expect(k.Actor(supervisor, "POST", "/artisan/jobs/"+operator.String()+"/stop-work", ids.New().String(), map[string]any{"version": 1, "reason": "Unsafe access to equipment"}), 200)
		stopped := call(buyer, "quote", quote)
		expect(stopped, 409)
		if !strings.Contains(string(stopped.Raw), "SITE_SAFETY_REQUIRED") {
			t.Fatal(string(stopped.Raw))
		}
		expect(k.ActorSession(supervisor, session, "POST", "/artisan/bookings/"+operator.String()+"/assign-crew", ids.New().String(), map[string]any{"version": 2, "shift_ids": []ids.ID{}, "reason": "Reassign operator after cancellation"}), 200)
		return
	}
	operatorTerms["version"] = 2
	expect(call(buyer, operatorBooking+"/cancel", operatorTerms), 200)
	expect(cancelOperator(), 200)
	delete(quote, "operator_booking_id")
	revoked.Store(true)
	expect(call(buyer, "quote", quote), 409)
	revoked.Store(false)
	if mode == "managed" {
		exerciseManagedRental(t, k, owner, ids.MustParse(equipment), start, photo, project, func(b domainkit.RentalBacking) { funding.Store(b) }, func() { offset.Store(int64(7 * time.Minute)) })
		return
	}
	managedBusinessFixture(t, k, domainkit.ManagedRental, domainkit.ManagedTerms{SourceVersion: 1, Listing: ids.MustParse(equipment), Revision: 1, Currency: "NGN", Amount: 9000, Deadline: time.Now().UTC().Add(time.Minute), Start: &start, Duration: 1})
	quote["destination_ref"] = destination
	if !site {
		expect(call(buyer, "quote", quote), 409)
		delete(quote, "destination_ref")
	}
	a := expect(call(buyer, "quote", quote), 200)
	b := expect(call(other, "quote", quote), 200)
	reserve := func(who ids.ID, data map[string]any) domaintest.Response {
		return call(who, data["id"].(string)+"/reserve", map[string]any{"digest": data["digest"], "version": 1})
	}
	expect(reserve(other, a), 404)
	if mode == "contention" {
		// Each buyer reviews a different quote. The shared resource is the
		// equipment calendar, not an idempotency key or a checkout record.
		buyers := []ids.ID{buyer, other}
		offers := []map[string]any{a, b}
		for len(buyers) < 100 {
			user := ids.New()
			buyers = append(buyers, user)
			offers = append(offers, expect(call(user, "quote", quote), 200))
		}
		results := concurrentRequests(t, "rental", len(buyers), func(i int) domaintest.Response { return reserve(buyers[i], offers[i]) })
		wins := 0
		var winner int
		for i, r := range results {
			if r.Status != 200 {
				expect(r, 409)
				continue
			}
			wins++
			winner = i
			if r.Data()["id"] != offers[i]["id"] || r.Data()["state"] != "HELD" {
				t.Fatal("unrelated reservation")
			}
		}
		if wins != 1 {
			t.Fatalf("expected one reservation, got %d", wins)
		}
		var count int
		var matched bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT count(*),coalesce(bool_and(id=$2 AND buyer_ref=$3),false) FROM vendor_rentals WHERE equipment_id=$1 AND state='HELD'`, equipment, offers[winner]["id"], buyers[winner]).Scan(&count, &matched); err != nil || count != 1 || !matched {
			t.Fatal("unexpected persisted rental holder", count, matched, err)
		}
		if len(browse(period(start), 200)) != 0 {
			t.Fatal("held equipment still available")
		}
		return
	}
	type result struct {
		who  ids.ID
		resp domaintest.Response
	}
	race := concurrentRequests(t, "rental", 2, func(i int) domaintest.Response {
		if i == 0 {
			return reserve(buyer, a)
		}
		return reserve(other, b)
	})
	x, y := result{buyer, race[0]}, result{other, race[1]}
	if y.resp.Status == 200 {
		x, y = y, x
	}
	held := expect(x.resp, 200)
	if mode == "depot" && len(browse(period(start), 200)) != 0 {
		t.Fatal("overlapping hold visible")
	}
	expect(y.resp, 409)
	buyer = x.who
	id := held["id"].(string)
	op := func(action string, ven bool, v int, extra map[string]any, want int) map[string]any {
		t.Helper()
		if mode == "site" && v >= 8 && action != "receive" {
			v++
		}
		extra["version"] = v
		extra["digest"] = held["digest"]
		if ven {
			return expect(vendor("rentals/"+id+"/"+action, extra), want)
		}
		return expect(call(buyer, id+"/"+action, extra), want)
	}
	maintenance["version"] = 3
	maintenance["starts_at"] = start
	expect(vendor(base+"/maintenance", maintenance), 409)
	op("extend", true, 2, map[string]any{"units": 4}, 409)
	revised := op("extend", true, 2, map[string]any{"units": 2}, 200)
	op("approve-extension", false, 3, map[string]any{"extension_digest": "wrong"}, 409)
	held = op("approve-extension", false, 3, map[string]any{"extension_digest": revised["extension_digest"]}, 200)
	if held["terms"].(map[string]any)["rent_minor"] != float64(8000) {
		t.Fatal("extension charge mismatch")
	}
	payment := domainkit.RentalBacking{Quote: ids.MustParse(id), State: "UNATTEMPTED", Business: "rental:" + id, Buyer: buyer, Digest: held["digest"].(string), Currency: "NGN", Rent: 8000, Deposit: 5000}
	funding.Store(payment)
	confirm := map[string]any{"payment_quote_id": payment.Quote}
	op("earnings", true, 4, map[string]any{}, 200)
	op("authorize", false, 5, confirm, 200)
	op("confirm", false, 6, confirm, 409)
	payment.State = "VERIFIED_SUCCESS"
	payment.Protected = true
	funding.Store(payment)
	op("confirm", false, 6, confirm, 409)
	intentID, allocationID := ids.New(), ids.New()
	payment.Intent, payment.Allocation = &intentID, &allocationID
	funding.Store(payment)
	op("confirm", false, 6, confirm, 200)
	var matched bool
	if err := k.RT.Pool.QueryRow(t.Context(), "SELECT EXISTS(SELECT FROM provider_earning_references WHERE authority_id=$1 AND quote_ref=$1 AND intent_ref=$2 AND allocation_ref=$3 AND workspace_id=$4 AND role='VENDOR')", id, intentID, allocationID, workspace).Scan(&matched); err != nil || !matched {
		t.Fatal("missing rental earnings authority", err)
	}
	assertClosureGuard(t, k, workspace, "VENDOR", "RENTAL", id, true)
	offset.Store(int64(7 * time.Minute))
	if site {
		proof := map[string]any{"media_id": photo(), "detail": "Recorded condition at dispatch"}
		op("handover", true, 7, proof, 409)
		dispatched := op("dispatch", true, 7, proof, 200)
		if dispatched["dispatched_at"] == nil || dispatched["state"] != "CONFIRMED" {
			t.Fatal("dispatch treated as handover")
		}
		ack := map[string]any{"destination_ref": ids.New(), "detail": "Received with no visible damage"}
		op("receive", false, 8, ack, 409)
		if mode == "failed" {
			op("return", true, 8, map[string]any{"detail": "Delivery returned to depot", "usage_minutes": 1}, 409)
			op("return", true, 8, map[string]any{"detail": "Delivery returned to depot", "usage_minutes": 0}, 200)
			evidence := map[string]any{"media_id": photo(), "detail": "Inspection after failed delivery", "damage_minor": 1, "safe": false}
			op("inspect", true, 9, evidence, 409)
			evidence["damage_minor"] = 0
			evidence["safe"] = true
			op("inspect", true, 9, evidence, 200)
			op("close", true, 10, map[string]any{}, 409)
			payment.Refund = 5000
			payment.Protected = false
			funding.Store(payment)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			var closed bool
			if err := k.RT.Pool.QueryRow(ctx, "SELECT state='CLOSED' AND handed_at IS NULL AND returned_at IS NOT NULL AND (agreement->>'refunded_minor')::bigint=5000 FROM vendor_rentals WHERE id=$1", id).Scan(&closed); err != nil || !closed {
				t.Fatal("failed delivery", err)
			}
			return
		}
		ack["destination_ref"] = destination
		if d := op("receive", false, 8, ack, 200); d["received_at"] == nil || d["state"] != "OUT" {
			t.Fatal("buyer receipt did not change custody")
		}
	} else {
		op("handover", true, 7, map[string]any{"media_id": photo(), "detail": "Inspected before handover"}, 200)
	}
	// The first extra day ends at the scheduled maintenance boundary.
	op("continuations", true, 8, map[string]any{"units": 2}, 409)
	additional := op("continuations", true, 8, map[string]any{"units": 1}, 201)
	extraTerms := additional["terms"].(map[string]any)
	if extraTerms["continuation_of"] != id || extraTerms["rent_minor"] != float64(4000) || extraTerms["deposit_minor"] != float64(0) {
		t.Fatal(extraTerms)
	}
	additionalID := additional["id"].(string)
	nextPay := domainkit.RentalBacking{Quote: ids.MustParse(additionalID), State: "UNATTEMPTED", Business: "rental:" + additionalID, Buyer: buyer, Digest: additional["digest"].(string), Currency: "NGN", Rent: 4000}
	extraFunding.Store(nextPay)
	guest := ids.New()
	body := map[string]any{"version": 1, "digest": additional["digest"]}
	expect(call(guest, additionalID+"/reserve", body), 404)
	expect(call(buyer, additionalID+"/reserve", body), 200)
	if mode == "early" {
		op("request-early-return", false, 8, map[string]any{"return_by": start.Add(time.Hour), "detail": "Work is complete", "agreed_rent_minor": 8000}, 409)
	}
	body["version"] = 2
	expect(vendor("rentals/"+additionalID+"/earnings", body), 200)
	body["version"], body["payment_quote_id"] = 3, additionalID
	expect(call(buyer, additionalID+"/authorize", body), 200)
	body["version"] = 4
	expect(call(buyer, additionalID+"/confirm", body), 409)
	nextPay.State = "VERIFIED_SUCCESS"
	nextPay.Protected = true
	extraIntent, extraAllocation := ids.New(), ids.New()
	nextPay.Intent, nextPay.Allocation = &extraIntent, &extraAllocation
	extraFunding.Store(nextPay)
	if addon := expect(call(buyer, additionalID+"/confirm", body), 200); addon["state"] != "CLOSED" {
		t.Fatal(addon)
	}
	expectedVersion := 9
	if site {
		expectedVersion++
	}
	var extended bool
	if err = k.RT.Pool.QueryRow(ctx, `SELECT ends_at=$2 AND version=$4 AND agreement->>'digest'=$3 AND agreement->'terms'->>'deposit_minor'='5000' FROM vendor_rentals WHERE id=$1`, id, start.AddDate(0, 0, 3).Truncate(time.Microsecond), payment.Digest, expectedVersion).Scan(&extended); err != nil || !extended {
		t.Fatal("extension payment did not preserve original charge", err)
	}
	if mode == "early" {
		var handed time.Time
		if err := k.RT.Pool.QueryRow(ctx, "SELECT handed_at FROM vendor_rentals WHERE id=$1", id).Scan(&handed); err != nil {
			t.Fatal(err)
		}
		by := start.Add(time.Hour)
		req := map[string]any{"return_by": by, "detail": "Finished cutting the second lawn", "agreed_rent_minor": 8000}
		op("request-early-return", false, 9, req, 409) // Excludes the paid continuation.
		req["agreed_rent_minor"] = 12000
		req["return_by"] = start.AddDate(0, 0, 3)
		op("request-early-return", false, 9, req, 409)
		req["return_by"] = by
		expect(call(guest, id+"/request-early-return", req), 404)
		request := func(version int) string {
			t.Helper()
			res := op("request-early-return", false, version, req, 200)
			offer := res["early_return"].(map[string]any)
			if res["state"] != "OUT" || offer["accepted"] != false || offer["agreed_rent_minor"] != 12000.0 {
				t.Fatal(res)
			}
			return offer["digest"].(string)
		}
		first := request(9)
		decision := map[string]any{"early_return_digest": "wrong", "approve_early_return": true, "detail": "Depot staffed for earlier return"}
		op("decide-early-return", true, 10, decision, 409)
		decision["early_return_digest"] = first
		decision["approve_early_return"] = false
		decision["detail"] = "Depot closed at the requested time"
		op("decide-early-return", true, 10, decision, 200)
		second := request(11)
		if second == first {
			t.Fatal("superseded request digest reused")
		}
		op("decide-early-return", true, 12, decision, 409)
		offset.Store(int64(70 * time.Minute))
		decision["early_return_digest"] = second
		op("decide-early-return", true, 12, decision, 409)
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		by = start.Add(2 * time.Hour)
		req["return_by"] = by
		decision["early_return_digest"] = request(13)
		decision["approve_early_return"] = true
		decision["detail"] = "Agreed new depot return time"
		accepted := op("decide-early-return", true, 14, decision, 200)
		if accepted["early_return"].(map[string]any)["accepted"] != true || accepted["state"] != "OUT" || accepted["digest"] != payment.Digest {
			t.Fatal(accepted)
		}
		op("continuations", true, 15, map[string]any{"units": 1}, 409)
		op("close", true, 15, map[string]any{}, 409)
		offset.Store(int64(130 * time.Minute))
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		var overdue bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT r.state='OVERDUE' AND r.ends_at=$2 AND r.pending_return_at IS NULL
 AND r.handed_at=$3 AND r.returned_at IS NULL AND e.state='OUT'
 AND (SELECT count(*) FROM vendor_rental_history h WHERE h.rental_id=r.id AND h.action='request-early-return' AND h.actor_kind='BUYER')=3
 FROM vendor_rentals r JOIN vendor_equipment e ON r.equipment_id=e.id WHERE r.id=$1`, id, by.Truncate(time.Microsecond), handed).Scan(&overdue); err != nil || !overdue {
			t.Fatal("custody lost on late return", err)
		}
		assertClosureGuard(t, k, workspace, "VENDOR", "RENTAL", id, true)
		var version int64
		if err := k.RT.Pool.QueryRow(ctx, "SELECT version FROM provider_workspaces WHERE id=$1", workspace).Scan(&version); err != nil {
			t.Fatal(err)
		}
		session := ids.New()
		exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '5 hours',now())", session, owner)
		closure := func(path string, data map[string]any, want int) map[string]any {
			t.Helper()
			return expect(k.ActorSession(owner, session, "POST", path, ids.New().String(), data), want)
		}
		requestID := closure("/workspaces/"+workspace+"/closure-requests", map[string]any{"version": version, "detail": "Closing garden equipment hire"}, 202)["id"].(string)
		path := "/privacy/requests/" + requestID
		check := func(state string) any {
			t.Helper()
			exec("UPDATE provider_privacy_requests SET next_check=now() WHERE id=$1", requestID)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			res := expect(k.Actor(owner, "GET", path, "", nil), 200)
			if res["state"] != state {
				t.Fatal("closure", res)
			}
			return res["version"]
		}
		inspectRecord := func(archived bool, state string) {
			t.Helper()
			history := path + "/rental-custody"
			if r := k.Actor(k.Account("other-return-"+ids.New().String()+"@example.test"), "GET", history, "", nil); r.Status != 200 || len(r.Items()) != 0 {
				t.Fatal("foreign custody data", string(r.Raw))
			}
			r := k.Actor(owner, "GET", history, "", nil)
			if r.Status != 200 || len(r.Items()) != 1 || strings.Contains(string(r.Raw), buyer.String()) || strings.Contains(string(r.Raw), equipment) || strings.Contains(string(r.Raw), "serial") {
				t.Fatal("unexpected custody scope", string(r.Raw))
			}
			row := r.Items()[0].(map[string]any)
			if row["rental_id"] != id || row["return_outstanding"] != !archived || row["archived"] != archived || row["state"] != state ||
				!archived && row["equipment_state"] != "OUT" ||
				archived && (row["returned_at"] == nil || row["equipment_state"] == "OUT") {
				t.Fatal("wrong custody", row)
			}
		}
		blocked := check("BLOCKED")
		closure(path+"/complete", map[string]any{"version": blocked}, 409)
		inspectRecord(false, "OVERDUE")
		op("return", true, 16, map[string]any{"detail": "Received at depot", "usage_minutes": 65}, 200)
		op("inspect", true, 17, map[string]any{"media_id": photo(), "detail": "Condition unchanged", "damage_minor": 0, "safe": true}, 200)
		op("close", true, 18, map[string]any{}, 409)
		assertClosureGuard(t, k, workspace, "VENDOR", "RENTAL", id, true)
		payment.Refund, payment.Protected = 5000, false
		funding.Store(payment)
		closed := op("close", true, 18, map[string]any{}, 200)
		if closed["state"] != "CLOSED" || closed["refunded_minor"] != 5000.0 || closed["damage_minor"] != 0.0 {
			t.Fatal(closed)
		}
		assertClosureGuard(t, k, workspace, "VENDOR", "RENTAL", id, false)
		ready := check("READY")
		closure(path+"/complete", map[string]any{"version": ready}, 200)
		inspectRecord(true, "CLOSED")
		// Reversal can reopen the deposit independently of workspace status.
		for _, rev := range []bool{true, false} {
			if rev {
				payment.Refund, payment.Protected = 0, true
			} else {
				payment.Refund, payment.Protected = 5000, false
			}
			funding.Store(payment)
			exec("UPDATE vendor_rentals SET next_payment_check=now() WHERE id=$1", id)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			if rev {
				inspectRecord(true, "REFUND_DUE")
			} else {
				inspectRecord(true, "CLOSED")
			}
		}
		if _, err := k.RT.Pool.Exec(ctx, "UPDATE vendor_rental_closure_receipts SET equipment_state='OUT' WHERE request_id=$1", requestID); err == nil {
			t.Fatal("archived custody was changed")
		}
		return
	}
	op("breakdown", false, 9, map[string]any{"detail": "Bent blade"}, 200)
	registration["serial"] = "M-21"
	spare := expect(vendor("equipment", registration), 201)["id"].(string)
	offerBody := map[string]any{"equipment_id": spare, "media_id": photo(), "detail": "Replace damaged mower without changing the price"}
	op("offer-replacement", true, 10, offerBody, 409)
	check["media_id"] = photo()
	expect(vendor("equipment/"+spare+"/inspections", check), 200)
	offer := op("offer-replacement", true, 10, offerBody, 200)["replacement"].(map[string]any)
	accept := map[string]any{"equipment_id": spare, "replacement_digest": "stale"}
	op("accept-replacement", false, 11, accept, 409)
	accept["replacement_digest"] = offer["digest"]
	payment.Protected = false
	funding.Store(payment)
	op("accept-replacement", false, 11, accept, 409)
	payment.Protected = true
	funding.Store(payment)
	swapped := op("accept-replacement", false, 11, accept, 200)
	if swapped["current_equipment_id"] != spare || swapped["digest"] != payment.Digest || swapped["terms"].(map[string]any)["equipment_id"] != equipment {
		t.Fatal("replacement altered paid terms")
	}
	var swappedOK bool
	if err = k.RT.Pool.QueryRow(ctx, `SELECT bad.state='UNSAFE' AND spare.state='OUT' AND x.equipment_id=spare.id FROM vendor_equipment bad,vendor_equipment spare,vendor_rentals x WHERE bad.id=$1 AND spare.id=$2 AND x.id=$3`, equipment, spare, id).Scan(&swappedOK); err != nil || !swappedOK {
		t.Fatal("serial state", err)
	}
	op("return", true, 12, map[string]any{"detail": "Received at depot", "usage_minutes": 1}, 200)
	inspect := map[string]any{"media_id": photo(), "detail": "Estimate for bent blade", "damage_minor": 1500, "safe": false}
	op("inspect", true, 13, inspect, 200)
	op("dispute", false, 14, map[string]any{"damage_minor": 1500, "detail": "Please review replacement cost"}, 200)
	op("close", true, 15, map[string]any{}, 409)
	inspect["media_id"] = photo()
	if site {
		op("remedy", false, 15, map[string]any{"damage_minor": 1400, "detail": "Please review the assessment"}, 409)
		result := op("remedy", false, 15, map[string]any{"damage_minor": 1500, "detail": "Please review the assessment"}, 200)
		if result["remedy_state"] != "QUEUED" {
			t.Fatal(result)
		}
		op("inspect", true, 16, inspect, 409)
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		forged.Store(true)
		if e := k.App.Sweep(ctx); e == nil {
			t.Fatal("misbound case")
		}
		op("close", true, 17, map[string]any{}, 409)
		forged.Store(false)
		exec("UPDATE vendor_rental_remedies SET next_attempt=now()")
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
		op("close", true, 18, map[string]any{}, 409)
		payment.Refund = 5000
		payment.Protected = false
		funding.Store(payment)
		closed := op("close", true, 18, map[string]any{}, 200)
		if closed["state"] != "CLOSED" || closed["remedy_state"] != "APPROVED" || closed["damage_minor"] != 0.0 {
			t.Fatal(closed)
		}
	} else {
		inspect["damage_minor"] = 1000
		op("inspect", true, 15, inspect, 200)
		op("accept-damage", false, 16, map[string]any{"damage_minor": 1000, "detail": "Accepted revised cost"}, 200)
		op("close", true, 17, map[string]any{}, 409)
		payment.Refund = 4000
		payment.Protected = false
		funding.Store(payment)
		version := 17
		if partial {
			payment.Refund, payment.Protected = 0, true
			funding.Store(payment)
			op("remedy", false, 17, map[string]any{"damage_minor": 1000, "detail": "Please return the remaining deposit"}, 200)
			payment.Refund, payment.Protected = 4000, false
			funding.Store(payment)
			op("close", true, 18, map[string]any{}, 409)
			exec("UPDATE vendor_rentals SET next_payment_check=now() WHERE state='REFUND_DUE'")
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			op("close", true, 19, map[string]any{}, 409)
			exec("UPDATE vendor_rental_remedies SET next_attempt=now()")
			payment.Refund, payment.Protected = 0, true
			funding.Store(payment)
			if e := k.App.Sweep(ctx); e != nil {
				t.Fatal(e)
			}
			payment.Refund, payment.Protected = 4000, false
			funding.Store(payment)
			version = 20
		}
		closed := op("close", true, version, map[string]any{}, 200)
		if closed["state"] != "CLOSED" || closed["refunded_minor"] != 4000.0 || closed["damage_minor"] != 1000.0 || partial && closed["remedy_state"] != "APPROVED" {
			t.Fatal(closed)
		}
	}
	assertClosureGuard(t, k, workspace, "VENDOR", "RENTAL", id, false)
	// Preserve the two cancellations and the settled rental, hide the competing quote.
	history := k.Actor(owner, "GET", "/vendor/rentals", "", nil)
	counts := map[string]int{}
	for _, r := range history.Items() {
		counts[r.(map[string]any)["state"].(string)]++
	}
	if history.Status != 200 || len(history.Items()) != 4 || counts["CANCELLED"] != 2 || counts["CLOSED"] != 2 {
		t.Fatal("vendor rental history", history.Status, counts)
	}
	if len(k.Actor(owner, "GET", "/vendor/equipment", "", nil).Items()) != 2 {
		t.Fatal("equipment history")
	}
	exec("UPDATE vendor_rentals SET expires_at=now()-interval '1 minute' WHERE state='QUOTED'")
	if e := k.App.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	var expired int
	if err := k.RT.Pool.QueryRow(ctx, "SELECT count(*) FROM vendor_rentals WHERE state='EXPIRED'").Scan(&expired); err != nil || expired != 1 {
		t.Fatal(expired, err)
	}
}

func seedRentalOperator(t *testing.T, k *domaintest.Kit, buyer ids.ID, start time.Time, proofs map[string]map[string]any, requiredCover ...string) ids.ID {
	t.Helper()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(t.Context(), query, args...); e != nil {
			t.Fatal(e)
		}
	}
	owner := k.Account("equipment-company@example.test")
	worker := k.Account("qualified-operator@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id IN ($1,$2)", owner, worker)
	draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "BUSINESS", "roles": []string{"ARTISAN"}})
	if draft.Status != 201 {
		t.Fatal(string(draft.Raw))
	}
	workspace, flow := draft.Data()["workspace_id"], draft.Data()["id"]
	legal, proof, role, c, v := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	exec("UPDATE provider_workspaces SET legal_name='Equipment Ltd',registration_country='NG',registration_registry='CAC',registration_number='OP123' WHERE id=$1", workspace)
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'BUSINESS_REGISTRATION',$2,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	exec("INSERT INTO provider_verified_business_registrations(country,registry,registration_no,workspace_id,verification_id) VALUES('NG','CAC','OP123',$1,$2)", workspace, proof)
	const category = "artisan/manpower-property-support/equipment-operators"
	exec("INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'ARTISAN','ACTIVE')", role, workspace)
	exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'ARTISAN',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
	exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '60 days')`, c, legal, ids.New(), proof, v)
	exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'ARTISAN',$3,'ACTIVE',$4)`, role, workspace, category, c)
	proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "BUSINESS", "subject": map[string]any{"subject_id": workspace, "subject_type": "BUSINESS", "subject_domain": "artisan"}}
	proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "ARTISAN", "category_key": category}}
	policy, service, slot, booking := ids.New(), ids.New(), ids.New(), ids.New()
	var typ ids.ID
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT id FROM provider_taxonomy_nodes WHERE key=$1", category+"/operators/qualified-machinery-personnel").Scan(&typ); e != nil {
		t.Fatal(e)
	}
	exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),$5,repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New(), map[string]any{"retired": false, "required_cover": append([]string{}, requiredCover...)})
	var label string
	if e := k.RT.Pool.QueryRow(t.Context(), "SELECT label FROM provider_taxonomy_nodes WHERE id=$1", typ).Scan(&label); e != nil {
		t.Fatal(e)
	}
	terms := domainkit.ServiceTerms{Type: typ, Schema: 1, Scope: "Licensed machinery operator", Model: "FIXED", Mode: "BOOKING", Rate: 17000, Currency: "NGN", Capacity: 1, Areas: []string{"NG-LA"}}
	payload := struct {
		domainkit.ServiceTerms
		Attributes map[string]int `json:"attributes"`
	}{terms, map[string]int{"duration_minutes": 1440, "crew_size": 1}}
	exec(`WITH s AS (INSERT INTO artisan_services(id,workspace_id,service_type_id,version,state) VALUES($1,$2,$3,1,'PUBLISHED') RETURNING id)
 INSERT INTO artisan_service_versions(service_id,version,schema_version,schema_snapshot,payload,created_by) SELECT id,1,1,'{}',$5,$4 FROM s`, service, workspace, typ, owner, payload)
	exec(`INSERT INTO artisan_service_reviews(service_id,version,policy_id,category_case_id,digest,admin_case,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, service, policy, c, ids.New())
	end := start.AddDate(0, 0, 1)
	exec(`INSERT INTO artisan_service_slots(id,service_id,service_version,worker_id,region,zone,starts_at,ends_at) VALUES($1,$2,1,$3,'NG-LA','Africa/Lagos',$4,$5)`, slot, service, owner, start, end)
	exec(`INSERT INTO artisan_service_bookings(id,slot_id,buyer_ref,snapshot,digest,state,expires_at,accepted_at) VALUES($1,$2,$3,$5,repeat('c',64),'CONFIRMED',$4,now())`, booking, slot, buyer, end, domainkit.BookingTerms{Service: domainkit.PublicService{ID: service, Version: 1, Name: label, Category: category, ServiceTerms: terms, Crew: 1, Duration: 1440}})
	member, qual, shift, doc, cert, identity, license := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO provider_staff(id,workspace_id,invited_by,invitee_email,account_id,permissions,state,notification_recipient,accepted_at) VALUES($1,$2,$3,'qualified-operator@example.test',$4,ARRAY['ARTISAN_FIELD'],'ACTIVE',$5,now())`, member, workspace, owner, worker, ids.New())
	exec(`INSERT INTO artisan_worker_checks(id,membership_id,category_key,worker_name,identity_media,trade_media,identity_case,trade_case) VALUES($1,$2,$3,'Equipment Operator',$4,$5,$6,$7)`, qual, member, category, doc, cert, identity, license)
	for kind, media := range map[string]ids.ID{"IDENTITY": doc, "PROFESSIONAL_CREDENTIAL": cert} {
		ref := identity
		if kind != "IDENTITY" {
			ref = license
		}
		raw, _ := json.Marshal([]any{kind, member, worker, category, "Equipment Operator", media})
		proofs[ref.String()] = map[string]any{"verification_id": ref, "verification_type": kind, "caller_reference": "worker:" + security.SHA256Hex(raw), "subject": map[string]any{"subject_type": "USER", "subject_domain": "artisan", "subject_id": worker}}
	}
	exec(`INSERT INTO artisan_worker_shifts(id,qualification_id,region,starts_at,ends_at,eligible_until) VALUES($1,$2,'NG-LA',$3,$4,$4)`, shift, qual, start, end)
	exec(`INSERT INTO artisan_crew_assignments(id,booking_id,slot_id,shift_id,lead_worker,assigned_by) VALUES($1,$2,$3,$4,true,$5)`, ids.New(), booking, slot, shift, owner)
	return booking
}

func seedRentalProduct(t *testing.T, k *domaintest.Kit, proofs map[string]map[string]any, required ...bool) (ids.ID, string, ids.ID, ids.ID, ids.ID) {
	t.Helper()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := k.RT.Pool.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const category = "vendor/garden-outdoor-property-exterior/gardening-tools"
	typ := ids.MustParse("9303beff-fa8d-5c22-aafa-5603ed3e0fd9")
	policy := ids.New()
	exec(`INSERT INTO provider_publication_policies(id,type_id,schema_version,revision,effective_at,policy,digest,maker_id,checker_id)
 VALUES($1,$2,1,1,now(),'{"retired":false,"listing_modes":["RENTAL"]}',repeat('a',64),$3,$4)`, policy, typ, ids.New(), ids.New())
	owner := k.Account("rental@example.test")
	exec("UPDATE domain_accounts SET email_verified_at=now() WHERE id=$1", owner)
	draft := k.Actor(owner, "POST", "/onboarding", ids.New().String(), map[string]any{"legal_type": "INDIVIDUAL", "roles": []string{"VENDOR"}})
	if draft.Status != 201 {
		t.Fatal(string(draft.Raw))
	}
	workspace, flow := draft.Data()["workspace_id"], draft.Data()["id"]
	legal, proof, role, c, v := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	exec(`INSERT INTO provider_workspace_verification_cases(id,workspace_id,requirement_key,subject_id,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,'IDENTITY',$3,$3,$4,ARRAY[$5]::uuid[])`, legal, workspace, owner, proof, ids.New())
	exec(`INSERT INTO provider_role_grants(id,workspace_id,role,state) VALUES($1,$2,'VENDOR','ACTIVE')`, role, workspace)
	exec(`INSERT INTO provider_category_verification_cases(id,workspace_id,application_flow_id,provider_role,category_key,opened_by,verification_id,evidence_media_ids)
 VALUES($1,$2,$3,'VENDOR',$4,$5,$6,ARRAY[$7]::uuid[])`, c, workspace, flow, category, owner, v, ids.New())
	exec(`INSERT INTO provider_eligibility_reviews(category_case_id,legal_case_id,admin_case_id,legal_verification_id,category_verification_id,state,admin_version,expires_at)
 VALUES($1,$2,$3,$4,$5,'APPROVED',1,now()+interval '60 days')`, c, legal, ids.New(), proof, v)
	exec(`INSERT INTO provider_category_grants(role_id,workspace_id,role,category_key,state,category_case_id) VALUES($1,$2,'VENDOR',$3,'ACTIVE',$4)`, role, workspace, category, c)
	proofs[proof.String()] = map[string]any{"verification_id": proof, "caller_reference": "provider-legal:" + legal.String(), "verification_type": "IDENTITY", "subject": map[string]any{"subject_id": owner, "subject_type": "USER", "subject_domain": "artisan"}}
	proofs[v.String()] = map[string]any{"verification_id": v, "caller_reference": "provider-category:" + c.String(), "verification_type": "PROVIDER_CATEGORY", "subject": map[string]any{"subject_id": c, "subject_type": "PROVIDER_CATEGORY", "subject_domain": "artisan"}, "provider_category": map[string]any{"workspace_id": workspace, "role": "VENDOR", "category_key": category}}
	product, sku, depot := ids.New(), ids.New(), ids.New()
	exec(`WITH p AS (INSERT INTO vendor_products(id,workspace_id,category_type_id,state,version) VALUES($1,$2,$3,'PUBLISHED',1) RETURNING id)
 INSERT INTO vendor_product_versions(product_id,version,schema_version,schema_snapshot,payload,created_by)
 SELECT id,1,1,'{}',$4,$5 FROM p`, product, workspace, typ, map[string]any{"title": "Mower", "region": "NG-LA", "warranty_terms": "Factory defects", "warranty_days": 30, "warranty_issuer": "Factory", "return_window_days": 14, "currency": "NGN", "attributes": map[string]any{"unit_of_sale": "PIECE", "operator_required": len(required) > 0 && required[0]}, "listing_modes": []string{"RENTAL"}, "variants": []any{map[string]any{"id": sku, "price_minor": 100, "label": "A"}}}, owner)
	exec(`INSERT INTO vendor_publication_reviews(product_id,version,policy_id,category_case_id,digest,admin_case_id,decision) VALUES($1,1,$2,$3,repeat('b',64),$4,'KEEP')`, product, policy, c, ids.New())

	exec(`INSERT INTO vendor_warehouses(id,workspace_id,name,region,address) VALUES($1,$2,'Depot','NG-LA','Site')`, depot, workspace)

	return owner, workspace.(string), product, depot, sku
}
