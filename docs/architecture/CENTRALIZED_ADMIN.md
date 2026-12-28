# Centralized Admin: prepared, not connected

Real Estate is administered in its own Admin Service
([ADMINISTRATION.md](ADMINISTRATION.md)). It works completely without
CosmicForge Centralized Admin. This page describes the connection that is
ready for later and the exact steps to switch it on.

**State today: off.** `CENTRALIZED_ADMIN_ENABLED` is `false` in every
environment. With it off the interface does not exist (404), nothing is
collected and no key is needed. Connecting is future integration work.

## What was prepared

The Admin Service speaks *Universal Product Admin Protocol v1*, the protocol
of the `centralize-admin` repository (`packages/admin-contracts`,
`packages/service-clients`, `packages/identity-and-permissions`). It is served
by `admin-api` under `/internal/product-admin/v1`, which the public gateway
does not route.

| Need | What answers it |
|---|---|
| Contract and capability list | Signed manifest (Ed25519), built from the same catalogue as the local administration (`contracts/registry/administration.json`) |
| Secure service authentication | `cf-svc-v1` signed requests, 30 seconds of clock difference, every request accepted once |
| Who is acting | `cf-product-delegation+jwt`, at most 60 seconds, bound to the exact request, accepted once |
| Administrative actions | `POST /operations`, each command separately activated, none by default |
| Events and synchronisation | Hourly totals of every record list, numbered without gaps, with acknowledgement and snapshots |
| Audit references | Every request is recorded before it is answered; `GET /audit/{operation}` tells who asked what and how it ended |

Rules that hold when it is on:

- No personal data leaves Real Estate. Only counts are shared.
- A total that could not be counted is `UNAVAILABLE`, never zero.
- A central command has no power of its own. It runs as the Real Estate staff
  account its sender is linked to, through the ordinary route, with that
  person's permissions, the owner's rules and the ordinary audit history.
- The sender must have proved a second factor in the last five minutes.
- Money operations stay proposals: a second person here approves them.
- An incomplete or wrong enrolment connects nothing and is logged.

Two actions cannot be sent centrally because their requests do not fit the
protocol: the platform decision on a company's listing (two identifiers) and
the publication policy (free-form requirements). They are done here.

## How it was checked

`services/admin-service/internal/centraladmin` holds vectors made with the
reference packages. During development the reference `verifyManifest` accepted
our manifest and the reference event registry accepted our events. The
integration tests (`tests/integration/central_test.go`) use a test double of
Centralized Admin. **No real Centralized Admin has been contacted.**

## Steps to connect

People: an operator of Real Estate, and the enrolment owner of Centralized
Admin. Do staging first, completely, then production.

1. Create three secrets, each new for each environment:
   - manifest signing key: `openssl genpkey -algorithm ed25519`
   - service key and delegation key: 32 random bytes each, base64url without
     padding, different from each other.
2. Give Centralized Admin's operator the *public* half of the signing key and
   its key ID (`trusted-signers`), and share the two secret keys through the
   approved secret channel (`endpoints`: `service_auth` and `delegation`).
3. Make the private route. Centralized Admin accepts a Unix socket or TLS 1.3
   with client certificates to a pinned private address. Put that in front of
   `admin-api`; let it pass only `/internal/product-admin/v1/`. Never publish
   the path on the public gateway.
4. Create a staff account for the hourly count (role `COMPLIANCE_AUDITOR`).
5. Set on `admin-api` and `admin-worker` (secrets as `…_FILE`):

   | Variable | Value |
   |---|---|
   | `CENTRALIZED_ADMIN_INSTANCE_ID` | for example `realestate-admin-staging-1` |
   | `CENTRALIZED_ADMIN_SIGNING_KEY_ID`, `CENTRALIZED_ADMIN_SIGNING_KEY` | the signing key and its name |
   | `CENTRALIZED_ADMIN_SERVICE_KEYS` | `{"<key id>":{"service_id":"hq-product-integration-core","key_b64url":"…","not_after":"…"}}` |
   | `CENTRALIZED_ADMIN_DELEGATION_KEYS` | `{"<key id>":{"key_b64url":"…","not_after":"…"}}` |
   | `CENTRALIZED_ADMIN_COLLECTOR_ACCOUNT` | the account of step 4 |
   | `CENTRALIZED_ADMIN_MANIFEST_REVISION` | `1`; raise it whenever the manifest changes |
   | `CENTRALIZED_ADMIN_MARKET` | `NG` unless told otherwise |
   | `CENTRALIZED_ADMIN_COMMANDS` | empty |
   | `CENTRALIZED_ADMIN_ENABLED` | `true` |

6. Restart, then check `GET /health/ready` over the private route and that the
   log has no "Centralized Admin stays disconnected".
7. In Centralized Admin: request the integration, verify identity, validate the
   contract, review the policy, approve the datasets, certify staging, approve.
   Its own rules require different people for some of these steps.
8. Subscribe to the datasets and watch two hourly counts arrive.
9. Commands, only when wanted and authorised: list single command IDs in
   `CENTRALIZED_ADMIN_COMMANDS`, raise the manifest revision, and link each
   person with `POST /api/v1/admin/staff/{id}/central-identity`.
   Centralized Admin itself still answers every command with `DISABLED` in its
   current phase.

**Change a key:** add the new key beside the old one, let the other side
switch, remove the old one. **Disconnect:** set `CENTRALIZED_ADMIN_ENABLED` to
`false` and restart; nothing else changes.
