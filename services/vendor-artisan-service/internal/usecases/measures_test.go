package usecases

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/vendor-artisan-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/vitals/vitalstest"
)

func TestMeasuresFitTheSchema(t *testing.T) { vitalstest.Check(t, migrations.FS, measures) }
