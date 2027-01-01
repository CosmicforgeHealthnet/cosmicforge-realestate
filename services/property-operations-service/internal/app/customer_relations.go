package app

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/authority"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/relations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/serviceauth"
)

// originFiles reads and shares files as the owner's or the company's side.
// Media knows those two identities and grants nothing to this service.
type originFiles map[string]*domainkit.Runtime

func loadOriginFiles(personal, enterprise *config.Loader) (originFiles, error) {
	out := originFiles{}
	for loader, service := range map[*config.Loader]platform.Service{personal: platform.IndividualOwnerService, enterprise: platform.BusinessOperationsService} {
		url := loader.String("MEDIA_SERVICE_URL", "")
		if url == "" {
			continue
		}
		identity, err := serviceauth.LoadIdentity(loader, service)
		if err != nil {
			return nil, err
		}
		client, err := httpx.NewClient(httpx.ClientConfig{BaseURL: url, Audience: string(platform.MediaDocumentService), Tokens: identity.Signer, MaxAttempts: 3, MaxResponseBytes: 64 << 10})
		if err != nil {
			return nil, err
		}
		domain, _ := platform.DomainForService(service)
		out[string(domain)] = &domainkit.Runtime{Cfg: &domainkit.Config{Service: service, Domain: domain}, Media: client}
	}
	return out, nil
}

func (f originFiles) of(source string) (*domainkit.Runtime, error) {
	if rt := f[source]; rt != nil {
		return rt, nil
	}
	return nil, apperrors.Unavailable("Files cannot be read at the moment.")
}

func (f originFiles) link(ctx context.Context, source string, file ids.ID, purpose string) (any, error) {
	rt, err := f.of(source)
	if err != nil {
		return nil, err
	}
	return rt.MediaLink(ctx, file, purpose)
}

// customerChanged makes Marketplace read the customer's records again.
func customerChanged(ctx context.Context, rt *domainkit.Runtime, about ids.ID, customer ids.ID) ([]events.Envelope, error) {
	e, err := rt.Event(ctx, relations.Changed, "customer_record", about, map[string]any{"customer_id": customer})
	if err != nil {
		return nil, err
	}
	return []events.Envelope{e}, nil
}

func pageLimit(r *http.Request) (int, error) {
	n := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, _ = strconv.Atoi(v)
	}
	if n < 1 || n > 100 {
		return 0, apperrors.InvalidRequest("Use a limit of 1 to 100.")
	}
	return n, nil
}

func before(r *http.Request) (*ids.ID, error) {
	v := r.URL.Query().Get("before")
	if v == "" {
		return nil, nil
	}
	id, err := ids.ParseV7(v)
	if err != nil {
		return nil, apperrors.InvalidRequest("Use next_before of the page you read.")
	}
	return &id, nil
}

// speaker finds out who acts and whether they may. A customer is named by
// Marketplace; an owner or a company's staff by their workspace here.
type speaker func(w http.ResponseWriter, r *http.Request) (party func(ctx context.Context) (relations.Party, error), may func(ctx context.Context, p relations.Party, capability string, property ids.ID) error, ok bool)

func shopperSpeaks(w http.ResponseWriter, r *http.Request) (func(context.Context) (relations.Party, error), func(context.Context, relations.Party, string, ids.ID) error, bool) {
	who, err := person(r, platform.DomainMarketplace)
	if err != nil {
		domainkit.Fail(w, r, err)
		return nil, nil, false
	}
	return func(context.Context) (relations.Party, error) {
		return relations.Party{Side: relations.Customer, Actor: who}, nil
	}, func(context.Context, relations.Party, string, ids.ID) error { return nil }, true
}

