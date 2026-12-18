package e2e

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Keep the register and online stock independent of this serialized batch.
func exerciseWarehouseControl(t *testing.T, p *crossEnv, owner, counter, workspace, depot, sku string) {
	t.Helper()
	const vendor = providerPrefix + "/vendor"
	post := func(path string, data any, want int) map[string]any {
		t.Helper()
		return providerRoute(t, p, owner, "POST", vendor+path, data, want)
	}
	second := post("/warehouses", map[string]string{"workspace_id": workspace, "name": "Receiving depot", "region": "NG-LA", "address": "Second private site"}, 201)["id"].(string)
	closeBranch := func(want int) {
		t.Helper()
		post("/warehouses/"+second+"/close", map[string]any{"version": 1, "reason": "Transfer audit complete"}, want)
	}
	receipt := map[string]any{"warehouse_id": depot, "sku_id": sku, "qty": "1", "unit": "BAG", "batch": "SEALED", "serial": "CF-SEALED-1", "owner_ref": "VENDOR", "unit_cost_minor": 740000, "cost_currency": "NGN"}
	lot := post("/inventory/receive", receipt, 201)["lot_id"].(string)
	receipt["warehouse_id"] = second
	post("/inventory/receive", receipt, 409)
	hold := raceSingleBag(t, p, owner, lot)
	transfer := post("/transfers", map[string]any{"lot_id": lot, "destination_id": second, "unit": "BAG", "qty": "1"}, 201)["id"].(string)
	path := "/transfers/" + transfer
	closeBranch(409)
	post(path+"/dispatch", map[string]int{"version": 1}, 409)
	for range 2 {
		post("/reservations/"+hold+"/release", nil, 200)
	}
	post(path+"/dispatch", map[string]int{"version": 1}, 200)
	closeBranch(409)
	check := func(id, amount string) {
		t.Helper()
		data := providerRoute(t, p, owner, "GET", vendor+"/inventory/"+id+"/reconciliation", nil, 200)
		if data["balanced"] != true || data["on_hand"] != amount {
			t.Fatal("unbalanced stock", data)
		}
	}
	check(lot, "0.000000")
	received := map[string]any{"version": 2, "destination_id": depot, "qty": "0", "reason": "Seal broken and unit missing"}
	post(path+"/receive", received, 400)
	received["destination_id"] = second
	if post(path+"/receive", received, 200)["state"] != "DISCREPANCY" {
		t.Fatal("missing transfer exception")
	}
	post(path+"/receive", received, 409)
	closeBranch(409)
	post(path+"/resolve", map[string]any{"version": 3, "reason": "Verified missing seal on arrival"}, 200)
	closeBranch(200)
	delete(receipt, "serial")
	receipt["batch"] = "COUNTED"
	post("/inventory/receive", receipt, 422)
	receipt["warehouse_id"] = depot
	counted := post("/inventory/receive", receipt, 201)["lot_id"].(string)
	blind := providerRoute(t, p, counter, "GET", vendor+"/inventory/counting-lots", nil, 200)
	found := false
	for _, raw := range blind["items"].([]any) {
		row := raw.(map[string]any)
		if row["warehouse_id"] != depot || row["on_hand"] != nil || row["unit_cost_minor"] != nil {
			t.Fatal("unscoped count")
		}
		found = found || row["lot_id"] == counted
	}
	if !found {
		t.Fatal("assigned batch missing")
	}
	count := map[string]any{"lot_id": counted, "version": 1, "unit": "BAG", "qty": "0", "reason": "Torn packing and lost contents"}
	approval := map[string]any{"count_id": providerRoute(t, p, counter, "POST", vendor+"/inventory/counts", count, 201)["id"], "decision": "APPROVE", "reason": "Supervisor confirmed wastage"}
	providerRoute(t, p, counter, "POST", vendor+"/inventory/adjust", approval, 403)
	post("/inventory/adjust", approval, 200)
	post("/inventory/adjust", approval, 409)
	check(counted, "0.000000")
	receipt["owner_ref"], receipt["custody_ref"] = "CONSIGNMENT", ids.New()
	delete(receipt, "unit_cost_minor")
	delete(receipt, "cost_currency")
	external := post("/inventory/receive", receipt, 201)["lot_id"]
	post("/inventory/reserve", map[string]any{"unit": "BAG", "lot_id": external, "qty": "1", "expires_at": time.Now().UTC().Add(time.Hour)}, 422)
	t.Log("J14/J15 checked reserved stock, serial custody, receiving discrepancy, closure and independent cycle count")
}

