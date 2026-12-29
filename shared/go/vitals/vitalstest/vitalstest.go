// Package vitalstest proves that the measures of a service fit its schema.
package vitalstest

import (
	"context"
	"io/fs"
	"testing"

	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals"
)

// Check reads measures from a new database of the service. Each kind is read once,
// and an empty service has no kind above its rule's limit by itself.
func Check(t *testing.T, migrations fs.FS, measures []vitals.Measure) {
	t.Helper()
	db := testkit.NewDatabase(t, migrations)
	seen, err := vitals.Snapshot(context.Background(), vitals.Source{Database: "test", Pool: db.Pool, Measures: measures})
	if err != nil {
		t.Fatal(err)
	}
	once := map[string]bool{}
	for _, v := range seen {
		key := v.Family + "/" + v.Kind + "/" + v.State
		if once[key] {
			t.Errorf("%s is measured twice", key)
		}
		once[key] = true
		if v.Family != "database" && v.Value != 0 {
			t.Errorf("%s is %v in an empty service", key, v.Value)
		}
	}
	for _, key := range []string{"events/outbox_dead/DEAD", "events/outbox_oldest_seconds/PENDING", "database/server_connections_ratio/USED"} {
		if !once[key] {
			t.Errorf("%s is missing", key)
		}
	}
}
