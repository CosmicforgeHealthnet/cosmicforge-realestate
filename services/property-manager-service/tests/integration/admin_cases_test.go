package integration

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/admincases"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/database"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

// fakeAdmin records the case requests admin-service receives.
type fakeAdmin struct {
	mu    sync.Mutex
	calls []httpx.Request
	down  bool
}

func (f *fakeAdmin) Do(_ context.Context, req httpx.Request, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return &httpx.RemoteError{Status: 503, Code: "SERVICE_UNAVAILABLE"}
	}
	f.calls = append(f.calls, req)
	if out != nil {
		raw, _ := json.Marshal(map[string]any{"data": map[string]any{"id": ids.New()}})
		_ = json.Unmarshal(raw, out)
	}
	return nil
}

// TestCasesAreRaisedInAdminService: case requests written with a change are
// delivered to admin-service once (retried while it is down), and an appeal
// is raised against the parent case Admin already holds.
func TestCasesAreRaisedInAdminService(t *testing.T) {
	k, _ := firmKit(t)
	ctx := context.Background()
	manager, complaint := ids.New(), ids.New()
	enqueue := func(r admincases.Request) {
		t.Helper()
		if err := database.WithTx(ctx, k.RT.Pool, database.TxOptions{}, func(ctx context.Context, tx pgx.Tx) error { return admincases.Enqueue(ctx, tx, r) }); err != nil {
			t.Fatal(err)
		}
	}
	ref := "manager_complaint:" + complaint.String()
	enqueue(admincases.Request{Kind: "MANAGER_COMPLAINT", Reference: ref, Title: "Complaint about a manager", Summary: "Missed inspections", SubjectAccountID: &manager})
	enqueue(admincases.Request{Kind: "MANAGER_COMPLAINT", Reference: ref, Title: "duplicate", SubjectAccountID: &manager}) // idempotent
	admin := &fakeAdmin{down: true}
	m := admincases.New(k.RT, admin)
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if s := k.scalar(`SELECT state||':'||attempts FROM admin_case_requests WHERE reference=$1`, ref); s != "PENDING:1" {
		t.Fatalf("while admin is down: %v", s)
	}
	admin.down = false
	if _, err := k.RT.Pool.Exec(ctx, `UPDATE admin_case_requests SET next_attempt_at=now()`); err != nil {
		t.Fatal(err)
	}
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if len(admin.calls) != 1 || admin.calls[0].Path != "/internal/v1/cases" || admin.calls[0].Body.(map[string]any)["kind"] != "MANAGER_COMPLAINT" {
		t.Fatalf("delivered %+v", admin.calls)
	}
	if s := k.scalar(`SELECT state FROM admin_case_requests WHERE reference=$1 AND kind='MANAGER_COMPLAINT'`, ref); s != "DELIVERED" {
		t.Fatalf("state %v", s)
	}
	// The manager appeals: the parent case is found by its source reference.
	enqueue(admincases.Request{Kind: "APPEAL", ParentKind: "MANAGER_COMPLAINT", Reference: ref, Title: "Manager appeal", Summary: "Manager appeal: inspections were done", SubjectAccountID: &manager})
	if err := m.Sweep(ctx); err != nil {
		t.Fatal(err)
	}
	if len(admin.calls) != 3 || admin.calls[1].Path != "/internal/v1/cases/by-source" || admin.calls[2].Method != "POST" {
		t.Fatalf("appeal calls %+v", admin.calls)
	}
}
