package app

import (
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/domainkit"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
)

func TestOriginSettingsCannotNameADatabase(t *testing.T) {
	const own = "postgres://u@localhost/property_operations_db"
	for _, origin := range []string{"OWNER", "BUSINESS"} {
		t.Setenv("PROPERTY_OPERATIONS_"+origin+"_DATABASE_URL", "postgres://u@localhost/other_db")
		t.Setenv("PROPERTY_OPERATIONS_"+origin+"_DATABASE_URL_FILE", "/dev/null")
		t.Setenv("PROPERTY_OPERATIONS_"+origin+"_MARK", origin)
	}
	for _, origin := range []string{"OWNER", "BUSINESS"} {
		l := originLoader(&domainkit.Config{DatabaseURL: security.NewSecret(own), Environment: "test"}, origin)
		if got := l.Secret("DATABASE_URL", true).Reveal(); got != own || l.String("MARK", "") != origin || l.Err() != nil {
			t.Fatal(origin, "reads", got != own, l.Err())
		}
	}
}
