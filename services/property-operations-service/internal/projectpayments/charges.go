// Package projectpayments stores source payment authorizations. Payment owns
// collections, custody, releases, refunds and account balances.
package projectpayments

import (
	"context"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/jackc/pgx/v5"
)

type Proposal struct {
	ID              ids.ID    `json:"charge_id"`
	Reference       ids.ID    `json:"reference_id"`
	Wallet          ids.ID    `json:"payer_wallet_id"`
	Policy          ids.ID    `json:"policy_id"`
	PolicyVersion   string    `json:"policy_version"`
	Phase           string    `json:"phase"`
	Mode            string    `json:"mode"`
	Amount          int64     `json:"amount_minor"`
	Tax             int64     `json:"tax_minor"`
	Fee             int64     `json:"fee_minor"`
	RequiresCustody bool      `json:"requires_custody"`
	Expires         time.Time `json:"expires_at"`
}

type Authorization struct {
	Proposal
	Approval       ids.ID `json:"approval_id,omitempty"`
	ApprovalDigest string `json:"approval_digest"`
}

type AuthorizedCharge struct {
	domainkit.ProjectCharge
	AuthorizedAt time.Time `json:"authorized_at"`
}

func Changed() error {
	return apperrors.Conflict("PROJECT_CHARGE_CHANGED", "Refresh the exact project payable, phase and payment authorization.")
}

func Unavailable() error {
	return apperrors.Unavailable("The project payment service is unavailable. Retry with the same charge reference.")
}

// Payables uses the original source signer and preserves the actor and
// company delegation from the authorized request context.
func Payables(ctx context.Context, supplier *httpx.Client, in domainkit.ProjectPayableRequest) ([]domainkit.ProjectPayable, error) {
	var result struct {
		Data struct {
			Items []domainkit.ProjectPayable `json:"items"`
		} `json:"data"`
	}
	if supplier == nil {
		return nil, Unavailable()
	}
	if in.Schedule.Grant.Source == platform.DomainBusinessOperations {
		ctx = requestcontext.WithOrganization(ctx, in.Sponsor)
	}
	path := "/internal/v1/vendor-artisan/project-supply/contracts/" + in.Schedule.Grant.Contract.String() + "/payables"
	if err := supplier.Do(ctx, httpx.Request{Method: http.MethodPost, Path: path, Body: in}, &result); err != nil {
		return nil, httpx.ToAppError(err)
	}
	seen := make(map[ids.ID]bool, len(result.Data.Items))
	for _, item := range result.Data.Items {
		if !item.Valid() || item.Currency != in.Schedule.Grant.Currency || seen[item.Reference] {
			return nil, Changed()
		}
		seen[item.Reference] = true
	}
	return result.Data.Items, nil
}

func Prepare(in Proposal, scope domainkit.ProjectPayableRequest, actor ids.ID, items []domainkit.ProjectPayable, now time.Time) (domainkit.ProjectCharge, error) {
	g := scope.Schedule.Grant
	if !scope.Schedule.Valid(now) || in.ID.ValidateV7() != nil || in.Reference.ValidateV7() != nil || in.Expires.IsZero() || in.Expires.After(g.Expires) || in.Expires.After(now.Add(24*time.Hour)) {
		return domainkit.ProjectCharge{}, Changed()
	}
	for _, item := range items {
		if item.Reference != in.Reference {
			continue
		}
		c := domainkit.ProjectCharge{ID: in.ID, Source: g.Source, Project: g.Project, Property: g.Property, Grant: g.ID,
			Contract: g.Contract, Sponsor: scope.Sponsor, Actor: actor, PayerWallet: in.Wallet, Policy: in.Policy, PolicyVersion: in.PolicyVersion,
			Payable: item, ScheduleDigest: scope.Schedule.Digest, Phase: in.Phase, Mode: in.Mode,
			Amount: in.Amount, Tax: in.Tax, Fee: in.Fee, RequiresCustody: in.RequiresCustody, Expires: in.Expires.UTC().Truncate(time.Microsecond)}
		if scope.Receipt != nil {
			c.HandoverDigest = scope.Receipt.Handover.Digest
		}
		// A proposal has no approval ID yet. Validate all the payable fields
		// using the already verified charge ID as the temporary shape check.
		c.Approval = c.ID
		c.Digest = c.ComputeDigest()
		if !c.Valid(now) || c.Phase == "DEPOSIT" && (c.Tax != 0 || c.Fee != 0) {
			return domainkit.ProjectCharge{}, Changed()
		}
		c.Approval, c.Digest = ids.Nil, ""
		return c, nil
	}
	return domainkit.ProjectCharge{}, Changed()
}

