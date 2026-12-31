package integration

import (
	"context"
	"testing"
	"time"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/appointments"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// TestMandateLearnsItsAgreementWhenBothArriveTogether holds one side's
// transaction open while the other side runs: the binding of a source
// assignment and the projection of the same assignment must take turns, so the
// mandate always knows the agreement it came from.
func TestMandateLearnsItsAgreementWhenBothArriveTogether(t *testing.T) {
	k, fake := firmKit(t)
	mgr, profile, book, _ := publishedManager(t, k, fake, "race@pm.test")
	owner := ids.New()
	home := scopedProperty{ids.New(), units(2)}
	agID, _, _ := activeAgreement(t, k, mgr, owner, profile, book, "race", home)
	ctx := context.Background()
	ends := time.Now().UTC().Add(300 * 24 * time.Hour)
	handler := delegationHandler(k.Kit)
	linked := func(assignment ids.ID) {
		t.Helper()
		if got := k.scalar(`SELECT coalesce(agreement_id::text,'none') FROM owner_mandates WHERE owner_assignment_id=$1`, assignment); got != agID {
			t.Fatalf("the mandate has agreement %v, want %s", got, agID)
		}
	}
	waits := func(done <-chan error, commit func(context.Context) error) {
		t.Helper()
		select {
		case <-done:
			t.Fatal("the second side did not wait for the first")
		case <-time.After(400 * time.Millisecond):
		}
		if err := commit(ctx); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	// The event is projected first; the binding arrives before it commits.
	first := ids.New()
	event := ownerEvent(t, "manager.assignment.created.v1", first, assignmentPayload(first, home.id, mgr, "ACTIVE", 1, ends))
	tx, err := k.RT.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err = handler(ctx, tx, event); err != nil {
		t.Fatal(err)
	}
	done, status := make(chan error, 1), 0
	go func() {
		status = ownerCall(k, owner, "POST", "/manager-agreements/"+agID+"/bindings", "race-bind", map[string]any{"source_assignment_id": first, "property_id": home.id, "permission_version": 1, "status": "ACTIVE"}).Status
		done <- nil
	}()
	waits(done, tx.Commit)
	if status != 201 {
		t.Fatalf("binding %d", status)
	}
	linked(first)

	// The binding is written first; the event arrives before it commits.
	second := ids.New()
	event = ownerEvent(t, "manager.assignment.created.v1", second, assignmentPayload(second, home.id, mgr, "ACTIVE", 1, ends))
	bind, err := k.RT.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bind.Rollback(ctx) }()
	if err = appointments.LockAssignment(ctx, bind, second); err != nil {
		t.Fatal(err)
	}
	const insert = `INSERT INTO source_assignment_bindings(id,agreement_id,source,source_assignment_id,property_id,permission_version,status) VALUES($1,$2,'OWNER',$3,$4,1,'ACTIVE')`
	if _, err = bind.Exec(ctx, insert, ids.New(), agID, second, home.id); err != nil {
		t.Fatal(err)
	}
	go func() { done <- k.Deliver(delegationConsumer(), handler, event) }()
	waits(done, bind.Commit)
	linked(second)

	// A mandate that missed its agreement earlier learns it from the next event.
	third := ids.New()
	if err = k.Deliver(delegationConsumer(), handler, ownerEvent(t, "manager.assignment.created.v1", third, assignmentPayload(third, home.id, mgr, "ACTIVE", 1, ends))); err != nil {
		t.Fatal(err)
	}
	if _, err = k.RT.Pool.Exec(ctx, insert, ids.New(), agID, third, home.id); err != nil {
		t.Fatal(err)
	}
	if err = k.Deliver(delegationConsumer(), handler, ownerEvent(t, "manager.assignment.updated.v1", third, assignmentPayload(third, home.id, mgr, "ACTIVE", 2, ends))); err != nil {
		t.Fatal(err)
	}
	linked(third)
}
