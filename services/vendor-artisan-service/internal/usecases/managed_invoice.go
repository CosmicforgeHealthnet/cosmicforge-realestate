package usecases

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/money"
	"github.com/jackc/pgx/v5"
)

type materialRate struct {
	Categories []domainkit.CategoryRate `json:"category_rates,omitempty"`
	Component  string                   `json:"component"`
	Bearer     string                   `json:"bearer"`
	Base       string                   `json:"base"`
	Rate       money.Rate               `json:"rate"`
}
type materialPolicy struct {
	ID           ids.ID         `json:"policy_id"`
	Key          string         `json:"policy_key"`
	Product      string         `json:"product"`
	Contract     string         `json:"contract_type"`
	Jurisdiction string         `json:"jurisdiction"`
	Currency     string         `json:"currency"`
	Version      string         `json:"version"`
	Active       bool           `json:"active"`
	From         time.Time      `json:"effective_from"`
	Until        *time.Time     `json:"effective_until"`
	Schedules    []string       `json:"schedules"`
	Taxes        []materialRate `json:"component_taxes"`
	Fees         []materialRate `json:"component_fees"`
	Custody      bool           `json:"requires_custody"`
}

func (p materialPolicy) priceComponent(i *domainkit.SupplyInvoice, subtotal int64, now time.Time, key, contract, component string) error {
	if !p.Active || p.From.IsZero() || p.From.After(now) || p.ID.ValidateV7() != nil || p.Key != key || p.Contract != contract || p.Product != component || p.Jurisdiction != "NG" || p.Currency != "NGN" || p.Version == "" || !slices.Contains(p.Schedules, "ONE_TIME") || len(p.Taxes) != 1 || len(p.Fees) > 1 || subtotal <= 0 {
		return staleManaged()
	}
	if p.Until != nil && p.Until.Before(i.Expires) {
		i.Expires = p.Until.UTC()
	}
	if !i.Expires.After(now) {
		return staleManaged()
	}
	charge := func(r materialRate, bearer string) (int64, error) {
		if r.Component != component || r.Base != "COMPONENT_GROSS" || r.Bearer != bearer {
			return 0, staleManaged()
		}
		n, e := r.Rate.Apply(subtotal)
		if e != nil || n < 0 || n > subtotal {
			return 0, staleManaged()
		}
		return n, nil
	}
	tax, e := charge(p.Taxes[0], "PAYER")
	if e != nil || tax != i.Tax {
		return staleManaged()
	}
	if len(p.Fees) == 1 {
		i.Fee, e = charge(p.Fees[0], "BENEFICIARY")
		if e != nil || i.Fee >= subtotal {
			return staleManaged()
		}
	}
	i.Policy, i.Revision, i.Custody, i.Amount, i.Currency = p.ID, p.Version, p.Custody, subtotal+tax, p.Currency
	i.Digest = i.ComputeDigest()
	return nil
}

// Issue only on a fully accepted delivery. Payment owns the wallet,
// attestation and fee policy. No caller-supplied recipient is accepted.
func (s *svc) issueSupplyInvoice(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		Version int64 `json:"version"`
	}
	i := domainkit.SupplyInvoice{Order: id}
	var workspace, delivery ids.ID
	var q domainkit.CommerceQuote
	var checks saleChecks
	var wallet earningWallet
	var proof financialAttestation
	pre := func(ctx context.Context) error {
		if s.payment == nil || s.verify == nil {
			return apperrors.Unavailable("Payment or verification is unavailable.")
		}
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		var line domainkit.QuotedLine
		var decided time.Time
		e := s.rt.Pool.QueryRow(ctx, `SELECT s.command_id,s.workspace_id,s.digest,s.tax_minor,s.snapshot,d.id,d.digest,d.decided_at
 FROM managed_supply_requests s JOIN managed_supply_deliveries d ON d.request_id=s.id AND d.version=s.version-1
 JOIN provider_workspace_memberships m ON m.workspace_id=s.workspace_id
 WHERE s.id=$1 AND s.version=$2 AND m.account_id=$3 AND m.membership='OWNER' AND d.decision='ACCEPT'
 AND s.state='ACCEPTED' AND NOT EXISTS(SELECT FROM managed_supply_invoices WHERE request_id=s.id)`, id, in.Version, domainkit.ActorID(ctx)).Scan(&i.Command, &workspace, &i.SourceDigest, &i.Tax, &line, &delivery, &i.Delivery, &decided)
		if e != nil {
			return managedError(e)
		}
		i.Expires = decided.UTC().AddDate(0, 0, 1)
		q = domainkit.CommerceQuote{Expires: i.Expires, Lines: []domainkit.QuotedLine{line}}
		checks, e = s.verifySale(ctx, q)
		if e != nil {
			return e
		}
		if len(checks.scopes) != 1 || checks.scopes[0].Workspace != workspace {
			return staleManaged()
		}
		if checks.validUntil.Before(i.Expires) {
			i.Expires = checks.validUntil.UTC().Truncate(time.Microsecond)
		}
		key, contract := "VENDOR_GOODS", "READY_STOCK"
		if line.Wholesale {
			if line.Book == nil || line.Book.ValidateV7() != nil {
				return staleManaged()
			}
			i.WholesaleBook = line.Book
			key, contract = "VENDOR_WHOLESALE", "WHOLESALE"
		}
		policy, e := postFinancial[materialPolicy](ctx, s.payment, "financial-policies/resolve", "", map[string]any{"policy_key": key, "currency": "NGN", "jurisdiction": "NG", "contract_type": contract, "product": "GOODS", "effective_at": s.rt.Now().UTC()})
		if e != nil {
			return e
		}
		if e = policy.priceComponent(&i, line.Amount, s.rt.Now(), key, contract, "GOODS"); e != nil {
			return e
		}
		return s.registerVendorEarnings(ctx, checks.scopes[0], workspace, id, i.Expires, line.Amount-i.Fee, "property-supply:"+id.String(), "GOODS", delivery.String(), &wallet, &proof)
	}
	s.rt.CommandWithPre(w, r, "managed-supply.invoice", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := checks.lock(ctx, tx, q); e != nil {
			return domainkit.Change{}, e
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		seller := domainkit.ActorID(ctx)
		tag, e := tx.Exec(ctx, `UPDATE managed_supply_requests s SET version=version+1 WHERE id=$1 AND version=$2 AND state='ACCEPTED' AND digest=$3 AND $4::timestamptz>clock_timestamp()
 AND EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=s.workspace_id AND m.account_id=$5 AND m.membership='OWNER' FOR SHARE)`, id, in.Version, i.SourceDigest, i.Expires, seller)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleManaged()
		}
		_, e = tx.Exec(ctx, "INSERT INTO managed_supply_invoices(request_id,delivery_id,wallet_ref,verification_ref,attestation_ref,approved_by,invoice) VALUES($1,$2,$3,$4,$5,$6,$7)", id, delivery, wallet.ID, proof.Verification, proof.ID, seller, i)
		if e != nil {
			return domainkit.Change{}, e
		}
		if _, e = s.supplyChange(ctx, tx, id, i.Command, in.Version+1, "ACCEPTED"); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 201, Body: i, Audit: &audit.Event{Action: "managed_supply.invoice_issued", TargetType: "managed_supply", TargetID: id}}, nil
	})
}
