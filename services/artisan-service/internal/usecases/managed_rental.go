package usecases

import (
	"context"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

type managedRentalFunding struct {
	grant   domainkit.ManagedGrant
	invoice domainkit.SupplyInvoice
	wallet  earningWallet
	proof   financialAttestation
	checks  rentalEligibility
}

// A managed hire reserves the buyer namespace for the signed property source.
// Neither the seller nor the property manager can nominate a payer or replace
// the approved deposit with an amount from today's equipment catalogue.
func (s *svc) managedRentalSeller(ctx context.Context, b rentalRecord, checks rentalEligibility, issue bool, f *managedRentalFunding) error {
	if err := requireStaffStepUp(ctx, s.rt.Pool); err != nil {
		return err
	}
	g, err := s.liveSupply(ctx, b.ID, domainkit.ActorID(ctx))
	if err != nil {
		return err
	}
	t, v := g.Terms, b.Terms
	if g.Action != domainkit.ManagedRental || g.RentalAuthority == nil || g.RentalAuthority.Principal.ValidateV7() != nil ||
		t.Listing != v.Equipment || t.Revision != v.Revision || t.Start == nil || !t.Start.UTC().Truncate(time.Microsecond).Equal(v.Start) || t.Duration != v.Units ||
		t.Currency != v.Currency || t.RentalDeposit != v.Deposit || t.Amount-t.RentalTax-v.Deposit != v.Rent || b.Digest != v.Digest() ||
		len(checks.vendor.scopes) != 1 || checks.vendor.scopes[0].Workspace != b.Workspace {
		return rentalConflict()
	}
	if t.ProjectHire != nil {
		if e := s.checkProjectHire(ctx, b.ID, g, v); e != nil {
			return e
		}
	}
	f.grant = g
	if !issue {
		if b.State != "CONFIRMED" || b.Payment == nil || *b.Payment != g.Command || g.RentalAuthority.Allocation == nil {
			return rentalConflict()
		}
		return nil
	}
	if b.State != "HELD" || b.EarningsReady || b.Extension != nil || b.Payment != nil || !b.Expires.After(s.rt.Now()) || s.payment == nil || s.verify == nil {
		return rentalConflict()
	}
	i := domainkit.SupplyInvoice{Order: b.ID, Command: g.Command, SourceDigest: g.Digest, Tax: t.RentalTax, Expires: b.Expires.UTC(),
		Rental: &domainkit.SupplyRentalTerms{Agreement: b.Digest, Equipment: v.Equipment, Revision: v.Revision, Start: v.Start.UTC(), Units: v.Units, Rent: v.Rent, Deposit: v.Deposit}}
	if checks.vendor.validUntil.Before(i.Expires) {
		i.Expires = checks.vendor.validUntil.UTC().Truncate(time.Microsecond)
	}
	p, err := postFinancial[materialPolicy](ctx, s.payment, "financial-policies/resolve", "", map[string]any{"policy_key": "VENDOR_RENTAL", "currency": "NGN", "jurisdiction": "NG", "contract_type": "EQUIPMENT", "product": "RENTAL", "effective_at": s.rt.Now().UTC()})
	if err != nil {
		return err
	}
	if err = p.priceComponent(&i, v.Rent, s.rt.Now(), "VENDOR_RENTAL", "EQUIPMENT", "RENTAL"); err != nil {
		return err
	}
	i.Amount += v.Deposit
	i.Digest = i.ComputeDigest()
	f.invoice = i
	return s.registerVendorEarnings(ctx, checks.vendor.scopes[0], b.Workspace, b.ID, i.Expires, v.Rent-i.Fee, "property-rental:"+b.ID.String(), "RENTAL", b.Digest, &f.wallet, &f.proof)
}
func (f managedRentalFunding) issue(ctx context.Context, tx pgx.Tx) error {
	i := f.invoice
	tag, err := tx.Exec(ctx, `INSERT INTO managed_rental_invoices(request_id,rental_id,payer_ref,source_domain,wallet_ref,verification_ref,attestation_ref,approved_by,invoice)
 SELECT s.id,s.rental_id,$2,CASE WHEN s.mandate_source='OWNER' THEN 'individual-owner' ELSE 'business-operations' END,$3,$4,$5,$6,$7
 FROM managed_supply_requests s WHERE s.id=$1 AND s.rental_id=s.id AND s.command_id=$8 AND s.digest=$9 AND s.state='RESERVED'
 AND (s.mandate_source='OWNER' OR s.mandate_source='BUSINESS' AND s.organisation_id=$2) AND $10::timestamptz>clock_timestamp()
 AND EXISTS(SELECT FROM provider_workspace_memberships m WHERE m.workspace_id=s.workspace_id AND m.account_id=$6 AND m.membership='OWNER' FOR SHARE)`,
		i.Order, f.grant.RentalAuthority.Principal, f.wallet.ID, f.proof.Verification, f.proof.ID, domainkit.ActorID(ctx), i, i.Command, i.SourceDigest, i.Expires)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return rentalConflict()
	}
	return nil
}

func rentalAuthorityMatches(g domainkit.ManagedGrant, d domainkit.RentalBacking) bool {
	a := g.RentalAuthority
	return a != nil && d.State == "VERIFIED_SUCCESS" && d.Protected && d.Refund == 0 && d.Buyer == a.Principal && g.Command == d.Quote &&
		a.Approval != nil && a.Approval.ValidateV7() == nil && d.Consent == "approved:"+a.Approval.String() && d.Digest == a.Invoice &&
		d.Intent != nil && d.Intent.ValidateV7() == nil && a.Intent != nil && *d.Intent == *a.Intent && d.Allocation != nil && d.Allocation.ValidateV7() == nil && a.Allocation != nil && *d.Allocation == *a.Allocation
}

