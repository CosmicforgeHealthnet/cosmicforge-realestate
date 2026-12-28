package finance

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/firmops"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/professionalpay"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

const paymentName = "Payment"

// Payee is the workspace's beneficiary wallet at Payment: the professional
// in a personal workspace, the company in a firm.
type Payee struct {
	core.Base
	HolderID        ids.ID     `json:"holder_id"`
	Currency        string     `json:"currency"`
	WalletID        ids.ID     `json:"wallet_id"`
	IdentityID      ids.ID     `json:"identity_id"`
	LegalEntity     string     `json:"legal_entity"`
	VerificationID  *ids.ID    `json:"verification_id"`
	PayoutAccountID *ids.ID    `json:"payout_account_id"`
	VerifiedUntil   *time.Time `json:"verified_until"`
}

// PayeeInput registers earnings, and optionally the payout destination. The
// destination is a provider reference made by the payment provider's own
// form; account numbers never reach this service.
type PayeeInput struct {
	Currency       string `json:"currency" schema:"required,format=currency"`
	BeneficiaryRef string `json:"beneficiary_ref" schema:"max=128"`
	Country        string `json:"country" schema:"format=country"`
}

type owner struct {
	role, kind string
	holder     ids.ID
}

func holder(kind string, account ids.ID, firm *ids.ID) owner {
	if kind == "FIRM" && firm != nil {
		return owner{"PROFESSIONAL_FIRM", "ORGANIZATION", *firm}
	}
	return owner{"PROFESSIONAL", "PERSON", account}
}

// IdentityCheck is a practitioner's identity decision, needed before a
// personal wallet can receive money. A licence is not proof of identity.
type IdentityCheck struct {
	ID        ids.ID     `json:"id"`
	AccountID ids.ID     `json:"account_id"`
	MediaID   ids.ID     `json:"media_id"`
	Reference string     `json:"reference"`
	State     string     `json:"state"`
	ExpiresAt *time.Time `json:"expires_at"`
}

// IdentityInput names the identity document in Media.
type IdentityInput struct {
	MediaID ids.ID `json:"media_id" schema:"required"`
}

func (m *Module) openIdentity(c *core.C, in IdentityInput) (IdentityCheck, error) {
	k := IdentityCheck{AccountID: c.P.Account, MediaID: in.MediaID, State: "UNDER_REVIEW", Reference: "professional-identity:" + c.P.Account.String() + ":" + in.MediaID.String()}
	if busy, err := c.Exists(`identity_checks WHERE account_id=$1 AND state IN ('UNDER_REVIEW','VERIFIED') AND media_id<>$2`, c.P.Account, in.MediaID); err != nil || busy {
		return k, errors.Join(err, core.Refuse("IDENTITY_CHECK_EXISTS", "An identity check is open or current."))
	}
	var err error
	k.ID, err = c.OpenCase(core.CaseRequest{Key: "ps-identity:" + in.MediaID.String(), Type: "IDENTITY", SubjectType: "USER", Subject: c.P.Account, Reference: k.Reference, Metadata: map[string]string{"purpose": "professional_earnings"}, Evidence: []core.CaseEvidence{{MediaID: in.MediaID, Kind: "IDENTITY_DOCUMENT"}}})
	return k, err
}

func (m *Module) saveIdentity(c *core.C, _ IdentityInput, k IdentityCheck) (IdentityCheck, error) {
	if old, err := core.One[IdentityCheck](c, "identity check", `identity_checks WHERE id=$1`, k.ID); err == nil {
		return old, nil
	}
	k, err := core.Insert(c, "identity_checks", k)
	if err == nil {
		c.Audit("identity.submitted", "identity_check", k.ID, nil)
	}
	return k, err
}

// verification reads the current decision about the holder from Verification.
func (m *Module) verification(c *core.C, h owner) (ids.ID, *time.Time, error) {
	var id ids.ID
	var ref string
	kind, sql := "IDENTITY", `SELECT id,reference FROM identity_checks WHERE account_id=$1 AND state IN ('UNDER_REVIEW','VERIFIED') ORDER BY id DESC LIMIT 1`
	if h.role == "PROFESSIONAL_FIRM" {
		kind, sql = "BUSINESS", `SELECT verification_id,verification_reference FROM firm_dossiers WHERE firm_id=$1 AND outcome='VERIFIED' ORDER BY id DESC LIMIT 1`
	}
	found, err := c.Scan([]any{&id, &ref}, sql, h.holder)
	if err != nil || !found {
		return id, nil, err
	}
	o, err := c.ReadCase(id, kind, h.holder, ref)
	if err != nil {
		return id, nil, err
	}
	if kind == "IDENTITY" {
		if _, err = c.Exec(`UPDATE identity_checks SET state=$2,expires_at=$3,updated_at=now() WHERE id=$1 AND state<>$2`, id, o.State, o.ExpiresAt); err != nil {
			return id, nil, err
		}
	}
	if o.State != "VERIFIED" {
		return id, nil, nil
	}
	return id, o.ExpiresAt, nil
}

func pay[T any](c *core.C, as ids.ID, method, path, key string, body any) (T, error) {
	var out T
	err := c.E.Call(c, core.Remote{Client: c.E.Payment, Name: paymentName, Method: method, Path: "/internal/v1" + path, Key: key, Body: body, Actor: as}, &out)
	if err != nil {
		return out, httpx.ToAppError(err)
	}
	return out, nil
}

func legalEntity(c *core.C) string {
	return c.E.RT.Cfg.Loader.String("PAYMENT_LEGAL_ENTITY", "cosmicforge-ng")
}

func walletRef(h owner, currency string) string {
	return "professional-earnings:" + h.holder.String() + ":" + currency
}

type wallet struct {
	Wallet   ids.ID `json:"wallet_id"`
	Identity ids.ID `json:"identity_id"`
	Role     string `json:"role"`
	Currency string `json:"currency"`
	State    string `json:"state"`
}