func AcceptedReleaseProof(c domainkit.ProjectCharge, scope domainkit.ProjectPayableRequest, items []domainkit.ProjectPayable) (ReleaseProof, error) {
	if c.Sponsor != scope.Sponsor || c.ScheduleDigest != scope.Schedule.Digest ||
		c.HandoverDigest != "" && (scope.Receipt == nil || scope.Receipt.Handover.Digest != c.HandoverDigest) {
		return ReleaseProof{}, Changed()
	}
	for _, live := range items {
		if live.Reference != c.Payable.Reference || live.ReceiptDigest == "" {
			continue
		}
		approved := c.Payable
		if approved.ReceiptDigest == "" {
			approved.ReceiptDigest = live.ReceiptDigest
		}
		if reflect.DeepEqual(approved, live) {
			return ReleaseProof{ID: c.ID, ReceiptDigest: live.ReceiptDigest, Condition: "ACCEPTANCE", ExpiresAt: scope.Schedule.Grant.Expires}, nil
		}
	}
	return ReleaseProof{}, Changed()
}

// Reserve serializes approvals for a project and prevents caps being reused
// across overlapping requests, modes, lines and payable installments.
func Reserve(ctx context.Context, tx pgx.Tx, c domainkit.ProjectCharge, schedule domainkit.ProjectSchedule, now time.Time) (bool, error) {
	if !c.Valid(now) || !schedule.Valid(now) || c.ScheduleDigest != schedule.Digest || c.Grant != schedule.Grant.ID ||
		c.Contract != schedule.Grant.Contract || c.Project != schedule.Grant.Project || c.Property != schedule.Grant.Property || c.Source != schedule.Grant.Source {
		return false, Changed()
	}
	var lineLimit int64
	for _, line := range schedule.Lines {
		if line.ID == c.Payable.Line && line.Kind == c.Payable.Kind {
			lineLimit = line.Ceiling
			break
		}
	}
	if c.Amount > lineLimit {
		return false, Changed()
	}
	key := "project-charge:" + string(c.Source) + ":" + c.Grant.String()
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", key); err != nil {
		return false, err
	}
	prior, err := Read(ctx, tx, c.Source, c.Sponsor, c.Grant, c.ID)
	if err == nil {
		if prior.Digest == c.Digest {
			return false, nil
		}
		return false, Changed()
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	var project, line, payable int64
	var stale bool
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(amount_minor),0),
 coalesce(sum(amount_minor) FILTER (WHERE line_id=$4),0),
 coalesce(sum(amount_minor) FILTER (WHERE payable_id=$5),0),
 coalesce(bool_or(schedule_digest<>$6 OR (payable_id=$5 AND (line_id<>$4 OR charge->>'phase'='FINAL'))),false)
 FROM property_operations.project_charges WHERE source_domain=$1 AND sponsor_id=$2 AND grant_id=$3`,
		c.Source, c.Sponsor, c.Grant, c.Payable.Line, c.Payable.Reference, c.ScheduleDigest).Scan(&project, &line, &payable, &stale)
	if err != nil {
		return false, err
	}
	remaining := c.Payable.Amount - payable
	if stale || c.Amount > schedule.Grant.Budget-project || c.Amount > lineLimit-line || c.Amount > remaining || c.Phase == "FINAL" && c.Amount != remaining {
		return false, apperrors.Conflict("PROJECT_PAYMENT_LIMIT", "The grant, approved line or payable has insufficient uncommitted funds.")
	}
	_, err = tx.Exec(ctx, `INSERT INTO property_operations.project_charges
 (id,source_domain,sponsor_id,grant_id,line_id,payable_id,approval_id,approval_digest,digest,schedule_digest,amount_minor,charge)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, c.ID, c.Source, c.Sponsor, c.Grant, c.Payable.Line, c.Payable.Reference,
		c.Approval, c.ApprovalDigest(), c.Digest, c.ScheduleDigest, c.Amount, c)
	return err == nil, err
}

func Read(ctx context.Context, q database.Querier, source platform.Domain, sponsor, grant, charge ids.ID) (domainkit.ProjectCharge, error) {
	a, err := ReadAuthorization(ctx, q, source, sponsor, grant, charge)
	return a.ProjectCharge, err
}

func ReadAuthorization(ctx context.Context, q database.Querier, source platform.Domain, sponsor, grant, charge ids.ID) (AuthorizedCharge, error) {
	var a AuthorizedCharge
	err := q.QueryRow(ctx, `SELECT charge,authorized_at FROM property_operations.project_charges
 WHERE source_domain=$1 AND sponsor_id=$2 AND grant_id=$3 AND id=$4`, source, sponsor, grant, charge).Scan(&a.ProjectCharge, &a.AuthorizedAt)
	if err == nil && (a.ID != charge || a.Sponsor != sponsor || a.Source != source || a.Grant != grant || a.Digest != a.ComputeDigest() || a.AuthorizedAt.IsZero()) {
		return AuthorizedCharge{}, Changed()
	}
	return a, err
}
