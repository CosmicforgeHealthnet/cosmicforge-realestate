// Command contracts prints the service's contract inventory
// (contracts/registry/professional-services.json).
package main

import (
	"fmt"
	"os"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/core"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/professional-services-service/internal/service"
)

func main() {
	out, err := core.Inventory(service.Routes())
	if err == nil {
		_, err = os.Stdout.Write(out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
