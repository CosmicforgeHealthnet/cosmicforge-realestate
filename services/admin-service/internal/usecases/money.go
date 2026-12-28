package usecases

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Payment refuses certain operations unless two different people stand behind
// them. Admin collects those two people: one proposes, the other approves the
// exact content, and only then is Payment asked. The names it receives come
// from the signed-in accounts, never from the request.

const moneyValid = 72 * time.Hour

// MoneyOperation is a proposed operation and its outcome.
type MoneyOperation struct {
	ID           ids.ID          `json:"id"`
	Operation    string          `json:"operation"`
	Parameters   json.RawMessage `json:"parameters"`
	Body         json.RawMessage `json:"body"`
	Digest       string          `json:"digest"`
	Reason       string          `json:"reason"`
	Approvals    int             `json:"approvals_needed"`
	State        string          `json:"state"`
	ProposedBy   ids.ID          `json:"proposed_by"`
	RejectedBy   *ids.ID         `json:"rejected_by"`
	DecisionNote *string         `json:"decision_note"`
	Result       json.RawMessage `json:"result"`
	ExpiresAt    time.Time       `json:"expires_at"`
	Version      int64           `json:"version"`
	CreatedAt    time.Time       `json:"created_at"`
	ApprovedBy   []ids.ID        `json:"approved_by"`
}

const moneySelect = `SELECT id,capability,parameters,body,digest,reason,approvals,state,proposed_by,rejected_by,decision_note,result,expires_at,version,created_at,
	ARRAY(SELECT approver_id FROM money_operation_approvals a WHERE a.operation_id=o.id ORDER BY approved_at,approver_id) FROM money_operations o `

func (s *svc) money(ctx context.Context, q database.Querier, id ids.ID, lock bool) (MoneyOperation, error) {
	tail := `WHERE id=$1`
	if lock {
		tail += ` FOR UPDATE`
	}
	rows, err := q.Query(ctx, moneySelect+tail, id)
	if err != nil {
		return MoneyOperation{}, err
	}
	m, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[MoneyOperation])
	if errors.Is(err, pgx.ErrNoRows) {
		return m, apperrors.NotFound("MONEY_OPERATION_NOT_FOUND", "There is no such operation.")
	}
	return m, err
}

type moneyInput struct {
	Reason    string                     `json:"reason"`
	Approvals int                        `json:"approvals"`
	Operation map[string]json.RawMessage `json:"operation"`
}

// people are the names Payment records; only this service fills them in.
var people = []string{"approvers", "actor_ref", "reviewer_ref", "executor_ref", "step_up_ref"}

func (s *svc) proposeMoney(c catalogue.Capability) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, parameters, _, err := fill(r, c.Target)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in moneyInput
		pre := func(ctx context.Context) error {
			if n := len(strings.TrimSpace(in.Reason)); n < 5 || n > 1000 {
				return apperrors.InvalidRequest("A reason is required.")
			}
			if in.Operation == nil {
				in.Operation = map[string]json.RawMessage{}
			}
			for _, name := range people {
				if _, given := in.Operation[name]; given {
					return apperrors.InvalidRequest("Leave out " + name + ": it is filled in from the people who sign.")
				}
			}
			// Payment wants a late review and a large award approved by two
			// people besides the one who asks.
			if c.ID == "payments.case.override" {
				in.Approvals = 2
			}
			if in.Approvals == 0 {
				in.Approvals = 1
			}
			if in.Approvals != 1 && in.Approvals != 2 {
				return apperrors.InvalidRequest("approvals must be 1 or 2.")
			}
			return s.stepUp(ctx, r)
		}
		s.rt.CommandWithPre(w, r, "administration."+c.ID+":"+r.URL.Path, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			body, err := json.Marshal(in.Operation)
			if err != nil {
				return domainkit.Change{}, err
			}
			params, _ := json.Marshal(parameters)
			sum := sha256.Sum256([]byte(c.ID + "\n" + string(params) + "\n" + string(body)))
			id := ids.New()
			if _, err = tx.Exec(ctx, `INSERT INTO money_operations(id,capability,parameters,body,digest,reason,approvals,state,proposed_by,expires_at,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,'PROPOSED',$8,$9,$10,$10)`,
				id, c.ID, params, body, hex.EncodeToString(sum[:]), in.Reason, in.Approvals, domainkit.ActorID(ctx), s.rt.Now().Add(moneyValid), s.rt.Now()); err != nil {
				return domainkit.Change{}, err
			}
			m, err := s.money(ctx, tx, id, false)
			changes := groundsOf(in.Operation)
			changes["operation"], changes["digest"] = c.ID, m.Digest
			return domainkit.Change{Status: http.StatusAccepted, Body: m, Audit: &audit.Event{Action: "money.proposed", TargetType: "money_operation", TargetID: id, Changes: changes, Metadata: map[string]any{"reason": in.Reason}}}, err
		})
	}
}

