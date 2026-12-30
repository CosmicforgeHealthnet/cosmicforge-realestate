package e2e

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// Run only on a disposable PM emulator with a debug APK configured to use
// http://127.0.0.1:45872. All accounts and messages belong to the test stack.
func TestPropertyManagerAndroidRealProcess(t *testing.T) {
	serial, apk := os.Getenv("PM_TEST_EMULATOR"), os.Getenv("PM_TEST_APK")
	if serial == "" || apk == "" || !consolidatePropertyOperations() {
		t.Skip("requires dedicated PM emulator and APK")
	}
	if !regexp.MustCompile("^emulator-[0-9]+$").MatchString(serial) {
		t.Fatal("requires an emulator")
	}
	const pkg = "com.ownesto.property_manager"
	adb := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("adb", append([]string{"-s", serial}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("adb %s: %v", args[0], err)
		}
		return out
	}
	if avd := strings.Fields(string(adb("emu", "avd", "name"))); len(avd) == 0 || avd[0] != "ownesto_pm_test" {
		t.Fatal("select the disposable ownesto_pm_test AVD")
	}
	p := startCrossPlatformWithOwner(t, false)
	target, err := url.Parse(p.gateway)
	if err != nil || target.Hostname() != "127.0.0.1" || target.Port() == "" {
		t.Fatal("expected a disposable loopback gateway")
	}
	const port = "tcp:45872"
	adb("reverse", "--no-rebind", port, "tcp:"+target.Port())
	defer adb("reverse", "--remove", port)
	adb("install", "-r", apk)
	adb("shell", "pm", "clear", pkg)
	start := func() { adb("shell", "am", "start", "-W", "-n", pkg+"/.MainActivity") }
	start()
	defer adb("shell", "am", "force-stop", pkg)
	digit := regexp.MustCompile("[0-9]+")
	find := func(label string, field int, click bool) {
		t.Helper()
		tries := 0
		eventually(t, 50*time.Second, "PM Android "+label, func() bool {
			tries++
			if tries%3 == 0 && (label == "Sign out" || label == "Send code" || label == "My performance" || label == "Inspection completion") {
				adb("shell", "input", "swipe", "420", "1200", "420", "450", "340")
			}
			raw, err := exec.Command("adb", "-s", serial, "exec-out", "uiautomator", "dump", "/dev/tty").Output()
			if err != nil {
				return false
			}
			dec := xml.NewDecoder(bytes.NewReader(raw))
			inputs := 0
			for {
				tok, err := dec.Token()
				if err != nil {
					return false
				}
				node, ok := tok.(xml.StartElement)
				if !ok || node.Name.Local != "node" {
					continue
				}
				attrs := map[string]string{}
				for _, a := range node.Attr {
					attrs[a.Name.Local] = a.Value
				}
				if attrs["package"] != pkg {
					continue
				}
				if field > 0 {
					if attrs["class"] != "android.widget.EditText" {
						continue
					}
					inputs++
					if inputs != field {
						continue
					}
				} else if !strings.Contains(attrs["content-desc"], label) && attrs["text"] != label {
					continue
				}
				if !click {
					return true
				}
				nums := digit.FindAllString(attrs["bounds"], -1)
				if len(nums) != 4 {
					return false
				}
				xy := [4]int{}
				for i, n := range nums {
					xy[i], _ = strconv.Atoi(n)
				}
				adb("shell", "input", "tap", strconv.Itoa((xy[0]+xy[2])/2), strconv.Itoa((xy[1]+xy[3])/2))
				return true
			}
		})
	}
	enter := func(label string, index int, value string) {
		t.Helper()
		find(label, index, true)
		time.Sleep(650 * time.Millisecond)
		// Keep the synthetic code out of host process arguments, logs and screenshots.
		cmd := exec.Command("adb", "-s", serial, "shell")
		cmd.Stdin = strings.NewReader("input text " + value + "\nexit\n")
		if err := cmd.Run(); err != nil {
			t.Fatal("text entry failed")
		}
		time.Sleep(450 * time.Millisecond)
		adb("shell", "input", "keyevent", "KEYCODE_BACK")
	}
	email := "pm" + ids.New().String()[24:] + "@browser.cross"
	find("Create a manager account", 0, true)
	enter("manager name", 1, "Nora")
	enter("registration phone", 2, testPhone(email))
	enter("registration email", 3, email)
	find("Send code", 0, true)
	find("Check your messages", 0, false)
	code := p.capturedCode(email)
	if !regexp.MustCompile("^[0-9]{6}$").MatchString(code) {
		t.Fatal("missing challenge")
	}
	enter("confirmation code", 1, code)
	find("Verify code", 0, true)
	find("Today, Nora", 0, false)
	find("Get to know your workspace", 0, false)
	capture := func(name string) {
		dir := os.Getenv("PM_REVIEW_DIR")
		if dir == "" {
			return
		}
		png := adb("exec-out", "screencap", "-p")
		if !bytes.HasPrefix(png, []byte("\x89PNG")) {
			t.Fatal("could not capture home")
		}
		if err := os.WriteFile(filepath.Join(dir, "pm-android-"+name+".png"), png, 0600); err != nil {
			t.Fatal(err)
		}
	}
	capture("guide")
	find("Next", 0, true)
	find("Review sign-in details", 0, false)
	find("Check progress", 0, true)
	find("Confirmed from your records", 0, false)
	capture("progress")
	find("Remind me later", 0, true)
	find("Personal settings", 0, false)
	adb("shell", "am", "force-stop", pkg)
	start()
	find("Today, Nora", 0, false)
	find("Mandates", 0, false)
	capture("home")
	find("My performance", 0, true)
	find("Inspection completion", 0, false)
	capture("performance")
	find("Portfolio", 0, true)
	find("Appointments and agreements", 0, false)
	find("Work", 0, true)
	find("Show tasks", 0, false)
	capture("work")
	find("More", 0, true)
	find("Sign out", 0, true)
	find("Welcome back", 0, false)
	adb("shell", "am", "force-stop", pkg)
	start()
	find("Welcome back", 0, false)
	fmt.Println("Android PM registration, session restoration and logout verified")
}
