package domainkit

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"net/url"
	"time"
)

type VisitEntry struct {
	Work     *VisitWork `json:"work,omitempty"`
	Version  int64      `json:"version"`
	State    string     `json:"state"`
	Action   string     `json:"action"`
	Detail   string     `json:"detail"`
	At       time.Time  `json:"at"`
	Evidence int        `json:"evidence_count"`
}
type PriceChange struct {
	Version     int64  `json:"version"`
	Description string `json:"description"`
	Amount      int64  `json:"addition_minor"`
	Revised     int64  `json:"revised_minor"`
	State       string `json:"state"`
	Digest      string `json:"digest"`
	Note        string `json:"decision_note,omitempty"`
}
type ArrivalReport struct {
	Status   string     `json:"status,omitempty"`
	Decided  *time.Time `json:"decided_at,omitempty"`
	Observed time.Time  `json:"observed_at"`
	Received time.Time  `json:"received_at"`
}
type ReturnTime struct {
	Start  time.Time `json:"starts_at"`
	End    time.Time `json:"ends_at"`
	Digest string    `json:"digest"`
}
type EmergencyCapRevision struct {
	Version    int64     `json:"version"`
	Previous   int64     `json:"previous_cap_minor"`
	Limit      int64     `json:"cap_minor"`
	Reason     string    `json:"reason"`
	Authorized time.Time `json:"authorized_at"`
}

type VisitDelay struct {
	Version  int64     `json:"version"`
	Revision int64     `json:"revision"`
	Reason   string    `json:"reason"`
	ETA      time.Time `json:"estimated_arrival"`
	Reported time.Time `json:"reported_at"`
}

func (d VisitDelay) Valid(version int64, state string, start, end time.Time) bool {
	if version < 1 || d.Version != version || state != "SCHEDULED" || d.Revision < 1 || start.IsZero() || d.Reported.IsZero() || !d.ETA.After(d.Reported) || !d.ETA.After(start) || !d.ETA.Before(end) {
		return false
	}
	switch d.Reason {
	case "TRAFFIC", "PREVIOUS_JOB", "WEATHER", "TRANSPORT":
		return true
	default:
		return false
	}
}

type Visit struct {
	Delay         *VisitDelay            `json:"delay,omitempty"`
	EmergencyCaps []EmergencyCapRevision `json:"emergency_caps,omitempty"`
	Certificate   *WorkCertificate       `json:"certificate,omitempty"`
	Current       *ServiceSlot           `json:"current_slot,omitempty"`
	Proposal      *ReturnTime            `json:"return_time,omitempty"`
	Arrival       *ArrivalReport         `json:"arrival,omitempty"`
	Changes       []PriceChange          `json:"changes,omitempty"`
	Worker        string                 `json:"worker"`
	State         string                 `json:"state"`
	CodeUntil     *time.Time             `json:"code_until,omitempty"`
	ReportDigest  string                 `json:"report_digest,omitempty"`
	History       []VisitEntry           `json:"history,omitempty"`
}
type Appointment struct {
	Warranty *ProductWarranty `json:"warranty,omitempty"`
	Booking
	Visit Visit `json:"visit"`
}
type VisitInput struct {
	PreviousCap  int64      `json:"previous_cap_minor,omitempty"`
	Cap          int64      `json:"cap_minor,omitempty"`
	AuthorizeCap bool       `json:"authorize_cap,omitempty"`
	Work         *VisitWork `json:"work,omitempty"`
	Start        *time.Time `json:"starts_at,omitempty"`
	Amount       int64      `json:"addition_minor,omitempty"`
	Version      int64      `json:"version"`
	Code         string     `json:"code,omitempty"`
	Detail       string     `json:"detail,omitempty"`
	Digest       string     `json:"digest,omitempty"`
	Media        []ids.ID   `json:"media_ids,omitempty"`
}
type BuyerVisit struct {
	Directions  string `json:"entry_directions,omitempty"`
	ContactRole string `json:"contact_role,omitempty"`
	Buyer       ids.ID `json:"buyer_ref"`
	VisitInput
}
type VisitReceipt struct {
	Cap     int64  `json:"cap_minor,omitempty"`
	ID      ids.ID `json:"id"`
	Version int64  `json:"version"`
	State   string `json:"state"`
}

type VisitPhoto struct {
	Version int64 `json:"version"`
	Index   int   `json:"index"`
}
type VisitLink struct {
	URL     string    `json:"url"`
	Expires time.Time `json:"expires_at"`
}

func (l VisitLink) Valid(now time.Time) bool {
	u, e := url.Parse(l.URL)
	return e == nil && u.User == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) && l.Expires.After(now)
}
