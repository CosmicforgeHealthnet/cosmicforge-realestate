package integration

import (
	"encoding/json"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/events"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"testing"
	"time"
)

func envelope(t *testing.T, producer platform.Service, typ string, payload any) events.Envelope {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return events.Envelope{EventID: ids.New(), EventType: typ, Producer: string(producer), AggregateType: "test", AggregateID: ids.New(),
		OccurredAt: time.Now().UTC(), Payload: raw}
}

func (f *fakePayment) refOf(reference ids.ID) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for ref, r := range f.requests {
		if r.ReferenceID == reference {
			return ref
		}
	}
	return ""
}
