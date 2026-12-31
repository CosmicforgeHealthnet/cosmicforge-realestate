# Repository audit

The review checkout advanced to `7eafaa28cce5328533fc3c421a0529c92ed7c5f0` from `origin/staging`. The pull in the OneDrive checkout overlapped existing vendor and marketplace work. Review and changes use a separate staging checkout.

| Surface | Baseline findings | Treatment |
|---|---|---|
| Individual owner Next.js and Flutter | Rich interlinked local workflows, portfolio screens, accessibility conventions, tests and matching Stitch references. Default repositories use fictional data. The persona, money, ownership and workflow transitions are fixtures. | Preserve as review references. Use the same web toolchain and retain test scenarios when implementing gateway journeys. |
| Unified Flutter | Canonical property listing, detail and source mapping, scoped business inventory, workspace selection, denial handling and stale result protection. The account entry still expects an origin and password. | Move the normal entry to canonical passwordless access. Reuse scoped property logic. |
| Business UI | The unified Flutter app has business inventory and membership surfaces. No standalone business web or Flutter source was found in the tracked tree. | Add company capability inside Property Operations. |
| Shared packages | The unified app depends on the mock Owner Flutter package for theme, typography and debug review. Legacy theme and launcher art predate Ownesto v2. Shared TypeScript folders are mostly empty. | Generate brand assets from the v2 package and keep review entry isolated. |
| Client state | The Flutter controller tracks a scope and generation to discard stale results. It has no persistent secure credential store. Mock workspace repositories hold fixture state in memory. | Reuse the generation guard and use explicit credential lifetime handling. |
| API differences | Current gateway uses canonical session and workspace tokens. Owner and Business compatibility operations require origin access. Some historical Flutter tooling references removed password-based fixture runners. | Ground call sites in the current contracts, handler and integration tests. |
| CI and deployment | Baseline GitHub workflows cover repository structure, backend, contracts, images and security. The staged compose candidate is documented separately from an activated environment. | Add client gates and keep preview local until existing approved hosting is verified. |

### Baseline checks

The unified Flutter suite passed 58 existing tests. The legacy Next.js dependency install completed. That lockfile audit reported 14 advisories, including 2 critical. Review dependency applicability and patch status independently before release. Local widget and fixture tests measure client behaviour within their fixture boundaries.

### Coverage gaps at baseline

The retained property readback is substantially ahead of the other integrated client workflows. Initial gaps include native session restoration, ordered account setup, signed-in settings, company invitations on the canonical account, owner portfolio mutations, listing and rental lifecycles, hospitality, evidence upload, professional services, procurement, money, approvals, reports, onboarding guides and web/mobile parity. Device accessibility and staging deployment have separate evidence requirements.

Staging `93abd2e1` adds 89 declarations across Property Operations, Payments, Marketplace, Professional Services and Administration. The inventory now covers 4,960 distinct method and path pairs. The new owner-facing entries include tenant works permissions, property conversations and reviews, guest requests and statement access. Verified `holderSpeaks`, `mountHolderRelations`, `mountWorksPermissions` and grant resolution in the Property Operations service. The customer project surface remains independently authenticated.

Follow-up after 60bd6c54. Production main.dart runs OwnestoApp and PasswordlessEntry. The original origin chooser, sign-in, staff and enrolment screens and HTTP requests used only by historical tests have moved to mobile/test/support/historical. Legacy regression tools now import the loopback-only adapter explicitly.
