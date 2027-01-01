package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/passport"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/projects"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// The scope that a person gives when they link their customer account.
const purchaseScope = "acquisitions.read"

func pathID(r *http.Request) (ids.ID, error) {
	id, err := ids.ParseV7(chi.URLParam(r, "id"))
	if err != nil {
		return ids.Nil, apperrors.InvalidRequest("A UUID is required.")
	}
	return id, nil
}

// mountPurchases serves a Marketplace customer their own completed purchases.
func mountPurchases(customer chi.Router, rt *domainkit.Runtime) {
	sync := func(ctx context.Context, who ids.ID) error {
		return database.WithTx(ctx, rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			_, err := passport.SyncPurchases(ctx, tx, &who, 200, rt.Now())
			return err
		})
	}
	customer.Get(desk+"/purchases", func(w http.ResponseWriter, r *http.Request) {
		who, err := person(r, platform.DomainMarketplace)
		if err == nil {
			err = sync(r.Context(), who)
		}
		var list []passport.Purchase
		if err == nil {
			list, err = passport.Purchases(r.Context(), rt.Pool, who, rt.Now())
		}
		respond(w, r, map[string]any{"items": list}, err)
	})
	customer.Get(desk+"/purchases/{id}", func(w http.ResponseWriter, r *http.Request) {
		who, err := person(r, platform.DomainMarketplace)
		var id ids.ID
		if err == nil {
			id, err = pathID(r)
		}
		var out passport.Purchase
		if err == nil {
			out, err = passport.PurchaseByID(r.Context(), rt.Pool, id, who, rt.Now())
		}
		respond(w, r, out, err)
	})
	customer.Post(desk+"/purchases/{id}/buyers", purchaseStep(rt, "buyers", passport.SetBuyers))
	customer.Post(desk+"/purchases/{id}/answer", purchaseStep(rt, "answer", passport.AnswerShare))
	customer.Post(desk+"/purchases/{id}/sharing", purchaseStep(rt, "sharing", passport.SharePurchase))
	customer.Post(desk+"/purchases/{id}/sharing/end", purchaseStep(rt, "sharing_end", func(ctx context.Context, tx pgx.Tx, id, who ids.ID, _ struct{}, now time.Time) error {
		return passport.StopSharing(ctx, tx, id, who, now)
	}))
	customer.Post(desk+"/purchases/{id}/review", purchaseStep(rt, "review", passport.AskReview))
	customer.Post(desk+"/purchases/{id}/dispute", purchaseStep(rt, "dispute", passport.Dispute))
}

func purchaseStep[T any](rt *domainkit.Runtime, name string, fn func(context.Context, pgx.Tx, ids.ID, ids.ID, T, time.Time) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in T
		who, err := person(r, platform.DomainMarketplace)
		var id ids.ID
		if err == nil {
			id, err = pathID(r)
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		rt.Command(w, r, "desk.purchase."+name+":"+id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if err := fn(ctx, tx, id, who, in, rt.Now()); err != nil {
				return domainkit.Change{}, err
			}
			out, err := passport.PurchaseByID(ctx, tx, id, who, rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "purchase." + name, TargetType: "acquisition", TargetID: id}}, err
		})
	}
}

