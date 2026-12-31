package usecases

import (
	"context"
	"net/http"
	"net/url"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type projectEarningsRequest struct {
	Source  platform.Domain `json:"source_domain"`
	Sponsor ids.ID          `json:"sponsor_id"`
	Grant   ids.ID          `json:"grant_id"`
	Charge  ids.ID          `json:"charge_id"`
	Digest  string          `json:"digest"`
}

// A pre-receipt instalment can still be confirmed after the matching
// invoice receipt or accepted service report arrives. Never replace an
// existing receipt or promote an instalment into final acceptance.
func matchesApprovedPayable(c domainkit.ProjectCharge, current domainkit.ProjectPayable) bool {
	if c.Phase == "INSTALLMENT" && c.HandoverDigest == "" && c.Payable.ReceiptDigest == "" {
		current.ReceiptDigest = ""
	}
	return reflect.DeepEqual(c.Payable, current)
}

// Read with the origin's exact tenant and a service principal. A supplier's
// authenticated account can consent to receiving funds, never act as payer.
func (s *svc) approvedProjectCharge(ctx context.Context, in projectEarningsRequest, payee projectPayee) (domainkit.ProjectCharge, error) {
	var env struct{ Data domainkit.ProjectCharge }
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{})
	ctx = requestcontext.WithOrganization(ctx, ids.Nil)
	client, prefix := s.rt.Owner, domainkit.OwnerPrefix
	query := url.Values{"digest": {in.Digest}}
	switch in.Source {
	case platform.DomainIndividualOwner:
		query.Set("sponsor_id", in.Sponsor.String())
	case platform.DomainBusinessOperations:
		client, prefix = s.rt.Business, domainkit.BusinessPrefix
		ctx = requestcontext.WithOrganization(ctx, in.Sponsor)
	case platform.DomainMarketplace:
		client, prefix = s.rt.Projects, domainkit.CustomerProjects
		query.Set("sponsor_id", in.Sponsor.String())
	default:
		return env.Data, missingProject()
	}
	if client == nil {
		return env.Data, apperrors.Unavailable("Project payment approval is unavailable.")
	}
	path := prefix + "/project-authorizations/" + in.Grant.String() + "/charges/" + in.Charge.String()
	if e := client.Do(ctx, httpx.Request{Method: "GET", Path: path, Query: query}, &env); e != nil {
		return env.Data, httpx.ToAppError(e)
	}
	c := env.Data
	if !c.Valid(s.rt.Now()) || c.Mode != domainkit.ProjectInApp || c.Phase == "DEPOSIT" || c.Source != in.Source || c.Sponsor != in.Sponsor ||
		c.ID != in.Charge || c.Grant != in.Grant || c.Contract != payee.contract || c.Digest != in.Digest || c.ScheduleDigest != payee.schedule ||
		!matchesApprovedPayable(c, payee.ProjectPayable) {
		return c, staleProject()
	}
	return c, nil
}

type projectEarningsDB interface {
	querier
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func projectEarningsScope(ctx context.Context, db projectEarningsDB, in projectEarningsRequest, reference ids.ID, lock bool) (projectPayee, saleScope, error) {
	var p projectPayee
	var scope saleScope
	if e := requireStaffStepUp(ctx, db); e != nil {
		return p, scope, e
	}
	p, e := scanProjectPayee(db.QueryRow(ctx, payableProjectSelect+` WHERE p.source_domain=$1 AND p.grant_id=$2 AND p.reference_id=$3 AND p.seller=$4`, in.Source, in.Grant, reference, domainkit.ActorID(ctx)))
	if e != nil {
		return p, scope, e
	}
	if e = financeOwner(ctx, db, p.Workspace); e != nil {
		return p, scope, e
	}
	if p.Kind == domainkit.ProjectTrade {
		scope, e = visitProof(ctx, db, reference, lock)
	} else {
		var scopes []saleScope
		scopes, e = saleScopes(ctx, db, []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: p.listing}}}, lock)
		if e == nil {
			scope = scopes[0]
		}
	}
	if e != nil {
		return p, scope, e
	}
	if p.listing != scope.Product || p.Workspace != scope.Workspace || p.Category != scope.Key {
		return p, scope, staleProject()
	}
	return p, scope, nil
}

