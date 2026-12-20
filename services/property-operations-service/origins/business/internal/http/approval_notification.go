package businesshttp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/approvals"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/notification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/workforce"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/permissions"
	"github.com/jackc/pgx/v5"
)

const approvalRef = "business-approval:"
const approvalPrompt = "A scoped approval request awaits your decision: "

// Both versions fit in Notification's 128-character reference with UUIDs.
func approvalReference(id, member ids.ID, version, memberVersion int64) string {
	return approvalRef + id.String() + ":" + member.String() + ":" + strconv.FormatInt(version, 36) + ":" + strconv.FormatInt(memberVersion, 36)
}

func (h *Handler) queueApprovalNotice(ctx context.Context, tx pgx.Tx, v approvals.View, account ids.ID, title, message string) error {
	var member ids.ID
	var version, memberVersion int64
	err := tx.QueryRow(ctx, `SELECT m.id,r.version,m.version FROM approval_requests r
 JOIN staff_memberships m ON m.organisation_id=r.organisation_id AND m.account_id=$3
 WHERE r.organisation_id=$1 AND r.id=$2`, v.Scope.Organisation, v.ID, account).Scan(&member, &version, &memberVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return h.queueNotice(ctx, tx, account, title, message, false, approvalReference(v.ID, member, version, memberVersion))
}

// ApprovalNotice identifies the two encrypted legacy job shapes as well as
// the versioned format. Their titles are fixed at the approval request source.
func ApprovalNotice(r notification.SendRequest) bool {
	return strings.HasPrefix(r.CallerReference, approvalRef) || (r.TemplateKey == "activity.generic_update" &&
		(r.Variables["title"] == "Approval update" || r.Variables["title"] == "Approval required"))
}

// ApprovalNoticeAllowed checks the exact encrypted destination and current
// decision authority in one database snapshot. It issues no user credentials.
func ApprovalNoticeAllowed(ctx context.Context, tx pgx.Tx, r notification.SendRequest, created time.Time) (bool, error) {
	if r.TemplateKey != "activity.generic_update" || len(r.Variables) != 2 || len(r.Channels) != 1 || r.Channels[0] != notification.ChannelEmail || r.Destinations.Phone != "" || r.Destinations.Email == "" {
		return false, nil
	}
	message := r.Variables["message"]
	raw := strings.TrimSuffix(strings.TrimPrefix(message, approvalPrompt), ".")
	if r.Variables["title"] == "Approval update" {
		raw, _, _ = strings.Cut(strings.TrimPrefix(message, "Approval "), " is ")
	}
	id, err := ids.ParseV7(raw)
	if err != nil {
		return false, nil
	}
	var t tenant
	var changed, now time.Time
	var memberVersion int64
	err = tx.QueryRow(ctx, `SELECT m.organisation_id,m.id,m.role_id,m.account_id,m.status,m.effective_at,m.expires_at,m.version,
 greatest(m.updated_at,r.updated_at),now() FROM approval_requests r
 JOIN organisations o ON o.id=r.organisation_id
 JOIN staff_memberships m ON m.organisation_id=r.organisation_id AND m.account_id=$2
 JOIN role_templates rt ON rt.organisation_id=m.organisation_id AND rt.id=m.role_id
 JOIN business_accounts a ON a.id=m.account_id
 WHERE r.id=$1 AND a.email=$3 AND a.status='ACTIVE' AND rt.active AND m.status='ACTIVE'
 AND m.effective_at<=now() AND (m.expires_at IS NULL OR m.expires_at>now())
 AND o.state IN ('DRAFT','KYB_PENDING','ACTIVE')`, id, r.Recipient.ID, r.Destinations.Email).Scan(&t.Organisation, &t.Member, &t.Role, &t.Account, &t.Membership.Status, &t.Membership.EffectiveAt, &t.Membership.ExpiresAt, &memberVersion, &changed, &now)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	req, version, _, err := loadApproval(ctx, tx, t.Organisation, id, false)
	if err != nil {
		return false, err
	}
	if r.CallerReference == "" {
		// Legacy jobs carried the ID only in their sealed message. Reject
		// changes since enqueue, including a different decision at the same level.
		if created.IsZero() || changed.After(created) {
			return false, nil
		}
	} else if r.CallerReference != approvalReference(id, t.Member, version, memberVersion) {
		return false, nil
	}
	v := req.Snapshot()
	if v.State == "PENDING" && !now.Before(v.Deadline) {
		return false, nil
	}
	t.Membership.AccountID, t.Membership.OrganisationID = t.Account, t.Organisation
	t.Membership.RoleCapabilities = permissions.NewSet()
	if err := workforce.LoadDirectGrants(ctx, tx, t.Organisation, t.Member, t.Role, &t.Membership); err != nil {
		return false, err
	}
	target, err := resolve(ctx, tx, t.Organisation, v.Scope.Kind, v.Scope.ID)
	if err != nil {
		return approvalNoticeError(err)
	}
	t.Direct = t.Membership
	t.Direct.Grants = append([]workforce.Grant(nil), t.Membership.Grants...)
	var loader Handler
	if err := loader.loadTemporary(ctx, tx, &t, now); err != nil {
		return false, err
	}
	// As at enqueue, MFA gates the decision, not a notification. These
	// short-lived grant copies are used only to check who may receive a prompt.
	for i := range t.Direct.Grants {
		t.Direct.Grants[i].RequireMFA = false
	}
	for i := range t.Delegated {
		t.Delegated[i].Grant.RequireMFA = false
	}
	if r.Variables["title"] == "Approval update" {
		if t.Account != v.RequesterID || message != "Approval "+id.String()+" is "+v.State+"." {
			return false, nil
		}
		for i := range t.Membership.Grants {
			t.Membership.Grants[i].RequireMFA = false
		}
		return workforce.Authorize(t.Membership, workforce.DecisionInput{AccountID: t.Account, Target: target, Capability: "approvals:read", Now: now}) == nil, nil
	}
	if r.Variables["title"] != "Approval required" || message != approvalPrompt+id.String()+"." || v.State != "PENDING" {
		return false, nil
	}
	_, err = decisionAuthoritiesAt(ctx, tx, t, target, v, time.Now)
	return approvalNoticeError(err)
}

func approvalNoticeError(err error) (bool, error) {
	var app *apperrors.Error
	if errors.As(err, &app) && (app.Status == 403 || app.Status == 404) {
		return false, nil
	}
	return err == nil, err
}
