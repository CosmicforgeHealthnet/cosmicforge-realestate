package app

import (
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestProfessionalWorkInventory pins every origin route that the canonical
// workspaces serve as professional work. Review a new one before adding it.
func TestProfessionalWorkInventory(t *testing.T) {
	raw, err := os.ReadFile("../legacyview/routes.tsv")
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile("testdata/professional_work.txt")
	if err != nil {
		t.Fatal(err)
	}
	reviewed := strings.Fields(string(list))
	// Payment grants keep their own reviewed branch.
	payments := 0
	var got []string
	record := ids.New().String()
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 4 || !strings.HasPrefix(f[1], Prefix+"/") || !strings.Contains(f[3], string(platform.APIGateway)) {
			continue
		}
		path := f[1]
		for _, part := range strings.Split(path, "/") {
			if strings.HasPrefix(part, "{") {
				path = strings.Replace(path, part, record, 1)
			}
		}
		route, ok := legacyview.Resolve(f[0], path, platform.APIGateway)
		if !ok {
			continue // reserved for the origin's own sign-in
		}
		if _, ok := projectPaymentGrant(route); ok {
			payments++
			continue
		}
		rule, id, ok := professionalRule(route)
		if !ok {
			continue
		}
		name := strings.TrimPrefix(f[1], Prefix+"/")
		got = append(got, f[0]+":"+name)
		if owned := strings.Contains(name, "/{"); owned != (id == record) || owned && rule.record == authority.Work("") && !strings.HasPrefix(name, "business/approval") {
			t.Errorf("%s does not prove its record: %q", name, id)
		}
	}
	slices.Sort(got)
	slices.Sort(reviewed)
	if !slices.Equal(got, reviewed) {
		t.Fatalf("professional work changed\n got %v\nwant %v", got, reviewed)
	}
	if payments == 0 {
		t.Fatal("payment grants lost their own branch")
	}
	if _, ok := legacyview.Resolve(http.MethodGet, Prefix+"/business/professional-appointments", platform.PropertyManagerService); ok {
		t.Fatal("another service resolved a user route")
	}
}
