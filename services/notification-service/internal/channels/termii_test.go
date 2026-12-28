package channels

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

// The answers are the ones Termii documents; nothing leaves this machine.
func TestTermii(t *testing.T) {
	var redirected bool
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { redirected = true }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]string
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || r.Method != "POST" || r.URL.Path != "/api/sms/send" || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
			t.Errorf("bad request %s %s %v", r.Method, r.URL, err)
		}
		if in["api_key"] != "key-1" || in["from"] != "Cosmicforge" || in["channel"] != "dnd" {
			t.Errorf("bad settings %s %s", in["from"], in["channel"])
		}
		answer := func(status int, body string) { w.WriteHeader(status); _, _ = io.WriteString(w, body) }
		switch in["to"] {
		case "2348010000001":
			if in["sms"] != "Your code is 123456" || in["type"] != "plain" {
				t.Errorf("message %q %s", in["sms"], in["type"])
			}
			answer(200, `{"code":"ok","balance":1047.57,"message_id":"3017544054459083819856413","message":"Successfully Sent","user":"A","message_id_str":"3017544054459083819856413"}`)
		case "2348010000002":
			if in["type"] != "unicode" {
				t.Errorf("type %s", in["type"])
			}
			answer(200, `{"code":"ok","message_id_str":"2"}`)
		case "2348010000003":
			answer(400, `{"message":"Insufficient balance"}`)
		case "2348010000004":
			w.Header().Set("Retry-After", "5")
			answer(429, `{}`)
		case "2348010000005":
			answer(503, `<html>`)
		case "2348010000006":
			answer(401, `{"message":"Unauthorized key-1"}`)
		case "2348010000007":
			http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
		default:
			answer(200, `{"message":"queued?"}`)
		}
	}))
	defer srv.Close()
	p, err := NewTermii(TermiiConfig{BaseURL: srv.URL + "/", APIKey: security.NewSecret("key-1"), SenderID: "Cosmicforge"})
	if err != nil {
		t.Fatal(err)
	}
	send := func(to, body string) (Result, error) {
		return p.SendSMS(context.Background(), Message{Destination: to, Body: body})
	}
	if r, err := send("+2348010000001", "Your code is 123456"); err != nil || r.ProviderMessageID != "3017544054459083819856413" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := send("+2348010000002", "Ẹ káàbọ̀"); err != nil {
		t.Fatal(err)
	}
	for to, want := range map[string]Error{
		"+2348010000003": {Kind: Permanent, Code: "SMS_INSUFFICIENT_BALANCE"},
		"+2348010000004": {Kind: Transient, Code: "SMS_HTTP_429", RetryAfter: 5 * time.Second},
		"+2348010000005": {Kind: Transient, Code: "SMS_HTTP_503"},
		"+2348010000006": {Kind: Permanent, Code: "SMS_HTTP_401"},
		"+2348010000007": {Kind: Permanent, Code: "SMS_HTTP_307"},
		"+2348010000008": {Kind: Permanent, Code: "SMS_HTTP_200"}, // no message ID: not accepted
	} {
		_, err := send(to, "x")
		if err == nil {
			t.Fatalf("%s was accepted", to)
		}
		got := Classify(err)
		if got.Kind != want.Kind || got.Code != want.Code || got.RetryAfter != want.RetryAfter || strings.Contains(err.Error(), "key-1") {
			t.Errorf("%s: %+v", to, got)
		}
	}
	if redirected {
		t.Fatal("the API key followed a redirect")
	}
	srv.Close()
	if _, err := send("+2348010000001", "x"); Classify(err).Code != "SMS_NETWORK" || Classify(err).Kind != Transient || strings.Contains(err.Error(), "key-1") {
		t.Fatalf("%v", err)
	}
	for _, bad := range []TermiiConfig{
		{APIKey: security.NewSecret("k"), SenderID: "Cosmicforge"},
		{BaseURL: "https://x.example", SenderID: "Cosmicforge"},
		{BaseURL: "https://x.example", APIKey: security.NewSecret("k"), SenderID: "CosmicForge Homes"},
		{BaseURL: "https://x.example", APIKey: security.NewSecret("k"), SenderID: "Cosmicforge", Route: "whatsapp"},
	} {
		if _, err := NewTermii(bad); err == nil {
			t.Fatalf("accepted %s %s", bad.BaseURL, bad.SenderID)
		}
	}
}
