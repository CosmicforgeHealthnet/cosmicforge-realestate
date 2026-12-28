package service

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Guarded tables refuse an update that does not advance the version, so a
// statement that forgets it fails only when it runs. This finds it earlier.
func TestGuardedUpdatesAdvanceTheVersion(t *testing.T) {
	guarded := map[string]bool{}
	files, _ := filepath.Glob("../../migrations/*.sql")
	trigger := regexp.MustCompile(`BEFORE UPDATE OR DELETE ON (\w+) FOR EACH ROW EXECUTE FUNCTION domain_state_guard`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range trigger.FindAllStringSubmatch(string(b), -1) {
			guarded[m[1]] = true
		}
	}
	if len(guarded) < 30 {
		t.Fatalf("found only %d guarded tables", len(guarded))
	}
	update := regexp.MustCompile("(?s)UPDATE (\\w+) SET ([^`]*)")
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		b, err := os.ReadFile(path)
		for _, m := range update.FindAllStringSubmatch(string(b), -1) {
			if guarded[m[1]] && !strings.Contains(m[2], "version") {
				t.Errorf("%s: UPDATE %s SET %.60s does not advance the version", path, m[1], m[2])
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
