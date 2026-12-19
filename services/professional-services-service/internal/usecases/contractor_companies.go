package usecases

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type contractorDossier struct {
	Name         string `json:"registered_name"`
	Registration ids.ID `json:"registration_media_id"`
	Authority    ids.ID `json:"signatory_media_id"`
}

type contractorCompany struct {
	contractorDossier
	ID, Principal ids.ID
	Verification  *ids.ID
	Digest        string
}

func (c contractorCompany) fingerprint() string {
	raw, _ := json.Marshal([]any{c.ID, c.Principal, c.contractorDossier})
	return security.SHA256Hex(raw)
}
func (c contractorCompany) reference() string { return "principal-company:" + c.Digest }

func (s *svc) companyMedia(ctx context.Context, c contractorCompany) error {
	if len(c.Name) < 3 || len(c.Name) > 150 || c.Registration == c.Authority {
		return projectDenied()
	}
	for _, id := range []ids.ID{c.Registration, c.Authority} {
		if id.ValidateV7() != nil {
			return projectDenied()
		}
		m, e := s.rt.MediaMetadata(ctx, id)
		if e != nil {
			return e
		}
		if m.ID != id || m.OwnerDomain != string(platform.DomainProfessionalServices) || m.OwnerID != c.Principal || m.OwnerType != "USER" || m.Class != "VERIFICATION_DOCUMENT" || m.Status != "READY" || m.ScanStatus != "CLEAN" || m.Classification != "DOMAIN_RESTRICTED" {
			return projectDenied()
		}
	}
	return nil
}

