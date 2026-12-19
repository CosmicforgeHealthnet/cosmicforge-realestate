package customer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"github.com/jackc/pgx/v5"
)

func (s *svc) providerPage(path string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.deps.Artisans == nil {
			domainkit.Fail(w, r, apperrors.Unavailable("Provider records unavailable."))
			return
		}
		var env struct{ Data json.RawMessage }
		var families []string
		switch path {
		case "rentals", "equipment":
			families = []string{"rentals"}
		case "service-warranties":
			families = []string{"service_warranties"}
		}
		if e := s.sourceRead(r.Context(), httpx.Request{Method: "GET", Path: "/internal/v1/vendor-artisan/" + path, Query: url.Values{"before": {r.URL.Query().Get("before")}}}, &env, families...); e != nil {
			domainkit.Fail(w, r, httpx.ToAppError(e))
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		domainkit.Data(w, 200, env.Data)
	}
}
func (s *svc) changeRental(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id ids.ID
		path := "/internal/v1/vendor-artisan/rentals/"
		if action != "quote" {
			var e error
			id, e = pathID(r)
			if e != nil {
				domainkit.Fail(w, r, e)
				return
			}
			path += id.String() + "/"
		}
		path += action
		var in domainkit.RentalInput
		var env struct{ Data domainkit.Rental }
		pre := func(ctx context.Context) error {
			if s.deps.Artisans == nil {
				return apperrors.Unavailable("Rental service unavailable.")
			}
			key := security.SHA256Hex([]byte(domainkit.ActorID(ctx).String() + ":" + path + ":" + r.Header.Get("Idempotency-Key")))
			if e := s.deps.Artisans.Do(ctx, httpx.Request{Method: "POST", Path: path, Body: in, IdempotencyKey: key}, &env); e != nil {
				return httpx.ToAppError(e)
			}
			b := env.Data
			expected := map[string]string{"quote": "QUOTED", "reserve": "HELD", "approve-extension": "HELD", "confirm": "CONFIRMED", "cancel": "CANCELLED", "breakdown": "BREAKDOWN", "accept-replacement": "OUT", "dispute": "DISPUTED", "accept-damage": "REFUND_DUE"}
			if action == "confirm" && b.Terms.ContinuationOf != nil && b.Terms.Deposit == 0 {
				expected["confirm"] = "CLOSED"
			}
			if action == "request-early-return" && b.EarlyReturn != nil && in.ReturnBy != nil && in.AgreedRent != nil && b.EarlyReturn.AgreedRent == *in.AgreedRent && *b.EarlyReturn == b.EarlyReturnTerms(in.Version, *in.ReturnBy, in.Detail) && b.EarlyReturn.ReturnBy.Before(b.DueAt()) {
				expected[action] = "OUT"
			}
			if action == "receive" && b.ReceivedAt != nil && b.DispatchedAt != nil && in.Destination != nil && b.Terms.Destination != nil && *in.Destination == *b.Terms.Destination {
				expected["receive"] = "OUT"
			}
			if action == "remedy" && (b.State == "REFUND_DUE" || b.State == "DISPUTED") && b.RemedyID != nil && b.RemedyID.ValidateV7() == nil && b.RemedyState == "QUEUED" && in.Damage != nil && *in.Damage == b.Damage {
				expected["remedy"] = b.State
			}
			digest := in.Digest
			if action == "approve-extension" {
				digest = in.ExtensionDigest
			}
			if b.ID.ValidateV7() != nil || b.Terms.ID != b.ID || b.Digest != b.Terms.Digest() || expected[action] == "" || expected[action] != b.State ||
				action == "accept-replacement" && (b.CurrentEquipment == nil || *b.CurrentEquipment != in.Equipment || in.ReplacementDigest == "" || b.AcceptedReplacement != in.ReplacementDigest) ||
				action == "quote" && (!operatorSelectionMatches(in, b.Terms) || b.Terms.ContinuationOf != nil || !b.Terms.Start.Equal(in.Start.UTC().Truncate(time.Microsecond)) || !b.Terms.End.After(b.Terms.Start) || b.Terms.Equipment != in.Equipment || (in.Destination == nil) != (b.Terms.Destination == nil) || in.Destination != nil && *in.Destination != *b.Terms.Destination || b.Terms.Units != in.Units || b.Version != 1) ||
				action != "quote" && (b.ID != id || b.Version != in.Version+1 || b.Digest != digest) {
				return apperrors.Conflict("RENTAL_CHANGED", "Review the rental terms.")
			}
			return nil
		}
		name := "rental." + strings.ReplaceAll(action, "-", "_")
		s.rt.CommandWithPre(w, r, name, &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
			return domainkit.Change{Body: env.Data, Audit: &audit.Event{Action: name, TargetType: "rental", TargetID: env.Data.ID}}, nil
		})
	}
}

func operatorSelectionMatches(in domainkit.RentalInput, t domainkit.RentalTerms) bool {
	if (in.Operator == nil) != (t.Operator == nil) || in.Operator != nil && *in.Operator != *t.Operator {
		return false
	}
	if in.Package == nil {
		return in.Revision == 0 && t.Package == nil
	}
	p := t.Package
	return p != nil && in.Operator != nil && in.Package.ValidateV7() == nil && p.Package == *in.Package && p.Version == in.Revision && p.Version > 0 && p.Separate && p.Rate > 0 && len(p.Consent) == 64 && p.Service.ValidateV7() == nil
}
