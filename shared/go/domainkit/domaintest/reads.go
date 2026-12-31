package domaintest

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopkg.in/yaml.v3"
)

// PublicReads names the paths that a public contract lets a client read.
func PublicReads(t testing.TB, contract string) []string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	var raw []byte
	for ; ; dir = filepath.Dir(dir) {
		if raw, err = os.ReadFile(filepath.Join(dir, "contracts", "public", "openapi", contract)); err == nil {
			break
		}
		if dir == filepath.Dir(dir) {
			t.Fatal(err)
		}
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err = yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	var out []string
	for path, methods := range spec.Paths {
		if _, ok := methods["get"]; ok {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}
