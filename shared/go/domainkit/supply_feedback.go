package domainkit

import (
	"context"
	"strings"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// Only the property authority may select a source order and actor. The
// command binds the current inspection instead of accepting arbitrary files.
type SupplyFeedbackInput struct {
	Kind        string         `json:"kind"`
	Version     int64          `json:"version"`
	Report      string         `json:"report_digest,omitempty"`
	Detail      string         `json:"detail"`
	Reason      string         `json:"reason,omitempty"`
	Independent bool           `json:"independent,omitempty"`
	Scores      map[string]int `json:"dimensions,omitempty"`
	Parent      *ids.ID        `json:"parent_id,omitempty"`
}
type SupplyFeedbackCommand struct {
	Input     SupplyFeedbackInput `json:"input"`
	Command   ids.ID              `json:"command_id"`
	Request   ids.ID              `json:"request_id"`
	Digest    string              `json:"source_digest"`
	EmailHash string              `json:"email_hash"`
}
type SupplyFeedbackItem struct {
	CanAppeal bool       `json:"can_appeal,omitempty"`
	ID        ids.ID     `json:"id"`
	Kind      string     `json:"kind"`
	State     string     `json:"state"`
	Reason    string     `json:"reason,omitempty"`
	Parent    *ids.ID    `json:"parent_id,omitempty"`
	Case      *ids.ID    `json:"admin_case_id,omitempty"`
	Created   time.Time  `json:"created_at"`
	Decided   *time.Time `json:"decided_at,omitempty"`
}
type SupplyFeedbackReceipt struct {
	VisitState string               `json:"visit_state,omitempty"`
	CanReview  bool                 `json:"can_review,omitempty"`
	Version    int64                `json:"version"`
	Report     string               `json:"report_digest,omitempty"`
	Command    ids.ID               `json:"command_id"`
	Request    ids.ID               `json:"request_id"`
	Booking    ids.ID               `json:"booking_id"`
	Digest     string               `json:"source_digest"`
	Items      []SupplyFeedbackItem `json:"items"`
}

func (o SupplyOrder) VisitFeedback(ctx context.Context, c *httpx.Client, in *SupplyFeedbackInput, email, key string) (SupplyFeedbackReceipt, error) {
	path, err := o.visitPath()
	if err != nil || c == nil {
		return SupplyFeedbackReceipt{}, SupplyConflict()
	}
	target := SupplyFeedbackTarget{Command: o.ID, Request: o.Provider.ID, Booking: *o.Provider.Booking, Digest: o.Digest}
	return target.Send(ctx, c, path+"/feedback", in, email, key)
}

// Managers use the source command ID. The supplier resolves the signed
// command and request pair to its current booking before accepting a report.
type SupplyFeedbackTarget struct {
	Command, Request, Booking ids.ID
	Digest                    string
}

func (vref SupplyFeedbackTarget) Send(ctx context.Context, c interface {
	Do(context.Context, httpx.Request, any) error
}, path string, in *SupplyFeedbackInput, email, key string) (SupplyFeedbackReceipt, error) {
	var env struct{ Data SupplyFeedbackReceipt }
	if vref.Command.ValidateV7() != nil || vref.Request.ValidateV7() != nil || len(vref.Digest) != 64 || c == nil {
		return env.Data, SupplyConflict()
	}
	req := httpx.Request{Method: "GET", Path: path}
	if in != nil {
		email = strings.ToLower(strings.TrimSpace(email))
		if len(key) < 8 || len(key) > 128 || !strings.Contains(email, "@") || in.Version < 1 {
			return env.Data, SupplyConflict()
		}
		req.Method = "POST"
		req.IdempotencyKey = key
		req.Body = SupplyFeedbackCommand{Input: *in, Command: vref.Command, Request: vref.Request, Digest: vref.Digest, EmailHash: security.SHA256Hex([]byte(email))}
	}
	if err := c.Do(ctx, req, &env); err != nil {
		return SupplyFeedbackReceipt{}, httpx.ToAppError(err)
	}
	v := env.Data
	if v.Command != vref.Command || v.Request != vref.Request || v.Booking.ValidateV7() != nil || !vref.Booking.IsZero() && v.Booking != vref.Booking || v.Digest != vref.Digest || v.Version < 1 || in != nil && (in.Version != v.Version || in.Report != v.Report) || v.Items == nil || len(v.Items) > 100 || in != nil && len(v.Items) != 1 {
		return SupplyFeedbackReceipt{}, SupplyConflict()
	}
	seen := map[ids.ID]bool{}
	for _, row := range v.Items {
		if row.ID.ValidateV7() != nil || seen[row.ID] || row.Created.IsZero() || row.Case != nil && row.Case.ValidateV7() != nil ||
			(row.Kind != "REVIEW" && row.Kind != "COMPLAINT" && row.Kind != "APPEAL" && row.Kind != "RESPONSE") ||
			(row.Parent != nil) != (row.Kind == "APPEAL" || row.Kind == "RESPONSE") || row.Parent != nil && row.Parent.ValidateV7() != nil ||
			(row.State != "PENDING" && (row.State != "KEEP" && row.State != "REMOVE" && row.State != "RESTRICT" && row.State != "CLEARED" && row.State != "OVERTURNED" && row.State != "UPHELD" || row.Case == nil || row.Decided == nil)) ||
			in != nil && (row.Kind != in.Kind || row.Reason != in.Reason || row.State != "PENDING" || (row.Parent == nil) != (in.Parent == nil) || row.Parent != nil && *row.Parent != *in.Parent) {
			return SupplyFeedbackReceipt{}, SupplyConflict()
		}
		seen[row.ID] = true
	}
	return v, nil
}
