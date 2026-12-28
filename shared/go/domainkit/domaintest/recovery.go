package domaintest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/jwt"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Recovery drives account recovery of the service under test with recording
// doubles of Media and Verification.
type Recovery struct {
	*Kit
	T            *testing.T
	Service      *domainkit.Recovery
	Media        *FakeBusiness
	Verification *FakeBusiness
	Codes        *Codes
	call         func(path string, body any) Response

	mu sync.Mutex
	// Decision is what verification-service answers for every case.
	decision, mediaStatus string
	cases                 map[string]ids.ID
	subjects              map[string]string
	owners                map[string]any
	ahead                 time.Duration
}

// NewRecovery connects the doubles to the service under test.
func NewRecovery(k *Kit) *Recovery {
	r := NewRecoveryOf(k.T, k.RT.Recovery, k.RT.Cfg.Service, testkit.SigningKey(k.T, string(k.RT.Cfg.Service)+"-test"), k.Codes, func(path string, body any) Response {
		return k.Actor(ids.Nil, http.MethodPost, path, "", body)
	})
	r.Kit = k
	return r
}

// NewRecoveryOf connects the doubles to s, which signs as self with key; call
// posts to a path of the service.
func NewRecoveryOf(t *testing.T, s *domainkit.Recovery, self platform.Service, key jwt.SigningKey, codes *Codes, call func(path string, body any) Response) *Recovery {
	t.Helper()
	r := &Recovery{T: t, Service: s, Codes: codes, call: call, decision: "MANUAL_REVIEW", mediaStatus: "READY", cases: map[string]ids.ID{}, subjects: map[string]string{}, owners: map[string]any{}}
	registry := serviceauth.NewRegistry()
	if err := registry.Add(self, key.KID, key.PublicKey()); err != nil {
		t.Fatal(err)
	}
	signer, err := serviceauth.NewSigner(serviceauth.SignerConfig{Service: self, Key: key})
	if err != nil {
		t.Fatal(err)
	}
	connect := func(peer platform.Service, reply func(Call) (int, any)) (*FakeBusiness, *httpx.Client) {
		f := &FakeBusiness{t: t, verifier: verifierFor(t, registry, peer), Reply: reply}
		f.server = httptest.NewServer(f)
		t.Cleanup(f.server.Close)
		c, err := httpx.NewClient(httpx.ClientConfig{BaseURL: f.server.URL, Audience: string(peer), Tokens: signer, Timeout: 5 * time.Second, MaxAttempts: 1})
		if err != nil {
			t.Fatal(err)
		}
		return f, c
	}
	r.Media, s.Media = connect(platform.MediaDocumentService, r.media)
	r.Verification, s.Verification = connect(platform.VerificationService, r.verification)
	s.Codes = codes
	s.Now = func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return time.Now().UTC().Add(r.ahead) }
	return r
}

// Set changes the decision and the state of files.
func (r *Recovery) Set(decision, media string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.decision, r.mediaStatus = decision, media
}

// Later moves the clock of the recovery on.
func (r *Recovery) Later(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ahead += d
}

func (r *Recovery) media(c Call) (int, any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.Method == http.MethodPost && strings.HasSuffix(c.Path, "/uploads") {
		id := ids.New().String()
		r.owners[id] = c.Body["owner"]
		return 201, map[string]any{"media": map[string]any{"media_id": id}, "upload": map[string]any{"url": "https://files.example/" + id}}
	}
	parts := strings.Split(c.Path, "/")
	id := parts[4]
	owner, ok := r.owners[id].(map[string]any)
	if !ok {
		return 404, nil
	}
	return 200, map[string]any{"media_id": id, "owner_domain": owner["owner_domain"], "owner_type": owner["owner_type"], "owner_id": owner["owner_id"], "status": r.mediaStatus}
}

func (r *Recovery) verification(c Call) (int, any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if strings.HasSuffix(c.Path, "/verifications") {
		subject := c.Body["subject"].(map[string]any)["subject_id"].(string)
		if other, open := r.subjects[subject]; open && other != c.Key {
			return 409, map[string]any{"code": "VERIFICATION_ALREADY_OPEN", "message": "open"}
		}
		if r.cases[c.Key].IsZero() {
			r.cases[c.Key] = ids.New()
		}
		r.subjects[subject] = c.Key
		return 201, map[string]any{"verification_id": r.cases[c.Key], "status": "DRAFT"}
	}
	status := r.decision
	switch {
	case strings.HasSuffix(c.Path, "/submit"):
		status = "SUBMITTED"
	case strings.HasSuffix(c.Path, "/process"):
		status = "PROCESSING"
	case strings.HasSuffix(c.Path, "/evidence"):
		status = "DRAFT"
	default:
		// The case is a draft until it was submitted.
		submitted := false
		for _, call := range r.Verification.calls {
			submitted = submitted || call.Path == c.Path+"/submit"
		}
		if !submitted {
			status = "DRAFT"
		}
	}
	return 200, map[string]any{"verification_id": strings.Split(c.Path, "/")[4], "status": status}
}

