package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

// AdvisoryRanker may rank existing local suggestion categories. No amounts,
// free text, identifiers, private links or individual records cross this port.
type AdvisoryRanker interface {
	Rank(context.Context, AdvisoryRequest) (AdvisoryResponse, error)
}

type AdvisoryRequest struct {
	Version string         `json:"version"`
	Counts  map[string]int `json:"action_counts"`
	Digest  string         `json:"digest"`
}

type AdvisoryResponse struct {
	Digest   string   `json:"digest"`
	Model    string   `json:"model_version"`
	Priority []string `json:"priority"`
}

type advisoryReceipt struct {
	Request  AdvisoryRequest
	Model    string
	Priority []string
	Status   string
}

var advisoryModel = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)

// NewWithAdvisoryRanker is the explicit integration seam for an approved
// ranking authority. Standard deployments do not supply one.
func NewWithAdvisoryRanker(rt *domainkit.Runtime, ranker AdvisoryRanker) domainkit.App {
	return newWithAuthorities(rt, nil, ranker)
}

func advisoryConsent(ctx context.Context, tx pgx.Tx, actor ids.ID, access reportAccess) (int64, error) {
	if !access.Owner {
		return 0, reportForbidden()
	}
	var version int64
	err := tx.QueryRow(ctx, `SELECT version FROM provider_privacy_preferences WHERE account_id=$1 AND consent AND NOT restricted FOR SHARE`, actor).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, reportForbidden()
	}
	return version, err
}

func actionCounts(raw json.RawMessage) (AdvisoryRequest, error) {
	var view struct {
		Items []struct {
			Action string `json:"action"`
		} `json:"items"`
	}
	if e := json.Unmarshal(raw, &view); e != nil {
		return AdvisoryRequest{}, e
	}
	q := AdvisoryRequest{Version: "provider-action-counts-1", Counts: map[string]int{}}
	for _, item := range view.Items {
		q.Counts[item.Action]++
	}
	encoded, e := json.Marshal(q)
	if e != nil {
		return AdvisoryRequest{}, e
	}
	q.Digest = security.SHA256Hex(encoded)
	return q, nil
}

func rankActions(ctx context.Context, adapter AdvisoryRanker, q AdvisoryRequest) advisoryReceipt {
	receipt := advisoryReceipt{Request: q, Priority: []string{}, Status: "DISABLED"}
	if adapter == nil {
		return receipt
	}
	if len(q.Counts) == 0 {
		receipt.Status = "EMPTY"
		return receipt
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	q.Counts = maps.Clone(q.Counts)
	r, e := adapter.Rank(ctx, q)
	if e != nil || ctx.Err() != nil {
		receipt.Status = "UNAVAILABLE"
		return receipt
	}
	receipt.Status = "REJECTED"
	if r.Digest != q.Digest || !advisoryModel.MatchString(r.Model) || len(r.Priority) != len(receipt.Request.Counts) {
		return receipt
	}
	seen := map[string]bool{}
	for _, action := range r.Priority {
		if seen[action] || receipt.Request.Counts[action] == 0 {
			return receipt
		}
		seen[action] = true
	}
	receipt.Priority = append(receipt.Priority, r.Priority...)
	receipt.Model = r.Model
	receipt.Status = "RANKED"
	return receipt
}

func (a advisoryReceipt) record(ctx context.Context, tx pgx.Tx, id ids.ID, consent int64) error {
	_, e := tx.Exec(ctx, `INSERT INTO provider_advisory_receipts(recommendation_id,consent_version,request_version,request_digest,request_counts,model_version,result,priority)
 VALUES($1,$2,$3,$4,$5,nullif($6,''),$7,$8)`, id, consent, a.Request.Version, a.Request.Digest, a.Request.Counts, a.Model, a.Status, a.Priority)
	return e
}
