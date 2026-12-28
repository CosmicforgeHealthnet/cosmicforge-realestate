// Command api runs the professional-services-service api process.
package main

import (
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/service"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
)

func main() {
	domainkit.MainWith(platform.ProfessionalServicesService, domainkit.ModeAPI, service.Configure)
}
