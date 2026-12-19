package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

type factoryOrder struct {
	ID, Workspace, Product, SKU ids.ID
	Revision, Version           int64
	Unit, State                 string
	Custom                      bool
}

type factoryDesign struct {
	Version  int64  `json:"version"`
	Width    int    `json:"width_mm"`
	Height   int    `json:"height_mm"`
	Depth    int    `json:"depth_mm"`
	Drawing  string `json:"design"`
	Material string `json:"material"`
	Finish   string `json:"finish"`
	Sample   string `json:"sample_reference"`
}

type factoryOffer struct {
	Version  int64     `json:"version"`
	Design   string    `json:"design_digest"`
	Total    int64     `json:"total_minor"`
	Deposit  *int64    `json:"deposit_minor"`
	Currency string    `json:"currency"`
	Days     int       `json:"lead_days"`
	Until    time.Time `json:"valid_until"`
	Terms    string    `json:"terms"`
}

func missingFactoryOrder() error {
	return apperrors.NotFound("CUSTOM_ORDER_NOT_FOUND", "No matching manufacturing order.")
}
func factoryConflict() error {
	return apperrors.Conflict("PRODUCTION_CHANGED", "Refresh the order and verify the current stage, materials and approvals.")
}

func (o factoryOrder) scope(until time.Time) domainkit.CommerceQuote {
	return domainkit.CommerceQuote{Lines: []domainkit.QuotedLine{{CommerceLine: domainkit.CommerceLine{Product: o.Product}}}, Expires: until}
}

func readFactoryOrder(ctx context.Context, db querier, id ids.ID, buyer, lock bool) (factoryOrder, error) {
	var o factoryOrder
	where := "w.created_by=$2"
	if buyer {
		if !signedBuyer(ctx, domainkit.ActorID(ctx)) {
			return o, missingFactoryOrder()
		}
		where = "o.buyer_ref=$2"
	}
	sql := `SELECT o.id,o.workspace_id,o.product_id,o.sku_id,o.product_version,o.version,o.unit,o.state,o.buyer_ref IS NOT NULL
 FROM vendor_custom_orders o JOIN provider_workspaces w ON w.id=o.workspace_id WHERE o.id=$1 AND ` + where
	if lock {
		sql += " FOR UPDATE OF o"
	}
	err := db.QueryRow(ctx, sql, id, domainkit.ActorID(ctx)).Scan(&o.ID, &o.Workspace, &o.Product, &o.SKU, &o.Revision, &o.Version, &o.Unit, &o.State, &o.Custom)
	if errors.Is(err, pgx.ErrNoRows) {
		return o, missingFactoryOrder()
	}
	return o, err
}

func (s *svc) lockFactory(ctx context.Context, tx pgx.Tx, o factoryOrder, checks saleChecks) error {
	if !s.rt.Now().Before(checks.validUntil) {
		return staleSale()
	}
	if err := checks.lock(ctx, tx, o.scope(checks.validUntil)); err != nil {
		return err
	}
	mode := "READY_STOCK"
	if o.Custom {
		mode = "MADE_TO_ORDER"
	}
	var ok bool
	err := tx.QueryRow(ctx, `SELECT true FROM vendor_products p JOIN vendor_product_versions v ON v.product_id=p.id AND p.version=v.version
 JOIN vendor_product_skus k ON k.product_id=p.id AND k.variant_id=$3
 JOIN provider_onboarding_flows f ON f.workspace_id=p.workspace_id
 JOIN provider_role_applications a ON a.flow_id=f.id AND a.role='VENDOR' AND a.details->'merchant_models' ? 'MANUFACTURER'
 JOIN provider_publication_policies pp ON pp.id=$6
 WHERE p.id=$1 AND p.version=$2 AND p.workspace_id=$7 AND v.payload->'listing_modes' ? $4 AND pp.policy->'listing_modes' ? $4
 AND pp.policy->>'retired'='false' AND v.payload->>'currency'='NGN'
 AND v.payload->'variants' @> jsonb_build_array(jsonb_build_object('id',k.variant_id))
 AND v.payload->'attributes'->>'unit_of_sale'=$5 FOR SHARE OF a,k`, o.Product, o.Revision, o.SKU, mode, o.Unit, checks.scopes[0].Policy, o.Workspace).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return staleSale()
	}
	return err
}

