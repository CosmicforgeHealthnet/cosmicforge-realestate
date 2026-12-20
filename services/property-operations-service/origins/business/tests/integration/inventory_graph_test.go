package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/portfolio"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (h *businessHarness) inventoryBranch(u *businessUser) ids.ID {
	h.t.Helper()
	status, raw := h.call(u, "POST", "/branches", map[string]any{"name": "Inventory branch " + ids.New().String(), "timezone": "Africa/Lagos", "currency": "NGN"}, nil)
	if status != 201 {
		h.t.Fatalf("branch %d %s", status, raw)
	}
	var result struct {
		Data struct {
			ID ids.ID `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		h.t.Fatal(err)
	}
	return result.Data.ID
}

func (h *businessHarness) inventoryNode(u *businessUser, path string, body map[string]any) portfolio.Node {
	h.t.Helper()
	status, raw := h.call(u, "POST", path, body, nil)
	if status != 201 {
		h.t.Fatalf("create %s %d %s", path, status, raw)
	}
	var result struct {
		Data portfolio.Node `json:"data"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		h.t.Fatal(err)
	}
	if result.Data.ID.ValidateV7() != nil || result.Data.State != "DRAFT" || result.Data.Verification.Status == "VERIFIED" {
		h.t.Fatalf("invalid new identity %s", raw)
	}
	return result.Data
}
