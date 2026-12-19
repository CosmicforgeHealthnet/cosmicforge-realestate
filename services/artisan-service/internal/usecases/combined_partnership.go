package usecases

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func partnershipNames(ctx context.Context, tx pgx.Tx, c mixedChecks, p *domainkit.MixedPackage) (ids.ID, error) {
	var owner ids.ID
	a := p.Partnership
	if a == nil {
		return owner, nil
	}
	if e := requireStaffStepUp(ctx, tx); e != nil {
		return owner, e
	}
	seller, installer := c.goods.scopes[0], c.work.scopes[0]
	if installer.Workspace == seller.Workspace || installer.LegalProof == seller.LegalProof {
		return owner, mixedChanged()
	}
	e := tx.QueryRow(ctx, `SELECT i.created_by,coalesce(nullif(v.legal_name,''),seller.display_name),coalesce(nullif(i.legal_name,''),worker.display_name)
 FROM provider_workspaces v JOIN domain_accounts seller ON seller.id=v.created_by
 JOIN provider_workspaces i ON i.id=$2 JOIN domain_accounts worker ON worker.id=i.created_by
 WHERE v.id=$1 AND v.created_by=$3 AND i.created_by<>v.created_by AND i.closed_at IS NULL AND v.closed_at IS NULL
 FOR SHARE OF i,v,seller,worker`, seller.Workspace, installer.Workspace, domainkit.ActorID(ctx)).Scan(&owner, &a.Seller, &a.Installer)
	if e != nil {
		return owner, mixedError(e)
	}
	if a.Seller == "" || a.Installer == "" {
		return owner, mixedChanged()
	}
	data, e := json.Marshal(struct {
		Package           *domainkit.MixedPackage
		Seller, Installer saleScope
		Supplier, Partner ids.ID
	}{p, seller, installer, domainkit.ActorID(ctx), owner})
	if e != nil {
		return owner, e
	}
	a.Digest = security.SHA256Hex(data)
	return owner, nil
}

func checkPartnership(ctx context.Context, tx pgx.Tx, pkg ids.ID, digest string, installer saleScope, seller *saleScope, approved bool) error {
	var good bool
	e := tx.QueryRow(ctx, `SELECT true FROM provider_package_partners a JOIN provider_mixed_packages p ON p.id=a.package_id
 JOIN provider_workspaces i ON i.id=a.installer AND i.created_by=a.installer_owner AND i.closed_at IS NULL
 JOIN provider_workspaces s ON s.id=p.workspace_id AND s.created_by=p.created_by AND s.closed_at IS NULL
 JOIN domain_accounts buyer ON buyer.id=i.created_by JOIN domain_accounts merchant ON merchant.id=p.created_by
 WHERE a.package_id=$1 AND a.terms_digest=$2 AND a.installer=$3 AND a.installer_verification=$4
 AND p.snapshot#>>'{partnership,seller}'=coalesce(nullif(s.legal_name,''),merchant.display_name)
 AND p.snapshot#>>'{partnership,installer}'=coalesce(nullif(i.legal_name,''),buyer.display_name)
 FOR SHARE OF a,p,i,s,buyer,merchant`, pkg, digest, installer.Workspace, installer.LegalProof).Scan(&good)
	if e != nil {
		return mixedError(e)
	}
	var state string
	var workspace, legal ids.ID
	e = tx.QueryRow(ctx, `SELECT v.state,v.seller_verification,p.workspace_id FROM provider_package_partner_status v
 JOIN provider_mixed_packages p ON p.id=v.package_id WHERE p.id=$1`, pkg).Scan(&state, &legal, &workspace)
	if e != nil {
		return mixedError(e)
	}
	if approved && state != "ACCEPTED" || !approved && state != "PROPOSED" || seller != nil && (seller.Workspace != workspace || seller.LegalProof != legal) {
		return mixedChanged()
	}
	return nil
}

