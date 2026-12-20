package config

import (
	"encoding/json"
	"testing"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/gateway/api-gateway/internal/routing"
	sharedcfg "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/config"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/platform"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/security"
	testkit "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/testing"
)

func TestPropertyOperationsGatewayOptIn(t *testing.T) {
	const (
		endpoint = "http://property-operations-service:8080"
		upstream = "GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL"
		aliases  = "GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS"
		legacy   = "GATEWAY_UPSTREAM_INDIVIDUAL_OWNER_SERVICE_URL"
		registry = "GATEWAY_TRUSTED_ISSUERS"
		prefix   = "/api/v1/property-operations/"
	)
	m := base(t)
	load := func(wantOK bool) *Config {
		t.Helper()
		c, err := Load(sharedcfg.FromMap(m))
		if (err == nil) != wantOK {
			t.Fatalf("want valid=%v, error %v", wantOK, err)
		}
		return c
	}
	if _, ok := routing.Match(load(true).Routes, prefix+"workspaces"); ok {
		t.Fatal("candidate routed by default")
	}
	m[aliases] = "true"
	load(false)
	m[upstream] = endpoint
	load(false)
	var trusted []map[string]any
	if err := json.Unmarshal([]byte(m[registry]), &trusted); err != nil {
		t.Fatal(err)
	}
	add := func(s platform.Service, d platform.Domain) {
		k := testkit.SigningKey(t, string(s)+"-1")
		trusted = append(trusted, map[string]any{"issuer": s, "domain": d, "keys": []map[string]string{{"kid": k.KID, "public_key": security.EncodeEd25519PublicKey(k.PublicKey())}}})
	}
	save := func() {
		b, err := json.Marshal(trusted)
		if err != nil {
			t.Fatal(err)
		}
		m[registry] = string(b)
	}
	add(platform.PropertyOperationsService, platform.DomainPropertyOperations)
	save()
	load(false) // missing corporate authority
	m[aliases] = "false"
	canonical := load(true)
	if _, ok := routing.Match(canonical.Routes, "/api/v1/owner/auth/login"); ok {
		t.Fatal("origin routes enabled without opt-in")
	}
	m[legacy] = "http://old-owner:8080"
	load(false)
	m[aliases] = "true"
	add(platform.BusinessOperationsService, platform.DomainBusinessOperations)
	save()
	load(false) // mixed writers
	delete(m, legacy)
	m["GATEWAY_WEBHOOK_ROUTES"] = "business-channels=business-operations-service"
	routes := load(true).Routes
	for path, svc := range map[string]platform.Service{
		"/api/v1/owner/auth/login":                   platform.IndividualOwnerService,
		"/api/v1/business/auth/login":                platform.BusinessOperationsService,
		"/api/v1/business-operations/auth/login":     platform.BusinessOperationsService,
		"/webhooks/v1/business-channels/provider/id": platform.BusinessOperationsService,
		prefix + "workspaces":                        platform.PropertyOperationsService,
		prefix + "personal/me":                       platform.PropertyOperationsService,
		prefix + "business/organisation":             platform.PropertyOperationsService,
	} {
		r, ok := routing.Match(routes, path)
		if !ok || r.Upstream.String() != endpoint || r.Service != svc {
			t.Fatalf("wrong origin policy %s", path)
		}
	}
	for _, bad := range []string{"ftp://wrong.invalid", endpoint + "/path", endpoint + "?redirect=x", endpoint + "#f", "https://user@unsafe.invalid"} {
		m[upstream] = bad
		load(false)
	}
	m[upstream] = endpoint
	trusted[0]["issuer"] = string(platform.PropertyOperationsService)
	trusted[1]["issuer"] = string(platform.IndividualOwnerService)
	save()
	load(false)
}
