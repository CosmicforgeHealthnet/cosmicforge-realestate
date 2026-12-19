package usecases

// Artisan trade profile, verified credential and directory (PM spec §11,
// S11-03). The artisan states trades, service regions, skills, availability
// and an indicative call-out fee; the Verification Service alone decides the
// trade credential (PROFESSIONAL_CREDENTIAL for an artisan user). Search is
// a signed internal read for property-manager-service, the owner service and
// Business and returns verified, listed, active artisans only, without
// contact details. Quotes stay with the owning maintenance flow.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/audit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// Trades an artisan may offer (aligned with owner maintenance categories).
var Trades = []string{"PLUMBING", "ELECTRICAL", "CARPENTRY", "MASONRY", "PAINTING", "ROOFING", "HVAC", "APPLIANCE", "CLEANING", "PEST_CONTROL", "LANDSCAPING", "SECURITY", "GENERATOR", "WELDING", "TILING", "GENERAL"}

var (
	regionRE   = regexp.MustCompile(`^[A-Z]{2}(-[A-Z0-9]{1,3})?$`)
	skillRE    = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,39}$`)
	currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Profile is an artisan's trade profile and credential state.
type Profile struct {
	AccountID       ids.ID     `json:"account_id"`
	DisplayName     string     `json:"display_name"`
	Trades          []string   `json:"trades"`
	Regions         []string   `json:"regions"`
	Skills          []string   `json:"skills"`
	Availability    string     `json:"availability"`
	CalloutFeeMinor *int64     `json:"callout_fee_minor"`
	FeeCurrency     *string    `json:"fee_currency"`
	Listed          bool       `json:"listed"`
	State           string     `json:"state"`
	VerificationID  *ids.ID    `json:"verification_id"`
	VerifiedAt      *time.Time `json:"verified_at"`
	ExpiresAt       *time.Time `json:"expires_at"`
	Version         int64      `json:"version"`
}

const profileCols = `account_id,display_name,trades,regions,skills,availability,callout_fee_minor,fee_currency,listed,state,verification_id,verified_at,expires_at,version`

func (s *svc) profile(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, account ids.ID) (Profile, error) {
	var p Profile
	err := q.QueryRow(ctx, `SELECT `+profileCols+` FROM artisan_profiles WHERE account_id=$1`, account).
		Scan(&p.AccountID, &p.DisplayName, &p.Trades, &p.Regions, &p.Skills, &p.Availability, &p.CalloutFeeMinor, &p.FeeCurrency, &p.Listed, &p.State, &p.VerificationID, &p.VerifiedAt, &p.ExpiresAt, &p.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, apperrors.NotFound("PROFILE_NOT_FOUND", "Create the artisan profile first.")
	}
	return p, err
}

func (s *svc) getProfile(w http.ResponseWriter, r *http.Request) {
	p, err := s.profile(r.Context(), s.rt.Pool, domainkit.ActorID(r.Context()))
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, p)
}

type profileInput struct {
	DisplayName     string   `json:"display_name"`
	Trades          []string `json:"trades"`
	Regions         []string `json:"regions"`
	Skills          []string `json:"skills"`
	Availability    string   `json:"availability"`
	CalloutFeeMinor *int64   `json:"callout_fee_minor,omitempty"`
	FeeCurrency     *string  `json:"fee_currency,omitempty"`
	Listed          bool     `json:"listed"`
}

func (in *profileInput) valid() bool {
	name := strings.TrimSpace(in.DisplayName)
	ok := len(name) >= 2 && len(name) <= 120 && len(in.Trades) >= 1 && len(in.Trades) <= 10 && len(in.Regions) <= 30 && len(in.Skills) <= 30 &&
		(in.CalloutFeeMinor == nil) == (in.FeeCurrency == nil) && (in.CalloutFeeMinor == nil || *in.CalloutFeeMinor > 0 && currencyRE.MatchString(*in.FeeCurrency)) &&
		(!in.Listed || len(in.Regions) > 0)
	if in.Availability == "" {
		in.Availability = "AVAILABLE"
	}
	ok = ok && slices.Contains([]string{"AVAILABLE", "LIMITED", "UNAVAILABLE"}, in.Availability)
	for _, t := range in.Trades {
		ok = ok && slices.Contains(Trades, t)
	}
	for _, x := range in.Regions {
		ok = ok && regionRE.MatchString(x)
	}
	for _, x := range in.Skills {
		ok = ok && skillRE.MatchString(x)
	}
	if in.Regions == nil {
		in.Regions = []string{}
	}
	if in.Skills == nil {
		in.Skills = []string{}
	}
	in.DisplayName = name
	return ok
}

// putProfile saves the trade profile. Changing trades after a credential was
// verified needs a new verification (the credential covered the old trades).
func (s *svc) putProfile(w http.ResponseWriter, r *http.Request) {
	var in profileInput
	s.rt.Command(w, r, "profile.put", &in, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		if !in.valid() {
			return domainkit.Change{}, apperrors.InvalidRequest("A 2-120 character display_name, 1-10 trades (" + strings.Join(Trades, ", ") + "), regions (ISO 3166; at least one to be listed), lower-case skills, availability (AVAILABLE, LIMITED, UNAVAILABLE) and an optional positive call-out fee with its currency are required.")
		}
		account := domainkit.ActorID(ctx)
		if in.Listed {
			// Serialize listing with a restriction or individual role closure.
			var id ids.ID
			if err := tx.QueryRow(ctx, "SELECT id FROM domain_accounts WHERE id=$1 FOR UPDATE", account).Scan(&id); err != nil {
				return domainkit.Change{}, err
			}
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM provider_privacy_preferences WHERE account_id=$1 AND restricted)
            OR EXISTS(SELECT FROM provider_intake_paused p JOIN provider_workspaces w ON w.id=p.workspace_id
            WHERE w.created_by=$1 AND w.legal_type='INDIVIDUAL' AND p.role='ARTISAN')`, account).Scan(&blocked); err != nil {
				return domainkit.Change{}, err
			}
			if blocked {
				return domainkit.Change{}, privacyChanged()
			}
		}
		p, err := s.profile(ctx, tx, account)
		switch {
		case err != nil && apperrors.CodeOf(err) == "PROFILE_NOT_FOUND":
			_, err = tx.Exec(ctx, `INSERT INTO artisan_profiles(account_id,id,display_name,trades,regions,skills,availability,callout_fee_minor,fee_currency,listed,state) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,'UNVERIFIED')`,
				account, ids.New(), in.DisplayName, in.Trades, in.Regions, in.Skills, in.Availability, in.CalloutFeeMinor, in.FeeCurrency, in.Listed)
		case err != nil:
		case !slices.Equal(sorted(p.Trades), sorted(in.Trades)) && (p.State == "VERIFIED" || p.State == "PENDING"):
			err = apperrors.Conflict("PROFILE_LOCKED", "Trades change only through a new verification; withdraw the current credential first.")
		default:
			_, err = tx.Exec(ctx, `UPDATE artisan_profiles SET display_name=$2,trades=$3,regions=$4,skills=$5,availability=$6,callout_fee_minor=$7,fee_currency=$8,listed=$9,version=version+1,updated_at=now() WHERE account_id=$1`,
				account, in.DisplayName, in.Trades, in.Regions, in.Skills, in.Availability, in.CalloutFeeMinor, in.FeeCurrency, in.Listed)
		}
		if err != nil {
			return domainkit.Change{}, err
		}
		p, err = s.profile(ctx, tx, account)
		return domainkit.Change{Body: p, Audit: &audit.Event{Action: "artisan.profile_saved", TargetType: "account", TargetID: account, Changes: map[string]any{"trades": in.Trades, "listed": in.Listed}}}, err
	})
}

