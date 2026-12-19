package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

type policyDraft struct {
	ID      ids.ID                   `json:"id"`
	Policy  domainkit.ProviderPolicy `json:"policy"`
	Maker   ids.ID                   `json:"maker_id"`
	Checker *ids.ID                  `json:"checker_id,omitempty"`
	Digest  string                   `json:"digest"`
	State   string                   `json:"state"`
}

const policyDraftColumns = "id,policy,maker_id,checker_id,digest,state"

func readPolicyDraft(row pgx.Row) (policyDraft, error) {
	var d policyDraft
	err := row.Scan(&d.ID, &d.Policy, &d.Maker, &d.Checker, &d.Digest, &d.State)
	if errors.Is(err, pgx.ErrNoRows) {
		err = apperrors.NotFound("POLICY_DRAFT_NOT_FOUND", "Category policy draft not found.")
	}
	return d, err
}

func (s *svc) getProviderPolicy(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	d, err := readPolicyDraft(s.rt.Pool.QueryRow(r.Context(), "SELECT "+policyDraftColumns+" FROM provider_policy_drafts WHERE id=$1", id))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, d)
}

func (s *svc) draftProviderPolicy(w http.ResponseWriter, r *http.Request) {
	var policy domainkit.ProviderPolicy
	pre := func(ctx context.Context) error {
		client := s.deps.Subjects[platform.ArtisanService]
		if client == nil {
			return apperrors.Unavailable("Provider is not configured.")
		}
		policy.EffectiveAt = policy.EffectiveAt.UTC()
		if err := client.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/vendor-artisan/taxonomy/validate", Body: policy}, nil); err != nil {
			return httpx.ToAppError(err)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "admin.provider_policy.draft", &policy, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		digest, err := policy.Digest()
		if err != nil {
			return domainkit.Change{}, err
		}
		id := ids.New()
		d, err := readPolicyDraft(tx.QueryRow(ctx, `INSERT INTO provider_policy_drafts(id,type_id,revision,policy,digest,maker_id,state)
			VALUES($1,$2,$3,$4,$5,$6,'DRAFT') ON CONFLICT DO NOTHING RETURNING `+policyDraftColumns, id, policy.TypeID, policy.Version, policy, digest, domainkit.ActorID(ctx)))
		if apperrors.CodeOf(err) == "POLICY_DRAFT_NOT_FOUND" {
			return domainkit.Change{}, apperrors.Conflict("REVISION_EXISTS", "That revision already has a draft.")
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: d, Status: http.StatusCreated, Audit: &audit.Event{Action: "admin.provider_policy.drafted", TargetType: "provider_policy", TargetID: id}}, nil
	})
}

func (s *svc) transitionProviderPolicy(next string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r, "id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in struct {
			Digest    string `json:"digest"`
			Rationale string `json:"rationale"`
		}
		s.rt.Command(w, r, "admin.provider_policy."+strings.ToLower(next), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			d, err := readPolicyDraft(tx.QueryRow(ctx, "SELECT "+policyDraftColumns+" FROM provider_policy_drafts WHERE id=$1 FOR UPDATE", id))
			if err != nil {
				return domainkit.Change{}, err
			}
			actor := domainkit.ActorID(ctx)
			if d.Digest != in.Digest {
				return domainkit.Change{}, apperrors.Conflict("DIGEST_CHANGED", "Review the exact policy version.")
			}
			if next == "SUBMITTED" {
				if actor != d.Maker || d.State != "DRAFT" {
					return domainkit.Change{}, apperrors.PermissionDenied("Only the author may submit an open draft.")
				}
			} else {
				if d.State != "SUBMITTED" || actor == d.Maker {
					return domainkit.Change{}, apperrors.PermissionDenied("A separate supervisor must decide a submitted policy.")
				}
				if len(strings.TrimSpace(in.Rationale)) < 10 || len(in.Rationale) > 4000 {
					return domainkit.Change{}, apperrors.InvalidRequest("Supply a decision rationale of 10 to 4000 characters.")
				}
				if _, err := s.verifyCode(ctx, tx, actor, r.Header.Get(HeaderMFA), true); err != nil {
					return domainkit.Change{}, err
				}
				d.Checker = &actor
			}
			d.State = next
			_, err = tx.Exec(ctx, `UPDATE provider_policy_drafts SET state=$2,checker_id=$3,rationale=$4,updated_at=now() WHERE id=$1`, id, next, d.Checker, in.Rationale)
			return domainkit.Change{Body: d, Audit: &audit.Event{Action: "admin.provider_policy." + strings.ToLower(next), TargetType: "provider_policy", TargetID: id}}, err
		})
	}
}

