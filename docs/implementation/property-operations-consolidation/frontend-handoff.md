# Property Operations mobile handoff

For David and the design team · PO-12 · implementation review

The [Flutter application](../../../apps/property-operations/mobile) provides one entry point for verified individual and business memberships. The working screens cover source sign-in and registration, secondary authentication, account linking, workspace selection, property search and details, verification information, the signed-in member’s role and appearance. Both origin apps keep their existing APIs. No real account data is bundled.

**Review status.** The client and its local tests are available. Phone-widget tests use synthetic data. Wire tests use a loopback HTTP fixture with scripted replies. A separate [local Gateway target](../../../apps/property-operations/mobile/tool/local_gateway_test.dart) requires an ephemeral, seeded stack. Those first two checks do not prove the third. Release packaging, physical-device behavior, signed gateway interoperability and final visual approval remain separate acceptance steps.

## What to open

- [Screen, API and permission matrix](screen-api-permission-matrix.md) covers the request sequence, response fields and access conditions. Its [operation index](screen-api-permission-index.csv) includes all 430 Owner and 1,082 Business public operations in the pinned source inventory.
- [Device and account migration](device-account-mapping.md) describes the two sign-in proofs, workspace isolation and behavior after conflicting or expired authority.
- [Postman examples](mobile-examples.postman_collection.json) contain individual public requests for disposable local fixtures. All variables start empty. They supplement the [repository collection](../../../postman/CosmicForge_RealEstate.postman_collection.json).
- [Original Owner web and mobile screen coverage](../../../apps/individual-owner/docs/SCREEN_COVERAGE.csv), [Owner API mapping](../../../apps/individual-owner/docs/API_MAPPING.md) and [implementation report](../../../apps/individual-owner/docs/IMPLEMENTATION_REPORT.md) retain their original scope. The existing web reference and mock workflows remain unchanged.
- [Run the targets and checks](../../../apps/property-operations/mobile/README.md).

## Review sequence

1. Start the regular build with no configured endpoint. Entering credentials should surface the configuration message. No sign-in method silently selects the other account source.
2. With a disposable source fixture, choose Individual Owner or Business Operations. A challenge must be completed before exchange. The unchecked account-creation option allows first-time creation only after source verification. A pending email or draft organisation is displayed separately from workspace authorization.
3. Choose a listed workspace. On an individual membership, open Properties and filter by ID or status. Open one record to request fresh canonical state. The separate detail action requests only the corresponding personal or business feature. Compare the canonical revision to the source revision without treating them as one counter.
4. Switch to a business membership. The previous record list, text query, detail selection, drafts and upload references disappear. Organisation displays the current role and membership revision. It cannot change staffing permissions.
5. On the picker, choose **Link my other sign-in**. Complete the other sign-in and review the unchecked consent. Cancel once, then use an authorized fixture to confirm. Only a confirmed response starts a new membership read. An empty list is a valid result.
6. In a separate debug run, open the original Owner review target, visit Properties, open a fictional record, go back and search for Insurance. The review entry is visibly marked DEMO. Its fixture IDs never enter the gateway client.

## Remaining design and product decisions

The shared theme reuses the Owner typography, light and dark palettes and components. Approve visual hierarchy for mixed portfolios, long names, verification states, consent, denied actions, empty workspaces and partial connectivity. Check actual device text scale, screen-reader focus, app-switcher privacy and launcher branding before release.

Verified workspace import requires a proof bound to this session. Invitation acceptance remains an informational screen until its canonical write contract is connected. It cannot submit data or display success. The operation index records intended destinations for future work. Finance, reports, staff administration, maintenance, hospitality, evidence upload and other indexed business workflows still need scoped interactive clients. Existing fictional Owner workflows remain available for design review only.

No native push transport, external sign-on, verification provider, payment rail, document upload or production entitlement has been activated. The authenticated push stream is injectable. Real device registration, message authenticity and revocation delivery still need platform integration. Property Manager remains independently authenticated through a verified mandate. No new PM sign-in or cross-domain role is implied by these screens.
