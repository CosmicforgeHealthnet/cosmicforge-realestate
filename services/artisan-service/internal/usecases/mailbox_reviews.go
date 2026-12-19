package usecases

import (
	"context"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

// Called under the same per-mailbox advisory lock as the recovery challenge.
// Only refer the matching account. Neither the Admin task nor its key includes
// the supplied email, a public challenge identifier or any authentication data.
func requestMailboxReview(ctx context.Context, tx pgx.Tx, challenge ids.ID) error {
	_, err := tx.Exec(ctx, `INSERT INTO provider_mailbox_reviews(id,account_id)
 SELECT $1,a.id FROM provider_email_challenges c JOIN domain_accounts a
 ON a.id=c.recipient_id AND a.email=c.email AND a.status='ACTIVE'
 WHERE c.id=$2 AND c.purpose='RECOVERY' AND c.inactive_at IS NULL AND c.expires_at>now()
 AND NOT EXISTS(SELECT FROM provider_mailbox_reviews p WHERE p.account_id=a.id AND (p.state='PENDING' OR p.requested_at>now()-interval '24 hours'))`, ids.New(), challenge)
	return err
}

type mailboxReferral struct {
	ID, Account ids.ID
	Attempts    int
	Active      bool
}

func (s *svc) sweepMailboxReviews(ctx context.Context) error {
	// Reserve the next attempt before contacting Admin. The stable source key
	// recovers a successful handoff even if the worker dies before recording it.
	rows, err := s.rt.Pool.Query(ctx, `WITH due AS (
 SELECT id FROM provider_mailbox_reviews WHERE next_attempt<=now() ORDER BY next_attempt,id LIMIT 10 FOR UPDATE SKIP LOCKED)
 UPDATE provider_mailbox_reviews p SET next_attempt=now()+make_interval(mins=>1<<p.attempts),
 attempts=least(6,p.attempts+1) FROM due d,domain_accounts a WHERE d.id=p.id AND a.id=p.account_id
 RETURNING p.id,p.account_id,p.attempts,a.status='ACTIVE'`)
	if err != nil {
		return err
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[mailboxReferral])
	if err != nil {
		return err
	}
	for _, item := range items {
		state := "INACTIVE"
		var adminCase *ids.ID
		if item.Active {
			if id, ok := s.referMailbox(ctx, item); ok {
				state, adminCase = "REFERRED", &id
			} else if item.Attempts < 6 {
				continue
			} else {
				state = "EXHAUSTED"
			}
		}
		if err := database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			tag, e := tx.Exec(ctx, `UPDATE provider_mailbox_reviews SET state=$2,next_attempt=NULL,admin_case=$3 WHERE id=$1 AND attempts=$4 AND state='PENDING'`, item.ID, state, adminCase, item.Attempts)
			if e != nil || tag.RowsAffected() == 0 {
				return e
			}
			_, e = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "mailbox.review", TargetType: "mailbox_review", TargetID: item.ID, Changes: map[string]any{"state": state, "attempts": item.Attempts}})
			return e
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *svc) referMailbox(ctx context.Context, item mailboxReferral) (ids.ID, bool) {
	if s.admin == nil {
		return ids.Nil, false
	}
	ref := "mailbox-review:" + item.ID.String()
	var response struct {
		Data struct {
			ID        ids.ID `json:"id"`
			Source    string `json:"source_service"`
			Reference string `json:"source_reference"`
			Kind      string `json:"kind"`
			Subject   string `json:"subject_service"`
			Account   ids.ID `json:"subject_account_id"`
		}
	}
	body := map[string]any{
		"kind": "HIGH_RISK", "source_reference": ref, "title": "Review request for mailbox recovery assistance",
		"summary":         "An unverified requester asked for assistance. Independently establish identity before providing support. This request is not proof of compromise or authority to change access.",
		"subject_service": platform.ArtisanService, "subject_account_id": item.Account,
	}
	err := s.admin.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/cases", IdempotencyKey: ref, Body: body}, &response)
	d := response.Data
	return d.ID, err == nil && d.ID.ValidateV7() == nil && d.Reference == ref && d.Source == string(platform.ArtisanService) && d.Subject == d.Source && d.Account == item.Account && d.Kind == "HIGH_RISK"
}
