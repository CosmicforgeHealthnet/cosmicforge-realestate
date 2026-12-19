package domainkit

import (
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// CorrectivePlan is bound to the old finding and the new unpublished
// revision. Evidence hashes identify immutable drafts without disclosing
// private listing attachments, customer identity or the original report.
type CorrectivePlan struct {
	ID         ids.ID `json:"id"`
	Report     ids.ID `json:"report_id"`
	SourceCase ids.ID `json:"source_case_id"`
	Role       string `json:"role"`
	Listing    ids.ID `json:"listing_id"`
	Original   int64  `json:"original_version"`
	Previous   string `json:"original_digest"`
	Revised    int64  `json:"listing_version"`
	Current    string `json:"listing_digest"`
	Cause      string `json:"cause"`
	Correction string `json:"correction"`
	Prevention string `json:"prevention"`
}

func (p CorrectivePlan) Valid() bool {
	if p.ID.ValidateV7() != nil || p.Report.ValidateV7() != nil || p.SourceCase.ValidateV7() != nil || p.Listing.ValidateV7() != nil ||
		p.Role != "ARTISAN" && p.Role != "VENDOR" || p.Original < 1 || p.Revised <= p.Original || p.Previous == p.Current {
		return false
	}
	for _, hash := range []string{p.Previous, p.Current} {
		if _, err := hex.DecodeString(hash); err != nil || len(hash) != 64 || strings.ToLower(hash) != hash {
			return false
		}
	}
	for _, field := range []string{p.Cause, p.Correction, p.Prevention} {
		if len(strings.TrimSpace(field)) < 10 || len(field) > 1500 {
			return false
		}
	}
	return true
}

func (p CorrectivePlan) Digest() string {
	body, _ := json.Marshal(p)
	return security.SHA256Hex(body)
}