func (s *svc) prepareRentalDecision(ctx context.Context, id ids.ID, g domainkit.ManagedGrant, f *managedRentalFunding) error {
	a, in := g.RentalAuthority, g.Decision
	if a == nil || in == nil || a.Principal.ValidateV7() != nil {
		return rentalConflict()
	}
	var rec rentalRecord
	err := s.rt.Pool.QueryRow(ctx, `SELECT b.agreement,b.buyer_ref,b.payment_quote,i.invoice FROM vendor_rentals b
 JOIN managed_rental_invoices i ON i.rental_id=b.id WHERE b.id=$1 AND i.payer_ref=$2 AND b.buyer_ref=b.id AND b.payment_quote=$3 AND b.version=$4`, id, a.Principal, g.Command, in.Version).Scan(&rec.Rental, &rec.Buyer, &rec.Payment, &f.invoice)
	if err != nil {
		return managedError(err)
	}
	i := f.invoice
	if i.Rental == nil || i.Order != id || i.Command != g.Command || i.Digest != in.Digest || i.ComputeDigest() != i.Digest || i.Rental.Agreement != rec.Digest || g.Digest != i.SourceDigest {
		return rentalConflict()
	}
	switch in.Action {
	case "RETURN_RENTAL":
		if !jobText(in.Reason) {
			return rentalConflict()
		}
		return nil
	case "CONFIRM_RENTAL":
		if rec.State != "PAYMENT_PENDING" || !rec.Terms.Start.After(s.rt.Now()) || in.Usage != 0 || a.Allocation == nil {
			return rentalConflict()
		}
		if g.Terms.ProjectHire != nil {
			if e := s.checkProjectHire(ctx, id, g, rec.Terms); e != nil {
				return e
			}
		}
		f.checks, err = s.rentalEligibility(ctx, rec.Terms, id)
		if err != nil {
			return err
		}
		d, err := s.rentalBacking(ctx, rec, g.Command)
		if err != nil {
			return err
		}
		if !rentalAuthorityMatches(g, d) {
			return rentalConflict()
		}
		return nil
	}
	return rentalConflict()
}

func (s *svc) applyRentalDecision(ctx context.Context, tx pgx.Tx, id ids.ID, g domainkit.ManagedGrant, f managedRentalFunding) (domainkit.Change, error) {
	var zero domainkit.Change
	in, a := g.Decision, g.RentalAuthority
	var b domainkit.Rental
	err := tx.QueryRow(ctx, `SELECT b.agreement FROM vendor_equipment e JOIN vendor_rentals b ON e.id=b.equipment_id
 WHERE b.id=$1 AND b.version=$2 AND b.payment_quote=$3 AND b.buyer_ref=b.id FOR UPDATE OF e,b`, id, in.Version, g.Command).Scan(&b)
	if err != nil {
		return zero, managedError(err)
	}
	if b.Digest != f.invoice.Rental.Agreement || b.Version != in.Version || b.Terms.Digest() != b.Digest {
		return zero, rentalConflict()
	}
	now := s.rt.Now()
	action := "confirm"
	switch in.Action {
	case "CONFIRM_RENTAL":
		if b.State != "PAYMENT_PENDING" || !b.Terms.Start.After(now) {
			return zero, rentalConflict()
		}
		if err = f.checks.check(ctx, tx, b.Terms, id, false); err != nil {
			return zero, err
		}
		b.State = "CONFIRMED"
	case "RETURN_RENTAL":
		if (b.State != "OUT" && b.State != "BREAKDOWN" && b.State != "OVERDUE") || in.Usage < 0 || in.Usage > int64(now.Sub(b.Terms.Start)/time.Minute)+1 {
			return zero, rentalConflict()
		}
		action = "return"
		var version int64
		err = tx.QueryRow(ctx, `UPDATE vendor_equipment SET state='RETURNED',version=version+1,inspection_until=NULL WHERE id=$1 AND state='OUT' RETURNING version`, b.ActiveEquipment()).Scan(&version)
		if err != nil {
			return zero, managedError(err)
		}
		if _, err = s.equipmentEvent(ctx, tx, b.ActiveEquipment(), action, "RETURNED", version, 200); err != nil {
			return zero, err
		}
		b.Usage, b.State, b.Replacement = in.Usage, "RETURNED", nil
	default:
		return zero, rentalConflict()
	}
	b.Version++
	_, err = tx.Exec(ctx, `UPDATE vendor_rentals SET state=$2,version=$3,agreement=$4,
 confirmed_at=CASE WHEN $2='CONFIRMED' THEN clock_timestamp() ELSE confirmed_at END,
 returned_at=CASE WHEN $2='RETURNED' THEN clock_timestamp() ELSE returned_at END WHERE id=$1`, id, b.State, b.Version, b)
	if err != nil {
		return zero, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO managed_rental_decisions(decision_id,rental_id,version,action,approval_id,intent_id,allocation_id) VALUES($1,$2,$3,$4,$5,$6,$7)`, in.ID, id, b.Version, in.Action, a.Approval, a.Intent, a.Allocation)
	if err != nil {
		return zero, err
	}
	if _, err = s.rentalEvent(ctx, tx, b, action, "SYSTEM", "Signed property source decision", nil); err != nil {
		return zero, err
	}
	return s.supplyChange(ctx, tx, id, g.Command, b.Version, b.State)
}
