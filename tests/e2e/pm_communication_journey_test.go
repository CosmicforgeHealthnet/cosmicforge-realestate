package e2e

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

// capturedMatch reports whether the real notification-service delivered a
// message to destination matching re (SMTP capture on Windows, dev capture
// file elsewhere).
func (p *platformEnv) capturedMatch(destination string, re *regexp.Regexp) bool {
	if p.smtp != nil {
		return p.smtp.latestMatch(destination, re) != nil
	}
	f, err := os.Open(p.captureFile)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var m map[string]string
		if json.Unmarshal(sc.Bytes(), &m) == nil && m["destination"] == destination && (re.MatchString(m["body"]) || re.MatchString(m["subject"])) {
			return true
		}
	}
	return false
}

// TestPMJ17CommunicationContextAndNotificationDeliveryRealProcess certifies
// J17 with real processes: the manager opens a CF Meet context for the live
// owner mandate; it stays PENDING_EXTERNAL with no join link because CF Meet
// is not activated (contract only); a participant is granted and revoked;
// when the owner suspends the mandate the manager is told through the real
// notification-service (delivery captured); when the owner revokes the
// mandate the context is closed with every participant revoked and the
// manager can no longer read it.
func TestPMJ17CommunicationContextAndNotificationDeliveryRealProcess(t *testing.T) {
	p := startOwnerPlatformWith(t, nil, true, true)
	m := p.managedListing(t, "j17", []string{"property.view"})
	pm := func(method, path string, body any) response {
		return p.asUser(m.mgrTok, method, "/api/v1/property-manager"+path, body, ids.New().String())
	}
	ctx := dataMap(t, pm("POST", "/communication-contexts", map[string]any{"mandate_source": "OWNER", "mandate_id": m.mandateID, "purpose": "GENERAL", "title": "Owner and manager"}), 201)
	if ctx["state"] != "PENDING_EXTERNAL" || ctx["join_available"] != false {
		t.Fatalf("context before CF Meet activation %v", ctx)
	}
	cid := ctx["id"].(string)
	owner := ids.New()
	part := dataMap(t, pm("POST", "/communication-contexts/"+cid+"/participants", map[string]any{"participant_domain": "individual-owner", "participant_ref": owner, "role": "OWNER"}), 201)
	if r := pm("POST", "/communication-contexts/"+cid+"/participants", map[string]any{"participant_domain": "individual-owner", "participant_ref": owner, "role": "OWNER"}); r.status != 409 {
		t.Fatalf("a second active grant for the same participant: %d %s", r.status, r.body)
	}
	// The grant answers with the context; find the active participant.
	var pid string
	for _, x := range part["participants"].([]any) {
		p := x.(map[string]any)
		if p["participant_ref"] == owner.String() && p["revoked_at"] == nil {
			pid = p["id"].(string)
		}
	}
	if pid == "" {
		t.Fatalf("granted participant not in the context: %v", part)
	}
	dataMap(t, pm("POST", "/communication-contexts/"+cid+"/participants/"+pid+"/revoke", map[string]any{"reason": "Not needed"}), 200)
	dataMap(t, pm("POST", "/communication-contexts/"+cid+"/participants", map[string]any{"participant_domain": "individual-owner", "participant_ref": owner, "role": "OWNER"}), 201)

	// The owner suspends the mandate: the manager is notified for real.
	dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/suspend", map[string]any{"reason_code": "OWNER_REVIEW"}, ids.New().String()), 200)
	subject := regexp.MustCompile(`(?i)mandate.*SUSPENDED|SUSPENDED`)
	testkit.Eventually(t, 60*time.Second, func() bool { return p.capturedMatch(m.mgrEmail, subject) }, "the manager was never notified of the suspension")
	var status map[string]any
	testkit.Eventually(t, 30*time.Second, func() bool {
		status = firstItem(t, pm("GET", "/notification-status", nil))
		return status != nil && (status["state"] == "SENT" || status["state"] == "DELIVERED")
	}, "the manager's notification delivery was never read back")

	// The owner revokes the mandate: the context closes, participants revoked.
	dataMap(t, p.asUser(m.tok, "POST", "/api/v1/owner/manager-assignments/"+m.assignmentID+"/revoke", map[string]any{"reason_code": "OWNER_DECISION"}, ids.New().String()), 200)
	// The manager loses the conversation as well, so the closed state is read
	// from the manager service's own records.
	db, err := pgx.Connect(t.Context(), p.managerDB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	testkit.Eventually(t, 60*time.Second, func() bool {
		var state string
		if err := db.QueryRow(t.Context(), "SELECT state FROM communication_contexts WHERE id=$1", cid).Scan(&state); err != nil {
			t.Fatal(err)
		}
		return state == "CLOSED"
	}, "the context was not closed when the mandate ended")
	var granted, active int
	if err := db.QueryRow(t.Context(), "SELECT count(*),count(*) FILTER (WHERE revoked_at IS NULL) FROM context_participants WHERE context_id=$1", cid).Scan(&granted, &active); err != nil {
		t.Fatal(err)
	}
	if granted < 2 || active != 0 {
		t.Fatalf("a participant outlived the mandate: %d of %d still active", active, granted)
	}
	if r := pm("GET", "/communication-contexts/"+cid, nil); r.status != 404 {
		t.Fatalf("the conversation stayed readable after the mandate ended: %d %s", r.status, r.body)
	}
}
