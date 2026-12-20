package config

import (
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"testing"
)

func TestPinnedDatabaseAndSearchPath(t *testing.T) {
	for _, pair := range [][2]string{{"business_operations_db", Schema}, {"individual_owner_db", Schema}, {DatabaseName, "public"}, {DatabaseName, ""}, {DatabaseName, "po_personal"}, {DatabaseName, "po_business,public"}, {DatabaseName, "po_business,po_personal"}} {
		if pinned(pair[0], pair[1]) {
			t.Fatal("origin accepted", pair)
		}
	}
	if !pinned("property_operations_db", "po_business") {
		t.Fatal("exact Business namespace refused")
	}
}

func TestBusinessWorkerConfigurationIsScoped(t *testing.T) {
	if _, err := Load(nil, false); err == nil {
		t.Fatal("missing loader")
	}
	for _, settings := range []map[string]string{{}, {"NATS_URL": "nats://invalid.test", "NATS_SUBJECT_PREFIX": "mixed.>"}, {"NATS_URL": "nats://invalid.test", "OUTBOX_POLL_INTERVAL": "1ms"}} {
		if _, err := Load(sharedcfg.FromMap(settings), true); err == nil {
			t.Fatal("unsafe worker settings")
		}
	}
	cfg, err := Load(sharedcfg.FromMap(map[string]string{"APP_ENV": "test", "NATS_URL": "nats://invalid.test", "NATS_SUBJECT_PREFIX": "dedicated_test"}), true)
	if err != nil || cfg.SubjectPrefix != "dedicated_test" {
		t.Fatal(err)
	}
}
