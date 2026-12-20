# Consolidation baseline

Verified staging commit `12ede77a2df4c784309bd038a1b513e91fbe387f` after fetching origin. Work is isolated in a separate clean checkout. Existing changes to Provider and Marketplace files remain in the original worktree.

The [baseline evidence](baseline-evidence.json) binds the five successful push workflows, twelve images and fifteen test log hashes to the starting revision. All 1,277 top-level tests, including 46 process tests, passed. The Owner account journey passed through the real Gateway. The local disposable PostgreSQL replay passed Owner registration, concurrent registration, login and gateway token trust checks and the Business authentication boundary. These checks cover the source services before consolidation.

The 41 Owner and 58 Business migration versions are an unchanged source history. The [scope register](requirement-regression-matrix.md) lists all 14 workstreams and 46 required process journeys and points to the pinned source sections. Preserve qualified identity, property and grant references throughout the migration. Original Provider evidence remains linked to its own revision.

The canonical design is recorded in [ADR-0015](../../adr/0015-property-operations-consolidation.md). The target service and mobile app are verified independently while the source configuration is intact. A failed, pending or missing test leaves the corresponding gate open.