func sorted(v []string) []string {
	out := append([]string(nil), v...)
	slices.Sort(out)
	return out
}

type verificationInput struct {
	MediaID ids.ID `json:"media_id"`
}

// startVerification opens a PROFESSIONAL_CREDENTIAL case for the artisan's
// trade credential with its Media evidence, submits it and asks for
// processing.
func (s *svc) startVerification(w http.ResponseWriter, r *http.Request) {
	var in verificationInput
	var caseID ids.ID
	pre := func(ctx context.Context) error {
		if s.verify == nil {
			return apperrors.Unavailable("The Verification Service is not configured.")
		}
		if in.MediaID.ValidateV7() != nil {
			return apperrors.InvalidRequest("The trade credential document Media id is required.")
		}
		account := domainkit.ActorID(ctx)
		p, err := s.profile(ctx, s.rt.Pool, account)
		if err != nil {
			return err
		}
		if p.State == "PENDING" || p.State == "VERIFIED" {
			return apperrors.Conflict("VERIFICATION_IN_PROGRESS", "A verification is already pending or current.")
		}
		var created struct {
			Data struct {
				VerificationID ids.ID `json:"verification_id"`
			} `json:"data"`
		}
		key := "artisan-verify:" + account.String() + ":" + in.MediaID.String()
		if err = s.verify.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/verifications", IdempotencyKey: key, Body: map[string]any{
			"verification_type": "PROFESSIONAL_CREDENTIAL", "caller_reference": "artisan:" + account.String(),
			"subject":           map[string]any{"subject_type": "USER", "subject_domain": string(platform.DomainArtisan), "subject_id": account},
			"provider_metadata": map[string]string{"trades": strings.ToLower(strings.Join(p.Trades, ","))}}}, &created); err != nil {
			return httpx.ToAppError(err)
		}
		caseID = created.Data.VerificationID
		for _, step := range []struct {
			path string
			body any
		}{{"/evidence", map[string]any{"media_id": in.MediaID, "evidence_type": "PROFESSIONAL_LICENSE"}}, {"/submit", nil}, {"/process", nil}} {
			if err = s.verify.Do(ctx, httpx.Request{Method: http.MethodPost, Path: "/internal/v1/verifications/" + caseID.String() + step.path, IdempotencyKey: key + step.path, Body: step.body}, nil); err != nil {
				return httpx.ToAppError(err)
			}
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "profile.verification", &in, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		account := domainkit.ActorID(ctx)
		p, err := s.profile(ctx, tx, account)
		if err != nil {
			return domainkit.Change{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE artisan_profiles SET state='PENDING',verification_id=$2,verified_at=NULL,expires_at=NULL,version=version+1,updated_at=now() WHERE account_id=$1 AND version=$3`, account, caseID, p.Version); err != nil {
			return domainkit.Change{}, err
		}
		p, err = s.profile(ctx, tx, account)
		return domainkit.Change{Status: http.StatusAccepted, Body: p, Audit: &audit.Event{Action: "artisan.verification_submitted", TargetType: "account", TargetID: account, Metadata: map[string]any{"verification_id": caseID}}}, err
	})
}

// refreshVerification reads the authoritative case outcome back.
func (s *svc) refreshVerification(w http.ResponseWriter, r *http.Request) {
	var outcome struct {
		Status    string     `json:"status"`
		ExpiresAt *time.Time `json:"expires_at"`
		Subject   struct {
			Domain string `json:"subject_domain"`
			ID     ids.ID `json:"subject_id"`
		} `json:"subject"`
	}
	var p Profile
	pre := func(ctx context.Context) error {
		if s.verify == nil {
			return apperrors.Unavailable("The Verification Service is not configured.")
		}
		var err error
		if p, err = s.profile(ctx, s.rt.Pool, domainkit.ActorID(ctx)); err != nil {
			return err
		}
		if p.VerificationID == nil {
			return apperrors.Conflict("NO_VERIFICATION", "Start a verification first.")
		}
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if err = s.verify.Do(ctx, httpx.Request{Method: http.MethodGet, Path: "/internal/v1/verifications/" + p.VerificationID.String()}, &env); err != nil {
			return httpx.ToAppError(err)
		}
		if err = json.Unmarshal(env.Data, &outcome); err != nil {
			return err
		}
		if outcome.Subject.Domain != string(platform.DomainArtisan) || outcome.Subject.ID != p.AccountID {
			return apperrors.PermissionDenied("The verification case does not belong to this artisan.")
		}
		return nil
	}
	s.rt.CommandWithPre(w, r, "profile.verification_refresh", nil, pre, func(ctx context.Context, tx pgx.Tx) (domainkit.Change, error) {
		to := map[string]string{"VERIFIED": "VERIFIED", "REJECTED": "REJECTED", "EXPIRED": "EXPIRED"}[outcome.Status]
		if to == "" || to == p.State {
			return domainkit.Change{Body: map[string]any{"profile": p, "verification_status": outcome.Status}}, nil
		}
		if _, err := tx.Exec(ctx, `UPDATE artisan_profiles SET state=$2,verified_at=CASE WHEN $2='VERIFIED' THEN now() ELSE verified_at END,expires_at=$3,version=version+1,updated_at=now() WHERE account_id=$1 AND version=$4`, p.AccountID, to, outcome.ExpiresAt, p.Version); err != nil {
			return domainkit.Change{}, err
		}
		p, err := s.profile(ctx, tx, p.AccountID)
		if err != nil {
			return domainkit.Change{}, err
		}
		ev, err := s.rt.Event(ctx, "artisan.credential.updated.v1", "account", p.AccountID, map[string]any{"account_id": p.AccountID, "state": p.State, "verification_id": p.VerificationID, "expires_at": p.ExpiresAt})
		if err != nil {
			return domainkit.Change{}, err
		}
		return domainkit.Change{Body: map[string]any{"profile": p, "verification_status": outcome.Status}, Audit: &audit.Event{Action: "artisan.credential_updated", TargetType: "account", TargetID: p.AccountID, Changes: map[string]any{"state": p.State}}, Events: []events.Envelope{ev}}, nil
	})
}

// DirectoryEntry is one artisan as search shows it.
type DirectoryEntry struct {
	profileID       ids.ID
	AccountID       ids.ID   `json:"account_id"`
	DisplayName     string   `json:"display_name"`
	Trades          []string `json:"trades"`
	Regions         []string `json:"regions"`
	Skills          []string `json:"skills"`
	Availability    string   `json:"availability"`
	CalloutFeeMinor *int64   `json:"callout_fee_minor"`
	FeeCurrency     *string  `json:"fee_currency"`
	Verified        bool     `json:"verified"`
	// CompletedJobs counts completed work (verified relationships), and
	// ReworkJobs the rework requests among them; neither is a rating.
	CompletedJobs int64 `json:"completed_jobs"`
	ReworkJobs    int64 `json:"rework_jobs"`
}

// internalSearch returns verified, listed, active artisans (S11-03).
func (s *svc) internalSearch(w http.ResponseWriter, r *http.Request) {
	if _, err := domainkit.RequireCaller(r.Context(), platform.PropertyManagerService, platform.IndividualOwnerService, platform.BusinessOperationsService); err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items, err := s.searchArtisanDirectory(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func (s *svc) marketplaceArtisanSearch(w http.ResponseWriter, r *http.Request) {
	entries, err := s.searchArtisanDirectory(r)
	if err != nil {
		domainkit.Fail(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(entries))
	for _, e := range entries {
		items = append(items, map[string]any{
			"profile_id": e.profileID, "display_name": e.DisplayName, "trades": e.Trades,
			"regions": e.Regions, "skills": e.Skills, "availability": e.Availability,
			"callout_fee_minor": e.CalloutFeeMinor, "fee_currency": e.FeeCurrency,
		})
	}
	domainkit.Data(w, http.StatusOK, map[string]any{"items": items})
}

func (s *svc) searchArtisanDirectory(r *http.Request) ([]DirectoryEntry, error) {
	q := r.URL.Query()
	trade, region, skill, availability := q.Get("trade"), q.Get("region"), q.Get("skill"), q.Get("availability")
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	if trade != "" && !slices.Contains(Trades, trade) || region != "" && !regionRE.MatchString(region) || skill != "" && !skillRE.MatchString(skill) ||
		availability != "" && availability != "AVAILABLE" && availability != "LIMITED" {
		return nil, apperrors.InvalidRequest("trade (" + strings.Join(Trades, ", ") + "), region (ISO 3166), skill and availability (AVAILABLE, LIMITED) filters must be valid.")
	}
	country := ""
	if region != "" {
		country = region[:2]
	}
	rows, err := s.rt.Pool.Query(r.Context(), `SELECT p.id,p.account_id,p.display_name,p.trades,p.regions,p.skills,p.availability,p.callout_fee_minor,p.fee_currency,
		(SELECT count(*) FROM work_requests w WHERE w.artisan_account_id=p.account_id AND w.state='COMPLETED'),
		(SELECT count(*) FROM work_requests w WHERE w.artisan_account_id=p.account_id AND w.kind='REWORK')
		FROM artisan_profiles p JOIN domain_accounts d ON d.id=p.account_id
		WHERE p.listed AND p.state='VERIFIED' AND (p.expires_at IS NULL OR p.expires_at>now()) AND d.status='ACTIVE' AND p.availability<>'UNAVAILABLE'
		AND ($1='' OR $1=ANY(p.trades)) AND ($2='' OR $2=ANY(p.regions) OR $3=ANY(p.regions)) AND ($4='' OR $4=ANY(p.skills)) AND ($5='' OR p.availability=$5)
		ORDER BY p.account_id LIMIT $6`, trade, region, country, skill, availability, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []DirectoryEntry{}
	for rows.Next() {
		var e DirectoryEntry
		if err = rows.Scan(&e.profileID, &e.AccountID, &e.DisplayName, &e.Trades, &e.Regions, &e.Skills, &e.Availability, &e.CalloutFeeMinor, &e.FeeCurrency, &e.CompletedJobs, &e.ReworkJobs); err != nil {
			return nil, err
		}
		e.Verified = true
		items = append(items, e)
	}
	return items, rows.Err()
}

// expireCredentials marks lapsed credentials EXPIRED (sweep).
func (s *svc) expireCredentials(ctx context.Context) error {
	return database.WithTx(ctx, s.rt.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE artisan_profiles SET state='EXPIRED',version=version+1,updated_at=now()
 WHERE id IN (SELECT id FROM artisan_profiles WHERE state='VERIFIED' AND expires_at IS NOT NULL AND expires_at<=now()
 ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)
 RETURNING account_id,verification_id,expires_at`)
		if err != nil {
			return err
		}
		type expired struct {
			account, check ids.ID
			until          time.Time
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (expired, error) {
			var v expired
			err := row.Scan(&v.account, &v.check, &v.until)
			return v, err
		})
		if err != nil {
			return err
		}
		for _, v := range list {
			event, err := s.rt.Event(ctx, "artisan.credential.updated.v1", "account", v.account, map[string]any{
				"account_id": v.account, "state": "EXPIRED", "verification_id": v.check, "expires_at": v.until,
			})
			if err != nil {
				return err
			}
			if err = s.rt.Commit(ctx, tx, domainkit.Change{Audit: &audit.Event{Action: "artisan.credential_expired", TargetType: "account", TargetID: v.account}, Events: []events.Envelope{event}}); err != nil {
				return err
			}
		}
		return nil
	})
}