// wallet returns the holder's wallet, making it on first use.
func (m *Module) wallet(c *core.C, h owner, currency string) (wallet, error) {
	ref := walletRef(h, currency)
	w, err := pay[wallet](c, h.holder, http.MethodPost, "/wallets/ensure", ref, map[string]any{"domain": platform.DomainProfessionalServices, "account_id": h.holder, "role": h.role, "party_kind": h.kind, "legal_entity": legalEntity(c), "currency": currency, "registration_ref": ref})
	if err == nil && (w.Wallet.IsZero() || w.Identity.IsZero() || w.Role != h.role || w.Currency != currency || w.State != "ACTIVE") {
		err = core.Refuse("WALLET_NOT_ACTIVE", "Payment did not confirm an active wallet for this workspace.")
	}
	return w, err
}

// register makes the wallet, and binds the verified identity to it.
func (m *Module) register(c *core.C, in PayeeInput) (Payee, error) {
	if (in.BeneficiaryRef == "") != (in.Country == "") {
		return Payee{}, core.Bad("PAYOUT_REFERENCE_INCOMPLETE", "Give the provider's reference and its country together.")
	}
	h := holder(c.P.Kind, c.P.Account, c.P.Firm)
	w, err := m.wallet(c, h, in.Currency)
	if err != nil {
		return Payee{}, err
	}
	ref, entity := walletRef(h, in.Currency), legalEntity(c)
	p := Payee{Base: core.Base{State: "REGISTERED"}, HolderID: h.holder, Currency: in.Currency, WalletID: w.Wallet, IdentityID: w.Identity, LegalEntity: entity}
	id, until, err := m.verification(c, h)
	if err != nil || until == nil {
		return p, err
	}
	body := map[string]any{"verification_id": id, "financial_identity_id": w.Identity, "wallet_id": w.Wallet}
	if in.BeneficiaryRef != "" {
		body["beneficiary_ref"], body["jurisdiction"] = in.BeneficiaryRef, in.Country
	}
	var a struct {
		State   string    `json:"state"`
		Account *ids.ID   `json:"payout_account_id"`
		Expires time.Time `json:"expires_at"`
	}
	if err = c.E.Call(c, core.Remote{Client: c.E.Verification, Name: "The Verification Service", Method: http.MethodPost, Path: "/internal/v1/financial-attestations", Key: ref + ":" + id.String() + ":" + in.BeneficiaryRef, Body: body, Actor: c.P.Account}, &a); err != nil {
		return p, httpx.ToAppError(err)
	}
	if a.State != "ATTESTED" {
		return p, nil
	}
	p.State, p.VerificationID, p.VerifiedUntil, p.PayoutAccountID = "VERIFIED", &id, until, a.Account
	if a.Account != nil {
		p.State = "PAYOUT_READY"
	}
	return p, nil
}

func (m *Module) savePayee(c *core.C, _ PayeeInput, p Payee) (Payee, error) {
	old, err := core.One[Payee](c, "payee", `payees WHERE workspace_id=$1 AND currency=$2 FOR UPDATE`, c.P.Workspace, p.Currency)
	if err != nil {
		p.Base = c.New(p.State)
		p, err = core.Insert(c, "payees", p)
	} else {
		if p.PayoutAccountID == nil && old.PayoutAccountID != nil && p.State == "VERIFIED" {
			p.PayoutAccountID, p.State = old.PayoutAccountID, "PAYOUT_READY"
		}
		p, err = core.Update[Payee](c, "payees", old.ID, old.Version, core.Set{"holder_id": p.HolderID, "wallet_id": p.WalletID, "identity_id": p.IdentityID, "legal_entity": p.LegalEntity, "verification_id": p.VerificationID, "payout_account_id": p.PayoutAccountID, "verified_until": p.VerifiedUntil, "state": p.State})
	}
	if err == nil {
		c.Audit("payee.registered", "payee", p.ID, map[string]any{"currency": p.Currency, "state": p.State})
	}
	return p, err
}

// authority registers, before the transaction, the exact entitlement of one
// approved charge. Repeating it is harmless: the charge id is its identity.
func (m *Module) authority(c *core.C, p engagements.Party, _ core.None) (Charge, error) {
	return m.entitle(c, p, c.ID("id"))
}

func (m *Module) entitle(c *core.C, p engagements.Party, id ids.ID) (Charge, error) {
	x, v, err := party(c, p, id)
	if err != nil {
		return x, err
	}
	if x.State != "APPROVED" && x.State != "COLLECTING" && x.State != "UNKNOWN" {
		return x, core.Refuse("CHARGE_NOT_APPROVED", "Only a charge you approved can be paid, once. It is "+x.State+".")
	}
	if x.DisputedAt != nil {
		return x, core.Refuse("CHARGE_DISPUTED", "Withdraw the dispute before you pay.")
	}
	if x.PayeeID != nil && !x.AuthorityUntil.After(c.Now()) {
		return x, core.Refuse("PAYMENT_TERMS_EXPIRED", "The time to pay this charge has passed. Ask the professional to propose it again.")
	}
	if x.State != "APPROVED" {
		return x, nil // registered before the terms were first given
	}
	if external, err := c.Exists(`external_payments WHERE charge_id=$1 AND state='RECORDED'`, x.ID); err != nil || external {
		return x, errors.Join(err, core.Refuse("EXTERNAL_PAYMENT_RECORDED", "A payment made elsewhere is waiting for confirmation."))
	}
	b, err := core.One[Payee](c, "payee", `payees WHERE workspace_id=$1 AND currency=$2`, x.WorkspaceID, x.Currency)
	if err != nil || b.State == "REGISTERED" || b.VerifiedUntil == nil || !b.VerifiedUntil.After(c.Now()) {
		return x, core.Refuse("PAYEE_NOT_READY", "The professional cannot receive payments here yet.")
	}
	if ok, err := c.Exists(`workspaces w LEFT JOIN firms f ON f.id=w.firm_id WHERE w.id=$1 AND w.state='ACTIVE' AND (w.firm_id IS NULL OR f.state='VERIFIED')`, x.WorkspaceID); err != nil || !ok {
		return x, errors.Join(err, core.Refuse("PAYEE_NOT_READY", "The professional's workspace cannot receive payments now."))
	}
	role := "PROFESSIONAL"
	if firm, err := c.Exists(`workspaces WHERE id=$1 AND kind='FIRM'`, x.WorkspaceID); err != nil {
		return x, err
	} else if firm {
		role = "PROFESSIONAL_FIRM"
	}
	until := c.Now().Add(7 * 24 * time.Hour).UTC().Truncate(time.Second)
	if b.VerifiedUntil.Before(until) {
		until = b.VerifiedUntil.UTC().Truncate(time.Second)
	}
	// The expiry is part of an immutable record at Payment. It is stored first,
	// so a retry after a lost answer repeats exactly the same authority.
	if x.PayeeID != nil {
		until = x.AuthorityUntil.UTC()
	} else if x, err = core.Update[Charge](c, "charges", x.ID, x.Version, core.Set{"payee_id": b.ID, "authority_until": until}); err != nil {
		return x, err
	}
	_, err = pay[struct{}](c, b.HolderID, http.MethodPost, "/beneficiary-authorities", "professional-authority-"+x.ID.String(), map[string]any{"authority_id": x.ID, "domain": platform.DomainProfessionalServices, "business_ref": professionalpay.BusinessRef(x.ID), "wallet_id": b.WalletID,
		"legal_party_ref": string(platform.DomainProfessionalServices) + ":" + b.HolderID.String(), "role": role, "currency": x.Currency, "legal_entity": b.LegalEntity, "components": []string{x.Component}, "evidence_ref": "professional-invoice:" + x.InvoiceID.String(), "mandate_ref": v.ID.String(), "ownership_bps": 0, "max_minor": x.AmountMinor, "expires_at": until})
	if s := status(err); s >= 400 && s < 500 && s != 409 { // refused, so nothing was stored
		if _, e2 := core.Update[Charge](c, "charges", x.ID, x.Version, core.Set{"payee_id": nil, "authority_until": nil}); e2 != nil {
			return x, e2
		}
	}
	return x, err
}