// holderSpeaks is the owner themselves, or staff whose company lets them do
// this at this property.
func (h propertyClaims) holderSpeaks(w http.ResponseWriter, r *http.Request) (func(context.Context) (relations.Party, error), func(context.Context, relations.Party, string, ids.ID) error, bool) {
	who, _, ok := h.actor(w, r)
	if !ok {
		return nil, nil, false
	}
	workspace, err := pathID(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return nil, nil, false
	}
	var scope authority.OriginScope
	return func(ctx context.Context) (relations.Party, error) {
			for _, origin := range []authority.Origin{authority.Owner, authority.Business} {
				found, err := h.store.WorkspaceScope(ctx, who, workspace, origin)
				if err == nil {
					scope = found
					p := relations.Party{Side: relations.Holder, Actor: who.AccountID, Account: found.AccountID, Org: found.OrganizationID}
					if origin == authority.Business {
						// The place is the company's, never its employee's.
						p.Account, p.Member = ids.Nil, found.AccountID
					}
					return p, nil
				}
				if !errors.Is(err, authority.ErrUnavailable) {
					return relations.Party{}, err
				}
			}
			return relations.Party{}, apperrors.PermissionDenied("Choose a verified workspace of yours.")
		}, func(ctx context.Context, p relations.Party, capability string, property ids.ID) error {
			if p.Org.IsZero() {
				return nil
			}
			return h.company.May(ctx, scope.AccountID, scope.SessionID, scope.OrganizationID, capability, property)
		}, true
}

func readThread(rt *domainkit.Runtime, speaks speaker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := speaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "thread_id")
		var limit int
		var from *ids.ID
		if err == nil {
			limit, err = pageLimit(r)
		}
		if err == nil {
			from, err = before(r)
		}
		var p relations.Party
		if err == nil {
			p, err = party(r.Context())
		}
		var out relations.ThreadPage
		if err == nil {
			out, err = relations.Read(r.Context(), rt.Pool, p, id, value(from), limit)
		}
		if err == nil {
			err = may(r.Context(), p, "support:read", out.Thread.Property)
		}
		respond(w, r, out, err)
	}
}

// threadStep is one step in a conversation. It answers with the conversation.
func threadStep[T any](rt *domainkit.Runtime, speaks speaker, action, param string, check func(ctx context.Context, p relations.Party, t relations.Thread, in T) error, fn func(ctx context.Context, tx pgx.Tx, p relations.Party, id, part ids.ID, in T, now time.Time) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := speaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "thread_id")
		var part ids.ID
		if err == nil && param != "" {
			part, err = item(r, param)
		}
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in T
		var p relations.Party
		rt.CommandWithPre(w, r, "conversation."+action+":"+id.String()+":"+part.String(), &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			t, err := relations.Find(ctx, rt.Pool, p, id)
			if err == nil {
				err = may(ctx, p, "support:write", t.Property)
			}
			if err == nil && check != nil {
				err = check(ctx, p, t, in)
			}
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			if err := fn(ctx, tx, p, id, part, in, rt.Now()); err != nil {
				return domainkit.Change{}, err
			}
			return threadChange(ctx, tx, rt, p, id, action, http.StatusOK)
		})
	}
}

func threadChange(ctx context.Context, tx pgx.Tx, rt *domainkit.Runtime, p relations.Party, id ids.ID, action string, status int) (domainkit.Change, error) {
	out, err := relations.Read(ctx, tx, p, id, ids.Nil, 20)
	if err != nil {
		return domainkit.Change{}, err
	}
	change := domainkit.Change{Status: status, Body: out, Audit: &audit.Event{Action: "conversation." + action, TargetType: "customer_thread", TargetID: id, Changes: map[string]any{"side": p.Side}}}
	customer, err := relations.CustomerOf(ctx, tx, id)
	if err == nil {
		change.Events, err = customerChanged(ctx, rt, id, customer)
	}
	return change, err
}

// holderMediaContext is used only after holderSpeaks resolves the origin
// account and the command verifies the property grant. Delegate that uploader
// to Media without changing the canonical actor in the outer command or audit.
func holderMediaContext(ctx context.Context, side *domainkit.Runtime, p relations.Party) context.Context {
	ctx = requestcontext.WithActor(ctx, requestcontext.Actor{Domain: string(side.Cfg.Domain), ID: p.Uploader()})
	return requestcontext.WithOrganization(ctx, p.Org)
}

