package usecases

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/jackc/pgx/v5"
)

func invoiceChanged() error {
	return apperrors.Conflict("INVOICE_CHANGED", "Review the original obligation, the current balance and any previous documents.")
}
func missingInvoice() error {
	return apperrors.NotFound("INVOICE_NOT_FOUND", "No matching commercial document.")
}
func financeOwner(ctx context.Context, db querier, workspace ids.ID) error {
	var ok bool
	e := db.QueryRow(ctx, `SELECT true FROM provider_workspace_memberships m JOIN domain_accounts a ON a.id=m.account_id
 WHERE m.workspace_id=$1 AND m.account_id=$2 AND m.membership='OWNER' AND a.status='ACTIVE' FOR SHARE OF m,a`, workspace, domainkit.ActorID(ctx)).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return missingInvoice()
	}
	return e
}

type invoiceInput struct {
	Workspace ids.ID    `json:"workspace_id"`
	Source    string    `json:"source"`
	Ref       ids.ID    `json:"source_id"`
	Due       time.Time `json:"due_at"`
}

// Lock the actual business record before reading its current commercial
// snapshot. Source and column identifiers are fixed here, never supplied by a caller.
func lockInvoiceSource(ctx context.Context, tx pgx.Tx, in invoiceInput) error {
	table := map[string]string{
		"GOODS": "vendor_seller_orders", "MANUFACTURING": "vendor_custom_orders", "POS": "vendor_pos_receipts",
		"RENTAL": "vendor_rentals", "SERVICE": "artisan_service_bookings", "SUPPLY": "vendor_purchase_orders",
		"PURCHASE": "vendor_purchase_orders", "CREW": "artisan_timesheets", "DELIVERY": "vendor_transport_jobs",
	}[in.Source]
	if table == "" || in.Ref.ValidateV7() != nil {
		return apperrors.InvalidRequest("Choose a supported commercial source and record.")
	}
	var ok bool
	e := tx.QueryRow(ctx, "SELECT true FROM "+table+` t WHERE t.id=$1 AND EXISTS(SELECT FROM provider_commercial_sources s
 WHERE s.source=$2 AND s.source_id=t.id AND s.workspace_id=$3) FOR SHARE OF t`, in.Ref, in.Source, in.Workspace).Scan(&ok)
	if errors.Is(e, pgx.ErrNoRows) {
		return missingInvoice()
	}
	return e
}
func (s *svc) draftInvoice(w http.ResponseWriter, r *http.Request) {
	var in invoiceInput
	s.rt.Command(w, r, "finance.invoice.draft", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Due.IsZero() {
			return domainkit.Change{}, apperrors.InvalidRequest("Set the commercial due date.")
		}
		if e := financeOwner(ctx, tx, in.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if e := lockInvoiceSource(ctx, tx, in); e != nil {
			return domainkit.Change{}, e
		}
		var role string
		id := ids.New()
		e := tx.QueryRow(ctx, `INSERT INTO provider_commercial_invoices(id,workspace_id,issuer,role,direction,source,source_id,warehouse_id,currency,lines,amount_minor,tax_minor,discount_minor,deposit_minor,due_at)
 SELECT $1,workspace_id,$2,role,direction,source,source_id,warehouse_id,'NGN',lines,amount_minor,tax_minor,discount_minor,deposit_minor,$3
 FROM provider_commercial_sources WHERE source=$4 AND source_id=$5 AND workspace_id=$6 AND eligible AND amount_minor>deposit_minor
 ON CONFLICT DO NOTHING RETURNING role`, id, domainkit.ActorID(ctx), in.Due, in.Source, in.Ref, in.Workspace).Scan(&role)
		if errors.Is(e, pgx.ErrNoRows) {
			return domainkit.Change{}, invoiceChanged()
		}
		if e != nil {
			return domainkit.Change{}, e
		}
		if e = staffRole(ctx, tx, in.Workspace, role); e != nil {
			return domainkit.Change{}, e
		}
		if e = snapshotInvoice(ctx, tx, id); e != nil {
			return domainkit.Change{}, e
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "version": 1, "state": "DRAFT"}, Audit: &audit.Event{Action: "finance.invoice.draft", TargetType: "commercial_invoice", TargetID: id}}, nil
	})
}

