# Vendor and Artisan backend certification

**Verdict  PARTIAL**

The recorded evidence covers development checkpoints. A release must have a single staging SHA with all internal requirements and journeys accepted and all five gates successful. No release, host change or activation is recorded here.

## Review evidence

- The [specification](../../specifications/vendor-artisan-master-backend-v1.1.md) defines 56 sections. The [working matrix](../vendor-artisan-requirements-matrix.json) and [clause index](acceptance-clauses.json) record source text, mapped files and tests. The [current counts](../vendor-artisan-inventory.json) are regenerated with the implementation.
- The [process record](cross-service-certification.md) distinguishes joined tests, earlier isolated runs and checks with signed doubles. The [load report](load-results.md) lists measured contention. The [migration guide](migration-and-rollback.md) identifies the restored records. Review incomplete journeys in the [human report](../vendor-artisan-requirements-matrix.md).
- [Service ownership](../../adr/0014-vendor-artisan-service-boundary.md), [transferred responsibilities](transfer-register.md), [compatibility](../../architecture/VENDOR_ARTISAN_COMPATIBILITY.md), [database definitions](database-catalogue.md), [interfaces](api-event-worker-inventory.md), [transitions](state-machines.md), [privacy](security-and-privacy.md) and [money](financial-policies.md) define the operating boundary.
- The [staging review](staging-readiness.md) separates external decisions from internal tests. Live credentials, commercial values, deployment and production promotion remain outside this build.

## Reproducible candidate report

From a clean checkout with a read-only GitHub CLI session, run the following against the intended staging commit. Choose a protected evidence directory outside the checkout.

```sh
sha=$(git rev-parse HEAD)
python scripts/ci/provider-evidence.py "$sha" "$EVIDENCE_DIRECTORY"
```

The [collector](../../../scripts/ci/provider-evidence.py) checks push runs for Backend, Contracts, Security, Images and Architecture structure. It verifies the manifest header, compares the digest names with the committed Compose configuration and checks the catalogue checksum. It records run URLs, attempts and conclusions, the manifest checksum, twelve immutable digests and package-specific named test results from Backend artifacts when available. Preserve the resulting SHA-named JSON and digest manifest with the release record. Generating evidence outside the checkout keeps the revision unchanged.

## Conditions still open

Review each incomplete group and journey, including source authority, disputed financial outcomes, branch and role isolation, field access during outages and complete project handover. Reconcile all unexpected queue entries and failures. Verify every required scenario on the final revision. Confirm alias and issuer compatibility before any service rename. No test outcome from a different SHA can replace a final failure or missing result. A green build by itself leaves open requirements unresolved.
