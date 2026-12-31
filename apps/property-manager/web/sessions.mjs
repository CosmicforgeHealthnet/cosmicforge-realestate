// The browser holds only a random opaque reference. Bind ciphertext to the
// application, record type and handle, and serialise rotations across replicas.
import {
  createHash,
  createCipheriv,
  createDecipheriv,
  randomBytes,
} from "node:crypto";
import { Pool } from "pg";

const valid = (id) => typeof id === "string" && /^[0-9a-f]{64}$/.test(id);
const digest = (kind, id) =>
  createHash("sha256")
    .update("ownesto/pm/" + kind + "/" + id)
    .digest("hex");
export function sessionStorage(config, secure) {
  const key = config.PM_SESSION_KEY,
    dsn = config.PM_SESSION_DATABASE_URL;
  if (!dsn && !key && !secure) return localStorageForTests();
  if (!dsn || !/^[0-9a-f]{64}$/i.test(key || ""))
    throw Error("Configure PM_SESSION_DATABASE_URL and PM_SESSION_KEY");
  const url = new URL(dsn);
  if (
    !["postgres:", "postgresql:"].includes(url.protocol) ||
    url.hash ||
    url.search ||
    !url.hostname ||
    url.pathname.length < 2
  )
    throw Error("Invalid session store");
  const local = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
  const pool = new Pool({
    host: url.hostname.replace(/^\[|\]$/g, ""),
    port: Number(url.port || 5432),
    user: decodeURIComponent(url.username),
    password: decodeURIComponent(url.password),
    database: decodeURIComponent(url.pathname.slice(1)),
    max: 8,
    connectionTimeoutMillis: 5000,
    idleTimeoutMillis: 10000,
    ssl: local ? false : { rejectUnauthorized: true },
    application_name: "ownesto-pm-web",
  });
  pool.on("error", () => console.warn("Session connection closed"));
  const secret = Buffer.from(key, "hex");
  function seal(id, record) {
    const nonce = randomBytes(12);
    const enc = createCipheriv("aes-256-gcm", secret, nonce);
    enc.setAAD(Buffer.from(id));
    const data = Buffer.concat([
      enc.update(JSON.stringify(record), "utf8"),
      enc.final(),
    ]);
    return Buffer.concat([nonce, enc.getAuthTag(), data]);
  }
  function open(id, bytes) {
    const dec = createDecipheriv("aes-256-gcm", secret, bytes.subarray(0, 12));
    dec.setAAD(Buffer.from(id));
    dec.setAuthTag(bytes.subarray(12, 28));
    const state = JSON.parse(
      Buffer.concat([dec.update(bytes.subarray(28)), dec.final()]).toString(
        "utf8",
      ),
    );
    return Number.isSafeInteger(state.until) && state.until > Date.now()
      ? state
      : undefined;
  }
  async function transaction(fn) {
    const client = await pool.connect();
    try {
      await client.query("BEGIN");
      const result = await fn(client);
      await client.query("COMMIT");
      return result;
    } catch (error) {
      await client.query("ROLLBACK").catch(() => {});
      throw error;
    } finally {
      client.release();
    }
  }
  async function read(client, id, lock = false) {
    const { rows } = await client.query(
      "SELECT sealed FROM pm_browser_sessions WHERE handle=$1 AND expires_at>now()" +
        (lock ? " FOR UPDATE" : ""),
      [id],
    );
    return rows.length ? open(id, rows[0].sealed) : undefined;
  }
  function store(kind) {
    return {
      async get(handle) {
        if (valid(handle)) return read(pool, digest(kind, handle));
      },
      async remove(handle) {
        if (valid(handle))
          await pool.query("DELETE FROM pm_browser_sessions WHERE handle=$1", [
            digest(kind, handle),
          ]);
      },
      async insert(previous, handle, state) {
        if (
          !valid(handle) ||
          !Number.isSafeInteger(state.until) ||
          state.until <= Date.now()
        )
          throw Error("Invalid session");
        const id = digest(kind, handle);
        await transaction(async (client) => {
          if (valid(previous))
            await client.query(
              "DELETE FROM pm_browser_sessions WHERE handle=$1",
              [digest(kind, previous)],
            );
          await client.query(
            "INSERT INTO pm_browser_sessions(handle,sealed,expires_at) VALUES($1,$2,$3)",
            [id, seal(id, state), new Date(state.until)],
          );
        });
      },
      async mutate(handle, change) {
        if (!valid(handle)) return;
        const id = digest(kind, handle);
        return transaction(async (client) => {
          const state = await read(client, id, true);
          if (!state) return;
          const next = await change(state);
          if (!next || !(next.until > Date.now())) {
            await client.query(
              "DELETE FROM pm_browser_sessions WHERE handle=$1",
              [id],
            );
            return;
          }
          await client.query(
            "UPDATE pm_browser_sessions SET sealed=$2,expires_at=$3 WHERE handle=$1",
            [id, seal(id, next), new Date(next.until)],
          );
          return next;
        });
      },
    };
  }
  const clean = setInterval(
    () =>
      pool
        .query(
          "DELETE FROM pm_browser_sessions WHERE handle IN (SELECT handle FROM pm_browser_sessions WHERE expires_at<=now() ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED)",
        )
        .catch(() => console.warn("Session cleanup unavailable")),
    60000,
  );
  clean.unref();
  return {
    sessions: store("login"),
    recoveries: store("recovery"),
    async close() {
      clearInterval(clean);
      await pool.end();
    },
  };
}

function localStorageForTests() {
  const local = () => {
    const data = new Map(),
      pending = new Map();
    const clean = setInterval(() => {
      for (const [id, state] of data)
        if (state.until <= Date.now()) data.delete(id);
    }, 60000);
    clean.unref();
    return {
      async get(id) {
        const state = data.get(id);
        return state?.until > Date.now() ? { ...state } : undefined;
      },
      async remove(id) {
        data.delete(id);
      },
      async insert(previous, id, state) {
        data.delete(previous);
        data.set(id, { ...state });
      },
      async mutate(id, change) {
        const operation = (pending.get(id) || Promise.resolve())
          .catch(() => {})
          .then(async () => {
            const state = data.get(id);
            if (!state || !(state.until > Date.now())) return;
            const next = await change({ ...state });
            if (data.get(id) !== state) return;
            if (!next || !(next.until > Date.now())) {
              data.delete(id);
              return;
            }
            data.set(id, { ...next });
            return next;
          });
        pending.set(id, operation);
        try {
          return await operation;
        } finally {
          if (pending.get(id) === operation) pending.delete(id);
        }
      },
      close() {
        clearInterval(clean);
        data.clear();
      },
    };
  };
  const sessions = local(),
    recoveries = local();
  return {
    sessions,
    recoveries,
    async close() {
      sessions.close();
      recoveries.close();
    },
  };
}
