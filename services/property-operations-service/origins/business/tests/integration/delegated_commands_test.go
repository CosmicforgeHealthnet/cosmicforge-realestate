package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func commandDigest(action string, assignment ids.ID, payload map[string]any) string {
	raw, _ := json.Marshal(map[string]any{"action": action, "assignment_id": assignment.String(), "payload": payload})
	var generic any
	_ = json.Unmarshal(raw, &generic)
	canonical, _ := json.Marshal(generic)
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}
