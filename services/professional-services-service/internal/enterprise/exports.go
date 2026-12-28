package enterprise

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/engagements"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/finance"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/reports"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// StatementLine is one charge of one assignment.
type StatementLine struct {
	RowKey      string `json:"row_key"`
	ExternalRef string `json:"external_ref"`
	MandateID   ids.ID `json:"mandate_id"`
	InvoiceID   ids.ID `json:"invoice_id"`
	Number      string `json:"number"`
	ChargeID    ids.ID `json:"charge_id"`
	Digest      string `json:"digest"`
	AmountMinor int64  `json:"amount_minor"`
}

// Statement gathers the open charges of a portfolio for one decision. Each
// charge keeps its own approval and its own payment.
type Statement struct {
	core.Base
	PortfolioID ids.ID          `json:"portfolio_id"`
	Number      string          `json:"number"`
	Currency    string          `json:"currency"`
	Lines       []StatementLine `json:"lines"`
	TotalMinor  int64           `json:"total_minor"`
	Digest      string          `json:"digest"`
	CreatedBy   ids.ID          `json:"created_by"`
	ApprovedBy  *ids.ID         `json:"approved_by"`
	ApprovedAt  *time.Time      `json:"approved_at"`
}

func openStatement(c *core.C, _ core.None) (Statement, error) {
	x, err := portfolio(c, c.ID("id"), "REQUESTER")
	if err != nil {
		return Statement{}, err
	}
	s := Statement{Base: c.New("OPEN"), PortfolioID: x.ID, Currency: x.Currency, CreatedBy: c.P.Account}
	if _, err = core.Lock[Portfolio](c, "portfolios", "portfolio", x.ID); err != nil {
		return s, err
	}
	if s.Lines, err = core.All[StatementLine](c, `(SELECT r.row_key,r.external_ref,h.mandate_id,h.invoice_id,i.number,h.id AS charge_id,h.digest,h.amount_minor FROM batch_rows r JOIN charges h ON h.mandate_id=r.mandate_id AND h.state='PROPOSED' AND h.currency=$2 JOIN invoices i ON i.id=h.invoice_id
		WHERE r.portfolio_id=$1 AND NOT EXISTS(SELECT FROM portfolio_statements p, jsonb_array_elements(p.lines) l WHERE p.portfolio_id=$1 AND p.state='OPEN' AND l->>'charge_id'=h.id::text)) q ORDER BY row_key,charge_id LIMIT 500`, x.ID, x.Currency); err != nil {
		return s, err
	}
	if len(s.Lines) == 0 {
		return s, core.Refuse("NOTHING_TO_APPROVE", "No assignment of this portfolio has a new charge.")
	}
	for _, l := range s.Lines {
		s.TotalMinor += l.AmountMinor
	}
	var n int
	if _, err = c.Scan([]any{&n}, `SELECT count(*)::int+1 FROM portfolio_statements WHERE portfolio_id=$1`, x.ID); err != nil {
		return s, err
	}
	s.Number = fmt.Sprintf("PS-%s-%04d", x.ID.String()[24:], n)
	s.Digest = digest(map[string]any{"id": s.ID, "number": s.Number, "currency": s.Currency, "lines": s.Lines, "total_minor": s.TotalMinor})
	c.Audit("statement.opened", "portfolio_statement", s.ID, map[string]any{"digest": s.Digest, "total_minor": s.TotalMinor})
	return core.Insert(c, "portfolio_statements", s)
}

func readStatement(c *core.C) (Statement, error) {
	s, err := core.Own[Statement](c, "portfolio_statements", "statement", c.ID("id"))
	if err != nil {
		return s, err
	}
	if _, err = portfolio(c, s.PortfolioID, "VIEWER"); core.Code(err) == "PORTFOLIO_NOT_FOUND" {
		err = core.Missing("statement")
	}
	return s, err
}

// Consent approves one exact statement.
type Consent struct {
	Digest string `json:"digest" schema:"required,min=64,max=64"`
}

func (m *Module) approveStatement(c *core.C, in Consent) (Statement, error) {
	s, err := core.Lock[Statement](c, "portfolio_statements", "statement", c.ID("id"))
	if err != nil {
		return s, err
	}
	if _, err = portfolio(c, s.PortfolioID, "APPROVER"); err != nil {
		return s, err
	}
	if s.CreatedBy == c.P.Account {
		return s, core.Denied("SECOND_PERSON_REQUIRED", "Somebody else must approve this statement.")
	}
	if in.Digest != s.Digest {
		return s, core.Refuse("STATEMENT_CHANGED", "This is not the statement you were shown.")
	}
	if s, err = core.Transition[Statement](c, "portfolio_statements", s.Base, "APPROVED", core.Set{"approved_by": c.P.Account, "approved_at": c.Now()}); err != nil {
		return s, err
	}
	yes := true
	for _, l := range s.Lines {
		// A charge that changed since then stops the whole approval.
		if _, err = m.Finance.Answer(c, client(c.P.Workspace, c.P.Account), l.ChargeID, finance.Answer{Digest: l.Digest, Approve: &yes}); err != nil {
			return s, err
		}
	}
	c.Audit("statement.approved", "portfolio_statement", s.ID, map[string]any{"digest": s.Digest, "charges": len(s.Lines)})
	return s, nil
}

// Export is a signed list of delivered work.
type Export struct {
	core.Base
	PortfolioID ids.ID    `json:"portfolio_id"`
	Content     string    `json:"content"`
	Statement   string    `json:"statement"`
	Algorithm   string    `json:"algorithm"`
	KeyID       string    `json:"key_id"`
	Signature   string    `json:"signature"`
	Rows        int       `json:"rows"`
	CreatedBy   ids.ID    `json:"created_by"`
	ExpiresAt   time.Time `json:"expires_at"`
	Reason      string    `json:"reason"`
}

