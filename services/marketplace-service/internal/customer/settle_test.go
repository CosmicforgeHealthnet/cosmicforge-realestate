package customer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// An earlier refusal must not answer a later request; an earlier success must.
func TestEarlierRefusalIsJudgedAgain(t *testing.T) {
	type answer struct {
		status   int
		code     string
		replayed bool
	}
	for name, c := range map[string]struct {
		first answer
		asked int
		fails bool
	}{
		"success":           {answer{status: 200}, 1, false},
		"earlier success":   {answer{status: 200, replayed: true}, 1, false},
		"new refusal":       {answer{status: 409, code: "PACKAGE_CHANGED"}, 1, true},
		"earlier refusal":   {answer{status: 409, code: "PACKAGE_CHANGED", replayed: true}, 2, false},
		"another code":      {answer{status: 409, code: "IDEMPOTENCY_CONFLICT"}, 2, false},
		"still in progress": {answer{status: 409, code: "IDEMPOTENCY_IN_PROGRESS"}, 1, true},
		"fault":             {answer{status: 500, code: "INTERNAL_ERROR"}, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			var keys []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				keys = append(keys, r.Header.Get("Idempotency-Key"))
				a := answer{status: 200}
				if len(keys) == 1 {
					a = c.first
				}
				if a.replayed {
					w.Header().Set("Idempotent-Replayed", "true")
				}
				w.WriteHeader(a.status)
				if a.code != "" {
					_, _ = w.Write([]byte(`{"error":{"code":"` + a.code + `","message":"No."}}`))
					return
				}
				_, _ = w.Write([]byte(`{"data":{}}`))
			}))
			defer server.Close()
			client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: server.URL, Audience: string(platform.ArtisanService)})
			if err != nil {
				t.Fatal(err)
			}
			s := &svc{deps: Deps{Artisans: client}}
			ctx := requestcontext.WithIdempotencyKey(context.Background(), "the-customers-key")
			err = s.settle(ctx, httpx.Request{Method: "POST", Path: "/step", IdempotencyKey: "step-1"}, nil)
			if (err != nil) != c.fails || len(keys) != c.asked || keys[0] != "step-1" || len(slices.Compact(slices.Clone(keys))) != len(keys) {
				t.Fatal(err, keys)
			}
		})
	}
}
