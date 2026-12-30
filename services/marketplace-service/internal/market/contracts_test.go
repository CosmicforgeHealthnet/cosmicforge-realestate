package market

import (
	"bytes"
	"os"
	"testing"
)

// The committed route list is what the contracts are rendered from.
func TestInventoryIsCurrent(t *testing.T) {
	want, err := Inventory()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../../../contracts/registry/marketplace.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("contracts/registry/marketplace.json is not current; run go run ./cmd/contracts in services/marketplace-service")
	}
	seen := map[string]bool{}
	for _, r := range (&Service{}).Routes() {
		if seen[r.Method+r.Path] || r.Summary == "" || r.Handler == nil {
			t.Errorf("%s %s is declared twice or incomplete", r.Method, r.Path)
		}
		seen[r.Method+r.Path] = true
	}
}
