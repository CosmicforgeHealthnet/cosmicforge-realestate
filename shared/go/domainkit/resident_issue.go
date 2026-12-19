package domainkit

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"regexp"
	"slices"
	"strings"
)

// Only the occupancy authority resolves the property, unit and payer.
type ResidentIssue struct {
	Reference    ids.ID `json:"issue_ref" v:"required"`
	Relationship string `json:"relationship" v:"required,enum=TENANT|GUEST"`
	Category     string `json:"category" v:"required,pattern=[A-Z][A-Z0-9_]{1,39}"`
	Priority     string `json:"priority" v:"required,enum=LOW|NORMAL|HIGH|EMERGENCY"`
	Description  string `json:"description" v:"required,max=1500"`
}

var residentCategory = regexp.MustCompile("^[A-Z][A-Z0-9_]{1,39}$")

func (in ResidentIssue) Valid() bool {
	return in.Reference.ValidateV7() == nil && slices.Contains([]string{"TENANT", "GUEST"}, in.Relationship) &&
		residentCategory.MatchString(in.Category) && slices.Contains([]string{"LOW", "NORMAL", "HIGH", "EMERGENCY"}, in.Priority) &&
		len(strings.TrimSpace(in.Description)) >= 3 && len(in.Description) <= 1500
}

func (in ResidentIssue) Fingerprint(actor, occupancy ids.ID) string {
	raw, _ := json.Marshal([]any{actor, occupancy, in})
	return security.SHA256Hex(raw)
}

type ResidentIssueReceipt struct {
	ID        ids.ID `json:"request_id"`
	Reference ids.ID `json:"issue_ref"`
	Receipt   string `json:"receipt_digest"`
	Status    string `json:"submission_status"`
}
