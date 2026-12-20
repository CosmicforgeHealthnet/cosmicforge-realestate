// Command worker runs the property-manager-service worker process.
package main

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/app"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func main() { domainkit.MainWith(platform.PropertyManagerService, domainkit.ModeWorker, app.Configure) }
