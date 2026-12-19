package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func (s *svc) issueSiteInvoice(w http.ResponseWriter, r *http.Request) {
	request, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Order     ids.ID `json:"order_id"`
		Reference ids.ID `json:"reference"`
		Quantity  string `json:"quantity"`
		Amount    int64  `json:"amount_minor"`
		Version   int64  `json:"version"`
	}
	pre := func(ctx context.Context) error {
		v, e := s.projectScope(ctx, request, true)
		if e != nil {
			return e
		}
		if !v.Item.InvoiceRequired || input.Order.ValidateV7() != nil || input.Reference.ValidateV7() != nil || input.Amount <= 0 || !validStockQuantity(input.Quantity, v.Item.Unit) {
			return staleProject()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "project.invoice", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		seller := domainkit.ActorID(ctx)
		invoice := ids.New()
		var digest string
		// The issuer can only invoice the awarded order from their own active
		// workspace, never an invitation or another competing seller's award.
		e := tx.QueryRow(ctx, `SELECT encode(sha256(convert_to(jsonb_build_array(o.id,b.id,b.terms,b.amount,b.qty,p.digest,$4::uuid,$5::uuid,w.id)::text,'UTF8')),'hex')
 FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id
 JOIN project_supply_requests p ON p.id=b.request_id
 JOIN project_supply_invites i ON i.request_id=p.id AND i.listing_id=b.listing_id
 JOIN provider_workspaces w ON w.id=i.workspace_id AND w.created_by=b.seller
 JOIN provider_role_grants g ON g.workspace_id=w.id AND g.role='VENDOR' AND g.state='ACTIVE'
 WHERE o.id=$1 AND p.id=$2 AND b.seller=$3 AND o.dispatched_at IS NOT NULL AND o.expired_at IS NULL
 AND o.version=$6 AND b.amount=$7 AND b.qty=$8::text::numeric FOR UPDATE OF o FOR SHARE OF g,w`, input.Order, request, seller, invoice, input.Reference, input.Version, input.Amount, input.Quantity).Scan(&digest)
		if e != nil {
			return domainkit.Change{}, projectError(e)
		}
		tag, e := tx.Exec(ctx, `INSERT INTO project_supplier_invoices(id,order_id,seller,reference,amount,quantity,digest)
 VALUES($1,$2,$3,$4,$5,$6::text::numeric,$7) ON CONFLICT DO NOTHING`, invoice, input.Order, seller, input.Reference, input.Amount, input.Quantity, digest)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		return s.finishSiteInvoice(ctx, tx, input.Order, input.Version, invoice, digest, "invoiced", 201)
	})
}

func (s *svc) matchSiteInvoice(w http.ResponseWriter, r *http.Request) {
	request, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input domainkit.ProjectMatchInput
	var scope projectScope
	pre := func(ctx context.Context) error {
		var e error
		scope, e = s.projectScope(ctx, request, false)
		if e != nil {
			return e
		}
		if !scope.Item.InvoiceRequired || input.Order.ValidateV7() != nil || input.Invoice.ValidateV7() != nil || len(input.Digest) != 64 {
			return staleProject()
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "project.match_invoice", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		var order ids.ID
		e := tx.QueryRow(ctx, `SELECT o.id FROM project_supply_orders o JOIN project_supply_offers b ON b.id=o.offer_id
 JOIN project_supplier_invoices i ON i.order_id=o.id AND i.seller=b.seller AND i.amount=b.amount AND i.quantity=b.qty
 WHERE o.id=$1 AND b.request_id=$2 AND i.id=$3 AND i.digest=$4 AND o.version=$5 AND o.dispatched_at IS NOT NULL FOR UPDATE OF o`, input.Order, request, input.Invoice, input.Digest, input.Version).Scan(&order)
		if e != nil {
			return domainkit.Change{}, projectError(e)
		}
		// Derive the receipt hash from each immutable entry, including every
		// partial shipment, and prove the physical total and recorded balance.
		tag, e := tx.Exec(ctx, `INSERT INTO project_invoice_matches(invoice_id,principal,receipt_digest)
 SELECT i.id,$3,encode(sha256(convert_to(jsonb_agg(jsonb_build_array(x.id,x.reference,x.actor_id,x.qty) ORDER BY x.id)::text,'UTF8')),'hex')
 FROM project_supplier_invoices i JOIN project_supply_orders o ON o.id=i.order_id AND o.received=i.quantity
 JOIN project_site_entries x ON x.order_id=o.id AND x.action='RECEIVE' AND x.actor_id=$3
 WHERE o.id=$1 AND i.id=$2 GROUP BY i.id HAVING sum(x.qty)=i.quantity ON CONFLICT DO NOTHING`, order, input.Invoice, scope.Contractor)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, staleProject()
		}
		return s.finishSiteInvoice(ctx, tx, order, input.Version, input.Invoice, input.Digest, "matched", 200)
	})
}

func (s *svc) finishSiteInvoice(ctx context.Context, tx pgx.Tx, order ids.ID, version int64, invoice ids.ID, digest, action string, status int) (domainkit.Change, error) {
	tag, e := tx.Exec(ctx, "UPDATE project_supply_orders SET version=version+1 WHERE id=$1 AND version=$2", order, version)
	if e != nil {
		return domainkit.Change{}, e
	}
	if tag.RowsAffected() != 1 {
		return domainkit.Change{}, staleProject()
	}
	e = s.supplyEvent(ctx, tx, order, action, version+1)
	return domainkit.Change{Status: status, Body: map[string]any{"invoice_id": invoice, "digest": digest, "version": version + 1}, Audit: &audit.Event{Action: "project." + action, TargetType: "project_invoice", TargetID: invoice}}, e
}
