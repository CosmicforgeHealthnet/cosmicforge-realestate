# Local security and concurrency results

| Scope | Measured result |
| --- | --- |
| Canonical grant reads | 100 simultaneous signed HTTP reads in 102.8542 ms. Scope checks exercised the exact principal and current session. |
| Canonical property adoption | 100 simultaneous real property-adoption requests in 192.6199 ms. Replays converged on one property and one audit event. |
| Provider stock | 100 simultaneous gateway requests in 224.4053 ms. One reservation returned 201, and 99 returned 409. |
| Origin and workspace isolation | The Go module covered exact audience and issuer, fresh MFA, quarantined conflicts, optional enrollment with no grants, refresh reuse, and live revocation. Independently signed mobile and gateway tests exercised both origins and denial after staff suspension. |
| Counterpart safety | Focused tests covered scoped service identity, exact entity and appointment references, current verification, original financial policy, no fallback on missing evidence, and separate private media and notification access. |

The timings are elapsed wall time for individual loopback runs on the development machine. Test data, signed identities and providers were disposable. The successful local Windows process runs used `CF_E2E_NO_RACE=1`. The remaining stock-related and Provider contention scenarios, crew allocation, rental, role pause, other application contention and race-instrumented final process runs must retain independent evidence in the [journey register](requirement-regression-matrix.md).

[Core suite and limits](core-test-rehearsal.md) · [Real process results](process-compatibility-rehearsal.md)
