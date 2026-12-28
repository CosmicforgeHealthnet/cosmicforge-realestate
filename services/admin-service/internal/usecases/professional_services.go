package usecases

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Professional Services oversight. professional-services-service owns every
// record and checks every decision; Admin contributes a named, authorised
// person. The routes below are the whole surface: nothing else of that
// service can be reached from here.

const professionalPrefix = "/professional-services"

func (s *svc) professionals() (*httpx.Client, error) {
	c := s.deps.Subjects[platform.ProfessionalServicesService]
	if c == nil {
		return nil, apperrors.Unavailable("professional-services-service is not configured.")
	}
	return c, nil
}

// professionalPath maps a declared route to its counterpart.
func professionalPath(r *http.Request) (string, error) {
	if chi.URLParam(r, "id") != "" {
		if _, err := pathID(r, "id"); err != nil {
			return "", err
		}
	}
	_, path, ok := strings.Cut(r.URL.Path, professionalPrefix)
	if !ok {
		return "", apperrors.NotFound("ROUTE_NOT_FOUND", "The requested route does not exist.")
	}
	return "/internal/v1/professionals" + path, nil
}

type passed struct {
	Data json.RawMessage `json:"data"`
}

// readProfessionals shows records of professional-services-service.
func (s *svc) readProfessionals(w http.ResponseWriter, r *http.Request) {
	path, err := professionalPath(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	c, err := s.professionals()
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var out passed
	if err = c.Do(r.Context(), httpx.Request{Method: http.MethodGet, Path: path, Query: r.URL.Query()}, &out); err != nil {
		domainkit.Fail(w, r, httpx.ToAppError(err))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteData(w, http.StatusOK, out.Data)
}

// decideProfessionals sends one decision after a fresh second factor. The
// owning service validates it and stores who decided; Admin keeps the audit.
func (s *svc) decideProfessionals(w http.ResponseWriter, r *http.Request) {
	path, err := professionalPath(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	in := map[string]any{}
	var out passed
	pre := func(ctx context.Context) error {
		c, err := s.professionals()
		if err != nil {
			return err
		}
		if err = s.stepUp(ctx, r); err != nil {
			return err
		}
		if err = c.Do(ctx, httpx.Request{Method: http.MethodPost, Path: path, IdempotencyKey: "admin:" + domainkit.ActorID(ctx).String() + ":" + r.Header.Get("Idempotency-Key"), Body: in}, &out); err != nil {
			return httpx.ToAppError(err)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "professionals:"+path, &in, pre, func(ctx context.Context, _ pgx.Tx) (domainkit.Change, error) {
		target, err := ids.ParseV7(chi.URLParam(r, "id"))
		for _, k := range []string{"target_id", "subject_id", "id"} {
			if raw, ok := in[k].(string); err != nil && ok {
				target, err = ids.ParseV7(raw)
			}
		}
		if err != nil { // the decision makes something new
			target = ids.New()
		}
		ref, _ := in["decision_reference"].(string)
		if ref == "" {
			ref, _ = in["reference"].(string)
		}
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "professionals.decided", TargetType: "professional_decision", TargetID: target, Changes: map[string]any{"route": strings.TrimPrefix(path, "/internal/v1"), "decision_reference": ref}}}, nil
	})
}

// payoutDossier is what a withdrawal approval is based on.
type payoutDossier struct {
	ID              ids.ID   `json:"id"`
	State           string   `json:"state"`
	AmountMinor     int64    `json:"amount_minor"`
	Currency        string   `json:"currency"`
	LineID          ids.ID   `json:"line_id"`
	WalletID        ids.ID   `json:"wallet_id"`
	PayoutAccountID ids.ID   `json:"payout_account_id"`
	ApprovalChain   string   `json:"approval_chain_ref"`
	BusinessRef     string   `json:"branch_project_ref"`
	MandateRef      string   `json:"work_mandate_ref"`
	Approvers       []string `json:"approvers"`
	ApprovalID      *ids.ID  `json:"approval_id"`
}

func (d payoutDossier) attributes() map[string]any {
	return map[string]any{"line_id": d.LineID.String(), "wallet_id": d.WalletID.String(), "payout_account_id": d.PayoutAccountID.String(), "approval_chain_ref": d.ApprovalChain, "branch_project_ref": d.BusinessRef, "work_mandate_ref": d.MandateRef, "currency": d.Currency}
}

func (s *svc) payoutDossier(ctx context.Context, id string) (payoutDossier, error) {
	var out struct {
		Data payoutDossier `json:"data"`
	}
	c, err := s.professionals()
	if err != nil {
		return out.Data, err
	}
	if err = c.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/professionals/payouts/" + id}, &out); err != nil {
		return out.Data, httpx.ToAppError(err)
	}
	if out.Data.ID.String() != id {
		return out.Data, apperrors.Conflict("CASE_SOURCE_INVALID", "The payout of the source does not match.")
	}
	return out.Data, nil
}

// openPayoutCase starts the review of a payout that the practice approved.
func (s *svc) openPayoutCase(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var d payoutDossier
	pre := func(ctx context.Context) (err error) {
		if d, err = s.payoutDossier(ctx, id.String()); err == nil && (d.State != "APPROVED" || d.ApprovalID != nil) {
			err = apperrors.Conflict("PAYOUT_NOT_READY", "This payout does not wait for a withdrawal approval.")
		}
		return err
	}
	s.rt.CommandWithPre(w, r, "professionals.payout.review", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		cid, ref, source := ids.New(), "professional_payout:"+id.String(), string(platform.ProfessionalServicesService)
		tag, err := tx.Exec(ctx, `INSERT INTO review_cases(id,kind,source_service,source_reference,title,summary,amount_minor,currency,attributes,state) VALUES($1,'PAYOUT_APPROVAL',$2,$3,'Professional payout','',$4,$5,$6,'OPEN') ON CONFLICT (source_service,source_reference,kind) DO NOTHING`, cid, source, ref, d.AmountMinor, d.Currency, d.attributes())
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			c, err := scanCase(tx.QueryRow(ctx, `SELECT `+caseColumns+` FROM review_cases WHERE source_service=$1 AND source_reference=$2 AND kind='PAYOUT_APPROVAL'`, source, ref))
			return domainkit.Change{Body: c}, err
		}
		ch, err := s.caseChange(ctx, tx, cid, "case.opened", "OPEN")
		ch.Status = http.StatusCreated
		return ch, err
	})
}

