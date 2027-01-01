package domaintest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// With CF_CALL_LOG naming a file, every call of a public operation that a test
// makes is written there as one line of JSON: where it went, what was sent and
// what came back. scripts/closure/exercised.py reads it and holds each answer
// against the published contract.
func init() {
	name := os.Getenv("CF_CALL_LOG")
	if name == "" {
		return
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	calls = &callLog{next: http.DefaultTransport, out: file, gateways: map[string]bool{}, kept: map[string]int{}}
	http.DefaultTransport = calls
}

var calls *callLog

// ThroughGateway tells the call log which address is a real API gateway. Calls
// to other addresses are recorded as calls of the service alone.
func ThroughGateway(address string) {
	u, err := url.Parse(address)
	if calls == nil || err != nil {
		return
	}
	calls.mu.Lock()
	defer calls.mu.Unlock()
	calls.gateways[u.Host] = true
}

type callLog struct {
	next     http.RoundTripper
	mu       sync.Mutex
	out      io.Writer
	gateways map[string]bool
	kept     map[string]int
}

// A call as it is written.
type callLine struct {
	Layer    string          `json:"layer"` // gateway or service
	Test     string          `json:"test"`
	Method   string          `json:"method"`
	Path     string          `json:"path"` // identifiers replaced by {}
	Query    []string        `json:"query,omitempty"`
	Status   int             `json:"status"`
	Signed   bool            `json:"signed"`
	Key      bool            `json:"key"`
	Type     string          `json:"type,omitempty"`
	Request  json.RawMessage `json:"request,omitempty"`
	Response json.RawMessage `json:"response,omitempty"`
}

var identifier = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}`)

// A load test repeats one call many times. Its shape is known after a few.
const keptBodies, largestBody = 12, 1 << 20

func (c *callLog) RoundTrip(r *http.Request) (*http.Response, error) {
	if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return c.next.RoundTrip(r)
	}
	line := callLine{Layer: "service", Test: runningTest(), Method: r.Method, Path: identifier.ReplaceAllString(r.URL.Path, "{}"), Key: r.Header.Get("Idempotency-Key") != ""}
	for name := range r.Header {
		line.Signed = line.Signed || strings.HasSuffix(name, "Authorization")
	}
	for name := range r.URL.Query() {
		line.Query = append(line.Query, name)
	}
	if r.GetBody != nil {
		if body, err := r.GetBody(); err == nil {
			raw, _ := io.ReadAll(io.LimitReader(body, largestBody))
			line.Request = withoutSecrets(raw)
		}
	}
	res, err := c.next.RoundTrip(r)
	if err != nil {
		return res, err
	}
	line.Status = res.StatusCode
	line.Type, _, _ = strings.Cut(res.Header.Get("Content-Type"), ";")
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gateways[r.URL.Host] {
		line.Layer = "gateway"
	}
	shape := line.Layer + line.Test + line.Method + line.Path + http.StatusText(line.Status)
	if c.kept[shape]++; c.kept[shape] > keptBodies {
		return res, nil
	}
	if line.Type == "application/json" {
		raw, err := io.ReadAll(res.Body)
		_ = res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(raw))
		if err != nil {
			return nil, err
		}
		if len(raw) < largestBody {
			line.Response = withoutSecrets(raw)
		}
	}
	if err = json.NewEncoder(c.out).Encode(line); err != nil {
		panic(err)
	}
	return res, nil
}

func runningTest() string {
	stack := make([]uintptr, 64)
	frames := runtime.CallersFrames(stack[:runtime.Callers(3, stack)])
	test := "-"
	for more := true; more; {
		var f runtime.Frame
		f, more = frames.Next()
		if at := strings.Index(f.Function, ".Test"); at > 0 {
			test, _, _ = strings.Cut(f.Function[at+1:], ".")
		}
	}
	return test
}

var secret = regexp.MustCompile(`(?i)(token|secret|password|^code$|_code$|^url$|_url$)`)

// withoutSecrets keeps the shape of a body. Sign-in codes, tokens and signed
// links are of this test only, and still do not belong in a file.
func withoutSecrets(raw []byte) json.RawMessage {
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if d.Decode(&v) != nil {
		return nil
	}
	var clean func(name string, v any) any
	clean = func(name string, v any) any {
		switch x := v.(type) {
		case map[string]any:
			for k := range x {
				if name != "error" { // its code says why, and is no secret
					x[k] = clean(k, x[k])
				}
			}
		case []any:
			for i := range x {
				x[i] = clean(name, x[i])
			}
		case string:
			if x != "" && secret.MatchString(name) {
				return "REMOVED"
			}
		}
		return v
	}
	out, err := json.Marshal(clean("", v))
	if err != nil {
		return nil
	}
	return out
}
