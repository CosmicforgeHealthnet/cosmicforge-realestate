package core

import (
	"net/http"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// CaseEvidence is one file attached to a verification case.
type CaseEvidence struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
	Kind    string `json:"kind" schema:"required,format=code"`
}

// CaseRequest opens a case; this service never decides one.
type CaseRequest struct {
	Key, Type, SubjectType, Reference string
	Subject                           ids.ID
	Metadata                          map[string]string
	Evidence                          []CaseEvidence
}

// OpenCase creates, evidences, submits and dispatches a case. Every step has
// a stable key, so a retry after a timeout continues the same case.
func (c *C) OpenCase(q CaseRequest) (ids.ID, error) {
	files := make([]ids.ID, len(q.Evidence))
	for i, e := range q.Evidence {
		files[i] = e.MediaID
	}
	if err := c.E.RT.VerifyEvidence(c, c.P.Account, files); err != nil {
		return ids.Nil, err
	}
	post := func(path, step string, body, out any) error {
		err := c.E.Call(c, Remote{Client: c.E.Verification, Name: "The Verification Service", Method: http.MethodPost, Path: "/internal/v1/verifications" + path, Key: q.Key + step, Body: body, Actor: c.P.Account}, out)
		if err != nil {
			return httpx.ToAppError(err)
		}
		return nil
	}
	var created struct {
		ID ids.ID `json:"verification_id"`
	}
	if err := post("", "", map[string]any{"verification_type": q.Type, "caller_reference": q.Reference, "subject": map[string]any{"subject_type": q.SubjectType, "subject_domain": platform.DomainProfessionalServices, "subject_id": q.Subject}, "provider_metadata": q.Metadata}, &created); err != nil {
		return ids.Nil, err
	}
	if created.ID.ValidateV7() != nil {
		return ids.Nil, Unavailable("The Verification Service")
	}
	path := "/" + created.ID.String()
	for _, e := range q.Evidence {
		if err := post(path+"/evidence", ":evidence:"+e.MediaID.String(), map[string]any{"media_id": e.MediaID, "evidence_type": e.Kind}, nil); err != nil {
			return ids.Nil, err
		}
	}
	if err := post(path+"/submit", ":submit", nil, nil); err != nil {
		return ids.Nil, err
	}
	return created.ID, post(path+"/process", ":process", nil, nil)
}

// Outcome is a decided case.
type Outcome struct {
	State     string // UNDER_REVIEW, VERIFIED, REJECTED or EXPIRED
	ExpiresAt *time.Time
}

// ReadCase reads the authoritative decision and accepts it only for the
// exact case, type, subject and reference this service submitted.
func (c *C) ReadCase(id ids.ID, kind string, subject ids.ID, reference string) (Outcome, error) {
	var v struct {
		ID        ids.ID     `json:"verification_id"`
		Type      string     `json:"verification_type"`
		Reference string     `json:"caller_reference"`
		Status    string     `json:"status"`
		ExpiresAt *time.Time `json:"expires_at"`
		Subject   struct {
			Domain platform.Domain `json:"subject_domain"`
			ID     ids.ID          `json:"subject_id"`
		} `json:"subject"`
	}
	if err := c.E.Call(c, Remote{Client: c.E.Verification, Name: "The Verification Service", Method: http.MethodGet, Path: "/internal/v1/verifications/" + id.String()}, &v); err != nil {
		return Outcome{}, httpx.ToAppError(err)
	}
	if v.ID != id || v.Type != kind || v.Reference != reference || v.Subject.Domain != platform.DomainProfessionalServices || v.Subject.ID != subject {
		return Outcome{}, Denied("VERIFICATION_MISMATCH", "The verification case is for a different subject or evidence.")
	}
	o := Outcome{State: "UNDER_REVIEW", ExpiresAt: v.ExpiresAt}
	switch v.Status {
	case "VERIFIED":
		o.State = "VERIFIED"
		if v.ExpiresAt == nil || !v.ExpiresAt.After(c.Now()) {
			o.State = "EXPIRED"
		}
	case "REJECTED", "EXPIRED":
		o.State = v.Status
	}
	return o, nil
}