// mountPurchaseReviews serves the platform's reviewers.
func mountPurchaseReviews(admin chi.Router, rt *domainkit.Runtime) {
	admin.Get(passports+"/purchases", func(w http.ResponseWriter, r *http.Request) {
		state, limit, err := queue(r, "UNDER_REVIEW", "UNDER_REVIEW", "HELD", "CONTESTED", "PENDING", "CLEARED", "INSUFFICIENT")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := passport.PurchaseQueue(r.Context(), rt.Pool, state, value(after(r)), limit)
		respond(w, r, map[string]any{"items": list}, err)
	})
	admin.Get(passports+"/purchases/{id}", read(func(ctx context.Context, id ids.ID) (any, error) { return passport.PurchaseForReview(ctx, rt.Pool, id) }))
	admin.Post(passports+"/purchases/{id}/decision", decision(rt, "acquisition", func(ctx context.Context, tx pgx.Tx, id, who ids.ID, in passport.TitleDecision) (any, string, error) {
		out, err := passport.DecidePurchase(ctx, tx, id, who, in, rt.Now())
		return out, in.Decision, err
	}))
	admin.Get(passports+"/claims", func(w http.ResponseWriter, r *http.Request) {
		state, limit, err := queue(r, "UNDER_REVIEW", "UNDER_REVIEW", "CONTESTED", "CONFLICT", "REQUESTED", "EVIDENCE_REQUIRED", "ATTACHED", "REJECTED", "WITHDRAWN", "EXPIRED")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		list, err := passport.ClaimQueue(r.Context(), rt.Pool, state, value(after(r)), limit)
		respond(w, r, map[string]any{"items": list}, err)
	})
	admin.Get(passports+"/claims/{id}", read(func(ctx context.Context, id ids.ID) (any, error) { return passport.ClaimForReview(ctx, rt.Pool, id) }))
}

func read(fn func(context.Context, ids.ID) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := pathID(r)
		var out any
		if err == nil {
			out, err = fn(r.Context(), id)
		}
		respond(w, r, out, err)
	}
}

// propertyClaims lets a signed-in person receive what they bought before
// they had an account here.
type propertyClaims struct {
	API
	rt       *domainkit.Runtime
	personal *owner.Origin
	company  *business.API
	record   projects.Recorder
	files    originFiles
}

func mountPropertyClaims(r chi.Router, rt *domainkit.Runtime, s API, personal *owner.Origin, company *business.API, files originFiles) {
	h := propertyClaims{s, rt, personal, company, recordBuilt(personal, company), files}
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderServiceAuthorization), serviceauth.RequireCaller(platform.APIGateway), httpx.MaxBody(domainkit.MaxBody))
		r.Get(Prefix+"/property-claims", h.list)
		r.Get(Prefix+"/property-claims/candidates", h.candidates)
		r.Post(Prefix+"/property-claims", h.start)
		r.Get(Prefix+"/property-claims/{id}", h.get)
		for _, action := range []string{"confirm", "correct", "withdraw", "contest"} {
			r.Post(Prefix+"/property-claims/{id}/"+action, h.act(action))
		}
		r.Get(Prefix+"/workspaces/{id}/sold-claims", h.sold)
		r.Post(Prefix+"/workspaces/{id}/sold-claims/{claim_id}/contest", h.object)
		h.mountWorksPermissions(r)
		h.mountOccupancy(r)
		h.mountHolderRelations(r)
	})
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), serviceauth.RequireCaller(platform.AdminService), httpx.MaxBody(domainkit.MaxBody))
		r.Post(passports+"/claims/{id}/decision", h.decide)
	})
}

// linked asks at every use which customer accounts the person linked and let
// this application read purchases of.
func (h propertyClaims) linked(ctx context.Context, account ids.ID) ([]passport.Linked, error) {
	list, err := h.rt.Links.Counterparts(ctx, account, platform.DomainMarketplace, purchaseScope)
	out := []passport.Linked{}
	for _, c := range list {
		if c.Product == platform.DomainMarketplace && slices.Contains(c.Scopes, purchaseScope) {
			out = append(out, passport.Linked{Customer: c.Subject, Link: c.Link})
		}
	}
	return out, err
}

func (h propertyClaims) list(w http.ResponseWriter, r *http.Request) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	list, err := passport.ClaimsOf(r.Context(), h.rt.Pool, who.AccountID)
	respond(w, r, map[string]any{"items": list}, err)
}

func (h propertyClaims) get(w http.ResponseWriter, r *http.Request) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	var out passport.ClaimView
	if err == nil {
		out, err = passport.ClaimOf(r.Context(), h.rt.Pool, id, who.AccountID)
	}
	respond(w, r, out, err)
}

func (h propertyClaims) candidates(w http.ResponseWriter, r *http.Request) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	linked, err := h.linked(r.Context(), who.AccountID)
	var out passport.CandidateList
	if err == nil {
		out, err = passport.Candidates(r.Context(), h.rt.Pool, linked, h.rt.Now())
	}
	respond(w, r, out, err)
}

