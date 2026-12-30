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
	case platform.DomainMarketplace:
		client, prefix = s.rt.Projects, domainkit.CustomerProjects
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

type projectProofs struct {
	company                                           companyProof
	contractor, inspector, designer, designCredential ids.ID
}
type projectReader interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

// The property source has confirmed acceptance. Bind its exact report to
// the Professional appointment or immutable Owner engagement submission.
func designAuthor(ctx context.Context, db projectReader, g domainkit.ProjectGrant) (ids.ID, string, error) {
	if g.DesignAppointment == nil {
		return ids.Nil, "", projectDenied()
	}
	var account, report ids.ID
	var role string
	var e error
	if g.Source == platform.DomainBusinessOperations {
		e = db.QueryRow(ctx, `SELECT a.professional_account_id,p.profession,a.report_reference
 FROM appointments a JOIN professional_profiles p ON p.account_id=a.professional_account_id AND p.profession=a.kind
 JOIN domain_accounts d ON d.id=p.account_id AND d.status='ACTIVE'
 WHERE a.business_appointment_id=$1 AND a.property_id=$2 AND a.kind IN ('ARCHITECT','ENGINEER')
 AND a.state='COMPLETED' AND a.business_state='COMPLETED' AND a.report_reference IS NOT NULL FOR SHARE OF a,p,d`, *g.DesignAppointment, g.Property).Scan(&account, &role, &report)
	} else if g.Source == platform.DomainIndividualOwner {
		e = db.QueryRow(ctx, `SELECT a.professional_account_id,p.profession,(u.body->>'report_media_id')::uuid
 FROM owner_engagements a JOIN professional_profiles p ON p.account_id=a.professional_account_id
 JOIN domain_accounts d ON d.id=p.account_id AND d.status='ACTIVE'
 JOIN owner_engagement_updates u ON u.engagement_id=a.id AND u.created_by=a.professional_account_id AND u.update_type='REPORT'
 WHERE a.owner_appointment_id=$1 AND a.property_id=$2 AND a.sale_id IS NULL AND a.status='ACCEPTED'
 AND a.purpose IN ('OTHER','SURVEY') AND p.profession IN ('ARCHITECT','ENGINEER')
 AND u.body->>'report_signed'='true' AND u.body->>'report_media_id' IS NOT NULL
 ORDER BY u.created_at DESC,u.id DESC LIMIT 1 FOR SHARE OF a,p,d`, *g.DesignAppointment, g.Property).Scan(&account, &role, &report)
	} else if g.Source == platform.DomainMarketplace {
		// A customer's design is the signed and delivered report of a mandate
		// that named this project. Its architect or engineer signed it.
		e = db.QueryRow(ctx, `SELECT p.account_id,p.profession,r.id
 FROM mandates m JOIN reports r ON r.mandate_id=m.id AND r.state='SIGNED' AND r.delivered_at IS NOT NULL AND (r.valid_until IS NULL OR r.valid_until>=current_date)
 JOIN report_signatures x ON x.report_id=r.id AND x.manifest_digest=r.manifest_digest
 JOIN professional_profiles p ON p.account_id=x.account_id AND p.profession IN ('ARCHITECT','ENGINEER')
 JOIN domain_accounts d ON d.id=p.account_id AND d.status='ACTIVE'
 WHERE m.id=$1 AND m.party_domain='marketplace' AND m.project_ref=$2 AND m.provider_accepted_at IS NOT NULL AND m.state NOT IN ('PENDING','TERMINATED')
 ORDER BY r.signed_at DESC,r.id DESC,x.created_at,x.id LIMIT 1 FOR SHARE OF m,r,p,d`, *g.DesignAppointment, g.Project).Scan(&account, &role, &report)
	} else {
		return ids.Nil, "", projectDenied()
	}
	if e != nil {
		return ids.Nil, "", projectErr(e)
	}
	if account == g.Contractor || account == g.Inspector || !g.MatchesDesign(report) {
		return ids.Nil, "", projectDenied()
	}
	return account, role, nil
}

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
	if g.Company != nil {
		c, err := readContractorCompany(ctx, s.rt.Pool, *g.Company, g.Contractor)
		if err != nil {
			return p, err
		}
		p.company, err = s.currentCompany(ctx, c)
		if err != nil {
			return p, err
		}
		if p.company.Status != "VERIFIED" {
			return p, projectDenied()
		}
	}
	p.inspector, e = s.projectCredential(ctx, g.Inspector, "INSPECTOR")
	if e == nil && g.DesignAppointment != nil {
		var role string
		p.designer, role, e = designAuthor(ctx, s.rt.Pool, g)
		if e == nil {
			p.designCredential, e = s.projectCredential(ctx, p.designer, role)
		}
	}
	return p, e
}
func (p projectProofs) check(ctx context.Context, db projectReader, g domainkit.ProjectGrant) error {
	var ok bool
	if g.Company != nil {
		c, e := readContractorCompany(ctx, db, *g.Company, g.Contractor)
		if e != nil {
			return e
		}
		if c.Verification == nil || p.company.Status != "VERIFIED" || p.company.ID != *c.Verification || p.company.Reference != c.reference() || p.company.Expires == nil {
			return projectDenied()
		}
		if e = db.QueryRow(ctx, "SELECT true WHERE $1::timestamptz>clock_timestamp()", *p.company.Expires).Scan(&ok); e != nil {
			return projectErr(e)
		}
	}
	if g.DesignAppointment != nil {
		author, _, e := designAuthor(ctx, db, g)
		if e != nil {
			return e
		}
		if p.designer != author {
			return projectDenied()
		}
		if e = db.QueryRow(ctx, `SELECT true FROM professional_profiles WHERE account_id=$1 AND verification_id=$2 AND state='VERIFIED' AND expires_at>clock_timestamp() FOR SHARE`, author, p.designCredential).Scan(&ok); e != nil {
			return projectErr(e)
		}
	}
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
	caller, e := domainkit.RequireCaller(ctx, platform.IndividualOwnerService, platform.BusinessOperationsService, platform.PropertyOperationsService, platform.ArtisanService)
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
	domain := domainkit.ProjectSourceOf(caller.Service)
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
