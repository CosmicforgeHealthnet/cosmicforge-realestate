// Single-process development and loopback fixtures only.
import { randomBytes } from "node:crypto";
import { credentials, type Credentials } from "./contracts";
import { checked, gateway, GatewayError, prefix } from "./gateway";

type AccountSession = { tokens: Credentials; refresh?: Promise<Credentials> };
const globalStore = globalThis as typeof globalThis & { ownestoSessions?: Map<string, AccountSession> };
const sessions = globalStore.ownestoSessions ??= new Map();
const live = (timestamp: string, margin = 0) => Date.parse(timestamp) > Date.now() + margin;

export function createSession(tokens: Credentials, previous?: string) {
  if (previous) sessions.delete(previous);
  for (const [key, record] of sessions) {
    if (!live(record.tokens.refresh_token_expires_at)) sessions.delete(key);
  }
  if (sessions.size >= 10_000) throw new GatewayError(503, "SESSION_CAPACITY");
  const key = randomBytes(32).toString("base64url");
  sessions.set(key, { tokens });
  return key;
}

export async function accountToken(key: string | undefined, rejected?: string): Promise<Credentials> {
  const entry = key ? sessions.get(key) : undefined;
  if (!key || !entry) throw new GatewayError(401, "SIGN_IN_REQUIRED");
  if (entry.refresh) return entry.refresh;
  const existing = entry.tokens;
  if (!live(existing.refresh_token_expires_at)) {
    sessions.delete(key);
    throw new GatewayError(401, "SIGN_IN_REQUIRED");
  }
  if (live(existing.access_token_expires_at, 15_000) && existing.access_token !== rejected) return existing;
  entry.refresh = (async () => {
    try {
      const result = checked(credentials, await gateway(prefix + "/auth/refresh", "POST", {
        refresh_token: existing.refresh_token,
      }));
      if (sessions.get(key) !== entry || result.account_id !== existing.account_id ||
          result.session_id !== existing.session_id || result.refresh_token === existing.refresh_token) {
        throw new GatewayError(401, "SIGN_IN_REQUIRED");
      }
      entry.tokens = result;
      return result;
    } catch {
      sessions.delete(key);
      throw new GatewayError(401, "SIGN_IN_REQUIRED");
    } finally {
      entry.refresh = undefined;
    }
  })();
  return entry.refresh;
}

export function removeSession(key?: string) {
  if (!key) return;
  const entry = sessions.get(key);
  sessions.delete(key);
  return entry?.tokens;
}
