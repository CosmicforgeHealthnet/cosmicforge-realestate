package integration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	businessEvents "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/events"
	businesshttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/integrations/webhooks"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/internal/workers"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/business-operations-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events/jetstream"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/outbox"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Annex D.36 outbound partner webhook delivery, end to end: public API on a
// real disposable PostgreSQL database, the transactional outbox relayed to an
// embedded JetStream broker, the durable fan-out consumer, the leased fenced
// dispatcher and TLS receivers (httptest) reached through the SSRF-safe
// client. Hostnames resolve through a stub resolver; the test-only loopback
// allowance is used only where a receiver must actually be reached.

// --- stub DNS -------------------------------------------------------------

type stubDNS struct {
	mu      sync.Mutex
	answers map[string][][]string // successive answers; the last one repeats
	calls   map[string]int
}

func newStubDNS() *stubDNS {
	return &stubDNS{answers: map[string][][]string{}, calls: map[string]int{}}
}

func (s *stubDNS) set(host string, answers ...[]string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[host] = answers
	s.calls[host] = 0
}

func (s *stubDNS) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.answers[host]
	if len(list) == 0 {
		return nil, errors.New("no such host")
	}
	i := min(s.calls[host], len(list)-1)
	s.calls[host]++
	out := []net.IPAddr{}
	for _, a := range list[i] {
		out = append(out, net.IPAddr{IP: net.ParseIP(a)})
	}
	return out, nil
}

// --- TLS receiver -----------------------------------------------------------

type hookRequest struct {
	Header http.Header
	Body   []byte
}

type hookReceiver struct {
	srv        *httptest.Server
	mu         sync.Mutex
	echo       bool
	statuses   []int
	delay      time.Duration
	block      int // number of upcoming deliveries to hold until released
	blocked    chan struct{}
	release    chan struct{}
	got        []hookRequest
	challenges int
}

func newHookReceiver(t *testing.T) *hookReceiver {
	h := &hookReceiver{echo: true, blocked: make(chan struct{}, 16), release: make(chan struct{}, 16)}
	h.srv = httptest.NewTLSServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *hookReceiver) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if r.Header.Get(webhooks.HeaderEventType) == webhooks.VerificationEventType {
		var in struct {
			Challenge string `json:"challenge"`
		}
		_ = json.Unmarshal(body, &in)
		h.mu.Lock()
		h.challenges++
		echo := h.echo
		h.mu.Unlock()
		if !echo {
			in.Challenge = "not-the-challenge"
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"challenge": in.Challenge})
		return
	}
	h.mu.Lock()
	h.got = append(h.got, hookRequest{Header: r.Header.Clone(), Body: body})
	status := 200
	if len(h.statuses) > 0 {
		status, h.statuses = h.statuses[0], h.statuses[1:]
	}
	hold := h.block > 0
	if hold {
		h.block--
	}
	delay := h.delay
	h.mu.Unlock()
	if hold {
		h.blocked <- struct{}{}
		select {
		case <-h.release:
		case <-time.After(30 * time.Second):
		}
	}
	if delay > 0 {
		time.Sleep(delay)
	}
	if status >= 300 && status < 400 {
		w.Header().Set("Location", "https://169.254.169.254/latest/meta-data")
	}
	w.WriteHeader(status)
}

func (h *hookReceiver) requests() []hookRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

func (h *hookReceiver) respond(statuses ...int) {
	h.mu.Lock()
	h.statuses = append(h.statuses, statuses...)
	h.mu.Unlock()
}

// url is the receiver addressed by a public-looking hostname that the stub
// resolver maps to the loopback listener (the TLS certificate covers it).
func (h *hookReceiver) url(path string) string {
	u, _ := url.Parse(h.srv.URL)
	return "https://example.com:" + u.Port() + path
}

// --- environment ------------------------------------------------------------

type webhookEnv struct {
	*annexD
	t        *testing.T
	dns      *stubDNS
	secrets  webhooks.StaticSecrets
	sender   *webhooks.Sender
	fanout   *webhooks.FanOut
	relay    *outbox.Worker
	consumer *jetstream.Consumer
	ctx      context.Context
}

func webhookSecret(seed string) []byte { return []byte(strings.Repeat(seed, 40)) }

