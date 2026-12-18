package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type WorkStep struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Quantities are cumulative per material over one booking, including rework.
// They describe site use and do not change Vendor inventory or a quoted fee.
type WorkMaterial struct {
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	Supplied  int64  `json:"supplied"`
	Used      int64  `json:"used"`
	Remaining int64  `json:"remaining"`
}

type VisitWork struct {
	Steps      []WorkStep     `json:"steps"`
	Materials  []WorkMaterial `json:"materials,omitempty"`
	Receipt    bool           `json:"receipt_attached,omitempty"`
	TestResult string         `json:"test_result,omitempty"`
	Cleanup    string         `json:"cleanup,omitempty"`
}

// An accepted work record has no professional certification authority.
type WorkCertificate struct {
	ID            ids.ID    `json:"id"`
	Kind          string    `json:"kind"`
	Booking       ids.ID    `json:"booking_id"`
	Version       int64     `json:"acceptance_version"`
	BookingDigest string    `json:"booking_digest"`
	ReportDigest  string    `json:"report_digest"`
	Authority     string    `json:"accepted_by_domain"`
	Issued        time.Time `json:"issued_at"`
}