// enforceProfessionals applies a payout decision. The facts are read again,
// so a changed destination, line or amount needs a new review.
func (s *svc) enforceProfessionals(ctx context.Context, c Case, outcome, rationale string, step int64, decider ids.ID) (bool, error) {
	if c.SourceService != string(platform.ProfessionalServicesService) || c.Kind != "PAYOUT_APPROVAL" {
		return false, nil
	}
	id, ok := pmRef(c.SourceReference, "professional_payout")
	if !ok || c.ProposedBy == nil || c.AmountMinor == nil || c.Currency == nil {
		return true, apperrors.Conflict("CASE_SOURCE_INVALID", "The payout reference is invalid.")
	}
	client, err := s.professionals()
	if err != nil {
		return true, err
	}
	key := "admin-case:" + c.ID.String()
	if outcome == "APPROVED" {
		d, err := s.payoutDossier(ctx, id)
		if err != nil {
			return true, err
		}
		same := d.State == "APPROVED" && d.AmountMinor == *c.AmountMinor && d.Currency == *c.Currency
		for k, v := range d.attributes() {
			same = same && c.Attributes[k] == v
		}
		if !same {
			return true, apperrors.Conflict("PAYOUT_CHANGED", "The payout changed after the review. Return the case.")
		}
		if s.deps.Payment == nil {
			return true, apperrors.Unavailable("payment-service is not configured.")
		}
		// The approval id is the case id: a retried decision records the same approval.
		approval := map[string]any{"approval_id": c.ID, "line_id": d.LineID, "wallet_id": d.WalletID, "payout_account_id": d.PayoutAccountID, "amount_minor": d.AmountMinor,
			"approval_chain_ref": d.ApprovalChain, "branch_project_ref": d.BusinessRef, "work_mandate_ref": d.MandateRef,
			"step_up_ref": fmt.Sprintf("admin-totp:%s:%d", decider, step), "risk_ref": key, "approvers": []string{c.ProposedBy.String(), decider.String()}, "expires_at": c.CreatedAt.UTC().Add(30 * 24 * time.Hour).Truncate(time.Second)}
		if err := s.deps.Payment.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/withdrawal-approvals", IdempotencyKey: key, Body: approval}, nil); err != nil {
			return true, httpx.ToAppError(err)
		}
	}
	if err = client.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/professionals/payouts/" + id + "/approval", IdempotencyKey: key, Body: map[string]any{"approval_id": c.ID, "approve": outcome == "APPROVED", "reason": rationale}}, nil); err != nil {
		return true, httpx.ToAppError(err)
	}
	return true, nil
}
