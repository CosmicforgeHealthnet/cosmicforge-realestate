package appointments

import "testing"

func TestSignedNoticePeriod(t *testing.T) {
	for _, raw := range []string{"", `{}`, `{"termination":{"notice_days":null}}`, `{"termination":{"notice_days":"30"}}`, `{"termination":{"notice_days":-1}}`} {
		if _, err := noticePeriod([]byte(raw)); err == nil {
			t.Errorf("accepted missing or invalid notice period in %q", raw)
		}
	}
	for raw, want := range map[string]int{`{"termination":{"notice_days":30}}`: 30, `{"termination":{"notice_days":0}}`: 0} {
		if got, err := noticePeriod([]byte(raw)); err != nil || got != want {
			t.Errorf("signed notice %d: got %d %v", want, got, err)
		}
	}
}