// Payment owns the wallet and verifies the attestation. The charge ID is
// the idempotent authority ID even if the registration response is lost.
func (s *svc) projectEarnings(w http.ResponseWriter, r *http.Request) {
	ref, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input projectEarningsRequest
	var charge domainkit.ProjectCharge
	var scope saleScope
	var wallet earningWallet
	var proof financialAttestation
	var net int64
	pre := func(ctx context.Context) error {
		if input.Charge.ValidateV7() != nil || input.Grant.ValidateV7() != nil || input.Sponsor.ValidateV7() != nil || len(input.Digest) != 64 {
			return staleProject()
		}
		if s.payment == nil || s.verify == nil {
			return apperrors.Unavailable("Payment or verification is unavailable.")
		}
		payee, legal, err := projectEarningsScope(ctx, s.rt.Pool, input, ref, false)
		if err != nil {
			return err
		}
		scope = legal
		var exists bool
		if err = s.rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM project_earnings_authorities WHERE charge_id=$1)", input.Charge).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return staleProject()
		}
		charge, err = s.approvedProjectCharge(ctx, input, payee)
		if err != nil {
			return err
		}
		role, component := vendorRole, "GOODS"
		if payee.Kind == domainkit.ProjectTrade {
			role, component = Role, "MILESTONE"
		}
		checks, err := s.verifyScopes(ctx, saleChecks{[]saleScope{scope}, charge.Expires}, role)
		if err != nil {
			return err
		}
		if checks.validUntil.Before(charge.Expires) || !charge.Valid(s.rt.Now()) {
			return staleProject()
		}
		net = charge.Amount - charge.Tax - charge.Fee
		return s.registerVendorEarnings(ctx, scope, payee.Workspace, charge.ID, charge.Expires, net, charge.BusinessRef(), component, charge.Digest, &wallet, &proof)
	}
	s.rt.CommandWithPre(w, r, "project.earnings", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		payee, current, err := projectEarningsScope(ctx, tx, input, ref, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if scope != current || !matchesApprovedPayable(charge, payee.ProjectPayable) || payee.contract != charge.Contract ||
			payee.schedule != charge.ScheduleDigest || !charge.Valid(s.rt.Now()) {
			return domainkit.Change{}, staleProject()
		}
		tag, err := tx.Exec(ctx, `INSERT INTO project_earnings_authorities
   (charge_id,source_domain,sponsor_id,grant_id,request_id,reference_id,workspace_id,seller,charge_digest,wallet_ref,proof_ref,net_minor,expires_at)
   SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13 WHERE $13::timestamptz>clock_timestamp() ON CONFLICT DO NOTHING`,
			charge.ID, charge.Source, charge.Sponsor, charge.Grant, payee.Request, ref, payee.Workspace, payee.Seller, charge.Digest, wallet.ID, proof.ID, net, charge.Expires)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		return domainkit.Change{Body: map[string]any{"authority_id": charge.ID, "digest": charge.Digest, "earnings_ready": true}, Audit: &audit.Event{Action: "project.earnings", TargetType: "project_charge", TargetID: charge.ID}}, nil
	})
}

// projectPayment is an approved payment for one order or visit. It carries
// what the seller sends back to confirm it, and never the payer's identity.
type projectPayment struct {
	Source   platform.Domain `json:"source_domain"`
	Sponsor  ids.ID          `json:"sponsor_id"`
	Grant    ids.ID          `json:"grant_id"`
	Charge   ids.ID          `json:"charge_id"`
	Digest   string          `json:"digest"`
	Phase    string          `json:"phase"`
	Amount   int64           `json:"amount_minor"`
	Net      int64           `json:"net_minor"`
	Currency string          `json:"currency"`
	Expires  time.Time       `json:"expires_at"`
	State    string          `json:"state"`
}

// projectPayments shows the seller which approved payments wait for them.
func (s *svc) projectPayments(w http.ResponseWriter, r *http.Request) {
	ref, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	p, e := scanProjectPayee(s.rt.Pool.QueryRow(ctx, payableProjectSelect+` WHERE p.reference_id=$1 AND p.seller=$2`, ref, domainkit.ActorID(ctx)))
	if e == nil {
		e = financeOwner(ctx, s.rt.Pool, p.Workspace)
	}
	if e == nil && s.rt.Projects == nil {
		e = apperrors.Unavailable("Project payment approval is unavailable.")
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var env struct {
		Data struct {
			Items []domainkit.ProjectCharge `json:"items"`
		} `json:"data"`
	}
	own := requestcontext.WithOrganization(requestcontext.WithActor(ctx, requestcontext.Actor{}), ids.Nil)
	if e = s.rt.Projects.Do(own, httpx.Request{Method: "GET", Path: domainkit.ProjectPaymentsAwaited + "/" + ref.String()}, &env); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	list := []projectPayment{}
	for _, c := range env.Data.Items {
		if c.Contract != p.contract || c.ScheduleDigest != p.schedule || !matchesApprovedPayable(c, p.ProjectPayable) {
			continue
		}
		x := projectPayment{c.Source, c.Sponsor, c.Grant, c.ID, c.Digest, c.Phase, c.Amount, c.Amount - c.Tax - c.Fee, c.Payable.Currency, c.Expires, "AWAITING_YOU"}
		var done bool
		if e = s.rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM project_earnings_authorities WHERE charge_id=$1)", c.ID).Scan(&done); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		if done {
			x.State = "CONFIRMED"
		}
		list = append(list, x)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteData(w, http.StatusOK, map[string]any{"items": list})
}
