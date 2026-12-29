# Permissions

Canonical account actions require an authenticated account session. Workspace origin adoption also requires authoritative verification and the backend's eligible role and membership rules. A scoped property read requires a current grant on the selected workspace. Business analytics requires the actual `analytics:read` capability for the mapped source property. Owner reports and listing commands require the original owner-domain capabilities. The gateway and domain services authoritatively check the action.

The browser fixture exercises one individual, one representative and one staff workspace. Current backend tests separately exercise revoked company sessions, scoped actions and membership loss. Complete interactive checks for all role, spending, delegation and approval combinations are open.
