package usecases

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

func projectDenied() error {
	return apperrors.PermissionDenied("A current project grant, independent inspector and verified contractor are required.")
}
func projectChanged() error {
	return apperrors.Conflict("PROJECT_CHANGED", "Refresh the approved contract, schedule and version.")
}
func projectErr(e error) error {
	if errors.Is(e, pgx.ErrNoRows) {
		return projectDenied()
	}
	return e
}
func (s *svc) projectSource(source platform.Domain, id ids.ID) (*httpx.Client, string, error) {
	var client *httpx.Client
	var prefix string
	switch source {
	case platform.DomainIndividualOwner:
		client, prefix = s.rt.Owner, "/internal/v1/owner"
	case platform.DomainBusinessOperations:
		client, prefix = s.rt.Business, "/internal/v1/business-supply"
	default:
		return nil, "", projectDenied()
	}
	if client == nil {
		return nil, "", apperrors.Unavailable("The source project authority is unavailable.")
	}
	return client, prefix + "/project-authorizations/" + id.String(), nil
}
func (s *svc) projectGrant(ctx context.Context, source platform.Domain, id ids.ID) (domainkit.ProjectGrant, error) {
	var env struct{ Data domainkit.ProjectGrant }
	client, path, e := s.projectSource(source, id)
	if e != nil {
		return env.Data, e
	}
	if e = client.Do(ctx, httpx.Request{Method: "GET", Path: path}, &env); e != nil {
		return env.Data, httpx.ToAppError(e)
	}
	g := env.Data
	if g.ID != id || g.Source != source || !g.Valid(s.rt.Now()) {
		return g, projectDenied()
	}
	return g, nil
}

type projectProofs struct{ contractor, inspector ids.ID }

func (s *svc) projectCredential(ctx context.Context, account ids.ID, role string) (ids.ID, error) {
	p, e := s.profile(ctx, s.rt.Pool, account)
	if e != nil {
		return ids.Nil, e
	}
	if p.Profession != role || p.VerificationID == nil || p.State != "VERIFIED" || p.ExpiresAt == nil || !p.ExpiresAt.After(s.rt.Now()) {
		return ids.Nil, projectDenied()
	}
	if s.verify == nil {
		return ids.Nil, apperrors.Unavailable("Credential checks unavailable.")
	}
	var env struct {
		Data struct {
			ID        ids.ID    `json:"verification_id"`
			Type      string    `json:"verification_type"`
			Reference string    `json:"caller_reference"`
			Status    string    `json:"status"`
			Expires   time.Time `json:"expires_at"`
			Subject   struct {
				Domain platform.Domain `json:"subject_domain"`
				Type   string          `json:"subject_type"`
				ID     ids.ID          `json:"subject_id"`
			} `json:"subject"`
		}
	}
	if e = s.verify.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/verifications/" + p.VerificationID.String()}, &env); e != nil {
		return ids.Nil, httpx.ToAppError(e)
	}
	v := env.Data
	if v.ID != *p.VerificationID || v.Type != "PROFESSIONAL_CREDENTIAL" || v.Reference != "professional:"+account.String() || v.Status != "VERIFIED" || !v.Expires.After(s.rt.Now()) || v.Subject.Type != "PROFESSIONAL" || v.Subject.Domain != platform.DomainProfessionalServices || v.Subject.ID != account {
		return ids.Nil, projectDenied()
	}
	return v.ID, nil
}
func (s *svc) projectProfiles(ctx context.Context, g domainkit.ProjectGrant) (projectProofs, error) {
	var p projectProofs
	var e error
	p.contractor, e = s.projectCredential(ctx, g.Contractor, "PRINCIPAL_CONTRACTOR")
	if e != nil {
		return p, e
	}
	p.inspector, e = s.projectCredential(ctx, g.Inspector, "INSPECTOR")
	return p, e
}
func (p projectProofs) check(ctx context.Context, db interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, g domainkit.ProjectGrant) error {
	var ok bool
	e := db.QueryRow(ctx, `SELECT true FROM professional_profiles c JOIN domain_accounts a ON a.id=c.account_id
 JOIN professional_profiles i ON i.account_id=$2 JOIN domain_accounts b ON b.id=i.account_id
 WHERE c.account_id=$1 AND c.profession='PRINCIPAL_CONTRACTOR' AND i.profession='INSPECTOR'
 AND c.state='VERIFIED' AND i.state='VERIFIED' AND c.verification_id=$3 AND i.verification_id=$4
 AND least(c.expires_at,i.expires_at,$5::timestamptz)>clock_timestamp() AND c.expires_at IS NOT NULL AND i.expires_at IS NOT NULL
 AND a.status='ACTIVE' AND b.status='ACTIVE' FOR SHARE OF c,i,a,b`, g.Contractor, g.Inspector, p.contractor, p.inspector, g.Expires).Scan(&ok)
	return projectErr(e)
}

// Only the matching source can inspect a proposed approval. A Provider
// readback additionally needs the source's live approval of this exact BOQ.
func (s *svc) projectReadback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caller, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.ArtisanService)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var p domainkit.ProjectSchedule
	e = s.rt.Pool.QueryRow(ctx, `SELECT b.schedule FROM professional_supply_contracts c JOIN professional_supply_boq b ON b.contract_id=c.id AND b.revision=c.boq_version WHERE c.id=$1 AND c.state='APPROVED' AND c.expires_at>clock_timestamp()`, id).Scan(&p)
	if e != nil {
		domainkit.Fail(w, r, projectErr(e))
		return
	}
	g := p.Grant
	domain, _ := platform.DomainForService(caller.Service)
	if !p.Valid(s.rt.Now()) || g.Contract != id || caller.Service != platform.ArtisanService && domain != g.Source {
		domainkit.Fail(w, r, projectDenied())
		return
	}
	if caller.Service == platform.ArtisanService {
		client, path, err := s.projectSource(g.Source, g.ID)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var env struct{ Data domainkit.ProjectSchedule }
		if err = client.Do(ctx, httpx.Request{Method: "GET", Path: path + "/schedule", Query: url.Values{"digest": {p.Digest}}}, &env); err != nil {
			domainkit.Fail(w, r, httpx.ToAppError(err))
			return
		}
		if !env.Data.Valid(s.rt.Now()) || env.Data.Digest != p.Digest {
			domainkit.Fail(w, r, projectDenied())
			return
		}
	}
	proofs, e := s.projectProfiles(ctx, g)
	if e == nil {
		e = proofs.check(ctx, s.rt.Pool, g)
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, p)
}
