package webhooks

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

// Delivery headers. X-CF-Webhook-Id is the stable logical delivery id: it is
// identical on every retry and replay so receivers can deduplicate.
const (
	HeaderID            = "X-CF-Webhook-Id"
	HeaderTimestamp     = "X-CF-Webhook-Timestamp"
	HeaderSignature     = "X-CF-Webhook-Signature"
	HeaderEventType     = "X-CF-Event-Type"
	HeaderSchemaVersion = "X-CF-Schema-Version"
	// ReplayWindow is the receiver-side timestamp tolerance.
	ReplayWindow = 5 * time.Minute
)

// Sign returns the lowercase hex HMAC-SHA256 over timestamp + "." + body.
func Sign(secret []byte, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// SignatureHeader returns "v1=<hex>[,v1=<hex>...]", one signature per active
// signing secret (current first, then the rotation successor or the
// still-valid predecessor).
func SignatureHeader(secrets [][]byte, timestamp int64, body []byte) string {
	parts := make([]string, 0, len(secrets))
	for _, s := range secrets {
		parts = append(parts, "v1="+Sign(s, timestamp, body))
	}
	return strings.Join(parts, ",")
}

// VerifySignature is the receiver algorithm: reject timestamps outside the
// replay window, then accept if any v1 signature matches the secret in
// constant time.
func VerifySignature(secret []byte, header, timestamp string, body []byte, now time.Time) bool {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	at := time.Unix(ts, 0)
	if now.Sub(at) > ReplayWindow || at.Sub(now) > ReplayWindow {
		return false
	}
	want := Sign(secret, ts, body)
	ok := false
	for _, part := range strings.Split(header, ",") {
		v, found := strings.CutPrefix(strings.TrimSpace(part), "v1=")
		if found && hmac.Equal([]byte(v), []byte(want)) {
			ok = true
		}
	}
	return ok
}
