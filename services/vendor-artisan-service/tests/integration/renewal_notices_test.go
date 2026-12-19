package integration

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/catalogue"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestProviderRenewalReminders(t *testing.T) {
	ctx := t.Context()
	var calls atomic.Int32
	notify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Key       string            `json:"template_key"`
			Caller    string            `json:"caller_reference"`
			Variables map[string]string `json:"variables"`
			Recipient struct {
				ID string `json:"recipient_id"`
			} `json:"recipient"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || r.Header.Get("Authorization") == "" ||
			in.Key != "artisan.provider_renewal" || len(in.Variables) != 0 || in.Caller == "" ||
			r.Header.Get("Idempotency-Key") != in.Caller || in.Recipient.ID == "" || !strings.HasSuffix(in.Caller, ":"+in.Recipient.ID) {
			t.Error("unsafe or unsigned renewal request")
		}
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer notify.Close()
	t.Setenv("NOTIFICATION_SERVICE_URL", notify.URL)
	k := domaintest.New(t, platform.ArtisanService, migrations.FS, func(rt *domainkit.Runtime) domainkit.App { rt.Cfg.Loader = config.New(); return usecases.New(rt) })
	seed, err := catalogue.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = seed.Apply(ctx, k.RT.Pool); err != nil {
		t.Fatal(err)
	}
	owner, ws, _, _, _ := seedRentalProduct(t, k, map[string]map[string]any{})
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, e := k.RT.Pool.Exec(ctx, sql, args...); e != nil {
			t.Fatal(e)
		}
	}
	sweep := func() {
		t.Helper()
		if e := k.App.Sweep(ctx); e != nil {
			t.Fatal(e)
		}
	}
	assert := func(sql string, args ...any) {
		t.Helper()
		var ok bool
		if e := k.RT.Pool.QueryRow(ctx, sql, args...).Scan(&ok); e != nil || !ok {
			t.Fatalf("renewal assertion %s: %v", sql, e)
		}
	}
	policy := ids.New()
	exec(`INSERT INTO provider_cover_versions(id,workspace_id,role,category_case_id,subject_type,subject_id,created_by,kind,starts_at,ends_at,terms,evidence,reference,verification_id)
 SELECT $1,workspace_id,role,category_case_id,'USER',$2,$2,'PRODUCT',now()-interval '1 day',now()+interval '20 days','{}',$3,'cover:renewal',$4
 FROM provider_category_grants WHERE workspace_id=$5`, policy, owner, ids.New(), ids.New(), ws)
	exec(`INSERT INTO provider_cover_checks(policy_id,status,valid_until,next_check) VALUES($1,'VERIFIED',now()+interval '10 days',now()+interval '1 hour')`, policy)
	sweep()
	assert("SELECT count(*)=0 FROM provider_activity_notices WHERE renewal_id IS NOT NULL")
	exec("UPDATE provider_cover_checks SET valid_until=now()+interval '1 day'")
	exec("UPDATE provider_eligibility_reviews SET expires_at=now()+interval '6 days'")
	sweep()
	sweep()
	assert(`SELECT count(*)=2 AND count(DISTINCT renewal_kind)=2 AND bool_and(recipient_id=$1 AND workspace_id=$2 AND category='ACCOUNT' AND state='PENDING')
  AND count(*) FILTER (WHERE renewal_kind='INSURANCE' AND renewal_id=$3)=1 FROM provider_activity_notices WHERE renewal_id IS NOT NULL`, owner, ws, policy)
	if calls.Load() != 2 {
		t.Fatal("expected one initial command per proof", calls.Load())
	}
	// A renewal and an adverse policy decision arrive during a Notification outage.
	exec("UPDATE provider_eligibility_reviews SET expires_at=now()+interval '60 days'")
	exec("UPDATE provider_cover_checks SET status='REVOKED'")
	exec("UPDATE provider_activity_notices SET next_attempt=now() WHERE renewal_id IS NOT NULL")
	sweep()
	assert("SELECT count(*)=2 AND bool_and(state='INACTIVE') FROM provider_activity_notices WHERE renewal_id IS NOT NULL")
	if calls.Load() != 2 {
		t.Fatal("obsolete reminders retried")
	}
	// A new effective deadline is a new reminder. Paused and closed scopes cannot receive it.
	exec("UPDATE provider_category_grants SET state='PAUSED'")
	exec("UPDATE provider_eligibility_reviews SET expires_at=now()+interval '2 days'")
	sweep()
	assert("SELECT count(*)=2 FROM provider_activity_notices WHERE renewal_id IS NOT NULL")
	exec("UPDATE provider_category_grants SET state='ACTIVE'")
	sweep()
	assert("SELECT count(*)=3 AND count(*) FILTER (WHERE state='PENDING')=1 FROM provider_activity_notices WHERE renewal_id IS NOT NULL")
	exec("UPDATE provider_workspaces SET closed_at=now() WHERE id=$1", ws)
	exec("UPDATE provider_activity_notices SET next_attempt=now() WHERE renewal_id IS NOT NULL AND state='PENDING'")
	sweep()
	assert("SELECT count(*)=3 AND bool_and(state='INACTIVE') FROM provider_activity_notices WHERE renewal_id IS NOT NULL")
	if calls.Load() != 3 {
		t.Fatal("closed workspace retry or missing new deadline", calls.Load())
	}

	// A worker's personal policy never goes to the owner, even on retry.
	seedRentalOperator(t, k, ids.New(), time.Now().UTC().Add(10*24*time.Hour), map[string]map[string]any{})
	personal := ids.New()
	exec(`INSERT INTO provider_cover_versions(id,workspace_id,role,category_case_id,membership_id,subject_type,subject_id,created_by,kind,starts_at,ends_at,terms,evidence,reference,verification_id)
 SELECT $1,s.workspace_id,g.role,g.category_case_id,s.id,'USER',s.account_id,s.account_id,'EMPLOYEE',now()-interval '1 day',now()+interval '3 days','{}',$2,'cover:employee',$3
 FROM provider_staff s JOIN provider_category_grants g ON g.workspace_id=s.workspace_id WHERE s.state='ACTIVE'`, personal, ids.New(), ids.New())
	exec(`INSERT INTO provider_cover_checks(policy_id,status,valid_until,next_check) VALUES($1,'VERIFIED',now()+interval '2 days',now()+interval '1 hour')`, personal)
	sweep()
	assert(`SELECT count(*)=1 AND bool_and(n.recipient_id=s.account_id AND n.state='PENDING')
    FROM provider_activity_notices n JOIN provider_staff s USING(workspace_id) WHERE n.renewal_id=$1`, personal)
	exec("UPDATE provider_staff SET state='REVOKED',ended_at=now(),version=version+1")
	exec("UPDATE provider_activity_notices SET next_attempt=now() WHERE renewal_id=$1", personal)
	sweep()
	assert("SELECT count(*)=1 AND bool_and(state='INACTIVE') FROM provider_activity_notices WHERE renewal_id=$1", personal)
	if calls.Load() != 4 {
		t.Fatal("personal cover reminder did not follow staff authority", calls.Load())
	}
}