type creditInput struct {
	Version   int64  `json:"version"`
	Reference string `json:"reference"`
	Reason    string `json:"reason"`
	Amount    int64  `json:"amount_minor"`
	Tax       *int64 `json:"tax_minor"`
}

func (s *svc) invoiceAction(credit bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var issue struct {
			Version int64 `json:"version"`
			Amount  int64 `json:"amount_minor"`
		}
		var note creditInput
		var body any = &issue
		name := "finance.invoice.issue"
		if credit {
			body = &note
			name = "finance.invoice.credit"
		}
		s.rt.Command(w, r, name, body, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			var in invoiceInput
			var version int64
			var issued bool
			var role string
			actor := domainkit.ActorID(ctx)
			e := tx.QueryRow(ctx, `SELECT workspace_id,source,source_id,version,issued_at IS NOT NULL,role
 FROM provider_commercial_invoices WHERE id=$1 AND issuer=$2 FOR UPDATE`, id, actor).Scan(&in.Workspace, &in.Source, &in.Ref, &version, &issued, &role)
			if errors.Is(e, pgx.ErrNoRows) {
				return domainkit.Change{}, missingInvoice()
			}
			if e != nil {
				return domainkit.Change{}, e
			}
			if issued != credit || credit && version != note.Version || !credit && version != issue.Version {
				return domainkit.Change{}, invoiceChanged()
			}
			if e = financeOwner(ctx, tx, in.Workspace); e != nil {
				return domainkit.Change{}, e
			}
			if e = requireStaffStepUp(ctx, tx); e != nil {
				return domainkit.Change{}, e
			}
			if e = lockInvoiceSource(ctx, tx, in); e != nil {
				return domainkit.Change{}, e
			}
			state := "ISSUED"
			var noteID *ids.ID
			if credit {
				if in.Source == "CREW" {
					var blocked bool
					if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM artisan_crew_payments WHERE id=$1 AND state NOT IN ('FAILED','REFUNDED'))", id).Scan(&blocked); e != nil {
						return domainkit.Change{}, e
					}
					if blocked {
						return domainkit.Change{}, invoiceChanged()
					}
				}
				if in.Source == "DELIVERY" {
					var blocked bool
					if e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM provider_delivery_payments WHERE id=$1 AND state NOT IN ('FAILED','REFUNDED'))", id).Scan(&blocked); e != nil {
						return domainkit.Change{}, e
					}
					if blocked {
						return domainkit.Change{}, invoiceChanged()
					}
				}
				ref := strings.TrimSpace(note.Reference)
				if len(ref) < 2 || len(ref) > 100 || !jobText(note.Reason) || note.Amount <= 0 || note.Tax == nil || *note.Tax < 0 || *note.Tax > note.Amount {
					return domainkit.Change{}, apperrors.InvalidRequest("Include a reference, credit amount, tax component and reason.")
				}
				n := ids.New()
				tag, e := tx.Exec(ctx, `INSERT INTO provider_credit_notes(id,invoice_id,reference,amount_minor,tax_minor,reason,created_by)
 SELECT $1,id,$3,$4,$5,$6,$7 FROM provider_invoice_balances
 WHERE id=$2 AND $4<=amount_minor-credit_minor-deposit_minor AND $5<=coalesce(tax_minor,0)-tax_credit_minor
 AND $4::bigint-$5::bigint<=amount_minor-credit_minor-deposit_minor-coalesce(tax_minor,0)+tax_credit_minor
 ON CONFLICT DO NOTHING`, n, id, ref, note.Amount, *note.Tax, note.Reason, actor)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, invoiceChanged()
				}
				state, noteID = "CREDITED", &n
			} else {
				if e = staffRole(ctx, tx, in.Workspace, role); e != nil {
					return domainkit.Change{}, e
				}
				tag, e := tx.Exec(ctx, `UPDATE provider_commercial_invoices i SET issued_at=clock_timestamp()
 FROM provider_commercial_sources s WHERE i.id=$1 AND s.workspace_id=i.workspace_id AND s.source=i.source AND s.source_id=i.source_id
 AND s.eligible AND i.amount_minor=$2 AND i.amount_minor=s.amount_minor AND i.lines=s.lines AND i.tax_minor IS NOT DISTINCT FROM s.tax_minor
 AND i.discount_minor=s.discount_minor AND i.deposit_minor=s.deposit_minor
 AND NOT EXISTS(SELECT FROM provider_invoice_periods p WHERE p.source=i.source AND p.source_id=i.source_id AND
 (p.schedule IS NULL OR p.schedule IS DISTINCT FROM (SELECT v.schedule FROM provider_invoice_versions v WHERE v.invoice_id=i.id AND v.version=i.version)))`, id, issue.Amount)
				if e != nil {
					return domainkit.Change{}, e
				}
				if tag.RowsAffected() != 1 {
					return domainkit.Change{}, invoiceChanged()
				}
			}
			if _, e = tx.Exec(ctx, "UPDATE provider_commercial_invoices SET version=version+1 WHERE id=$1", id); e != nil {
				return domainkit.Change{}, e
			}
			if e = s.commercialEvent(ctx, tx, id, version+1, state); e != nil {
				return domainkit.Change{}, e
			}
			result := map[string]any{"id": id, "state": state, "version": version + 1}
			if noteID != nil {
				result["credit_note_id"] = *noteID
			}
			return domainkit.Change{Body: result, Audit: &audit.Event{Action: name, TargetType: "commercial_invoice", TargetID: id}}, nil
		})
	}
}

