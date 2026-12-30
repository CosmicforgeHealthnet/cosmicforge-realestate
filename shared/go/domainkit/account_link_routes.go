package domainkit

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"

	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

// LinkRoute is one operation of linked accounts below a service's own prefix.
type LinkRoute struct {
	Method, Path, Summary string
	Status                int
	In, Out               any // zero values, for the services that describe their own routes
	List                  bool
	// Keyed operations need an Idempotency-Key.
	Keyed bool
	// Query lists the parameters it reads.
	Query []string
	Serve func(s *AccountLinks, actor func(*http.Request) (LinkActor, error)) http.HandlerFunc
}

// LinkQuery describes the parameters of the lists.
var LinkQuery = map[string]string{
	"before":    "id of the last entry read, for the next page",
	"limit":     "Page size (1-100, default 20)",
	"ended":     "true also lists links that ended",
	"direction": "incoming or outgoing; both when left out",
}

var pageQuery = []string{"before", "limit"}

// LinkRoutes are the operations every application offers, with the same shapes.
var LinkRoutes = []LinkRoute{
	{Method: "GET", Path: "/me/ownesto-id", Status: 200, Out: OwnestoID{}, Summary: "Read your permanent Ownesto ID. It is public, is never a credential, and may be PENDING for a moment after you register.",
		Serve: linkGet(func(ctx context.Context, s *AccountLinks, who LinkActor, _ *http.Request) (any, error) {
			return s.OwnID(ctx, who.Account)
		})},
	{Method: "GET", Path: "/account-links", Status: 200, Out: LinkedAccount{}, List: true, Query: append([]string{"ended"}, pageQuery...), Summary: "List your accounts in the other Ownesto applications that are linked with this one",
		Serve: linkList[LinkedAccount]("links")},
	{Method: "GET", Path: "/account-links/history", Status: 200, Out: LinkHistoryEntry{}, List: true, Query: pageQuery, Summary: "Read the history of your consent: every request, approval, refusal, suspension and end",
		Serve: linkList[LinkHistoryEntry]("history")},
	{Method: "GET", Path: "/account-links/notices", Status: 200, Out: LinkNotice{}, List: true, Query: pageQuery, Summary: "Read the messages about your linked accounts",
		Serve: linkGet(func(ctx context.Context, s *AccountLinks, who LinkActor, r *http.Request) (any, error) {
			return s.Inbox(ctx, who.Account, pageOf(r))
		})},
	{Method: "POST", Path: "/account-links/{id}/revoke", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "End a link; sharing stops at once and both accounts are told",
		Serve: linkAnswer((*AccountLinks).Change, "revoke")},
	{Method: "POST", Path: "/account-links/{id}/report", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "Report a link that you did not approve; it is suspended and looked into",
		Serve: linkAnswer((*AccountLinks).Change, "report")},
	{Method: "POST", Path: "/account-links/{id}/restore", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "Restore a link that you reported, once it was looked into; needs a recent confirmation that it is you",
		Serve: linkAnswer((*AccountLinks).Change, "restore")},
	{Method: "POST", Path: "/link-requests/contact-codes", Status: 202, In: LinkContactCode{}, Out: Challenge{}, Summary: "Send a code to an email address or phone number that you want to search by, to show that it is yours",
		Serve: linkPost(202, func(ctx context.Context, s *AccountLinks, who LinkActor, _ *http.Request, in LinkContactCode) (any, error) {
			return s.SendContactCode(ctx, who, in)
		})},
	{Method: "POST", Path: "/link-requests/contact-codes/verify", Status: 200, In: LinkContactProof{}, Out: LinkContactConfirmed{}, Summary: "Confirm that contact with the code",
		Serve: linkPost(200, func(ctx context.Context, s *AccountLinks, who LinkActor, _ *http.Request, in LinkContactProof) (any, error) {
			return s.ConfirmContactCode(ctx, who, in)
		})},
	{Method: "GET", Path: "/link-requests", Status: 200, Out: LinkRequest{}, List: true, Query: append([]string{"direction"}, pageQuery...), Summary: "List the requests to link that you sent or received",
		Serve: linkList[LinkRequest]("link-requests")},
	{Method: "POST", Path: "/link-requests", Status: 202, In: LinkAsk{}, Out: LinkRequest{}, Keyed: true, Summary: "Ask to link your account in another Ownesto application, found by its Ownesto ID, email address or phone number. The answer never says whether that account exists; it has ten minutes to approve.",
		Serve: linkPost(202, func(ctx context.Context, s *AccountLinks, who LinkActor, r *http.Request, in LinkAsk) (any, error) {
			key, err := linkKey(r)
			if err != nil {
				return nil, err
			}
			return s.Ask(ctx, who, key, in)
		})},
	{Method: "POST", Path: "/link-requests/{id}/approve", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "Approve a request exactly as it was shown; needs a recent confirmation that it is you",
		Serve: linkAnswer((*AccountLinks).Decide, "approve")},
	{Method: "POST", Path: "/link-requests/{id}/reject", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "Refuse a request",
		Serve: linkAnswer((*AccountLinks).Decide, "reject")},
	{Method: "POST", Path: "/link-requests/{id}/cancel", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "Withdraw a request that you sent",
		Serve: linkAnswer((*AccountLinks).Decide, "cancel")},
	{Method: "POST", Path: "/link-requests/{id}/report", Status: 200, In: LinkAnswer{}, Out: LinkChanged{}, Keyed: true, Summary: "Refuse and report a request; that account cannot ask you again",
		Serve: linkAnswer((*AccountLinks).Decide, "report")},
}

