package finance

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A statement is a final direct settlement at an independent institution.
// An ordinary platform collection receipt does not identify a seller payment.
type ProjectStatementReader interface {
	ReadProjectSettlement(context.Context, string) (ProjectStatement, error)
}

type ProjectStatement struct {
	Provider                                          ids.ID
	Reference                                         string
	Charge                                            domainkit.ProjectCharge
	State                                             string
	SettledAt                                         time.Time
	Direct, PayerVerified, BeneficiaryVerified, Final bool
}

type ExternalProjectRequest struct {
	Quote     ids.ID `json:"quote_id"`
	Provider  ids.ID `json:"provider_account_id"`
	Reference string `json:"reference"`
}

type ExternalProjectRecord struct {
	ID        ids.ID    `json:"record_id"`
	Quote     ids.ID    `json:"quote_id"`
	Provider  ids.ID    `json:"provider_account_id"`
	Digest    string    `json:"digest"`
	Amount    int64     `json:"amount_minor"`
	Currency  string    `json:"currency"`
	State     string    `json:"state"`
	SettledAt time.Time `json:"settled_at"`
}

var projectReferencePattern = regexp.MustCompile(`^[[:alnum:]][[:alnum:]._:/-]{2,159}$`)

func (s *Service) RecordExternalProject(ctx context.Context, in ExternalProjectRequest, key string) (ExternalProjectRecord, error) {
	var out ExternalProjectRecord
	invalid := core.Fail(409, "EXTERNAL_PROJECT_RECEIPT_MISMATCH")
	unavailable := core.Fail(503, "EXTERNAL_PROJECT_RECEIPT_UNAVAILABLE")
	if in.Quote.ValidateV7() != nil || in.Provider.ValidateV7() != nil || !projectReferencePattern.MatchString(in.Reference) || key != "project-external:"+in.Quote.String() {
		return out, core.Fail(422, "EXTERNAL_PROJECT_RECEIPT_REQUIRED")
	}
	p, err := core.Caller(ctx)
	if err != nil {
		return out, err
	}
	var c domainkit.ProjectCharge
	var entity, category string

	err = s.DB.QueryRow(ctx, `SELECT q.snapshot->'project',w.legal_entity,pol.policy_key
 FROM project_charge_bindings b JOIN locked_quotes q USING(quote_id) JOIN wallets w ON w.wallet_id=q.payer_wallet_id JOIN financial_policies pol ON pol.policy_id=q.policy_id
 WHERE b.quote_id=$1 AND q.source_service=$2 AND b.mode='EXTERNAL' AND b.phase<>'DEPOSIT'`, in.Quote, p.Service).Scan(&c, &entity, &category)
	if err != nil || c.Mode != domainkit.ProjectExternal || c.ID != in.Quote || ProjectPayer(ctx, c) != nil {
		return out, core.Fail(403, "EXTERNAL_PROJECT_SCOPE_REQUIRED")
	}
	walletCtx := ctx
	if c.Source == platform.DomainBusinessOperations {
		walletCtx = core.CompanyPurchaseContext(ctx, c.PayerWallet)
	}
	w, err := s.OwnWallet(walletCtx, c.PayerWallet)
	if err != nil || w.State != "ACTIVE" {
		return out, core.Fail(403, "PROJECT_PAYER_SCOPE_REQUIRED")
	}

	ref := core.Fingerprint(in.Reference)
	prior := func(db querier) (ExternalProjectRecord, error) {
		var record ExternalProjectRecord
		var digest string
		e := db.QueryRow(ctx, `SELECT record_id,quote_id,provider_account_id,reference_digest,settled_at FROM project_external_records WHERE quote_id=$1`, in.Quote).Scan(&record.ID, &record.Quote, &record.Provider, &digest, &record.SettledAt)
		if e != nil {
			return record, e
		}
		if digest != ref || record.Provider != in.Provider {
			return ExternalProjectRecord{}, invalid
		}
		record.State, record.Digest, record.Amount, record.Currency = "SETTLED_EXTERNALLY", c.Digest, c.Amount, c.Payable.Currency
		return record, nil
	}
	if rec, e := prior(s.DB); !errors.Is(e, pgx.ErrNoRows) {
		return rec, e
	}
	// Source approval may precede the quote lock on this recording-only
	// path. Use the actual source timestamp, never client-provided dates.
	authorized, err := s.VerifyProjectApproval(ctx, c)
	if err != nil {
		return out, err
	}
	adapter, err := s.Adapter(in.Provider)
	if err != nil || adapter.Projects == nil || s.Environment == "production" {
		return out, unavailable
	}
	cfg, err := s.dvaConfig(ctx, in.Provider)
	if err != nil || cfg.Mode != "test" || !cfg.Approved || !cfg.Operational || cfg.ID != in.Provider || cfg.ApprovalRef == "" || cfg.LegalEntity != entity ||
		!contains(cfg.Capabilities, "PROJECT_SETTLEMENT_READBACK") || !contains(cfg.Currencies, c.Payable.Currency) || !contains(cfg.Categories, category) || c.Amount < cfg.MinMinor || c.Amount > cfg.MaxMinor {
		return out, unavailable
	}

	// The adapter gets only an opaque transfer reference. The amount, parties,
	// and authorization digest are independently obtained from its statement.
	proof, err := adapter.Projects.ReadProjectSettlement(ctx, in.Reference)
	if err != nil || proof.State == "PENDING" {
		return out, unavailable
	}
	if proof.State != "SETTLED" || !proof.Final || !proof.Direct || !proof.PayerVerified || !proof.BeneficiaryVerified || proof.Provider != in.Provider ||
		proof.Reference != in.Reference || proof.Charge.ComputeDigest() != c.Digest || proof.Charge.Digest != c.Digest || proof.SettledAt.Before(authorized) || proof.SettledAt.After(time.Now()) || !proof.SettledAt.Before(c.Expires) {
		return out, invalid
	}

	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var active bool
	err = tx.QueryRow(ctx, `SELECT config=$2::jsonb FROM provider_accounts WHERE provider_account_id=$1 FOR SHARE`, in.Provider, cfg).Scan(&active)
	if err != nil {
		return out, err
	}
	if !active {
		return out, unavailable
	}
	if err = VerifyProjectWallet(ctx, tx, c); err != nil {
		return out, err
	}
	tag, err := tx.Exec(ctx, `INSERT INTO project_external_records(record_id,quote_id,provider_account_id,reference_digest,statement_digest,settled_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`, ids.New(), in.Quote, in.Provider, ref, core.Fingerprint(proof), proof.SettledAt)
	if err != nil {
		return out, err
	}
	rec, err := prior(tx)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, invalid
	}
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() == 0 {
		return rec, nil
	}
	if err = s.Audit(ctx, tx, "project.external_recorded", rec.ID.String(), rec); err != nil {
		return out, err
	}
	return rec, tx.Commit(ctx)
}
