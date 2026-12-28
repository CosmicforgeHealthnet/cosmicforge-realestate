package usecases

// Professional directory (PM spec §12, S12-04). A professional lists display
// details, service regions, languages and an indicative fee; only verified,
// unexpired, active, listed professionals are returned by search. Search is
// a signed internal read for property-manager-service, the owner service and
// Business (each re-checks its own appointment authority); it returns no
// contact details.

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

var (
	regionRE   = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)
	languageRE = regexp.MustCompile(`^[a-z]{2}$`)
	currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)
)

type listingInput struct {
	DisplayName  string   `json:"display_name"`
	Regions      []string `json:"regions"`
	Languages    []string `json:"languages"`
	FeeFromMinor *int64   `json:"fee_from_minor,omitempty"`
	FeeCurrency  *string  `json:"fee_currency,omitempty"`
	Listed       bool     `json:"listed"`
}

// DirectoryEntry is one professional as search shows it.
type DirectoryEntry struct {
	AccountID    ids.ID   `json:"account_id"`
	Profession   string   `json:"profession"`
	DisplayName  string   `json:"display_name"`
	Regions      []string `json:"regions"`
	Languages    []string `json:"languages"`
	FeeFromMinor *int64   `json:"fee_from_minor"`
	FeeCurrency  *string  `json:"fee_currency"`
	Verified     bool     `json:"verified"`
	// CompletedAppointments counts appointments the professional completed
	// (a verified-relationship signal, not a rating).
	CompletedAppointments int64 `json:"completed_appointments"`
}

// putListing saves the directory details (not the credential).
func (s *svc) putListing(w http.ResponseWriter, r *http.Request) {
	var in listingInput
	s.rt.Command(w, r, "profile.listing", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		name := strings.TrimSpace(in.DisplayName)
		valid := len(name) >= 2 && len(name) <= 120 && len(in.Regions) <= 30 && len(in.Languages) <= 10 && (in.FeeFromMinor == nil) == (in.FeeCurrency == nil) &&
			(in.FeeFromMinor == nil || *in.FeeFromMinor > 0 && currencyRE.MatchString(*in.FeeCurrency)) && (!in.Listed || len(in.Regions) > 0)
		for _, x := range in.Regions {
			valid = valid && regionRE.MatchString(x)
		}
		for _, x := range in.Languages {
			valid = valid && languageRE.MatchString(x)
		}
		if !valid {
			return domainkit.Change{}, apperrors.InvalidRequest("A 2-120 character display_name, regions (ISO 3166, e.g. NG or NG-LA; at least one to be listed), languages (ISO 639-1) and an optional positive fee with its currency are required.")
		}
		account := domainkit.ActorID(ctx)
		if in.Regions == nil {
			in.Regions = []string{}
		}
		if in.Languages == nil {
			in.Languages = []string{}
		}
		tag, err := tx.Exec(ctx, `UPDATE professional_profiles SET display_name=$2,regions=$3,languages=$4,fee_from_minor=$5,fee_currency=$6,listed=$7,version=version+1,updated_at=now() WHERE account_id=$1`,
			account, name, in.Regions, in.Languages, in.FeeFromMinor, in.FeeCurrency, in.Listed)
		if err != nil {
			return domainkit.Change{}, err
		}
		if tag.RowsAffected() == 0 {
			return domainkit.Change{}, apperrors.NotFound("PROFILE_NOT_FOUND", "Create the professional profile first.")
		}
		return domainkit.Change{Body: map[string]any{"account_id": account, "display_name": name, "regions": in.Regions, "languages": in.Languages, "fee_from_minor": in.FeeFromMinor, "fee_currency": in.FeeCurrency, "listed": in.Listed},
			Audit: &audit.Event{Action: "professional.listing_saved", TargetType: "account", TargetID: account, Changes: map[string]any{"listed": in.Listed}}}, nil
	})
}

// internalSearch returns verified, listed professionals (S12-04).
func (s *svc) internalSearch(w http.ResponseWriter, r *http.Request) {
	if _, err := domainkit.RequireCaller(r.Context(), platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	q := r.URL.Query()
	profession, region, language := q.Get("profession"), q.Get("region"), q.Get("language")
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if profession != "" && !slices.Contains(professions, profession) || region != "" && !regionRE.MatchString(region) || language != "" && !languageRE.MatchString(language) {
		domainkit.Fail(w, r, apperrors.InvalidRequest("profession ("+strings.Join(professions, ", ")+"), region (ISO 3166) and language (ISO 639-1) filters must be valid."))
		return
	}
	// A region filter NG-LA also matches professionals serving all of NG.
	country := ""
	if region != "" {
		country = region[:2]
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT p.account_id,p.profession,p.display_name,p.regions,p.languages,p.fee_from_minor,p.fee_currency,
		(SELECT count(*) FROM appointments a WHERE a.professional_account_id=p.account_id AND a.state='COMPLETED')
		FROM professional_profiles p JOIN domain_accounts d ON d.id=p.account_id
		WHERE p.listed AND p.state='VERIFIED' AND NOT EXISTS(SELECT 1 FROM credentials q WHERE q.id=p.id AND q.quarantined) AND (p.expires_at IS NULL OR p.expires_at>now()) AND d.status='ACTIVE'
		AND ($1='' OR p.profession=$1) AND ($2='' OR $2=ANY(p.regions) OR $3=ANY(p.regions)) AND ($4='' OR $4=ANY(p.languages))
		ORDER BY 8 DESC, p.verified_at, p.account_id LIMIT $5`, profession, region, country, language, limit)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	defer rows.Close()
	items := []DirectoryEntry{}
	for rows.Next() {
		var e DirectoryEntry
		if err = rows.Scan(&e.AccountID, &e.Profession, &e.DisplayName, &e.Regions, &e.Languages, &e.FeeFromMinor, &e.FeeCurrency, &e.CompletedAppointments); err != nil {
			domainkit.Fail(w, r, err)
			return
		}
		e.Verified = true
		items = append(items, e)
	}
	if err = rows.Err(); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}
