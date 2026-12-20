package domainkit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// OwnerReportProof is a fresh service-to-service metadata read, never a
// download or access grant. The digest binds the findings and their file
// associations to the exact append-only Professional update.
type OwnerReportProof struct {
	EngagementID    ids.ID     `json:"engagement_id"`
	UpdateID        ids.ID     `json:"update_id"`
	AppointmentID   ids.ID     `json:"appointment_id"`
	ProfessionalRef ids.ID     `json:"professional_ref"`
	AccountID       ids.ID     `json:"professional_account_id"`
	Digest          string     `json:"update_digest"`
	Files           []MediaRef `json:"files"`
}

// OwnerReportDigest ignores JSONB whitespace and key order. The only
// numerical value in a report is the integer proof version.
func OwnerReportDigest(raw []byte) string {
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil || body == nil {
		return ""
	}
	canonical, err := json.Marshal(body)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// OwnerReportFile checks an exact upload in the Professional domain.
// The report itself must be a document. Findings may also include images.
func OwnerReportFile(m MediaRef, account, file ids.ID, report bool) bool {
	return file.ValidateV7() == nil && account.ValidateV7() == nil && m.ID == file &&
		m.OwnerDomain == string(platform.DomainProfessionalServices) && m.OwnerID == account &&
		(m.OwnerType == "USER" || m.OwnerType == "ACCOUNT") &&
		(m.Class == "DOCUMENT" || (!report && m.Class == "IMAGE")) &&
		(m.Classification == "DOMAIN_RESTRICTED" || m.Classification == "PRIVATE") &&
		m.Status == "READY" && m.ScanStatus == "CLEAN"
}