func (s *svc) createFactoryOrder(buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in domainkit.ManufacturingRequest
		var checks saleChecks
		var o factoryOrder
		pre := func(ctx context.Context) error {
			if !validStockQuantity(in.Quantity, in.Unit) || !jobText(in.Brief) || in.Product.ValidateV7() != nil || in.SKU.ValidateV7() != nil || in.Revision < 1 {
				return apperrors.InvalidRequest("Choose a published product revision, SKU, quantity, unit and manufacturing brief.")
			}
			if buyer && !signedBuyer(ctx, domainkit.ActorID(ctx)) {
				return missingFactoryOrder()
			}
			o = factoryOrder{ID: ids.New(), Product: in.Product, SKU: in.SKU, Revision: in.Revision, Unit: in.Unit, State: "APPROVED", Version: 1, Custom: buyer}
			var e error
			checks, e = s.verifySale(ctx, o.scope(s.rt.Now().Add(time.Hour)))
			if e != nil {
				return e
			}
			o.Workspace = checks.scopes[0].Workspace
			return nil
		}
		s.rt.CommandWithPre(w, r, "manufacturing.create", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if e := checks.allowNewSale(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			if e := s.lockFactory(ctx, tx, o, checks); e != nil {
				return domainkit.Change{}, e
			}
			var customer *ids.ID
			actor := domainkit.ActorID(ctx)
			if buyer {
				o.State = "REQUESTED"
				customer = &actor
			}
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_custom_orders(id,buyer_ref,workspace_id,product_id,product_version,sku_id,qty,unit,state,balance_id)
 SELECT $1,$2,w.id,$4,$5,$6,$7::text::numeric,$8,$9,$11 FROM provider_workspaces w WHERE w.id=$3 AND ($2::uuid IS NOT NULL OR w.created_by=$10)`, o.ID, customer, o.Workspace, o.Product, o.Revision, o.SKU, in.Quantity, in.Unit, o.State, actor, ids.New())
			if e != nil {
				return domainkit.Change{}, e
			}
			if tag.RowsAffected() != 1 {
				return domainkit.Change{}, missingFactoryOrder()
			}
			return s.factoryHistory(ctx, tx, o, "create", in, false, 201)
		})
	}
}

func (s *svc) factoryHistory(ctx context.Context, tx pgx.Tx, o factoryOrder, action string, payload any, private bool, status int) (domainkit.Change, error) {
	audience := "PARTIES"
	if private {
		audience = "FACTORY"
	}
	raw, err := json.Marshal([]any{o.ID, o.Version, action, payload})
	if err != nil {
		return domainkit.Change{}, err
	}
	receipt := domainkit.ManufacturingReceipt{ID: o.ID, Version: o.Version, State: o.State, Digest: security.SHA256Hex(raw)}
	actor := domainkit.ActorID(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO vendor_manufacturing_history(order_id,version,actor_ref,audience,action,state,snapshot,digest)
 VALUES($1,$2,NULLIF($3::uuid,'00000000-0000-0000-0000-000000000000'::uuid),$4,$5,$6,$7,$8)`, o.ID, o.Version, actor, audience, action, o.State, payload, receipt.Digest)
	if err != nil {
		return domainkit.Change{}, err
	}
	event := "artisan.custom_order.changed.v1"
	switch action {
	case "consume":
		event = "artisan.production.started.v1"
	case "complete":
		event = "artisan.production.completed.v1"
	case "quality-check":
		if o.State == "REWORK" {
			event = "artisan.quality.rejected.v1"
		}
	}
	err = s.emit(ctx, tx, event, "custom_order", o.ID, map[string]any{"id": o.ID, "state": o.State, "version": o.Version})
	return domainkit.Change{Body: receipt, Status: status, Audit: &audit.Event{Action: "manufacturing." + strings.ReplaceAll(action, "-", "_"), TargetType: "custom_order", TargetID: o.ID}}, err
}

func (s *svc) changeFactoryOrder(action string, buyer bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var err error
		var id ids.ID
		var version *int64
		var body any
		switch action {
		case "return-refund":
			in := new(factoryRefundReceipt)
			body, version = in, &in.Version
		case "variations":
			in := new(factoryVariation)
			body, version = in, &in.Version
		case "decide-variation":
			in := new(domainkit.ManufacturingVariationDecision)
			body, version = in, &in.Version
		case "dispatch":
			in := new(factoryDispatch)
			body, version = in, &in.Version
		case "receive":
			in := new(domainkit.ManufacturingHandover)
			body, version = in, &in.Version
		case "installation":
			in := new(domainkit.ManufacturingInstallation)
			body, version = in, &in.Version
		case "earnings":
			in := new(factoryEarnings)
			body, version = in, &in.Version
		case "authorize-deposit", "authorize-balance":
			in := new(domainkit.ManufacturingConsent)
			body, version = in, &in.Version
		case "specifications", "changes":
			in := new(factoryDesign)
			body, version = in, &in.Version
		case "quote":
			in := new(factoryOffer)
			body, version = in, &in.Version
		case "approve-design", "accept", "inspect":
			in := new(domainkit.ManufacturingApproval)
			body, version = in, &in.Version
		case "plan":
			in := new(factoryPlan)
			body, version = in, &in.Version
		case "steps":
			in := new(factoryStep)
			body, version = in, &in.Version
		case "complete":
			in := new(factoryFinish)
			body, version = in, &in.Version
		case "quality-check":
			in := new(factoryQC)
			body, version = in, &in.Version
		case "consume":
			in := new(factoryConsume)
			body, version = in, &in.Version
		default:
			in := new(domainkit.ManufacturingDecision)
			body, version = in, &in.Version
		}
		if action != "plan" {
			id, err = pathID(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
		}
		var previous factoryOrder
		var checks saleChecks
		validate := action != "cancel" && action != "defects" && action != "claim" && action != "return" && action != "remedy" && action != "resolve" && action != "dispute" && action != "installation"
		pre := func(ctx context.Context) error {
			if p, ok := body.(*factoryPlan); ok {
				id = p.Order
			}
			previous, err = readFactoryOrder(ctx, s.rt.Pool, id, buyer, false)
			if err != nil {
				return err
			}
			if *version != previous.Version {
				return factoryConflict()
			}
			if _, ok := body.(*factoryRefundReceipt); ok {
				if err := requireStaffStepUp(ctx, s.rt.Pool); err != nil {
					return err
				}
				if previous.State != "WARRANTY_CLAIM" || !previous.Custom {
					return factoryConflict()
				}
				return s.checkAdvance(ctx, previous, action)
			}
			if in, ok := body.(*domainkit.ManufacturingInstallation); ok {
				checks, err = s.installationProof(ctx, in)
				return err
			}
			if in, ok := body.(*domainkit.ManufacturingVariationDecision); ok && in.Accept != nil && !*in.Accept {
				// A rejection never creates obligations and cannot depend on the seller remaining eligible.
				validate = false
			}
			if validate {
				checks, err = s.verifySale(ctx, previous.scope(s.rt.Now().Add(time.Hour)))
				if err != nil {
					return err
				}
				if in, ok := body.(*factoryEarnings); ok {
					return s.authorizeFactory(ctx, previous, checks, in)
				}
				if action == "variations" || action == "decide-variation" || action == "steps" || action == "quality-check" || action == "plan" || action == "consume" || action == "complete" || action == "changes" || action == "inspect" || action == "dispatch" || action == "receive" {
					return s.checkAdvance(ctx, previous, action)
				}
			}
			return err
		}
		s.rt.CommandWithPre(w, r, "manufacturing."+strings.ReplaceAll(action, "-", "_"), body, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			o, e := readFactoryOrder(ctx, tx, id, buyer, true)
			if e != nil {
				return domainkit.Change{}, e
			}
			if o != previous {
				return domainkit.Change{}, factoryConflict()
			}
			if in, ok := body.(*factoryRefundReceipt); ok {
				return s.acceptCustomReturn(ctx, tx, o, in)
			}
			if action == "quote" || action == "accept" {
				if e = checks.allowNewSale(ctx, tx); e != nil {
					return domainkit.Change{}, e
				}
			}
			if validate {
				if e = s.lockFactory(ctx, tx, o, checks); e != nil {
					return domainkit.Change{}, e
				}
			}
			if in, ok := body.(*domainkit.ManufacturingInstallation); ok {
				if e = s.linkInstallation(ctx, tx, o, in, checks); e != nil {
					return domainkit.Change{}, e
				}
				return s.commitFactory(ctx, tx, o, o.State, action, map[string]bool{"job_linked": true}, false)
			}
			if in, ok := body.(*factoryVariation); ok {
				return s.proposeVariation(ctx, tx, o, in)
			}
			if in, ok := body.(*domainkit.ManufacturingDecision); ok && action == "return" {
				if !jobText(in.Reason) {
					return domainkit.Change{}, apperrors.InvalidRequest("Supply a reason.")
				}
				return s.factoryReturn(ctx, tx, o, in)
			}
			next, e := s.factoryTransition(ctx, tx, o, action, body)
			if e != nil {
				return domainkit.Change{}, e
			}
			private := action == "plan" || action == "consume" || action == "steps" || action == "quality-check" || action == "complete"
			switch input := body.(type) {
			case *factoryDispatch:
				body = map[string]any{"tracking_reference": input.Tracking, "valid_until": input.Until}
			case *domainkit.ManufacturingHandover:
				body = map[string]bool{"delivery_confirmed": true}
			}
			return s.commitFactory(ctx, tx, o, next, action, body, private)
		})
	}
}

