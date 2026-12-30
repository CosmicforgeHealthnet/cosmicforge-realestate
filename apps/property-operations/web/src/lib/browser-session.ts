import { createCipheriv, createDecipheriv, createHash, randomBytes } from "node:crypto";
import { setTimeout as delay } from "node:timers/promises";
import { z } from "zod";
import { Pool } from "pg";
import { credentials, type Credentials } from "./contracts";
import { checked, gateway, GatewayError, prefix } from "./gateway";
import * as development from "./development-sessions";

type Store = { db: Pool; secret: Buffer };
const globalStore = globalThis as typeof globalThis & { ownestoBrowserStore?: Store };
const local = new Set(["127.0.0.1", "localhost", "[::1]"]);
const expired = () => new GatewayError(401, "SIGN_IN_REQUIRED");
const unavailable = () => new GatewayError(503, "SESSION_STORE_UNAVAILABLE");

function store(): Store | undefined {
  if (globalStore.ownestoBrowserStore) return globalStore.ownestoBrowserStore;
  const dsn = process.env.OWNESTO_SESSION_DATABASE_URL;
  const key = process.env.OWNESTO_SESSION_KEY;
  if (!dsn && !key && process.env.NODE_ENV !== "production") return undefined;
  if (!dsn || !key || !/^[a-f0-9]{64}$/i.test(key)) throw unavailable();
  const url = new URL(dsn);
  if (!["postgresql:", "postgres:"].includes(url.protocol) || url.hash) throw unavailable();
  const loopback = local.has(url.hostname);
  // Parse only connection fields. Never allow URL options to override TLS or read local files.
  const db = new Pool({
    host: url.hostname.replace(/^\[|\]$/g, ""), port: Number(url.port || 5432),
    database: decodeURIComponent(url.pathname.slice(1)), user: decodeURIComponent(url.username),
    password: decodeURIComponent(url.password), max: 5, idleTimeoutMillis: 10_000,
    connectionTimeoutMillis: 3000, statement_timeout: 3000, query_timeout: 5000,
    ssl: loopback ? false : { rejectUnauthorized: true, ca: process.env.OWNESTO_SESSION_CA },
  });
  db.on("error", () => console.error("Ownesto session pool disconnected"));
  return globalStore.ownestoBrowserStore = { db, secret: Buffer.from(key, "hex") };
}

const handle = (key: string) => createHash("sha256").update(key).digest();
function seal(tokens: unknown, secret: Buffer, id: Buffer) {
  const nonce = randomBytes(12);
  const cipher = createCipheriv("aes-256-gcm", secret, nonce);
  cipher.setAAD(id);
  const ciphertext = Buffer.concat([cipher.update(JSON.stringify(tokens)), cipher.final()]);
  return Buffer.concat([nonce, cipher.getAuthTag(), ciphertext]);
}

function open<T>(record: Buffer, secret: Buffer, id: Buffer, schema:z.ZodType<T>) {
  try {
    const cipher = createDecipheriv("aes-256-gcm", secret, record.subarray(0, 12));
    cipher.setAAD(id);
    cipher.setAuthTag(record.subarray(12, 28));
    const plaintext = Buffer.concat([cipher.update(record.subarray(28)), cipher.final()]);
    return schema.parse(JSON.parse(plaintext.toString("utf8")));
  } catch {
    throw unavailable();
  }
}

// Recovery proofs are isolated from account sessions. Use a distinct AAD
// domain and a fresh nonce for each change. Development has no shared key.
const recoveryDomain = Buffer.from("ownesto/browser/identity-recovery/v1");
const localKey = randomBytes(32);
export function sealRecovery(value: unknown): string {
  return seal(value, store()?.secret ?? localKey, recoveryDomain).toString("base64url");
}
export function openRecovery(cookie: string):unknown {
  if (!/^[a-zA-Z0-9_-]{64,3000}$/.test(cookie)) return null;
  const secret=store()?.secret ?? localKey;
  try {return open(Buffer.from(cookie,"base64url"), secret, recoveryDomain,z.unknown());}
  catch {return null;}
}

