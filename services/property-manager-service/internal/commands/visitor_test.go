package commands

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	"strings"
	"testing"
)

func TestViewingReceiptProtectsCredentials(t *testing.T) {
	for _, state := range []string{"SENT", "UNKNOWN_PENDING_READBACK", "COMMITTED", "DENIED"} {
		c := Command{Action: "VIEWING_ATTEND", State: state, Digest: "private", Payload: json.RawMessage(`{"access_code":"000000","viewing_id":"visit"}`), Result: json.RawMessage(`{"ACCESS_CODE":"000000","access_code_issued":true}`)}
		out := clientReceipt(c)
		data, _ := json.Marshal(out)
		if strings.Contains(string(data), "000000") || out.Digest != "" || string(out.Payload) != `{"viewing_id":"visit"}` || string(out.Result) != `{"access_code_issued":true}` {
			t.Fatal("private fields exposed or lost receipt context")
		}
		if !strings.Contains(string(c.Payload), "000000") || c.Digest != "private" {
			t.Fatal("changed the original command needed for retry")
		}
	}
}

func TestVisitorProtectionRotationAndIsolation(t *testing.T) {
	module := func(keys string) *Module {
		return &Module{visitorKeys: loadVisitorKeys(config.FromMap(map[string]string{"PM_VISITOR_KEYS": keys}))}
	}
	a, b := security.RandomToken(32), security.RandomToken(32)
	v := Command{ID: ids.New(), ActorAccountID: ids.New(), PropertyID: ids.New(), SourceAssignmentID: ids.New(), Action: "VIEWING_ATTEND"}
	details := map[string]any{"viewing_id": ids.New().String(), "access_code": "001234"}
	v.Payload, _ = json.Marshal(details)
	v.Digest = Digest(v.Action, v.SourceAssignmentID, details)
	if _, err := module("").protectVisitor(v); err == nil {
		t.Fatal("keyless storage")
	}
	k := module(a)
	protected, err := k.protectVisitor(v)
	if err != nil || protected.Digest == v.Digest || strings.Contains(string(protected.Payload), `"001234"`) || !k.matchesDigest(protected, v.Digest) {
		t.Fatal("visitor not protected")
	}
	if out := clientReceipt(protected); strings.Contains(string(out.Payload), "visitor_key_id") || strings.Contains(string(out.Payload), "access_code") || out.Digest != "" {
		t.Fatal("visitor in response")
	}
	rotated := module(b + "," + a)
	next, err := rotated.visitorForSource(protected)
	if err != nil || string(next.Payload) != string(v.Payload) || next.Digest != v.Digest {
		t.Fatal("rotation lost original terms")
	}
	copied := protected
	copied.ID = ids.New()
	if _, err = rotated.visitorForSource(copied); err == nil {
		t.Fatal("unbound ciphertext")
	}
	if _, err = module(b).visitorForSource(protected); err == nil {
		t.Fatal("used the wrong key")
	}
	if _, err = rotated.visitorForSource(v); err != nil {
		t.Fatal("legacy recovery failed")
	}
}
