package apidoc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	ohttp "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/schema"
	"gopkg.in/yaml.v3"
)

// Check every added route against its own contract before comparing the
// remaining generated operations, examples and schemas with the frozen files.
func checkProjectPaymentContract(t *testing.T, root string, files map[string][]byte, collectionBytes []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "contracts/schemas/property-operations-project-payment.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Operations []string `json:"x-owner-operations"`
	}
	if json.Unmarshal(raw, &spec) != nil || !reflect.DeepEqual(spec.Operations, []string{
		"GET /api/v1/owner/project-authorizations/{id}/payments/payables",
		"POST /api/v1/owner/project-authorizations/{id}/payments/preview",
		"POST /api/v1/owner/project-authorizations/{id}/payments/authorize",
		"GET /api/v1/owner/project-authorizations/{id}/payments/{charge}",
		"POST /api/v1/owner/project-authorizations/{id}/payments/{charge}/checkout",
		"POST /api/v1/owner/project-authorizations/{id}/payments/{charge}/allocate",
		"POST /api/v1/owner/project-authorizations/{id}/payments/{charge}/external",
		"POST /api/v1/owner/project-authorizations/{id}/payments/{charge}/release",
		"GET /api/v1/owner/project-authorizations/{id}/payments/{charge}/refunds/{refund}",
		"GET /internal/v1/owner/project-authorizations/{id}/charges/{charge}",
	}) {
		t.Fatal("Owner project payment contract drift")
	}
	remaining := map[string]bool{}
	for _, op := range spec.Operations {
		remaining[op] = true
	}
	vars := map[string]bool{}
	folders := map[string][]json.RawMessage{}
	for _, surface := range []string{PublicSpec, InternalSpec} {
		original, err := os.ReadFile(filepath.Join(root, surface))
		if err != nil {
			t.Fatal(err)
		}
		read := func(src []byte) (map[string]any, map[string]any) {
			var doc map[string]any
			if err := yaml.Unmarshal(src, &doc); err != nil {
				t.Fatal(err)
			}
			return doc, doc["components"].(map[string]any)["schemas"].(map[string]any)
		}
		before, base := read(original)
		after, updated := read(files[surface])
		paths := after["paths"].(map[string]any)
		components := schema.Components{}
		for _, rt := range ohttp.DomainRoutes() {
			if (surface == InternalSpec) != (rt.Audience == ohttp.Service) {
				continue
			}
			op := rt.Method + " " + rt.FullPath()
			if !remaining[op] {
				continue
			}
			delete(remaining, op)
			if rt.Method == "POST" && !rt.StepUp {
				t.Fatal("step-up missing", op)
			}
			methods := paths[rt.FullPath()].(map[string]any)
			if len(methods) != 1 || methods[strings.ToLower(rt.Method)] == nil || before["paths"].(map[string]any)[rt.FullPath()] != nil {
				t.Fatal("candidate path collision", op)
			}
			delete(paths, rt.FullPath())
			operation(rt, components)
			b, err := rawJSON(postmanItem(rt, vars))
			if err != nil {
				t.Fatal(err)
			}
			folders[rt.Tag] = append(folders[rt.Tag], b)
		}
		for name := range components {
			if _, exists := base[name]; !exists {
				delete(updated, name)
			}
		}
		if surface == PublicSpec {
			if !reflect.DeepEqual(before, after) {
				t.Fatal("Owner public operations outside project payments changed")
			}
		} else {
			normalized, err := yaml.Marshal(after)
			if err != nil {
				t.Fatal(err)
			}
			checkPersonalBookingContract(t, root, original, normalized)
		}
	}
	if len(remaining) != 0 {
		t.Fatal("missing Owner project payment operations", remaining)
	}
	// The existing collection may grow only by the two payment folders and
	// previously unseen variables referenced by these exact examples.
	var want collection
	if err := json.Unmarshal(collectionBytes, &want); err != nil {
		t.Fatal(err)
	}
	for i, item := range want.Item {
		var top folder
		if err := json.Unmarshal(item, &top); err != nil || top.Name != OwnerFolder {
			continue
		}
		for _, tag := range []string{"Project payments", "_Project payments"} {
			b, err := rawJSON(folder{Name: tag, Description: marker, Item: folders[tag]})
			if err != nil || len(folders[tag]) == 0 {
				t.Fatal("missing project examples", tag)
			}
			top.Item = append(top.Item, b)
		}
		want.Item[i], err = rawJSON(top)
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range want.Variable {
		delete(vars, v.Key)
	}
	var names []string
	for name := range vars {
		names = append(names, name)
	}
	sortStrings(names)
	for _, name := range names {
		want.Variable = append(want.Variable, variable{Key: name, Type: "string"})
	}
	var expected bytes.Buffer
	encoder := json.NewEncoder(&expected)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(want); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(expected.Bytes(), files[Collection]) {
		t.Fatal("Owner handoff changed outside project payments")
	}
}
