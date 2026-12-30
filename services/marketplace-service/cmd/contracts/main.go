// Command contracts prints the typed route list of Marketplace's property
// side (contracts/registry/marketplace.json).
package main

import (
	"fmt"
	"os"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/marketplace-service/internal/market"
)

func main() {
	out, err := market.Inventory()
	if err == nil {
		_, err = os.Stdout.Write(out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
