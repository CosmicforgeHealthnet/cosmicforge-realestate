package app

import (
	"testing"

	canonical "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/migrations"
	business "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/migrations"
	owner "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals/vitalstest"
)

func TestMeasuresFitTheSchema(t *testing.T) {
	t.Run("canonical", func(t *testing.T) { vitalstest.Check(t, canonical.FS, canonicalMeasures) })
	t.Run("owners", func(t *testing.T) { vitalstest.Check(t, owner.FS, ownerMeasures) })
	t.Run("companies", func(t *testing.T) { vitalstest.Check(t, business.FS, businessMeasures) })
}
