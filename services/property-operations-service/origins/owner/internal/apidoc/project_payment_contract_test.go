package apidoc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	var passports struct {
		Operations []string `json:"x-owner-operations"`
	}
	if raw, err = os.ReadFile(filepath.Join(root, "contracts/schemas/property-operations-passport.schema.json")); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(raw, &passports) != nil || !reflect.DeepEqual(passports.Operations, []string{
		"GET /api/v1/owner/properties/{property_id}/passport",
		"GET /api/v1/owner/properties/{property_id}/passport/offers",
		"POST /api/v1/owner/properties/{property_id}/passport/components/{component_id}/decide",
		"GET /api/v1/owner/properties/{property_id}/passport/components/{component_id}/report",
		"GET /api/v1/owner/properties/{property_id}/passport/grants",
		"POST /api/v1/owner/properties/{property_id}/passport/grants",
		"POST /api/v1/owner/properties/{property_id}/passport/grants/{grant_id}/revoke",
		"GET /api/v1/owner/properties/{property_id}/passport/legal-reviews",
		"POST /api/v1/owner/properties/{property_id}/passport/legal-reviews",
		"GET /api/v1/owner/properties/{property_id}/passport/cases",
		"POST /api/v1/owner/properties/{property_id}/passport/cases/{case_id}/answer",
	}) {
		t.Fatal("Owner property passport contract drift")
	}
	// Ending somebody's access never waits for a second factor. Asking for a
	// review and answering a case give nobody a right; the platform decides.
	const passport = "POST /api/v1/owner/properties/{property_id}/passport"
	withoutStepUp := []string{passport + "/grants/{grant_id}/revoke", passport + "/legal-reviews", passport + "/cases/{case_id}/answer"}
	remaining := map[string]bool{}
	// Reads for the manager the owner appointed. Property Manager is their only
	// caller, and its own contract describes what a manager sees.
	delegated := []string{
		"GET /internal/v1/owner/managed/properties/{property_id}/controls",
		"GET /internal/v1/owner/managed/properties/{property_id}/reservations",
	}
	for _, op := range slices.Concat(spec.Operations, passports.Operations, delegated) {
		remaining[op] = true
	}
	vars := map[string]bool{}
	folders := map[string][]json.RawMessage{}
	inserted := map[string]json.RawMessage{}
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
			if rt.Method == "POST" && !rt.StepUp && !slices.Contains(withoutStepUp, op) {
				t.Fatal("step-up missing", op)
			}
			methods := paths[rt.FullPath()].(map[string]any)
			if methods[strings.ToLower(rt.Method)] == nil || before["paths"].(map[string]any)[rt.FullPath()] != nil {
				t.Fatal("candidate path collision", op)
			}
			delete(methods, strings.ToLower(rt.Method))
			if len(methods) == 0 {
				delete(paths, rt.FullPath())
			}
			operation(rt, components)
			b, err := rawJSON(postmanItem(rt, vars))
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(delegated, op) {
				inserted[op] = b
				continue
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
				t.Fatal("Owner public operations outside the listed additions changed")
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
		t.Fatal("missing added Owner operations", remaining)
	}
	// The existing collection may grow only by the listed folders and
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
		for _, tag := range []string{"Project payments", "_Project payments", "Property passport"} {
			b, err := rawJSON(folder{Name: tag, Description: marker, Item: folders[tag]})
			if err != nil || len(folders[tag]) == 0 {
				t.Fatal("missing examples", tag)
			}
			top.Item = append(top.Item, b)
		}
		for j, item := range top.Item { // the reads stand among the older ones
			var f folder
			if err := json.Unmarshal(item, &f); err != nil {
				t.Fatal(err)
			}
			at, changed := 0, false
			for _, rt := range ohttp.DomainRoutes() {
				if rt.Tag != f.Name {
					continue
				}
				if b, ok := inserted[rt.Method+" "+rt.FullPath()]; ok {
					f.Item, changed = slices.Insert(f.Item, at, b), true
				}
				at++
			}
			if changed {
				if top.Item[j], err = rawJSON(f); err != nil {
					t.Fatal(err)
				}
			}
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
		t.Fatal("Owner handoff changed outside the listed additions")
	}
}
