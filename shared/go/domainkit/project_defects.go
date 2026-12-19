package domainkit

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"time"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// DefectAuthority identifies an accepted handover. It grants no access to
// spending, project supply, private evidence or the original appointment.
type DefectAuthority struct {
	Organization string `json:"organization_id,omitempty"`
	Grant        ids.ID `json:"grant_id"`
	Contract     ids.ID `json:"contract_id"`
	Approval     string `json:"grant_digest"`
	Schedule     string `json:"schedule_digest"`
	Acceptance   ids.ID `json:"acceptance_id"`
	Handover     string `json:"handover_digest"`
}

func AcceptedProject(g ProjectGrant, p *ProjectSchedule, r *ProjectReceipt, now time.Time) (DefectAuthority, error) {
	if p == nil || r == nil || r.Acceptance == nil || r.Acceptance.ValidateV7() != nil || r.AcceptedAt == nil || r.AcceptedAt.IsZero() || r.AcceptedAt.After(now) || !g.Valid(now) || g.Contractor == g.Inspector || p.Grant.Digest != g.Digest || !p.Valid(now) || !r.Handover.Approved(*p, now) {
		return DefectAuthority{}, SupplyConflict()
	}
	return DefectAuthority{Grant: g.ID, Contract: g.Contract, Approval: g.Digest, Schedule: p.Digest, Acceptance: *r.Acceptance, Handover: r.Handover.Digest}, nil
}

type ProjectDefectInput struct {
	Reference  ids.ID `json:"reference" v:"required"`
	Acceptance ids.ID `json:"acceptance_id" v:"required"`
	Handover   string `json:"handover_digest" v:"required"`
	Issue      string `json:"issue" v:"required,max=1500"`
}

func (in ProjectDefectInput) Matches(a DefectAuthority) bool {
	return in.Reference.ValidateV7() == nil && in.Acceptance == a.Acceptance && in.Handover == a.Handover && len(strings.TrimSpace(in.Issue)) >= 3 && len(in.Issue) <= 1500
}

type ProjectDefect struct {
	Report  ProjectDefectInput `json:"report"`
	Version int64              `json:"version"`
	State   string             `json:"state"`
	Remedy  string             `json:"remedy,omitempty"`
	Finding string             `json:"finding,omitempty"`
	Digest  string             `json:"digest"`
}

func (d ProjectDefect) ComputeDigest(a DefectAuthority) string {
	d.Digest = ""
	raw, _ := json.Marshal([]any{a, d})
	return security.SHA256Hex(raw)
}

type ProjectDefects struct {
	Scope DefectAuthority `json:"scope"`
	Items []ProjectDefect `json:"items"`
}

func (d ProjectDefect) Valid(a DefectAuthority) bool {
	if !d.Report.Matches(a) || d.Digest != d.ComputeDigest(a) || d.Version < 1 || len(d.Remedy) > 1500 || len(d.Finding) > 1500 {
		return false
	}
	switch d.State {
	case "REPORTED":
		return d.Version == 1 && d.Remedy == "" && d.Finding == ""
	case "REPAIRED":
		return d.Version%2 == 0 && len(strings.TrimSpace(d.Remedy)) >= 3 && d.Finding == ""
	case "RETURNED", "RESOLVED":
		return d.Version > 1 && d.Version%2 == 1 && len(strings.TrimSpace(d.Remedy)) >= 3 && len(strings.TrimSpace(d.Finding)) >= 3
	}
	return false
}

func (a DefectAuthority) Defects(ctx context.Context, c *httpx.Client, in *ProjectDefectInput, key, before string) (ProjectDefects, error) {
	var env struct{ Data ProjectDefects }
	if c == nil {
		return env.Data, apperrors.Unavailable("Professional defect inspection unavailable.")
	}
	req := httpx.Request{Method: "GET", Path: "/internal/v1/professionals/project-contracts/" + a.Contract.String() + "/defects"}
	if in != nil {
		if !in.Matches(a) || len(key) < 8 || len(key) > 128 || before != "" {
			return env.Data, SupplyConflict()
		}
		req.Method, req.IdempotencyKey, req.Body = "POST", key, *in
	} else if before != "" {
		if id, err := ids.Parse(before); err != nil || id.ValidateV7() != nil || id.String() != before {
			return env.Data, SupplyConflict()
		}
		req.Query = url.Values{"before": {before}}
	}
	if err := c.Do(ctx, req, &env); err != nil {
		return ProjectDefects{}, httpx.ToAppError(err)
	}
	v := env.Data
	if v.Scope != a || v.Items == nil || len(v.Items) > 100 || in != nil && len(v.Items) != 1 {
		return ProjectDefects{}, SupplyConflict()
	}
	for _, d := range v.Items {
		if !d.Valid(a) || before != "" && d.Report.Reference.String() >= before || in != nil && (d.Report != *in || d.Version != 1) {
			return ProjectDefects{}, SupplyConflict()
		}
		before = d.Report.Reference.String()
	}
	return v, nil
}
