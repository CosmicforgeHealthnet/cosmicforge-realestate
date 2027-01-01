package app

import (
	"net/http"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/legacyview"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestStayDeskCanonicalBindings(t *testing.T) {
	id := ids.New().String()
	for _, tc := range []struct {
		method, path string
		answer       bool
	}{
		{http.MethodGet, "/business/stay-desk/requests", false},
		{http.MethodPost, "/business/stay-desk/requests/" + id + "/answer", true},
	} {
		r, ok := legacyview.Resolve(tc.method, Prefix+tc.path, platform.APIGateway)
		if !ok {
			t.Fatalf("unresolved route %s", tc.path)
		}
		rule, record, ok := professionalRule(r)
		if !ok {
			t.Errorf("workspace cannot dispatch %s", tc.path)
			continue
		}
		if tc.answer {
			if rule.record != authority.Work("stay_desk_request") || record != id || len(rule.fields) != 0 {
				t.Error("answer must use only the request's verified property")
			}
		} else if v, ok := rule.fields["property_id"]; !ok || v != canonicalProperty || record != "" || rule.scoped {
			t.Error("queue must translate its property filter")
		}
	}
	for _, route := range []legacyview.Route{
		{Origin: legacyview.Personal, Template: Prefix + "/personal/stay-desk/requests", Method: http.MethodGet},
		{Origin: legacyview.Business, Template: Prefix + "/business/stay-desk/requests/{id}/answer", Method: http.MethodGet},
		{Origin: legacyview.Business, Template: Prefix + "/business/stay-desk/requests/admin", Method: http.MethodPost},
	} {
		if _, _, ok := professionalRule(route); ok {
			t.Error("unreviewed route became available")
		}
	}
}
