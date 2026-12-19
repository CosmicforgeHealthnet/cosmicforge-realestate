package integration

import (
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
)

// Record end-to-end handler latency, including lock waits. Fixtures are
// prepared first and every request waits at the same barrier.
func concurrentRequests(t *testing.T, scope string, n int, fn func(int) domaintest.Response) []domaintest.Response {
	t.Helper()
	var ready, done sync.WaitGroup
	ready.Add(n)
	done.Add(n)
	start := make(chan struct{})
	samples := make([]time.Duration, n)
	results := make([]domaintest.Response, n)
	for i := range n {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			begin := time.Now()
			results[i] = fn(i)
			samples[i] = time.Since(begin)
		}()
	}
	ready.Wait()
	begin := time.Now()
	close(start)
	done.Wait()
	elapsed := time.Since(begin)
	if n > 1 {
		slices.Sort(samples)
		codes := map[int]int{}
		for _, r := range results {
			codes[r.Status]++
		}
		t.Logf("contention=%s requests=%d outcomes=%v elapsed=%s requests_per_second=%.2f p50=%s p95=%s max=%s os=%s arch=%s cpus=%d gomaxprocs=%d", scope, n, codes, elapsed, float64(n)/elapsed.Seconds(), samples[(n-1)/2], samples[(95*n+99)/100-1], samples[n-1], runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.GOMAXPROCS(0))
	}
	return results
}
