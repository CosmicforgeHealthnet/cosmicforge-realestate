package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type outcomeLease struct {
	Authority, Quote, Wallet ids.ID
	Intent, Allocation       *ids.ID
	Generation               int64
	ManagedNet               int64
	Protected                *ids.ID
	Role                     string
}

func (l outcomeLease) matches(v domainkit.ProviderOutcome) bool {
	if l.Authority != v.Authority || l.Wallet != v.Wallet || l.Quote != v.Quote || v.Intent.ValidateV7() != nil || v.Allocation.ValidateV7() != nil ||
		l.Intent != nil && *l.Intent != v.Intent || l.Allocation != nil && *l.Allocation != v.Allocation || l.Protected != nil && *l.Protected != v.Allocation ||
		(l.Intent == nil || l.Allocation == nil) && l.ManagedNet <= 0 ||
		l.Role != v.Role || v.Currency != "NGN" || len(v.Lines) == 0 || v.Collection == "" {
		return false
	}
	// The property buyer and seller have distinct identifiers. A signed
	// original invoice authorizes exactly one net goods component.
	if l.ManagedNet > 0 && (len(v.Lines) != 1 || v.Lines[0].Allocated != l.ManagedNet) {
		return false
	}
	seen := map[ids.ID]bool{}
	for _, line := range v.Lines {
		if line.ID.ValidateV7() != nil || seen[line.ID] || line.State == "" || line.Allocated <= 0 || line.Released > line.Allocated ||
			line.Reserved > line.Released || line.Paid > line.Reserved || line.Paid < 0 || line.Refunded < 0 || line.Refunded > line.Allocated ||
			line.Withheld < 0 || line.Withheld > line.Allocated || line.DisputedMinor < 0 || line.DisputedMinor > line.Withheld ||
			line.DisputedMinor > 0 && !line.Disputed {
			return false
		}
		seen[line.ID] = true
	}
	return true
}

