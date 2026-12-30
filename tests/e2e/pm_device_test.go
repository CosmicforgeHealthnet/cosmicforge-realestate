//go:build pmdevice

package e2e

import (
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
	p := startCrossPlatformWithOwner(t, false)
	email := "pm" + ids.New().String()[24:] + "@browser.cross"
	var read, screen atomic.Bool
	inbox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		switch r.URL.Path {
		case "/message":
			if code := p.lastCode(email); code != "" && read.CompareAndSwap(false, true) {
				fmt.Fprint(w, code)
				return
			}
			w.WriteHeader(204)
		case "/home":
			if !read.Load() || !screen.CompareAndSwap(false, true) {
				w.WriteHeader(409)
				return
			}
			if dir := os.Getenv("PM_REVIEW_DIR"); dir != "" {
				if android {
					data, err := exec.Command("adb", "-s", device, "exec-out", "screencap", "-p").Output()
					if err != nil || len(data) < 5000 || os.WriteFile(filepath.Join(dir, "pm-android-dashboard.png"), data, 0600) != nil {
						w.WriteHeader(500)
						return
					}
				} else if exec.Command("xcrun", "simctl", "io", device, "screenshot", filepath.Join(dir, "pm-ios-dashboard.png")).Run() != nil {
					w.WriteHeader(500)
					return
				}
			}
			w.WriteHeader(200)
		default:
			w.WriteHeader(404)
		}
	}))
	defer inbox.Close()
	for _, endpoint := range []string{p.gateway, inbox.URL} {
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
	cmd := exec.Command("flutter", "test", "--no-pub", "-r", "expanded", "-d", device,
		"--dart-define=PM_GATEWAY="+p.gateway, "--dart-define=TEST_INBOX="+inbox.URL,
		"--dart-define=TEST_ADDRESS="+email, "--dart-define=TEST_PHONE="+testPhone(email),
		"integration_test/manager_test.dart")
	cmd.Dir = "../../apps/property-manager/mobile"
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if !screen.Load() {
		t.Fatal("missing authenticated dashboard")
	}
}
