package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
	"net/http"
)

// A draft pins only the agreed amounts and evidence. Funding, release,
// refund and payout outcomes continue to come from signed readbacks.
func snapshotInvoice(ctx context.Context, tx pgx.Tx, id ids.ID) error {
	tag, e := tx.Exec(ctx, `INSERT INTO provider_invoice_versions(invoice_id,version,schedule,lines,amount_minor,tax_minor,discount_minor,deposit_minor)
 SELECT i.id,i.version,s.schedule,i.lines,i.amount_minor,i.tax_minor,i.discount_minor,i.deposit_minor
 FROM provider_commercial_invoices i LEFT JOIN provider_invoice_periods s ON s.source=i.source AND s.source_id=i.source_id
 WHERE i.id=$1 AND i.issued_at IS NULL AND (s.source IS NULL OR s.schedule IS NOT NULL)
 AND (i.source<>'MANUFACTURING' OR s.schedule IS NOT NULL)`, id)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return invoiceChanged()
	}
	return nil
}

// Refresh requires explicit review and preserves the previous draft.
// A change to an issued document still requires a separate credit.
func (s *svc) refreshInvoice(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Version int64 `json:"version"`
		Amount  int64 `json:"amount_minor"`
	}
	s.rt.Command(w, r, "finance.invoice.refresh", &input, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		actor := domainkit.ActorID(ctx)
		var in invoiceInput
		var role string
		e := tx.QueryRow(ctx, `SELECT workspace_id,source,source_id,role FROM provider_commercial_invoices WHERE id=$1 AND issuer=$2 AND version=$3 AND issued_at IS NULL FOR UPDATE`, id, actor, input.Version).Scan(&in.Workspace, &in.Source, &in.Ref, &role)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, invoiceChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = financeOwner(ctx, tx, in.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if e = requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		if e = staffRole(ctx, tx, in.Workspace, role); e != nil {
			return domainkit.Change{}, e
		}
		if e = lockInvoiceSource(ctx, tx, in); e != nil {
			return domainkit.Change{}, e
		}
		// Preserve the original amount even for drafts from before this feature.
		_, e = tx.Exec(ctx, `INSERT INTO provider_invoice_versions(invoice_id,version,lines,amount_minor,tax_minor,discount_minor,deposit_minor)
 SELECT id,version,lines,amount_minor,tax_minor,discount_minor,deposit_minor FROM provider_commercial_invoices WHERE id=$1
 ON CONFLICT DO NOTHING`, id)
		if e != nil {
			return domainkit.Change{}, e
		}
		tag, e := tx.Exec(ctx, `UPDATE provider_commercial_invoices i SET version=i.version+1,lines=s.lines,amount_minor=s.amount_minor,
 tax_minor=s.tax_minor,discount_minor=s.discount_minor,deposit_minor=s.deposit_minor
 FROM provider_commercial_sources s LEFT JOIN provider_invoice_periods p ON p.source=s.source AND p.source_id=s.source_id,
 provider_invoice_versions v WHERE i.id=$1 AND v.invoice_id=i.id AND v.version=i.version AND s.workspace_id=i.workspace_id
 AND s.source=i.source AND s.source_id=i.source_id AND s.role=i.role AND s.direction=i.direction AND s.warehouse_id IS NOT DISTINCT FROM i.warehouse_id
 AND s.eligible AND s.amount_minor=$2 AND s.amount_minor>s.deposit_minor AND
 (s.lines,s.amount_minor,s.tax_minor,s.discount_minor,s.deposit_minor,p.schedule)
 IS DISTINCT FROM (i.lines,i.amount_minor,i.tax_minor,i.discount_minor,i.deposit_minor,v.schedule)`, id, input.Amount)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, invoiceChanged()
		}
		if e = snapshotInvoice(ctx, tx, id); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Body: map[string]any{"id": id, "version": input.Version + 1, "state": "DRAFT"}, Audit: &audit.Event{Action: "finance.invoice.refresh", TargetType: "commercial_invoice", TargetID: id}}, nil
	})
}

func (s *svc) contractInvoices(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	ctx := r.Context()
	var raw json.RawMessage
	e = s.rt.Pool.QueryRow(ctx, `SELECT jsonb_build_object('contract_id',c.id,'version',c.version,'state',c.state,'occurrences',
 jsonb_agg(jsonb_build_object('booking_id',b.id,'starts_at',t.starts_at,'ends_at',t.ends_at,'time_zone',t.zone,
 'state',b.state,'visit_state',b.visit_state,'billable',s.eligible AND p.schedule IS NOT NULL,
 'invoice_id',i.id,'invoice_version',i.version,'amount_minor',i.amount_minor,'currency',i.currency,
 'issued_at',i.issued_at,'due_at',i.due_at,'outstanding_minor',CASE WHEN i.issued_at IS NOT NULL THEN i.outstanding_minor END,
 'review',i.exception) ORDER BY t.starts_at,b.id))
 FROM artisan_service_contracts c JOIN artisan_service_bookings b ON b.contract_id=c.id
 JOIN artisan_service_slots t ON t.id=b.slot_id JOIN artisan_services a ON a.id=t.service_id
 JOIN provider_workspace_memberships m ON m.workspace_id=a.workspace_id AND m.account_id=$2 AND m.membership='OWNER'
 JOIN domain_accounts d ON d.id=m.account_id AND d.status='ACTIVE'
 JOIN provider_commercial_sources s ON s.source='SERVICE' AND s.source_id=b.id AND s.workspace_id=m.workspace_id
 JOIN provider_invoice_periods p ON p.source='SERVICE' AND p.source_id=b.id
 LEFT JOIN provider_invoice_balances i ON i.workspace_id=m.workspace_id AND i.source='SERVICE' AND i.source_id=b.id AND i.issuer=$2
 WHERE c.id=$1 GROUP BY c.id`, id, domainkit.ActorID(ctx)).Scan(&raw)
	if errors.Is(e, pgx.ErrNoRows) {
		e = missingInvoice()
	}
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, raw)
}
