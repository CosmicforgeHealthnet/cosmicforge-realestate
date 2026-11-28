package apidoc

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/api"
)

var root = filepath.Join("..", "..", "..", "..")

// TestGeneratedFilesAreCurrent fails when the committed contracts or Postman
// collection differ from what the route registry generates (CI parity).
func TestGeneratedFilesAreCurrent(t *testing.T) {
	col, err := os.ReadFile(filepath.Join(root, Collection))
	if err != nil {
		t.Fatal(err)
	}
	files, err := Generate(col)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range SortedKeys(files) {
		cur, err := os.ReadFile(filepath.Join(root, p))
		// Git may check text files out as CRLF on Windows: compare canonical content.
		if err != nil || !bytes.Equal(bytes.ReplaceAll(cur, []byte("\r\n"), []byte("\n")), files[p]) {
			t.Errorf("%s is stale; run: go run ./cmd/apidocgen (from services/property-manager-service)", p)
		}
	}
	// No orphaned event schemas.
	entries, _ := os.ReadDir(filepath.Join(root, EventsDir))
	for _, e := range entries {
		if _, ok := files[EventsDir+e.Name()]; !ok && strings.HasSuffix(e.Name(), ".schema.json") {
			t.Errorf("%s%s is not produced by the event catalogue", EventsDir, e.Name())
		}
	}
}

// TestRoutesAreUniqueAndServed checks method+path uniqueness per audience
// and that every route has a handler, except the account routes still
// served by the shared domainkit account authority.
func TestRoutesAreUniqueAndServed(t *testing.T) {
	sharedAccount := map[string]bool{"POST /auth/register": true, "POST /auth/login": true, "POST /auth/refresh": true, "GET /me": true, "POST /auth/logout": true}
	seen := map[string]bool{}
	for _, rt := range registry().Routes() {
		prefix := "api "
		if rt.Audience == api.Internal {
			prefix = "internal "
		}
		key := rt.Method + " " + rt.Path
		if seen[prefix+key] {
			t.Errorf("duplicate route %s", key)
		}
		seen[prefix+key] = true
		if rt.Summary == "" || rt.Tag == "" || rt.Status == 0 {
			t.Errorf("%s lacks summary, tag or status", key)
		}
		if rt.Handler == nil && !(rt.Audience != api.Internal && sharedAccount[key]) {
			t.Errorf("%s has no handler", key)
		}
	}
}

var emittedRE = regexp.MustCompile(`"((?:property_manager\.[a-z_]+\.[a-z_]+|manager\.(?:mandate|activity)\.[a-z_]+)\.v\d+)"`)

// TestEmittedEventsAreCatalogued compares event types named in the service
// source with the catalogue (the shared runtime emits account.registered).
func TestEmittedEventsAreCatalogued(t *testing.T) {
	emitted := map[string]bool{"property_manager.account.registered.v1": true}
	err := filepath.WalkDir(filepath.Join("..", ".."), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || strings.Contains(filepath.ToSlash(p), "internal/apidoc/") || strings.Contains(filepath.ToSlash(p), "/tests/") {
			return err
		}
		src, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		// Skip catalogue declarations (Type: "...").
		for _, line := range strings.Split(string(src), "\n") {
			if strings.Contains(line, "Type:") {
				continue
			}
			for _, m := range emittedRE.FindAllStringSubmatch(line, -1) {
				emitted[m[1]] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cat := map[string]bool{}
	for _, e := range registry().Events() {
		cat[e.Type] = true
	}
	var missing, unused []string
	for e := range emitted {
		if !cat[e] {
			missing = append(missing, e)
		}
	}
	for e := range cat {
		if !emitted[e] {
			unused = append(unused, e)
		}
	}
	sort.Strings(missing)
	sort.Strings(unused)
	if len(missing) > 0 || len(unused) > 0 {
		t.Fatalf("emitted but not catalogued: %v; catalogued but never emitted: %v", missing, unused)
	}
}
