package vitals_test

import (
	"context"
	"testing"
	"testing/fstest"
	"time"

	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"
)

// A database that cannot be read is reported as such, never as zeros, and
// recent rows are found through their time-ordered IDs.
func TestVitalSigns(t *testing.T) {
	db := testkit.NewDatabase(t, fstest.MapFS{"00001_jobs.sql": {Data: []byte("-- +goose Up\nCREATE TABLE jobs(id uuid PRIMARY KEY);\n-- +goose Down\nDROP TABLE jobs;\n")}})
	reader := sdkmetric.NewManualReader()
	old := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(old) })
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO jobs VALUES($1),('00000000-0001-7000-8000-000000000000')`, ids.New()); err != nil {
		t.Fatal(err)
	}
	good := vitals.Source{Database: "good", Pool: db.Pool, Measures: []vitals.Measure{`SELECT 'work','jobs_1h','ANY',count(*)::float8 FROM jobs WHERE id>':hour'::uuid`}}
	bad := vitals.Source{Database: "bad", Pool: db.Pool, Measures: []vitals.Measure{`SELECT 'work','jobs_1h','ANY',count(*)::float8 FROM missing`}}
	quiet := vitals.Source{Database: "quiet", Pool: db.Pool, ConnectionsOnly: true}
	reg, err := vitals.Register(good, bad, quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reg.Unregister() }()
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &data); err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			for _, p := range m.Data.(metricdata.Gauge[float64]).DataPoints {
				key := m.Name
				for _, a := range p.Attributes.ToSlice() {
					key += " " + a.Value.AsString()
				}
				got[key] = p.Value
			}
		}
	}
	if got["cf_observation good work jobs_1h ANY"] != 1 || got["cf_observation_available good"] != 1 {
		t.Fatalf("readings: %v", got)
	}
	if v, ok := got["cf_observation_available bad"]; !ok || v != 0 {
		t.Fatalf("a failed read is hidden: %v", got)
	}
	for key := range got {
		if key == "cf_observation bad work jobs_1h ANY" || key == "cf_observation_available quiet" {
			t.Fatalf("unexpected %s", key)
		}
	}
	if got["cf_database_pool_connections quiet MAXIMUM"] == 0 || got["cf_process_memory_bytes"] == 0 || got["cf_process_goroutines"] == 0 || got["cf_process_start_time_seconds"] == 0 {
		t.Fatalf("process: %v", got)
	}
	if _, err := vitals.Register(vitals.Source{Database: "none"}); err == nil {
		t.Fatal("a source without a pool was accepted")
	}
}