func (s *svc) commercialEvent(ctx context.Context, tx pgx.Tx, id ids.ID, version int64, state string) error {
	event := "artisan.obligation.changed.v1"
	if state == "ISSUED" {
		event = "artisan.invoice.issued.v1"
	}
	return s.emit(ctx, tx, event, "commercial_invoice", id, map[string]any{"id": id, "version": version, "state": state})
}

func (s *svc) expense(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID    `json:"workspace_id"`
		Role      string    `json:"role"`
		Warehouse *ids.ID   `json:"warehouse_id,omitempty"`
		Invoice   *ids.ID   `json:"invoice_id,omitempty"`
		Reference string    `json:"reference"`
		Category  string    `json:"category"`
		Detail    string    `json:"detail"`
		Amount    int64     `json:"amount_minor"`
		Currency  string    `json:"currency"`
		At        time.Time `json:"occurred_at"`
	}
	s.rt.Command(w, r, "finance.expense.record", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		in.Reference = strings.TrimSpace(in.Reference)
		if !slices.Contains([]string{"MATERIALS", "EQUIPMENT", "LABOUR", "DELIVERY", "OVERHEAD"}, in.Category) || len(in.Reference) < 2 || len(in.Reference) > 100 || !jobText(in.Detail) || in.Currency != "NGN" || in.Amount < 1 || in.Amount > 9000000000000000 || in.At.IsZero() || in.At.After(s.rt.Now()) || in.Role != "VENDOR" && in.Role != "ARTISAN" || in.Role == "ARTISAN" && in.Warehouse != nil {
			return domainkit.Change{}, apperrors.InvalidRequest("Give the role, category, expense reference, details, NGN amount and actual date.")
		}
		if e := financeOwner(ctx, tx, in.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if e := staffRole(ctx, tx, in.Workspace, in.Role); e != nil {
			return domainkit.Change{}, e
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		id := ids.New()
		tag, e := tx.Exec(ctx, `INSERT INTO provider_expenses(id,workspace_id,role,warehouse_id,invoice_id,reference,category,detail,amount_minor,currency,occurred_at,created_by)
 SELECT $1,$2,$3,coalesce($4::uuid,i.warehouse_id),$5,$6,$7,$8,$9,$10,$11,$12 FROM (SELECT true) t LEFT JOIN provider_commercial_invoices i ON i.id=$5
 WHERE ($4::uuid IS NULL OR EXISTS(SELECT FROM vendor_warehouses WHERE workspace_id=$2 AND id=$4))
 AND ($5::uuid IS NULL OR (i.workspace_id=$2 AND i.role=$3 AND i.direction='RECEIVABLE' AND i.issued_at IS NOT NULL
 AND ($4 IS NULL OR i.warehouse_id=$4))) ON CONFLICT DO NOTHING`, id, in.Workspace, in.Role, in.Warehouse, in.Invoice, in.Reference, in.Category, in.Detail, in.Amount, in.Currency, in.At, domainkit.ActorID(ctx))
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, invoiceChanged()
		}
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "state": "RECORDED"}, Audit: &audit.Event{Action: "finance.expense.record", TargetType: "commercial_expense", TargetID: id}}, nil
	})
}
