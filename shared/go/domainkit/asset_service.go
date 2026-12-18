package domainkit

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// AssetServiceReport adds a technical record to completed work. Coverage
// and approval come from the source, never from a technician's estimate.
type AssetServiceReport struct {
	AssetID        ids.ID     `json:"asset_id"`
	Version        int64      `json:"version"`
	Fault          string     `json:"fault"`
	Service        string     `json:"service"`
	Checklist      string     `json:"checklist"`
	Part           string     `json:"part,omitempty"`
	Serial         string     `json:"part_serial,omitempty"`
	Batch          string     `json:"batch,omitempty"`
	Recommendation string     `json:"recommendation,omitempty"`
	EstimatedMinor int64      `json:"estimated_minor,omitempty"`
	NextDue        *time.Time `json:"next_due,omitempty"`
}

func (r AssetServiceReport) Valid() bool {
	if r.AssetID.ValidateV7() != nil || r.Version < 1 || r.EstimatedMinor < 0 || r.EstimatedMinor > 9000000000000000 || r.EstimatedMinor > 0 && r.Recommendation == "" {
		return false
	}
	for _, s := range []string{r.Fault, r.Service, r.Checklist, r.Recommendation, r.Part, r.Serial, r.Batch} {
		if strings.TrimSpace(s) != s || len(s) > 1000 || strings.ContainsAny(s, "\x00\r\n") {
			return false
		}
	}
	return len(r.Fault) >= 3 && len(r.Service) >= 3 && len(r.Checklist) >= 3 && len(r.Part) <= 160 && len(r.Serial) <= 100 && len(r.Batch) <= 100 && (r.Part != "") == (r.Serial != "" || r.Batch != "")
}
func (r AssetServiceReport) Digest() string {
	if r.NextDue != nil {
		utc := r.NextDue.UTC()
		r.NextDue = &utc
	}
	b, _ := json.Marshal(r)
	return security.SHA256Hex(b)
}

type AssetVisit struct {
	Recorded time.Time          `json:"recorded_at"`
	Report   AssetServiceReport `json:"report"`
}

// PreventivePlan identifies the Business scheduler's occurrence. A
// technician's next-service recommendation is not a scheduling mandate.
type PreventivePlan struct {
	ID        ids.ID `json:"id"`
	Version   int64  `json:"version"`
	State     string `json:"state"`
	Kind      string `json:"kind"`
	DueOn     string `json:"due_on"`
	NextDueOn string `json:"next_due_on,omitempty"`
}

func (p PreventivePlan) Valid() bool {
	due, e := time.Parse(time.DateOnly, p.DueOn)
	if e != nil || p.ID.ValidateV7() != nil || p.Version < 1 || p.Kind == "" {
		return false
	}
	switch p.State {
	case "ACTIVE":
		next, e := time.Parse(time.DateOnly, p.NextDueOn)
		return e == nil && next.After(due)
	case "PAUSED", "RETIRED":
		return p.NextDueOn == ""
	}
	return false
}

type AssetHistory struct {
	Plan            *PreventivePlan `json:"preventive_plan,omitempty"`
	AssetID         ids.ID          `json:"asset_id"`
	JobID           ids.ID          `json:"job_id"`
	RequestID       ids.ID          `json:"request_id"`
	Version         int64           `json:"version"`
	Name            string          `json:"name"`
	Model           string          `json:"model,omitempty"`
	Serial          string          `json:"serial,omitempty"`
	Installed       string          `json:"installed_on,omitempty"`
	WarrantyUntil   string          `json:"manufacturer_warranty_until,omitempty"`
	Currency        string          `json:"currency"`
	State           string          `json:"job_state"`
	WarrantyRef     string          `json:"warranty_reference,omitempty"`
	WarrantyState   string          `json:"warranty_state,omitempty"`
	CoverageThrough string          `json:"workmanship_until,omitempty"`
	ClaimState      string          `json:"claim_state,omitempty"`
	RecordDigest    string          `json:"record_digest,omitempty"`
	History         []AssetVisit    `json:"history"`
	RepeatedFault   bool            `json:"repeated_fault"`
}
