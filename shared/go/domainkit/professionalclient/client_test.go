package professionalclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

type actorTokens struct{}

// Token names the actor, so the double sees for whom a call was made.
func (actorTokens) Token(ctx context.Context, _ string) (string, error) {
	v := requestcontext.From(ctx)
	return v.Actor.Domain + "/" + v.Actor.ID.String() + "/" + v.OrganizationID.String(), nil
}

type call struct {
	Method, Path, Query, Key, Actor string
	Body                            map[string]any
}

type remote struct {
	mu     sync.Mutex
	calls  []call
	answer func(c call) (int, any)
}

func (f *remote) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c := call{Method: r.Method, Path: strings.TrimPrefix(r.URL.Path, "/internal/v1"), Query: r.URL.RawQuery, Key: r.Header.Get("Idempotency-Key"), Actor: strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")}
	_ = json.NewDecoder(r.Body).Decode(&c.Body)
	f.mu.Lock()
	f.calls = append(f.calls, c)
	status, data := 200, any(map[string]any{"ok": true})
	if f.answer != nil {
		status, data = f.answer(c)
	}
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if status >= 400 {
		_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": data, "message": "refused"}})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func (f *remote) last() call { f.mu.Lock(); defer f.mu.Unlock(); return f.calls[len(f.calls)-1] }

func (f *remote) count(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c.Path == path {
			n++
		}
	}
	return n
}

func client(t *testing.T, h http.Handler) *httpx.Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: srv.URL, Audience: "a", Tokens: actorTokens{}, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func serve(g Gateway) http.Handler {
	r := chi.NewRouter()
	r.Route("/find", func(r chi.Router) { g.Mount(r, true) })
	r.Route("/mine", func(r chi.Router) { g.Mount(r, false) })
	return r
}

func do(h http.Handler, method, target, key, body string) (int, map[string]any) {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestForwardKeepsUsersApart(t *testing.T) {
	ps := &remote{}
	who := Party{Domain: platform.DomainMarketplace, Account: ids.New()}
	var asked []Kind
	g := Gateway{Professionals: client(t, ps), Now: time.Now, Authorize: func(_ *http.Request, k Kind) (Party, error) {
		asked = append(asked, k)
		if k == Commit {
			return who, apperrors.PermissionDenied("No authority.")
		}
		return who, nil
	}}
	h, id := serve(g), ids.New().String()
	check := func(what string, got, want int) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %d, want %d", what, got, want)
		}
	}
	code, _ := do(h, "GET", "/find/offerings?service=TITLE_SEARCH", "", "")
	check("discover", code, 200)
	if c := ps.last(); c.Path != "/professionals/offerings" || c.Query != "service=TITLE_SEARCH" || strings.Contains(c.Actor, who.Account.String()) || len(asked) != 0 {
		t.Fatalf("discovery carried a person: %+v", c)
	}
	code, _ = do(h, "GET", "/mine/requests/"+id, "", "")
	check("read", code, 200)
	if c := ps.last(); c.Actor != "marketplace/"+who.Account.String()+"/"+ids.Nil.String() || !slices.Equal(asked, []Kind{Read}) {
		t.Fatalf("read %+v %v", c, asked)
	}
	code, _ = do(h, "POST", "/mine/requests", "", `{}`)
	check("no key", code, 400)
	code, _ = do(h, "POST", "/mine/requests", "k", `{`)
	check("bad JSON", code, 400)
	code, _ = do(h, "GET", "/mine/requests/..%2Fcollections", "", "")
	check("path trick", code, 400)
	code, _ = do(h, "GET", "/mine/my-data/..%2F..%2Fx", "", "")
	check("section trick", code, 400)
	code, _ = do(h, "GET", "/mine/my-data/WORK_ENTRIES?cursor=x", "", "")
	check("section", code, 200)
	if c := ps.last(); c.Path != "/professionals/my-data/WORK_ENTRIES" || c.Query != "cursor=x" {
		t.Fatalf("section %+v", c)
	}
	code, _ = do(h, "POST", "/mine/requests", "k", `{"a":1}`)
	check("write", code, 200)
	first := ps.last()
	who.Account = ids.New()
	_, _ = do(h, "POST", "/mine/requests", "k", `{"a":1}`)
	if second := ps.last(); first.Key == second.Key || first.Body["a"] != 1.0 {
		t.Fatalf("one key for two users: %+v %+v", first, second)
	}
	n := len(ps.calls)
	code, _ = do(h, "POST", "/mine/quotes/"+id+"/accept", "k", `{}`)
	check("commit without authority", code, 403)
	if len(ps.calls) != n {
		t.Fatal("an unauthorised step was sent")
	}
	code, _ = do(h, "POST", "/mine/charges/"+id+"/pay", "k", "")
	check("a service that does not pay", code, 404)
	ps.answer = func(call) (int, any) { return 409, "STALE_VERSION" }
	code, out := do(h, "GET", "/mine/requests/"+id, "", "")
	if code != 409 || out["error"].(map[string]any)["code"] != "STALE_VERSION" {
		t.Fatalf("refusal %d %v", code, out)
	}
	code, _ = do(serve(Gateway{Authorize: g.Authorize}), "GET", "/mine/requests", "", "")
	check("not configured", code, 503)
}

