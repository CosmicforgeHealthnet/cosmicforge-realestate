import type { Operations, Result } from "./models";
import { anonymous } from "./models";
import { useEffect, useState } from "react";
export type Ref = keyof Operations;
export type Args<K extends Ref> = {
  path?: Operations[K]["path"];
  query?: Operations[K]["query"];
  body?: K extends "P027" | "P028" | "P030"
    ? Omit<Operations[K]["body"], "recovery_token">
    : Operations[K]["body"];
  key?: string;
  actor?: string;
  recoveryId?: string;
};
export class Problem extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    readonly retryAfter = 0,
  ) {
    super(
      code === "PAYOUT_REVIEW"
        ? "Check Payouts before continuing. This request may already be recorded. Refresh to see the latest status."
        : code === "RECOVERY_CHANGED"
          ? "This recovery changed in another tab. Return to sign in and check the existing recovery before continuing."
          : code === "TOO_MANY_HIGHLIGHTS"
            ? "Keep up to ten highlights, one per line."
            : code === "DOCUMENT_NOT_READY"
              ? "The PDF is being prepared or checked. Try the download again shortly."
              : code === "DOCUMENT_FAILED"
                ? "Your submitted report is safe. The PDF could not be prepared. Contact support with the report reference."
                : code === "OUTSIDE_RELATION_PERIOD"
                  ? "Choose a window that fits the visit and ends in the future."
                  : code === "INCIDENT_OUTSIDE_COVER"
                    ? "Choose a past incident during the policy period."
                    : code === "ABOVE_COVERAGE"
                      ? "Enter a positive amount within the policy cover."
                      : code === "CLOSURE_BLOCKED"
                        ? "Resolve open obligations and handovers before closing your account."
                        : code === "INVALID_RECOVERY"
                          ? "Your recovery session has expired or is unavailable. Request a new code."
                          : code === "EVIDENCE_NOT_READY"
                            ? "The security scan is still in progress. Try submitting again shortly."
                            : code === "NO_SCOPES"
                              ? "Choose at least one permission."
                              : code === "STEP_UP_REQUIRED"
                                ? "Confirm your identity with a security code first."
                                : code === "CONTACT_NOT_CONFIRMED"
                                  ? "Verify this address or phone with a new code."
                                  : code === "KEYS_IN_CUSTODY"
                                    ? "Return or account for all keys before finishing this item."
                                    : code === "BALANCES_OPEN"
                                      ? "Payment still shows unsettled fees. Check Finance before continuing."
                                      : code === "OPEN_TASKS_REMAIN"
                                        ? "Close or cancel outstanding field tasks first."
                                        : code === "VERSION_CONFLICT"
                                          ? "This record changed. Reload and review it before continuing."
                                          : status === 401
                                            ? "Your session has ended. Sign in again."
                                            : status === 403
                                              ? "You don’t have access in this workspace."
                                              : status === 404
                                                ? "This record is unavailable."
                                                : status === 429
                                                  ? "Too many attempts. Please wait before trying again."
                                                  : status === 409
                                                    ? "The record has changed. Check its current status."
                                                    : status === 400 ||
                                                        status === 422
                                                      ? "Check your entries and try again."
                                                      : "Unable to confirm the result. Check your connection and refresh.",
    );
  }
}
// Bind authenticated actions to the account that opened this tab. The
// server still derives the account and all permissions from its session.
let actor: string | undefined;
export const boundAccount = () => actor;
export function bindAccount(id?: string) {
  actor = id;
}
export async function call<K extends Ref>(
  ref: K,
  args: Args<K> = {},
  signal?: AbortSignal,
): Promise<
  K extends "P035"
    ? { authenticated: true }
    : K extends "P031"
      ? Omit<Result<"P031">, "recovery_token"> & { recovery_id: string }
      : K extends "P029"
        ? Result<"P029"> & { recovery_id: string; attached: string[] }
        : Result<K>
