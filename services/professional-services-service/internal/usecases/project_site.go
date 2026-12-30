package usecases

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/requestcontext"
)

const siteDesk = "/internal/v1/property-operations/desk/sites/"

// SiteFile is a photograph, a plan or a report from the site.
type SiteFile struct {
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Media     *ids.ID    `json:"media_id"`
	Replaces  *ids.ID    `json:"replaces"`
	Captured  *time.Time `json:"captured_at"`
	Latitude  *float64   `json:"latitude"`
	Longitude *float64   `json:"longitude"`
}

// SiteChange asks the customer for more money, time or another scope.
type SiteChange struct {
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
	Amount int64  `json:"amount_minor"`
	Ends   string `json:"ends_on"`
}

// SiteReport is one step of the contractor or the inspector.
type SiteReport struct {
	Action  string     `json:"action"`
	Stage   *ids.ID    `json:"milestone_id"`
	Version int64      `json:"version"`
	Percent int        `json:"percent"`
	Text    string     `json:"text"`
	Files   []SiteFile `json:"files"`
	Change  SiteChange `json:"change"`
}

// onSite finds the contract among the caller's own. Property Operations
// checks the appointment again, so a dismissed contractor is out at once.
func (s *svc) onSite(ctx context.Context, id ids.ID) error {
	var source platform.Domain
	err := s.rt.Pool.QueryRow(ctx, `SELECT source_domain FROM professional_supply_contracts WHERE id=$1 AND $2 IN (contractor,inspector)`, id, domainkit.ActorID(ctx)).Scan(&source)
	if err != nil {
		return projectErr(err)
	}
	if source != platform.DomainMarketplace {
		return apperrors.Conflict("SITE_KEPT_ELSEWHERE", "Only a customer's project keeps its stages here.")
	}
	if s.rt.Projects == nil {
		return apperrors.Unavailable("The project is unavailable.")
	}
	return nil
}

func (s *svc) projects(ctx context.Context, in httpx.Request, out any) error {
	if err := s.rt.Projects.Do(ctx, in, out); err != nil {
		return httpx.ToAppError(err)
	}
	return nil
}

func (s *svc) site(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err == nil {
		err = s.onSite(r.Context(), id)
	}
	var out struct{ Data any }
	if err == nil {
		err = s.projects(r.Context(), httpx.Request{Method: http.MethodGet, Path: siteDesk + id.String()}, &out)
	}
	siteAnswer(w, r, out.Data, err)
}

func siteAnswer(w http.ResponseWriter, r *http.Request, body any, err error) {
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	domainkit.Data(w, http.StatusOK, body)
}

func (s *svc) siteReport(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	key := "site:" + domainkit.ActorID(r.Context()).String() + ":" + id.String() + ":" + r.Header.Get("Idempotency-Key")
	var in SiteReport
	var out struct{ Data any }
	s.rt.CommandWithPre(w, r, "project.site:"+id.String(), &in, func(ctx context.Context) error {
		if err := s.onSite(ctx, id); err != nil {
			return err
		}
		var files []ids.ID
		for _, f := range in.Files {
			if f.Media != nil {
				files = append(files, *f.Media)
			}
		}
		if len(files) > 0 {
			if err := s.rt.VerifyEvidence(ctx, domainkit.ActorID(ctx), files); err != nil {
				return err
			}
			// Property Operations reads files as one of its two sides.
			for _, f := range files {
				if err := s.rt.ShareMediaWith(ctx, f, platform.MarketplaceService, platform.IndividualOwnerService, platform.BusinessOperationsService); err != nil {
					return err
				}
			}
		}
		return s.projects(ctx, httpx.Request{Method: http.MethodPost, Path: siteDesk + id.String(), IdempotencyKey: key, Body: in}, &out)
	}, func(context.Context, pgx.Tx) (domainkit.Change, error) {
		return domainkit.Change{Status: http.StatusOK, Body: out.Data, Audit: &audit.Event{Action: "project.site_report", TargetType: "project_contract", TargetID: id, Changes: map[string]any{"action": in.Action}}}, nil
	})
}

func (s *svc) siteFile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	var file ids.ID
	if err == nil {
		file, err = pathID(r, "file_id")
	}
	if err == nil {
		err = s.onSite(r.Context(), id)
	}
	var found struct {
		Data struct {
			Media ids.ID `json:"media_id"`
		}
	}
	if err == nil {
		err = s.projects(r.Context(), httpx.Request{Method: http.MethodGet, Path: siteDesk + id.String() + "/files/" + url.PathEscape(file.String())}, &found)
	}
	var link any
	if err == nil {
		link, err = s.rt.MediaLink(requestcontext.WithActor(r.Context(), requestcontext.Actor{}), found.Data.Media, "PROJECT_SITE")
	}
	siteAnswer(w, r, link, err)
}
