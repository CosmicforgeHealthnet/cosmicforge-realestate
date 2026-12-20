package integration

import (
	"context"
	"errors"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/integrations/media"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
	"time"
)

type inventoryMediaFake struct {
	metadata media.Metadata
	down     bool
	purpose  string
}

func (f *inventoryMediaFake) Get(context.Context, ids.ID) (media.Metadata, error) {
	if f.down {
		return media.Metadata{}, errors.New("offline")
	}
	return f.metadata, nil
}

func (f *inventoryMediaFake) DownloadURL(_ context.Context, _ ids.ID, purpose string) (media.Access, error) {
	f.purpose = purpose
	return media.Access{URL: "https://media.example.test/purpose-bound", ExpiresAt: time.Now().Add(time.Minute)}, nil
}
