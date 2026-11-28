// Command apidocgen writes the property-manager-service contracts generated
// from the route registry. Run from services/property-manager-service.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-manager-service/internal/apidoc"
)

func main() {
	root := filepath.Join("..", "..")
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	col, err := os.ReadFile(filepath.Join(root, apidoc.Collection))
	if err != nil {
		fail(err)
	}
	files, err := apidoc.Generate(col)
	if err != nil {
		fail(err)
	}
	for _, p := range apidoc.SortedKeys(files) {
		full := filepath.Join(root, p)
		if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			fail(err)
		}
		if err = os.WriteFile(full, files[p], 0o644); err != nil {
			fail(err)
		}
	}
	fmt.Printf("apidocgen: wrote %d files\n", len(files))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