func TestPayAndFinishOnce(t *testing.T) {
	charge, wallet, intent, allocation, org := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	who := Party{Domain: platform.DomainBusinessOperations, Account: ids.New(), Organization: org, Email: "pay@example.test"}
	state, collected, allocated := "COLLECTING", false, false
	terms := map[string]any{"charge_id": charge, "mandate_id": ids.New(), "agreement_digest": strings.Repeat("a", 64), "component": "REPORT", "amount_minor": 1000, "currency": "NGN", "country": "NG", "digest": strings.Repeat("b", 64), "authority_id": charge, "expires_at": time.Now().Add(time.Hour).UTC(),
		"state": state, "party_id": who.Account, "party_org": org, "party_domain": who.Domain, "intent_id": intent}
	ps, pay := &remote{}, &remote{}
	ps.answer = func(c call) (int, any) {
		switch {
		case strings.HasSuffix(c.Path, "/payment-terms"), strings.HasSuffix(c.Path, "/collection"):
			return 200, terms
		case c.Path == "/professionals/collections":
			return 200, map[string]any{"items": []any{terms}}
		case strings.HasSuffix(c.Path, "/payment"):
			if c.Body["outcome"] == "ALLOCATED" {
				state = "PAID"
				terms["state"] = state
			}
			return 200, map[string]any{"state": state}
		}
		return 404, "NOT_FOUND"
	}
	pay.answer = func(c call) (int, any) {
		switch c.Path {
		case "/wallets/ensure":
			return 200, map[string]any{"wallet_id": wallet, "currency": "NGN", "state": "ACTIVE"}
		case "/financial-policies/resolve":
			return 200, map[string]any{"policy_id": ids.New(), "version": "1", "schedules": []string{"ONE_TIME"}, "owner_commission_bps": 1000}
		case "/locked-quotes":
			return 200, map[string]any{"quote_id": charge, "amount_minor": 1000}
		case "/payment-intents":
			return 200, map[string]any{"intent_id": intent, "wallet_id": wallet, "state": "PENDING", "amount_minor": 1000, "currency": "NGN", "checkout_url": "https://pay.test/x"}
		case "/allocations":
			allocated = true
			return 200, map[string]any{}
		case "/locked-quotes/" + charge.String() + "/receipt":
			r := map[string]any{"intent_id": intent, "collection_state": "PENDING", "funding_confirmed": false, "quote": map[string]any{"quote_id": charge, "business_ref": "professional-charge:" + charge.String(), "amount_minor": 1000, "currency": "NGN", "quote_version": strings.Repeat("b", 64)}}
			if collected {
				r["collection_state"], r["funding_confirmed"] = "VERIFIED_SUCCESS", true
			}
			if allocated {
				r["allocations"] = []any{map[string]any{"allocation_id": allocation, "quote_id": charge, "version": 1}}
			}
			return 200, r
		}
		return 404, "NOT_FOUND"
	}
	g := Gateway{Professionals: client(t, ps), Payment: client(t, pay), Now: time.Now, Authorize: func(*http.Request, Kind) (Party, error) { return who, nil },
		Wallet: func(p Party) (Wallet, error) {
			return Wallet{Role: "CORPORATE_OWNER", PayerType: "BUSINESS", Kind: "ORGANIZATION", LegalEntity: "NG", Reference: "business-organisation:" + p.Organization.String(), Holder: p.Organization, Bare: true}, nil
		}}
	h, at := serve(g), "/mine/charges/"+charge.String()
	code, out := do(h, "POST", at+"/pay", "k", "")
	if code != 200 || out["data"].(map[string]any)["checkout_url"] != "https://pay.test/x" {
		t.Fatalf("pay %d %v", code, out)
	}
	for _, c := range pay.calls {
		if c.Path == "/wallets/ensure" && (c.Body["account_id"] != org.String() || strings.Contains(c.Actor, who.Account.String())) {
			t.Fatalf("company wallet %+v", c)
		}
		if c.Path == "/payment-intents" && c.Actor != "business-operations/"+who.Account.String()+"/"+org.String() {
			t.Fatalf("collection %+v", c)
		}
	}
	// Nothing was paid yet: the state stays, and no allocation is asked for.
	if _, out = do(h, "POST", at+"/sync-payment", "", ""); out["data"].(map[string]any)["state"] != "COLLECTING" || pay.count("/allocations") != 0 {
		t.Fatalf("unpaid sync %v", out)
	}
	if err := g.Finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The payer closed the app. The next run finishes the payment, once.
	collected = true
	if err := g.Finish(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state != "PAID" || ps.last().Body["allocation_id"] != allocation.String() {
		t.Fatalf("finish %s %+v", state, ps.last())
	}
	if _, out = do(h, "POST", at+"/sync-payment", "", ""); out["data"].(map[string]any)["state"] != "PAID" || pay.count("/allocations") != 1 {
		t.Fatalf("paid sync %v", out)
	}
}

// An optional selector narrows a principal read to one source-confirmed
// assignment. It cannot confer a commit permission or alter payment routes.
func TestPrincipalReviewsManagedQuote(t *testing.T) {
	for _, domain := range []platform.Domain{platform.DomainIndividualOwner, platform.DomainBusinessOperations} {
		t.Run(string(domain), func(t *testing.T) {
			ps := &remote{}
			principal := Party{Domain: domain, Account: ids.New()}
			if domain == platform.DomainBusinessOperations {
				principal.Organization = ids.New()
			}
			allow := false
			property, assignment, id := ids.New(), ids.New(), ids.New().String()
			g := Gateway{Professionals: client(t, ps), Authorize: func(_ *http.Request, k Kind) (Party, error) {
				if k == Commit && !allow {
					return Party{}, apperrors.PermissionDenied("Confirm the session.")
				}
				return principal, nil
			}, ManagedProperty: func(_ *http.Request, p Party, a ids.ID, k Kind) (ids.ID, error) {
				if p != principal || a != assignment || k != Read && k != Commit {
					return ids.Nil, apperrors.NotFound("NOT_FOUND", "Select an assignment.")
				}
				return property, nil
			}}
			h := serve(g)
			selector := "?manager_assignment_id=" + assignment.String()
			accept := "/quotes/" + id + "/accept"
			check := func(method, path string, want int) {
				t.Helper()
				before := len(ps.calls)
				code, _ := do(h, method, "/mine"+path, "request-1", "{}")
				if code != want || want != 200 && len(ps.calls) != before {
					t.Fatalf("%s %s: %d (%d forwarded)", method, path, code, len(ps.calls)-before)
				}
			}
			check("GET", "/requests?manager_assignment_id=bad", 400)
			check("GET", "/requests"+selector+"&manager_assignment_id="+assignment.String(), 400)
			check("GET", "/requests?manager_assignment_id="+ids.New().String(), 404)
			check("GET", "/requests"+selector+"&limit=7", 200)
			prefix := "/managed-professional-requests/" + assignment.String() + "/" + property.String()
			if c := ps.last(); c.Query != "limit=7" || c.Path != prefix+"/requests" {
				t.Fatal(c.Path, c.Query)
			}
			check("GET", "/requests/"+id+selector, 200)
			if ps.last().Path != prefix+"/requests/"+id {
				t.Fatal("request was not scoped")
			}
			check("POST", accept+selector, 403)
			allow = true
			check("POST", "/charges/"+id+"/answer"+selector, 400)
			check("POST", accept+selector, 200)
			if c := ps.last(); c.Path != prefix+accept || c.Key == "" || c.Actor != string(domain)+"/"+principal.Account.String()+"/"+principal.Organization.String() {
				t.Fatal("wrong principal")
			}
			check("GET", "/requests", 200)
			if ps.last().Path != "/professionals/requests" {
				t.Fatal("ordinary scope changed")
			}
			g.ManagedProperty = nil
			h = serve(g)
			check("POST", accept+selector, 400)
		})
	}
}