// Contend through the public gateway with 100 distinct command keys. Only
// INSUFFICIENT_STOCK counts as a correct conflict, never a throttle or replay.
func raceSingleBag(t *testing.T, p *crossEnv, token, lot string) string {
	t.Helper()
	const count = 100
	const path = providerPrefix + "/vendor/inventory/reserve"
	input := gatewayHold{path: path, body: map[string]any{"unit": "BAG", "lot_id": lot, "qty": "1", "expires_at": time.Now().UTC().Add(5 * time.Minute)}}
	batch := make([]gatewayHold, count)
	for i := range batch {
		batch[i] = input
	}
	return competeForHold(t, p, token, "gateway_stock", "INSUFFICIENT_STOCK", 201, batch)
}

type gatewayHold struct {
	path string
	body map[string]any
}

func competeForHold(t *testing.T, p *crossEnv, token, label, conflict string, success int, batch []gatewayHold) string {
	t.Helper()
	count := len(batch)
	type result struct {
		elapsed  time.Duration
		code     int
		conflict bool
		held     string
		err      error
	}
	results := make([]result, count)
	var ready, finished sync.WaitGroup
	ready.Add(count)
	finished.Add(count)
	begin := make(chan struct{})
	for i, command := range batch {
		body, err := json.Marshal(command.body)
		if err != nil {
			t.Fatal(err)
		}

		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, p.gateway+command.path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", ids.New().String())
		go func(r *result) {
			defer finished.Done()
			ready.Done()
			<-begin
			start := time.Now()
			defer func() { r.elapsed = time.Since(start) }()
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				r.err = err
				return
			}
			defer res.Body.Close()
			r.code = res.StatusCode
			raw, err := io.ReadAll(io.LimitReader(res.Body, 65536))
			if err != nil {
				r.err = err
				return
			}
			var reply struct {
				Data  struct{ ID, State string }
				Error struct{ Code string }
			}
			if r.err = json.Unmarshal(raw, &reply); r.err != nil {
				return
			}
			if r.code == success && reply.Data.State == "HELD" {
				r.held = reply.Data.ID
			}
			r.conflict = r.code == 409 && reply.Error.Code == conflict
		}(&results[i])
	}
	ready.Wait()
	start := time.Now()
	close(begin)
	finished.Wait()
	elapsed := time.Since(start)
	var times []time.Duration
	var winner string
	outcomes := map[int]int{}
	var failures, conflicts int
	for _, r := range results {
		times = append(times, r.elapsed)
		outcomes[r.code]++
		switch {
		case r.err != nil:
			failures++
		case r.conflict:
			conflicts++
		case r.held != "":
			winner = r.held
		default:
			failures++
		}
	}
	slices.Sort(times)
	t.Logf("contention=%s requests=%d outcomes=%v elapsed=%s requests_per_second=%.2f p50=%s p95=%s max=%s os=%s arch=%s cpus=%d gomaxprocs=%d", label, count, outcomes, elapsed, float64(count)/elapsed.Seconds(), times[(count-1)/2], times[(95*count-1)/100], times[count-1], runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), runtime.GOMAXPROCS(0))
	if failures != 0 || winner == "" || conflicts != count-1 {
		t.Fatalf("expected one hold and %d %s conflicts, got %d matching conflicts and %d failures", count-1, conflict, conflicts, failures)
	}
	return winner
}
