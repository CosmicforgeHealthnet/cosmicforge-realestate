package integration

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/fstest"

	ledger "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/legacy"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/internal/usecases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit/domaintest"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func artisanV4(t *testing.T) fstest.MapFS {
	t.Helper()
	legacy := fstest.MapFS{}
	for _, name := range []string{"00001_platform.sql", "00002_artisan_work.sql", "00003_owner_work.sql", "00004_artisan_profiles.sql"} {
		contents, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		legacy[name] = &fstest.MapFile{Data: contents}
	}
	return legacy
}

func TestProviderUpgradePreservesLegacyArtisanIdentity(t *testing.T) {
	k := domaintest.New(t, platform.ArtisanService, artisanV4(t), usecases.New)
	ctx := t.Context()
	const email = "legacy@artisan.test"
	account := ids.New()
	if _, err := k.RT.Pool.Exec(ctx, `INSERT INTO domain_accounts (id,email,password_hash,display_name,roles)
		VALUES ($1,$2,'$argon2id$legacy','Legacy Provider',ARRAY['ARTISAN'])`, account, email); err != nil {
		t.Fatal(err)
	}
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
	// The session was opened before the upgrade and must survive it.
	recorder := httptest.NewRecorder()
	k.RT.Accounts.StartVerifiedSession(recorder, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil), account)
	login := domaintest.Response{Status: recorder.Code, Raw: recorder.Body.Bytes()}
	if err := json.Unmarshal(login.Raw, &login.Body); err != nil || login.Status != http.StatusOK {
		t.Fatalf("legacy session %d %v", login.Status, err)
	}
	refresh, ok := login.Data()["refresh_token"].(string)
	if !ok || refresh == "" {
		t.Fatal("legacy refresh token missing")
	}

	const snapshot = `SELECT jsonb_build_array(to_jsonb(a)-ARRAY['email_verified_at','password_hash','phone','phone_verified_at','held_status'],to_jsonb(p),to_jsonb(s)-'provider_step_up_at',to_jsonb(rt),to_jsonb(w),to_jsonb(q),to_jsonb(wa))::text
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
		verified, e := ledger.Verify(ctx, k.RT.Pool)
		if e != nil || verified.Pages != 1 || verified.Accounts != 1 || verified.Matched != 1 || len(verified.SHA256) != 64 {
			t.Fatalf("legacy manifest: %v %v", verified, e)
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
		var held bool
		if err := k.RT.Pool.QueryRow(ctx, `SELECT held_status IS NOT NULL FROM domain_accounts WHERE id=$1`, account).Scan(&held); err != nil || held {
			t.Fatalf("the upgrade put a legacy account on hold: %v %v", held, err)
		}
		if err := migrate.DownTo(ctx, db, migrations.FS, 4); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate.Up(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	t.Run("restore_and_replay", func(t *testing.T) { restoreProvider(t, k, account, snapshot, before, login) })
	later := k.Account("post-upgrade@artisan.test")
	report, e := ledger.Verify(ctx, k.RT.Pool)
	if e != nil || report.Accounts != 1 {
		t.Fatalf("new account changed legacy population: %v", e)
	}
	if _, e = k.RT.Pool.Exec(ctx, "INSERT INTO provider_legacy_accounts(legacy_domain,legacy_id,account_id,review_state) VALUES('artisan',$1,$1,'REVIEW_REQUIRED')", later); e != nil {
		t.Fatal(e)
	}
	if _, e = ledger.Verify(ctx, k.RT.Pool); e != ledger.ErrMappingDrift {
		t.Fatalf("unverified account changed legacy mapping undetected: %v", e)
	}
	r := k.Actor(ids.Nil, http.MethodPost, "/auth/refresh", "", map[string]string{"refresh_token": refresh})
	if r.Status != http.StatusOK || r.Data()["account_id"] != account.String() {
		t.Fatalf("legacy refresh failed after migration with status %d", r.Status)
	}
}

func TestLegacyManifestBoundaries(t *testing.T) {
	for _, n := range []int{0, 1001} {
		t.Run(strconv.Itoa(n), func(t *testing.T) {
			k := domaintest.New(t, platform.ArtisanService, artisanV4(t), usecases.New)
			ctx := t.Context()
			db, err := migrate.Open(k.RT.Cfg.DatabaseURL.Reveal())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			_, err = k.RT.Pool.Exec(ctx, `INSERT INTO domain_accounts (id,email,password_hash,display_name)
   SELECT ('00000000-0000-7000-8000-' || lpad(i::text,12,'0'))::uuid, 'legacy-'||i::text||'@provider.test','disabled','Legacy' FROM generate_series(1,$1::integer) AS i`, n)
			if err != nil {
				t.Fatal(err)
			}
			if err = migrate.Up(ctx, db, migrations.FS); err != nil {
				t.Fatal(err)
			}
			r, err := ledger.Verify(ctx, k.RT.Pool)
			if err != nil || r.Pages != int64((n+999)/1000) || r.Accounts != int64(n) || r.Matched != int64(n) || len(r.SHA256) != 64 {
				t.Fatalf("manifest for %d: %+v %v", n, r, err)
			}
			if n == 0 {
				return
			}
			if _, err = k.RT.Pool.Exec(ctx, "DELETE FROM provider_legacy_identity_manifest WHERE page=1"); err == nil {
				t.Fatal("manifest deletion succeeded")
			}
			if _, err = k.RT.Pool.Exec(ctx, "DELETE FROM provider_legacy_accounts WHERE legacy_id=(SELECT legacy_id FROM provider_legacy_accounts ORDER BY legacy_id DESC LIMIT 1)"); err != nil {
				t.Fatal(err)
			}
			if _, err = ledger.Verify(ctx, k.RT.Pool); err != ledger.ErrMappingDrift {
				t.Fatalf("missing second page: %v", err)
			}
		})
	}
}
