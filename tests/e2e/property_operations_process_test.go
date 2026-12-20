package e2e

import (
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

var propertyOperationsComponent = component{
	string(platform.PropertyOperationsService), "../../services/property-operations-service", []string{"api", "worker", "migrate"},
}

func consolidatePropertyOperations() bool {
	return os.Getenv("CF_E2E_PROPERTY_OPERATIONS") == "1"
}

func propertyOrigin(service platform.Service) string {
	switch service {
	case platform.IndividualOwnerService:
		return "OWNER"
	case platform.BusinessOperationsService:
		return "BUSINESS"
	default:
		return ""
	}
}

func processService(service platform.Service) platform.Service {
	if consolidatePropertyOperations() && propertyOrigin(service) != "" {
		return platform.PropertyOperationsService
	}
	return service
}

func propertyOperationsTestDatabase(t *testing.T) string {
	t.Helper()
	admin := testkit.PostgresAdminURL(t)
	conn, err := sql.Open("pgx", admin)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Refuse to replace an existing database, even if a fixture failed before.
	if _, err = conn.Exec("CREATE DATABASE property_operations_db"); err != nil {
		t.Fatalf("disposable target database creation failed: %v", err)
	}
	t.Cleanup(func() {
		c, err := sql.Open("pgx", admin)
		if err != nil {
			t.Errorf("connect for fixture cleanup: %v", err)
			return
		}
		defer c.Close()
		if _, err = c.Exec("DROP DATABASE property_operations_db WITH (FORCE)"); err != nil {
			t.Errorf("drop disposable target: %v", err)
		}
	})
	dsn, err := url.Parse(admin)
	if err != nil {
		t.Fatal(err)
	}
	dsn.Path = "/" + platform.PropertyOperationsDatabase
	return dsn.String()
}

func originTestDatabase(t *testing.T, dsn string, origin string) string {
	t.Helper()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("search_path", "po_"+strings.ToLower(origin))
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func scopePropertyOrigin(env map[string]string, origin string, originEnv map[string]string) {
	for k, v := range originEnv {
		switch k {
		case "DATABASE_URL", "HTTP_ADDR", "NATS_SUBJECT_PREFIX", "APP_ENV":
			continue
		}
		env["PROPERTY_OPERATIONS_"+origin+"_"+k] = v
	}
}

func checkConsolidatedTopology(t *testing.T, p *crossEnv) {
	t.Helper()
	candidate := p.internal[platform.PropertyOperationsService]
	if candidate == "" || p.internal[platform.IndividualOwnerService] != candidate ||
		p.internal[platform.BusinessOperationsService] != candidate {
		t.Fatal("origin routes do not share the consolidated API")
	}
	categories := map[string]bool{}
	for _, process := range p.procs {
		name, _, _ := strings.Cut(process.name, " ")
		if propertyOrigin(platform.Service(name)) != "" {
			t.Fatalf("legacy process still running: %s", name)
		}
		categories[name] = true
	}
	databases := map[string]bool{}
	for _, dsn := range p.dbs {
		parsed, err := url.Parse(dsn)
		if err != nil {
			t.Fatal(err)
		}
		databases[parsed.Host+parsed.Path] = true
	}
	if len(categories) != 11 || len(databases) != 10 {
		t.Fatalf("expected 11 runtime components and 10 databases, got %d and %d", len(categories), len(databases))
	}
}
