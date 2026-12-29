package e2e

import (
	"bytes"
	"encoding/xml"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func TestOwnestoAndroidSignInRealProcess(t *testing.T) {
	apk := os.Getenv("OWNESTO_ANDROID_TEST_APK")
	serial := os.Getenv("OWNESTO_ANDROID_TEST_SERIAL")
	if apk == "" || serial == "" || !consolidatePropertyOperations() {
		t.Skip("requires a disposable emulator and configured Ownesto debug APK")
	}
	if !strings.HasPrefix(serial, "emulator-") {
		t.Fatal("the signed gateway test is restricted to a dedicated emulator")
	}
	adb := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("adb", append([]string{"-s", serial}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("ADB %s operation failed: %v", args[0], err)
		}
		return out
	}
	p := startCrossPlatform(t)
	email := "ownesto-android-" + ids.New().String() + "@browser.cross"
	user := p.personAt(email, "Ownesto Android Test")
	previous := p.lastCode(email)
	gateway, err := url.Parse(p.gateway)
	if err != nil {
		t.Fatal(err)
	}
	const clientPort = "tcp:38091"
	const uiDump = "/sdcard/ownesto-acceptance-ui.xml"
	adb("reverse", clientPort, "tcp:"+gateway.Port())
	t.Cleanup(func() {
		adb("reverse", "--remove", clientPort)
		adb("shell", "rm", "-f", uiDump)
	})
	adb("install", "-r", apk)
	const pkg = "com.cosmicforge.property_operations"
	const activity = pkg + "/.MainActivity"
	adb("shell", "am", "force-stop", pkg)
	adb("shell", "am", "start", "-W", "-n", activity)

	type node struct {
		Description string
		Text        string
		Class       string
		Package     string
		Bounds      string
	}
	find := func(description string, edit bool) node {
		t.Helper()
		var result node
		eventually(t, 22*time.Second, "Android Ownesto control "+description, func() bool {
			adb("shell", "uiautomator", "dump", uiDump)
			decoder := xml.NewDecoder(bytes.NewReader(adb("shell", "cat", uiDump)))
			for {
				token, err := decoder.Token()
				if err != nil {
					return false
				}
				element, ok := token.(xml.StartElement)
				if !ok || element.Name.Local != "node" {
					continue
				}
				var candidate node
				for _, attr := range element.Attr {
					switch attr.Name.Local {
					case "content-desc":
						candidate.Description = attr.Value
					case "text":
						candidate.Text = attr.Value
					case "class":
						candidate.Class = attr.Value
					case "package":
						candidate.Package = attr.Value
					case "bounds":
						candidate.Bounds = attr.Value
					}
				}
				if candidate.Package == pkg && (edit && candidate.Class == "android.widget.EditText" ||
					!edit && (candidate.Description == description || candidate.Text == description)) {
					result = candidate
					return true
				}
			}
		})
		return result
	}
	digits := regexp.MustCompile(`\d+`)
	tap := func(n node) {
		t.Helper()
		coords := digits.FindAllString(n.Bounds, -1)
		if len(coords) != 4 {
			t.Fatal("unexpected Android control bounds")
		}
		var number [4]int
		for i, value := range coords {
			number[i], _ = strconv.Atoi(value)
		}
		adb("shell", "input", "tap", strconv.Itoa((number[0]+number[2])/2), strconv.Itoa((number[1]+number[3])/2))
	}
	fill := func(label, text string) {
		t.Helper()
		tap(find(label, true))
		adb("shell", "input", "text", strings.ReplaceAll(text, " ", "%s"))
		adb("shell", "input", "keyevent", "KEYCODE_BACK")
	}
	find("Sign in to Ownesto", false)
	fill("account identifier", email)
	tap(find("Send sign-in code", false))
	find("Verify code", false)
	fill("email OTP", p.freshCode(email, previous))
	tap(find("Verify code", false))
	find("Verify security code", false)
	fill("authenticator code", user.code(t))
	tap(find("Verify security code", false))
	find("Your workspaces", false)

	adb("shell", "am", "force-stop", pkg)
	adb("shell", "am", "start", "-W", "-n", activity)
	find("Your workspaces", false)
	tap(find("Create a company", false))
	fill("company name", "Ownesto Android Test Company")
	tap(find("Create company", false))
	find("Company created. Check its verification status below.", false)
	tap(find("Sign out", false))
	find("Sign in to Ownesto", false)
	t.Log("Android emulator passwordless sign-in, session restoration, company creation and sign-out passed through the signed gateway")
}
