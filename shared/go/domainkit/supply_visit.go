package domainkit

import (
	"context"
	"strings"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// SupplyVisit reports only the current job and inspection evidence. The
// underlying buyer reference is the managed request, never a personal ID.
type SupplyVisit struct {
	Delay        *VisitDelay `json:"delay,omitempty"`
	Command      ids.ID      `json:"command_id"`
	Request      ids.ID      `json:"request_id"`
	Booking      ids.ID      `json:"booking_id"`
	SourceDigest string      `json:"source_digest"`
	Version      int64       `json:"version"`
	State        string      `json:"state"`
	Starts       time.Time   `json:"starts_at"`
	Ends         time.Time   `json:"ends_at"`
	Report       string      `json:"report_digest,omitempty"`
	Detail       string      `json:"report_detail,omitempty"`
	Before       int         `json:"before_count"`
	After        int         `json:"after_count"`
}
type SupplyVisitCommand struct {
	Directions  string `json:"entry_directions,omitempty"`
	ContactRole string `json:"contact_role,omitempty"`
	Action      string `json:"action"`
	Version     int64  `json:"version"`
	Code        string `json:"code,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Digest      string `json:"report_digest,omitempty"`
}
type SupplyVisitPhoto struct {
	Digest string `json:"report_digest"`
	Phase  string `json:"phase"`
	Index  int    `json:"index"`
}

func (o SupplyOrder) visitPath() (string, error) {
	p := o.Provider
	if o.Action != ManagedService || o.State != "ACCEPTED" || o.Pending != nil || p == nil || p.State != "ACCEPTED" || p.Command != o.ID || p.Digest != o.Digest || p.Booking == nil || p.Booking.ValidateV7() != nil || p.ID.ValidateV7() != nil {
		return "", SupplyConflict()
	}
	return SupplyPrefix + "/" + p.Booking.String() + "/visit", nil
}

// Retain the last decision acknowledged by the supplier. ReadVisit separately
// fetches live progress, including work by the supplier after this receipt.
func (s *SupplyRecord) BindVisit(v VisitReceipt) error {
	o := &s.Order
	if _, e := o.visitPath(); e != nil {
		return e
	}
	if *o.Provider.Booking != v.ID || v.Version < 2 || v.State == "" || o.VisitDecision != nil && o.VisitDecision.Version >= v.Version {
		return SupplyConflict()
	}
	o.VisitDecision = &v
	o.Version++
	return nil
}

func (o SupplyOrder) ReadVisit(ctx context.Context, c *httpx.Client) (SupplyVisit, error) {
	var env struct{ Data SupplyVisit }
	path, e := o.visitPath()
	if e != nil || c == nil {
		return env.Data, SupplyConflict()
	}
	if e = c.Do(ctx, httpx.Request{Method: "GET", Path: path}, &env); e != nil {
		return env.Data, httpx.ToAppError(e)
	}
	v := env.Data
	if v.Command != o.ID || v.Request != o.Provider.ID || v.Booking != *o.Provider.Booking || v.SourceDigest != o.Digest || v.Version < 1 || v.State == "" || !v.Ends.After(v.Starts) || v.Delay != nil && !v.Delay.Valid(v.Version, v.State, v.Starts, v.Ends) {
		return SupplyVisit{}, SupplyConflict()
	}
	return v, nil
}

func (o SupplyOrder) DecideVisit(ctx context.Context, c *httpx.Client, in SupplyVisitCommand, key string) (VisitReceipt, error) {
	var env struct{ Data VisitReceipt }
	path, e := o.visitPath()
	if e != nil || c == nil || len(key) < 8 || len(key) > 128 || in.Version < 1 {
		return env.Data, SupplyConflict()
	}
	want := map[string]string{"AUTHORIZE": "SCHEDULED", "REVOKE": "SCHEDULED", "ACCEPT": "COMPLETED", "REWORK": "REWORK", "NO_SHOW": "NO_SHOW"}[in.Action]
	report := in.Action == "ACCEPT" || in.Action == "REWORK"
	if !ValidSiteEntry(in.Action == "AUTHORIZE", in.Code, in.Directions, in.ContactRole) || want == "" || report && len(in.Digest) != 64 || !report && in.Digest != "" || (in.Action == "AUTHORIZE") != (in.Code != "") || (want == "SCHEDULED" && in.Detail != "") {
		return env.Data, SupplyConflict()
	}
	endpoint := strings.ReplaceAll(strings.ToLower(in.Action), "_", "-")
	payload := BuyerVisit{Buyer: o.Provider.ID, Directions: in.Directions, ContactRole: in.ContactRole, VisitInput: VisitInput{Version: in.Version, Code: in.Code, Detail: in.Detail, Digest: in.Digest}}
	if e = c.Do(ctx, httpx.Request{Method: "POST", Path: path + "/" + endpoint, IdempotencyKey: key, Body: payload}, &env); e != nil {
		return env.Data, httpx.ToAppError(e)
	}
	if env.Data.ID != *o.Provider.Booking || env.Data.Version != in.Version+1 || env.Data.State != want {
		return VisitReceipt{}, SupplyConflict()
	}
	return env.Data, nil
}

func (o SupplyOrder) ReadVisitPhoto(ctx context.Context, c *httpx.Client, in SupplyVisitPhoto, now func() time.Time) (VisitLink, error) {
	var env struct {
		Data struct {
			Photo   SupplyVisitPhoto `json:"photo"`
			Booking ids.ID           `json:"booking_id"`
			Link    VisitLink        `json:"link"`
		}
	}
	path, e := o.visitPath()
	if e != nil || c == nil || !in.Valid() {
		return VisitLink{}, SupplyConflict()
	}
	v, e := o.ReadVisit(ctx, c)
	if e != nil {
		return VisitLink{}, e
	}
	if v.Report != in.Digest || in.Phase == "BEFORE" && in.Index >= v.Before || in.Phase == "AFTER" && in.Index >= v.After {
		return VisitLink{}, SupplyConflict()
	}
	if e = c.Do(ctx, httpx.Request{Method: "POST", Path: path + "/evidence", Body: in}, &env); e != nil {
		return VisitLink{}, httpx.ToAppError(e)
	}
	if env.Data.Photo != in || env.Data.Booking != *o.Provider.Booking || !env.Data.Link.Valid(now()) {
		return VisitLink{}, SupplyConflict()
	}
	return env.Data.Link, nil
}
func (in SupplyVisitPhoto) Valid() bool {
	return len(in.Digest) == 64 && (in.Phase == "BEFORE" || in.Phase == "AFTER") && in.Index >= 0 && in.Index < 8
}
