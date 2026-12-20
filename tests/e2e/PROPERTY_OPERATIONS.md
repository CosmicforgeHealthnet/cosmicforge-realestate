# Consolidated process fixture

Set `CF_E2E_PROPERTY_OPERATIONS=1` to run existing cross-platform tests against the Property Operations API and worker. The fixture starts the other services as separate real processes. It keeps both legacy paths and signed origin identities on the shared upstream. Property Manager, Marketplace and Vendor & Artisan use the canonical internal paths in this mode.

Use a dedicated PostgreSQL instance for this test suite. The fixture creates `property_operations_db` once per selected test and refuses to replace an existing database. It applies the unified migration command and supplies the old test queries with their original search paths. Cleanup stops the fixture processes before dropping the database created for that test.

```bash
cd tests/e2e
CF_E2E_PROPERTY_OPERATIONS=1 CF_REQUIRE_INTEGRATION=1 GOWORK=off \
  go test -race -count=1 -timeout=40m -v \
  -run '^(TestCrossPlatformBootsEveryOwningService|TestPMJ10BusinessMaintenanceArtisanRealProcess|TestVendorArtisanPublicRouteCompatibility)$' ./...
```

Set `CF_TEST_POSTGRES_URL` to the dedicated test administrator connection before running. Set `CF_TEST_REDIS_ADDR` to the matching test Redis address. The suite supplies local provider doubles. Test scope and assertions for the historical topology remain available with the option off.