// Mount serves the operations below prefix. The caller authenticates; actor
// names the signed-in person.
func (s *AccountLinks) Mount(r chi.Router, prefix string, actor func(*http.Request) (LinkActor, error)) {
	for _, o := range LinkRoutes {
		r.Method(o.Method, prefix+o.Path, o.Serve(s, actor))
	}
}

// SignedIn is the account that requireAccount admitted.
func SignedIn(r *http.Request) (LinkActor, error) {
	a, ok := AccountFrom(r.Context())
	session := actorSession(r.Context())
	if !ok || session.IsZero() {
		return LinkActor{}, apperrors.AuthenticationRequired()
	}
	return LinkActor{a.ID, session}, nil
}

type linkServe = func(*AccountLinks, func(*http.Request) (LinkActor, error)) http.HandlerFunc

func linkReply(w http.ResponseWriter, r *http.Request, status int, v any, err error) {
	w.Header().Set("Cache-Control", "private, no-store")
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteData(w, status, v)
}

func linkGet(read func(context.Context, *AccountLinks, LinkActor, *http.Request) (any, error)) linkServe {
	return func(s *AccountLinks, actor func(*http.Request) (LinkActor, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			who, err := actor(r)
			var v any
			if err == nil {
				v, err = read(r.Context(), s, who, r)
			}
			linkReply(w, r, http.StatusOK, v, err)
		}
	}
}

func linkList[T any](list string) linkServe {
	return linkGet(func(ctx context.Context, s *AccountLinks, who LinkActor, r *http.Request) (any, error) {
		return LinkList[T](ctx, s, who.Account, list, pageOf(r))
	})
}

func pageOf(r *http.Request) LinkPage {
	q := r.URL.Query()
	return LinkPage{Before: q.Get("before"), Limit: q.Get("limit"), Direction: q.Get("direction"), Ended: q.Get("ended") == "true"}
}

func linkPost[In any](status int, do func(context.Context, *AccountLinks, LinkActor, *http.Request, In) (any, error)) linkServe {
	return func(s *AccountLinks, actor func(*http.Request) (LinkActor, error)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var in In
			who, err := actor(r)
			if err == nil {
				err = httpx.DecodeJSON(w, r, &in, 16<<10)
			}
			var v any
			if err == nil {
				v, err = do(r.Context(), s, who, r, in)
			}
			linkReply(w, r, status, v, err)
		}
	}
}

func linkKey(r *http.Request) (string, error) {
	key := requestcontext.From(r.Context()).IdempotencyKey
	if key == "" {
		return "", apperrors.IdempotencyKeyRequired()
	}
	return key, nil
}

func linkAnswer(do func(*AccountLinks, context.Context, LinkActor, string, ids.ID, string, LinkAnswer) (LinkChanged, error), action string) linkServe {
	return linkPost(http.StatusOK, func(ctx context.Context, s *AccountLinks, who LinkActor, r *http.Request, in LinkAnswer) (any, error) {
		key, err := linkKey(r)
		if err != nil {
			return nil, err
		}
		id, err := ids.ParseV7(chi.URLParam(r, "id"))
		if err != nil {
			return nil, apperrors.NotFound("RESOURCE_NOT_FOUND", "There is no such record.")
		}
		return do(s, ctx, who, key, id, action, in)
	})
}
