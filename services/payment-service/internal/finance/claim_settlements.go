package finance

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/payment-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// A payment institution confirms a direct insurer-to-claimant payment.
// Implementations authenticate the payer and beneficiary independently.
// No production adapter or wallet transfer is enabled by this interface.
type ClaimStatementReader interface {
	ReadClaim(context.Context, ids.ID) (ClaimStatement, error)
}

type ClaimStatement struct {
	Award               domainkit.ClaimAward
	State               string
	ReceiptRef          string
	SettledAt           time.Time
	PayerVerified       bool
	BeneficiaryVerified bool
	Final               bool
}

type claimQuery interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func claimReceipt(ctx context.Context, db claimQuery, id ids.ID) (out domainkit.ClaimSettlementReceipt, e error) {
	e = db.QueryRow(ctx, `SELECT receipt_id,claim_id,provider_account_id,award_digest,evidence_digest,settled_at
 FROM insurer_settlement_receipts WHERE claim_id=$1`, id).Scan(&out.ID, &out.Claim, &out.Provider, &out.Digest, &out.Evidence, &out.SettledAt)
	if e == nil {
		out.State = "SETTLED"
	}
	return
}

func (s *Service) ClaimReceipt(ctx context.Context, id ids.ID) (domainkit.ClaimSettlementReceipt, error) {
	if e := core.Require(ctx, platform.ArtisanService); e != nil {
		return domainkit.ClaimSettlementReceipt{}, e
	}
	out, e := claimReceipt(ctx, s.DB, id)
	if errors.Is(e, pgx.ErrNoRows) {
		e = core.Fail(404, "CLAIM_SETTLEMENT_NOT_FOUND")
	}
	return out, e
}

func (s *Service) ReconcileClaim(ctx context.Context, id ids.ID, expected domainkit.ClaimSettlementCheck, key string) (out domainkit.ClaimSettlementReceipt, e error) {
	if e = core.Require(ctx, platform.ArtisanService); e != nil {
		return
	}
	_, bad := hex.DecodeString(expected.Digest)
	if id.ValidateV7() != nil || expected.Provider.ValidateV7() != nil || key != "claim-settlement:"+id.String() || bad != nil || len(expected.Digest) != 64 {
		return out, core.Fail(422, "INVALID_CLAIM_SETTLEMENT_SCOPE")
	}
	mismatch := core.Fail(409, "CLAIM_SETTLEMENT_MISMATCH")
	unavailable := core.Fail(503, "CLAIM_SETTLEMENT_UNAVAILABLE")
	if prior, err := claimReceipt(ctx, s.DB, id); err == nil {
		if prior.Digest != expected.Digest || prior.Provider != expected.Provider {
			return out, mismatch
		}
		return prior, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	adapter, err := s.Adapter(expected.Provider)
	if err != nil || adapter.Claims == nil || s.Environment == "production" {
		return out, unavailable
	}
	cfg, err := s.dvaConfig(ctx, expected.Provider)
	if err != nil || cfg.ID != expected.Provider || !cfg.Approved || !cfg.Operational || cfg.Mode != "test" || cfg.ApprovalRef == "" || !contains(cfg.Capabilities, "CLAIM_SETTLEMENT_READBACK") {
		return out, unavailable
	}
	// The institution receives only a claim identifier. Expected money,
	// claimant, payor and statement references cannot be echoed back to us.
	proof, err := adapter.Claims.ReadClaim(ctx, id)
	if err != nil || proof.State == "PENDING" {
		return out, unavailable
	}
	a := proof.Award
	if proof.State != "SETTLED" || !proof.Final || !proof.PayerVerified || !proof.BeneficiaryVerified || len(proof.ReceiptRef) < 3 || len(proof.ReceiptRef) > 160 || strings.TrimSpace(proof.ReceiptRef) != proof.ReceiptRef ||
		proof.SettledAt.IsZero() || proof.SettledAt.After(time.Now()) || a.Provider != expected.Provider || a.Claim != id || a.Digest() != expected.Digest ||
		!contains(cfg.Currencies, a.Currency) || a.Amount < cfg.MinMinor || a.Amount > cfg.MaxMinor {
		return out, mismatch
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	var raw []byte
	var current ProviderConfig
	if err = tx.QueryRow(ctx, "SELECT config FROM provider_accounts WHERE provider_account_id=$1 FOR SHARE", a.Provider).Scan(&raw); err != nil {
		return out, err
	}
	if json.Unmarshal(raw, &current) != nil || core.Fingerprint(current) != core.Fingerprint(cfg) {
		return out, unavailable
	}
	external := core.Fingerprint([]string{cfg.Name, cfg.MerchantRef, proof.ReceiptRef})
	settlement := core.Fingerprint([]string{a.InsurerRef, a.SettlementRef})
	tag, err := tx.Exec(ctx, `INSERT INTO insurer_settlement_receipts(receipt_id,claim_id,provider_account_id,award_digest,external_digest,
 evidence_digest,amount_minor,currency,policy_version,settled_at,settlement_digest) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) ON CONFLICT DO NOTHING`,
		ids.New(), id, a.Provider, expected.Digest, external, core.Fingerprint(proof), a.Amount, a.Currency, cfg.Version, proof.SettledAt, settlement)
	if err != nil {
		return out, err
	}
	receipt, err := claimReceipt(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (receipt.Digest != expected.Digest || receipt.Provider != expected.Provider) {
		return out, mismatch
	}
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() == 1 {
		if err = s.Audit(ctx, tx, "insurance.direct_settlement_confirmed", id.String(), receipt); err != nil {
			return out, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return out, err
	}
	return receipt, nil
}
