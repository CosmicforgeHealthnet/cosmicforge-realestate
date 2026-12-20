package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
)

func (c *commercialHarness) commercialNode(path string, body map[string]any) portfolio.Node {
	c.t.Helper()
	node := commercialData[portfolio.Node](c.t, c.must(c.owner, "POST", path, body, 201))
	if node.ID.ValidateV7() != nil || node.State != "DRAFT" || node.OrganisationID != c.owner.registered.OrganisationID || node.PropertyID == nil || *node.PropertyID != c.property.ID {
		c.t.Fatalf("Invalid canonical physical child %#v", node)
	}
	if node.Verification.Status == "VERIFIED" && (node.Verification.CaseID == nil || c.property.Verification.CaseID == nil || *node.Verification.CaseID != *c.property.Verification.CaseID) {
		c.t.Fatal("Physical child inherited an unrelated authority case")
	}
	return node
}

func (c *commercialHarness) activateNode(node portfolio.Node) portfolio.Node {
	c.t.Helper()
	current, e := portfolio.Get(c.t.Context(), c.db.Pool, c.owner.registered.OrganisationID, node.ID)
	if e != nil {
		c.t.Fatal(e)
	}
	c.must(c.owner, "POST", "/inventory-nodes/"+node.ID.String()+"/lifecycle", map[string]any{"version": current.Version, "tree_version": current.TreeVersion, "state": "ACTIVE", "reason": "Activate approved physical room stock"}, 200)
	current, e = portfolio.Get(c.t.Context(), c.db.Pool, c.owner.registered.OrganisationID, node.ID)
	if e != nil {
		c.t.Fatal(e)
	}
	return current
}