// ExportInput asks for an export.
type ExportInput struct {
	Days int `json:"days" schema:"required,min=1,max=90"`
}

// exported is a row of an export: references and digests, no report text.
type exported struct {
	RowKey         string     `json:"row_key"`
	ExternalRef    string     `json:"external_ref"`
	Service        string     `json:"service"`
	Region         string     `json:"region"`
	PropertyLabel  string     `json:"property_label"`
	DueOn          *time.Time `json:"due_on"`
	ReportID       ids.ID     `json:"report_id"`
	Revision       int        `json:"revision"`
	Title          string     `json:"title"`
	ManifestDigest string     `json:"manifest_digest"`
	SignedAt       *time.Time `json:"signed_at"`
	ValidUntil     *time.Time `json:"valid_until"`
	ReportState    string     `json:"report_state"`
}

func (m *Module) export(c *core.C, in ExportInput) (Export, error) {
	x, err := portfolio(c, c.ID("id"), "REQUESTER")
	if err != nil {
		return Export{}, err
	}
	list, err := core.All[exported](c, `(SELECT r.row_key,r.external_ref,r.service,r.region,r.data->>'property_label' AS property_label,r.due_on,p.id AS report_id,p.revision,p.title,p.manifest_digest,p.signed_at,p.valid_until,p.state AS report_state FROM batch_rows r JOIN reports p ON p.id=r.report_id AND p.delivered_at IS NOT NULL WHERE r.portfolio_id=$1 ORDER BY r.id LIMIT 10001) q`, x.ID)
	if err != nil {
		return Export{}, err
	}
	if len(list) == 0 {
		return Export{}, core.Refuse("NOTHING_TO_EXPORT", "No assignment of this portfolio has a delivered report.")
	}
	if len(list) > 10000 {
		return Export{}, core.Refuse("EXPORT_TOO_LARGE", "Split this portfolio before you export it.")
	}
	raw, err := json.Marshal(list)
	if err != nil {
		return Export{}, err
	}
	e := Export{Base: c.New("READY"), PortfolioID: x.ID, Content: string(raw), Rows: len(list), CreatedBy: c.P.Account, ExpiresAt: c.Now().AddDate(0, 0, in.Days).Truncate(time.Second)}
	seal, err := m.Signer.Seal(c, map[string]any{"type": "portfolio_export", "id": e.ID, "institution": e.WorkspaceID, "portfolio": x.ID, "rows": e.Rows, "content_sha256": sum(e.Content), "expires_at": e.ExpiresAt})
	if err != nil {
		return Export{}, err
	}
	e.Statement, e.Algorithm, e.KeyID, e.Signature = seal.Statement, seal.Algorithm, seal.KeyID, seal.Signature
	c.Audit("export.created", "portfolio_export", e.ID, map[string]any{"rows": e.Rows, "expires_at": e.ExpiresAt})
	return core.Insert(c, "portfolio_exports", e)
}

// open hands out a live export and records the reader.
func open(c *core.C, e Export, reader string) (Export, error) {
	if e.State != "READY" || !e.ExpiresAt.After(c.Now()) {
		return Export{}, core.Refuse("EXPORT_ENDED", "The export was revoked or has expired.")
	}
	// The seal is checked on every read.
	ok, err := reports.Seal{Statement: e.Statement, Algorithm: e.Algorithm, KeyID: e.KeyID, Signature: e.Signature}.Valid(c)
	if err != nil {
		return Export{}, err
	}
	var said struct {
		Sum string `json:"content_sha256"`
	}
	if !ok || json.Unmarshal([]byte(e.Statement), &said) != nil || said.Sum != sum(e.Content) {
		return Export{}, core.Refuse("EXPORT_DAMAGED", "The export no longer matches its signature.")
	}
	return e, c.InTx(func() error {
		c.Audit("export.read", "portfolio_export", e.ID, map[string]any{"reader": reader})
		return nil
	})
}

func readExport(c *core.C) (Export, error) {
	e, err := core.Own[Export](c, "portfolio_exports", "export", c.ID("id"))
	if err != nil {
		return e, err
	}
	if _, err = portfolio(c, e.PortfolioID, "VIEWER"); err != nil {
		if core.Code(err) == "PORTFOLIO_NOT_FOUND" {
			err = core.Missing("export")
		}
		return Export{}, err
	}
	return open(c, e, c.P.Account.String())
}

func apiExport(c *core.C) (Export, error) {
	e, err := core.Own[Export](c, "portfolio_exports", "export", c.ID("id"))
	if err != nil {
		return e, err
	}
	if _, err = reach(c, e.PortfolioID); err != nil {
		return Export{}, core.Missing("export")
	}
	return open(c, e, "client:"+c.P.Client.String())
}

func revokeExport(c *core.C, in engagements.Reason) (core.Ref, error) {
	e, err := core.Lock[Export](c, "portfolio_exports", "export", c.ID("id"))
	if err != nil {
		return core.Ref{}, err
	}
	if _, err = portfolio(c, e.PortfolioID, "APPROVER"); err != nil {
		return core.Ref{}, err
	}
	if e, err = core.Transition[Export](c, "portfolio_exports", e.Base, "REVOKED", core.Set{"reason": in.Reason}); err != nil {
		return core.Ref{}, err
	}
	c.Audit("export.revoked", "portfolio_export", e.ID, map[string]any{"reason": in.Reason})
	return core.Ref{ID: e.ID, State: e.State}, nil
}
