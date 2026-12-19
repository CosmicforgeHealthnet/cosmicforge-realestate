package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestCrewCompensation(t *testing.T) { exerciseVisitModel(t, false, true, false, false, true) }

func exerciseCrewCompensation(t *testing.T, k *domaintest.Kit, owner, worker, other, ownerSession, company, booking, sheet ids.ID, lost *atomic.Bool) {
	ctx := t.Context()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	expect := func(r domaintest.Response, want int) map[string]any {
		t.Helper()
		if r.Status != want {
			t.Fatalf("expected %d, got %d: %s", want, r.Status, r.Raw)
		}
		return r.Data()
	}
	workerSession := ids.New()
	exec("INSERT INTO auth_sessions(id,account_id,created_at,last_refreshed_at,expires_at,provider_step_up_at) VALUES($1,$2,now(),now(),now()+interval '1 hour',now())", workerSession, worker)
	draft := map[string]any{"workspace_id": company, "source": "CREW", "source_id": sheet, "due_at": time.Now().UTC().Add(24 * time.Hour)}
	expect(k.Actor(worker, "POST", "/finance/invoices", ids.New().String(), draft), 404)
	invoice := ids.MustParse(expect(k.Actor(owner, "POST", "/finance/invoices", ids.New().String(), draft), 201)["id"].(string))
	bill := "/finance/invoices/" + invoice.String()
	expect(k.ActorSession(owner, ownerSession, "POST", bill+"/issue", ids.New().String(), map[string]int{"version": 1, "amount_minor": 2400}), 200)
	path := "/artisan/timesheets/" + sheet.String() + "/payment"
	expect(k.ActorSession(worker, workerSession, "GET", path, "", nil), 404)
	// The approved attendance and invoice were produced by the real handlers.
	// Use a signed-service fixture for the earlier company funding projection.
	source, companyWallet := ids.New(), ids.New()
	exec(`INSERT INTO artisan_booking_payments(id,booking_id,workspace_id,owner_id,buyer_ref,wallet_ref,proof_ref,version,expires_at,agreement_digest,report_digest,labour_minor,materials_minor,callout_minor,terms_digest,amount_minor,intent_ref,allocation_ref,state)
 SELECT $1,id,$2,$3,buyer_ref,$4,$5,version,now()+interval '1 day',repeat('a',64),repeat('b',64),3000,0,0,repeat('c',64),3000,$6,$7,'FUNDED'
 FROM artisan_service_bookings WHERE id=$8`, source, company, owner, companyWallet, ids.New(), ids.New(), ids.New(), booking)
	exec(`INSERT INTO provider_service_payment_refs(booking_id,quote_ref,intent_ref,allocation_ref,amount_minor,fee_minor,tax_minor,currency,funding_confirmed,reversed)
 SELECT booking_id,id,intent_ref,allocation_ref,amount_minor,0,0,'NGN',true,false FROM artisan_booking_payments WHERE id=$1`, source)
	policy, wallet, identity, intent, allocation, line := ids.New(), ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	var latest atomic.Value
	var payouts atomic.Int32
	payout := ids.New()
	var forged atomic.Bool
	until := time.Now().UTC().Truncate(time.Microsecond).Add(30 * time.Minute)
	payment := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("unsigned company request")
		}
		w.Header().Set("Content-Type", "application/json")
		send := func(data any) { _ = json.NewEncoder(w).Encode(map[string]any{"data": data}) }
		path := strings.TrimPrefix(r.URL.Path, "/internal/v1/")
		switch path {
		case "provider-wallets/" + source.String():
			send(map[string]any{"account_id": company, "authority_id": source, "wallet_id": companyWallet, "role": "SERVICE_COMPANY", "state": "ACTIVE", "currency": "NGN"})
		case "provider-wallets/" + invoice.String():
			a := allocation
			if forged.Load() {
				a = ids.New()
			}
			send(map[string]any{"account_id": worker, "authority_id": invoice, "wallet_id": wallet, "role": "ARTISAN", "state": "ACTIVE", "currency": "NGN", "lines": []any{map[string]any{"line_id": line, "allocation_id": a, "amount_minor": 2270, "released_minor": 2270}}})
		case "crew-collections/" + invoice.String():
			send(latest.Load())
		case "crew-collections":
			var in domainkit.CrewCollection
			if e := json.NewDecoder(r.Body).Decode(&in); e != nil {
				t.Error(e)
				return
			}
			d := in.Terms
			if d.Amount != 2400 || d.Tax != 11 || d.Fee != 119 || d.Digest() != in.Consent || d.Employee != worker || d.Payment != invoice || d.EmployerAuthority != source || d.Assignment.IsZero() {
				t.Error("bad worker consent", in)
			}
			b := domainkit.CrewBacking{Payment: d.Payment, Sheet: d.Sheet, Payer: company, Terms: in.Consent, Amount: d.Amount, Tax: d.Tax, Fee: d.Fee, State: "PENDING", Intent: &intent}
			if in.Action != "COLLECT" {
				b.Allocation = &allocation
				b.State = "FUNDED"
			}
			if in.Action == "RELEASE" {
				b.State = "RELEASED"
				b.Released = 2270
			}
			latest.Store(b)
			if forged.Load() {
				b.Sheet = ids.New()
			}
			send(b)
		default:
			var body map[string]any
			if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
				t.Error(path, e)
				return
			}
			switch path {
			case "financial-policies/resolve":
				if body["policy_key"] != "ARTISAN_MANPOWER" || body["contract_type"] != "APPROVED_TIMESHEET" {
					t.Error("wrong policy", body)
				}
				approvedPreviewTerms(body, policy, until.Add(-time.Hour), map[string]int{"MANPOWER": 500})
				body["effective_until"] = until
				body["release_conditions"] = []string{"ATTENDANCE", "ACCEPTANCE"}
				body["evidence_services"] = []string{"artisan-service"}
			case "wallets/ensure":
				if body["role"] != "ARTISAN" || body["account_id"] != worker.String() || body["party_kind"] != "PERSON" {
					t.Error("wrong worker wallet", body)
				}
				body["state"] = "ACTIVE"
				body["wallet_id"] = wallet
				body["identity_id"] = identity
			case "provider-withdrawals/" + invoice.String():
				if body["wallet_id"] != wallet.String() || body["line_id"] != line.String() || body["amount_minor"] != 2270.0 {
					t.Error("wrong worker payout", body)
				}
				payouts.Add(1)
				body["payout_id"] = payout
				body["currency"] = "NGN"
				body["state"] = "SUBMITTED"
			case "beneficiary-authorities":
				if body["role"] != "ARTISAN" || body["max_minor"] != 2270.0 || body["wallet_id"] != wallet.String() {
					t.Error("wrong worker authority", body)
				}
			default:
				t.Errorf("unexpected finance call %s", path)
			}
			send(body)
		}
	}))
	defer payment.Close()
	t.Setenv("PAYMENT_SERVICE_URL", payment.URL)
	k.RT.Cfg.Loader = config.New()
	app := usecases.New(k.RT)
	prior := k.Server
	k.Server = httptest.NewServer(k.RT.Handler(app))
	defer func() { k.Server.Close(); k.Server = prior }()
	expect(k.Actor(worker, "GET", path, "", nil), 403)
	expect(k.Actor(other, "GET", path, "", nil), 404)
	view := expect(k.ActorSession(worker, workerSession, "GET", path, "", nil), 200)
	digest := view["terms"].(map[string]any)["terms_digest"]
	action := func(actor, step ids.ID, op string, amount int) domaintest.Response {
		return k.ActorSession(actor, step, "POST", path, ids.New().String(), map[string]any{"action": op, "terms_digest": digest, "amount_minor": amount})
	}
	expect(action(owner, ownerSession, "PREPARE", 2400), 409)
	lost.Store(true)
	expect(action(worker, workerSession, "PREPARE", 2400), 409)
	lost.Store(false)
	expect(action(worker, workerSession, "PREPARE", 2400), 200)
	expect(action(worker, workerSession, "AUTHORIZE", 2400), 404)
	expect(action(owner, ownerSession, "AUTHORIZE", 2401), 409)
	expect(action(owner, ownerSession, "COLLECT", 2400), 409)
	expect(action(owner, ownerSession, "AUTHORIZE", 2400), 200)
	expect(action(owner, ownerSession, "COLLECT", 2400), 200)
	expect(action(owner, ownerSession, "COLLECT", 2400), 409)
	forged.Store(true)
	expect(action(owner, ownerSession, "CHECK", 2400), 409)
	forged.Store(false)
	expect(action(owner, ownerSession, "CHECK", 2400), 200)
	expect(action(worker, workerSession, "RELEASE", 2400), 404)
	r := expect(action(owner, ownerSession, "RELEASE", 2400), 200)
	if r["released_minor"] != 2270.0 {
		t.Fatal(r)
	}
	read := "/finance/wallet-readback?workspace_id=" + company.String() + "&authority_id=" + invoice.String()
	expect(k.ActorSession(owner, ownerSession, "GET", read, "", nil), 404)
	if got := expect(k.ActorSession(worker, workerSession, "GET", read, "", nil), 200); got["wallet_id"] != wallet.String() {
		t.Fatal(got)
	}
	forged.Store(true)
	expect(k.ActorSession(worker, workerSession, "GET", read, "", nil), 409)
	forged.Store(false)
	withdrawal := map[string]any{"workspace_id": company, "authority_id": invoice, "line_id": line, "payout_account_id": ids.New(), "approval_id": ids.New(), "amount_minor": 2270}
	payoutPath := "/finance/payout-requests"
	expect(k.ActorSession(owner, ownerSession, "POST", payoutPath, ids.New().String(), withdrawal), 404)
	key := ids.New().String()
	for range 2 {
		if v := expect(k.ActorSession(worker, workerSession, "POST", payoutPath, key, withdrawal), 200); v["payout_id"] != payout.String() {
			t.Fatal(v)
		}
	}
	if payouts.Load() != 1 {
		t.Fatal("worker replay")
	}
	expect(k.Actor(worker, "POST", payoutPath, key, withdrawal), 403)
	check := func(amount float64) {
		t.Helper()
		v := expect(k.Actor(owner, "GET", bill, "", nil), 200)
		if v["outstanding_minor"] != amount {
			t.Fatal(v)
		}
	}
	check(0)
	b := latest.Load().(domainkit.CrewBacking)
	b.State = "REVIEW"
	b.Reversed = true
	latest.Store(b)
	exec("UPDATE artisan_crew_payments SET next_check=now() WHERE id=$1", invoice)
	if e := app.Sweep(ctx); e != nil {
		t.Fatal(e)
	}
	check(2400)
	expect(k.ActorSession(worker, workerSession, "GET", read, "", nil), 404)
}
