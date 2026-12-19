package jetstream

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	js "github.com/nats-io/nats.go/jetstream"
)

func TestStreamStartupReconcilesLostResponse(t *testing.T) {
	_, c := setup(t)
	ctx := context.Background()
	if _, err := c.Publish(ctx, "realestate.test.happened.v1", event(t)); err != nil {
		t.Fatal(err)
	}
	var calls int
	config := js.StreamConfig{Name: "REALESTATE_TEST", Subjects: []string{"realestate.test.>"}, Storage: js.FileStorage, Retention: js.LimitsPolicy, MaxAge: 7 * 24 * time.Hour, Duplicates: 10 * time.Minute, Replicas: 1}
	err := ensureStreamWithRetry(ctx, func(attempt context.Context) error {
		calls++
		if _, ok := attempt.Deadline(); !ok {
			t.Fatal("unbounded broker request")
		}
		if _, err := c.js.CreateOrUpdateStream(attempt, config); err != nil {
			return err
		}
		if calls == 1 {
			return fmt.Errorf("late response: %w", context.DeadlineExceeded)
		}
		return nil
	})
	if err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	stream, err := c.js.Stream(ctx, config.Name)
	if err != nil {
		t.Fatal(err)
	}
	info, err := stream.Info(ctx)
	if err != nil || info.State.Msgs != 1 {
		t.Fatalf("reconciliation lost retained event: %v", err)
	}
}

func TestStreamStartupFailureBoundaries(t *testing.T) {
	permanent := errors.New("configuration refused")
	for _, row := range []struct {
		name  string
		err   error
		count int
	}{
		{"invalid", permanent, 1}, {"timeout", nats.ErrTimeout, 3}, {"deadline", context.DeadlineExceeded, 3},
	} {
		t.Run(row.name, func(t *testing.T) {
			var calls int
			err := ensureStreamWithRetry(context.Background(), func(context.Context) error { calls++; return row.err })
			if calls != row.count || !errors.Is(err, row.err) {
				t.Fatalf("attempts=%d err=%v", calls, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls int
	err := ensureStreamWithRetry(ctx, func(context.Context) error { calls++; cancel(); return nats.ErrTimeout })
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancellation calls=%d err=%v", calls, err)
	}
	err = ensureStreamWithRetry(ctx, func(context.Context) error { t.Fatal("cancelled worker contacted broker"); return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