func (s *svc) listMoney(w http.ResponseWriter, r *http.Request) {
	rows, err := s.rt.Pool.Query(r.Context(), moneySelect+`WHERE $1='' OR state=$1 ORDER BY id DESC LIMIT 200`, r.URL.Query().Get("state"))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[MoneyOperation])
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w, map[string]any{"items": append([]MoneyOperation{}, items...)})
}

func (s *svc) getMoney(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	m, err := s.money(r.Context(), s.rt.Pool, id, false)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	private(w, m)
}

type moneyDecision struct {
	Digest string `json:"digest"`
	Note   string `json:"note"`
}

func (s *svc) rejectMoney(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in moneyDecision
	pre := func(ctx context.Context) error {
		if n := len(strings.TrimSpace(in.Note)); n < 5 || n > 1000 {
			return apperrors.InvalidRequest("Say why in note.")
		}
		return s.stepUp(ctx, r)
	}
	s.rt.CommandWithPre(w, r, "money.reject", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		m, err := s.money(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if m.State != "PROPOSED" {
			return domainkit.Change{}, apperrors.Conflict("MONEY_OPERATION_DECIDED", "This operation is already decided.")
		}
		if _, err = tx.Exec(ctx, `UPDATE money_operations SET state='REJECTED',rejected_by=$2,decision_note=$3,version=version+1,updated_at=now() WHERE id=$1`, id, domainkit.ActorID(ctx), in.Note); err != nil {
			return domainkit.Change{}, err
		}
		m, err = s.money(ctx, tx, id, false)
		return domainkit.Change{Body: m, Audit: &audit.Event{Action: "money.rejected", TargetType: "money_operation", TargetID: id, Changes: map[string]any{"operation": m.Operation}, Metadata: map[string]any{"note": in.Note}}}, err
	})
}

// approveMoney records an approval of the exact content. The last one needed
// lets Payment run it, under a key that belongs to the operation: asking again
// after a lost answer can never move money twice.
func (s *svc) approveMoney(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in moneyDecision
	var state string
	var result json.RawMessage
	pre := func(ctx context.Context) error {
		me := domainkit.ActorID(ctx)
		m, err := s.money(ctx, s.rt.Pool, id, false)
		if err != nil {
			return err
		}
		c, ok := catalogue.Find(m.Operation)
		switch {
		case !ok || !c.TwoPeople:
			return apperrors.Conflict("MONEY_OPERATION_WITHDRAWN", "This kind of operation no longer exists.")
		case m.State != "PROPOSED" && m.State != "APPROVED":
			return apperrors.Conflict("MONEY_OPERATION_DECIDED", "This operation is already decided.")
		case in.Digest != m.Digest:
			return apperrors.Conflict("MONEY_OPERATION_CHANGED", "Read the operation and approve its digest.")
		case m.ProposedBy == me:
			return apperrors.PermissionDenied("Another person has to approve what you proposed.")
		case m.State == "PROPOSED" && !m.ExpiresAt.After(s.rt.Now()):
			return apperrors.Conflict("MONEY_OPERATION_EXPIRED", "This proposal is too old. Propose it again.")
		}
		// The proposer must still be allowed to ask for this.
		proposer, err := s.staff(ctx, s.rt.Pool, m.ProposedBy)
		if err != nil {
			return err
		}
		if proposer.Status != "ACTIVE" || !slices.Contains(proposer.Permissions, c.Permission) {
			return apperrors.Conflict("PROPOSER_NOT_AUTHORISED", "The person who proposed this may no longer do so.")
		}
		client, err := s.service(c.Service)
		if err != nil {
			return err
		}
		step, err := s.stepUpStep(ctx, r)
		if err != nil {
			return err
		}
		if m.State == "PROPOSED" {
			if m, err = s.signMoney(ctx, m, me, step); err != nil {
				return err
			}
		}
		if state = m.State; state != "APPROVED" {
			return nil // another approval is still needed
		}
		path, body, err := moneyRequest(c, m)
		if err != nil {
			return err
		}
		var out passed
		err = client.Do(ctx, httpx.Request{Method: c.Method, Path: path, IdempotencyKey: "admin-money:" + m.ID.String(), Body: body}, &out)
		var refused *httpx.RemoteError
		switch {
		case err == nil:
			state, result = "DONE", out.Data
			if len(result) == 0 {
				result = json.RawMessage(`{}`)
			}
		case errors.As(err, &refused) && refused.Status >= 400 && refused.Status < 500 && !slices.Contains([]int{401, 408, 425, 429}, refused.Status):
			state = "REFUSED"
			result, _ = json.Marshal(map[string]any{"code": refused.Code, "message": refused.Message})
		default: // unknown: it stays approved and may be asked again
			return httpx.ToAppError(err)
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "money.approve", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		m, err := s.money(ctx, tx, id, true)
		if err != nil {
			return domainkit.Change{}, err
		}
		if state != "PROPOSED" && m.State == "APPROVED" {
			if _, err = tx.Exec(ctx, `UPDATE money_operations SET state=$2,result=$3,version=version+1,updated_at=now() WHERE id=$1`, id, state, result); err != nil {
				return domainkit.Change{}, err
			}
			if m, err = s.money(ctx, tx, id, false); err != nil {
				return domainkit.Change{}, err
			}
		}
		return domainkit.Change{Body: m, Audit: &audit.Event{Action: "money.approved", TargetType: "money_operation", TargetID: id, Changes: map[string]any{"operation": m.Operation, "digest": m.Digest, "state": m.State}}}, nil
	})
}

