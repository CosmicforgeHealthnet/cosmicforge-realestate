package integration

import (
	"encoding/json"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
	"os"
	"path/filepath"
	"testing"
)

func pmsAutomationContract(t *testing.T, schema string, body []byte) {
	t.Helper()
	root, e := os.ReadFile(filepath.Join("../../../../../..", "contracts/public/openapi/business-operations.yaml"))
	if e != nil {
		t.Fatal(e)
	}
	var source map[string]json.RawMessage
	if e = json.Unmarshal(root, &source); e != nil {
		t.Fatal(e)
	}
	raw, e := json.Marshal(map[string]any{"$ref": "#/components/schemas/" + schema, "components": source["components"]})
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "response.schema.json")
	if e = os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if e = json.Unmarshal(body, &envelope); e != nil {
		t.Fatal(e)
	}
	testkit.ValidateJSONSchema(t, path, envelope.Data)
}
