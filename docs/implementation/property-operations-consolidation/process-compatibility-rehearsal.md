# Consolidated process compatibility rehearsal

The local Windows rehearsal ran with the existing cross-platform test fixtures, PostgreSQL 18.4, Redis 8.8 and embedded JetStream. Owner and Business shared the Property Operations API, worker and database. Property Manager, Marketplace and Provider source clients used the canonical internal paths. Legacy origin routes and credentials remained available to the tests. Payment used the test-provider double. Race instrumentation was disabled for this local run.

The working tree was prepared from `12ede77a2df4c784309bd038a1b513e91fbe387f` and checkpointed at `99fae0567879137249bfcec2a8553d52bc83c04d` during the run. The local run included additional counterpart changes. Hosted certification still requires a fresh run bound to one exact final staging revision.

| Existing process test | Observed result |
| --- | --- |
| `TestCrossPlatformBootsEveryOwningService` | Passed in 23.01 seconds. Verified 11 running components and 10 database owners, with no separate Owner or Business processes. |
| `TestVendorArtisanPublicRouteCompatibility` | Passed in 765.67 seconds. Both Provider prefixes, the original finance and assignment identities, signed supplier readback, original-instrument refunds, and corrective maintenance evidence were exercised on the consolidated topology. |
| `TestPMJ10BusinessMaintenanceArtisanRealProcess` | The run reached signed trade estimates and the lost-response scenario. The fault fixture changed only the Business URL while the counterpart required one shared endpoint. The fixture has been updated to proxy the shared endpoint and needs a fresh result. |

The Provider process test sent 100 concurrent stock reservation requests through the gateway. One returned 201 and 99 returned 409. All completed in 224.4053 ms on this fixture. The test also verified that a competing coupon claim preserved a budget of one and that the repair invoice reconciled with exactly one confirmed test transfer.

The first run hit the disposable PostgreSQL cluster's startup limit of 35 connections. Restarting that isolated cluster with a verified 110-connection limit resolved the startup failure. The captured retry log SHA-256 is `a962123e8ae5c5c92c829babad02f10544c45c2516c8cad64afe88111badd393`. The combined command returned exit code 1 because of the Manager fault fixture. The two passing process tests and the remaining failed test are recorded separately.

See [the process fixture guide](../../../tests/e2e/PROPERTY_OPERATIONS.md) for reproduction. The release register keeps the remaining Provider journeys, contention gates, complete counterpart suites and exact staging artifact checks open.
