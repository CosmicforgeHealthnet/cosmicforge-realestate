# Consolidated process fixture

Set `CF_E2E_PROPERTY_OPERATIONS=1` to run existing cross-platform tests against the Property Operations API and worker. The fixture starts the other services as separate real processes. In this mode it builds the combined Property Operations commands in place of the separate Owner and Business executables. It keeps both legacy paths and signed origin identities on the shared upstream. The full cross-service fixture enables the canonical internal paths for Property Manager, Marketplace, Professional Services and Vendor & Artisan. The Owner-focused fixture uses the same consolidated runtime, its original Owner JWKS alias and its original counterpart URLs.

Use a dedicated PostgreSQL instance for this test suite. The fixture creates `property_operations_db` once per selected test and refuses to replace an existing database. It applies the unified migration command and supplies the old test queries with their original search paths. Cleanup stops the fixture processes before dropping the database created for that test.

```bash
cd tests/e2e
CF_E2E_PROPERTY_OPERATIONS=1 CF_REQUIRE_INTEGRATION=1 GOWORK=off \
  go test -race -count=1 -timeout=40m -v \
  -run '^(TestCrossPlatformBootsEveryOwningService|TestCrossServiceCertificationFlows|TestPMJ10BusinessMaintenanceArtisanRealProcess|TestVendorArtisanPublicRouteCompatibility)$' ./...
```

Set `CF_TEST_POSTGRES_URL` to the dedicated test administrator connection before running. Set `CF_TEST_REDIS_ADDR` to the matching test Redis address. The suite supplies local provider doubles. Test scope and assertions for the historical topology remain available with the option off.

To check the original Owner registration, producer events and readiness recovery through that fixture, keep the same environment and select `TestOwnerAccountJourneyThroughGateway`, `TestOwnerConsumesRealProducerEvents` and `TestOwnerRealProcessTracingAndReadinessRecovery`. The process checks use isolated test keys. The Owner fixture pins the candidate and Business test issuers separately from the original Owner JWKS.
