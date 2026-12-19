package domainkit

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// The owner fronts the whole contractor invoice. This is a separate
// allocation agreement, never permission to debit a resident.
type MaintenanceShare struct {
	ID          ids.ID    `json:"id"`
	Request     ids.ID    `json:"request_id"`
	Quote       ids.ID    `json:"quote_id"`
	Version     int64     `json:"request_version"`
	Scope       string    `json:"scope"`
	QuoteDigest string    `json:"quote_digest"`
	Owner       int64     `json:"owner_minor"`
	Resident    int64     `json:"resident_minor"`
	Total       int64     `json:"owner_fronts_minor"`
	Currency    string    `json:"currency"`
	Expires     time.Time `json:"expires_at"`
	State       string    `json:"state"`
	Digest      string    `json:"digest"`
}

func (v MaintenanceShare) ComputeDigest() string {
	v.State, v.Digest = "", ""
	v.Expires = v.Expires.UTC()
	raw, _ := json.Marshal(v)
	return security.SHA256Hex(raw)
}
func (v MaintenanceShare) Valid(id ids.ID) bool {
	return id == v.Request && v.ID.ValidateV7() == nil && v.Request.ValidateV7() == nil && v.Quote.ValidateV7() == nil && v.Version > 0 && len(strings.TrimSpace(v.Scope)) >= 3 && len(v.Scope) <= 500 &&
		len(v.QuoteDigest) == 64 && v.Owner > 0 && v.Resident > 0 && v.Owner < v.Total && v.Total-v.Owner == v.Resident &&
		len(v.Currency) == 3 && v.Currency == strings.ToUpper(v.Currency) && !v.Expires.IsZero() && v.Digest == v.ComputeDigest()
}

type MaintenanceShareDecision struct {
	Decision string `json:"decision" v:"required,enum=ACCEPTED|DECLINED"`
	Digest   string `json:"digest" v:"required"`
}

func (v MaintenanceShareDecision) Valid() bool {
	return (v.Decision == "ACCEPTED" || v.Decision == "DECLINED") && len(v.Digest) == 64
}
