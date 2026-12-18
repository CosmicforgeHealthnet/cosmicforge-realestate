package integration

import (
	"io/fs"
	"net/http"
	"testing"
	"testing/fstest"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func TestProviderUpgradePreservesLegacyArtisanIdentity(t *testing.T) {
	legacy := fstest.MapFS{}
	for _, name := range []string{"00001_platform.sql", "00002_artisan_work.sql", "00003_owner_work.sql", "00004_artisan_profiles.sql"} {
		contents, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		legacy[name] = &fstest.MapFile{Data: contents}
	}
	k := domaintest.New(t, platform.ArtisanService, legacy, usecases.New)
	ctx := t.Context()
	const email = "legacy@artisan.test"
	account := k.Account(email)
	profile := ids.New()
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO artisan_profiles (account_id,id,display_name,trades,state,version)
		VALUES ($1,$2,'Legacy Provider',ARRAY['PLUMBING'],'UNVERIFIED',3)`, account, profile); err != nil {
		t.Fatal(err)
	}
	work, assignment, organisation, property, order := ids.New(), ids.New(), ids.New(), ids.New(), ids.New()
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO work_requests (id,business_assignment_id,organisation_id,property_id,work_order_id,artisan_account_id,kind,title,state,business_version,version)
		VALUES ($1,$2,$3,$4,$5,$6,'STANDARD','Legacy repair','COMPLETED',8,4)`, work, assignment, organisation, property, order, account); err != nil {
		t.Fatal(err)
	}
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO quote_requests (id,business_quote_id,organisation_id,property_id,work_order_id,artisan_account_id,title,state,amount_minor,currency,version)
		VALUES ($1,$2,$3,$4,$5,$6,'Legacy quote','ACCEPTED',20000,'NGN',6)`, ids.New(), ids.New(), organisation, property, order, account); err != nil {
		t.Fatal(err)
	}
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO warranties (id,work_request_id,artisan_account_id,reference,days,starts_at,expires_at,state)
		VALUES ($1,$2,$3,'legacy-warranty',30,now(),now()+interval '30 days','ACTIVE')`, ids.New(), work, account); err != nil {
		t.Fatal(err)
	}
	credentials := map[string]string{"email": email, "password": "correct horse battery"}
	login := k.Actor(ids.Nil, http.MethodPost, "/auth/login", "", credentials)
	if login.Status != http.StatusOK {
		t.Fatalf("legacy login failed with status %d", login.Status)
	}
	refresh, ok := login.Data()["refresh_token"].(string)
	if !ok || refresh == "" {
		t.Fatal("legacy refresh token missing")
	}

	const snapshot = `SELECT jsonb_build_array(to_jsonb(a)-'email_verified_at',to_jsonb(p),to_jsonb(s)-'provider_step_up_at',to_jsonb(rt),to_jsonb(w),to_jsonb(q),to_jsonb(wa))::text
		FROM domain_accounts a JOIN artisan_profiles p ON p.account_id=a.id
		JOIN auth_sessions s ON s.account_id=a.id JOIN auth_refresh_tokens rt ON rt.session_id=s.id
		JOIN work_requests w ON w.artisan_account_id=a.id JOIN quote_requests q ON q.artisan_account_id=a.id
		JOIN warranties wa ON wa.work_request_id=w.id WHERE a.id=$1`
	var before string
	if err := k.RT.Pool.QueryRow(ctx, snapshot, account).Scan(&before); err != nil {
		t.Fatal(err)
	}
	db, err := migrate.Open(k.RT.Cfg.DatabaseURL.Reveal())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for range 2 {
		if err := migrate.Up(ctx, db, migrations.FS); err != nil {
			t.Fatal(err)
		}
		var mapped ids.ID
		var state string
		if err := k.RT.Pool.QueryRow(ctx, `SELECT account_id,review_state FROM provider_legacy_accounts
			WHERE legacy_domain='artisan' AND legacy_id=$1`, account).Scan(&mapped, &state); err != nil {
			t.Fatal(err)
		}
		if mapped != account || state != "REVIEW_REQUIRED" {
			t.Fatal("legacy account was replaced or assigned a legal status without evidence")
		}
		var after string
		if err := k.RT.Pool.QueryRow(ctx, snapshot, account).Scan(&after); err != nil || after != before {
			t.Fatalf("migration changed legacy account, credentials or work history: %v", err)
		}
		if err := migrate.DownTo(ctx, db, migrations.FS, 4); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate.Up(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	t.Run("restore_and_replay", func(t *testing.T) { restoreProvider(t, k, account, snapshot, before) })
	r := k.Actor(ids.Nil, http.MethodPost, "/auth/refresh", "", map[string]string{"refresh_token": refresh})
	if r.Status != http.StatusOK || r.Data()["account_id"] != account.String() {
		t.Fatalf("legacy refresh failed after migration with status %d", r.Status)
	}
}