// claimant proves the workspace and the origin account behind it.
func (h propertyClaims) claimant(ctx context.Context, who authority.Session, workspace ids.ID) (passport.Claimant, error) {
	c := passport.Claimant{Account: who.AccountID, Workspace: workspace}
	space, err := h.store.Workspace(ctx, who, workspace)
	if errors.Is(err, authority.ErrUnavailable) {
		return c, apperrors.PermissionDenied("Choose a verified workspace of yours.")
	}
	if err != nil {
		return c, err
	}
	origin := authority.Owner
	if space.Kind == "BUSINESS" {
		origin = authority.Business
	}
	if origin == authority.Business && space.Role != "REPRESENTATIVE" || origin == authority.Owner && space.Role != "OWNER" {
		return c, apperrors.PermissionDenied("Only the owner of a personal workspace or the company's representative may receive a property.")
	}
	scope, err := h.store.WorkspaceScope(ctx, who, workspace, origin)
	if errors.Is(err, authority.ErrUnavailable) {
		return c, apperrors.PermissionDenied("Open this workspace first, then try again.")
	}
	if err != nil {
		return c, err
	}
	c.Origin, c.SourceAccount = string(origin), scope.AccountID
	if origin == authority.Business {
		c.SourceOrg = &scope.OrganizationID
		if err = h.rt.Pool.QueryRow(ctx, `SELECT registration_number FROM po_business.organisations WHERE id=$1 AND representative_account_id=$2 AND state='ACTIVE'`, scope.OrganizationID, scope.AccountID).Scan(&c.Registration); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				err = apperrors.PermissionDenied("Only the representative of an active company may receive a property.")
			}
			return c, err
		}
	}
	c.Linked, err = h.linked(ctx, who.AccountID)
	return c, err
}

func (h propertyClaims) start(w http.ResponseWriter, r *http.Request) {
	session, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	var in passport.ClaimInput
	var who passport.Claimant
	h.rt.CommandWithPre(w, r, "property_claim.start", &in, func(ctx context.Context) (err error) {
		who, err = h.claimant(ctx, session, in.Workspace)
		return err
	}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		out, err := passport.StartClaim(ctx, tx, who, in, h.rt.Now())
		return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "property_claim.started", TargetType: "property_claim", TargetID: out.ID, Changes: map[string]any{"workspace_id": in.Workspace}}}, err
	})
}

func (h propertyClaims) act(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, _, ok := h.actor(w, r)
		if !ok {
			return
		}
		id, err := pathID(r)
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in passport.ClaimStep
		who := passport.Claimant{Account: session.AccountID}
		h.rt.CommandWithPre(w, r, "property_claim."+action+":"+id.String(), &in, func(ctx context.Context) error {
			if action == "withdraw" {
				return nil
			}
			c, err := passport.ClaimOf(ctx, h.rt.Pool, id, session.AccountID)
			if err != nil {
				return err
			}
			if who, err = h.claimant(ctx, session, c.Workspace); err != nil {
				return err
			}
			return h.rt.VerifyEvidence(ctx, session.AccountID, in.Evidence)
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := passport.ActOnClaim(ctx, tx, id, who, action, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "property_claim." + action, TargetType: "property_claim", TargetID: id}}, err
		})
	}
}

func (h propertyClaims) seller(ctx context.Context, who authority.Session, workspace ids.ID) (passport.Seller, error) {
	for _, origin := range []authority.Origin{authority.Owner, authority.Business} {
		scope, err := h.store.WorkspaceScope(ctx, who, workspace, origin)
		if err == nil {
			return passport.Seller{Account: scope.AccountID, Org: scope.OrganizationID}, nil
		}
		if !errors.Is(err, authority.ErrUnavailable) {
			return passport.Seller{}, err
		}
	}
	return passport.Seller{}, apperrors.PermissionDenied("Choose a verified workspace of yours.")
}