// status is the HTTP status of a failed call, or 0.
func status(err error) int {
	var e *apperrors.Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// terms answers the payer's service with the exact charge to collect.
func (m *Module) terms(c *core.C, p engagements.Party, _ core.None, _ Charge) (professionalpay.Terms, error) {
	return m.collect(c, p, c.ID("id"))
}

func (m *Module) collect(c *core.C, p engagements.Party, id ids.ID) (professionalpay.Terms, error) {
	x, v, err := party(c, p, id)
	if err != nil {
		return professionalpay.Terms{}, err
	}
	if x.DisputedAt != nil || x.AuthorityUntil == nil || x.PayeeID == nil {
		return professionalpay.Terms{}, core.Refuse("CHARGE_CHANGED", "The charge changed. Reload and try again.")
	}
	if x.State == "APPROVED" {
		if x, err = core.Transition[Charge](c, "charges", x.Base, "COLLECTING", nil); err != nil {
			return professionalpay.Terms{}, err
		}
		if err = moved(c, x); err != nil {
			return professionalpay.Terms{}, err
		}
	} else if x.State != "COLLECTING" && x.State != "UNKNOWN" {
		return professionalpay.Terms{}, core.Refuse("CHARGE_NOT_APPROVED", "This charge cannot be paid now.")
	}
	return m.exact(c, x, v)
}

// exact states a charge as Payment has to quote it.
func (m *Module) exact(c *core.C, x Charge, v engagements.Mandate) (professionalpay.Terms, error) {
	i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1`, x.InvoiceID)
	if err != nil {
		return professionalpay.Terms{}, err
	}
	country, _, _ := strings.Cut(v.Jurisdiction, "-")
	return professionalpay.Terms{Charge: x.ID, Invoice: x.InvoiceID, Number: *i.Number, Mandate: v.ID, Agreement: v.TermsDigest, Component: x.Component, Amount: x.AmountMinor, Currency: x.Currency, Country: country, Digest: x.Digest, Authority: x.ID, Expires: *x.AuthorityUntil}, nil
}

// Report is what the payer's service learned from Payment.
type Report struct {
	IntentID     ids.ID  `json:"intent_id" schema:"required"`
	AllocationID *ids.ID `json:"allocation_id"`
	Outcome      string  `json:"outcome" schema:"required,enum=PENDING|UNKNOWN|ALLOCATED|FAILED|REVERSED"`
}

type line struct {
	ID        ids.ID  `json:"line_id"`
	Authority *ids.ID `json:"authority_id"`
	Component string  `json:"component_ref"`
	Kind      string  `json:"kind"`
	Amount    int64   `json:"amount_minor"`
	State     string  `json:"state"`
	Released  int64   `json:"released_minor"`
	Reserved  int64   `json:"reserved_minor"`
	Paid      int64   `json:"paid_minor"`
}

// readback reads the professional's own line as its holder. Nothing a
// reporting service says about an amount is believed.
func (m *Module) readback(c *core.C, x Charge, allocation ids.ID) (line, ids.ID, error) {
	b, err := core.One[Payee](c, "payee", `payees WHERE id=$1`, x.PayeeID)
	if err != nil {
		return line{}, ids.Nil, err
	}
	a, err := pay[struct {
		ID       ids.ID `json:"allocation_id"`
		Intent   ids.ID `json:"intent_id"`
		Quote    ids.ID `json:"quote_id"`
		Currency string `json:"currency"`
		Lines    []line `json:"lines"`
	}](c, b.HolderID, http.MethodGet, "/allocations/"+allocation.String(), "", nil)
	if err != nil {
		return line{}, ids.Nil, err
	}
	for _, l := range a.Lines {
		if a.ID == allocation && a.Quote == x.ID && a.Currency == x.Currency && l.Authority != nil && *l.Authority == x.ID && l.Kind == "BENEFICIARY" && l.Amount > 0 && l.Amount <= x.AmountMinor {
			return l, a.Intent, nil
		}
	}
	return line{}, ids.Nil, core.Refuse("PAYMENT_MISMATCH", "Payment has no confirmed share of this charge for this professional.")
}

func (l line) set(now time.Time) core.Set {
	return core.Set{"line_id": l.ID, "net_minor": l.Amount, "released_minor": l.Released, "reserved_minor": l.Reserved, "paid_out_minor": l.Paid, "line_state": l.State, "checked_at": now}
}

func (l line) stopped() bool { return l.State == "REVIEW_REQUIRED" || l.State == "CORRECTED" }

type confirmed struct {
	line   *line
	intent ids.ID
}

func (m *Module) checkReport(c *core.C, p engagements.Party, in Report) (confirmed, error) {
	return m.confirm(c, p, c.ID("id"), in)
}

func (m *Module) confirm(c *core.C, p engagements.Party, id ids.ID, in Report) (confirmed, error) {
	x, _, err := party(c, p, id)
	if err != nil || in.AllocationID == nil {
		return confirmed{}, err
	}
	if x.PayeeID == nil {
		return confirmed{}, core.Refuse("CHARGE_NOT_APPROVED", "No payment was started for this charge.")
	}
	l, intent, err := m.readback(c, x, *in.AllocationID)
	if err == nil && intent != in.IntentID {
		err = core.Refuse("PAYMENT_MISMATCH", "The allocation belongs to another payment.")
	}
	return confirmed{&l, intent}, err
}

func (m *Module) report(c *core.C, p engagements.Party, in Report, k confirmed) (Charge, error) {
	return m.record(c, p, c.ID("id"), in, k)
}

func (m *Module) record(c *core.C, p engagements.Party, id ids.ID, in Report, k confirmed) (Charge, error) {
	x, _, err := party(c, p, id)
	if err != nil {
		return x, err
	}
	if x.IntentID != nil && *x.IntentID != in.IntentID {
		return x, core.Refuse("PAYMENT_MISMATCH", "This charge is already tied to another payment.")
	}
	return m.apply(c, x, in, k)
}

func (m *Module) apply(c *core.C, x Charge, in Report, k confirmed) (Charge, error) {
	set := core.Set{"intent_id": in.IntentID, "checked_at": c.Now()}
	to := x.State
	switch {
	case k.line != nil:
		set = k.line.set(c.Now())
		set["intent_id"], set["allocation_id"] = in.IntentID, *in.AllocationID
		switch {
		case in.Outcome == "REVERSED" && k.line.stopped():
			to = "REVERSED"
		case x.State != "REVERSED" || k.line.State != "" && !k.line.stopped():
			to = "PAID"
		}
	case in.Outcome == "FAILED":
		to = "FAILED"
	case in.Outcome == "UNKNOWN":
		to = "UNKNOWN"
	case in.Outcome == "ALLOCATED" || in.Outcome == "REVERSED":
		return x, core.Bad("ALLOCATION_REQUIRED", "Name the allocation.")
	case x.State == "UNKNOWN":
		to = "COLLECTING"
	}
	if to == x.State {
		return core.Update[Charge](c, "charges", x.ID, x.Version, set)
	}
	if x.State != "COLLECTING" && x.State != "UNKNOWN" && x.State != "PAID" && x.State != "REVERSED" && (x.State != "FAILED" || to != "PAID") {
		return x, core.Refuse("CHARGE_NOT_COLLECTING", "No payment is expected for this charge.")
	}
	x, err := core.Transition[Charge](c, "charges", x.Base, to, set)
	if err != nil {
		return x, err
	}
	if err = moved(c, x); err != nil || to == "COLLECTING" || to == "UNKNOWN" {
		return x, err
	}
	return x, m.tell(c, x, map[string]string{"PAID": "A payment was confirmed", "FAILED": "A payment failed", "REVERSED": "A payment was reversed"}[to], to)
}

// refresh reads Payment again; an unanswered question stays open.
func (m *Module) refresh(c *core.C, x Charge) error {
	if x.AllocationID == nil {
		_, err := c.Exec(`UPDATE charges SET checked_at=$2,version=version+1,updated_at=now() WHERE id=$1`, x.ID, c.Now())
		return err
	}
	l, _, err := m.readback(c, x, *x.AllocationID)
	if err != nil {
		if _, e2 := c.Exec(`UPDATE charges SET checked_at=$2,version=version+1,updated_at=now() WHERE id=$1`, x.ID, c.Now()); e2 != nil {
			return e2
		}
		return err
	}
	return c.InTx(func() error {
		x, err := core.One[Charge](c, "charge", `charges WHERE id=$1 FOR UPDATE`, x.ID)
		if err == nil {
			_, err = core.Update[Charge](c, "charges", x.ID, x.Version, l.set(c.Now()))
		}
		return err
	})
}

func (m *Module) sync(c *core.C, _ core.None) (Detail, error) {
	i, err := core.Own[Invoice](c, "invoices", "invoice", c.ID("id"))
	if err != nil {
		return Detail{}, err
	}
	d, err := detail(c, i)
	if err != nil {
		return d, err
	}
	for _, x := range d.Charges {
		if x.AllocationID != nil {
			if err = m.refresh(c, x); err != nil {
				return d, err
			}
		}
	}
	return detail(c, i)
}

// External records money the client paid outside the platform.
type External struct {
	core.Base
	ChargeID    ids.ID     `json:"charge_id"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	Method      string     `json:"method"`
	Reference   string     `json:"reference"`
	PaidOn      time.Time  `json:"paid_on"`
	MediaID     ids.ID     `json:"media_id"`
	SHA256      string     `json:"sha256" db:"sha256"`
	RecordedBy  ids.ID     `json:"recorded_by"`
	DecidedBy   string     `json:"decided_by"`
	DecidedAt   *time.Time `json:"decided_at"`
	Reason      string     `json:"reason"`
}

// ExternalInput is evidence of an external payment of the whole charge.
type ExternalInput struct {
	Amount    int64     `json:"amount_minor" schema:"required,min=1"`
	Currency  string    `json:"currency" schema:"required,format=currency"`
	Method    string    `json:"method" schema:"required,enum=BANK_TRANSFER|CASH|CHEQUE|CARD_TERMINAL|OTHER"`
	Reference string    `json:"reference" schema:"required,min=3,max=120"`
	PaidOn    core.Date `json:"paid_on" schema:"required,format=date"`
	MediaID   ids.ID    `json:"media_id" schema:"required"`
}

func (m *Module) recordExternal(c *core.C, in ExternalInput, f core.File) (External, error) {
	x, err := ownCharge(c, c.ID("id"))
	if err != nil {
		return External{}, err
	}
	if x.State != "PROPOSED" && x.State != "APPROVED" {
		return External{}, core.Refuse("CHARGE_NOT_OPEN", "Only an unpaid charge that is not being collected can be paid elsewhere.")
	}
	if on := core.Day(in.PaidOn); on.After(c.Now()) {
		return External{}, core.Bad("IN_THE_FUTURE", "The payment date is in the future.")
	}
	if in.Amount != x.AmountMinor || in.Currency != x.Currency {
		return External{}, core.Bad("AMOUNT_MISMATCH", "The evidence must show %d %s, the whole charge. Issue a credit note or agree a change first.", x.AmountMinor, x.Currency)
	}
	k, err := core.Insert(c, "external_payments", External{Base: c.New("RECORDED"), ChargeID: x.ID, AmountMinor: x.AmountMinor, Currency: x.Currency, Method: in.Method, Reference: in.Reference, PaidOn: *core.Day(in.PaidOn), MediaID: in.MediaID, SHA256: f.SHA256, RecordedBy: c.P.Account})
	if err != nil {
		return k, err
	}
	c.Audit("external_payment.recorded", "charge", x.ID, map[string]any{"external_payment_id": k.ID, "amount_minor": k.AmountMinor})
	i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1`, x.InvoiceID)
	if err != nil {
		return k, err
	}
	return k, engagements.TellClient(c, i.ClientID, "Please confirm a payment you made", "invoice", i.ID, "external:"+k.ID.String())
}

func (m *Module) decideExternal(c *core.C, k External, approve bool, reason, by string) (External, error) {
	x, err := core.One[Charge](c, "charge", `charges WHERE id=$1 FOR UPDATE`, k.ChargeID)
	if err != nil {
		return k, err
	}
	to := "REJECTED"
	if approve {
		to = "CONFIRMED"
	} else if strings.TrimSpace(reason) == "" {
		return k, core.Bad("REASON_REQUIRED", "Say why the record is wrong.")
	}
	if k, err = core.Transition[External](c, "external_payments", k.Base, to, core.Set{"decided_by": by, "decided_at": c.Now(), "reason": reason}); err != nil {
		return k, err
	}
	c.Audit("external_payment."+strings.ToLower(to), "charge", x.ID, map[string]any{"external_payment_id": k.ID, "by": by})
	if !approve {
		return k, c.Notify(core.Notice{Kind: "FINANCE", Account: k.RecordedBy, Workspace: k.WorkspaceID, Title: "A payment you recorded was rejected", Message: "Open the app to see the reason.", LinkType: "invoice", Link: x.InvoiceID, Dedupe: "external:" + k.ID.String() + ":rejected"})
	}
	if x, err = core.Transition[Charge](c, "charges", x.Base, "PAID_EXTERNAL", nil); err != nil {
		return k, err
	}
	return k, moved(c, x)
}

func (m *Module) checkExternal(c *core.C, in firmops.Decision) (External, error) {
	if c.P.Kind != "FIRM" {
		return External{}, core.Denied("CLIENT_CONFIRMS", "The client confirms this payment.")
	}
	k, err := core.Lock[External](c, "external_payments", "external payment", c.ID("id"))
	if err != nil {
		return k, err
	}
	if err = errors.Join(firmops.Other(c, k.RecordedBy), core.Expect(k.Version, in.Version)); err != nil {
		return k, err
	}
	// Where the client said that they did not pay, only the client can take
	// that back: a colleague's yes would settle a conflict of facts.
	if *in.Approve {
		if refused, err := c.Exists(`external_payments WHERE charge_id=$1 AND state='REJECTED' AND strpos(decided_by,':')>0`, k.ChargeID); err != nil || refused {
			return k, errors.Join(err, core.Refuse("CLIENT_CONFIRMS", "The client rejected such a payment before. Only the client can confirm this one."))
		}
	}
	return m.decideExternal(c, k, *in.Approve, in.Reason, c.P.Account.String())
}

func (m *Module) confirmExternal(c *core.C, p engagements.Party, in firmops.Decision) (External, error) {
	k, err := core.One[External](c, "external payment", `external_payments WHERE id=$1 FOR UPDATE`, c.ID("id"))
	if err != nil {
		return k, err
	}
	if _, _, err = party(c, p, k.ChargeID); err != nil {
		return External{}, core.Missing("external payment")
	}
	if err = core.Expect(k.Version, in.Version); err != nil {
		return k, err
	}
	return m.decideExternal(c, k, *in.Approve, in.Reason, p.Name())
}

// Refund is a refund that Payment decided and carries out.
type Refund struct {
	ID          ids.ID    `json:"id"`
	WorkspaceID ids.ID    `json:"workspace_id"`
	ChargeID    ids.ID    `json:"charge_id"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	State       string    `json:"state"`
	CheckedAt   time.Time `json:"checked_at"`
}

// RefundInput names a refund at Payment.
type RefundInput struct {
	RefundID ids.ID `json:"refund_id" schema:"required"`
}

func (m *Module) readRefund(c *core.C, x Charge, id ids.ID) (Refund, error) {
	b, err := core.One[Payee](c, "payee", `payees WHERE id=$1`, x.PayeeID)
	if err != nil {
		return Refund{}, err
	}
	r, err := pay[struct {
		ID       ids.ID `json:"refund_id"`
		Line     ids.ID `json:"line_id"`
		Amount   int64  `json:"amount_minor"`
		Currency string `json:"currency"`
		State    string `json:"state"`
	}](c, b.HolderID, http.MethodGet, "/refunds/"+id.String(), "", nil)
	if err == nil && (r.ID != id || x.LineID == nil || r.Line != *x.LineID || r.Currency != x.Currency || r.Amount <= 0 || r.Amount > x.AmountMinor) {
		err = core.Refuse("PAYMENT_MISMATCH", "The refund does not belong to this charge.")
	}
	return Refund{ID: id, WorkspaceID: x.WorkspaceID, ChargeID: x.ID, AmountMinor: r.Amount, Currency: r.Currency, State: r.State, CheckedAt: c.Now()}, err
}

func (m *Module) checkRefund(c *core.C, in RefundInput) (Refund, error) {
	x, err := core.One[Charge](c, "charge", `charges WHERE id=$1 AND line_id IS NOT NULL`, c.ID("id"))
	if err != nil {
		return Refund{}, err
	}
	return m.readRefund(c, x, in.RefundID)
}

func (m *Module) saveRefund(c *core.C, _ RefundInput, r Refund) (Refund, error) {
	if _, err := c.Exec(`INSERT INTO refunds(id,workspace_id,charge_id,amount_minor,currency,state,checked_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (id) DO UPDATE SET state=EXCLUDED.state,checked_at=EXCLUDED.checked_at,updated_at=now()`, r.ID, r.WorkspaceID, r.ChargeID, r.AmountMinor, r.Currency, r.State, r.CheckedAt); err != nil {
		return r, err
	}
	if _, err := c.Exec(`UPDATE charges SET refunded_minor=(SELECT coalesce(sum(amount_minor),0) FROM refunds WHERE charge_id=$1 AND state='CONFIRMED_REFUNDED'),version=version+1,updated_at=now() WHERE id=$1`, r.ChargeID); err != nil {
		return r, err
	}
	c.Audit("refund.read", "charge", r.ChargeID, map[string]any{"refund_id": r.ID, "state": r.State, "amount_minor": r.AmountMinor})
	return r, nil
}

// Payout is a withdrawal of confirmed earnings from one charge.
type Payout struct {
	core.Base
	ChargeID      ids.ID     `json:"charge_id"`
	PayeeID       ids.ID     `json:"payee_id"`
	AmountMinor   int64      `json:"amount_minor"`
	Currency      string     `json:"currency"`
	RequestedBy   ids.ID     `json:"requested_by"`
	ApprovedBy    *ids.ID    `json:"approved_by"`
	ApprovedAt    *time.Time `json:"approved_at"`
	ApprovalID    *ids.ID    `json:"approval_id"`
	PayoutID      *ids.ID    `json:"payout_id"`
	ProviderState string     `json:"provider_state"`
	Reason        string     `json:"reason"`
	CheckedAt     *time.Time `json:"checked_at"`
}

// PayoutInput asks to withdraw released earnings.
type PayoutInput struct {
	ChargeID    ids.ID `json:"charge_id" schema:"required"`
	AmountMinor int64  `json:"amount_minor" schema:"required,min=1"`
}

func (m *Module) available(c *core.C, id ids.ID, amount int64) (line, error) {
	x, err := core.Own[Charge](c, "charges", "charge", id)
	if err != nil {
		return line{}, err
	}
	if x.State != "PAID" || x.AllocationID == nil {
		return line{}, core.Refuse("CHARGE_NOT_PAID", "Payment has not confirmed this charge.")
	}
	if x.DisputedAt != nil {
		return line{}, core.Refuse("CHARGE_DISPUTED", "The client disputes this charge.")
	}
	l, _, err := m.readback(c, x, *x.AllocationID)
	if err != nil {
		return l, err
	}
	if l.stopped() || l.State == "HELD" || l.State == "DISPUTED" || l.Released-l.Reserved-l.Paid < amount {
		return l, core.Refuse("NOT_RELEASED", "Payment has not released this amount to you.")
	}
	return l, nil
}

func (m *Module) requestPayout(c *core.C, in PayoutInput, l line) (Payout, error) {
	x, err := ownCharge(c, in.ChargeID)
	if err != nil {
		return Payout{}, err
	}
	b, err := core.One[Payee](c, "payee", `payees WHERE id=$1`, x.PayeeID)
	if err != nil {
		return Payout{}, err
	}
	if b.State != "PAYOUT_READY" {
		return Payout{}, core.Refuse("PAYOUT_DESTINATION_REQUIRED", "Verify a payout destination first.")
	}
	if _, err = core.Update[Charge](c, "charges", x.ID, x.Version, l.set(c.Now())); err != nil {
		return Payout{}, err
	}
	w := Payout{Base: c.New("REQUESTED"), ChargeID: x.ID, PayeeID: b.ID, AmountMinor: in.AmountMinor, Currency: x.Currency, RequestedBy: c.P.Account}
	if c.P.Kind != "FIRM" { // the practitioner's own stepped-up request is the approval
		now := c.Now()
		w.State, w.ApprovedBy, w.ApprovedAt = "APPROVED", &c.P.Account, &now
	}
	w, err = core.Insert(c, "payouts", w)
	if err == nil {
		c.Audit("payout.requested", "payout", w.ID, map[string]any{"amount_minor": w.AmountMinor, "currency": w.Currency})
	}
	return w, err
}

func (m *Module) decidePayout(c *core.C, in firmops.Decision) (Payout, error) {
	w, err := core.Lock[Payout](c, "payouts", "payout", c.ID("id"))
	if err != nil {
		return w, err
	}
	if err = core.Expect(w.Version, in.Version); err != nil {
		return w, err
	}
	to := "REJECTED"
	if *in.Approve {
		to = "APPROVED"
		if err = firmops.Other(c, w.RequestedBy); err != nil {
			return w, err
		}
		if err = limit(c, w); err != nil {
			return w, err
		}
	}
	if w, err = core.Transition[Payout](c, "payouts", w.Base, to, core.Set{"approved_by": c.P.Account, "approved_at": c.Now(), "reason": in.Reason}); err == nil {
		c.Audit("payout."+strings.ToLower(to), "payout", w.ID, map[string]any{"amount_minor": w.AmountMinor})
	}
	return w, err
}

// limit applies the approver's own limit in the firm.
func limit(c *core.C, w Payout) error {
	over, err := c.Exists(`workspace_memberships WHERE id=$1 AND approval_limit_minor IS NOT NULL AND (approval_limit_minor<$2 OR approval_currency<>$3)`, c.P.Membership, w.AmountMinor, w.Currency)
	if err == nil && over {
		err = core.Denied("APPROVAL_LIMIT", "This amount is above your approval limit.")
	}
	return err
}

// Package is what an administrator needs to approve a withdrawal at Payment.
type Package struct {
	Payout
	LineID          ids.ID   `json:"line_id"`
	WalletID        ids.ID   `json:"wallet_id"`
	PayoutAccountID ids.ID   `json:"payout_account_id"`
	ApprovalChain   string   `json:"approval_chain_ref"`
	BusinessRef     string   `json:"branch_project_ref"`
	MandateRef      string   `json:"work_mandate_ref"`
	Approvers       []string `json:"approvers"`
}

func (m *Module) dossier(c *core.C) (Package, error) {
	var k Package
	w, err := core.One[Payout](c, "payout", `payouts WHERE id=$1 AND state<>'REQUESTED' AND state<>'REJECTED'`, c.ID("id"))
	if err != nil {
		return k, err
	}
	k.Payout = w
	x, err := core.One[Charge](c, "charge", `charges WHERE id=$1`, w.ChargeID)
	if err != nil {
		return k, err
	}
	b, err := core.One[Payee](c, "payee", `payees WHERE id=$1`, w.PayeeID)
	if err != nil {
		return k, err
	}
	if b.PayoutAccountID == nil || x.LineID == nil || x.DisputedAt != nil {
		return k, core.Refuse("PAYOUT_NOT_READY", "The destination or the charge is not ready for a payout.")
	}
	k.LineID, k.WalletID, k.PayoutAccountID, k.ApprovalChain, k.BusinessRef, k.MandateRef = *x.LineID, b.WalletID, *b.PayoutAccountID, "professional-payout:"+w.ID.String(), professionalpay.BusinessRef(x.ID), x.MandateID.String()
	k.Approvers = []string{w.RequestedBy.String()}
	if *w.ApprovedBy != w.RequestedBy {
		k.Approvers = append(k.Approvers, w.ApprovedBy.String())
	}
	return k, nil
}

// waiting lists approved payouts that need Payment's withdrawal approval.
func waiting(c *core.C) (core.Page[Payout], error) {
	return core.List[Payout](c, "payouts", `state='APPROVED' AND approval_id IS NULL`)
}

// Approval is an administrator's decision on a withdrawal. Payment holds
// the approval itself; this only names it.
type Approval struct {
	ApprovalID ids.ID `json:"approval_id" schema:"required"`
	Approve    *bool  `json:"approve" schema:"required"`
	Reason     string `json:"reason" schema:"required,min=5,max=4000"`
}

func approval(c *core.C, in Approval) (Payout, error) {
	if c.P.Delegated.ActorID.IsZero() {
		return Payout{}, core.Denied("ADMIN_ACTOR_REQUIRED", "A named administrator decides this.")
	}
	w, err := core.One[Payout](c, "payout", `payouts WHERE id=$1 FOR UPDATE`, c.ID("id"))
	if err != nil || w.ApprovalID != nil && *w.ApprovalID == in.ApprovalID {
		return w, err
	}
	if w.State != "APPROVED" || w.ApprovalID != nil {
		return w, core.Refuse("PAYOUT_NOT_READY", "This payout does not wait for a withdrawal approval.")
	}
	title := "Your payout can be sent"
	if *in.Approve {
		w, err = core.Update[Payout](c, "payouts", w.ID, w.Version, core.Set{"approval_id": in.ApprovalID})
	} else {
		title = "Your payout was not approved"
		w, err = core.Transition[Payout](c, "payouts", w.Base, "REJECTED", core.Set{"reason": in.Reason})
	}
	if err != nil {
		return w, err
	}
	c.Audit("payout.withdrawal_decided", "payout", w.ID, map[string]any{"approve": *in.Approve, "approval_id": in.ApprovalID})
	return w, c.Notify(core.Notice{Kind: "FINANCE", Account: w.RequestedBy, Workspace: w.WorkspaceID, Title: title, Message: "Open the app for details.", LinkType: "payout", Link: w.ID, Dedupe: "payout:" + w.ID.String() + ":approval"})
}

// SubmitInput names Payment's withdrawal approval; without one, the approval
// that the administrator recorded is used.
type SubmitInput struct {
	ApprovalID *ids.ID `json:"approval_id"`
}

type sent struct {
	payout ids.ID
	state  string
}

// send asks Payment for the withdrawal. A lost answer leaves the payout
// UNKNOWN; the same key asks again and can never pay twice.
func (m *Module) send(c *core.C, in SubmitInput) (sent, error) {
	w, err := core.Own[Payout](c, "payouts", "payout", c.ID("id"))
	if err != nil {
		return sent{}, err
	}
	if in.ApprovalID == nil {
		in.ApprovalID = w.ApprovalID
	}
	if w.State != "APPROVED" && w.State != "UNKNOWN" || w.ApprovalID != nil && *w.ApprovalID != *in.ApprovalID {
		return sent{}, core.Refuse("PAYOUT_NOT_READY", "This payout is not waiting to be sent.")
	}
	if in.ApprovalID == nil {
		return sent{}, core.Refuse("WITHDRAWAL_APPROVAL_PENDING", "The platform has not approved this withdrawal yet.")
	}
	if w.PayoutID == nil {
		if _, err = m.available(c, w.ChargeID, w.AmountMinor); err != nil && w.State == "APPROVED" {
			return sent{}, err
		}
	}
	x, err := core.One[Charge](c, "charge", `charges WHERE id=$1`, w.ChargeID)
	if err != nil {
		return sent{}, err
	}
	b, err := core.One[Payee](c, "payee", `payees WHERE id=$1`, w.PayeeID)
	if err != nil {
		return sent{}, err
	}
	r, err := pay[struct {
		ID     ids.ID `json:"payout_id"`
		Line   ids.ID `json:"line_id"`
		Amount int64  `json:"amount_minor"`
		State  string `json:"state"`
	}](c, b.HolderID, http.MethodPost, "/withdrawals", "professional-payout-"+w.ID.String(), map[string]any{"approval_id": in.ApprovalID, "line_id": x.LineID, "wallet_id": b.WalletID, "payout_account_id": b.PayoutAccountID, "amount_minor": w.AmountMinor})
	if err != nil {
		if s := status(err); s >= 400 && s < 500 {
			return sent{}, err
		}
		return sent{state: "UNKNOWN"}, nil
	}
	if r.ID.IsZero() || r.Line != *x.LineID || r.Amount != w.AmountMinor {
		return sent{}, core.Refuse("PAYMENT_MISMATCH", "Payment answered for another payout.")
	}
	return sent{r.ID, r.State}, nil
}

var payoutStates = map[string]string{"CONFIRMED_PAID": "PAID", "CONFIRMED_FAILED": "FAILED", "REVERSED": "FAILED", "CANCELLED": "FAILED", "UNKNOWN": "UNKNOWN", "UNKNOWN_OUTCOME": "UNKNOWN"}

func (m *Module) sentPayout(c *core.C, in SubmitInput, s sent) (Payout, error) {
	w, err := core.Lock[Payout](c, "payouts", "payout", c.ID("id"))
	if err != nil {
		return w, err
	}
	set := core.Set{}
	if in.ApprovalID != nil {
		set["approval_id"] = *in.ApprovalID
	}
	if !s.payout.IsZero() {
		set["payout_id"] = s.payout
	}
	return m.movePayout(c, w, s.state, set)
}

func (m *Module) movePayout(c *core.C, w Payout, provider string, set core.Set) (Payout, error) {
	to := payoutStates[provider]
	if to == "" {
		to = "SUBMITTED"
	}
	set["provider_state"], set["checked_at"] = provider, c.Now()
	if to == w.State {
		return core.Update[Payout](c, "payouts", w.ID, w.Version, set)
	}
	if w.State == "APPROVED" && to != "UNKNOWN" && to != "SUBMITTED" {
		var err error
		if w, err = core.Transition[Payout](c, "payouts", w.Base, "SUBMITTED", nil); err != nil {
			return w, err
		}
	}
	w, err := core.Transition[Payout](c, "payouts", w.Base, to, set)
	if err != nil {
		return w, err
	}
	c.Audit("payout."+strings.ToLower(to), "payout", w.ID, map[string]any{"provider_state": provider})
	if to != "PAID" && to != "FAILED" {
		return w, nil
	}
	return w, c.Notify(core.Notice{Kind: "FINANCE", Account: w.RequestedBy, Workspace: w.WorkspaceID, Title: map[string]string{"PAID": "A payout was confirmed", "FAILED": "A payout failed"}[to], Message: "Open the app for details.", LinkType: "payout", Link: w.ID, Dedupe: "payout:" + w.ID.String() + ":" + to})
}

func (m *Module) refreshPayout(c *core.C, w Payout) error {
	b, err := core.One[Payee](c, "payee", `payees WHERE id=$1`, w.PayeeID)
	if err != nil {
		return err
	}
	r, err := pay[struct {
		ID     ids.ID `json:"payout_id"`
		Amount int64  `json:"amount_minor"`
		State  string `json:"state"`
	}](c, b.HolderID, http.MethodGet, "/withdrawals/"+w.PayoutID.String(), "", nil)
	if err == nil && (r.ID != *w.PayoutID || r.Amount != w.AmountMinor) {
		err = core.Refuse("PAYMENT_MISMATCH", "Payment answered for another payout.")
	}
	if err != nil {
		_, e2 := c.Exec(`UPDATE payouts SET checked_at=$2,version=version+1,updated_at=now() WHERE id=$1`, w.ID, c.Now())
		return errors.Join(err, e2)
	}
	return c.InTx(func() error {
		w, err := core.One[Payout](c, "payout", `payouts WHERE id=$1 FOR UPDATE`, w.ID)
		if err == nil {
			_, err = m.movePayout(c, w, r.State, core.Set{})
		}
		return err
	})
}

// Sweep reads undecided money again and reminds about due charges. Payment
// being away delays an answer; it never invents one.
func (m *Module) Sweep(c *core.C) error {
	var failed []error
	if c.E.Payment != nil {
		charges, err := core.All[Charge](c, `charges WHERE state='PAID' AND allocation_id IS NOT NULL AND paid_out_minor<net_minor AND checked_at<$1::timestamptz-interval '1 hour' OR state='REVERSED' AND checked_at<$1::timestamptz-interval '1 hour' ORDER BY checked_at NULLS FIRST LIMIT 50`, c.Now())
		if err != nil {
			return err
		}
		for _, x := range charges {
			if err = m.refresh(c, x); err != nil {
				failed = append(failed, err)
			}
		}
		payouts, err := core.All[Payout](c, `payouts WHERE payout_id IS NOT NULL AND (state IN ('SUBMITTED','UNKNOWN') AND checked_at<$1::timestamptz-interval '5 minutes' OR state='PAID' AND approved_at>$1::timestamptz-interval '45 days' AND checked_at<$1::timestamptz-interval '1 day') ORDER BY checked_at LIMIT 50`, c.Now())
		if err != nil {
			return err
		}
		for _, w := range payouts {
			if err = m.refreshPayout(c, w); err != nil {
				failed = append(failed, err)
			}
		}
		refunds, err := core.All[Refund](c, `refunds WHERE state NOT IN ('CONFIRMED_REFUNDED','CONFIRMED_FAILED','CANCELLED','REVERSED') AND checked_at<$1::timestamptz-interval '5 minutes' ORDER BY checked_at LIMIT 50`, c.Now())
		if err != nil {
			return err
		}
		for _, r := range refunds {
			x, err := core.One[Charge](c, "charge", `charges WHERE id=$1`, r.ChargeID)
			if err == nil {
				if r, err = m.readRefund(c, x, r.ID); err == nil {
					err = c.InTx(func() error { _, err := m.saveRefund(c, RefundInput{}, r); return err })
				}
			}
			if err != nil {
				failed = append(failed, err)
			}
		}
	}
	failed = append(failed, m.settleOwn(c))
	return errors.Join(append(failed, c.InTx(func() error {
		// The quote has expired with the authority: nobody can pay it any more.
		late, err := core.All[Charge](c, `charges WHERE state IN ('APPROVED','COLLECTING') AND intent_id IS NULL AND authority_until<$1::timestamptz-interval '1 day' ORDER BY id LIMIT 100 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, x := range late {
			if x, err = core.Transition[Charge](c, "charges", x.Base, "FAILED", core.Set{"reason": "The time to pay has passed."}); err == nil {
				err = errors.Join(moved(c, x), m.tell(c, x, "A charge was not paid in time", "late"))
			}
			if err != nil {
				return err
			}
		}
		due, err := core.All[Charge](c, `charges WHERE state IN ('PROPOSED','APPROVED') AND reminded_at IS NULL AND due_on<=($1::timestamptz)::date+3 ORDER BY due_on LIMIT 200 FOR UPDATE SKIP LOCKED`, c.Now())
		if err != nil {
			return err
		}
		for _, x := range due {
			i, err := core.One[Invoice](c, "invoice", `invoices WHERE id=$1`, x.InvoiceID)
			if err != nil {
				return err
			}
			if _, err = c.Exec(`UPDATE charges SET reminded_at=$2,version=version+1,updated_at=now() WHERE id=$1`, x.ID, c.Now()); err != nil {
				return err
			}
			if err = engagements.TellClient(c, i.ClientID, "An invoice is due soon", "invoice", i.ID, "due:"+x.ID.String()); err != nil {
				return err
			}
		}
		return nil
	}))...)
}
