package commands

import (
	"encoding/json"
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