func (h propertyClaims) sold(w http.ResponseWriter, r *http.Request) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	id, err := pathID(r)
	var s passport.Seller
	if err == nil {
		s, err = h.seller(r.Context(), who, id)
	}
	var list []passport.HolderClaim
	if err == nil {
		list, err = passport.HolderClaims(r.Context(), h.rt.Pool, s)
	}
	respond(w, r, map[string]any{"items": list}, err)
}

func (h propertyClaims) object(w http.ResponseWriter, r *http.Request) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return
	}
	workspace, err := pathID(r)
	claim, bad := ids.ParseV7(chi.URLParam(r, "claim_id"))
	if err == nil && bad != nil {
		err = apperrors.InvalidRequest("A claim UUID is required.")
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var in passport.ClaimStep
	var s passport.Seller
	h.rt.CommandWithPre(w, r, "property_claim.object:"+claim.String(), &in, func(ctx context.Context) (err error) {
		if s, err = h.seller(ctx, who, workspace); err != nil {
			return err
		}
		return h.rt.VerifyEvidence(ctx, who.AccountID, in.Evidence)
	}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if err := passport.ObjectAsSeller(ctx, tx, claim, who.AccountID, s, in, h.rt.Now()); err != nil {
			return domainkit.Change{}, err
		}
		list, err := passport.HolderClaims(ctx, tx, s)
		return domainkit.Change{Status: http.StatusOK, Body: map[string]any{"items": list}, Audit: &audit.Event{Action: "property_claim.objected", TargetType: "property_claim", TargetID: claim}}, err
	})
}

func (h propertyClaims) decide(w http.ResponseWriter, r *http.Request) {
	var in passport.ClaimDecision
	who, err := person(r, platform.DomainAdmin)
	var id ids.ID
	if err == nil {
		id, err = pathID(r)
	}
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	var linked []passport.Linked
	h.rt.CommandWithPre(w, r, "property_claim.decision:"+id.String(), &in, func(ctx context.Context) error {
		if in.Decision != "APPROVE" {
			return nil
		}
		c, err := passport.ClaimForReview(ctx, h.rt.Pool, id)
		if err != nil {
			return err
		}
		// The application asks for itself: staff act for no account of it.
		linked, err = h.linked(requestcontext.WithActor(ctx, requestcontext.Actor{}), c.Account)
		return err
	}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		out, err := passport.DecideClaim(ctx, tx, id, who, linked, in, h.move, h.rt.Now())
		if err == nil && out.State == "ATTACHED" {
			// What the buyer built before they came goes into the record now.
			customerProjects{rt: h.rt, record: h.record}.enter(ctx, tx, out.Acquisition)
		}
		return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "property_claim.decided", TargetType: "property_claim", TargetID: id, Changes: map[string]any{"decision": in.Decision, "state": out.State}}}, err
	})
}

// move carries an approved claim out in the origins, inside the decision's
// own transaction.
func (h propertyClaims) move(ctx context.Context, tx pgx.Tx, a passport.Acquisition, c passport.Claim, in passport.Handover) (property ids.ID, err error) {
	if a.HeldProperty != nil {
		name := ""
		for _, p := range in.Parties {
			if p.Claiming {
				name = p.Name
			}
		}
		err = inSchema(ctx, tx, owner.Schema, func() error { return h.personal.JoinOwner(ctx, tx, *a.HeldProperty, in.Account, c.Party, name) })
		return *a.HeldProperty, err
	}
	if a.Origin() == "OWNER" && c.Origin == "OWNER" && a.UnitID == nil {
		err = inSchema(ctx, tx, owner.Schema, func() error { property, err = h.personal.TakeOver(ctx, tx, in); return err })
		return property, err
	}
	var asset passport.Asset
	if a.Origin() == "OWNER" {
		err = inSchema(ctx, tx, owner.Schema, func() error { asset, err = h.personal.Release(ctx, tx, in); return err })
	} else {
		err = inSchema(ctx, tx, business.Schema, func() error { asset, err = h.company.Release(ctx, tx, *a.SellerOrg, in); return err })
	}
	if err != nil {
		return ids.Nil, err
	}
	if asset.Line1 == "" || asset.City == "" || asset.Country == "" {
		return ids.Nil, apperrors.Conflict("SELLER_RECORD_INCOMPLETE", "The seller's record has no address, city or country. The seller must complete it first.")
	}
	if c.Origin == "OWNER" {
		err = inSchema(ctx, tx, owner.Schema, func() error { property, err = h.personal.Receive(ctx, tx, in, asset); return err })
	} else {
		err = inSchema(ctx, tx, business.Schema, func() error { property, err = h.company.Receive(ctx, tx, in, asset); return err })
	}
	return property, err
}

