package usecases

import (
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
)

func TestUrgentServiceTypes(t *testing.T) {
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, node := range seed.Nodes {
		scope, ok := emergencyRepairs[node.ID.String()]
		if !ok {
			continue
		}
		if node.Level != "SERVICE_TYPE" || !strings.HasPrefix(node.Key, scope.category+"/") || found[scope.incident] {
			t.Fatal("ambiguous response category", node.Key, scope)
		}
		found[scope.incident] = true
		item := domainkit.PublicService{Category: scope.category, ServiceTerms: domainkit.ServiceTerms{Type: node.ID, Mode: "EMERGENCY", Model: "CALLOUT", Rate: 10000}}
		item.Incident = incidentType(item)
		if item.Incident != scope.incident {
			t.Fatal("wrong response trade", item)
		}
		item.Category = "artisan/another/trade"
		if incidentType(item) != "" {
			t.Fatal("category substitution", node.Key)
		}
		item.Category = scope.category
		q := domainkit.JobDemand{Budget: item.Rate, Urgent: &domainkit.UrgentRepair{Incident: item.Incident, Callout: item.Rate}}
		if matchesDemand(item, q) {
			t.Fatal("unsafe appointment", node.Key)
		}
		q.Urgent.Safe = true
		if !matchesDemand(item, q) {
			t.Fatal("safe appointment missing", node.Key)
		}
		var o offering
		o.ServiceTerms = item.ServiceTerms
		for _, required := range [][]string{{"LEGAL", "CATEGORY", "SAFETY"}, {"LEGAL", "CATEGORY", "CERTIFICATION"}} {
			if dispatchPolicy(o, domainkit.ProviderPolicy{RequiredProofs: required}) != (scope.category == plumbingTrade) {
				t.Fatal("insufficient emergency policy", scope)
			}
		}
		if !dispatchPolicy(o, domainkit.ProviderPolicy{RequiredProofs: []string{"LEGAL", "CATEGORY", "SAFETY", "CERTIFICATION"}}) {
			t.Fatal("fully reviewed service", scope)
		}
	}
	if len(found) != len(emergencyRepairs) {
		t.Fatal("unknown response type", found)
	}
}