// mountThreadSteps serves what both sides do in the same way.
func mountThreadSteps(r chi.Router, rt *domainkit.Runtime, files originFiles, speaks speaker, one string) {
	r.Get(one, readThread(rt, speaks))
	r.Post(one+"/messages", threadStep(rt, speaks, "message", "", func(ctx context.Context, p relations.Party, t relations.Thread, in relations.Text) error {
		if p.Side == relations.Customer || len(in.Files) == 0 {
			// Marketplace checked and shared the customer's files.
			return nil
		}
		side, err := files.of(t.Source)
		if err != nil {
			return err
		}
		ctx = holderMediaContext(ctx, side, p)
		if err = side.VerifyEvidence(ctx, p.Uploader(), in.Files); err != nil {
			return err
		}
		for _, f := range in.Files {
			if err = side.ShareMediaWith(ctx, f, platform.MarketplaceService); err != nil {
				return err
			}
		}
		return nil
	}, func(ctx context.Context, tx pgx.Tx, p relations.Party, id, _ ids.ID, in relations.Text, now time.Time) error {
		return relations.Say(ctx, tx, p, id, in, now)
	}))
	r.Post(one+"/read", threadStep(rt, speaks, "read", "", nil, func(ctx context.Context, tx pgx.Tx, p relations.Party, id, _ ids.ID, in seen, now time.Time) error {
		return relations.Seen(ctx, tx, p, id, in.Message, now)
	}))
	r.Post(one+"/contact", threadStep(rt, speaks, "contact", "", nil, func(ctx context.Context, tx pgx.Tx, p relations.Party, id, _ ids.ID, in relations.Contact, now time.Time) error {
		return relations.ShareContact(ctx, tx, p, id, in, now)
	}))
	r.Post(one+"/calls", threadStep(rt, speaks, "call_asked", "", nil, func(ctx context.Context, tx pgx.Tx, p relations.Party, id, _ ids.ID, in relations.CallInput, now time.Time) error {
		return relations.AskCall(ctx, tx, p, id, in, now)
	}))
	r.Post(one+"/calls/{call_id}/answer", threadStep(rt, speaks, "call_answered", "call_id", nil, func(ctx context.Context, tx pgx.Tx, p relations.Party, id, call ids.ID, in relations.CallAnswer, now time.Time) error {
		return relations.AnswerCall(ctx, tx, p, id, call, in, now)
	}))
}

type seen struct {
	Message ids.ID `json:"message_id"`
}

// threadFile finds one file of a conversation for one side.
func threadFile(ctx context.Context, rt *domainkit.Runtime, r *http.Request, p relations.Party) (ids.ID, string, string, error) {
	id, err := item(r, "thread_id")
	var message ids.ID
	if err == nil {
		message, err = item(r, "message_id")
	}
	n, bad := strconv.Atoi(chi.URLParam(r, "position"))
	if err == nil && (bad != nil || n < 0 || n > 4) {
		err = apperrors.InvalidRequest("Name a file by its position, from 0.")
	}
	if err != nil {
		return ids.Nil, "", "", err
	}
	return relations.File(ctx, rt.Pool, p, id, message, n)
}

