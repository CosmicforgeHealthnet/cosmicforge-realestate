# Account and device continuity

These rules cover the [Property Operations app](../../../apps/property-operations/mobile) and its [API matrix](screen-api-permission-matrix.md). Source evidence, conflict review and authoritative imports remain server operations. A device can request a flow but cannot grant access.

| Existing source | Mobile transition | Authority retained |
|---|---|---|
| Individual Owner | Choose Individual Owner, use the existing sign-in, confirm the registered contact if needed and complete offered MFA. Exchange only the resulting access proof. | Source session, verification, role and original IDs remain with Owner. A pending email or unverified contact never supplies property rights. |
| Business Operations | Sign in to Business, complete MFA and choose one active organisation from the signed account’s current memberships. Only the newly scoped proof can continue the picker flow. | Business retains staff, effective dates, permissions, representative authority and KYB. The organisation ID cannot be substituted for a canonical workspace ID. |
| More than one Business employer | Sign out, sign in with fresh Business MFA and choose the other active organisation before exchange. | Each Business proof is bound to the selected organisation. A workspace switch cannot supply another company’s proof. Branch and role rights remain independent. |
| First canonical account | Explicitly select creation during source sign-in. The server requires fresh proof and may reject quarantined or conflicting identity. | A new account starts with zero implied workspace or property grants. The chooser can stay empty. |
| Another source login | Use Link my other sign-in from the chooser. Authenticate independently with the opposite source. Read and accept the unchecked consent. Link only with the current canonical bearer and the fresh secondary proof. | Matching names, phone numbers and emails have no linking authority. A missing, disputed or stale proof cannot create a second membership. |
| Verified source workspace | Choose an available workspace import. The only supplied identity hint is the bound origin. Read memberships again and explicitly switch. | The server performs identity or KYB readback and verifies current source authority. Representatives establish the workspace. Active staff can join only an existing verified workspace. The server derives the role and applies all original grants. |
| New invited staff | Select Accept an invitation from sign-in. Enter the code, a display name and a new password. Confirm staff acceptance, then sign in to Business. | Only a pending invitation for a provisional account permits password creation. The receipt is separate from authentication. |
| Existing invited staff | Sign in to Business and complete the login challenge. Select Accept an invitation before choosing an organisation. Enter only the code. | An existing account needs its own Business proof. A canonical or Owner bearer cannot stand in. Acceptance discards the proof and requires a fresh login. |
| Business two-step setup | After a password-only login, set up an authenticator before selecting an organisation. Use a second device for setup and save the single-use recovery codes privately. Sign in again with a fresh challenge. | Business validates the current password and the authenticator code. Confirmation ends other Business sessions. Leaving the app clears setup data, including the recovery codes. |
| Property Manager | Continue in the PM product using its established sign-in and mandate. | PM appointments, fees and relationship evidence do not imply Owner or Business credentials. |
| Existing Owner mock or web state | Keep using the separate original mock target for visual review. Start the regular app with a fresh sign-in. | No import of fictional records, legacy browser storage, autofill secrets or existing device trust. |

## Storage and navigation

The production entry uses only volatile session and workspace state. Restarting requires a new sign-in. Original refresh tokens are never forwarded to the canonical exchange. Account, challenge, bearer and refresh values are excluded from diagnostic strings and the app has no request logger. Logout clears local access first. It reports uncertainty when canonical revocation is unconfirmed. Revoking the canonical session has no implied effect on other independently signed-in devices or source sessions.

Each workspace selection creates a new in-memory scope identified by account and workspace. Switching invalidates the previous scope before loading new memberships. Late responses from earlier sessions cannot install data. Search text, property list, selected record and filtered details are cleared along with any volatile draft or upload references. Current builds do not persist offline records or queue writes. Future persistent stores need encryption, key lifecycle and a composite account, workspace and permission-revision namespace plus a tested purge path before rollout.

Only `cosmicforge-po://workspace/{workspace_id}/{area}` is accepted. Areas are `dashboard`, `properties`, `verification`, `organisation` and `settings`. The organisation route requires a business workspace. IDs must be canonical, lowercase UUIDv7. Query strings, fragments, credentials, encoded path segments and unknown actions are rejected. Links request navigation only. A different workspace requires a new membership read and explicit confirmation.

The optional authenticated push adapter expects `recipient_account_id` and `link`. The app drops messages for unknown accounts or after logout. No device push endpoint, remote transport or background token is configured. A real adapter must authenticate messages and avoid sensitive notification previews before passing them to the app.

## Recovery checks

- A network failure during a read clears the pending result. The user can retry on the same permitted scope.
- A denied property or stale grant removes the selection and workspace. A revoked session or conflicting identity returns to sign-in.
- A missing refresh response forces a new login. A spent refresh token is never retried. A rotated session reselects its workspace and requires the prior membership revision before replaying a read.
- Backgrounding covers an active workspace and invalidates its scope. Returning to the foreground rechecks membership. Interrupted sensitive login or linking steps require starting again.
- Recheck permissions at every server operation. Current navigation, stored IDs and previously accepted pushes have no authority over future decisions.
