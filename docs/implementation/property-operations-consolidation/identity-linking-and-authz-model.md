# Identity linking and workspace authorization

The canonical account is distinct from legal parties and workspace membership. Each source account is identified by its origin and exact original account ID. The same email or UUID in both origins produces separate references. A quarantined reference requires review.

A caller presents a current, signed Owner or Business access token to exchange. The service checks the pinned issuer, origin, account, legacy session, sign-in or step-up freshness, MFA and expiry. Exchange consumes the original token ID once. An explicit enrollment can create a canonical account from an eligible unlinked source. An authenticated user can add the other origin after proving fresh MFA on both source sessions and confirming the link. An account already attached to another canonical account requires separate resolution. The append-only decision records the source account and session, without storing the access token. Canonical refresh tokens are stored as hashes, rotate on use and invalidate their family on replay. Revoking the primary source session invalidates the canonical session. Revoking an attached source session removes access to the workspaces it proves while the primary session remains active.

Workspace import uses the bound source session to find the current legal verification case and reads it back via the existing Verification Service audience. It compares the case ID, decision, subject domain, subject type and subject ID, then rechecks the local records when applying the decision. Personal workspaces require an active Owner account and current identity verification. Corporate workspaces require the selected organisation, current KYB, active workforce membership and role. A representative can establish the workspace. An eligible staff member can adopt an existing workspace with staff scope. Membership readback keeps checking the legal decision, exact membership and source role. Listing, switching and reading a source-backed workspace also require a live bound session for the exact source account and organisation. A new signed Business import updates an active source-backed membership after an authoritative role or membership change, increments its version and writes an audit event. Repeating the same import leaves the version stable. A canonical revocation blocks reimport. A local restriction or expiry takes effect even if a cached workspace list still contains the item.

Features use the signed workspace claim and require explicit property access. A personal or corporate compatibility read translates a canonical property ID to the verified origin ID and rechecks the original session. The source handler still enforces its original business and property policies. Selection does not confer any mandate, corporate approval, ownership consent or Payment permission.

## Canonical sign-in

A person has one identity and one sign-in, through `/api/v1/property-operations/auth/*`. It has an email address, a phone number, one-time codes and a second factor. There are no passwords. The decision and the migration are in [ADR-0016](../../adr/0016-one-passwordless-identity.md).

- The Owner origin keeps the identity: contacts, codes, second factor, locks and rate limits. Canonical sign-in calls that origin's own account route in the same process, through a closed list of paths. Origin tokens stay in the process and are discarded.
- Companies have no credentials. A company account belongs to the person who created the company, accepted an invitation, or proved an earlier company sign-in. It keeps its own ID, so memberships, approvals and history stay as they were.
- A correct code without a second factor returns a set-up token, never a session. The token is stored as a hash, lives 30 minutes, works for the listed set-up steps only and closes when set-up ends.
- A person whose address already had a company sign-in decides whether to attach it, after proving that address and that sign-in's own second factor if it had one. Nothing is attached because two addresses, names or numbers look alike.
- After sign-in the service opens one *managed* origin session for each company in which the person has an active membership (at most 25). No client holds its refresh token. It ends with the canonical session.
- One step-up (`/auth/step-up`) counts for all the person's workspaces, because it proves the same person. Company permissions, independent approval and payment rules still apply separately in each workspace.
- A managed session that an origin revoked stays revoked until the next sign-in.
- `/auth/origin-access` gives the signed-in person a short access token for the earlier `/owner` or `/business` paths.

## Professional work under a canonical session

Work with professionals was refused with 403 because the canonical handler admitted only reviewed property reads and project payment grants, had no rule that tied professional records to a workspace, and did not serve the Professional Services client at all. The refusal was deliberate, so it was replaced by reviewed rules and not removed. Every other unreviewed operation is still refused.

For each request the service proves, in this order:

1. the live canonical session and the workspace signed into its token;
2. one live origin session for exactly that person or that person at that company;
3. each named property: granted to this workspace, currently verified, with one unambiguous origin record;
4. each named appointment, project, sale, data room or due-diligence item: owned by this person or company, on such a property.

Canonical property IDs are then replaced by the origin's. A source ID, a property of another workspace and an unknown ID all answer 404. References spelled in another case or repeated are refused. The origin then applies its own permissions, second factor, independent company approval and payment rules, and Professional Services checks the work again.

Company colleagues work on properties that their representative imported. The representative's evidence proves the property; it gives a colleague no permission. The origin decides from the colleague's own membership and grants.

`services/property-operations-service/internal/app/testdata/professional_work.txt` lists the origin routes that this admits. `TestProfessionalWorkInventory` fails when a route joins or leaves a reviewed family, or when a route with a record in its path does not prove it.

## Candidate route coverage

- Exchange, refresh, link and logout use existing Owner and Business credential proof. Wrong issuer, proof without a second factor, quarantined alias and replay paths are covered.
- Workspace list, switch and property reads bind signed session and workspace claims. Revoked membership and grants take effect on the next request.
- Origin workspace and property adoption require eligible local evidence and a matching authenticated Verification readback.

Workspace adoption and canonical feature coverage remain subject to the live-process evidence matrix. Removing a second factor and account closure remain on the original authenticated paths.