// signMoney stores one approval; the last one makes the operation approved.
func (s *svc) signMoney(ctx context.Context, m MoneyOperation, me ids.ID, step int64) (out MoneyOperation, err error) {
	err = database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		if out, err = s.money(ctx, tx, m.ID, true); err != nil {
			return err
		}
		if out.State != "PROPOSED" {
			return nil
		}
		if !slices.Contains(out.ApprovedBy, me) {
			if _, err = tx.Exec(ctx, `INSERT INTO money_operation_approvals(operation_id,approver_id,digest,totp_step) VALUES($1,$2,$3,$4)`, m.ID, me, m.Digest, step); err != nil {
				return err
			}
			out.ApprovedBy = append(out.ApprovedBy, me)
		}
		if len(out.ApprovedBy) >= out.Approvals {
			if _, err = tx.Exec(ctx, `UPDATE money_operations SET state='APPROVED',version=version+1,updated_at=now() WHERE id=$1`, m.ID); err != nil {
				return err
			}
			out.State = "APPROVED"
		}
		_, err = s.rt.Audit.Record(ctx, tx, audit.Event{Action: "money.signed", TargetType: "money_operation", TargetID: m.ID, Changes: map[string]any{"operation": m.Operation, "digest": m.Digest}})
		return err
	})
	return out, err
}

// moneyRequest is what Payment receives: the approved content and the people
// who stand behind it.
func moneyRequest(c catalogue.Capability, m MoneyOperation) (string, map[string]any, error) {
	params, body := map[string]string{}, map[string]any{}
	d := json.NewDecoder(strings.NewReader(string(m.Body)))
	d.UseNumber()
	if err := errors.Join(json.Unmarshal(m.Parameters, &params), d.Decode(&body)); err != nil {
		return "", nil, err
	}
	path := c.Target
	for k, v := range params {
		path = strings.ReplaceAll(path, "{"+k+"}", v)
	}
	proposer := m.ProposedBy.String()
	approvers := []string{proposer}
	for _, id := range m.ApprovedBy {
		approvers = append(approvers, id.String())
	}
	if m.Approvals == 2 { // the two approvers besides the one who asks
		approvers = approvers[1:]
	}
	body["approvers"] = approvers[:2]
	switch c.ID {
	case "payments.case.decide":
		body["actor_ref"], body["reviewer_ref"], body["executor_ref"] = proposer, proposer, "service:admin-service"
	case "payments.case.override":
		body["actor_ref"] = proposer
	}
	return path, body, nil
}
