package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
)

func (h *harness) completeTransfer(t *testing.T, o, co, buyer *owner, pid string, caseID ids.ID) {
	t.Helper()
	var incoming struct {
		Data []usecases.TransferView `json:"data"`
	}
	_ = json.Unmarshal(h.get(buyer, "/ownership-transfers/incoming").body, &incoming)
	if len(incoming.Data) != 1 || incoming.Data[0].ID != caseID {
		t.Fatalf("incoming %+v", incoming)
	}
	h.expect(h.post(co, "/ownership-transfers/"+caseID.String()+"/accept", nil), 404, "")
	h.expect(h.post(buyer, "/ownership-transfers/"+caseID.String()+"/accept", nil), 200, "")
	deed := h.media.put(o.id, "DOCUMENT", "READY")
	h.expect(h.post(o, "/properties/"+pid+"/ownership-transfer/submit", map[string]any{"documents": []map[string]any{{"media_id": deed, "document_type": "DEED_OF_ASSIGNMENT"}}}), 200, "")
	path := "/internal/v1/owner/ownership-transfers/" + caseID.String() + "/decision"
	h.expect(h.do(call{method: "POST", path: path, as: platform.MarketplaceService, key: key(), body: map[string]any{"decision": "APPROVE"}}), 403, "")
	h.expect(h.do(call{method: "POST", path: path, as: platform.AdminService, delegate: adminActor(), key: key(),
		body: map[string]any{"decision": "APPROVE", "note": "Registry search matched"}}), 200, "")

	var bp usecases.PropertyView
	h.get(buyer, "/properties/"+pid).data(t, &bp)
	if bp.MyRole != "OWNER" || bp.Status != "ACTIVE" || bp.Ownership.Status != "DRAFT" {
		t.Fatalf("new owner view %+v %+v", bp, bp.Ownership)
	}
	h.expect(h.get(o, "/properties/"+pid), 404, "PROPERTY_NOT_FOUND")
	h.expect(h.get(co, "/properties/"+pid), 404, "PROPERTY_NOT_FOUND")
	var ov usecases.OwnershipView
	h.get(buyer, "/properties/"+pid+"/ownership").data(t, &ov)
	if len(ov.Previous) != 1 || ov.Previous[0].Status != "TRANSFERRED" || ov.Transfer == nil || ov.Transfer.Status != "COMPLETED" {
		t.Fatalf("ownership after transfer %+v", ov)
	}
}