// inSchema runs one step as the origin's own code expects it. Deferred
// checks of that schema run before the path is given back.
func inSchema(ctx context.Context, tx pgx.Tx, schema string, fn func() error) error {
	var path string
	if err := tx.QueryRow(ctx, `SELECT current_setting('search_path')`).Scan(&path); err != nil {
		return err
	}
	set := func(to string) error {
		_, err := tx.Exec(ctx, `SELECT set_config('search_path',$1,true)`, to)
		return err
	}
	if err := set(schema); err != nil {
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SET CONSTRAINTS ALL DEFERRED`); err != nil {
		return err
	}
	return set(path)
}

// sweepPurchases records finished sales, ends stale claims and tells people.
func sweepPurchases(rt *domainkit.Runtime) func(context.Context) error {
	return func(ctx context.Context) error {
		err := database.WithTx(ctx, rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			_, err := passport.SyncPurchases(ctx, tx, nil, 200, rt.Now())
			return err
		})
		err = errors.Join(err, database.WithTx(ctx, rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
			return passport.ExpireClaims(ctx, tx, 50, rt.Now())
		}))
		if rt.Links == nil || rt.Links.Notices == nil {
			return err
		}
		return errors.Join(err, sendClaimNotices(ctx, rt))
	}
}

// sendClaimNotices hands messages over. The message service owns delivery.
func sendClaimNotices(ctx context.Context, rt *domainkit.Runtime) error {
	rows, err := rt.Pool.Query(ctx, `SELECT id,account_id,summary,attempts FROM property_operations.claim_notices WHERE state='DUE' AND next_attempt_at<=$1 ORDER BY next_attempt_at LIMIT 50`, rt.Now())
	if err != nil {
		return err
	}
	type notice struct {
		ID, Account ids.ID
		Summary     string
		Attempts    int
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[notice])
	if err != nil {
		return err
	}
	for _, n := range list {
		state, wait := "HANDED_OVER", time.Duration(0)
		p, e := rt.Links.Accounts.Profile(ctx, n.Account)
		if e == nil && p.Email == "" {
			state = "NO_ADDRESS"
		} else if e == nil {
			recipient := n.Account
			if !p.Recipient.IsZero() {
				recipient = p.Recipient
			}
			key := "property-claim:" + n.ID.String()
			e = rt.Links.Notices.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/notifications", IdempotencyKey: key, Body: map[string]any{
				"recipient":    map[string]any{"recipient_domain": rt.Links.NoticeDomain, "recipient_id": recipient},
				"template_key": "property.claim_update", "channels": []string{"PUSH", "EMAIL"}, "variables": map[string]string{"summary": n.Summary},
				"destinations": map[string]string{"email": p.Email}, "caller_reference": key}}, nil)
		}
		if e != nil {
			var remote *httpx.RemoteError
			if errors.As(e, &remote) && remote.Status < 500 && remote.Status != http.StatusConflict && remote.Status != http.StatusTooManyRequests || n.Attempts >= 20 {
				state = "REFUSED"
			} else {
				state, wait = "DUE", min(time.Hour, time.Minute<<min(n.Attempts, 6))
			}
			rt.Log.WarnContext(ctx, "claim message was not handed over", "notice_id", n.ID, "state", state)
		}
		if _, e = rt.Pool.Exec(ctx, `UPDATE property_operations.claim_notices SET state=$2,attempts=attempts+1,next_attempt_at=$3 WHERE id=$1 AND state='DUE'`, n.ID, state, rt.Now().Add(wait)); e != nil {
			err = errors.Join(err, e)
		}
	}
	return err
}
