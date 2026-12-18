package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
	"github.com/jackc/pgx/v5"
)

func (s *svc) requestStatement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Workspace ids.ID    `json:"workspace_id"`
		Role      string    `json:"role"`
		From      time.Time `json:"from"`
		Until     time.Time `json:"until"`
	}
	s.rt.Command(w, r, "finance.statement.request", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if in.Role != "ARTISAN" && in.Role != "VENDOR" || in.From.IsZero() || !in.Until.After(in.From) || in.Until.Sub(in.From) > 31*24*time.Hour {
			return domainkit.Change{}, apperrors.InvalidRequest("Choose a role and an interval up to 31 days.")
		}
		if e := financeOwner(ctx, tx, in.Workspace); e != nil {
			return domainkit.Change{}, e
		}
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		p, _ := serviceauth.PrincipalFrom(ctx)
		id := ids.New()
		var expires time.Time
		e := tx.QueryRow(ctx, `INSERT INTO provider_statement_exports(id,workspace_id,role,requested_by,session_id,starts_at,ends_at)
 VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING valid_until`, id, in.Workspace, in.Role, domainkit.ActorID(ctx), p.Delegation.ActorSessionID, in.From, in.Until).Scan(&expires)
		return domainkit.Change{Status: 201, Body: map[string]any{"id": id, "valid_until": expires}, Audit: &audit.Event{Action: "finance.statement.request", TargetType: "statement_export", TargetID: id}}, e
	})
}

func (s *svc) buildStatements(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `DELETE FROM provider_statement_exports WHERE id IN (SELECT id FROM provider_statement_exports WHERE valid_until<=now() LIMIT 100 FOR UPDATE SKIP LOCKED)`); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `WITH due AS (SELECT * FROM provider_statement_exports WHERE snapshot IS NULL AND valid_until>now()
 ORDER BY id LIMIT 5 FOR UPDATE SKIP LOCKED)
 UPDATE provider_statement_exports dest SET snapshot=jsonb_build_object('as_of',now(),'from',x.starts_at,'until',x.ends_at,
 'workspace_id',x.workspace_id,'role',x.role,'documents',coalesce((SELECT jsonb_agg(`+invoiceSummary+` ORDER BY i.id)
 FROM provider_invoice_balances i WHERE i.workspace_id=x.workspace_id AND i.issuer=x.requested_by AND i.role=x.role AND i.issued_at>=x.starts_at AND i.issued_at<x.ends_at),'[]'::jsonb),
 'expenses',coalesce((SELECT jsonb_agg(to_jsonb(ex)-'created_by'-'detail' ORDER BY ex.id) FROM provider_expenses ex
 WHERE ex.workspace_id=x.workspace_id AND ex.created_by=x.requested_by AND ex.role=x.role
 AND ex.occurred_at>=x.starts_at AND ex.occurred_at<x.ends_at),'[]'::jsonb)) FROM due x WHERE dest.id=x.id`)
		return e
	})
}

func (s *svc) readStatement(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var out json.RawMessage
	e = database.WithTx(r.Context(), s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return e
		}
		p, _ := serviceauth.PrincipalFrom(ctx)
		var workspace ids.ID
		e := tx.QueryRow(ctx, `SELECT workspace_id,snapshot FROM provider_statement_exports WHERE id=$1 AND requested_by=$2 AND session_id=$3 AND valid_until>clock_timestamp() FOR SHARE`, id, domainkit.ActorID(ctx), p.Delegation.ActorSessionID).Scan(&workspace, &out)
		if errors.Is(e, pgx.ErrNoRows) {
			return missingInvoice()
		}
		if e != nil {
			return e
		}
		if e = financeOwner(ctx, tx, workspace); e != nil {
			return e
		}
		_, e = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "finance.statement.read", TargetType: "statement_export", TargetID: id})
		return e
	})
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if len(out) == 0 {
		domainkit.Data(w, 200, map[string]string{"state": "PENDING"})
		return
	}
	w.Header().Set("Content-Disposition", "attachment; filename=statement.json")
	domainkit.Data(w, 200, out)
}
