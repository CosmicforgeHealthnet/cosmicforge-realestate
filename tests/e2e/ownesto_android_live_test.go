package e2e

import (
	"bytes"
	"encoding/base32"
	"encoding/xml"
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
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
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
	email := "android" + ids.New().String()[24:] + "@browser.cross"
	user := &bizUser{email: email}
	storage, err := url.Parse(p.apiEnv[platform.MediaDocumentService]["STORAGE_ENDPOINT"])
	if err != nil || storage.Hostname() != "127.0.0.1" || storage.Port() == "" {
		t.Fatal("missing loopback object storage")
	}
	port := "tcp:" + storage.Port()
	adb("reverse", port, port)
	t.Cleanup(func() { adb("reverse", "--remove", port) })
	gateway, err := url.Parse(p.gateway)
	if err != nil {
		t.Fatal(err)
	}
	const clientPort = "tcp:38091"
	adb("reverse", clientPort, "tcp:"+gateway.Port())
	t.Cleanup(func() {
		adb("reverse", "--remove", clientPort)
	})
	adb("install", "-r", apk)
	const pkg = "com.cosmicforge.property_operations"
	const activity = pkg + "/.MainActivity"
	adb("shell", "pm", "clear", pkg)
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
		attempts := 0
		eventually(t, 35*time.Second, "Android Ownesto control "+description, func() bool {
			attempts++
			if attempts == 3 && (description == "Submit evidence for review" || description == "Check file status" || description == "Attach ownership documents" || description == "Save property draft" || description == "Save listing draft" || description == "I’ve saved my codes" || description == "Confirm recent sign-in" || description == "Account verification history" || description == "Open verification case" || description == "Check certificate status" || description == "Submit company for review" || description == "My authority" || description == "Company structure" || description == "Add region" || description == "Save region") {
				adb("shell", "input", "swipe", "500", "1450", "500", "500", "350")
			}
			// Stream directly into this process. Never put recovery material on shared storage.
			raw, err := exec.Command("adb", "-s", serial, "exec-out", "uiautomator", "dump", "/dev/tty").Output()
			if err != nil {
				return false
			}
			index := 0
			decoder := xml.NewDecoder(bytes.NewReader(raw))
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
				if (description == "ownesto-proof.pdf" || description == "ownesto-title.pdf") && strings.HasSuffix(candidate.Package, "documentsui") && candidate.Text == description {
					result = candidate
					return true
				}
				if candidate.Package != pkg {
					continue
				}
				if description == "setup key" {
					if regexp.MustCompile(`^[A-Z2-7]{20,128}$`).MatchString(candidate.Text) {
						result = candidate
						return true
					}
					if regexp.MustCompile(`^[A-Z2-7]{20,128}$`).MatchString(candidate.Description) {
						candidate.Text = candidate.Description
						result = candidate
						return true
					}
				}

				if description == "active staff role" && strings.Contains(candidate.Description, "Active · Version ") {
					result = candidate
					return true
				}
				input := candidate.Class == "android.widget.EditText"
				if input {
					index++
				}
				field := map[string]int{"field:Email address": 2, "field:Phone number": 3, "type": 2, "street": 3, "city": 4, "region": 5, "recovery contact": 2, "company registration": 2, "company country": 3, "listing copy": 2}[description]
				if edit && input && (field == 0 || index == field) ||
					!edit && (strings.Contains("\n"+candidate.Description+"\n", "\n"+description+"\n") || candidate.Text == description) {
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
		field := find(label, true)
		tap(field)
		// Wait for Android's input connection before injecting the synthetic
		// address. A lost first character still forms a valid but different address.
		if text == email || text == "new-"+email {
			time.Sleep(400 * time.Millisecond)
		}
		adb("shell", "input", "text", strings.ReplaceAll(text, " ", "%s"))
		adb("shell", "input", "keyevent", "KEYCODE_BACK")
		if text == email || text == "new-"+email {
			if actual := find(label, true); actual.Text != text {
				t.Fatal("Android did not enter the exact disposable email address")
			}
		}
	}
	capture := func(name string) {
		if dir := os.Getenv("OWNESTO_SCREENSHOTS"); dir != "" {
			image, err := exec.Command("adb", "-s", serial, "exec-out", "screencap", "-p").Output()
			if err != nil || len(image) < 1000 {
				t.Fatal("cannot capture review screen")
			}
			if err := os.WriteFile(filepath.Join(dir, "android-"+name+".png"), image, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	find("Sign in to Ownesto", false)
	tap(find("Create an account", false))
	fill("field:Display name", "Ownesto Android Test")
	fill("field:Email address", email)
	fill("field:Phone number", testPhone(email))
	tap(find("Continue with verification", false))
	find("Verify code", false)
	waitCode := func(address, old string) string {
		t.Helper()
		var code string
		eventually(t, 60*time.Second, "fresh verification code delivered to the exact Android test recipient", func() bool {
			code = p.lastCode(address)
			return code != "" && code != old
		})
		return code
	}
	previous := waitCode(email, "")
	fill("email OTP", previous)
	tap(find("Verify code", false))
	tap(find("Get setup key", false))
	secret := find("setup key", false).Text
	user.totpSecret, err = base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	if err != nil {
		t.Fatal("invalid authenticator setup key")
	}
	if time.Now().Unix()%30 > 18 {
		time.Sleep(12 * time.Second)
	}
	fill("authenticator code", user.code(t))
	tap(find("Confirm authenticator", false))
	tap(find("I’ve saved my codes", false))
	find("Your workspaces", false)
	t.Log("Native registration and authenticator enrolment passed")
	tap(find("Sign out", false))
	find("Sign in to Ownesto", false)
	fill("account identifier", email)
	tap(find("Send sign-in code", false))
	find("Verify code", false)
	fill("email OTP", waitCode(email, previous))
	tap(find("Verify code", false))
	find("Verify security code", false)
	fill("authenticator code", user.code(t))
	tap(find("Verify security code", false))
	find("Your workspaces", false)

	adb("shell", "am", "force-stop", pkg)
	adb("shell", "am", "start", "-W", "-n", activity)
	find("Your workspaces", false)
	tap(find("Verify my identity", false))
	proof := filepath.Join(t.TempDir(), "ownesto-proof.pdf")
	if err := os.WriteFile(proof, []byte("%PDF-1.7\n"+strings.Repeat("Synthetic identity evidence ", 120)), 0600); err != nil {
		t.Fatal(err)
	}
	const remote = "/sdcard/Download/ownesto-proof.pdf"
	adb("push", proof, remote)
	t.Cleanup(func() { adb("shell", "rm", "-f", remote) })
	adb("shell", "am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE", "-d", "file://"+remote)
	tap(find("Front of identity document", false))
	tap(find("ownesto-proof.pdf", false))
	tap(find("Check file status", false))
	tap(find("Submit evidence for review", false))
	tap(find("Check status", false))
	find("Return to workspaces", false)
	capture("identity-reviewed")
	tap(find("Account verification history", false))
	tap(find("Identity · Verified", false))
	find("Verification reference", false)
	capture("account-check")
	tap(find("All checks", false))
	tap(find("Close history", false))
	tap(find("Return to workspaces", false))
	t.Log("Native account check history and individual review passed")
	tap(find("Ownesto Android Test", false))
	find("My portfolio", false)
	t.Log("Native document picker, signed upload, review and personal workspace entry passed")
	find("Welcome to Ownesto", false)
	find("Listings", false)
	adb("shell", "input", "swipe", "500", "1450", "500", "900", "350")
	find("Properties by status", false)
	adb("shell", "input", "swipe", "500", "700", "500", "1600", "350")
	capture("personal-overview")
	tap(find("Start my first task", false))
	tap(find("Add property", false))
	find("New property draft", false)
	capture("draft-guide")
	fill("title", "Ownesto Test Apartment")
	fill("type", "Apartment")
	fill("street", "12 Fixture Road")
	fill("city", "Ikeja")
	fill("region", "Lagos")
	tap(find("Save property draft", false))
	tap(find("Review ownership evidence", false))
	t.Log("Native dashboard, first task and personal property draft passed")
	const titleRemote = "/sdcard/Download/ownesto-title.pdf"
	if err := os.WriteFile(proof, []byte("%PDF-1.7\n"+strings.Repeat("Synthetic certificate of occupancy ", 120)), 0600); err != nil {
		t.Fatal(err)
	}
	adb("push", proof, titleRemote)
	t.Cleanup(func() { adb("shell", "rm", "-f", titleRemote) })
	adb("shell", "am", "broadcast", "-a", "android.intent.action.MEDIA_SCANNER_SCAN_FILE", "-d", "file://"+titleRemote)
	tap(find("Certificate of occupancy", false))
	tap(find("ownesto-title.pdf", false))
	tap(find("Check file status", false))
	tap(find("Attach ownership documents", false))
	adb("shell", "input", "swipe", "500", "650", "500", "1550", "350")
	tap(find("Submit ownership claim", false))
	tap(find("Check status", false))
	find("Verified", false)
	capture("authority-reviewed")
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	find("My properties", false)
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	find("Replay walkthrough", false)
	t.Log("Native authority claim submission, decision and guide completion passed")
	tap(find("Tenancies", false))
	find("No tenancies match this view.", false)
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	tap(find("Reservations", false))
	find("No reservations match this view.", false)
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	tap(find("Maintenance", false))
	find("No maintenance requests match this view.", false)
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	tap(find("Professionals", false))
	find("No matching records were returned for this workspace.", false)
	tap(find("My quote requests", false))
	find("No matching records were returned for this workspace.", false)
	tap(find("Mandates", false))
	find("No mandates on this page.", false)
	capture("professional-mandates")
	tap(find("Back to professionals", false))
	find("Find professionals", false)
	for _, register := range []struct{ title, empty string }{
		{"Delivered reports", "No reports delivered on this page."},
		{"My complaints", "No complaints on this page."},
		{"Professional appointments", "No professional appointments on this page."},
		{"Work timeline", "No professional work found for this selection."},
	} {
		tap(find(register.title, false))
		find(register.empty, false)
		tap(find("Back to professionals", false))
	}
	t.Log("Native delivered reports, complaints, appointments and timeline reads passed")
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	find("Replay walkthrough", false)
	t.Log("Native professional directory, requests and mandate empty states passed")
	tap(find("Listings", false))
	find("No listings match this view.", false)
	tap(find("Create listing", false))
	tap(find("Ownesto Test Apartment", false))
	fill("listing title", "Ikeja garden flat")
	fill("listing copy", "Private garden apartment")
	tap(find("Save listing draft", false))
	find("Listing draft saved.", false)
	capture("listing-draft")
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	find("Replay walkthrough", false)
	t.Log("Native tenancy, short-let, maintenance and listing reads and listing draft passed")
	tap(find("Switch workspace", false))
	tap(find("Create a company", false))
	fill("company name", "Ownesto Android Test Company")
	tap(find("Create company", false))
	find("Company created. Check its verification status below.", false)
	tap(find("Verify company · Ownesto Android Test Company", false))
	find("Save company details", false)
	fill("registered name", "Ownesto Android Test Company Limited")
	fill("company registration", "RC9021200")
	fill("company country", "NG")
	tap(find("Save company details", false))
	find("Open verification case", false)
	tap(find("Set up initial team", false))
	find("Reload team", false)
	tap(find("Choose a role to invite staff", false))
	find("active staff role", false)
	capture("company-roles")
	tap(find("Invitations", false))
	find("No visible records on this page.", false)
	tap(find("Back to verification", false))
	tap(find("Confirm recent sign-in", false))
	fill("company TOTP", user.code(t))
	tap(find("Confirm security code", false))
	find("Security check confirmed. Retry your previous action.", false)
	tap(find("Open verification case", false))
	tap(find("Certificate of incorporation", false))
	tap(find("ownesto-title.pdf", false))
	tap(find("Check certificate status", false))
	find("File · Ready / Scan · Clean", false)
	tap(find("Attach certificate", false))
	find("Certificate attached. Submit the case when your evidence is complete.", false)
	tap(find("Submit company for review", false))
	tap(find("Refresh company decision", false))
	find("Company verified. Return to your workspaces to check access.", false)
	capture("company-reviewed")
	tap(find("Back to workspaces", false))
	tap(find("Ownesto Android Test Company", false))
	find("Business operations", false)
	tap(find("My authority", false))
	tap(find("Company structure", false))
	tap(find("Add region", false))
	fill("region name", "West")
	tap(find("I reviewed the company and these changes. Status changes can affect staff access.", false))
	tap(find("Save region", false))
	find("West · Saved revision 1", false)
	capture("company-region")
	tap(find("Back to regions", false))
	tap(find("West", false))
	find("Edit region", false)
	t.Log("Native company region creation, list and detail passed")
	adb("shell", "input", "keyevent", "KEYCODE_BACK")
	find("Business operations", false)
	t.Log("Native company registration, certificate review and business workspace entry passed")
	tap(find("Sign out", false))
	find("Sign in to Ownesto", false)
	t.Log("Android emulator passwordless sign-in, session restoration, company creation and sign-out passed through the signed gateway")
	const recoveryLink = "I can’t access my email or phone"
	tap(find(recoveryLink, false))
	next := "new-" + email
	fill("old contact", email)
	fill("recovery contact", next)
	tap(find("Send verification code", false))
	find("Verify code", false)
	tap(find("Save this request securely on this device", false))
	fill("recovery OTP", waitCode(next, ""))
	tap(find("Verify code", false))
	find("Identity document", false)
	adb("shell", "am", "force-stop", pkg)
	adb("shell", "am", "start", "-W", "-n", activity)
	tap(find(recoveryLink, false))
	tap(find("Resume saved recovery", false))
	tap(find("Identity document", false))
	tap(find("ownesto-proof.pdf", false))
	find("Identity document\nUploaded for scanning · Tap to replace", false)
	tap(find("Photo with your identity document", false))
	tap(find("ownesto-title.pdf", false))
	find("Photo with your identity document\nUploaded for scanning · Tap to replace", false)
	fill("recovery name", "Ownesto Android Test")
	tap(find("Submit for review", false))
	find("Under review", false)
	tap(find("Check status", false))
	tap(find("Cancel recovery request", false))
	tap(find("Confirm cancellation", false))
	find("Recovery cancelled", false)
	capture("recovery-cancelled")
	tap(find("Back to sign-in", false))
	find("Sign in to Ownesto", false)
	t.Log("Native recovery proof, secure resume, document submission, review and cancellation passed")
}
