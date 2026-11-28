package domainkit_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

// TestLeasedRunsOnOneReplicaAtATime: while one holder runs, a second caller
// for the same lease skips; another lease name is independent; once the
// holder returns the lease is free again.
func TestLeasedRunsOnOneReplicaAtATime(t *testing.T) {
	k := newKit(t, platform.PropertyManagerService, nil)
	ctx := context.Background()
	inside, release := make(chan struct{}), make(chan struct{})
	var runs atomic.Int32
	done := make(chan bool)
	go func() {
		ran, err := k.RT.Leased(ctx, "sweep", func(context.Context) error {
			runs.Add(1)
			close(inside)
			<-release
			return nil
		})
		if err != nil {
			t.Error(err)
		}
		done <- ran
	}()
	select {
	case <-inside:
	case <-time.After(10 * time.Second):
		t.Fatal("the first holder never ran")
	}
	ran, err := k.RT.Leased(ctx, "sweep", func(context.Context) error { runs.Add(1); return nil })
	if err != nil || ran {
		t.Fatalf("a second replica must skip while the lease is held: ran=%v err=%v", ran, err)
	}
	if ran, err := k.RT.Leased(ctx, "other", func(context.Context) error { return nil }); err != nil || !ran {
		t.Fatalf("another lease is independent: ran=%v err=%v", ran, err)
	}
	close(release)
	if !<-done {
		t.Fatal("the first holder reported it did not run")
	}
	if ran, err := k.RT.Leased(ctx, "sweep", func(context.Context) error { runs.Add(1); return nil }); err != nil || !ran {
		t.Fatalf("the lease is free after the holder returns: ran=%v err=%v", ran, err)
	}
	if n := runs.Load(); n != 2 {
		t.Fatalf("runs %d", n)
	}
}