func newWebhookEnv(t *testing.T) *webhookEnv {
	a := newAnnexD(t)
	e := &webhookEnv{annexD: a, t: t, dns: newStubDNS(), secrets: webhooks.StaticSecrets{}}
	e.dns.set("example.com", []string{"127.0.0.1"})
	e.secrets[smRef("hmac/a1")] = webhookSecret("a")
	e.secrets[smRef("hmac/a2")] = webhookSecret("b")
	e.secrets[smRef("hmac/b1")] = webhookSecret("c")
	e.sender = e.newSender(true)
	a.domain.Webhooks = e.sender
	broker := testkit.StartNATS(t)
	conn, err := jetstream.Connect(jetstream.Config{URL: broker.URL, Name: "partner-webhooks-test", PublishTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(conn.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Minute)
	t.Cleanup(cancel)
	e.ctx = ctx
	if err = conn.EnsureStream(ctx, businessEvents.StreamConfig("realestate")); err != nil {
		t.Fatal(err)
	}
	if e.relay, err = outbox.NewWorker(outbox.NewStore(a.db.Pool, "realestate"), conn, outbox.WorkerConfig{Owner: "relay-" + ids.New().String(), BatchSize: 200, PublishTimeout: time.Second}); err != nil {
		t.Fatal(err)
	}
	e.fanout = &webhooks.FanOut{Pool: a.db.Pool, MaxAttempts: 3}
	quarantine := &workers.Notifications{Pool: a.db.Pool}
	if e.consumer, err = conn.Consume(ctx, jetstream.ConsumerConfig{Stream: businessEvents.StreamConfig("realestate").Name, Durable: "partner-webhooks-" + ids.New().String(), FilterSubjects: webhooks.FilterSubjects("realestate"), AckWait: 5 * time.Second, MaxDeliver: 5, OnFailure: quarantine.Quarantine}, e.fanout.Handle); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.consumer.Stop)
	return e
}

func (e *webhookEnv) newSender(loopback bool) *webhooks.Sender {
	return webhookTestSender(e.t, e.dns, e.secrets, loopback)
}

// webhookTestSender trusts the httptest certificate and resolves through the
// stub. loopback=true is the explicit test-only allowance (APP_ENV=test).
func webhookTestSender(t *testing.T, dns webhooks.Resolver, secrets webhooks.SecretResolver, loopback bool) *webhooks.Sender {
	pool := x509.NewCertPool()
	probe := httptest.NewTLSServer(http.NotFoundHandler())
	pool.AddCert(probe.Certificate())
	probe.Close()
	client, err := webhooks.NewClient(webhooks.ClientConfig{Resolver: dns, RootCAs: pool, Environment: "test", AllowLoopbackForTests: loopback, TotalTimeout: 4 * time.Second, ConnectTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return &webhooks.Sender{Client: client, Secrets: secrets}
}

// attachVerifyingReceiver gives a harness a TLS receiver that answers the
// signed ownership challenge, reachable as https://example.com:<port>.
func attachVerifyingReceiver(t *testing.T, c *commercialHarness, secrets webhooks.StaticSecrets) *hookReceiver {
	dns := newStubDNS()
	dns.set("example.com", []string{"127.0.0.1"})
	c.domain.Webhooks = webhookTestSender(t, dns, secrets, true)
	return newHookReceiver(t)
}

func (e *webhookEnv) dispatcher(owner string) *webhooks.Dispatcher {
	return &webhooks.Dispatcher{Pool: e.db.Pool, Outbox: outbox.NewStore(e.db.Pool, "realestate"), Sender: e.sender, Owner: owner, BaseBackoff: time.Millisecond, MaxBackoff: 2 * time.Millisecond, Concurrency: 4, Lease: time.Minute}
}

// settle relays every committed outbox row and waits until the fan-out
// consumer has processed every registry event.
func (e *webhookEnv) settle() {
	e.t.Helper()
	for range 50 {
		n, err := e.relay.RunOnce(e.ctx)
		if err != nil {
			e.t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	testkit.Eventually(e.t, 20*time.Second, func() bool {
		var published, processed int
		err := e.db.Pool.QueryRow(e.ctx, `SELECT (SELECT count(*) FROM outbox_events WHERE event_type=ANY($1) AND published_at IS NOT NULL),(SELECT count(*) FROM processed_events WHERE consumer=$2)`, webhooks.EventTypes(), webhooks.FanOutConsumer).Scan(&published, &processed)
		return err == nil && published == processed
	}, "partner webhook fan-out caught up")
}

func (e *webhookEnv) runOnce(d *webhooks.Dispatcher) int {
	e.t.Helper()
	n, err := d.RunOnce(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *webhookEnv) integration(owner *businessUser, name string) businesshttp.OpsRecord {
	e.t.Helper()
	ic := opsRec(e.commercialHarness, owner, "POST", "/integrations", businesshttp.OpsRecordCreate{Kind: "PARTNER_API", Title: "Partner " + name, CounterpartyReference: "partner:" + name, Attributes: map[string]any{"scopes": []string{"reservations:read"}, "credential_reference": smRef(name), "rate_limit_per_minute": 60, "environment": "PRODUCTION"}, Reason: "Partner webhook integration"}, 201)
	return opsMove(e.commercialHarness, owner, "/integrations", ic, businesshttp.OpsRecordTransition{Action: "ACTIVATE", EvidenceRefs: evidence()}, 200)
}

func whPath(ic businesshttp.OpsRecord) string { return "/integrations/" + ic.ID.String() + "/webhooks" }

func (e *webhookEnv) subscribe(owner *businessUser, ic businesshttp.OpsRecord, kind, endpoint, secret string, types ...string) businesshttp.OpsRecord {
	e.t.Helper()
	return opsRec(e.commercialHarness, owner, "POST", whPath(ic), businesshttp.OpsRecordCreate{Kind: kind, Title: "Webhook " + kind, Attributes: map[string]any{"url": endpoint, "signing_secret_reference": secret, "event_types": types}, Reason: "Partner webhook subscription"}, 201)
}

func (e *webhookEnv) verify(owner *businessUser, ic, wh businesshttp.OpsRecord, status int) businesshttp.OpsRecord {
	e.t.Helper()
	return opsMove(e.commercialHarness, owner, whPath(ic), wh, businesshttp.OpsRecordTransition{Action: "VERIFY", ExternalReference: "signed-challenge-" + wh.ID.String()[:8]}, status)
}

func (e *webhookEnv) obligation(amount int64) ids.ID {
	e.t.Helper()
	o := commercialData[businesshttp.FinancialObligation](e.t, e.must(e.owner, "POST", "/financial-obligations", businesshttp.ObligationCreate{CostCentreID: e.cc, Direction: "RECEIVABLE", Category: "CONTRACT", CounterpartyReference: "counterparty:private-tenant-name", SourceType: "CONTRACT", SourceReference: "webhook:" + ids.New().String(), AmountMinor: amount, Currency: "NGN", DueOn: "2027-12-31", Reason: "Receivable that partners are told about"}, 201))
	return o.ID
}

type deliveryRow struct {
	ID              ids.ID
	Status, Class   string
	Attempts, Chain int
	Token           int64
	Ack             *int
}

func (e *webhookEnv) deliveries(subscription ids.ID) []deliveryRow {
	e.t.Helper()
	rows, err := e.db.Pool.Query(e.ctx, `SELECT id,status,failure_class,attempt_count,replay_chain,fencing_token,ack_status FROM partner_webhook_deliveries WHERE subscription_id=$1 ORDER BY created_at,id`, subscription)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := []deliveryRow{}
	for rows.Next() {
		var d deliveryRow
		if err = rows.Scan(&d.ID, &d.Status, &d.Class, &d.Attempts, &d.Chain, &d.Token, &d.Ack); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func (e *webhookEnv) attempts(delivery ids.ID) []string {
	e.t.Helper()
	rows, err := e.db.Pool.Query(e.ctx, `SELECT replay_chain||':'||attempt_no||':'||outcome||':'||coalesce(http_status::text,'-')||':'||failure_class FROM partner_webhook_delivery_attempts WHERE delivery_id=$1 ORDER BY finished_at,id`, delivery)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

// verifyIndependently re-implements the documented receiver algorithm with
// the standard library only: HMAC-SHA256 over timestamp + "." + raw body,
// any v1 signature may match, timestamps older than five minutes rejected.
func verifyIndependently(secret []byte, h http.Header, body []byte) bool {
	ts := h.Get("X-CF-Webhook-Timestamp")
	n, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || time.Since(time.Unix(n, 0)) > 5*time.Minute || time.Until(time.Unix(n, 0)) > 5*time.Minute {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(ts + "." + string(body)))
	want := "v1=" + hex.EncodeToString(mac.Sum(nil))
	for _, part := range strings.Split(h.Get("X-CF-Webhook-Signature"), ",") {
		if hmac.Equal([]byte(strings.TrimSpace(part)), []byte(want)) {
			return true
		}
	}
	return false
}

// --- tests ------------------------------------------------------------------

func TestPartnerWebhookSignedDeliveryFilteringTenantIsolationAndRotation(t *testing.T) {
	e := newWebhookEnv(t)
	c := e.commercialHarness
	recvA, recvA2, recvB := newHookReceiver(t), newHookReceiver(t), newHookReceiver(t)
	icA := e.integration(c.owner, "partner-a")
	// Event types are validated against the registry for the kind.
	for _, bad := range [][]string{{"reservation.created.v1"}, {"finance.unknown.v1"}, {}} {
		c.must(c.owner, "POST", whPath(icA), businesshttp.OpsRecordCreate{Kind: "FINANCE_EVENTS", Title: "Bad types", Attributes: map[string]any{"url": recvA.url("/a"), "signing_secret_reference": smRef("hmac/a1"), "event_types": bad}, Reason: "Unsupported event types"}, 400)
	}
	c.must(c.owner, "POST", whPath(icA), businesshttp.OpsRecordCreate{Kind: "FINANCE_EVENTS", Title: "Service-set field", Attributes: map[string]any{"url": recvA.url("/a"), "signing_secret_reference": smRef("hmac/a1"), "event_types": []string{"finance.obligation.updated.v1"}, "verified_url": recvA.url("/a")}, Reason: "Forged verification"}, 400)
	sub := e.subscribe(c.owner, icA, "FINANCE_EVENTS", recvA.url("/a"), smRef("hmac/a1"), "finance.obligation.updated.v1")
	other := e.subscribe(c.owner, icA, "FINANCE_EVENTS", recvA2.url("/a2"), smRef("hmac/a1"), "finance.settlement.updated.v1")
	d := e.dispatcher("dispatcher-a")

	// PENDING_VERIFICATION receives nothing.
	e.obligation(1000)
	e.settle()
	e.runOnce(d)
	if len(recvA.requests()) != 0 || len(e.deliveries(sub.ID)) != 0 {
		t.Fatal("unverified subscription received a delivery")
	}
	// Ownership: an endpoint that does not echo the signed challenge fails.
	recvA.mu.Lock()
	recvA.echo = false
	recvA.mu.Unlock()
	e.verify(c.owner, icA, sub, 409)
	recvA.mu.Lock()
	recvA.echo = true
	recvA.mu.Unlock()
	sub = e.verify(c.owner, icA, sub, 200)
	other = e.verify(c.owner, icA, other, 200)
	recvA.mu.Lock()
	challenges := recvA.challenges
	recvA.mu.Unlock()
	if sub.State != "ACTIVE" || attrMap(t, sub)["verification_challenge_sha256"] == nil || challenges != 2 {
		t.Fatalf("verification %+v challenges=%d", sub, challenges)
	}
	// Protected attributes cannot be changed by a generic transition.
	opsMove(c, c.owner, whPath(icA), sub, businesshttp.OpsRecordTransition{Action: "PAUSE", Attributes: map[string]any{"url": "https://evil.example.org/x"}}, 400)

	// Organisation B subscribes to the same event type.
	ownerB := c.user()
	c.secure(ownerB)
	icB := e.integration(ownerB, "partner-b")
	subB := e.subscribe(ownerB, icB, "FINANCE_EVENTS", recvB.url("/b"), smRef("hmac/b1"), "finance.obligation.updated.v1")
	e.verify(ownerB, icB, subB, 200)

	obligation := e.obligation(2500)
	e.settle()
	e.runOnce(d)
	got := recvA.requests()
	if len(got) != 1 {
		t.Fatalf("expected one delivery, got %d", len(got))
	}
	if len(recvB.requests()) != 0 || len(e.deliveries(subB.ID)) != 0 {
		t.Fatal("organisation B received organisation A's event")
	}
	if len(recvA2.requests()) != 0 || len(e.deliveries(other.ID)) != 0 {
		t.Fatal("event-type filter did not exclude the subscription")
	}
	rows := e.deliveries(sub.ID)
	if len(rows) != 1 || rows[0].Status != "DELIVERED" || rows[0].Ack == nil || *rows[0].Ack != 200 || rows[0].Attempts != 1 {
		t.Fatalf("delivery %+v", rows)
	}
	req := got[0]
	if !verifyIndependently(webhookSecret("a"), req.Header, req.Body) || verifyIndependently(webhookSecret("c"), req.Header, req.Body) {
		t.Fatal("independent signature verification failed")
	}
	if req.Header.Get("X-CF-Webhook-Id") != rows[0].ID.String() || req.Header.Get("X-CF-Event-Type") != "finance.obligation.updated.v1" || req.Header.Get("X-CF-Schema-Version") != "1" {
		t.Fatalf("headers %v", req.Header)
	}
	var body webhooks.Body
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatal(err)
	}
	if body.ID != rows[0].ID || body.OrganisationID != c.owner.registered.OrganisationID || body.SubscriptionID != sub.ID || body.Data["resource_id"] != obligation.String() {
		t.Fatalf("body %+v", body)
	}
	for k := range body.Data["attributes"].(map[string]any) {
		if !slices.Contains([]string{"state", "direction", "category", "amount_minor", "settled_minor", "expected_net_minor", "currency", "source_type", "settled"}, k) {
			t.Fatalf("unauthorized field %s projected", k)
		}
	}
	if strings.Contains(string(req.Body), "private-tenant-name") || strings.Contains(string(req.Body), "Receivable that partners") {
		t.Fatal("free text or counterparty data leaked to the partner")
	}
	if a := e.attempts(rows[0].ID); len(a) != 1 || a[0] != "0:1:DELIVERED:200:" {
		t.Fatalf("attempts %v", a)
	}

	// Signing-secret rotation: unresolvable successor refused; START signs
	// with both secrets; COMPLETE signs with the new one and, for the grace
	// window, the predecessor.
	rot := "/integrations/" + icA.ID.String() + "/webhooks/" + sub.ID.String() + "/signing-secret-rotation"
	c.must(c.owner, "POST", rot, businesshttp.WebhookSecretRotationCommand{Version: sub.Version, Action: "START", NextSigningSecretReference: smRef("hmac/missing"), Reason: "Rotate signing secret"}, 409)
	c.must(c.owner, "POST", rot, businesshttp.WebhookSecretRotationCommand{Version: sub.Version, Action: "COMPLETE", Reason: "Nothing to complete"}, 409)
	sub = opsRec(c, c.owner, "POST", rot, businesshttp.WebhookSecretRotationCommand{Version: sub.Version, Action: "START", NextSigningSecretReference: smRef("hmac/a2"), Reason: "Rotate signing secret"}, 200)
	e.obligation(3000)
	e.settle()
	e.runOnce(d)
	got = recvA.requests()
	if len(got) != 2 || strings.Count(got[1].Header.Get("X-CF-Webhook-Signature"), "v1=") != 2 || !verifyIndependently(webhookSecret("a"), got[1].Header, got[1].Body) || !verifyIndependently(webhookSecret("b"), got[1].Header, got[1].Body) {
		t.Fatalf("dual signature during rotation: %v", got[len(got)-1].Header)
	}
	sub = opsRec(c, c.owner, "POST", rot, businesshttp.WebhookSecretRotationCommand{Version: sub.Version, Action: "COMPLETE", PreviousValidHours: 1, Reason: "Promote successor secret"}, 200)
	if m := attrMap(t, sub); m["signing_secret_reference"] != smRef("hmac/a2") || m["previous_signing_secret_reference"] != smRef("hmac/a1") || m["next_signing_secret_reference"] != nil {
		t.Fatalf("rotation completed %v", m)
	}
	e.obligation(3500)
	e.settle()
	e.runOnce(d)
	got = recvA.requests()
	last := got[len(got)-1]
	first := strings.Split(last.Header.Get("X-CF-Webhook-Signature"), ",")[0]
	mac := hmac.New(sha256.New, webhookSecret("b"))
	mac.Write([]byte(last.Header.Get("X-CF-Webhook-Timestamp") + "." + string(last.Body)))
	if len(got) != 3 || first != "v1="+hex.EncodeToString(mac.Sum(nil)) || !verifyIndependently(webhookSecret("a"), last.Header, last.Body) {
		t.Fatal("completed rotation must sign with the new secret first and keep the predecessor during its window")
	}
	// Health endpoints reflect delivery evidence; secrets are never returned.
	health := commercialData[map[string]any](t, c.must(c.owner, "GET", "/integrations/"+icA.ID.String()+"/webhooks/"+sub.ID.String()+"/health", nil, 200))
	if health["delivered"] != float64(3) || health["backlog"] != float64(0) || health["success_rate_bps_24h"] != float64(10000) || health["status"] != "HEALTHY" {
		t.Fatalf("subscription health %v", health)
	}
	raw := c.must(c.owner, "GET", "/integrations/"+icA.ID.String()+"/webhooks/"+sub.ID.String()+"/deliveries?status=DELIVERED&limit=2", nil, 200)
	list := commercialData[struct {
		Items []map[string]any `json:"items"`
	}](t, raw)
	if len(list.Items) != 2 || strings.Contains(string(raw), string(webhookSecret("a"))) {
		t.Fatalf("delivery list %s", raw)
	}
	c.must(c.owner, "GET", "/integrations/"+icA.ID.String()+"/webhooks/"+sub.ID.String()+"/deliveries?status=BOGUS", nil, 400)
	detail := commercialData[map[string]any](t, c.must(c.owner, "GET", "/integrations/"+icA.ID.String()+"/webhooks/"+sub.ID.String()+"/deliveries/"+rows[0].ID.String(), nil, 200))
	if len(detail["attempts"].([]any)) != 1 || detail["delivery"].(map[string]any)["payload"] == nil {
		t.Fatalf("delivery detail %v", detail)
	}
	// Organisation B cannot read organisation A's deliveries.
	if s, _ := c.call(ownerB, "GET", "/integrations/"+icA.ID.String()+"/webhooks/"+sub.ID.String()+"/deliveries/"+rows[0].ID.String(), nil, nil); s != 404 && s != 403 {
		t.Fatalf("cross-tenant delivery read %d", s)
	}
	ih := commercialData[map[string]any](t, c.must(c.owner, "GET", "/integrations/"+icA.ID.String()+"/health", nil, 200))
	if ih["status"] != "HEALTHY" || ih["webhook_delivery"].(map[string]any)["status"] != "HEALTHY" {
		t.Fatalf("integration health %v", ih)
	}
}

func TestPartnerWebhookUnsafeDestinationsRejectedAtCreateVerifyAndDial(t *testing.T) {
	e := newWebhookEnv(t)
	c := e.commercialHarness
	recv := newHookReceiver(t)
	ic := e.integration(c.owner, "partner-ssrf")
	// The API uses a production-shaped client: no loopback allowance.
	strict := e.newSender(false)
	c.domain.Webhooks = strict
	create := func(endpoint string, status int) businesshttp.OpsRecord {
		t.Helper()
		raw := c.must(c.owner, "POST", whPath(ic), businesshttp.OpsRecordCreate{Kind: "FINANCE_EVENTS", Title: "Webhook endpoint", Attributes: map[string]any{"url": endpoint, "signing_secret_reference": smRef("hmac/a1"), "event_types": []string{"finance.obligation.updated.v1"}}, Reason: "Endpoint safety"}, status)
		if status != 201 {
			return businesshttp.OpsRecord{}
		}
		return commercialData[businesshttp.OpsRecord](t, raw)
	}
	for _, literal := range []string{"https://10.1.2.3/hook", "https://127.0.0.1:8443/hook", "https://169.254.169.254/latest/meta-data", "https://[fd00:ec2::254]/", "https://[::ffff:127.0.0.1]/hook", "https://100.64.1.1/hook", "https://[::1]/hook", "http://partner.example.org/hook"} {
		create(literal, 400)
	}
	e.dns.set("loopback.partner.example", []string{"127.0.0.1"})
	e.dns.set("metadata.partner.example", []string{"169.254.169.254"})
	e.dns.set("mixed.partner.example", []string{"93.184.216.34", "10.0.0.9"})
	for _, host := range []string{"loopback", "metadata", "mixed"} {
		create("https://"+host+".partner.example/hook", 400)
	}
	// DNS rebinding: public at create, private when the challenge dials.
	e.dns.set("rebind.partner.example", []string{"93.184.216.34"}, []string{"127.0.0.1"})
	wh := create("https://rebind.partner.example/hook", 201)
	raw := c.must(c.owner, "POST", whPath(ic)+"/"+wh.ID.String()+"/transitions", businesshttp.OpsRecordTransition{Version: wh.Version, Action: "VERIFY", ExternalReference: "rebinding-check", Reason: "Verify rebinding endpoint"}, 409)
	if !strings.Contains(string(raw), webhooks.ClassUnsafeDestination) || opsState(c, "webhook_subscriptions", wh.ID) != "PENDING_VERIFICATION" {
		t.Fatalf("rebinding verify %s", raw)
	}

	// Dial time: a verified subscription whose host later resolves to the
	// metadata service, to a mixed answer or to loopback is quarantined by a
	// production-shaped dispatcher without any request reaching a listener.
	c.domain.Webhooks = e.sender
	sub := e.subscribe(c.owner, ic, "FINANCE_EVENTS", recv.url("/dial"), smRef("hmac/a1"), "finance.obligation.updated.v1")
	e.verify(c.owner, ic, sub, 200)
	d := e.dispatcher("strict-dispatcher")
	d.Sender = strict
	for i, answer := range [][]string{{"169.254.169.254"}, {"93.184.216.34", "10.0.0.9"}, {"127.0.0.1"}} {
		e.dns.set("example.com", answer)
		e.obligation(int64(100 + i))
		e.settle()
		e.runOnce(d)
		rows := e.deliveries(sub.ID)
		if len(rows) != i+1 || rows[i].Status != "QUARANTINED" || rows[i].Class != webhooks.ClassUnsafeDestination || rows[i].Attempts != 1 {
			t.Fatalf("dial-time refusal %d %+v", i, rows)
		}
	}
	if len(recv.requests()) != 0 {
		t.Fatal("an unsafe destination was contacted")
	}
}

func TestPartnerWebhookRetryQuarantineMaxAttemptsNoAckAndReplay(t *testing.T) {
	e := newWebhookEnv(t)
	c := e.commercialHarness
	recv := newHookReceiver(t)
	ic := e.integration(c.owner, "partner-retry")
	sub := e.subscribe(c.owner, ic, "FINANCE_EVENTS", recv.url("/retry"), smRef("hmac/a1"), "finance.obligation.updated.v1")
	sub = e.verify(c.owner, ic, sub, 200)
	d := e.dispatcher("dispatcher-retry")
	next := func() deliveryRow {
		t.Helper()
		e.obligation(500)
		e.settle()
		rows := e.deliveries(sub.ID)
		return rows[len(rows)-1]
	}
	reload := func(id ids.ID) deliveryRow {
		for _, r := range e.deliveries(sub.ID) {
			if r.ID == id {
				return r
			}
		}
		t.Fatal("delivery missing")
		return deliveryRow{}
	}
	drain := func(id ids.ID) deliveryRow {
		t.Helper()
		var r deliveryRow
		testkit.Eventually(t, 10*time.Second, func() bool {
			e.runOnce(d)
			r = reload(id)
			return r.Status != "PENDING" && r.Status != "RETRY" && r.Status != "IN_FLIGHT"
		}, "delivery reached a terminal status")
		return r
	}

	// 503 then 200: retried, then DELIVERED with attempt history.
	recv.respond(503, 200)
	first := next()
	e.runOnce(d)
	if r := reload(first.ID); r.Status != "RETRY" || r.Class != webhooks.ClassHTTPServer || r.Ack == nil || *r.Ack != 503 {
		t.Fatalf("after 503 %+v", r)
	}
	if r := drain(first.ID); r.Status != "DELIVERED" || r.Attempts != 2 {
		t.Fatalf("after retry %+v", r)
	}
	if a := e.attempts(first.ID); len(a) != 2 || a[0] != "0:1:RETRY:503:HTTP_5XX" || a[1] != "0:2:DELIVERED:200:" {
		t.Fatalf("attempt history %v", a)
	}
	ids1 := recv.requests()
	if len(ids1) != 2 || ids1[0].Header.Get("X-CF-Webhook-Id") != ids1[1].Header.Get("X-CF-Webhook-Id") || string(ids1[0].Body) != string(ids1[1].Body) {
		t.Fatal("a retry must resend the same logical delivery id and body")
	}

	// 429 is retryable; 400 quarantines immediately without retries.
	recv.respond(429, 200)
	if r := drain(next().ID); r.Status != "DELIVERED" || r.Attempts != 2 {
		t.Fatalf("429 then 200 %+v", r)
	}
	recv.respond(400)
	bad := next()
	if r := drain(bad.ID); r.Status != "QUARANTINED" || r.Class != webhooks.ClassHTTPPermanent || r.Attempts != 1 {
		t.Fatalf("400 %+v", r)
	}
	before := len(recv.requests())
	e.runOnce(d)
	if len(recv.requests()) != before {
		t.Fatal("a quarantined delivery was retried")
	}
	ih := commercialData[map[string]any](t, c.must(c.owner, "GET", "/integrations/"+ic.ID.String()+"/health", nil, 200))
	if ih["status"] != "FAILING" || ih["webhook_delivery"].(map[string]any)["quarantined"] != float64(1) {
		t.Fatalf("integration health after quarantine %v", ih)
	}
	var healthEvents int
	if err := c.db.Pool.QueryRow(e.ctx, `SELECT count(*) FROM outbox_events WHERE event_type='integration.health.changed.v1' AND aggregate_id=$1`, ic.ID).Scan(&healthEvents); err != nil || healthEvents < 2 {
		t.Fatalf("integration.health.changed.v1 events %d %v", healthEvents, err)
	}

	// Max attempts (fan-out configured with three): quarantined.
	recv.respond(500, 502, 504)
	maxed := next()
	if r := drain(maxed.ID); r.Status != "QUARANTINED" || r.Class != webhooks.ClassMaxAttempts || r.Attempts != 3 {
		t.Fatalf("max attempts %+v", r)
	}

	// No acknowledgement is never DELIVERED: a redirect quarantines (never
	// followed), a timeout retries, and the database refuses DELIVERED
	// without a 2xx acknowledgement.
	recv.respond(302)
	redirect := next()
	if r := drain(redirect.ID); r.Status != "QUARANTINED" || r.Class != webhooks.ClassRedirect {
		t.Fatalf("redirect %+v", r)
	}
	recv.mu.Lock()
	recv.delay = 5 * time.Second
	recv.mu.Unlock()
	slow := next()
	e.runOnce(d)
	if r := reload(slow.ID); r.Status != "RETRY" || r.Class != webhooks.ClassTimeout || r.Ack != nil {
		t.Fatalf("timeout %+v", r)
	}
	recv.mu.Lock()
	recv.delay = 0
	recv.mu.Unlock()
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE partner_webhook_deliveries SET status='IN_FLIGHT',lease_owner='probe',lease_expires_at=now()-interval '1 second',fencing_token=fencing_token+1,version=version+1 WHERE id=$1`, slow.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE partner_webhook_deliveries SET status='DELIVERED',delivered_at=now(),lease_owner=NULL,lease_expires_at=NULL,version=version+1 WHERE id=$1`, slow.ID); err == nil || !strings.Contains(err.Error(), "check constraint") {
		t.Fatalf("database accepted DELIVERED without a 2xx acknowledgement: %v", err)
	}
	if r := drain(slow.ID); r.Status != "DELIVERED" || r.Ack == nil || *r.Ack != 200 {
		t.Fatalf("recovered slow delivery %+v", r)
	}

	// Replay: unauthorized staff are refused; the owner (integrations:replay,
	// recent MFA, reason) replays the quarantined delivery under a new chain
	// with the same logical id.
	staff := c.user()
	c.secure(staff)
	c.join(staff, c.owner, []string{"integrations:read", "integrations:write"})
	replay := "/integrations/" + ic.ID.String() + "/webhooks/" + sub.ID.String() + "/deliveries/" + bad.ID.String() + "/replay"
	var version int64
	if err := c.db.Pool.QueryRow(e.ctx, `SELECT version FROM partner_webhook_deliveries WHERE id=$1`, bad.ID).Scan(&version); err != nil {
		t.Fatal(err)
	}
	c.must(staff, "POST", replay, businesshttp.WebhookReplayCommand{Version: version, Reason: "Partner fixed their endpoint"}, 403)
	c.must(c.owner, "POST", replay, businesshttp.WebhookReplayCommand{Version: version, Reason: "x"}, 400)
	c.must(c.owner, "POST", replay, businesshttp.WebhookReplayCommand{Version: version + 1, Reason: "Partner fixed their endpoint"}, 409)
	replayed := commercialData[map[string]any](t, c.must(c.owner, "POST", replay, businesshttp.WebhookReplayCommand{Version: version, Reason: "Partner fixed their endpoint"}, 200))
	if replayed["status"] != "PENDING" || replayed["replay_chain"] != float64(1) || replayed["id"] != bad.ID.String() {
		t.Fatalf("replay %v", replayed)
	}
	c.must(c.owner, "POST", replay, businesshttp.WebhookReplayCommand{Version: version + 1, Reason: "Replay again while pending"}, 409)
	if r := drain(bad.ID); r.Status != "DELIVERED" || r.Chain != 1 || r.Attempts != 1 {
		t.Fatalf("replayed delivery %+v", r)
	}
	if a := e.attempts(bad.ID); len(a) != 2 || a[0] != "0:1:QUARANTINED:400:HTTP_4XX_PERMANENT" || a[1] != "1:1:DELIVERED:200:" {
		t.Fatalf("replay attempt chains %v", a)
	}
	all := recv.requests()
	if all[len(all)-1].Header.Get("X-CF-Webhook-Id") != bad.ID.String() {
		t.Fatal("replay changed the logical delivery id")
	}
	var replays, audits int
	if err := c.db.Pool.QueryRow(e.ctx, `SELECT (SELECT count(*) FROM partner_webhook_replays WHERE delivery_id=$1 AND requested_by=$2),(SELECT count(*) FROM audit_events WHERE target_id=$1 AND action='partner_webhook_delivery:DELIVERY_REPLAY_REQUESTED')`, bad.ID, c.owner.registered.AccountID).Scan(&replays, &audits); err != nil || replays != 1 || audits != 1 {
		t.Fatalf("replay audit %d %d %v", replays, audits, err)
	}
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE partner_webhook_delivery_attempts SET outcome='DELIVERED' WHERE delivery_id=$1`, bad.ID); err == nil {
		t.Fatal("attempt history is mutable")
	}
	if _, err := c.db.Pool.Exec(e.ctx, `DELETE FROM partner_webhook_deliveries WHERE id=$1`, bad.ID); err == nil {
		t.Fatal("delivery deleted")
	}
}

func TestPartnerWebhookConcurrencyFencingDuplicatesPauseRevokeAndRestart(t *testing.T) {
	e := newWebhookEnv(t)
	c := e.commercialHarness
	recv := newHookReceiver(t)
	ic := e.integration(c.owner, "partner-fence")
	sub := e.subscribe(c.owner, ic, "FINANCE_EVENTS", recv.url("/fence"), smRef("hmac/a1"), "finance.obligation.updated.v1")
	sub = e.verify(c.owner, ic, sub, 200)
	d1, d2 := e.dispatcher("dispatcher-1"), e.dispatcher("dispatcher-2")

	// Two dispatchers racing over ten deliveries: each is sent exactly once.
	for i := range 10 {
		e.obligation(int64(1000 + i))
	}
	e.settle()
	var wg sync.WaitGroup
	for _, d := range []*webhooks.Dispatcher{d1, d2} {
		wg.Add(1)
		go func(d *webhooks.Dispatcher) {
			defer wg.Done()
			if _, err := d.RunOnce(e.ctx); err != nil {
				t.Error(err)
			}
		}(d)
	}
	wg.Wait()
	e.runOnce(d1)
	seen := map[string]int{}
	for _, r := range recv.requests() {
		seen[r.Header.Get("X-CF-Webhook-Id")]++
	}
	rows := e.deliveries(sub.ID)
	if len(rows) != 10 || len(seen) != 10 {
		t.Fatalf("concurrent dispatch rows=%d distinct=%d", len(rows), len(seen))
	}
	for _, r := range rows {
		if r.Status != "DELIVERED" || r.Attempts != 1 || seen[r.ID.String()] != 1 {
			t.Fatalf("delivery sent more than once or not delivered %+v (%d)", r, seen[r.ID.String()])
		}
	}

	// A stale worker is fenced: dispatcher 1 sends and stalls past its lease,
	// dispatcher 2 reclaims with a newer token and delivers, and dispatcher
	// 1's late outcome is recorded as FENCED without changing the delivery.
	recv.mu.Lock()
	recv.block = 1
	recv.mu.Unlock()
	stale := func() deliveryRow { e.obligation(7); e.settle(); r := e.deliveries(sub.ID); return r[len(r)-1] }()
	done := make(chan error, 1)
	go func() { _, err := d1.RunOnce(e.ctx); done <- err }()
	select {
	case <-recv.blocked:
	case <-time.After(10 * time.Second):
		t.Fatal("first attempt never reached the receiver")
	}
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE partner_webhook_deliveries SET lease_expires_at=now()-interval '1 second',version=version+1 WHERE id=$1`, stale.ID); err != nil {
		t.Fatal(err)
	}
	e.runOnce(d2)
	if r := e.deliveries(sub.ID); r[len(r)-1].Status != "DELIVERED" || r[len(r)-1].Token != 2 {
		t.Fatalf("reclaimed delivery %+v", r[len(r)-1])
	}
	recv.release <- struct{}{}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if a := e.attempts(stale.ID); len(a) != 2 || a[0] != "0:2:DELIVERED:200:" || a[1] != "0:1:FENCED:200:" {
		t.Fatalf("fenced attempt history %v", a)
	}
	if r := e.deliveries(sub.ID); r[len(r)-1].Status != "DELIVERED" || r[len(r)-1].Token != 2 || r[len(r)-1].Attempts != 2 {
		t.Fatalf("stale worker overwrote the newer attempt %+v", r[len(r)-1])
	}
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE partner_webhook_deliveries SET fencing_token=1,version=version+1 WHERE id=$1`, stale.ID); err == nil {
		t.Fatal("fencing token moved backwards")
	}

	// Duplicate source event: one delivery per (subscription, event), even
	// after the consumer's dedupe record is lost.
	var source ids.ID
	if err := c.db.Pool.QueryRow(e.ctx, `SELECT source_event_id FROM partner_webhook_deliveries WHERE id=$1`, stale.ID).Scan(&source); err != nil {
		t.Fatal(err)
	}
	envelope := events.Envelope{EventID: source}
	if err := c.db.Pool.QueryRow(e.ctx, `SELECT event_type,producer,aggregate_type,aggregate_id,occurred_at,payload FROM outbox_events WHERE event_id=$1`, source).Scan(&envelope.EventType, &envelope.Producer, &envelope.AggregateType, &envelope.AggregateID, &envelope.OccurredAt, &envelope.Payload); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.fanout.Handle(e.ctx, events.Delivery{Envelope: envelope}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.db.Pool.Exec(e.ctx, `DELETE FROM processed_events WHERE consumer=$1 AND event_id=$2`, webhooks.FanOutConsumer, source); err != nil {
			t.Fatal(err)
		}
	}
	// Restore the consumer's dedupe record (the replayed event is processed).
	if err := e.fanout.Handle(e.ctx, events.Delivery{Envelope: envelope}); err != nil {
		t.Fatal(err)
	}
	var copies int
	if err := c.db.Pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_webhook_deliveries WHERE source_event_id=$1`, source).Scan(&copies); err != nil || copies != 1 {
		t.Fatalf("duplicate source event produced %d deliveries %v", copies, err)
	}
	// A forged envelope that Business never committed is refused.
	forged := envelope
	forged.EventID = ids.New()
	if err := e.fanout.Handle(e.ctx, events.Delivery{Envelope: forged}); !events.IsPermanent(err) {
		t.Fatalf("forged source accepted %v", err)
	}

	// Worker restart: a crashed worker's expired lease is recovered.
	crashed := func() deliveryRow { e.obligation(9); e.settle(); r := e.deliveries(sub.ID); return r[len(r)-1] }()
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE partner_webhook_deliveries SET status='IN_FLIGHT',lease_owner='crashed-worker',lease_expires_at=now()-interval '1 second',fencing_token=fencing_token+1,attempt_count=attempt_count+1,version=version+1 WHERE id=$1`, crashed.ID); err != nil {
		t.Fatal(err)
	}
	restarted := e.dispatcher("dispatcher-restarted")
	e.runOnce(restarted)
	if r := e.deliveries(sub.ID); r[len(r)-1].Status != "DELIVERED" || r[len(r)-1].Token != 2 || r[len(r)-1].Attempts != 2 {
		t.Fatalf("expired lease not recovered %+v", r[len(r)-1])
	}

	// Graceful shutdown: an attempt in flight when the worker stops is
	// finished and recorded under its lease.
	recv.mu.Lock()
	recv.block = 1
	recv.mu.Unlock()
	inflight := func() deliveryRow { e.obligation(11); e.settle(); r := e.deliveries(sub.ID); return r[len(r)-1] }()
	runCtx, stop := context.WithCancel(e.ctx)
	stopped := make(chan error, 1)
	go func() { stopped <- d1.Run(runCtx) }()
	select {
	case <-recv.blocked:
	case <-time.After(10 * time.Second):
		t.Fatal("in-flight attempt never reached the receiver")
	}
	stop()
	recv.release <- struct{}{}
	if err := <-stopped; err != nil {
		t.Fatal(err)
	}
	if r := e.deliveries(sub.ID); r[len(r)-1].ID != inflight.ID || r[len(r)-1].Status != "DELIVERED" {
		t.Fatalf("graceful shutdown stranded the attempt %+v", r[len(r)-1])
	}

	// Pause cancels pending deliveries and nothing is sent; events while
	// paused create no deliveries; a dispatcher never sends for a
	// subscription that became inactive after the claim was queued.
	before := len(recv.requests())
	pending := func() deliveryRow { e.obligation(13); e.settle(); r := e.deliveries(sub.ID); return r[len(r)-1] }()
	sub = opsMove(c, c.owner, whPath(ic), sub, businesshttp.OpsRecordTransition{Action: "PAUSE"}, 200)
	count := len(e.deliveries(sub.ID))
	e.obligation(15)
	e.settle()
	e.runOnce(d1)
	if r := e.deliveries(sub.ID); len(r) != count || r[len(r)-1].ID != pending.ID || r[len(r)-1].Status != "CANCELLED" || len(recv.requests()) != before {
		t.Fatalf("paused subscription %+v", r[len(r)-1])
	}
	sub = opsMove(c, c.owner, whPath(ic), sub, businesshttp.OpsRecordTransition{Action: "RESUME"}, 200)
	raced := func() deliveryRow { e.obligation(17); e.settle(); r := e.deliveries(sub.ID); return r[len(r)-1] }()
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE webhook_subscriptions SET state='PAUSED',version=version+1 WHERE id=$1`, sub.ID); err != nil {
		t.Fatal(err)
	}
	e.runOnce(d1)
	if r := e.deliveries(sub.ID); r[len(r)-1].ID != raced.ID || r[len(r)-1].Status != "CANCELLED" || r[len(r)-1].Class != webhooks.ClassSubscriptionClosed || len(recv.requests()) != before {
		t.Fatalf("inactive subscription sent %+v", r[len(r)-1])
	}
	if _, err := c.db.Pool.Exec(e.ctx, `UPDATE webhook_subscriptions SET state='ACTIVE',version=version+1 WHERE id=$1`, sub.ID); err != nil {
		t.Fatal(err)
	}
	current := commercialData[businesshttp.OpsRecordDetail](t, c.must(c.owner, "GET", whPath(ic)+"/"+sub.ID.String(), nil, 200))
	revokable := func() deliveryRow { e.obligation(19); e.settle(); r := e.deliveries(sub.ID); return r[len(r)-1] }()
	opsMove(c, c.owner, whPath(ic), current.Record, businesshttp.OpsRecordTransition{Action: "REVOKE"}, 200)
	e.runOnce(d1)
	if r := e.deliveries(sub.ID); r[len(r)-1].ID != revokable.ID || r[len(r)-1].Status != "CANCELLED" || len(recv.requests()) != before {
		t.Fatalf("revoked subscription %+v", r[len(r)-1])
	}
}

// The operator runtime-grants script keeps attempt and replay evidence
// append-only and deliveries undeletable for the runtime role.
func TestPartnerWebhookRuntimeGrantsKeepEvidenceImmutable(t *testing.T) {
	db := testkit.NewDatabase(t, migrations.FS)
	role := "bo_webhook_" + strings.ReplaceAll(ids.New().String(), "-", "")
	if _, err := db.Pool.Exec(t.Context(), `CREATE ROLE `+role+` NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Pool.Exec(context.Background(), `DROP OWNED BY `+role)
		_, _ = db.Pool.Exec(context.Background(), `DROP ROLE `+role)
	})
	_, file, _, _ := runtime.Caller(0)
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../scripts/database/business-operations-runtime-grants.sql"))
	if err != nil {
		t.Fatal(err)
	}
	var name string
	if err = db.Pool.QueryRow(t.Context(), `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	lines := []string{}
	for _, line := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(string(raw), "cf_business_runtime", role), "business_operations_db", name), "\n") {
		if !strings.HasPrefix(line, "\\") {
			lines = append(lines, line)
		}
	}
	if _, err = db.Pool.Exec(t.Context(), strings.Join(lines, "\n")); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string][5]bool{
		"partner_webhook_delivery_attempts": {true, true, false, false, false},
		"partner_webhook_replays":           {true, true, false, false, false},
		"partner_webhook_deliveries":        {true, true, true, false, false},
		"partner_webhook_health":            {true, true, true, false, false},
	} {
		var got [5]bool
		if err = db.Pool.QueryRow(t.Context(), `SELECT has_table_privilege($1,$2,'SELECT'),has_table_privilege($1,$2,'INSERT'),has_table_privilege($1,$2,'UPDATE'),has_table_privilege($1,$2,'DELETE'),has_table_privilege($1,$2,'TRUNCATE')`, role, table).Scan(&got[0], &got[1], &got[2], &got[3], &got[4]); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("runtime privileges on %s: %v want %v", table, got, want)
		}
	}
}
