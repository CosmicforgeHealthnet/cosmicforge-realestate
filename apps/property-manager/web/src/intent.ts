import { call, Problem } from "./api";
import type { Operations } from "./models";
type Body = Operations["P059"]["body"];
export const uncertain = (state: string) =>
  !["COMMITTED", "CONFLICT", "DENIED"].includes(state);
// Only persist an opaque command key and a fingerprint of a non-secret scope.
// Local storage never receives a payload, OTP or access code.
async function slot(
  actor: string,
  b: { mandate_source: string; mandate_id: string; action: string },
) {
  const data = JSON.stringify([
    actor,
    b.mandate_source,
    b.mandate_id,
    b.action,
  ]);
  const hash = await crypto.subtle.digest(
    "SHA-256",
    new TextEncoder().encode(data),
  );
  return (
    "pm.pending." +
    Array.from(new Uint8Array(hash), (n) =>
      n.toString(16).padStart(2, "0"),
    ).join("")
  );
}
export async function execute(actor: string, b: Body, key: string) {
  const name = await slot(actor, b);
  if (!navigator.locks) throw new Problem(503, "LOCK_UNAVAILABLE");
  return navigator.locks.request(name, async () => {
    const stored = localStorage.getItem(name);
    if (stored) {
      const result = await call("P058", { query: { command_key: stored } });
      const existing = result.items.find(
        (c) =>
          c.command_key === stored &&
          c.actor_account_id === actor &&
          c.action === b.action &&
          c.mandate_source === b.mandate_source &&
          c.mandate_id === b.mandate_id,
      );
      if (existing) {
        const latest = await call("P060", {
          path: { command_id: existing.id },
        });
        if (!uncertain(latest.state)) localStorage.removeItem(name);
        return latest;
      }
      // Reuse the original key even if a concurrent request is still in flight.
      // The server compares the action, target, payload digest and source.
    }
    const intent = stored || key;
    localStorage.setItem(name, intent);
    try {
      const result = await submit(b, intent);
      if (!result.id || result.command_key !== intent)
        throw new Problem(502, "UNVERIFIED_RECEIPT");
      if (!uncertain(result.state)) localStorage.removeItem(name);
      return result;
    } catch (error) {
      if (
        !stored &&
        error instanceof Problem &&
        [400, 403, 404, 422].includes(error.status)
      )
        localStorage.removeItem(name);
      throw error;
    }
  });
}
export async function acknowledge(
  actor: string,
  c: Operations["P060"]["result"],
) {
  if (uncertain(c.state) || c.actor_account_id !== actor) return;
  const name = await slot(actor, c);
  if (localStorage.getItem(name) === c.command_key)
    localStorage.removeItem(name);
}

function submit(b: Body, key: string) {
  const op = (
    {
      SUPPLY_PURCHASE: "P135",
      SUPPLY_RENTAL: "P136",
      SUPPLY_RETURN: "P137",
      SUPPLY_SERVICE: "P138",
    } as const
  )[
    b.action as
      "SUPPLY_PURCHASE" | "SUPPLY_RENTAL" | "SUPPLY_RETURN" | "SUPPLY_SERVICE"
  ];
  if (!op) return call("P059", { body: b, key });
  if (!b.approval_request_id) throw new Problem(409, "APPROVAL_REQUIRED");
  return call(op, {
    key,
    path: { id: b.mandate_id },
    body: {
      mandate_source: b.mandate_source,
      approval_request_id: b.approval_request_id,
      payload: b.payload,
    },
  });
}
