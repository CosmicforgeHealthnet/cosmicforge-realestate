package e2e

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

var plainPath = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`)

// underLoad has several customers read the same pages at once, through the
// gateway and every service behind it. What belongs to one person stays hers
// under load as well: the others ask for it too, and never get it. The figures
// are of this machine, which also runs every service and its databases.
func (s *shopper) underLoad(public, own []string) {
	p, t := s.p, s.p.t
	t.Helper()
	const customers, rounds = 20, 10
	tokens := make([]string, customers)
	for i := range tokens {
		tokens[i], _ = p.domainUser(platform.DomainMarketplace, fmt.Sprintf("load%02d@many.cross", i))
	}
	client := &http.Client{Timeout: 60 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: customers}}
	defer client.CloseIdleConnections()
	ask := func(token, path string) (int, error) {
		r, err := http.NewRequestWithContext(t.Context(), "GET", p.gateway+"/api/v1/marketplace"+path, nil)
		if err != nil {
			return 0, err
		}
		r.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(r)
		if err != nil {
			return 0, err
		}
		defer res.Body.Close()
		_, err = io.Copy(io.Discard, res.Body)
		return res.StatusCode, err
	}
	run := func(path string, token func(int) string, allowed ...int) {
		var mu sync.Mutex
		var wg sync.WaitGroup
		var took []time.Duration
		answers := map[string]int{}
		began := time.Now()
		for c := range customers {
			wg.Go(func() {
				for range rounds {
					start := time.Now()
					status, err := ask(token(c), path)
					d := time.Since(start)
					mu.Lock()
					took = append(took, d)
					if err != nil || !slices.Contains(allowed, status) {
						answers[fmt.Sprint(status, err)]++
					}
					mu.Unlock()
				}
			})
		}
		wg.Wait()
		slices.Sort(took)
		wrong := 0
		for _, n := range answers {
			wrong += n
		}
		at := func(q int) time.Duration { return took[(len(took)-1)*q/100].Round(time.Millisecond) }
		t.Logf("LOAD gateway %s: %d customers at once, %d requests, %d errors, %.0f a second, p50 %s, p95 %s, p99 %s, expected %v", plainPath.ReplaceAllString(path, "{}"), customers, len(took), wrong, float64(len(took))/time.Since(began).Seconds(), at(50), at(95), at(99), allowed)
		if wrong > 0 || at(95) > 10*time.Second {
			t.Errorf("%s under load: p95 %s, unexpected answers %v", path, at(95), answers)
		}
	}
	for _, path := range public {
		run(path, func(c int) string { return tokens[c] }, 200)
	}
	for _, path := range own {
		run(path, func(int) string { return s.token }, 200)
		run(path, func(c int) string { return tokens[c] }, 403, 404)
	}
}
