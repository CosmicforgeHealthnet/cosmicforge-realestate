# Local security and concurrency results

| Scope | Measured result |
| --- | --- |
| Canonical grant reads | 100 simultaneous signed HTTP reads in 102.8542 ms. Scope checks exercised the exact principal and current session. |
| Canonical property adoption | 100 simultaneous real property-adoption requests in 192.6199 ms. Replays converged on one property and one audit event. |
| Provider stock | 100 simultaneous gateway requests in 224.4053 ms. One reservation returned 201, and 99 returned 409. |
| Origin and workspace isolation | The Go module covered exact audience and issuer, fresh MFA, quarantined conflicts, optional enrollment with no grants, refresh reuse, and live revocation. Independently signed mobile and gateway tests exercised both origins and denial after staff suspension. |
| Counterpart safety | Focused tests covered scoped service identity, exact entity and appointment references, current verification, original financial policy, no fallback on missing evidence, and separate private media and notification access. |

The timings are elapsed wall time for individual loopback runs on the development machine. Test data, signed identities and providers were disposable. The successful local Windows process runs used `CF_E2E_NO_RACE=1`. The four original Provider contention gates also passed in the Provider service integration package. Other application contention and race-instrumented final process checks remain in the [journey register](requirement-regression-matrix.md).

[Core suite and limits](core-test-rehearsal.md) · [Real process results](process-compatibility-rehearsal.md)


## Original Provider contention gates

| Scenario and named test | Measured local result |
| --- | --- |
| Stock, `TestMultiSellerCommitments` | 100 requests in 1.7954331 s. One returned 200 and 99 returned 409. |
| Crew, `TestCompanyFieldTeams` | 100 requests in 295.8395 ms. One returned 201 and 99 returned 409. |
| Rental, `TestRentalReservationContention` | 100 requests in 1.6578923 s. One returned 200 and 99 returned 409. |
| Role pause, `TestMultiSellerCommitments` | All 100 attempts blocked, including eight confirmed in flight. No reservation or stock movement. |

These integration tests passed against real disposable PostgreSQL in 33.397 seconds for the package. Log SHA-256 `8d41b18c77e15a8c340dce139ad7362ed4b4ef49cfb9188446b7d46c4887fad4`.

## Consolidated Business contention

Five retained Business integration tests completed in 27.534 seconds against disposable PostgreSQL. There was one legal reservation and price snapshot after two competing holds, one physical room assignment, one approval decision, one invitation and one role revision. The isolated JetStream duplicate test delivered the same encrypted approval notification event on two stream sequences and retained one worker acceptance and one inbox record. The test transport was a recorder. A subsequent sender attempt after staff suspension was suppressed and audited once. Raw log SHA-256 `066d366d2feabe3f6c166e79923bfb02c1b18ac40729c9c761009ab745bfcb8d`.
