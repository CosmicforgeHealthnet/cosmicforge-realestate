package domainkit_test

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// signIn opens one more session of an account that exists, from a device.
func (k *Kit) signIn(email, agent string) map[string]any {
	k.t.Helper()
	k.later()
	k.agent = agent
	status, c := k.auth("login", map[string]any{"email": email})
	k.want(status, 202, c)
	status, s := k.auth("otp/verify", map[string]any{"challenge_id": c["challenge_id"], "code": k.code(email)})
	return k.want(status, 200, s)
}

func (k *Kit) devices(session map[string]any) (int, []any) {
	k.t.Helper()
	k.session = ids.MustParse(session["session_id"].(string))
	status, out := k.call(ids.MustParse(session["account_id"].(string)), platform.DomainMarketplace, "GET", marketplace+"/auth/sessions", "", nil)
	data, _ := out["data"].(map[string]any)
	items, _ := data["items"].([]any)
	return status, items
}

func (k *Kit) signOutOf(session map[string]any, target any) int {
	k.t.Helper()
	k.session = ids.MustParse(session["session_id"].(string))
	status, _ := k.call(ids.MustParse(session["account_id"].(string)), platform.DomainMarketplace, "DELETE", marketplace+"/auth/sessions/"+target.(string), "", nil)
	return status
}

func TestSigningOutEndsOneDeviceOrAll(t *testing.T) {
	k := newAccounts(t)
	k.agent = "Ownesto/1.0 (Android)"
	phone := k.signUp("devices@x.test", "+2348077777701")
	stranger := k.signUp("stranger@x.test", "+2348077777702")
	tablet, laptop := k.signIn("devices@x.test", "Ownesto/1.0 (iPad)"), k.signIn("devices@x.test", "Mozilla/5.0 (Macintosh)")

	status, list := k.devices(laptop)
	if status != 200 || len(list) != 3 {
		t.Fatalf("devices %d %v", status, list)
	}
	if first := list[0].(map[string]any); first["id"] != laptop["session_id"] || first["current"] != true || first["user_agent"] != "Mozilla/5.0 (Macintosh)" {
		t.Fatalf("the own device does not come first: %v", first)
	}

	// Signing out here leaves the others signed in.
	if status, _ = k.as(laptop, "logout", nil); status != 204 {
		t.Fatal(status)
	}
	if status, _ = k.devices(laptop); status != 401 {
		t.Fatalf("a signed out device still reads: %d", status)
	}
	if status, _ = k.auth("refresh", map[string]any{"refresh_token": laptop["refresh_token"]}); status != 401 {
		t.Fatalf("a signed out device still refreshes: %d", status)
	}
	if status, list = k.devices(phone); status != 200 || len(list) != 2 {
		t.Fatalf("signing out on one device touched another: %d %v", status, list)
	}

	// A lost device is signed out from another, and never by somebody else.
	if got := k.signOutOf(stranger, tablet["session_id"]); got != 404 {
		t.Fatalf("a stranger ended a session: %d", got)
	}
	for range 2 {
		if got := k.signOutOf(phone, tablet["session_id"]); got != 204 {
			t.Fatal(got)
		}
	}
	if got := k.signOutOf(phone, "nonsense"); got != 400 {
		t.Fatal(got)
	}
	if status, _ = k.devices(tablet); status != 401 {
		t.Fatalf("the lost device still reads: %d", status)
	}

	again := k.signIn("devices@x.test", "Ownesto/1.0 (iPad)")
	if status, _ = k.as(phone, "logout-all", nil); status != 204 {
		t.Fatal(status)
	}
	for _, s := range []map[string]any{phone, again} {
		if status, _ = k.devices(s); status != 401 {
			t.Fatalf("a device survived signing out everywhere: %d", status)
		}
	}
	if status, _ = k.devices(stranger); status != 200 {
		t.Fatalf("somebody else was signed out: %d", status)
	}
	var trail int
	if err := k.RT.Pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_events WHERE action IN ('account.session_ended','account.all_sessions_ended')`).Scan(&trail); err != nil || trail != 3 {
		t.Fatalf("audit %d %v", trail, err)
	}
}

func TestANewDeviceIsAnnounced(t *testing.T) {
	k := newAccounts(t)
	k.agent = "Ownesto/1.4.2 (Android 15)"
	k.signUp("alerts@x.test", "+2348077777703")
	alerts := func() (n int) {
		k.RT.Accounts.Drain()
		for _, m := range k.mail("alerts@x.test") {
			if m.Template == "account.security_alert" {
				n++
			}
		}
		return n
	}
	if alerts() != 0 {
		t.Fatal("the first sign-in is not news")
	}
	k.signIn("alerts@x.test", "Ownesto/1.5 (Android 16)")
	if alerts() != 0 {
		t.Fatal("an update of the app is not a new device")
	}
	k.signIn("alerts@x.test", "curl/8.9")
	if alerts() != 1 {
		t.Fatalf("%d alerts for a new device", alerts())
	}
	k.signIn("alerts@x.test", "curl/8.9")
	if alerts() != 1 {
		t.Fatal("a known device was announced again")
	}
}
