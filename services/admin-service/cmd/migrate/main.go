// Command migrate applies admin_db Goose migrations:
//
//	migrate [up | down-to <version> | status | version]
//	migrate first-supervisor <email>
//
// first-supervisor appoints the first administrator of a new installation.
//
// DATABASE_URL (or DATABASE_URL_FILE) must point at admin_db.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/internal/bootstrap"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/admin-service/migrations"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/migrate"
)

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		if p := os.Getenv("DATABASE_URL_FILE"); p != "" {
			if b, err := os.ReadFile(p); err == nil {
				url = strings.TrimSpace(string(b))
			}
		}
	}
	if args := os.Args[1:]; len(args) == 2 && args[0] == "first-supervisor" {
		id, err := bootstrap.FirstSupervisor(context.Background(), url, args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("appointed", id, "- set up a second factor at the next sign-in")
		return
	}
	if err := migrate.Run(context.Background(), os.Args[1:], url, migrations.FS, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