// Capture the immutable dossier before the external submission. Retries reuse
// the same company, case keys and purpose-specific evidence.
func (s *svc) registerContractorCompany(w http.ResponseWriter, r *http.Request) {
	var input contractorDossier
	var c contractorCompany
	var credential ids.ID
	pre := func(ctx context.Context) error {
		c = contractorCompany{contractorDossier: input, ID: ids.New(), Principal: domainkit.ActorID(ctx)}
		c.Name = strings.TrimSpace(c.Name)
		c.Digest = c.fingerprint()
		var e error
		credential, e = s.projectCredential(ctx, c.Principal, "PRINCIPAL_CONTRACTOR")
		if e != nil {
			return e
		}
		return s.companyMedia(ctx, c)
	}
	s.rt.CommandWithPre(w, r, "contractor-company.register", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var zero domainkit.Change
		if e := checkPrincipal(ctx, tx, c.Principal, credential); e != nil {
			return zero, e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO professional_contractor_companies(id,principal,registered_name,dossier_digest) VALUES($1,$2,$3,$4)`, c.ID, c.Principal, c.Name, c.Digest); e != nil {
			return zero, e
		}
		tag, e := tx.Exec(ctx, `INSERT INTO professional_company_evidence(company_id,media_id,purpose) VALUES ($1,$2,'BUSINESS_REGISTRATION_DOCUMENT'),($1,$3,'SIGNATORY_AUTHORITY') ON CONFLICT DO NOTHING`, c.ID, c.Registration, c.Authority)
		if e != nil {
			return zero, e
		}
		if tag.RowsAffected() != 2 {
			return zero, projectChanged()
		}
		return companyResult(c, "DRAFT", 201), nil
	})
}

func checkPrincipal(ctx context.Context, db projectReader, actor, credential ids.ID) error {
	var ok bool
	return projectErr(db.QueryRow(ctx, `SELECT true FROM professional_profiles p JOIN domain_accounts a ON a.id=p.account_id
 WHERE p.account_id=$1 AND p.verification_id=$2 AND p.state='VERIFIED' AND p.profession='PRINCIPAL_CONTRACTOR' AND p.expires_at>clock_timestamp() AND a.status='ACTIVE' FOR SHARE OF p,a`, actor, credential).Scan(&ok))
}

func companyResult(c contractorCompany, state string, status int) domainkit.Change {
	return domainkit.Change{Status: status, Body: map[string]any{"id": c.ID, "state": state, "digest": c.Digest}, Audit: &audit.Event{Action: "professional.company." + strings.ToLower(state), TargetType: "contractor_company", TargetID: c.ID}}
}

func readContractorCompany(ctx context.Context, db projectReader, id, principal ids.ID) (contractorCompany, error) {
	var c contractorCompany
	e := db.QueryRow(ctx, `SELECT c.id,c.principal,c.registered_name,c.dossier_digest,c.verification_id,r.media_id,a.media_id
 FROM professional_contractor_companies c JOIN professional_company_evidence r ON r.company_id=c.id AND r.purpose='BUSINESS_REGISTRATION_DOCUMENT'
 JOIN professional_company_evidence a ON a.company_id=c.id AND a.purpose='SIGNATORY_AUTHORITY'
 WHERE c.id=$1 AND c.principal=$2 FOR SHARE OF c`, id, principal).Scan(&c.ID, &c.Principal, &c.Name, &c.Digest, &c.Verification, &c.Registration, &c.Authority)
	if e != nil {
		return c, projectErr(e)
	}
	if c.Digest != c.fingerprint() {
		return c, projectDenied()
	}
	return c, nil
}

func (s *svc) submitContractorCompany(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Digest string `json:"digest"`
	}
	var c contractorCompany
	var credential, verification ids.ID
	pre := func(ctx context.Context) error {
		var err error
		c, err = readContractorCompany(ctx, s.rt.Pool, id, domainkit.ActorID(ctx))
		if err != nil {
			return err
		}
		if c.Verification != nil || c.Digest != input.Digest {
			return projectChanged()
		}
		credential, err = s.projectCredential(ctx, c.Principal, "PRINCIPAL_CONTRACTOR")
		if err != nil {
			return err
		}
		if err = s.companyMedia(ctx, c); err != nil {
			return err
		}
		key := "professional-company:" + id.String()
		post := func(path, suffix string, body, out any) error {
			e := s.verify.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/verifications" + path, IdempotencyKey: key + suffix, Body: body}, out)
			if e != nil {
				return httpx.ToAppError(e)
			}
			return nil
		}
		var env struct {
			Data struct {
				ID ids.ID `json:"verification_id"`
			}
		}
		if err = post("", "", map[string]any{"verification_type": "BUSINESS", "caller_reference": c.reference(), "subject": map[string]any{"subject_type": "BUSINESS", "subject_domain": platform.DomainProfessionalServices, "subject_id": id}, "provider_metadata": map[string]string{"registered_name": c.Name, "principal_account_id": c.Principal.String(), "capacity": "PRINCIPAL_CONTRACTOR"}}, &env); err != nil {
			return err
		}
		verification = env.Data.ID
		if verification.ValidateV7() != nil {
			return projectDenied()
		}
		path := "/" + verification.String() + "/"
		if err = post(path+"evidence", ":registration", map[string]any{"media_id": c.Registration, "evidence_type": "BUSINESS_REGISTRATION_DOCUMENT"}, nil); err != nil {
			return err
		}
		if err = post(path+"evidence", ":authority", map[string]any{"media_id": c.Authority, "evidence_type": "SIGNATORY_AUTHORITY"}, nil); err != nil {
			return err
		}
		if err = post(path+"submit", ":submit", nil, nil); err != nil {
			return err
		}
		return post(path+"process", ":process", nil, nil)
	}
	s.rt.CommandWithPre(w, r, "contractor-company.submit", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var zero domainkit.Change
		if err := checkPrincipal(ctx, tx, c.Principal, credential); err != nil {
			return zero, err
		}
		tag, err := tx.Exec(ctx, `UPDATE professional_contractor_companies SET verification_id=$2,submitted_at=clock_timestamp() WHERE id=$1 AND principal=$3 AND verification_id IS NULL AND dossier_digest=$4`, id, verification, c.Principal, c.Digest)
		if err != nil {
			return zero, err
		}
		if tag.RowsAffected() != 1 {
			return zero, projectChanged()
		}
		return companyResult(c, "SUBMITTED", 202), nil
	})
}

type companyProof struct {
	ID        ids.ID     `json:"verification_id"`
	Type      string     `json:"verification_type"`
	Reference string     `json:"caller_reference"`
	Status    string     `json:"status"`
	Expires   *time.Time `json:"expires_at"`
	Subject   struct {
		Domain platform.Domain `json:"subject_domain"`
		Type   string          `json:"subject_type"`
		ID     ids.ID          `json:"subject_id"`
	} `json:"subject"`
}

func (s *svc) currentCompany(ctx context.Context, c contractorCompany) (companyProof, error) {
	var env struct{ Data companyProof }
	if c.Verification == nil {
		return companyProof{Status: "DRAFT"}, nil
	}
	if s.verify == nil {
		return companyProof{}, apperrors.Unavailable("Company authority is unavailable.")
	}
	if e := s.verify.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/verifications/" + c.Verification.String()}, &env); e != nil {
		return companyProof{}, httpx.ToAppError(e)
	}
	v := env.Data
	if v.ID != *c.Verification || v.Type != "BUSINESS" || v.Reference != c.reference() || v.Subject.Type != "BUSINESS" || v.Subject.Domain != platform.DomainProfessionalServices || v.Subject.ID != c.ID || v.Status == "" {
		return companyProof{}, projectDenied()
	}
	if v.Status == "VERIFIED" && (v.Expires == nil || !v.Expires.After(s.rt.Now())) {
		v.Status = "EXPIRED"
	}
	return v, nil
}

func (s *svc) contractorCompany(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r, "id")
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	c, e := readContractorCompany(ctx, s.rt.Pool, id, domainkit.ActorID(ctx))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	v, e := s.currentCompany(ctx, c)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, map[string]any{"id": id, "digest": c.Digest, "registered_name": c.Name, "state": v.Status, "expires_at": v.Expires})
}
