package integration

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/verification"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"sync"
	"time"
)

type businessVerificationFake struct {
	mu      sync.Mutex
	cases   map[ids.ID]verification.Case
	keys    map[string]ids.ID
	down    bool
	creates int
}

func (f *businessVerificationFake) Create(_ context.Context, typ string, subject verification.Subject, ref, key string) (verification.Case, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return verification.Case{}, errors.New("provider unavailable")
	}
	if f.keys == nil {
		f.keys = map[string]ids.ID{}
		f.cases = map[ids.ID]verification.Case{}
	}
	if id, ok := f.keys[key]; ok {
		return f.cases[id], nil
	}
	c := verification.Case{VerificationID: ids.New(), Type: typ, Subject: subject, Status: "CREATED", UpdatedAt: time.Now().UTC()}
	f.cases[c.VerificationID] = c
	f.keys[key] = c.VerificationID
	f.creates++
	return c, nil
}

func (f *businessVerificationFake) Get(_ context.Context, id ids.ID) (verification.Case, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return verification.Case{}, errors.New("provider unavailable")
	}
	c, ok := f.cases[id]
	if !ok {
		return c, errors.New("not found")
	}
	return c, nil
}

func (f *businessVerificationFake) Submit(_ context.Context, id ids.ID, key string) (verification.Case, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return verification.Case{}, errors.New("provider unavailable")
	}
	c := f.cases[id]
	c.Status = "SUBMITTED"
	c.UpdatedAt = time.Now().UTC()
	f.cases[id] = c
	return c, nil
}

func (f *businessVerificationFake) Reverify(_ context.Context, previous ids.ID, reference, key string) (verification.Case, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return verification.Case{}, errors.New("provider unavailable")
	}
	if id, ok := f.keys[key]; ok {
		return f.cases[id], nil
	}
	old := f.cases[previous]
	c := verification.Case{VerificationID: ids.New(), Type: old.Type, Subject: old.Subject, Status: "DRAFT", SupersedesID: &previous, UpdatedAt: time.Now().UTC()}
	f.cases[c.VerificationID] = c
	f.keys[key] = c.VerificationID
	return c, nil
}

func (f *businessVerificationFake) Process(ctx context.Context, id ids.ID, key string) (verification.Case, error) {
	return f.Get(ctx, id)
}

func (f *businessVerificationFake) AttachEvidence(_ context.Context, id, media ids.ID, typ, key string) (verification.Evidence, error) {
	return verification.Evidence{EvidenceID: ids.New(), MediaID: media, EvidenceType: typ}, nil
}

func (f *businessVerificationFake) set(id ids.ID, status string, expiry *time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := f.cases[id]
	c.Status = status
	c.ExpiresAt = expiry
	c.UpdatedAt = time.Now().UTC()
	f.cases[id] = c
}
