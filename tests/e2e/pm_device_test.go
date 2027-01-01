//go:build pmdevice

package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Run only on a disposable Android emulator or iOS simulator. The app talks
// directly to the real API gateway. Only the test can read the captured message
// for its synthetic address. Never include a code in a command, log or image.
func TestPropertyManagerNativeJourney(t *testing.T) {
	device := os.Getenv("PM_TEST_EMULATOR")
	android := regexp.MustCompile("^emulator-[0-9]+$").MatchString(device)
	if !consolidatePropertyOperations() {
		t.Fatal("requires consolidated property operations")
	}
	if android {
		avd, err := exec.Command("adb", "-s", device, "emu", "avd", "name").Output()
		if err != nil || len(strings.Fields(string(avd))) == 0 || strings.Fields(string(avd))[0] != "ownesto_pm_test" {
			t.Fatal("requires the disposable PM emulator")
		}
	} else if runtime.GOOS != "darwin" || !regexp.MustCompile("^[A-Fa-f0-9-]{36}$").MatchString(device) {
		t.Fatal("requires a simulator UDID")
	}
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "native", []string{"property.view", "listing.manage", "listing.pause"})
	pm := func(method, path string, body any) response {
		return p.asUser(m.mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}
	template := dataMap(t, pm("POST", "/inspection-templates", map[string]any{"key": "NATIVE_VISIT", "name": "Site checks", "kind": "ROUTINE", "items": []map[string]any{
		{"key": "gate", "label": "Entrance gate", "type": "PASS_FAIL", "required": true},
		{"key": "light", "label": "Outdoor lighting", "type": "PASS_FAIL", "required": true},
	}}), 201)
	visit := dataMap(t, pm("POST", "/field-tasks", map[string]any{
		"mandate_source": "OWNER", "mandate_id": m.mandateID, "kind": "INSPECTION", "title": "Courtyard inspection",
		"template_version_id": template["version_id"], "assignee_id": dataMap(t, pm("GET", "/me", nil), 200)["id"],
	}), 201)
	// This session is independent of the app's later OTP login.
	writeGuide := func(revision int, lesson string) response {
		return pm("PUT", "/guide-progress", map[string]any{
			"version": 1, "revision": revision, "position": lesson, "status": "ACTIVE", "hints": true,
		})
	}
	dataMap(t, writeGuide(0, "portfolio"), 200)
	var visitScreen, blocked, issueScreen, movedGuide atomic.Bool
	var prior, previousRegistration atomic.Pointer[string]
	var signed, proof atomic.Bool
	email := "pm" + ids.New().String()[24:] + "@browser.cross"
	var read, screen, published atomic.Bool
	launched := make(chan struct{})
	var started atomic.Bool
	inbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/ready":
			if !started.CompareAndSwap(false, true) {
				w.WriteHeader(409)
				return
			}
			close(launched)
			w.WriteHeader(204)
		case "/advance-guide":
			if !signed.Load() || !movedGuide.CompareAndSwap(false, true) || writeGuide(1, "work").status != 200 {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "/pause-visit":
			if !visitScreen.Load() || !blocked.CompareAndSwap(false, true) {
				w.WriteHeader(409)
				return
			}
			path := "/field-tasks/" + idOf(visit)
			task := dataMap(t, pm("GET", path, nil), 200)
			result := pm("POST", path+"/block", map[string]any{"version": task["version"], "reason": "Owner requested a short pause"})
			if result.status != 200 {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "/registration-retry":
			old := p.lastCode(email)
			if read.Load() || !previousRegistration.CompareAndSwap(nil, &old) {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "/message":
			previous := previousRegistration.Load()
			if code := p.lastCode(email); code != "" && (previous == nil || code != *previous) && read.CompareAndSwap(false, true) {
				fmt.Fprint(w, code)
				return
			}
			w.WriteHeader(204)
		case "/begin":
			last := p.lastCode(m.mgrEmail)
			if !screen.Load() || !prior.CompareAndSwap(nil, &last) {
				w.WriteHeader(409)
				return
			}
			w.WriteHeader(204)
		case "/sign-in":
			if before := prior.Load(); before != nil {
				if code := p.lastCode(m.mgrEmail); code != "" && code != *before && signed.CompareAndSwap(false, true) {
					fmt.Fprint(w, code)
					return
				}
			}
			w.WriteHeader(204)
		case "/home", "/listing", "/field", "/practice", "/issue":
			name := "dashboard"
			ok := false
			if r.URL.Path == "/issue" {
				name = "issue"
				ok = blocked.Load() && issueScreen.CompareAndSwap(false, true)
			} else if r.URL.Path == "/practice" {
				name = "practice"
				ok = screen.Load() && published.CompareAndSwap(false, true)
			} else if r.URL.Path == "/field" {
				name = "field"
				ok = proof.Load() && visitScreen.CompareAndSwap(false, true)
			} else if r.URL.Path == "/listing" {
				name = "listing"
				ok = signed.Load() && proof.CompareAndSwap(false, true)
			} else {
				ok = read.Load() && screen.CompareAndSwap(false, true)
			}
			if !ok {
				w.WriteHeader(409)
				return
			}
			if dir := os.Getenv("PM_REVIEW_DIR"); dir != "" {
				if android {
					data, err := exec.Command("adb", "-s", device, "exec-out", "screencap", "-p").Output()
					if err != nil || len(data) < 5000 || os.WriteFile(filepath.Join(dir, "pm-android-"+name+".png"), data, 0600) != nil {
						w.WriteHeader(500)
						return
					}
				} else {
					shot, stop := context.WithTimeout(r.Context(), 45*time.Second)
					defer stop()
					if exec.CommandContext(shot, "xcrun", "simctl", "io", device, "screenshot", filepath.Join(dir, "pm-ios-"+name+".png")).Run() != nil {
						w.WriteHeader(500)
						return
					}
				}
			}
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	}))
	defer inbox.Close()
	for _, endpoint := range []string{p.gateway, inbox.URL, p.mediaOrigin} {
		target, err := url.Parse(endpoint)
		if err != nil || target.Hostname() != "127.0.0.1" || target.Port() == "" {
			t.Fatal("requires test loopback")
		}
		if android {
			port := "tcp:" + target.Port()
			if err := exec.Command("adb", "-s", device, "reverse", "--no-rebind", port, port).Run(); err != nil {
				t.Fatal(err)
			}
			defer exec.Command("adb", "-s", device, "reverse", "--remove", port).Run()
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, "flutter", "test", "--no-pub", "-r", "expanded", "-d", device,
		"--dart-define=PM_GATEWAY="+p.gateway, "--dart-define=TEST_INBOX="+inbox.URL,
		"--dart-define=TEST_PARTY="+m.ownerID.String(), "--dart-define=TEST_MANAGER="+m.mgrEmail, "--dart-define=TEST_PROPERTY="+m.propertyID.String(),
		"--dart-define=TEST_ADDRESS="+email, "--dart-define=TEST_PHONE="+testPhone(email),
		"integration_test/manager_test.dart")
	cmd.Dir = "../../apps/property-manager/mobile"
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	complete := make(chan error, 1)
	go func() { complete <- cmd.Wait() }()
	var startup <-chan time.Time
	if !android {
		timer := time.NewTimer(12 * time.Minute)
		defer timer.Stop()
		startup = timer.C
	}
	select {
	case <-startup:
		cancel()
		<-complete
		t.Fatal("iOS integration runner did not reach Dart startup within 12 minutes")
	case err := <-complete:
		t.Fatalf("Flutter exited before the native test signalled readiness: %v", err)
	case <-launched:
		t.Log("Native integration binding ready on the selected device")
	}
	if err := <-complete; err != nil {
		t.Fatal(err)
	}
	progress := dataMap(t, pm("GET", "/guide-progress?version=1", nil), 200)
	if !movedGuide.Load() || progress["status"] != "DEFERRED" || progress["position"] != "work" || fmt.Sprint(progress["revision"]) != "3" {
		t.Fatal("the concurrent guide update was lost or the device did not defer the reloaded lesson")
	}
	listing := dataMap(t, p.asUser(m.tok, "GET", "/api/v1/owner/listings/"+m.listingID.String(), nil, ""), 200)
	if !proof.Load() || listing["status"] != "PAUSED" || listing["property_id"] != m.propertyID.String() {
		t.Fatal("missing source confirmation for the selected listing")
	}
	check := dataMap(t, pm("GET", "/field-tasks/"+idOf(visit), nil), 200)
	if !visitScreen.Load() || !blocked.Load() || !issueScreen.Load() || check["state"] != "EVIDENCE_SUBMITTED" || check["mandate_id"] != m.mandateID {
		t.Fatal("missing submission from the selected property")
	}
	photos, ok := check["evidence"].([]any)
	if !ok || len(photos) != 1 {
		t.Fatal("expected exactly one photo after replaying the lost evidence receipt")
	}
	photo := photos[0].(map[string]any)
	if photo["kind"] != "PHOTO" || photo["media_id"] == nil || photo["captured_at"] == nil {
		t.Fatal("missing captured photo metadata")
	}
	inspection := check["inspection"].(map[string]any)
	answers := inspection["responses"].([]any)
	observed := map[string]bool{}
	for _, v := range answers {
		a := v.(map[string]any)
		if a["result"] == "PASS" {
			observed[a["item_key"].(string)] = true
		}
	}
	if len(answers) != 2 || !observed["gate"] || !observed["light"] || inspection["finished_at"] == nil {
		t.Fatal("expected one live and one synchronised observation")
	}
	if !screen.Load() || !published.Load() {
		t.Fatal("missing dashboard or published practice")
	}
}