func (s *svc) packageDecision(w http.ResponseWriter, r *http.Request) {
	id, e := pathID(r)
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	var input struct {
		Action string `json:"action"`
		Digest string `json:"terms_digest"`
	}
	var p domainkit.MixedPackage
	var c mixedChecks
	pre := func(ctx context.Context) error {
		if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
			return e
		}
		if input.Action != "ACCEPT" && input.Action != "DECLINE" && input.Action != "WITHDRAW" || len(input.Digest) != 64 {
			return mixedChanged()
		}
		e := s.rt.Pool.QueryRow(ctx, `SELECT p.snapshot FROM provider_mixed_packages p JOIN provider_package_partners a ON a.package_id=p.id
 WHERE p.id=$1 AND a.terms_digest=$2 AND (a.installer_owner=$3 OR $4::text='WITHDRAW' AND p.created_by=$3)`, id, input.Digest, domainkit.ActorID(ctx), input.Action).Scan(&p)
		if e != nil {
			return mixedError(e)
		}
		if p.Partnership == nil || p.Partnership.Digest != input.Digest {
			return mixedChanged()
		}
		if input.Action == "ACCEPT" {
			c, e = s.checkMixed(ctx, p)
		}
		return e
	}
	s.rt.CommandWithPre(w, r, "combined.partnership", &input, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if e := requireStaffStepUp(ctx, tx); e != nil {
			return domainkit.Change{}, e
		}
		actor := domainkit.ActorID(ctx)
		if input.Action == "ACCEPT" {
			if e := c.lock(ctx, tx, &p, false); e != nil {
				return domainkit.Change{}, e
			}

		}
		var locked ids.ID
		if e := tx.QueryRow(ctx, "SELECT package_id FROM provider_package_partners WHERE package_id=$1 FOR UPDATE", id).Scan(&locked); e != nil {
			return domainkit.Change{}, mixedError(e)
		}
		if input.Action == "ACCEPT" {
			if e := checkPartnership(ctx, tx, id, input.Digest, c.work.scopes[0], &c.goods.scopes[0], false); e != nil {
				return domainkit.Change{}, e
			}
		}
		tag, e := tx.Exec(ctx, `INSERT INTO provider_package_decisions(package_id,action,actor_id)
 SELECT v.package_id,$2,$3 FROM provider_package_partner_status v JOIN provider_mixed_packages p ON p.id=v.package_id
 JOIN provider_workspaces i ON i.id=v.installer AND i.created_by=v.installer_owner
 WHERE v.package_id=$1 AND v.terms_digest=$4 AND (
 v.state='PROPOSED' AND $2::text IN ('ACCEPT','DECLINE') AND v.installer_owner=$3 OR
 v.state IN ('ACCEPTED','PROPOSED') AND $2='WITHDRAW' AND (v.installer_owner=$3 OR p.created_by=$3))
 ON CONFLICT DO NOTHING`, id, input.Action, actor, input.Digest)
		if e != nil {
			return domainkit.Change{}, e
		}
		if tag.RowsAffected() != 1 {
			return domainkit.Change{}, mixedChanged()
		}
		state := map[string]string{"ACCEPT": "ACCEPTED", "DECLINE": "DECLINED", "WITHDRAW": "WITHDRAWN"}[input.Action]
		return domainkit.Change{Body: map[string]any{"id": id, "state": state, "terms_digest": input.Digest}, Audit: &audit.Event{Action: "combined.partnership", TargetType: "mixed_package", TargetID: id, Changes: map[string]any{"state": state}}}, nil
	})
}

func (s *svc) installationQueue(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if e := requireStaffStepUp(ctx, s.rt.Pool); e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	rows, e := s.rt.Pool.Query(ctx, `SELECT jsonb_build_object('id',q.checkout_ref,'package_id',x.package_id,'terms_digest',a.terms_digest,
 'booking_id',x.booking_id,'labour_minor',x.labour_minor,'fee_minor',x.labour_fee_minor,'tax_minor',x.labour_tax_minor,'currency','NGN',
 'expires_at',o.expires_at,'earnings_ready',x.wallet_ref IS NOT NULL)
 FROM provider_package_partner_status a JOIN provider_mixed_checkouts x ON x.package_id=a.package_id
 JOIN provider_workspaces w ON w.id=a.installer AND w.created_by=a.installer_owner
 JOIN vendor_commerce_quotes q ON q.id=x.quote_id JOIN vendor_seller_orders o ON o.id=x.order_id
 WHERE a.installer_owner=$1 AND a.state='ACCEPTED' AND w.closed_at IS NULL AND o.state='AWAITING_PAYMENT' AND o.expires_at>clock_timestamp() ORDER BY o.id DESC LIMIT 100`, domainkit.ActorID(ctx))
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	items, e := pgx.CollectRows(rows, pgx.RowTo[json.RawMessage])
	if e != nil {
		domainkit.Fail(w, r, e)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}
