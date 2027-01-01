package e2e

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// Two independent web replicas resume the same browser session after actual
// access expiry. Both must restore the manager, but only one may rotate.
func TestPropertyManagerRotationBrowserRealProcess(t *testing.T) {
	if os.Getenv("CF_E2E_PM_BROWSER") != "1" || !consolidatePropertyOperations() {
		t.Skip("requires built PM web, local Chromium and consolidated process fixture")
	}
	if only := os.Getenv("CF_E2E_PM_SUITE"); only != "" && only != "rotation-browser.mjs" {
		t.Skip("different browser scenario")
	}
	p := startOwnerPlatformWith(t, map[string]string{"USER_ACCESS_TOKEN_TTL": "45s"}, true, true)
	web := filepath.Join("..", "..", "apps", "property-manager", "web")
	schema, err := os.ReadFile(filepath.Join(web, "sessions.sql"))
	if err != nil {
		t.Fatal(err)
	}
	db := testkit.NewDatabase(t, nil, string(schema))
	dsn, err := url.Parse(db.URL)
	if err != nil || dsn.Hostname() != "127.0.0.1" && dsn.Hostname() != "localhost" && dsn.Hostname() != "::1" {
		t.Fatal("session fixture requires local PostgreSQL")
	}
	dsn.RawQuery = ""
	var key [32]byte
	if _, err = rand.Read(key[:]); err != nil {
		t.Fatal(err)
	}
	start := func() (string, context.Context) {
		addr := freeAddr(t)
		origin := "http://" + addr
		ctx := startPMBrowser(t, addr, origin, web, p.gateway, "PM_SESSION_DATABASE_URL="+dsn.String(), "PM_SESSION_KEY="+hex.EncodeToString(key[:]))
		return origin, ctx
	}
	first, ctx := start()
	second, _ := start()
	email := "rotate-" + ids.New().String() + "@browser.cross"
	delivery := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || !strings.HasPrefix(r.Host, "127.0.0.1:") || r.URL.Path != "/otp" || r.Header.Get("Origin") != "" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprint(w, p.lastCode(email))
	}))
	defer delivery.Close()
	cmd := exec.CommandContext(ctx, "node", "rotation-browser.mjs")
	cmd.Dir = web
	cmd.Env = append(os.Environ(), "PM_TEST_ORIGIN="+first, "PM_TEST_SECOND="+second, "PM_TEST_OTP="+delivery.URL, "PM_TEST_EMAIL="+email, "PM_TEST_PHONE="+testPhone(email))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("rotation browser: %v\n%s", err, out)
	}
	var sessions, refresh, rotated, revoked, stored int
	if err = p.pmDB.Pool.QueryRow(ctx, `SELECT count(DISTINCT s.id),count(t.id),count(t.replaced_by), count(DISTINCT s.id) FILTER(WHERE s.revoked_at IS NOT NULL)
 FROM auth_sessions s JOIN auth_refresh_tokens t ON s.id=t.session_id`).Scan(&sessions, &refresh, &rotated, &revoked); err != nil {
		t.Fatal(err)
	}
	if err = db.Pool.QueryRow(ctx, `SELECT count(*) FROM pm_browser_sessions`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if sessions != 1 || refresh != 2 || rotated != 1 || revoked != 1 || stored != 0 {
		t.Fatalf("sessions=%d refresh rows=%d rotations=%d revoked=%d retained=%d", sessions, refresh, rotated, revoked, stored)
	}
	t.Logf("P038 rotated once across both replicas. Browser responses %s", out)
}
