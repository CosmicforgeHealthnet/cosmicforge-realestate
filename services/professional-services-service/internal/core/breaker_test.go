package core

import (
	"context"
	"errors"
	"testing"
	"time"

	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
)

func TestBreakerRestsAndRecovers(t *testing.T) {
	var b breaker
	now := time.Now()
	for range silentCalls {
		if !b.allow("Payment", now) {
			t.Fatal("stopped too early")
		}
		b.saw("Payment", true, now)
	}
	if b.allow("Payment", now) || !b.allow("Verification", now) {
		t.Fatal("one silent service must rest alone")
	}
	if now = now.Add(restTime); !b.allow("Payment", now) {
		t.Fatal("never tried again")
	}
	b.saw("Payment", true, now)
	if b.allow("Payment", now) {
		t.Fatal("still silent, but not resting")
	}
	b.saw("Payment", false, now)
	if !b.allow("Payment", now) {
		t.Fatal("an answer must end the rest")
	}
	for err, want := range map[error]bool{nil: false, errors.New("connection refused"): true, &httpx.RemoteError{Status: 503}: true, &httpx.RemoteError{Status: 409}: false, &httpx.RemoteError{Status: 500}: false} {
		if silent(context.Background(), err) != want {
			t.Fatalf("%v", err)
		}
	}
}
