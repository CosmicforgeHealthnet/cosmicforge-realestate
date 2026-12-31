import { createStore, get, set, del, keys } from "idb-keyval";
import { call, Problem } from "./api";
import { scannedMedia, type MediaTicket } from "./evidence";
import type { Operations, Result } from "./models";
type Task = Result<"P076">;
type Operation = Operations["P147"]["body"]["operations"][number];
type Photo = { url: string; ticket: MediaTicket | null };
type Pending = { record: Operation; photo?: Photo };
type State =
  | "Saved locally"
  | "Awaiting upload"
  | "Confirmed"
  | "Requires reconciliation"
  | "Rejected";
export type Visit = {
  workspace: string;
  id: string;
  title: string;
  version: number;
  state: string;
  expires: number;
  inspection?: Task["inspection"];
  kind: string;
  queue: Pending[];
  status: State;
  reference?: string;
  reason?: string;
};
type Sealed = { iv: Uint8Array<ArrayBuffer>; data: ArrayBuffer };
const db = createStore("pm-field-v1", "visits");
const encoder = new TextEncoder();
const invalid = () => new Problem(409, "VERSION_CONFLICT");
const fieldKey = async (scope: string) => {
  const id = "key/" + scope;
  const key = await get<CryptoKey>(id, db);
  if (key) return key;
  const fresh = await crypto.subtle.generateKey(
    { name: "AES-GCM", length: 256 },
    false,
    ["encrypt", "decrypt"],
  );
  await set(id, fresh, db);
  return fresh;
};
export function fieldBook(actor: string, firm: string) {
  const scope = actor + "/" + firm,
    prefix = "task/" + scope + "/";
  const lock = <T>(fn: () => Promise<T>) =>
    navigator.locks.request("pm-field/" + scope, fn);
  const load = async (id: string) => {
    const key = prefix + id,
      sealed = await get<Sealed>(key, db);
    if (!sealed) return;
    const bytes = await crypto.subtle.decrypt(
      { name: "AES-GCM", iv: sealed.iv, additionalData: encoder.encode(key) },
      await fieldKey(scope),
      sealed.data,
    );
    const visit = JSON.parse(new TextDecoder().decode(bytes)) as Visit;
    if (visit.id !== id) throw invalid();
    // Older encrypted records were keyed by the selected workspace, even
    // when an all-work task belonged to a different firm. Recheck before use.
    if (visit.workspace === undefined) {
      const current = await call("P076", { path: { task_id: id }, actor });
      if (
        current.id !== id ||
        current.assignee_id !== actor ||
        (current.firm_id ?? "") !== firm
      )
        return;
      visit.workspace = firm;
      await persist(visit);
    }
    if (visit.workspace !== firm) throw invalid();
    return visit;
  };
  async function persist(v: Visit) {
    const key = prefix + v.id,
      iv = crypto.getRandomValues(new Uint8Array(12));
    const data = await crypto.subtle.encrypt(
      { name: "AES-GCM", iv, additionalData: encoder.encode(key) },
      await fieldKey(scope),
      encoder.encode(JSON.stringify(v)),
    );
    await set(key, { iv, data }, db);
  }
  async function list() {
    const ids = (await keys<string>(db)).filter((k) => k.startsWith(prefix));
    const entries: Visit[] = [];
    for (const key of ids) {
      const v = await load(key.slice(prefix.length));
      if (!v) continue;
      if (
        Date.now() >= v.expires &&
        !v.queue.length &&
        v.status === "Saved locally"
      ) {
        await del(key, db);
        continue;
      }
      entries.push(v);
    }
    return entries;
  }
  const save = (task: Task) =>
    lock(async () => {
      if (
        (task.firm_id ?? "") !== firm ||
        task.assignee_id !== actor ||
        !["IN_PROGRESS", "ASSIGNED", "REWORK"].includes(task.state) ||
        !Number.isSafeInteger(task.version)
      )
        throw invalid();
      const old = await load(task.id);
      if (old?.queue.length || (!old && (await list()).length >= 20))
        throw invalid();
      const { id, title, version, state, kind, inspection } = task;
      await persist({
        id,
        title,
        workspace: firm,
        version,
        state,
        kind,
        inspection,
        queue: [],
        expires: Date.now() + 43200000,
        status: "Saved locally",
      });
    });
  const enqueue = (
    id: string,
    op: "TASK_START" | "TASK_EVIDENCE" | "INSPECTION_RESPONSE" | "TASK_SUBMIT",
    payload?: Record<string, unknown>,
    photo?: Photo,
  ) =>
    lock(async () => {
      const v = await load(id);
      if (
        !v ||
        Date.now() >= v.expires ||
        !["Saved locally", "Awaiting upload"].includes(v.status) ||
        v.queue.length >= 100
      )
        throw invalid();
      const q = v.queue,
        i = v.inspection;
      if (q.some((o) => ["TASK_START", "TASK_SUBMIT"].includes(o.record.op)))
        throw invalid();
      switch (op) {
        case "TASK_START":
          if (q.length || !["ASSIGNED", "REWORK"].includes(v.state))
            throw invalid();
          break;
        case "TASK_SUBMIT":
          if (
            q.length ||
            v.state !== "IN_PROGRESS" ||
            (v.kind === "INSPECTION" && !i?.finished_at)
          )
            throw invalid();
          break;
        case "TASK_EVIDENCE":
          if (
            !photo ||
            !["REWORK", "IN_PROGRESS"].includes(v.state) ||
            q.filter((o) => o.photo).length >= 3
          )
            throw invalid();
          break;
        case "INSPECTION_RESPONSE": {
          const item = i?.items.find((k) => k.key === payload?.item_key);
          if (
            v.state !== "IN_PROGRESS" ||
            !item ||
            !i ||
            i.finished_at ||
            i.responses.some((r) => r.item_key === item.key) ||
            q.some(
              (o) =>
                (o.record.payload as { item_key?: string })?.item_key ===
                item.key,
            )
          )
            throw invalid();
          break;
        }
        default:
          throw invalid();
      }
      q.push({
        record: {
          task_id: id,
          op,
          expected_version: v.version,
          client_op_id: crypto.randomUUID(),
          recorded_at: new Date().toISOString(),
          payload,
        },
        photo,
      });
      await persist({ ...v, status: "Awaiting upload" });
    });
  const sync = (progress: (s: string) => void, signal: AbortSignal) =>
    lock(async () => {
      for (const v of await list()) {
        if (v.status !== "Awaiting upload") continue;
        while (v.queue.length) {
          signal.throwIfAborted();
          const pending = v.queue[0],
            { record, photo } = pending,
            key = record.client_op_id;
          if (photo) {
            progress("Checking assignment…");
            let live: Task | undefined;
            try {
              live = await call(
                "P076",
                { path: { task_id: v.id }, actor },
                signal,
              );
            } catch (e) {
              // A denied visit must not block other assignments. Keep a
              // temporary transport failure retryable with the original key.
              if (!(e instanceof Problem) || ![403, 404].includes(e.status))
                throw e;
            }
            if (
              !live ||
              live.id !== v.id ||
              (live.firm_id ?? "") !== firm ||
              live.assignee_id !== actor ||
              live.version !== v.version ||
              !["IN_PROGRESS", "REWORK"].includes(live.state)
            ) {
              await persist({
                ...v,
                status: "Requires reconciliation",
                reason: live
                  ? "TASK_CHANGED_BEFORE_UPLOAD"
                  : "ASSIGNMENT_UNAVAILABLE",
              });
              break;
            }
            const known = { current: photo.ticket },
              bytes = Uint8Array.from(atob(photo.url.split(",")[1]), (c) =>
                c.charCodeAt(0),
              );
            const file = new File([bytes], "visit", {
              type: photo.url.startsWith("data:image/jpeg;")
                ? "image/jpeg"
                : "image/png",
            });
            const media_id = await scannedMedia(
              file,
              "WORK_EVIDENCE",
              key,
              known,
              progress,
              async () => {
                photo.ticket = known.current;
                await persist(v);
              },
              actor,
            );
            record.payload = { ...(record.payload as object), media_id };
            delete pending.photo;
            await persist(v);
          }
          signal.throwIfAborted();
          progress("Submitting saved work…");
          const { receipts } = await call(
            "P147",
            { actor, key, body: { operations: [record] } },
            signal,
          );
          const receipt = receipts?.[0];
          if (
            receipts?.length !== 1 ||
            receipt?.client_op_id !== key ||
            !["APPLIED", "REJECTED", "RECONCILIATION_REQUIRED"].includes(
              receipt.outcome,
            )
          )
            throw new Problem(502, "NO_RECEIPT");
          v.reference = receipt.reconciliation_id || key;
          v.reason = receipt.reason_code || undefined;
          if (receipt.outcome === "APPLIED") v.queue.shift();
          v.status =
            receipt.outcome === "APPLIED"
              ? v.queue.length
                ? "Awaiting upload"
                : "Confirmed"
              : receipt.outcome === "REJECTED"
                ? "Rejected"
                : "Requires reconciliation";
          await persist(v);
          if (v.status !== "Awaiting upload") break;
        }
      }
    });
  return {
    save,
    enqueue,
    sync,
    read: () => lock(list),
    remove: (id: string) => lock(() => del(prefix + id, db)),
  };
}
export function localPhoto(file: File) {
  if (
    !file.size ||
    file.size > 5242880 ||
    !["image/jpeg", "image/png"].includes(file.type)
  )
    throw new Problem(400, "BAD_PHOTO");
  return new Promise<Photo>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve({ url: String(reader.result), ticket: null });
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(file);
  });
}