export async function createSession(tokens: Credentials, previous?: string) {
  const connection = store();
  if (!connection) return development.createSession(tokens, previous);
  const { db, secret } = connection;
  const key = randomBytes(32).toString("base64url");
  const id = handle(key);
  await db.query(
    `WITH removed AS (
      DELETE FROM ownesto_browser_sessions WHERE handle = $1 OR handle IN (
        SELECT handle FROM ownesto_browser_sessions WHERE expires_at <= now() LIMIT 128
      )
    )
    INSERT INTO ownesto_browser_sessions(handle, sealed, expires_at, refresh_after)
    VALUES ($2, $3, $4, $5::timestamptz - interval '15 seconds')`,
    [previous ? handle(previous) : null, id, seal(tokens, secret, id), tokens.refresh_token_expires_at, tokens.access_token_expires_at],
  );
  return key;
}

export async function accountToken(key: string | undefined, rejected?: string): Promise<Credentials> {
  if (!key || !/^[A-Za-z0-9_-]{43}$/.test(key)) throw expired();
  const connection = store();
  if (!connection) return development.accountToken(key, rejected);
  const { db, secret } = connection;
  const id = handle(key);
  const deadline = Date.now() + 18_000;
  // Commit a single-use claim before calling the gateway. A worker crash cannot
  // cause another replica to replay a possibly consumed refresh token.
  for (let attempt = 0; Date.now() < deadline; attempt++) {
    const { rows: [row] } = await db.query(
      `SELECT sealed, version, refresh_after <= now() AS due, refreshing_at,
         refreshing_at < now() - interval '25 seconds' AS abandoned
       FROM ownesto_browser_sessions WHERE handle = $1 AND expires_at > now()`, [id]);
    if (!row || row.abandoned) throw expired();
    if (row.refreshing_at) {
      await delay(Math.min(500, 60 * (attempt + 1)));
      continue;
    }
    const existing = open(row.sealed, secret, id, credentials);
    if (Date.parse(existing.refresh_token_expires_at) <= Date.now()) throw expired();
    if (!row.due && existing.access_token !== rejected && Date.parse(existing.access_token_expires_at) > Date.now() + 15_000) {
      return existing;
    }
    const claim = await db.query(
      `UPDATE ownesto_browser_sessions SET refreshing_at = now()
       WHERE handle = $1 AND version = $2 AND refreshing_at IS NULL AND expires_at > now()`, [id, row.version]);
    if (!claim.rowCount) continue;
    try {
      const result = checked(credentials, await gateway(prefix + "/auth/refresh", "POST", {
        refresh_token: existing.refresh_token,
      }));
      if (result.account_id !== existing.account_id || result.session_id !== existing.session_id ||
          result.refresh_token === existing.refresh_token) throw expired();
      const saved = await db.query(
        `UPDATE ownesto_browser_sessions SET sealed = $3, expires_at = $4, version = version + 1,
           refreshing_at = NULL, refresh_after = $5::timestamptz - interval '15 seconds'
         WHERE handle = $1 AND version = $2 AND refreshing_at IS NOT NULL AND expires_at > now()`,
        [id, row.version, seal(result, secret, id), result.refresh_token_expires_at, result.access_token_expires_at]);
      if (!saved.rowCount) throw expired();
      return result;
    } catch {
      await db.query("DELETE FROM ownesto_browser_sessions WHERE handle = $1 AND version = $2", [id, row.version]);
      throw expired();
    }
  }
  throw unavailable();
}

export async function removeSession(key?: string) {
  if (!key) return;
  const connection = store();
  if (!connection) { development.removeSession(key); return; }
  await connection.db.query("DELETE FROM ownesto_browser_sessions WHERE handle = $1", [handle(key)]);
}