func (s *svc) commitFactory(ctx context.Context, tx pgx.Tx, o factoryOrder, next, action string, body any, private bool) (domainkit.Change, error) {
	if next == "" {
		return domainkit.Change{}, factoryConflict()
	}
	o.Version++
	o.State = next
	_, err := tx.Exec(ctx, `UPDATE vendor_custom_orders SET state=$2,version=$3,updated_at=clock_timestamp(),
 design_version=CASE WHEN $2='DESIGNED' THEN $3 ELSE design_version END,
 quote_version=CASE WHEN $2='DESIGNED' THEN NULL WHEN $2='QUOTED' THEN $3 ELSE quote_version END WHERE id=$1`, o.ID, next, o.Version)
	if err != nil {
		return domainkit.Change{}, err
	}
	return s.factoryHistory(ctx, tx, o, action, body, private, 200)
}

func (s *svc) factoryTransition(ctx context.Context, tx pgx.Tx, o factoryOrder, action string, body any) (string, error) {
	state := o.State
	switch in := body.(type) {
	case *domainkit.ManufacturingVariationDecision:
		return decideVariation(ctx, tx, o, in)
	case *factoryDispatch:
		return dispatchFactory(ctx, tx, o, in)
	case *domainkit.ManufacturingHandover:
		return deliverFactory(ctx, tx, o, in)
	case *factoryEarnings:
		if state == "AWAITING_DEPOSIT" || state == "FINISHED" {
			tag, e := tx.Exec(ctx, `INSERT INTO vendor_factory_advances(order_id,payment_id,phase,valid_until,quote_digest,deposit_minor,wallet_ref,attestation_ref)
 SELECT id,$6,$7,$8,$2,$3,$4,$5 FROM vendor_custom_orders WHERE id=$1 AND $8>clock_timestamp()`, o.ID, in.digest, in.amount, in.wallet.ID, in.proof.ID, in.payment, in.phase, in.expires)
			if e == nil && tag.RowsAffected() != 1 {
				return "", factoryConflict()
			}
			if state == "FINISHED" {
				return "BALANCE_READY", e
			}
			return "DEPOSIT_READY", e
		}
	case *domainkit.ManufacturingConsent:
		if (state == "DEPOSIT_READY" && action == "authorize-deposit" || state == "BALANCE_READY" && action == "authorize-balance") && in.Authorize && len(in.Terms) == 64 {
			tag, e := tx.Exec(ctx, `UPDATE vendor_factory_advances a SET amount_minor=$2,terms_digest=$3,next_check=now()
 FROM vendor_custom_orders o WHERE a.order_id=$1 AND o.id=a.order_id AND a.retired_at IS NULL AND a.valid_until>clock_timestamp() AND a.phase=CASE WHEN o.state='DEPOSIT_READY' THEN 'DEPOSIT' ELSE 'BALANCE' END
 AND a.quote_digest=$4 AND a.deposit_minor=$5 AND $2>=a.deposit_minor AND a.terms_digest IS NULL`, o.ID, in.Amount, in.Terms, in.Agreement, in.Deposit)
			if e == nil && tag.RowsAffected() != 1 {
				return "", factoryConflict()
			}
			if state == "BALANCE_READY" {
				return "BALANCE_PENDING", e
			}
			return "PAYMENT_PENDING", e
		}
	case *factoryDesign:
		if !o.Custom || action == "specifications" && state != "REQUESTED" || action == "changes" && state != "DESIGNED" && state != "APPROVED_DESIGN" && state != "QUOTED" && state != "APPROVED" {
			return "", factoryConflict()
		}
		if min(in.Width, in.Height, in.Depth) < 1 || max(in.Width, in.Height, in.Depth) > 1000000 || !jobText(in.Material) || !jobText(in.Finish) || !jobText(in.Drawing) || !jobText(in.Sample) {
			return "", apperrors.InvalidRequest("Supply dimensions in mm, material, finish, design and sample reference.")
		}
		return "DESIGNED", nil
	case *factoryOffer:
		if state != "APPROVED_DESIGN" {
			return "", factoryConflict()
		}
		if in.Total < 1 || in.Total > 9000000000000000 || in.Deposit == nil || *in.Deposit < 0 || *in.Deposit > in.Total || in.Currency != "NGN" || in.Days < 1 || in.Days > 730 || !jobText(in.Terms) || !in.Until.After(s.rt.Now()) {
			return "", apperrors.InvalidRequest("Specify the NGN price, deposit, lead time, terms and expiry.")
		}
		tag, e := tx.Exec(ctx, `UPDATE vendor_custom_orders o SET quote_until=$2 FROM vendor_manufacturing_history h
 WHERE o.id=$1 AND h.order_id=o.id AND h.version=o.design_version AND h.digest=$3 AND $2>clock_timestamp()`, o.ID, in.Until, in.Design)
		if e == nil && tag.RowsAffected() != 1 {
			return "", factoryConflict()
		}
		return "QUOTED", e
	case *domainkit.ManufacturingApproval:
		var deposit int64
		e := tx.QueryRow(ctx, `SELECT coalesce((h.snapshot->>'deposit_minor')::bigint,0) FROM vendor_manufacturing_history h JOIN vendor_custom_orders o ON o.id=h.order_id
 WHERE o.id=$1 AND h.version=$2 AND h.digest=$3 AND (o.state<>'QUOTED' OR o.quote_until>clock_timestamp())`, o.ID, o.Version, in.Digest).Scan(&deposit)
		if errors.Is(e, pgx.ErrNoRows) {
			return "", factoryConflict()
		}
		if e != nil {
			return "", e
		}
		switch {
		case action == "approve-design" && state == "DESIGNED":
			return "APPROVED_DESIGN", nil
		case action == "accept" && state == "QUOTED":
			if deposit > 0 {
				return "AWAITING_DEPOSIT", nil
			}
			return "APPROVED", nil
		case action == "inspect" && state == "PASSED":
			return "ACCEPTED", nil
		}
	case *factoryFinish:
		if !jobText(in.Reason) {
			return "", apperrors.InvalidRequest("Supply a completion record.")
		}
		if (o.Custom && state == "ACCEPTED") || (!o.Custom && state == "PASSED") {
			return "FINISHED", receiveProduction(ctx, tx, o, in.Serial)
		}
	case *domainkit.ManufacturingDecision:
		if !jobText(in.Reason) {
			return "", apperrors.InvalidRequest("Supply a reason.")
		}
		if action == "defects" && state == "PASSED" {
			return "REWORK", nil
		}
		if action == "cancel" {
			switch state {
			case "APPROVED", "PLANNED":
				if state == "PLANNED" {
					if e := releaseProduction(ctx, tx, o.ID); e != nil {
						return "", e
					}
				}
				return factoryCancelled(ctx, tx, o.ID, "CANCELLED")
			case "REQUESTED", "DESIGNED", "APPROVED_DESIGN", "QUOTED", "DEPOSIT_READY", "AWAITING_DEPOSIT":
				return "CANCELLED", nil

			}
		}
		return factoryClaim(ctx, tx, o, action)
	case *factoryPlan:
		if state == "APPROVED" {
			return "PLANNED", planProduction(ctx, tx, o, in)
		}
	case *factoryConsume:
		if state == "PLANNED" {
			return "IN_PROGRESS", consumeProduction(ctx, tx, o, in)
		}
	case *factoryStep:
		if state == "IN_PROGRESS" || state == "REWORK" {
			var ready bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM vendor_production_orders WHERE order_id=$1 AND pending_variation IS NULL)", o.ID).Scan(&ready); err != nil {
				return "", err
			}
			if ready {
				return recordFactoryStep(ctx, tx, o, in)
			}
		}
	case *factoryQC:
		if state == "QUALITY_CHECK" && jobText(in.Report) {
			if in.Outcome == "PASS" {
				return "PASSED", nil
			}
			if in.Outcome == "REJECT" {
				return "REWORK", nil
			}
		}
	}
	return "", factoryConflict()
}
