import test from "node:test";
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import { Pool } from "pg";
import { sessionStorage } from "./sessions.mjs";
const id = () => randomBytes(32).toString("hex");
test("HTTPS requires private credential storage", () => {
  assert.throws(() => sessionStorage({}, true));
  assert.throws(() =>
    sessionStorage(
      {
        PM_SESSION_KEY: id(),
        PM_SESSION_DATABASE_URL: "postgres://example/db?sslmode=disable",
      },
      true,
    ),
  );
});
const dsn = process.env.PM_TEST_SESSION_DATABASE_URL;
for (const persistent of [false, true])
  test(
    persistent
      ? "two replicas share encrypted state"
      : "local development storage",
    { skip: persistent && !dsn },
    async (t) => {
      const config = persistent
        ? { PM_SESSION_DATABASE_URL: dsn, PM_SESSION_KEY: id() }
        : {};
      const pool = persistent ? new Pool({ connectionString: dsn }) : null;
      if (pool) {
        t.after(() => pool.end());
        await pool.query(
          await readFile(new URL("sessions.sql", import.meta.url), "utf8"),
        );
      }
      const one = sessionStorage(config, persistent);
      const two = persistent ? sessionStorage(config, true) : one;
      t.after(() => one.close());
      if (two !== one) t.after(() => two.close());
      const handle = id(),
        previous = id(),
        state = { until: Date.now() + 3600000, access: id(), refresh: id() };
      await one.sessions.insert(null, previous, state);
      await one.sessions.insert(previous, handle, state);
      assert.equal(await two.sessions.get(previous), undefined);
      assert.deepEqual(await two.sessions.get(handle), state);
      assert.equal(await two.recoveries.get(handle), undefined);
      let rotations = 0;
      const refresh = async (store) =>
        store.sessions.mutate(handle, async (current) => {
          if (current.access !== state.access) return current;
          rotations++;
          await new Promise((resolve) => setTimeout(resolve, 35));
          return { ...current, access: id(), refresh: id() };
        });
      const result = await Promise.all([
        refresh(one),
        refresh(two),
        refresh(one),
      ]);
      assert.equal(rotations, 1);
      assert.deepEqual(result[0], result[2]);
      assert.deepEqual(result[1], result[2]);
      if (pool) {
        const { createHash } = await import("node:crypto");
        const hashed = createHash("sha256")
          .update("ownesto/pm/login/" + handle)
          .digest("hex");
        const { rows } = await pool.query(
          "SELECT sealed FROM pm_browser_sessions WHERE handle=$1",
          [hashed],
        );
        assert.ok(!rows[0].sealed.includes(result[0].refresh));
        await pool.query(
          "UPDATE pm_browser_sessions SET sealed=set_byte(sealed,4,get_byte(sealed,4)#1) WHERE handle=$1",
          [hashed],
        );
        await assert.rejects(two.sessions.get(handle));
      }
      await two.sessions.remove(handle);
      assert.equal(await one.sessions.mutate(handle, () => state), undefined);
      await one.recoveries.insert(null, handle, {
        token: id(),
        until: Date.now() + 60000,
      });
      assert.equal(await two.sessions.get(handle), undefined);
      await two.recoveries.mutate(handle, (current) => ({
        ...current,
        submitted: true,
      }));
      assert.equal((await one.recoveries.get(handle)).submitted, true);
      await two.recoveries.remove(handle);
    },
  );