// Sweep is one run of the worker, after d has passed.
func (r *Recovery) Sweep(d time.Duration) {
	r.T.Helper()
	r.Later(d)
	if err := r.Service.Sweep(context.Background()); err != nil {
		r.T.Fatal(err)
	}
}

func contact(address string) map[string]any {
	if strings.HasPrefix(address, "+") {
		return map[string]any{"phone": address}
	}
	return map[string]any{"email": address}
}

func (r *Recovery) post(path string, status int, body map[string]any) Response {
	r.T.Helper()
	res := r.call(path, body)
	if res.Status != status {
		r.T.Fatalf("%s %d %s", path, res.Status, res.Raw)
	}
	return res
}

func (r *Recovery) latest(address string) string {
	sent := r.Codes.Sent(address)
	for i := len(sent) - 1; i >= 0; i-- {
		if code := sent[i].Variables["code"]; code != "" {
			return code
		}
	}
	return ""
}

// Open asks for a recovery of lost through next and proves next.
func (r *Recovery) Open(lost, next string) (token string) {
	r.T.Helper()
	challenge := r.post(domainkit.RecoveryPath, 202, map[string]any{"account": contact(lost), "contact": contact(next)}).Data()["challenge_id"]
	r.Service.Drain()
	return r.post(domainkit.RecoveryVerifyPath, 200, map[string]any{"challenge_id": challenge, "code": r.latest(next)}).Data()["recovery_token"].(string)
}

// Evidence uploads both files.
func (r *Recovery) Evidence(token string) {
	r.T.Helper()
	for _, kind := range []string{"IDENTITY_DOCUMENT", "PHOTO_WITH_DOCUMENT"} {
		res := r.post(domainkit.RecoveryEvidencePath, 201, map[string]any{"recovery_token": token, "evidence_type": kind, "filename": "id.pdf", "mime_type": "application/pdf", "size_bytes": 1000, "checksum_sha256": security.SHA256Hex([]byte(kind))})
		r.post(domainkit.RecoveryUploadedPath, 204, map[string]any{"recovery_token": token, "media_id": res.Data()["media_id"]})
	}
}

// Submit hands everything in.
func (r *Recovery) Submit(token string) {
	r.T.Helper()
	r.Evidence(token)
	r.post(domainkit.RecoverySubmitPath, 202, map[string]any{"recovery_token": token, "full_name": "Ada Person"})
	r.Service.Drain()
}

// Status is what the applicant is told.
func (r *Recovery) Status(token string) string {
	r.T.Helper()
	s, _ := r.post(domainkit.RecoveryStatusPath, 200, map[string]any{"recovery_token": token}).Data()["status"].(string)
	return s
}

// CancelCode is the newest code to stop a recovery that went to address.
func (r *Recovery) CancelCode(address string) string {
	r.Service.Drain()
	sent := r.Codes.Sent(address)
	for i := len(sent) - 1; i >= 0; i-- {
		if _, code, ok := strings.Cut(sent[i].Variables["event"], "with the code "); ok {
			return code
		}
	}
	return ""
}

// Complete takes a recovery from the first request to the end.
func (r *Recovery) Complete(lost, next string) {
	r.T.Helper()
	r.Set("MANUAL_REVIEW", "READY")
	token := r.Open(lost, next)
	r.Submit(token)
	if s := r.Status(token); s != "IN_REVIEW" {
		r.T.Fatalf("submitted: %s", s)
	}
	if r.CancelCode(lost) == "" {
		r.T.Fatal("the account's own contact was not told")
	}
	r.Sweep(0)
	r.Set("VERIFIED", "READY")
	r.Sweep(2 * time.Minute)
	if s := r.Status(token); s != "APPROVED" {
		r.T.Fatalf("decided: %s", s)
	}
	r.Sweep(time.Hour) // the waiting time has not passed
	if s := r.Status(token); s != "APPROVED" {
		r.T.Fatalf("completed too early: %s", s)
	}
	r.Sweep(domainkit.DefaultRecoveryWait)
	if s := r.Status(token); s != "COMPLETED" {
		r.T.Fatalf("after the waiting time: %s", s)
	}
}
