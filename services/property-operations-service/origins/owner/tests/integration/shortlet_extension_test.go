package integration

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

func (h *harness) checkIn(o *owner, id ids.ID) {
	h.t.Helper()
	b := h.booking(o, id)
	h.expect(h.write(o, "PATCH", "/shortlet/bookings/"+id.String(), b.Version, map[string]any{"action": "CHECK_IN"}), 200, "")
}