// mountCustomerRelations serves conversations and reviews: customers through
// Marketplace, and the platform's moderators through Admin.
func mountCustomerRelations(r chi.Router, rt *domainkit.Runtime) {
	r.Group(func(r chi.Router) {
		r.Use(serviceauth.Authenticate(rt.Cfg.Identity.Verifier, serviceauth.HeaderAuthorization), httpx.MaxBody(domainkit.MaxBody))
		customer, admin := r.With(serviceauth.RequireCaller(platform.MarketplaceService)), r.With(serviceauth.RequireCaller(platform.AdminService))
		const base = desk + "/conversations"
		customer.Get(base, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			list, err := relations.Threads(ctx, rt.Pool, relations.Party{Side: relations.Customer, Actor: a.who}, ids.Nil, 200)
			return map[string]any{"items": list}, err
		}))
		customer.Post(base, func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.Opening
			rt.Command(w, r, "conversation.open", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				id, err := relations.Open(ctx, tx, a.who, in, rt.Now())
				if err != nil {
					return domainkit.Change{}, err
				}
				return threadChange(ctx, tx, rt, relations.Party{Side: relations.Customer, Actor: a.who}, id, "opened", http.StatusCreated)
			})
		})
		mountThreadSteps(customer, rt, nil, shopperSpeaks, base+"/{thread_id}")
		// Marketplace makes the link: it knows its own files and those that
		// the other side shared with it.
		customer.Get(base+"/{thread_id}/messages/{message_id}/files/{position}", show(func(ctx context.Context, r *http.Request, a asked) (any, error) {
			file, _, _, err := threadFile(ctx, rt, r, relations.Party{Side: relations.Customer, Actor: a.who})
			return map[string]any{"media_id": file}, err
		}))

		const reviews = desk + "/reviews"
		customer.Get(reviews, show(func(ctx context.Context, _ *http.Request, a asked) (any, error) {
			list, err := relations.Written(ctx, rt.Pool, a.who)
			return map[string]any{"items": list}, err
		}))
		customer.Post(reviews, func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r)
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.ReviewInput
			rt.Command(w, r, "review.write", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				out, err := relations.Write(ctx, tx, a.who, in, rt.Now())
				return domainkit.Change{Status: http.StatusCreated, Body: out, Audit: &audit.Event{Action: "review.written", TargetType: "place_review", TargetID: out.ID}}, err
			})
		})
		customer.Post(reviews+"/{id}/appeal", func(w http.ResponseWriter, r *http.Request) {
			a, err := customerAsks(r, "id")
			if err != nil {
				domainkit.Fail(w, r, err)
				return
			}
			var in relations.AppealInput
			rt.Command(w, r, "review.appeal:"+a.id.String(), &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
				out, err := relations.AppealReview(ctx, tx, a.id, a.who, in, rt.Now())
				return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "review.appealed", TargetType: "place_review", TargetID: a.id}}, err
			})
		})
		// Anybody may read what is said about a place on offer.
		customer.Get(desk+"/places/{source}/{property_id}/reviews", func(w http.ResponseWriter, r *http.Request) {
			id, err := item(r, "property_id")
			var limit int
			var from *ids.ID
			if err == nil {
				limit, err = pageLimit(r)
			}
			if err == nil {
				from, err = before(r)
			}
			var out relations.PlaceReviews
			if err == nil {
				out, err = relations.About(r.Context(), rt.Pool, chi.URLParam(r, "source"), id, from, limit)
			}
			respond(w, r, out, err)
		})

		admin.Get(passports+"/reviews", func(w http.ResponseWriter, r *http.Request) {
			state, limit, err := queue(r, "CHALLENGED", "CHALLENGED", "APPEALED", "REMOVED", "PUBLISHED")
			var list []relations.Review
			if err == nil {
				list, err = relations.Queue(r.Context(), rt.Pool, state, after(r), limit)
			}
			respond(w, r, map[string]any{"items": list}, err)
		})
		admin.Post(passports+"/reviews/{id}/decision", decision(rt, "place_review", func(ctx context.Context, tx pgx.Tx, id, who ids.ID, in relations.Moderation) (any, string, error) {
			out, err := relations.Decide(ctx, tx, id, who, in, rt.Now())
			return out, in.Decision, err
		}))
	})
}

