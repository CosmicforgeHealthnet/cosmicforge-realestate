package integration

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/verification-service/internal/ownesto"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// member is one account of one application.
type member struct {
	h         *harness
	service   platform.Service
	domain    platform.Domain
	id        ids.ID
	revision  int
	name      string
	email     string
	phone     string
	state     string
	ownestoID string
}

type linkRequest struct {
	ID          ids.ID    `json:"id"`
	Direction   string    `json:"direction"`
	State       string    `json:"state"`
	Product     string    `json:"product"`
	OwnestoID   string    `json:"ownesto_id"`
	Name        string    `json:"masked_name"`
	Version     int       `json:"version"`
	ConsentHash string    `json:"consent_hash"`
	Scopes      []string  `json:"scopes"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type accountLink struct {
	ID         ids.ID `json:"id"`
	Product    string `json:"product"`
	OwnestoID  string `json:"ownesto_id"`
	State      string `json:"state"`
	Sharing    string `json:"sharing"`
	Reason     string `json:"reason"`
	CanRestore bool   `json:"can_restore"`
	Version    int    `json:"version"`
}

func (m *member) sync() result {
	m.revision++
	body := map[string]any{"revision": m.revision, "state": m.state, "display_name": m.name, "email": m.email, "phone": m.phone}
	if m.state == "RETIRED" {
		delete(body, "email")
		delete(body, "phone")
	}
	return m.h.do(call{method: "PUT", path: "/internal/v1/ownesto/accounts/" + m.id.String(), as: m.service, body: body})
}

func (m *member) set(state string) {
	m.h.t.Helper()
	m.state = state
	if res := m.sync(); res.status != 200 {
		m.h.t.Fatalf("sync %s: %d %s", state, res.status, res.body)
	}
}

func (h *harness) member(service platform.Service, name, email, phone string) *member {
	h.t.Helper()
	domain, _ := platform.DomainForService(service)
	m := &member{h: h, service: service, domain: domain, id: ids.New(), name: name, email: email, phone: phone, state: "ACTIVE"}
	res := m.sync()
	if res.status != 200 {
		h.t.Fatalf("sync: %d %s", res.status, res.body)
	}
	var v struct {
		OwnestoID string `json:"ownesto_id"`
	}
	res.data(h.t, &v)
	m.ownestoID = v.OwnestoID
	return m
}

func (m *member) acting() *serviceauth.Delegation {
	return &serviceauth.Delegation{OriginalRequestID: "r", ActorDomain: m.domain, ActorID: m.id}
}

func (m *member) proof() map[string]any {
	return map[string]any{"reference": "session:" + ids.New().String(), "method": "EMAIL_CODE", "at": m.h.clock.now()}
}

func (m *member) ask(product platform.Domain, kind, value string, scopes ...string) result {
	if len(scopes) == 0 {
		scopes = []string{"profile.basic"}
	}
	return m.h.do(call{method: "POST", path: "/internal/v1/ownesto/link-requests", as: m.service, actor: m.acting(), key: ids.New().String(),
		body: map[string]any{"subject_id": m.id, "target_product": product, "lookup_kind": kind, "lookup_value": value, "purpose": "See my purchases in one place", "scopes": scopes, "proof": m.proof()}})
}

func (m *member) mustAsk(to *member, scopes ...string) linkRequest {
	m.h.t.Helper()
	res := m.ask(to.domain, "OWNESTO_ID", to.ownestoID, scopes...)
	if res.status != 202 {
		m.h.t.Fatalf("ask: %d %s", res.status, res.body)
	}
	var v linkRequest
	res.data(m.h.t, &v)
	return v
}

func (m *member) get(path string, out any) result {
	m.h.t.Helper()
	res := m.h.do(call{method: "GET", path: "/internal/v1/ownesto/accounts/" + m.id.String() + path, as: m.service, actor: m.acting()})
	if out != nil {
		if res.status != 200 {
			m.h.t.Fatalf("GET %s: %d %s", path, res.status, res.body)
		}
		res.data(m.h.t, out)
	}
	return res
}

func (m *member) incoming() []linkRequest {
	var v []linkRequest
	m.get("/link-requests?direction=incoming", &v)
	return v
}

func (m *member) links() []accountLink {
	var v []accountLink
	m.get("/links?ended=true", &v)
	return v
}

func (m *member) act(what string, id ids.ID, action string, more map[string]any) result {
	body := map[string]any{"subject_id": m.id}
	for k, v := range more {
		body[k] = v
	}
	return m.h.do(call{method: "POST", path: fmt.Sprintf("/internal/v1/ownesto/%s/%s/%s", what, id, action), as: m.service, actor: m.acting(), key: ids.New().String(), body: body})
}

func (m *member) approve(r linkRequest) result {
	return m.act("link-requests", r.ID, "approve", map[string]any{"version": r.Version, "consent_hash": r.ConsentHash, "proof": m.proof()})
}

func (m *member) counterparts(product platform.Domain, scope string) int {
	m.h.t.Helper()
	var v []struct{}
	m.get("/counterparts?product="+string(product)+"&scope="+url.QueryEscape(scope), &v)
	return len(v)
}

func connect(t *testing.T, a, b *member, scopes ...string) accountLink {
	t.Helper()
	res := b.approve(a.mustAsk(b, scopes...))
	if res.status != 200 {
		t.Fatalf("approve: %d %s", res.status, res.body)
	}
	var l accountLink
	res.data(t, &l)
	return l
}

func want(t *testing.T, res result, status int, code string) {
	t.Helper()
	if res.status != status || res.code() != code {
		t.Fatalf("got %d %s, want %d %s: %s", res.status, res.code(), status, code, res.body)
	}
}

// AT01: one person with the same contact in five applications.
func TestFiveApplicationsGiveFiveIdentifiersAndNoLink(t *testing.T) {
	h := newHarness(t)
	form := regexp.MustCompile(`^[A-HJ-NP-Z2-9]{10}$`)
	seen := map[string]bool{}
	for _, s := range ownesto.Callers() {
		m := h.member(s, "Ada Obi", "ada@example.test", "+2348030000001")
		if !form.MatchString(m.ownestoID) || !strings.ContainsAny(m.ownestoID, "23456789") || seen[m.ownestoID] {
			t.Fatalf("%s got %q", s, m.ownestoID)
		}
		seen[m.ownestoID] = true
		if n := len(m.links()); n != 0 {
			t.Fatalf("%s has %d links without asking", s, n)
		}
		// Repeating, and arriving late with an older revision, changes nothing.
		m.revision = 0
		m.name = "Somebody Else"
		var v struct{ OwnestoID string }
		if res := m.sync(); res.status != 200 || !strings.Contains(string(res.body), m.ownestoID) {
			t.Fatalf("replay: %d %s %v", res.status, res.body, v)
		}
	}
	if len(seen) != 5 || h.count(`SELECT count(*) FROM ownesto_links`) != 0 || h.count(`SELECT count(*) FROM outbox_events WHERE event_type=$1`, ownesto.EventAssigned) != 5 {
		t.Fatal("five accounts must have five identifiers, one event each and no link")
	}
	// A contact point is never stored as written.
	if h.count(`SELECT count(*) FROM ownesto_accounts a WHERE a::text ILIKE '%example.test%' OR a::text LIKE '%8030000001%' OR a::text ILIKE '%obi%'`) != 0 {
		t.Fatal("the registry stored personal data in the clear")
	}
	res := h.do(call{method: "PUT", path: "/internal/v1/ownesto/accounts/" + ids.New().String(), as: platform.AdminService, body: map[string]any{"revision": 1, "state": "ACTIVE", "display_name": "Staff"}})
	if res.status != 403 {
		t.Fatalf("an administrator was numbered: %d", res.status)
	}
}

func TestCollidingIdentifiersAreDrawnAgainAndNeverReused(t *testing.T) {
	h := newHarness(t)
	first := h.member(platform.MarketplaceService, "Ada Obi", "", "")
	draws := []string{first.ownestoID, first.ownestoID, "ABCDEFGH23"}
	h.app.Registry.SetGenerator(func() (string, error) {
		id := draws[0]
		if len(draws) > 1 {
			draws = draws[1:]
		}
		return id, nil
	})
	if second := h.member(platform.ArtisanService, "Bola Ade", "", ""); second.ownestoID != "ABCDEFGH23" {
		t.Fatalf("got %s", second.ownestoID)
	}
	// Every further draw is taken: the account waits, nothing wrong is stored.
	m := &member{h: h, service: platform.ArtisanService, domain: platform.DomainArtisan, id: ids.New(), name: "C", state: "ACTIVE"}
	want(t, m.sync(), 503, "OWNESTO_ID_EXHAUSTED")
	h.app.Registry.SetGenerator(ownesto.Generate)
	m.revision = 0
	if res := m.sync(); res.status != 200 {
		t.Fatalf("after recovery: %d %s", res.status, res.body)
	}
	// Closing keeps the identifier and forgets the person.
	first.set("RETIRED")
	if h.count(`SELECT count(*) FROM ownesto_accounts WHERE ownesto_id=$1 AND state='RETIRED' AND masked_name='' AND email_digest IS NULL`, first.ownestoID) != 1 {
		t.Fatal("no tombstone")
	}
	for _, q := range []string{`DELETE FROM ownesto_accounts`, `UPDATE ownesto_accounts SET ownesto_id='ZZZZZZZZ22'`, `UPDATE ownesto_accounts SET subject_id=gen_random_uuid()`, `UPDATE ownesto_accounts SET state='ACTIVE',retired_at=NULL WHERE state='RETIRED'`} {
		if _, err := h.db.Pool.Exec(context.Background(), q); err == nil {
			t.Fatalf("the database allowed %s", q)
		}
	}
}

func TestParallelRegistrationGivesOneIdentifier(t *testing.T) {
	h := newHarness(t)
	id := ids.New()
	var wg sync.WaitGroup
	got := make([]string, 12)
	for i := range got {
		wg.Go(func() {
			a, err := h.app.Registry.Sync(context.Background(), platform.MarketplaceService, id, ownesto.Subject{Revision: int64(i + 1), State: "ACTIVE", Name: "Ada Obi"})
			if err != nil {
				t.Error(err)
			}
			got[i] = a.OwnestoID
		})
	}
	wg.Wait()
	for _, g := range got {
		if g != got[0] || g == "" {
			t.Fatalf("identifiers differ: %v", got)
		}
	}
	if h.count(`SELECT count(*) FROM ownesto_accounts`) != 1 || h.count(`SELECT revision FROM ownesto_accounts`) != 12 {
		t.Fatal("one account must keep one entry with the newest revision")
	}
}

// AT02: rejected, expired, then approved; replayed and raced.
func TestLinkingNeedsBothSidesAndTellsBoth(t *testing.T) {
	h := newHarness(t)
	buyer := h.member(platform.MarketplaceService, "Ada Obi", "ada@example.test", "+2348030000001")
	owner := h.member(platform.PropertyOperationsService, "Ada N Obi", "work@example.test", "+2348030000002")
	third := h.member(platform.ArtisanService, "Ada Obi", "third@example.test", "")

	r := buyer.mustAsk(owner, "acquisitions.read", "profile.basic")
	if r.Direction != "OUTGOING" || r.OwnestoID != "" || r.Name != "" {
		t.Fatalf("the requester learned about the other account: %+v", r)
	}
	in := owner.incoming()
	if len(in) != 1 || in[0].OwnestoID != buyer.ownestoID || in[0].Name != "A*** O***" || in[0].Product != "marketplace" {
		t.Fatalf("incoming: %+v", in)
	}
	want(t, buyer.approve(in[0]), 403, "PERMISSION_DENIED")
	if res := third.approve(in[0]); res.status != 404 {
		t.Fatalf("a stranger reached the request: %d", res.status)
	}
	if res := owner.act("link-requests", r.ID, "reject", map[string]any{"version": 1}); res.status != 200 {
		t.Fatalf("reject: %s", res.body)
	}
	want(t, owner.approve(in[0]), 409, "INVALID_STATE_TRANSITION")

	r = buyer.mustAsk(owner, "acquisitions.read", "profile.basic")
	h.clock.advance(ownesto.RequestTTL)
	want(t, owner.approve(r), 409, "LINK_REQUEST_EXPIRED")
	if n, err := h.app.Registry.ExpireDue(context.Background(), 10); err != nil || n != 1 {
		t.Fatalf("expired %d %v", n, err)
	}

	r = buyer.mustAsk(owner, "acquisitions.read", "profile.basic")
	changed := r
	changed.ConsentHash = strings.Repeat("0", 64)
	want(t, owner.approve(changed), 409, "STALE_VERSION")
	old := h.do(call{method: "POST", path: "/internal/v1/ownesto/link-requests/" + r.ID.String() + "/approve", as: owner.service, actor: owner.acting(), key: ids.New().String(),
		body: map[string]any{"subject_id": owner.id, "version": r.Version, "consent_hash": r.ConsentHash, "proof": map[string]any{"reference": "session:0123456789", "method": "EMAIL_CODE", "at": h.clock.now().Add(-time.Hour)}}})
	want(t, old, 403, "STEP_UP_REQUIRED")

	var wg sync.WaitGroup
	won := make([]accountLink, 8)
	for i := range won {
		wg.Go(func() {
			if res := owner.approve(r); res.status == 200 {
				res.data(t, &won[i])
			}
		})
	}
	wg.Wait()
	for _, l := range won {
		if l.ID != won[0].ID || l.ID.IsZero() || l.State != "ACTIVE" {
			t.Fatalf("racing approvals: %+v", won)
		}
	}
	if h.count(`SELECT count(*) FROM ownesto_links`) != 1 || h.count(`SELECT count(*) FROM outbox_events WHERE event_type=$1`, ownesto.EventApproved) != 1 ||
		h.count(`SELECT count(*) FROM ownesto_link_alerts x JOIN ownesto_link_events e ON e.id=x.event_id WHERE e.action='APPROVED'`) != 6 {
		t.Fatal("one link, one event and six messages were expected")
	}
	if buyer.counterparts("property-operations", "acquisitions.read") != 1 || owner.counterparts("marketplace", "acquisitions.read") != 1 {
		t.Fatal("the link does not resolve from both sides")
	}
	if owner.counterparts("marketplace", "projects.read") != 0 || len(third.links()) != 0 {
		t.Fatal("something that was not agreed is shared")
	}
	want(t, buyer.ask("property-operations", "OWNESTO_ID", owner.ownestoID, "acquisitions.read", "profile.basic"), 409, "ALREADY_LINKED")

	// The third application is linked to one of them and inherits nothing.
	connect(t, owner, third, "profile.basic")
	if third.counterparts("marketplace", "profile.basic") != 0 || third.counterparts("property-operations", "profile.basic") != 1 {
		t.Fatal("a link was followed through another account")
	}
	// Either side ends it, once.
	l := buyer.links()[0]
	if res := buyer.act("links", l.ID, "revoke", map[string]any{"version": l.Version}); res.status != 200 {
		t.Fatalf("revoke: %s", res.body)
	}
	if owner.counterparts("marketplace", "acquisitions.read") != 0 || h.count(`SELECT count(*) FROM ownesto_link_alerts x JOIN ownesto_link_events e ON e.id=x.event_id WHERE e.action='REVOKED'`) != 6 {
		t.Fatal("ending the link must stop sharing at once and tell both")
	}
	for _, q := range []string{`UPDATE ownesto_link_events SET reason='X'`, `DELETE FROM ownesto_link_events`} {
		if _, err := h.db.Pool.Exec(context.Background(), q); err == nil {
			t.Fatal("consent history can be changed")
		}
	}
}

func TestOppositeRequestsBecomeOne(t *testing.T) {
	h := newHarness(t)
	a := h.member(platform.MarketplaceService, "Ada Obi", "", "")
	b := h.member(platform.PropertyManagerService, "Ada Obi", "", "")
	var wg sync.WaitGroup
	wg.Go(func() { a.ask(b.domain, "OWNESTO_ID", b.ownestoID) })
	wg.Go(func() { b.ask(a.domain, "OWNESTO_ID", a.ownestoID) })
	wg.Wait()
	if h.count(`SELECT count(*) FROM ownesto_link_requests WHERE state='PENDING'`) != 1 || h.count(`SELECT count(*) FROM ownesto_links`) != 0 {
		t.Fatal("two opposite requests must leave one request and no link")
	}
	asked, asker := a, b
	if len(a.incoming()) == 0 {
		asked, asker = b, a
	}
	want(t, asker.approve(asked.incoming()[0]), 403, "PERMISSION_DENIED")
	if res := asked.approve(asked.incoming()[0]); res.status != 200 {
		t.Fatalf("approve: %s", res.body)
	}
}

// AT03: nothing about a missing, recycled or shared contact is revealed.
func TestLookupsRevealNothing(t *testing.T) {
	h := newHarness(t)
	me := h.member(platform.MarketplaceService, "Ada Obi", "ada@example.test", "")
	there := h.member(platform.PropertyOperationsService, "Bola Ade", "bola@example.test", "+2348030000009")
	h.member(platform.PropertyOperationsService, "First", "shared@example.test", "")
	h.member(platform.PropertyOperationsService, "Second", "shared@example.test", "")
	away := h.member(platform.PropertyOperationsService, "Away", "away@example.test", "")
	away.set("SUSPENDED")

	shape := regexp.MustCompile(`"(id|consent_hash|created_at|expires_at|lookup_kind)":"[^"]*"`)
	var first string
	for i, try := range [][2]string{{"EMAIL", "bola@example.test"}, {"PHONE", "+2348030000009"}, {"EMAIL", "nobody@example.test"}, {"EMAIL", "shared@example.test"}, {"EMAIL", "away@example.test"}, {"OWNESTO_ID", away.ownestoID}, {"OWNESTO_ID", "QQQQQQQQ22"}} {
		res := me.ask("property-operations", try[0], try[1])
		if res.status != 202 {
			t.Fatalf("%v: %d %s", try, res.status, res.body)
		}
		got := shape.ReplaceAllString(string(res.body), "")
		if i == 0 {
			first = got
		} else if got != first {
			t.Fatalf("%v differs:\n%s\n%s", try, got, first)
		}
	}
	if n := len(there.incoming()); n != 1 {
		t.Fatalf("the one real account sees %d requests", n)
	}
	if len(away.incoming()) != 0 {
		t.Fatal("a suspended account was asked")
	}
	// A contact point that moved on no longer finds the earlier account.
	there.email = "new@example.test"
	there.set("ACTIVE")
	other := h.member(platform.ArtisanService, "Chi Eze", "", "")
	if res := other.ask("property-operations", "EMAIL", "bola@example.test"); res.status != 202 || len(there.incoming()) != 1 {
		t.Fatal("a recycled contact point found an account")
	}
	want(t, me.ask("marketplace", "OWNESTO_ID", me.ownestoID), 422, "SAME_PRODUCT")
	want(t, me.ask("property-operations", "OWNESTO_ID", "OW-3M8P6Q2"), 400, "INVALID_REQUEST")
	want(t, me.ask("admin", "OWNESTO_ID", there.ownestoID), 400, "INVALID_REQUEST")
	want(t, me.ask("artisan", "OWNESTO_ID", other.ownestoID, "acquisitions.write"), 400, "INVALID_REQUEST")
	// An application cannot speak for somebody else.
	res := h.do(call{method: "POST", path: "/internal/v1/ownesto/link-requests", as: me.service, actor: other.acting(), key: "k", body: map[string]any{"subject_id": me.id}})
	want(t, res, 403, "PERMISSION_DENIED")
	res = h.do(call{method: "GET", path: "/internal/v1/ownesto/accounts/" + there.id.String() + "/links", as: me.service, actor: me.acting()})
	want(t, res, 403, "PERMISSION_DENIED")
	if h.count(`SELECT count(*) FROM idempotency_records r WHERE r::text ILIKE '%example.test%'`)+h.count(`SELECT count(*) FROM ownesto_link_requests r WHERE r::text ILIKE '%example.test%'`)+h.count(`SELECT count(*) FROM audit_events r WHERE r::text ILIKE '%example.test%'`) != 0 {
		t.Fatal("a looked-up contact point was stored")
	}
}

