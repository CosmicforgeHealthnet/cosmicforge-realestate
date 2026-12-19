package usecases

import (
	"context"
	"net/http"
	"slices"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/jackc/pgx/v5"
)

type noticePreference struct {
	Category string `json:"category"`
	Channel  string `json:"channel"`
	Enabled  *bool  `json:"enabled"`
}
type noticeQuiet struct {
	Start string `json:"start"`
	End   string `json:"end"`
	Zone  string `json:"timezone"`
}
type noticePreferences struct {
	Recipient struct {
		Domain string `json:"recipient_domain"`
		ID     ids.ID `json:"recipient_id"`
	} `json:"recipient"`
	Preferences []noticePreference `json:"preferences"`
	Quiet       *noticeQuiet       `json:"quiet_hours"`
	Mandatory   []string           `json:"always_on_categories"`
}

func preferenceMatrix(prefs []noticePreference) map[string]bool {
	m := map[string]bool{}
	for _, p := range prefs {
		if p.Enabled == nil || !slices.Contains([]string{"ACCOUNT", "ACTIVITY", "TRANSACTIONAL"}, p.Category) || !slices.Contains([]string{"PUSH", "EMAIL", "SMS", "WHATSAPP"}, p.Channel) {
			return nil
		}
		k := p.Category + ":" + p.Channel
		if _, seen := m[k]; seen {
			return nil
		}
		m[k] = *p.Enabled
	}
	return m
}
func (s *svc) noticePreferences(w http.ResponseWriter, r *http.Request) {
	if s.alerts == nil {
		domainkit.Fail(w, r, apperrors.Unavailable("Notification preferences unavailable."))
		return
	}
	actor := domainkit.ActorID(r.Context())
	var in struct {
		Preferences []noticePreference `json:"preferences"`
		Quiet       *noticeQuiet       `json:"quiet_hours,omitempty"`
		Clear       bool               `json:"clear_quiet_hours,omitempty"`
	}
	var reply struct{ Data noticePreferences }
	pre := func(ctx context.Context) error {
		req := httpx.Request{Method: r.Method, Path: "/internal/v1/notifications/recipients/artisan/" + actor.String() + "/preferences"}
		requested := preferenceMatrix(in.Preferences)
		if r.Method == "PUT" {
			if requested == nil || in.Clear && in.Quiet != nil || len(requested) == 0 && !in.Clear && in.Quiet == nil {
				return apperrors.InvalidRequest("Choose a configurable channel or change quiet hours. Security alerts are mandatory.")
			}
			body := map[string]any{"preferences": in.Preferences}
			if in.Quiet != nil || in.Clear {
				body["quiet_hours"] = in.Quiet
			}
			req.Body = body
		}
		if e := s.alerts.Do(ctx, req, &reply); e != nil {
			return httpx.ToAppError(e)
		}
		view := reply.Data
		values := preferenceMatrix(view.Preferences)
		mismatch := apperrors.Unavailable("Notification preferences did not match the account or requested settings.")
		if view.Recipient.ID != actor || view.Recipient.Domain != string(platform.DomainArtisan) || len(values) != 12 || !slices.Contains(view.Mandatory, "SECURITY") ||
			in.Clear && view.Quiet != nil || in.Quiet != nil && (view.Quiet == nil || *view.Quiet != *in.Quiet) {
			return mismatch
		}
		for key, v := range requested {
			if values[key] != v {
				return mismatch
			}
		}
		return nil
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method == "GET" {
		if e := pre(r.Context()); e != nil {
			domainkit.Fail(w, r, e)
			return
		}
		domainkit.Data(w, http.StatusOK, reply.Data)
		return
	}
	s.rt.CommandWithPre(w, r, "notice.preferences", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Body: reply.Data, Audit: &audit.Event{Action: "notice.preferences", TargetType: "account", TargetID: actor}}, nil
	})
}