func (s *svc) publishProviderPolicy(w http.ResponseWriter, r *http.Request) {
	s.applyProviderPolicy(w, r, false)
}

func (s *svc) retireProviderPolicy(w http.ResponseWriter, r *http.Request) {
	s.applyProviderPolicy(w, r, true)
}

func (s *svc) applyProviderPolicy(w http.ResponseWriter, r *http.Request, retirementOnly bool) {
	operation := "admin.provider_policy.publish"
	if retirementOnly {
		operation = "admin.provider_policy.retire"
	}
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var d policyDraft
	pre := func(ctx context.Context) error {
		var err error
		d, err = readPolicyDraft(s.rt.Pool.QueryRow(ctx, "SELECT "+policyDraftColumns+" FROM provider_policy_drafts WHERE id=$1", id))
		if err != nil {
			return err
		}
		if retirementOnly && !d.Policy.Retired {
			return apperrors.Conflict("RETIREMENT_REQUIRED", "Submit a new retirement revision for independent approval.")
		}
		if d.State == "PUBLISHED" {
			return nil
		}
		if d.State != "APPROVED" || d.Checker == nil || *d.Checker == d.Maker {
			return apperrors.Conflict("APPROVAL_REQUIRED", "A supervisor must approve this policy first.")
		}
		client := s.deps.Subjects[platform.ArtisanService]
		if client == nil {
			return apperrors.Unavailable("Provider is not configured.")
		}
		command := domainkit.ProviderPolicyCommand{ID: id, Policy: d.Policy, Maker: d.Maker, Checker: *d.Checker, Digest: d.Digest}
		var response struct {
			Data domainkit.ProviderPolicyCommand
		}
		if err := client.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/vendor-artisan/taxonomy/commands", Body: command, IdempotencyKey: "provider-policy:" + id.String()}, &response); err != nil {
			return httpx.ToAppError(err)
		}
		applied := response.Data
		digest, err := applied.Policy.Digest()
		if err != nil || applied.ID != id || applied.Digest != d.Digest || digest != d.Digest || applied.Maker != d.Maker || applied.Checker != *d.Checker {
			return apperrors.Conflict("POLICY_READBACK_MISMATCH", "Provider did not confirm the approved revision.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, operation, nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		tag, err := tx.Exec(ctx, `UPDATE provider_policy_drafts SET state='PUBLISHED',updated_at=now() WHERE id=$1 AND state='APPROVED'`, id)
		if err != nil {
			return domainkit.Change{}, err
		}
		d.State = "PUBLISHED"
		result := domainkit.Change{Body: d}
		if tag.RowsAffected() == 1 {
			action := "admin.provider_policy.published"
			if d.Policy.Retired {
				action = "admin.provider_policy.retired"
			}
			ev, e := s.rt.Event(ctx, "admin.taxonomy.decision.v1", "provider_policy", id, map[string]any{
				"id": id, "type_id": d.Policy.TypeID, "schema_version": d.Policy.SchemaVersion, "revision": d.Policy.Version, "effective_at": d.Policy.EffectiveAt, "retired": d.Policy.Retired, "digest": d.Digest,
			})
			if e != nil {
				return domainkit.Change{}, e
			}
			result.Events = []events.Envelope{ev}
			result.Audit = &audit.Event{Action: action, TargetType: "provider_policy", TargetID: id}
		}
		return result, nil
	})
}

func (s *svc) categoryRequests(w http.ResponseWriter, r *http.Request) {
	client := s.deps.Subjects[platform.ArtisanService]
	if client == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Provider is not configured."))
		return
	}
	path := "/internal/v1/vendor-artisan/taxonomy/requests"
	query := url.Values{}
	if raw := r.URL.Query().Get("before"); raw != "" {
		id, e := ids.ParseV7(raw)
		if e != nil {
			domainkit.Fail(w, r, apperrors.InvalidRequest("Use a request ID as the cursor."))
			return
		}
		query.Set("before", id.String())
	}
	var result struct{ Data json.RawMessage }
	if e := client.Do(r.Context(), httpx.Request{Method: "GET", Path: path, Query: query}, &result); e != nil {
		domainkit.Fail(w, r, httpx.ToAppError(e))
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, 200, result.Data)
}
