package commands

import "testing"

func TestScopedDirectCommands(t *testing.T) {
	for _, tc := range []struct {
		key             string
		owner, business bool
	}{
		{"TENANCY_MOVE_IN", true, false}, {"SHORTLET_CHECK_IN", true, false}, {"SHORTLET_CHECK_OUT", true, false}, {"SHORTLET_BOOKING_CHANGE", true, false},
		{"MAINTENANCE_APPROVE", true, false}, {"MAINTENANCE_CHANGE_ORDER", true, false}, {"REPORT_SUBMIT", false, false}, {"INSURANCE_CLAIM_EVIDENCE", false, false},
		{"MAINTENANCE_CREATE", true, true}, {"HOTEL_ROOM_STATUS", false, true}, {"PROFESSIONAL_REQUEST", true, false},
	} {
		a, ok := Lookup(tc.key)
		if !ok || a.DirectCommand("OWNER") != tc.owner || a.DirectCommand("BUSINESS") != tc.business {
			t.Errorf("scoped availability for %s", tc.key)
		}
	}
}

func TestOwnerMoveOutDecision(t *testing.T) {
	a, _ := Lookup("TENANCY_MOVE_OUT")
	md := Mandate{Source: "OWNER", Live: true, Capabilities: []string{"tenancy.manage"}}
	for _, step := range []string{"START", "SCHEDULE_INSPECTION", "COMPLETE_INSPECTION", "KEYS_RETURNED", "COMPLETE"} {
		payload := map[string]any{"tenancy_id": "record", "action": step}
		if a.NeedsApproval("OWNER", payload) != (step == "COMPLETE") || a.NeedsApproval("BUSINESS", payload) {
			t.Fatal("wrong owner decision boundary", step)
		}
		if step == "COMPLETE" {
			if check(a, md, payload) == nil {
				t.Fatal("missing decision accepted")
			}
			payload["return_to_market"] = false
			payload["version"] = 2
			payload["move_out_version"] = 1
		}
		if err := check(a, md, payload); err != nil {
			t.Fatal(err)
		}
	}
}