> {
  const r = await fetch("/session/" + ref, {
    signal,
    method: "POST",
    headers: { "Content-Type": "application/json", "X-Ownesto": "manager" },
    body: JSON.stringify(
      !anonymous.includes(ref) && actor
        ? { ...args, actor: args.actor ?? actor }
        : args,
    ),
  });
  if (r.status === 204) return {} as never;
  const v = await r.json();
  if (!r.ok) {
    if (r.status === 401 && !anonymous.includes(ref))
      window.dispatchEvent(new Event("expired"));
    const retry = r.headers.get("Retry-After") ?? "";
    const delay = /^[0-9]+$/.test(retry)
      ? Number(retry)
      : Math.ceil((Date.parse(retry) - Date.now()) / 1000);
    throw new Problem(
      r.status,
      v.error?.code,
      r.status === 429 && delay > 0 && delay <= 86400 ? delay : 0,
    );
  }
  if (!v.data || typeof v.data !== "object")
    throw new Problem(502, "INVALID_RESPONSE");
  return v.data;
}
export function useRead<K extends Exclude<Ref, "P035">>(
  ref: K,
  args: Args<K>,
  epoch: number,
  active = true,
) {
  const key = JSON.stringify(args);
  const [attempt, set] = useState(0);
  const id = [ref, key, epoch, attempt, active].join("|");
  const [state, save] = useState<{
    id: string;
    data?: Result<K>;
    code?: string;
    error?: string;
  }>({ id: "" });
  useEffect(() => {
    if (!active) return;
    const c = new AbortController();
    call(ref, JSON.parse(key), c.signal)
      .then((data) => {
        if (!c.signal.aborted) save({ id, data: data as Result<K> });
      })
      .catch((e) => {
        if (!c.signal.aborted)
          save({
            id,
            error: message(e),
            code: e instanceof Problem ? e.code : undefined,
          });
      });
    return () => c.abort();
  }, [id, ref, key, active]);
  return { ...(state.id === id ? state : {}), retry: () => set((n) => n + 1) };
}
export const message = (e: unknown) =>
  e instanceof Problem
    ? e.message
    : "Connection interrupted. Check the latest status before repeating an action.";
export const label = (v: string) =>
  v
    .toLowerCase()
    .replaceAll("_", " ")
    .replaceAll(".", " ")
    .replace(/^./, (s) => s.toUpperCase());
export const date = (v: string) =>
  new Date(v).toLocaleString(undefined, {
    dateStyle: "medium",
    timeStyle: "short",
  });
export function money(value: number, code: string) {
  if (!Number.isSafeInteger(value) || !/^[A-Z]{3}$/.test(code))
    return "Unavailable";
  const f = new Intl.NumberFormat(undefined, {
    style: "currency",
    currency: code,
    currencyDisplay: "code",
  });
  const digits = f.resolvedOptions().maximumFractionDigits ?? 2;
  const factor = 10n ** BigInt(digits),
    abs = BigInt(Math.abs(value));
  return (
    (value < 0 ? "−" : "") +
    f
      .formatToParts(abs / factor)
      .map((p) =>
        p.type === "fraction"
          ? (abs % factor).toString().padStart(digits, "0")
          : p.value,
      )
      .join("")
  );
}

// Signed versions can predate explicit minor-unit labels. Format only the
// service's known calculation grammar, keeping the underlying digest intact.
export function priceFormula(formula: string | undefined, code: string) {
  if (!formula) return "";
  const fixed =
    /^((?:\d+ × )?\d+(?: \+ (?:\d+ × )?\d+)*) = (\d+) ([A-Z]{3})(?: minor units)?$/.exec(
      formula,
    );
  if (fixed) {
    if (fixed[3] !== code) return "Currency mismatch";
    const terms = fixed[1]
      .split(" + ")
      .map((part) =>
        part.replace(/\d+$/, (value) => money(Number(value), code)),
      );
    return terms.join(" + ") + " = " + money(Number(fixed[2]), code);
  }
  if (/^\d+ bp × /.test(formula))
    return formula.replace(
      /(minimum|cap) (\d+)(?: ([A-Z]{3}) minor units)?/g,
      (_, kind, value, currency) =>
        currency && currency !== code
          ? "Currency mismatch"
          : kind + " " + money(Number(value), code),
    );
  return formula;
}
