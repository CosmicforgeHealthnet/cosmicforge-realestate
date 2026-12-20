# Identity linking and workspace authorization

The canonical account is distinct from legal parties and workspace membership. Each source account is identified by its origin and exact original account ID. The same email or UUID in both origins produces separate references. A quarantined reference requires review.

A caller presents a current, signed Owner or Business access token to exchange. The service checks the pinned issuer, origin, account, legacy session, sign-in or step-up freshness, MFA and expiry. Exchange consumes the original token ID once. An explicit enrollment can create a canonical account from an eligible unlinked source. An authenticated user can add the other origin after proving fresh MFA on both source sessions and confirming the link. An account already attached to another canonical account requires separate resolution. The append-only decision records the source account and session, without storing the access token. Canonical refresh tokens are stored as hashes, rotate on use and invalidate their family on replay. Revocation of the original source session invalidates the canonical session.

Workspace import uses the bound source session to find the current legal verification case and reads it back via the existing Verification Service audience. It compares the case ID, decision, subject domain, subject type and subject ID, then rechecks the local records when applying the decision. Personal workspaces require an active Owner account and current identity verification. Corporate workspaces require the selected organisation, current KYB, active workforce membership and role. A representative can establish the workspace. An eligible staff member can adopt an existing workspace with staff scope. Membership readback keeps checking the legal decision, exact membership and source role. A local restriction or expiry takes effect even if a cached workspace list still contains the item.

Features use the signed workspace claim and require explicit property access. A personal or corporate compatibility read translates a canonical property ID to the verified origin ID and rechecks the original session. The source handler still enforces its original business and property policies. Selection does not confer any mandate, corporate approval, ownership consent or Payment permission.

## Candidate route coverage

- Exchange, refresh, link and logout use existing Owner and Business credential proof. Wrong issuer, password-only proof, quarantined alias and replay paths are covered.
- Workspace list, switch and property reads bind signed session and workspace claims. Revoked membership and grants take effect on the next request.
- Origin workspace and property adoption require eligible local evidence and a matching authenticated Verification readback.

Workspace adoption and canonical feature coverage remain subject to the live-process evidence matrix. Existing source MFA, staff invitations, recovery and closure remain reachable through their original authenticated paths.