func TestLinkRequestLimitsAndBlocks(t *testing.T) {
	h := newHarness(t)
	me := h.member(platform.MarketplaceService, "Ada Obi", "", "")
	target := h.member(platform.ArtisanService, "Bola Ade", "", "")
	r := me.mustAsk(target)
	if res := target.act("link-requests", r.ID, "report", map[string]any{"version": r.Version}); res.status != 200 {
		t.Fatalf("report: %s", res.body)
	}
	var mine []linkRequest
	me.get("/link-requests", &mine)
	if mine[0].State != "REJECTED" {
		t.Fatalf("the requester sees %s", mine[0].State)
	}
	if r = me.mustAsk(target); r.State != "PENDING" || len(target.incoming()) != 1 {
		t.Fatal("a blocked account reached the other again, or could tell that it was blocked")
	}
	for i := 0; i < 8; i++ {
		if res := me.ask("artisan", "EMAIL", fmt.Sprintf("n%d@example.test", i)); res.status != 202 {
			t.Fatalf("%d: %d %s", i, res.status, res.body)
		}
	}
	want(t, me.ask("artisan", "EMAIL", "last@example.test"), 429, "TOO_MANY_LINK_REQUESTS")
	h.clock.advance(25 * time.Hour)
	if res := me.ask("artisan", "EMAIL", "last@example.test"); res.status != 202 {
		t.Fatalf("next day: %d", res.status)
	}
}

