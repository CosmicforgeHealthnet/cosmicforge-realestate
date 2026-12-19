package jetstream

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
)

func TestConsumerShutdownDuringDelivery(t *testing.T) {
	_, c := setup(t)
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	var calls atomic.Int32
	var finished atomic.Bool
	cfg := ConsumerConfig{Stream: "REALESTATE_TEST", Durable: "shutdown-consumer", AckWait: 3 * time.Second}
	sub, err := c.Consume(ctx, cfg, func(context.Context, events.Delivery) error {
		if calls.Add(1) == 1 {
			close(started)
			<-release
			finished.Store(true)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	publish := func() {
		t.Helper()
		if _, err := c.Publish(ctx, "realestate.test.happened.v1", event(t)); err != nil {
			t.Fatal(err)
		}
	}
	publish()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first delivery never entered the handler")
	}
	stopped := make(chan bool, 4)
	for range cap(stopped) {
		go func() { sub.Stop(); stopped <- finished.Load() }()
	}
	publish()
	select {
	case <-stopped:
		t.Fatal("Stop returned during an active handler")
	case <-time.After(50 * time.Millisecond):
	}
	unblock()
	for range cap(stopped) {
		select {
		case ok := <-stopped:
			if !ok {
				t.Fatal("Stop raced handler completion")
			}
		case <-time.After(5 * time.Second):
			t.Fatal("consumer did not close")
		}
	}
	publish()
	if calls.Load() != 1 {
		t.Fatalf("stopped consumer ran %d handlers", calls.Load())
	}
	// Late messages remain on the durable for the next worker.
	resumed := make(chan struct{}, 2)
	next, err := c.Consume(ctx, cfg, func(context.Context, events.Delivery) error { resumed <- struct{}{}; return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer next.Stop()
	for range 2 {
		select {
		case <-resumed:
		case <-time.After(9 * time.Second):
			t.Fatal("lost delivery on durable restart")
		}
	}
}

func TestConsumerStopAtFirstDelivery(t *testing.T) {
	_, c := setup(t)
	ctx := context.Background()
	if _, err := c.Publish(ctx, "realestate.test.happened.v1", event(t)); err != nil {
		t.Fatal(err)
	}
	for i := range 32 {
		var finished atomic.Bool
		cfg := ConsumerConfig{Stream: "REALESTATE_TEST", Durable: fmt.Sprintf("stop-first-%d", i)}
		sub, err := c.Consume(ctx, cfg, func(context.Context, events.Delivery) error {
			if finished.Load() {
				t.Error("handler ran after Stop")
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		sub.Stop()
		finished.Store(true)
	}
}
