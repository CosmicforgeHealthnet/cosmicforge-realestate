package catalogue

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

const contract = "../../../../contracts/registry/administration.json"

// The published catalogue is the one the service runs. Write it again with
// CF_WRITE_ADMIN_CATALOGUE=1.
func TestPublishedCatalogue(t *testing.T) {
	want, err := Document()
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("CF_WRITE_ADMIN_CATALOGUE") == "1" {
		if err = os.WriteFile(contract, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if have, err := os.ReadFile(contract); err != nil || !bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), want) {
		t.Fatal("contracts/registry/administration.json is out of date", err)
	}
}

// Roles hold only permissions that exist, no permission is out of reach, and
// the four governance roles gained nothing but the staff rights a supervisor
// had already.
func TestRolesAndPermissions(t *testing.T) {
	for role, have := range Roles {
		for _, p := range have {
			if !slices.Contains(Permissions, p) {
				t.Errorf("%s holds %s, which nothing asks for", role, p)
			}
		}
	}
	for _, p := range Permissions {
		if !slices.Contains(Roles["PLATFORM_ADMIN"], p) {
			t.Errorf("nobody can be given %s", p)
		}
	}
	if len(Roles["REVIEWER"])+len(Roles["FINANCE_POLICY_AUTHOR"])+len(Roles["FINANCE_POLICY_APPROVER"]) != 0 || !slices.Equal(Roles["SUPERVISOR"], []string{"staff.read", "staff.manage"}) {
		t.Error("a governance role gained a power")
	}
	for _, p := range Roles["COMPLIANCE_AUDITOR"] {
		if !strings.HasSuffix(p, ".read") {
			t.Errorf("an auditor can change something: %s", p)
		}
	}
	for _, c := range All {
		if c.Kind == Act && strings.HasSuffix(c.Permission, ".read") || c.TwoPeople && !strings.HasPrefix(c.Permission, "payments.") {
			t.Errorf("%s asks for the wrong permission", c.ID)
		}
	}
}
