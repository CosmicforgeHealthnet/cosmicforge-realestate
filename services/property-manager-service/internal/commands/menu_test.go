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
