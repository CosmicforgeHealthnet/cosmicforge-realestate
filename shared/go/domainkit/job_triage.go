package domainkit

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

const TriageOwner = "SERVICE_TRIAGE"

// JobTriage belongs only to request intake. Identifiers and file references
// must never be embedded in the provider inbox or returned quote terms.
type JobTriage struct {
	Mode      string   `json:"assessment_mode"`
	Payer     string   `json:"responsible_payer"`
	Confirmed bool     `json:"payer_confirmed"`
	Safe      bool     `json:"safe_for_visit"`
	Model     string   `json:"asset_model,omitempty"`
	Serial    string   `json:"asset_serial,omitempty"`
	History   string   `json:"fault_history,omitempty"`
	Files     []ids.ID `json:"media_ids,omitempty"`
	Consent   bool     `json:"share_with_assigned_lead"`
}

// JobTriageSummary is the minimum pre-assignment scope. The digest binds
// the private details to the customer and the accepted estimate.
type JobTriageSummary struct {
	Mode    string `json:"assessment_mode"`
	Payer   string `json:"responsible_payer"`
	Safe    bool   `json:"safe_for_visit"`
	Model   string `json:"asset_model,omitempty"`
	History string `json:"fault_history,omitempty"`
	Serial  bool   `json:"serial_supplied"`
	Files   int    `json:"file_count"`
	Digest  string `json:"digest"`
}

var triageSerial = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9./_-]{1,79}$`)
var triageContact = regexp.MustCompile(`(?i)@|https?://|www\.|(?:\d[ ()+.-]*){8}`)

func (v *JobTriage) Summary(buyer ids.ID, urgent bool) (*JobTriageSummary, error) {
	if v == nil {
		return nil, nil
	}
	invalid := apperrors.InvalidRequest("Choose a safe assessment, confirm your own payment responsibility and consent to any private evidence sharing.")
	// Direct Marketplace requests cannot pledge someone else's funds.
	if buyer.ValidateV7() != nil || v.Payer != "CUSTOMER" || !v.Confirmed || !v.Safe || !slices.Contains([]string{"ON_SITE", "REMOTE_FIRST", "DISPATCH"}, v.Mode) || urgent != (v.Mode == "DISPATCH") ||
		len(v.Files) > 4 || (v.Serial != "" || len(v.Files) > 0) && !v.Consent ||
		len(v.Model) > 100 || len(v.History) > 500 || triageContact.MatchString(v.Model) || triageContact.MatchString(v.History) ||
		v.Serial != "" && (strings.TrimSpace(v.Model) == "" || !triageSerial.MatchString(v.Serial) || strings.Contains(v.History, v.Serial) || strings.Contains(v.Model, v.Serial)) {
		return nil, invalid
	}
	for i, id := range v.Files {
		if id.ValidateV7() != nil || slices.Contains(v.Files[:i], id) {
			return nil, invalid
		}
	}
	body, _ := json.Marshal(struct {
		Buyer  ids.ID
		Triage *JobTriage
	}{buyer, v})
	return &JobTriageSummary{Mode: v.Mode, Payer: v.Payer, Safe: true, Model: v.Model, History: v.History, Serial: v.Serial != "", Files: len(v.Files), Digest: security.SHA256Hex(body)}, nil
}

func IsTriageFile(m MediaRef, media, buyer ids.ID) bool {
	return m.ID == media && m.OwnerID == buyer && m.OwnerDomain == string(platform.DomainMarketplace) && m.OwnerType == TriageOwner &&
		(m.Class == "IMAGE" || m.Class == "VIDEO") && m.Classification == "DOMAIN_RESTRICTED"
}
