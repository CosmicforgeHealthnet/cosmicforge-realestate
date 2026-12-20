package main

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func main() {
	domainkit.MainWith(platform.PropertyOperationsService, domainkit.ModeWorker, app.ConfigureWorker)
}