func TestSuspensionReportReviewAndClosure(t *testing.T) {
	h := newHarness(t)
	a := h.member(platform.MarketplaceService, "Ada Obi", "", "")
	b := h.member(platform.PropertyOperationsService, "Ada Obi", "", "")
	l := connect(t, a, b, "acquisitions.read")
	state := func(want string) accountLink {
		t.Helper()
		got := a.links()[0]
		if got.State != want || (a.counterparts("property-operations", "acquisitions.read") == 1) != (want == "ACTIVE") {
			t.Fatalf("link is %+v, want %s", got, want)
		}
		return got
	}
	a.set("SUSPENDED")
	if got := b.links()[0]; got.State != "SUSPENDED" || got.Reason != "ACCOUNT_SUSPENDED" || b.counterparts("marketplace", "acquisitions.read") != 0 {
		t.Fatalf("after suspension: %+v", got)
	}
	a.set("ACTIVE")
	got := state("ACTIVE")

	want(t, a.act("links", l.ID, "report", map[string]any{"version": 1}), 409, "STALE_VERSION")
	if res := a.act("links", l.ID, "report", map[string]any{"version": got.Version, "reason": "ACCOUNT_COMPROMISED"}); res.status != 200 {
		t.Fatalf("report: %s", res.body)
	}
	got = state("SUSPENDED")
	a.set("SUSPENDED")
	a.set("ACTIVE")
	state("SUSPENDED") // a report outlives the account's own suspension
	want(t, a.act("links", l.ID, "restore", map[string]any{"version": got.Version, "proof": a.proof()}), 409, "LINK_UNDER_REVIEW")

	staff := &serviceauth.Delegation{OriginalRequestID: "r", ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	review := func(as platform.Service, who *serviceauth.Delegation, decision string) result {
		return h.do(call{method: "POST", path: "/internal/v1/ownesto/reviews/" + l.ID.String() + "/decision", as: as, actor: who, key: ids.New().String(), body: map[string]any{"decision": decision, "reason": "OWNER_CONFIRMED"}})
	}
	if res := review(platform.MarketplaceService, a.acting(), "CLEAR"); res.status != 403 {
		t.Fatalf("a product reviewed its own link: %d", res.status)
	}
	if res := review(platform.AdminService, nil, "CLEAR"); res.status != 403 {
		t.Fatalf("nobody in particular reviewed it: %d", res.status)
	}
	if res := review(platform.AdminService, staff, "CLEAR"); res.status != 200 {
		t.Fatalf("review: %s", res.body)
	}
	got = state("SUSPENDED") // staff cannot open it for a person
	if !got.CanRestore || b.links()[0].CanRestore {
		t.Fatal("only the person who reported it may restore it")
	}
	want(t, a.act("links", l.ID, "restore", map[string]any{"version": got.Version}), 403, "STEP_UP_REQUIRED")
	if res := a.act("links", l.ID, "restore", map[string]any{"version": got.Version, "proof": a.proof()}); res.status != 200 {
		t.Fatalf("restore: %s", res.body)
	}
	state("ACTIVE")
	want(t, review(platform.AdminService, staff, "END"), 409, "NOTHING_TO_REVIEW")

	b.set("RETIRED")
	if got = a.links()[0]; got.State != "REVOKED" || got.Reason != "ACCOUNT_CLOSED" || a.counterparts("property-operations", "acquisitions.read") != 0 {
		t.Fatalf("after closure: %+v", got)
	}
	if res := a.ask("property-operations", "OWNESTO_ID", b.ownestoID); res.status != 202 {
		t.Fatalf("a closed account is told apart: %d", res.status)
	}
	var history []struct{ Action, By string }
	a.get("/history?limit=100", &history)
	if len(history) < 8 {
		t.Fatalf("history: %+v", history)
	}
}

func TestConflictingIdentitiesHoldSharing(t *testing.T) {
	h := newHarness(t)
	a := h.member(platform.MarketplaceService, "Ada Obi", "", "")
	b := h.member(platform.PropertyManagerService, "Chinedu Eze", "", "")
	for _, m := range []*member{a, b} {
		if _, err := h.db.Pool.Exec(context.Background(), `INSERT INTO verification_cases(verification_id,verification_type,subject_type,subject_domain,subject_id,status,provider,requested_by_service,expires_at,created_at,updated_at)
			VALUES($1,'IDENTITY','USER',$2,$3,'VERIFIED','person',$4,$5,$6,$6)`, ids.New(), m.domain, m.id, m.service, h.clock.now().Add(24*time.Hour), h.clock.now()); err != nil {
			t.Fatal(err)
		}
	}
	l := connect(t, a, b)
	if l.State != "ACTIVE" || l.Sharing != "HELD" || a.counterparts("property-manager", "profile.basic") != 0 {
		t.Fatalf("two different people share: %+v", l)
	}
	staff := &serviceauth.Delegation{OriginalRequestID: "r", ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	res := h.do(call{method: "POST", path: "/internal/v1/ownesto/reviews/" + l.ID.String() + "/decision", as: platform.AdminService, actor: staff, key: "clear", body: map[string]any{"decision": "CLEAR", "reason": "MARRIED_NAME"}})
	if res.status != 200 || a.counterparts("property-manager", "profile.basic") != 1 {
		t.Fatalf("after the review: %d %s", res.status, res.body)
	}
}

func TestLinkMessagesAreTrackedHonestly(t *testing.T) {
	h := newHarness(t)
	a := h.member(platform.MarketplaceService, "Ada Obi", "a@example.test", "")
	b := h.member(platform.PropertyOperationsService, "Ada Obi", "b@example.test", "")
	connect(t, a, b)
	type alert struct {
		ID           ids.ID  `json:"id"`
		Subject      ids.ID  `json:"subject_id"`
		Channel      string  `json:"channel"`
		State        string  `json:"state"`
		Notification *ids.ID `json:"notification_id"`
		Attempts     int     `json:"attempts"`
	}
	claim := func(m *member) (out []alert) {
		t.Helper()
		res := h.do(call{method: "POST", path: "/internal/v1/ownesto/alerts/claim", as: m.service})
		if res.status != 200 {
			t.Fatalf("claim: %d %s", res.status, res.body)
		}
		res.data(t, &out)
		return out
	}
	outcome := func(m *member, id ids.ID, state, reason string, n *ids.ID) result {
		return h.do(call{method: "POST", path: "/internal/v1/ownesto/alerts/" + id.String() + "/outcome", as: m.service, body: map[string]any{"state": state, "reason": reason, "notification_id": n}})
	}
	mine := claim(a)
	if len(mine) != 2 || len(claim(a)) != 0 { // email and SMS, leased to one worker
		t.Fatalf("claimed %+v", mine)
	}
	for _, x := range mine {
		if x.Subject != a.id {
			t.Fatal("a message for another account was handed over")
		}
	}
	want(t, outcome(b, mine[0].ID, "DELIVERED", "", nil), 404, "ALERT_NOT_FOUND")
	email, sms := mine[0], mine[1]
	if email.Channel != "EMAIL" {
		email, sms = sms, email
	}
	n := ids.New()
	outcome(a, email.ID, "SENT", "", &n)
	outcome(a, sms.ID, "FAILED", "PROVIDER_REFUSED", nil)
	read := func(id ids.ID) (s string) {
		t.Helper()
		if err := h.db.Pool.QueryRow(context.Background(), `SELECT state FROM ownesto_link_alerts WHERE id=$1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if read(email.ID) != "SENT" || read(sms.ID) != "FAILED" {
		t.Fatal("acceptance by a provider was shown as delivery, or a failure was hidden")
	}
	h.clock.advance(3 * time.Minute)
	again := claim(a)
	if len(again) != 2 {
		t.Fatalf("second claim: %+v", again)
	}
	for _, x := range again {
		if x.ID == email.ID && (x.Notification == nil || *x.Notification != n) || x.ID == sms.ID && (x.Notification != nil || x.Attempts != 1) {
			t.Fatalf("a receipt must be read back and a failure sent again: %+v", x)
		}
	}
	outcome(a, email.ID, "DELIVERED", "", nil)
	for range 6 { // the SMS never works
		outcome(a, sms.ID, "FAILED", "PROVIDER_REFUSED", nil)
		h.clock.advance(2 * time.Hour)
		claim(a)
	}
	if read(email.ID) != "DELIVERED" || read(sms.ID) != "FAILED" || len(claim(a)) != 0 || h.count(`SELECT count(*) FROM ownesto_links`) != 1 {
		t.Fatal("a message that cannot be sent must end as failed and never touch the link")
	}
	staff := &serviceauth.Delegation{OriginalRequestID: "r", ActorDomain: platform.DomainAdmin, ActorID: ids.New()}
	if res := h.do(call{method: "POST", path: "/internal/v1/ownesto/alerts/" + sms.ID.String() + "/retry", as: platform.AdminService, actor: staff, key: "again"}); res.status != 200 || len(claim(a)) != 1 {
		t.Fatalf("support retry: %d %s", res.status, res.body)
	}
	var inbox []alert
	b.get("/inbox", &inbox)
	if len(inbox) != 2 || h.count(`SELECT count(*) FROM ownesto_link_alerts WHERE channel='IN_APP' AND state='DELIVERED'`) != 2 { // the request and the link
		t.Fatalf("inbox: %+v", inbox)
	}
}
