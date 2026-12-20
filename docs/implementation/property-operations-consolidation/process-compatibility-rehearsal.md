# Consolidated process compatibility rehearsal

The local Windows rehearsal ran with the existing cross-platform test fixtures, PostgreSQL 18.4, Redis 8.8 and embedded JetStream. Owner and Business shared the Property Operations API, worker and database. Property Manager, Marketplace and Provider source clients used the canonical internal paths. The focused Manager rerun also started Professional Services with its canonical source setting. Legacy origin routes and credentials remained available to the tests. Payment used the test-provider double. Race instrumentation was disabled for this local run.

The working tree was prepared from `12ede77a2df4c784309bd038a1b513e91fbe387f` and checkpointed at `99fae0567879137249bfcec2a8553d52bc83c04d` during the run. The local run included additional counterpart changes. Hosted certification still requires a fresh run bound to one exact final staging revision.

| Existing process test | Observed result |
| --- | --- |
| `TestCrossPlatformBootsEveryOwningService` | Passed in 23.01 seconds. Verified 11 running components and 10 database owners, with no separate Owner or Business processes. |
| `TestVendorArtisanPublicRouteCompatibility` | Passed in 765.67 seconds. Both Provider prefixes, the original finance and assignment identities, signed supplier readback, original-instrument refunds, and corrective maintenance evidence were exercised on the consolidated topology. |
| `TestPMJ10BusinessMaintenanceArtisanRealProcess` | Passed in 79.28 seconds on a separate rerun. Verified delegated preventive approval, trade estimates, lost completion reply and signed readback after restart, original-price correction, one confirmed refund on the original instrument, redacted Provider readback and assignment-scoped history. |
| `TestCrossServiceCertificationFlows` | All eight subtests passed in 169.22 seconds. The suite exercised Marketplace publication, signed availability and real checkout, verified stay review, Provider maintenance, Manager mandate revocation, Professional evidence and Business milestone approval, Admin dispute decision, and JetStream outage with worker recovery and origin restriction. |

The Provider process test sent 100 concurrent stock reservation requests through the gateway. One returned 201 and 99 returned 409. All completed in 224.4053 ms on this fixture. The test also verified that a competing coupon claim preserved a budget of one and that the repair invoice reconciled with exactly one confirmed test transfer.

The first run hit the disposable PostgreSQL cluster's startup limit of 35 connections. Restarting that isolated cluster with a verified 110-connection limit resolved the startup failure. The captured retry log SHA-256 is `a962123e8ae5c5c92c829babad02f10544c45c2516c8cad64afe88111badd393`. The initial combined command returned exit code 1 because the Manager fault fixture changed only the Business URL, which triggered the independent split-endpoint guard. The repaired fixture proxies all three source URL settings through the same endpoint. The successful focused rerun returned exit code 0. Its log SHA-256 is `87e7ff1d48853aece4b7639a7b7316f70b6bb6d27883c62e2efaf35ea95bde62`.

The broader cross-service run returned exit code 0. Its log SHA-256 is `b3577e982f3a3430dbccb38bf53fcfdc9251cb96e1b33b5d4c19e46629759277`. It used the real local Media, Verification, Admin, Professional Services, Marketplace and Property Operations processes. The fixture injects Marketplace certification as an external-activation fact, and uses a test-provider double for actual payment events.

The corrected Owner-focused process run returned exit code 0. Seven top-level tests passed in 203.631 seconds including process builds. The original account journey, producer events, readiness and tracing, the four Owner functional subtests, personal Manager mandate revocation and the land fit-out and Professional appointment journey all passed. Those fixtures used the real consolidated API and worker, the original Owner JWKS alias and separate Business and canonical issuer pins.

The first run refused to start the Gateway because the Owner-focused fixture omitted its canonical issuer pin. Adding the distinct canonical and Business pins aligned the fixture with the same boundary as the broader cross-platform test. The first log SHA-256 is `a0af26a76305b7ede5d36e9afc35740f677672052b242aa429d194c743bdbe09`. The passing rerun SHA-256 is `872ebea5ed3f26d8b236bbf700da35e6c8c757360d0b0c224bbc5a7a1e14f625`.

Fresh lockfile installs and production builds passed for both web apps using Vite 7.3.8. The Provider log SHA-256 is `b02b8b57d68aca9431eea32c40fd8fe5a25c60a020ac4dea8fd27384adc68fc5`. The Marketplace log SHA-256 is `22218a9925af46e43ca705da58002f15056dcce0c46935871f524eb695726be9`.

See [the process fixture guide](../../../tests/e2e/PROPERTY_OPERATIONS.md) for reproduction. The release register keeps the remaining Provider journeys, contention gates, complete counterpart suites and exact staging artifact checks open.
