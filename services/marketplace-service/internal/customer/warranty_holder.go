package customer

import (
	"context"
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

const warrantyPath = "/internal/v1/vendor-artisan/commerce/"

func (s *svc) productClaimEvidence(ctx context.Context, action string, files []ids.ID) error {
	if len(files) > 8 || len(files) > 0 && action != "submit" && action != "appeal" {
		return checkoutChanged()
	}
	for i, file := range files {
		if slices.Contains(files[:i], file) {
			return checkoutChanged()
		}
		if e := s.customerEvidence(ctx, file, "IMAGE", "DOCUMENT", "VIDEO"); e != nil {
			return e
		}
	}
	return nil
}

func (s *svc) readHolderWarranty(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	if s.deps.Artisans == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Warranty service unavailable."))
		return
	}
	var out struct{ Data domainkit.WarrantyRecord }
	e = s.sourceRead(r.Context(), httpx.Request{Method: "GET", Path: warrantyPath + "product-warranties/" + id.String()}, &out, "product_warranties")
	if e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	v := out.Data
	if v.ID != id || !slices.Contains([]string{"INVITED", "PURCHASER", "BENEFICIARY"}, v.Access) || v.Access == "INVITED" && (v.Invitation == nil || len(v.Claims) > 0 || v.Expires == nil || !v.Expires.After(s.rt.Now()) || len(v.Digest) != 64) {
		domainkit.Fail(w, r, checkoutChanged())
		return
	}
	domainkit.Data(w, http.StatusOK, v)
}

func (s *svc) warrantyPost(ctx context.Context, r *http.Request, path string, body, out any) error {
	if s.deps.Artisans == nil {
		return apperrors.Unavailable("Warranty service unavailable.")
	}
	key := security.SHA256Hex([]byte(r.URL.Path + ":" + domainkit.ActorID(ctx).String() + ":" + r.Header.Get("Idempotency-Key")))
	if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: warrantyPath + path, Body: body, IdempotencyKey: key}, out); e != nil {
		return httpx.ToAppError(e)
	}
	return nil
}

func (s *svc) inviteWarrantyHolder(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.WarrantyInvitation
	var out struct {
		Data domainkit.WarrantyInvitationAck
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		actor := domainkit.ActorID(ctx)
		if c.State != "PAID" || c.Quote == nil || in.Recipient.ValidateV7() != nil || actor == in.Recipient || in.Warranty.ValidateV7() != nil || in.Version < 1 {
			return checkoutChanged()
		}
		var active bool
		if e = s.rt.Pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM domain_accounts WHERE id=$1 AND status='ACTIVE')", in.Recipient).Scan(&active); e != nil {
			return e
		}
		if !active {
			return checkoutChanged()
		}
		body := domainkit.BuyerWarrantyInvitation{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: actor, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, WarrantyInvitation: in}
		if e = s.warrantyPost(ctx, r, "warranty-invitations", body, &out); e != nil {
			return e
		}
		v := out.Data
		if v.WarrantyInvitation != in || v.ID.ValidateV7() != nil || len(v.Terms) != 64 || !v.Expires.After(s.rt.Now()) {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.warranty_invitation", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: 201, Body: out.Data, Audit: &audit.Event{Action: "commerce.warranty_invitation", TargetType: "product_warranty", TargetID: in.Warranty}}, nil
	})
}

func (s *svc) transferWarranty(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.WarrantyTransfer
	var out struct{ Data domainkit.HolderTransfer }
	pre := func(ctx context.Context) error {
		if in.ID.ValidateV7() != nil || len(in.Terms) != 64 || !slices.Contains([]string{"ACCEPT", "DECLINE", "REVOKE"}, in.Decision) {
			return checkoutChanged()
		}
		body := domainkit.HolderTransfer{WarrantyTransfer: in, Warranty: id, Actor: domainkit.ActorID(ctx)}
		if e := s.warrantyPost(ctx, r, "warranty-transfers", body, &out); e != nil {
			return e
		}
		if out.Data != body {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.warranty_transfer", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "commerce.warranty_transfer", TargetType: "product_warranty", TargetID: id}}, nil
	})
}

func (s *svc) chooseWarrantyVisit(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in domainkit.VisitChoice
	var out struct{ Data domainkit.HolderVisitChoice }
	pre := func(ctx context.Context) error {
		if in.Visit.ValidateV7() != nil || in.Claim.ValidateV7() != nil || in.Version < 1 || !slices.Contains([]string{"ACCEPT", "DECLINE", "CANCEL"}, in.Decision) {
			return checkoutChanged()
		}
		body := domainkit.HolderVisitChoice{VisitChoice: in, Warranty: id, Actor: domainkit.ActorID(ctx)}
		if e := s.warrantyPost(ctx, r, "warranty-visits", body, &out); e != nil {
			return e
		}
		if out.Data != body {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.warranty_visit", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: in, Audit: &audit.Event{Action: "commerce.warranty_visit", TargetType: "product_warranty", TargetID: id}}, nil
	})
}

func (s *svc) holderClaim(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		domainkit.ProductClaimInput
		Transfer ids.ID `json:"invitation_id"`
	}
	var out struct {
		Data struct {
			ID       ids.ID `json:"id"`
			Warranty ids.ID `json:"warranty_id"`
			State    string `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		if in.Transfer.ValidateV7() != nil || in.Warranty != id {
			return checkoutChanged()
		}
		if e := s.productClaimEvidence(ctx, in.Action, in.Evidence); e != nil {
			return e
		}
		body := domainkit.BuyerClaim{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx)}, Transfer: &in.Transfer, Serial: in.Serial, ClaimInput: in.ClaimInput, Evidence: in.Evidence}
		if e := s.warrantyPost(ctx, r, "claims", body, &out); e != nil {
			return e
		}
		v := out.Data
		if v.Warranty != id || v.ID.ValidateV7() != nil || v.State == "" || v.State != map[string]string{"submit": "SUBMITTED", "accept": "ACCEPTED", "appeal": "APPEALED"}[in.Action] || in.Claim != nil && *in.Claim != v.ID {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.holder_claim", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.holder_claim", TargetType: "product_warranty", TargetID: id}}, nil
	})
}

func (s *svc) holderHandover(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var in struct {
		domainkit.WarrantyConsent
		Transfer ids.ID `json:"invitation_id"`
	}
	var out struct{ Data domainkit.WarrantyConsent }
	pre := func(ctx context.Context) error {
		if id != in.Warranty || !in.Accept || in.ID.ValidateV7() != nil || len(in.Terms) != 64 || in.Transfer.ValidateV7() != nil {
			return checkoutChanged()
		}
		body := domainkit.BuyerWarrantyConsent{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx)}, Transfer: &in.Transfer, WarrantyConsent: in.WarrantyConsent}
		if e := s.warrantyPost(ctx, r, "warranty-handover", body, &out); e != nil {
			return e
		}
		if out.Data != in.WarrantyConsent {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.holder_handover", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.holder_handover", TargetType: "product_warranty", TargetID: id}}, nil
	})
}