func (s *svc) syncPaymentOutcomes(ctx context.Context) error {
	if s.payment == nil {
		return nil
	}
	// Reconstruct a missed signal from local commitments. An allocation
	// delivered before its source was recorded is therefore also recoverable.
	if _, e := s.rt.Pool.Exec(ctx, `INSERT INTO provider_earning_outcomes(authority_id,next_check)
 SELECT r.authority_id,now()+interval '10 minutes' FROM provider_earning_references r
 WHERE (r.allocation_ref IS NOT NULL OR EXISTS(SELECT FROM managed_earning_sources m WHERE m.authority_id=r.authority_id)) AND NOT EXISTS(SELECT FROM provider_earning_outcomes p WHERE p.authority_id=r.authority_id)
 ORDER BY r.authority_id LIMIT 100 ON CONFLICT DO NOTHING`); e != nil {
		return e
	}
	rows, e := s.rt.Pool.Query(ctx, `WITH due AS(
 SELECT p.authority_id,r.quote_ref,r.intent_ref,r.allocation_ref,r.wallet_ref,coalesce(m.net_minor,0) net_minor,m.protected_allocation,
 CASE WHEN w.legal_type<>'BUSINESS' THEN r.role WHEN r.role='ARTISAN' THEN 'SERVICE_COMPANY' ELSE 'VENDOR_COMPANY' END expected
 FROM provider_earning_outcomes p JOIN provider_earning_references r USING(authority_id)
 JOIN provider_workspaces w ON w.id=r.workspace_id
 LEFT JOIN managed_earning_sources m ON m.authority_id=r.authority_id
 WHERE (r.allocation_ref IS NOT NULL OR m.net_minor>0) AND p.next_check<=now()
 ORDER BY p.next_check,p.authority_id LIMIT 20 FOR UPDATE OF p SKIP LOCKED)
 UPDATE provider_earning_outcomes p SET next_check=now()+least(60,1+attempts)*interval '30 seconds',attempts=attempts+1,generation=generation+1
 FROM due d WHERE p.authority_id=d.authority_id
 RETURNING p.authority_id,d.quote_ref,d.wallet_ref,d.intent_ref,d.allocation_ref,p.generation,d.net_minor,d.protected_allocation,d.expected`)
	if e != nil {
		return e
	}
	jobs, e := pgx.CollectRows(rows, pgx.RowToStructByPos[outcomeLease])
	if e != nil {
		return e
	}
	var problems []error
	for _, j := range jobs {
		var reply struct{ Data domainkit.ProviderOutcome }
		if err := s.payment.Do(ctx, httpx.Request{Method: "GET", Path: "/internal/v1/provider-outcomes/" + j.Authority.String()}, &reply); err != nil {
			var remote *httpx.RemoteError
			if j.ManagedNet > 0 && j.Allocation == nil && errors.As(err, &remote) && remote.Status == 404 && remote.Code == "PROVIDER_OUTCOME_NOT_FOUND" {
				// An accepted delivery and invoice do not require a completed checkout.
				// Reduce polling after expiry. A later event can still request a fresh read.
				if _, e := s.rt.Pool.Exec(ctx, `UPDATE provider_earning_outcomes p SET attempts=0,
 next_check=now()+CASE WHEN m.expires_at<now() THEN interval '6 hours' ELSE interval '10 minutes' END
 FROM managed_earning_sources m WHERE p.authority_id=m.authority_id AND p.authority_id=$1 AND p.generation=$2 AND p.snapshot IS NULL`, j.Authority, j.Generation); e != nil {
					problems = append(problems, e)
				}
				continue
			}
			problems = append(problems, err)
			continue
		}
		if !j.matches(reply.Data) {
			problems = append(problems, errors.New("payment outcome did not match the recorded earnings authority"))
			continue
		}
		// A new signal, a lease retry or a correction fences an older response.
		_, err := s.rt.Pool.Exec(ctx, `UPDATE provider_earning_outcomes p SET snapshot=$3,checked_at=clock_timestamp(),attempts=0,next_check=now()+interval '10 minutes'
 FROM provider_earning_references r LEFT JOIN managed_earning_sources m ON m.authority_id=r.authority_id
 WHERE p.authority_id=$1 AND p.generation=$2 AND p.authority_id=r.authority_id AND r.quote_ref=$4 AND r.wallet_ref=$7
 AND (r.intent_ref=$5 AND r.allocation_ref=$6 OR m.net_minor>0 AND r.intent_ref IS NULL AND r.allocation_ref IS NULL)
 AND coalesce(m.net_minor,0)=$8 AND (m.protected_allocation IS NULL OR m.protected_allocation=$6)`, j.Authority, j.Generation, reply.Data, j.Quote, reply.Data.Intent, reply.Data.Allocation, j.Wallet, j.ManagedNet)
		if err != nil {
			problems = append(problems, err)
		}
	}
	return errors.Join(problems...)
}

func (s *svc) paymentOutcome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	workspace, e := ids.ParseV7(r.URL.Query().Get("workspace_id"))
	authority, err := ids.ParseV7(r.URL.Query().Get("authority_id"))
	if e != nil || err != nil {
		domainkit.Fail(w, r, apperrors.InvalidRequest("Choose a workspace and an earnings authority."))
		return
	}
	// Even a cached observation requires the current beneficiary and
	// verification checks. A revoked owner cannot fall back to stale data.
	_, wallet, e := s.readInvoiceWallet(ctx, workspace, authority)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var result json.RawMessage
	e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('authority_id',r.authority_id,'checked_at',p.checked_at,
 'refresh_pending',p.snapshot IS NULL OR p.attempts>0 OR p.next_check<=now() OR p.snapshot->>'allocation_id'<>r.allocation_ref::text,
 'source_return',CASE WHEN m.return_state IS NOT NULL THEN jsonb_build_object('state',m.return_state,'buyer_refunded_minor',m.refunded_minor) END,
 'outcome',CASE WHEN p.snapshot->>'allocation_id'=r.allocation_ref::text AND p.snapshot->>'wallet_id'=r.wallet_ref::text
 AND p.snapshot->>'intent_id'=r.intent_ref::text AND p.snapshot->>'quote_id'=r.quote_ref::text THEN p.snapshot-'wallet_id' END)
 FROM provider_earning_references r LEFT JOIN provider_earning_outcomes p USING(authority_id)
 LEFT JOIN managed_earning_sources m ON m.authority_id=r.authority_id
 WHERE r.workspace_id=$1 AND r.authority_id=$2 AND r.allocation_ref IS NOT NULL AND r.wallet_ref=$3
 AND (m.protected_allocation IS NULL OR m.protected_allocation=r.allocation_ref)`, workspace, authority, wallet.ID).Scan(&result)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingInvoice()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, result)
}
