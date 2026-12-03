// Package admincases raises Property Manager review cases in admin-service:
// complaints about a manager (and the manager's appeal), fee disputes,
// payout approvals and ratings to moderate. A case request is written in
// the transaction of the change that raises it and delivered by the worker;
// admin-service decides under maker-checker and applies the decision back
// through property-manager-service's admin-only routes.
package admincases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Request is a case to raise.
type Request struct {
	Kind             string // MANAGER_COMPLAINT, FEE_DISPUTE, PAYOUT_APPROVAL, MODERATION, APPEAL
	Reference        string // e.g. manager_complaint:<id>; for APPEAL the parent's reference
	ParentKind       string // APPEAL: the parent case kind
	Title, Summary   string
	SubjectAccountID *ids.ID
	AmountMinor      *int64
	Currency         *string
	Attributes       map[string]any
}

// Enqueue records the request in tx (idempotent per kind and reference).
func Enqueue(ctx context.Context, tx pgx.Tx, r Request) error {
	attrs, _ := json.Marshal(r.Attributes)
	if r.Attributes == nil {
		attrs = []byte(`{}`)
	}
	var parent *string
	if r.ParentKind != "" {
		parent = &r.ParentKind
	}
	_, err := tx.Exec(ctx, `INSERT INTO admin_case_requests(id,kind,reference,parent_kind,title,summary,subject_account_id,amount_minor,currency,attributes) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (kind,reference) DO NOTHING`, ids.New(), r.Kind, r.Reference, parent, truncate(r.Title, 200), truncate(r.Summary, 4000), r.SubjectAccountID, r.AmountMinor, r.Currency, attrs)
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// Doer is the admin-service client.
type Doer interface {
	Do(ctx context.Context, req httpx.Request, out any) error
}

// Module delivers case requests.
type Module struct {
	rt    *domainkit.Runtime
	admin Doer
}

// New builds the module (admin may be nil: requests stay pending).
func New(rt *domainkit.Runtime, admin Doer) *Module { return &Module{rt: rt, admin: admin} }

type row struct {
	id                              ids.ID
	kind, reference, title, summary string
	parent, currency                *string
	subject                         *ids.ID
	amount                          *int64
	attributes                      json.RawMessage
	attempts                        int
}

// Sweep delivers pending case requests (worker).
func (m *Module) Sweep(ctx context.Context) error {
	if m.admin == nil {
		return nil
	}
	rows, err := m.rt.Pool.Query(ctx, `SELECT id,kind,reference,title,summary,parent_kind,currency,subject_account_id,amount_minor,attributes,attempts FROM admin_case_requests
		WHERE state='PENDING' AND next_attempt_at<=now() ORDER BY next_attempt_at LIMIT 50`)
	if err != nil {
		return err
	}
	var list []row
	for rows.Next() {
		var x row
		if err = rows.Scan(&x.id, &x.kind, &x.reference, &x.title, &x.summary, &x.parent, &x.currency, &x.subject, &x.amount, &x.attributes, &x.attempts); err != nil {
			rows.Close()
			return err
		}
		list = append(list, x)
	}
	rows.Close()
	for _, x := range list {
		caseID, err := m.deliver(ctx, x)
		if err != nil {
			var re *httpx.RemoteError
			state := "PENDING"
			if errors.As(err, &re) && re.Status >= 400 && re.Status < 500 && re.Status != 404 && re.Status != 429 && x.attempts >= 5 {
				state = "FAILED"
			}
			delay := time.Duration(1<<min(x.attempts, 10)) * 10 * time.Second
			if _, err := m.rt.Pool.Exec(ctx, `UPDATE admin_case_requests SET state=$2,attempts=attempts+1,last_error=$3,next_attempt_at=now()+make_interval(secs=>$4),updated_at=now() WHERE id=$1`,
				x.id, state, truncate(err.Error(), 500), delay.Seconds()); err != nil {
				return err
			}
			continue
		}
		if _, err := m.rt.Pool.Exec(ctx, `UPDATE admin_case_requests SET state='DELIVERED',admin_case_id=$2,last_error=NULL,updated_at=now() WHERE id=$1`, x.id, caseID); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) deliver(ctx context.Context, x row) (*ids.ID, error) {
	var out struct {
		Data struct {
			ID ids.ID `json:"id"`
		} `json:"data"`
	}
	key := "pm-admin-case:" + x.kind + ":" + x.reference
	if x.kind == "APPEAL" {
		var parent struct {
			Data struct {
				ID ids.ID `json:"id"`
			} `json:"data"`
		}
		if err := m.admin.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/cases/by-source", Query: url.Values{"reference": {x.reference}, "kind": {*x.parent}}}, &parent); err != nil {
			return nil, err
		}
		err := m.admin.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/cases/" + parent.Data.ID.String() + "/appeals", IdempotencyKey: key,
			Body: map[string]any{"appellant_reference": "property-manager:" + x.subjectString(), "grounds": x.summary}}, &out)
		var re *httpx.RemoteError
		if errors.As(err, &re) && re.Code == "APPEAL_EXISTS" {
			return nil, nil
		}
		return &out.Data.ID, err
	}
	body := map[string]any{"kind": x.kind, "source_reference": x.reference, "title": x.title, "summary": x.summary, "attributes": x.attributes,
		"subject_service": platform.PropertyManagerService, "subject_account_id": x.subject, "amount_minor": x.amount, "currency": x.currency}
	if x.subject == nil {
		delete(body, "subject_service")
	}
	err := m.admin.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/cases", IdempotencyKey: key, Body: body}, &out)
	return &out.Data.ID, err
}

func (x row) subjectString() string {
	if x.subject == nil {
		return "manager"
	}
	return x.subject.String()
}