// originProperty accepts a property by its canonical number, which the
// workspace shows, or by the number at its origin, which records keep.
func (h propertyClaims) originProperty(ctx context.Context, p relations.Party, property ids.ID) (ids.ID, error) {
	origin := authority.Owner
	if !p.Org.IsZero() {
		origin = authority.Business
	}
	source := property
	err := h.rt.Pool.QueryRow(ctx, `SELECT source_property_id FROM property_operations.property_origins WHERE property_id=$1 AND origin=$2`, property, string(origin)).Scan(&source)
	if errors.Is(err, pgx.ErrNoRows) {
		return property, nil
	}
	return source, err
}

// mountHolderRelations serves the owner's and the company's side.
func (h propertyClaims) mountHolderRelations(r chi.Router) {
	const base = Prefix + "/workspaces/{id}"
	// A company's staff name the property, because their rights may end there.
	listed := func(capability string, read func(ctx context.Context, p relations.Party, property ids.ID) (any, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			party, may, ok := h.holderSpeaks(w, r)
			if !ok {
				return
			}
			property, err := ids.ParseV7(r.URL.Query().Get("property_id"))
			if err != nil {
				err = apperrors.InvalidRequest("Name the property by property_id.")
			}
			var p relations.Party
			if err == nil {
				p, err = party(r.Context())
			}
			if err == nil {
				property, err = h.originProperty(r.Context(), p, property)
			}
			if err == nil {
				err = may(r.Context(), p, capability, property)
			}
			var out any
			if err == nil {
				out, err = read(r.Context(), p, property)
			}
			respond(w, r, out, err)
		}
	}
	r.Get(base+"/conversations", listed("support:read", func(ctx context.Context, p relations.Party, property ids.ID) (any, error) {
		list, err := relations.Threads(ctx, h.rt.Pool, p, property, 200)
		return map[string]any{"items": list}, err
	}))
	h.mountHolderAccess(r, listed)
	h.mountHolderDeals(r, listed)
	const one = base + "/conversations/{thread_id}"
	mountThreadSteps(r, h.rt, h.files, h.holderSpeaks, one)
	r.Get(one+"/messages/{message_id}/files/{position}", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		p, err := party(r.Context())
		var file ids.ID
		var source string
		if err == nil {
			file, _, source, err = threadFile(r.Context(), h.rt, r, p)
		}
		if err == nil {
			var t relations.Thread
			id, _ := item(r, "thread_id")
			if t, err = relations.Find(r.Context(), h.rt.Pool, p, id); err == nil {
				err = may(r.Context(), p, "support:read", t.Property)
			}
		}
		var link any
		if err == nil {
			link, err = h.files.link(r.Context(), source, file, "CONVERSATION")
		}
		respond(w, r, link, err)
	})
	r.Get(base+"/customer-reviews", listed("reviews:read", func(ctx context.Context, p relations.Party, property ids.ID) (any, error) {
		list, err := relations.HeldReviews(ctx, h.rt.Pool, p, property)
		return map[string]any{"items": list}, err
	}))
	r.Post(base+"/customer-reviews/{review_id}/answer", func(w http.ResponseWriter, r *http.Request) {
		party, may, ok := h.holderSpeaks(w, r)
		if !ok {
			return
		}
		id, err := item(r, "review_id")
		if err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		var in relations.Reply
		var p relations.Party
		h.rt.CommandWithPre(w, r, "review.answer:"+id.String(), &in, func(ctx context.Context) (err error) {
			if p, err = party(ctx); err != nil {
				return err
			}
			v, err := relations.HeldReview(ctx, h.rt.Pool, p, id)
			if err == nil {
				err = may(ctx, p, "reviews:write", v.Property)
			}
			return err
		}, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			out, err := relations.Answer(ctx, tx, p, id, in, h.rt.Now())
			return domainkit.Change{Status: http.StatusOK, Body: out, Audit: &audit.Event{Action: "review.answered", TargetType: "place_review", TargetID: id, Changes: map[string]any{"action": in.Action, "reason": in.Reason}}}, err
		})
	})
}
