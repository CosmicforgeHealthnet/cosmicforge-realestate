package customer

import (
	"context"
	"net/http"
	"net/url"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// Provider owns pickup capacity. A GET is also the readback after a lost reply.
func (s *svc) pickup(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		Addresses *domainkit.CheckoutAddresses `json:"addresses,omitempty"`
		Windows   []ids.ID                     `json:"window_ids"`
		Version   int64                        `json:"version"`
		Digest    string                       `json:"quote_digest"`
	}
	var out struct{ Data domainkit.PickupPlan }
	reserve := r.Method == http.MethodPost
	load := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "HELD" || c.Pending != "" || c.Quote == nil || c.Hold == nil || !c.Quote.Expires.After(s.rt.Now()) {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Vendor service unavailable.")
		}
		buyer := domainkit.ActorID(ctx)
		req := httpx.Request{Method: r.Method, Path: commitmentPath + c.Quote.ID.String() + "/pickup", Query: url.Values{"buyer_ref": {buyer.String()}, "checkout_ref": {id.String()}, "quote_digest": {c.Quote.Digest}}}
		selected := map[ids.ID]bool{}
		if reserve {
			if !input.Addresses.Valid() {
				return apperrors.InvalidRequest("Choose valid payer and recipient address references and a delivery region.")
			}
			if c.Version != input.Version || input.Digest != c.Quote.Digest || len(input.Windows) == 0 {
				return checkoutChanged()
			}
			for _, window := range input.Windows {
				if window.ValidateV7() != nil || selected[window] {
					return apperrors.InvalidRequest("Choose a different time window per location.")
				}
				selected[window] = true
			}
			req = httpx.Request{Method: "POST", Path: commitmentPath + "pickup", Body: domainkit.PickupRequest{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: buyer, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, Windows: input.Windows, Addresses: input.Addresses},
				IdempotencyKey: security.SHA256Hex([]byte(id.String() + ":" + r.Header.Get("Idempotency-Key")))}
		}
		if e = s.deps.Artisans.Do(ctx, req, &out); e != nil {
			return httpx.ToAppError(e)
		}
		plan := out.Data
		invalid := apperrors.Unavailable("The seller could not confirm the collection details.")
		if !plan.Addresses.Valid() || reserve && !plan.Addresses.Same(input.Addresses) || plan.Hold != *c.Hold || !plan.Expires.Equal(c.Quote.Expires) || !plan.Expires.After(s.rt.Now()) || len(plan.Groups) == 0 {
			return invalid
		}
		for _, g := range plan.Groups {
			if len(g.Items) == 0 {
				return invalid
			}
			if g.Selected != nil && (len(g.Options) != 1 || *g.Selected != g.Options[0].ID) {
				return invalid
			}
			if reserve {
				if g.Selected == nil || !selected[*g.Selected] {
					return invalid
				}
				delete(selected, *g.Selected)
			}
		}
		if len(selected) != 0 {
			return invalid
		}
		return nil
	}
	if !reserve {
		if err = load(r.Context()); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		domainkit.Data(w, http.StatusOK, out.Data)
		return
	}
	s.rt.CommandWithPre(w, r, "commerce.pickup", &input, load, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.pickup.reserved", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}

func (s *svc) inspectionEvidence(ctx context.Context, in domainkit.PickupInspection, scope ids.ID) (string, error) {
	digest, valid := in.EvidenceDigest(domainkit.ActorID(ctx), scope)
	if !valid {
		return "", apperrors.InvalidRequest("Supply a distinct photo and signature image and confirm your signature together.")
	}
	if digest != "" {
		for _, file := range []ids.ID{*in.Photo, *in.Signature} {
			if e := s.customerEvidence(ctx, file, "IMAGE"); e != nil {
				return "", e
			}
		}
	}
	return digest, nil
}

func (s *svc) inspectPickup(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.PickupInspection
	var out struct {
		Data struct {
			Evidence string `json:"evidence_digest,omitempty"`
			Shipment ids.ID `json:"shipment_id"`
			State    string `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || input.Shipment.ValidateV7() != nil {
			return checkoutChanged()
		}
		evidence, e := s.inspectionEvidence(ctx, input, id)
		if e != nil {
			return e
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Collection unavailable.")
		}
		body := domainkit.BuyerInspection{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, PickupInspection: input}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: commitmentPath + "inspection", Body: body, IdempotencyKey: security.SHA256Hex([]byte(id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if out.Data.Shipment != input.Shipment || out.Data.State != input.Outcome || out.Data.Evidence != evidence {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.inspect", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.inspected", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}

func (s *svc) requestReturn(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.ReturnRequest
	var out struct {
		Data struct {
			Collection *domainkit.CollectionStatus `json:"collection,omitempty"`
			ID         ids.ID                      `json:"id"`
			Shipment   ids.ID                      `json:"shipment_id"`
			State      string                      `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || input.Shipment.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Collection unavailable.")
		}
		if input.Collection != nil && !input.Collection.Valid(s.rt.Now()) {
			return apperrors.InvalidRequest("Choose a valid pickup and explicitly allow collection.")
		}
		body := domainkit.BuyerReturn{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, ReturnRequest: input}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/returns", Body: body, IdempotencyKey: security.SHA256Hex([]byte(id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		collection, receipt := input.Collection, out.Data.Collection
		if out.Data.ID.ValidateV7() != nil || (collection == nil) != (receipt == nil) || collection != nil && (receipt.State != "REQUESTED" || !receipt.Start.Equal(collection.Start) || !receipt.End.Equal(collection.End)) || out.Data.Shipment != input.Shipment || out.Data.State != "REQUESTED" {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.return", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.return_requested", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}

func (s *svc) productClaim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input struct {
		domainkit.ProductClaimInput
		Coverage string `json:"coverage_type,omitempty"`
	}
	var out struct {
		Data struct {
			ID       ids.ID `json:"id"`
			Warranty ids.ID `json:"warranty_id"`
			State    string `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || input.Warranty.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Collection unavailable.")
		}
		actor := domainkit.ActorID(ctx)
		path := "/internal/v1/vendor-artisan/commerce/claims"
		var body any
		switch input.Coverage {
		case "", "PRODUCT":
			if err := s.productClaimEvidence(ctx, input.Action, input.Evidence); err != nil {
				return err
			}
			body = domainkit.BuyerClaim{Evidence: input.Evidence, CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: actor, Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, ClaimInput: input.ClaimInput, Serial: input.Serial}
		case "WORKMANSHIP":
			// Only the accepted installation for this purchase may be
			// addressed. Never copy product serials to the installer.
			if c.Quote.Visit == nil || c.Quote.Visit.Booking.ValidateV7() != nil || input.Batch != "" || input.Serial != "" || len(input.Evidence) > 0 {
				return checkoutChanged()
			}
			path = "/internal/v1/vendor-artisan/bookings/" + c.Quote.Visit.Booking.String() + "/claims"
			body = struct {
				domainkit.ClaimInput
				Buyer ids.ID `json:"buyer_ref"`
			}{input.ClaimInput, actor}
		default:
			return checkoutChanged()
		}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: body, IdempotencyKey: security.SHA256Hex([]byte(id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if out.Data.Warranty != input.Warranty || out.Data.ID.ValidateV7() != nil || input.Claim != nil && *input.Claim != out.Data.ID || out.Data.State == "" || out.Data.State != map[string]string{"submit": "SUBMITTED", "accept": "ACCEPTED", "appeal": "APPEALED"}[input.Action] {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.claim", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.warranty_claim", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}

func (s *svc) acceptWarrantyHandover(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in domainkit.WarrantyConsent
	var out struct{ Data domainkit.WarrantyConsent }
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || !in.Accept || in.ID.ValidateV7() != nil || in.Warranty.ValidateV7() != nil || len(in.Terms) != 64 {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Warranty servicing unavailable.")
		}
		body := domainkit.BuyerWarrantyConsent{WarrantyConsent: in, CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/warranty-handover", Body: body, IdempotencyKey: security.SHA256Hex([]byte("warranty-handover:" + id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if out.Data != in {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.warranty_handover", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.warranty_handover", TargetType: "commerce_checkout", TargetID: id, Changes: map[string]any{"handover_id": in.ID, "warranty_id": in.Warranty}}}, nil
	})
}

func (s *svc) chooseExtension(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in domainkit.ExtensionChoice
	var out struct{ Data domainkit.ExtensionChoice }
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || !in.Valid() || in.Warranty.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Warranty servicing unavailable.")
		}
		body := domainkit.BuyerExtensionConsent{ExtensionChoice: in, CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/warranty-extensions", Body: body, IdempotencyKey: security.SHA256Hex([]byte("warranty-extensions:" + id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if out.Data != in {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.warranty_extension", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.warranty_extension", TargetType: "commerce_checkout", TargetID: id, Changes: map[string]any{"extension_id": in.ID, "warranty_id": in.Warranty}}}, nil
	})
}

func (s *svc) collectReplacement(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.ReplacementInput
	var out struct {
		Data struct {
			ID       ids.ID `json:"id"`
			Shipment ids.ID `json:"shipment_id"`
			State    string `json:"state"`
		}
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || input.Return.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Collection unavailable.")
		}
		body := domainkit.BuyerReplacement{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, ReplacementInput: input}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: "/internal/v1/vendor-artisan/commerce/replacements", Body: body, IdempotencyKey: security.SHA256Hex([]byte(id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		if out.Data.ID != input.Return || out.Data.State != "REPLACED" {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.replacement", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: out.Data, Audit: &audit.Event{Action: "commerce.replacement_collected", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}

func (s *svc) selectDelivery(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var input domainkit.DeliverySelection
	var out struct {
		Data struct {
			Appointment *domainkit.DeliveryAppointment `json:"appointment,omitempty"`
			Shipment    ids.ID                         `json:"shipment_id"`
			Mode        string                         `json:"mode"`
		}
	}
	pre := func(ctx context.Context) error {
		c, e := s.buyerCheckout(ctx, id)
		if e != nil {
			return e
		}
		if c.State != "PAID" || c.Quote == nil || input.Shipment.ValidateV7() != nil {
			return checkoutChanged()
		}
		if s.deps.Artisans == nil {
			return apperrors.Unavailable("Collection unavailable.")
		}
		if input.Site != nil && !input.Site.Consent {
			return apperrors.InvalidRequest("Confirm access for the seller before sharing instructions.")
		}
		body := domainkit.BuyerDelivery{CommerceHoldRequest: domainkit.CommerceHoldRequest{Buyer: domainkit.ActorID(ctx), Checkout: id, Quote: c.Quote.ID, Digest: c.Quote.Digest}, DeliverySelection: input}
		e = s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: commitmentPath + "delivery", Body: body, IdempotencyKey: security.SHA256Hex([]byte("delivery:" + id.String() + ":" + r.Header.Get("Idempotency-Key")))}, &out)
		if e != nil {
			return httpx.ToAppError(e)
		}
		a, site := out.Data.Appointment, input.Site
		if out.Data.Shipment != input.Shipment || out.Data.Mode != input.Mode || (a == nil) != (site == nil) ||
			a != nil && (a.Payer != "VENDOR" || a.Payer != site.Payer || a.Loading != site.Loading || a.Unloading != site.Unloading || !a.Start.Equal(site.Start) || !a.End.Equal(site.End)) {
			return checkoutChanged()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "commerce.delivery", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: 201, Body: out.Data, Audit: &audit.Event{Action: "commerce.delivery", TargetType: "commerce_checkout", TargetID: id}}, nil
	})
}
