package domaintest

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

// With CF_CALL_LOG naming a file, every call of a public operation that a test
// makes is written there: the method, the path without its identifiers, the
// status and the test. scripts/closure/exercised.py reads it.
func init() {
	name := os.Getenv("CF_CALL_LOG")
	if name == "" {
		return
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		panic(err)
	}
	http.DefaultTransport = &callLog{next: http.DefaultTransport, file: file}
}

type callLog struct {
	next http.RoundTripper
	mu   sync.Mutex
	file *os.File
}

var identifier = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F-]{27}`)

func (c *callLog) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := c.next.RoundTrip(r)
	if err != nil || !strings.HasPrefix(r.URL.Path, "/api/v1/") {
		return res, err
	}
	test, stack := "-", make([]uintptr, 40)
	frames := runtime.CallersFrames(stack[:runtime.Callers(2, stack)])
	for more := true; more; {
		var f runtime.Frame
		f, more = frames.Next()
		if at := strings.Index(f.Function, ".Test"); at > 0 {
			test, _, _ = strings.Cut(f.Function[at+1:], ".")
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	fmt.Fprintln(c.file, r.Method, identifier.ReplaceAllString(r.URL.Path, "{}"), res.StatusCode, test)
	return res, err
}
