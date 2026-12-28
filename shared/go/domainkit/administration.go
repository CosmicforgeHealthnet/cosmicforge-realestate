package domainkit

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// AdministrationPrefix is where every service with its own accounts takes
// decisions of platform administration about them.
const AdministrationPrefix = "/internal/v1/account-administration"

// AccountDecision holds, releases or signs out one account. Reference is the
// decision's own identity in admin-service: repeating it changes nothing.
type AccountDecision struct {
	Decision  string `json:"decision"`
	Reason    string `json:"reason"`
	Reference string `json:"reference"`
}

// AccountStanding is the result of a decision.
type AccountStanding struct {
	ID     ids.ID `json:"account_id"`
	Status string `json:"status"`
	Held   bool   `json:"platform_hold"`
}

// administration mounts the decisions. Only admin-service acting for a named
// administrator is answered; who may decide what is checked there.
func (a *Accounts) administration(r chi.Router) {
	r.Route(AdministrationPrefix, func(r chi.Router) {
		r.Use(serviceauth.Authenticate(a.rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization),
			serviceauth.RequireCaller(platform.AdminService), httpx.MaxBody(16<<10))
		r.Post("/{id}/decisions", a.decide)
	})
}

func (a *Accounts) decide(w http.ResponseWriter, r *http.Request) {
	p, _ := serviceauth.PrincipalFrom(r.Context())
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	switch {
	case p.Delegation.ActorDomain != platform.DomainAdmin || p.Delegation.ActorID.IsZero():
		err = apperrors.PermissionDenied("Name the administrator who decided.")
	case err != nil:
		err = apperrors.InvalidRequest("A valid account identifier is required.")
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var in AccountDecision
	a.rt.Command(w, r, "account.administration", &in, func(ctx context.Context, tx pgx.Tx) (Change, error) {
		in.Reason, in.Reference = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Reference)
		if in.Decision != "SUSPEND" && in.Decision != "REINSTATE" && in.Decision != "SIGN_OUT" || len(in.Reason) < 5 || len(in.Reason) > 1000 || len(in.Reference) < 3 || len(in.Reference) > 200 {
			return Change{}, apperrors.InvalidRequest("SUSPEND, REINSTATE or SIGN_OUT, a reason and a decision reference are required.")
		}
		out, err := a.administer(ctx, tx, id, p.Delegation.ActorID, in)
		return Change{Body: out, Audit: &audit.Event{Action: "account.platform_decision", TargetType: "account", TargetID: id, Changes: map[string]any{"decision": in.Decision, "status": out.Status}, Metadata: map[string]any{"reference": in.Reference, "reason": in.Reason}}}, err
	})
}

// administer applies one decision. held_status is the status the account
// returns to: other decisions made meanwhile change only that, so nobody but
// administration ends a hold.
func (a *Accounts) administer(ctx context.Context, tx pgx.Tx, id, admin ids.ID, in AccountDecision) (AccountStanding, error) {
	out := AccountStanding{ID: id}
	var email, phone string
	var held *string
	// A service without email_verified_at confirms the address before the account is active.
	err := tx.QueryRow(ctx, `SELECT status,held_status,CASE WHEN to_jsonb(a)->'email_verified_at'='null' THEN '' ELSE email END,CASE WHEN phone_verified_at IS NOT NULL THEN phone ELSE '' END FROM domain_accounts a WHERE id=$1 FOR UPDATE`, id).Scan(&out.Status, &held, &email, &phone)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, apperrors.NotFound("ACCOUNT_NOT_FOUND", "Account not found.")
	}
	if err != nil {
		return out, err
	}
	out.Held = held != nil
	tag, err := tx.Exec(ctx, `INSERT INTO account_platform_decisions(id,account_id,decision,reason,reference,decided_by) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(reference) DO NOTHING`, ids.New(), id, in.Decision, in.Reason, in.Reference, admin)
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() == 0 {
		var same bool
		if err = tx.QueryRow(ctx, `SELECT account_id=$2 AND decision=$3 AND reason=$4 AND decided_by=$5 FROM account_platform_decisions WHERE reference=$1`, in.Reference, id, in.Decision, in.Reason, admin).Scan(&same); err == nil && !same {
			err = apperrors.Conflict("DECISION_REFERENCE_USED", "This reference already names a different decision.")
		}
		return out, err
	}
	if out.Status == "CLOSED" {
		return out, apperrors.Conflict("ACCOUNT_CLOSED", "The account is closed.")
	}
	event := "CosmicForge signed you out everywhere. Sign in again with a one-time code."
	switch {
	case in.Decision == "SUSPEND" && out.Held:
		return out, apperrors.Conflict("ACCOUNT_ALREADY_HELD", "The account is already suspended by the platform.")
	case in.Decision == "REINSTATE" && !out.Held:
		return out, apperrors.Conflict("ACCOUNT_NOT_HELD", "The account is not suspended by the platform.")
	case in.Decision == "SUSPEND":
		event = "CosmicForge suspended your account. Contact support to ask for a review."
		err = tx.QueryRow(ctx, `UPDATE domain_accounts SET held_status=status,status='SUSPENDED',version=version+1,updated_at=now() WHERE id=$1 RETURNING status`, id).Scan(&out.Status)
		out.Held = true
	case in.Decision == "REINSTATE":
		event = "CosmicForge ended the suspension of your account."
		err = tx.QueryRow(ctx, `UPDATE domain_accounts SET status=held_status,held_status=NULL,version=version+1,updated_at=now() WHERE id=$1 RETURNING status`, id).Scan(&out.Status)
		out.Held = false
	}
	if err != nil {
		return out, err
	}
	if in.Decision != "REINSTATE" {
		if _, err = tx.Exec(ctx, `UPDATE auth_sessions SET revoked_at=now(),revoke_reason=$2 WHERE account_id=$1 AND revoked_at IS NULL`, id, "PLATFORM_"+in.Decision); err != nil {
			return out, err
		}
	}
	a.tell(ctx, id, email, phone, event, "platform-decision:"+in.Reference)
	return out, nil
}

// tell sends a security notice to a confirmed contact. The decision does not
// depend on the delivery.
func (a *Accounts) tell(ctx context.Context, id ids.ID, email, phone, event, key string) {
	m := CodeMessage{Account: id, Channel: "EMAIL", Destination: email, Template: "account.security_alert", Variables: map[string]string{"event": event}, Key: key}
	if email == "" {
		m.Channel, m.Destination = "SMS", phone
	}
	if m.Destination == "" || a.Codes == nil {
		return
	}
	if err := a.Codes.SendCode(ctx, m); err != nil && a.rt.Log != nil {
		a.rt.Log.WarnContext(ctx, "security notice not accepted", "error", err)
	}
}
