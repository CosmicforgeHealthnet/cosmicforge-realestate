package operations

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// Every alert must watch a measurement that exists and have a runbook entry.
func TestPS32AlertRules(t *testing.T) {
	raw, err := os.ReadFile("../../../../infrastructure/observability/professional-services.rules.yml")
	if err != nil {
		t.Fatal(err)
	}
	book, err := os.ReadFile("../../../../docs/implementation/professional-services/RELEASE_RUNBOOK.md")
	if err != nil {
		t.Fatal(err)
	}
	rules, kinds := string(raw), regexp.MustCompile(`family="([^"]+)",kind="([^"]+)"(?:,state="([^"]+)")?`).FindAllStringSubmatch(string(raw), -1)
	names := regexp.MustCompile(`- alert: (\w+)`).FindAllStringSubmatch(rules, -1)
	if len(names) < 10 || len(kinds) != len(names)-1 {
		t.Fatalf("%d alerts watch %d measurements", len(names), len(kinds))
	}
	for _, k := range kinds {
		i := strings.Index(snapshot, "'"+k[1]+"','"+k[2]+"'")
		if k[1] == "events" && k[2] == "outbox" {
			i = 0
		}
		if i < 0 {
			t.Errorf("nothing measures %s/%s", k[1], k[2])
			continue
		}
		line, _, _ := strings.Cut(snapshot[i:], "\n")
		if k[3] != "" && !strings.Contains(line, "'"+k[3]+"'") {
			t.Errorf("%s/%s never has state %s", k[1], k[2], k[3])
		}
	}
	for _, n := range names {
		if !strings.Contains(string(book), "### "+n[1]) || !strings.Contains(rules, "#"+strings.ToLower(n[1])) {
			t.Errorf("%s has no runbook entry", n[1])
		}
	}
}
