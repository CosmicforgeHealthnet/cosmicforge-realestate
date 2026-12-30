-- Apply with a migration role in the dedicated Ownesto frontend database.
CREATE TABLE IF NOT EXISTS ownesto_browser_sessions (
  handle bytea PRIMARY KEY CHECK (octet_length(handle) = 32),
  sealed bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  refresh_after timestamptz NOT NULL,
  version bigint NOT NULL DEFAULT 0,
  refreshing_at timestamptz
);
CREATE INDEX IF NOT EXISTS ownesto_browser_expiry ON ownesto_browser_sessions(expires_at);
