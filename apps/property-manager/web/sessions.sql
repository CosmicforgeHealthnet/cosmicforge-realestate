-- Browser credentials only. Apply to a private, dedicated PM web database.
CREATE TABLE IF NOT EXISTS pm_browser_sessions (
  handle text PRIMARY KEY CHECK (handle ~ '^[0-9a-f]{64}$'),
  sealed bytea NOT NULL,
  expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS pm_browser_expiry ON pm_browser_sessions (expires_at);
