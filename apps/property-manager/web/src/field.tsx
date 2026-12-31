import { useEffect, useMemo, useState } from "react";
import { fieldBook, localPhoto, type Visit } from "./fieldStore";
import { date, label, message, Problem } from "./api";
import type { Context } from "./ui";
import type { Result } from "./models";
const change = "pm-field-saved";
export function DownloadVisit({ ctx, t }: { ctx: Context; t: Result<"P076"> }) {
  const [status, tell] = useState("");
  if (
    !window.indexedDB ||
    !crypto.subtle ||
    !navigator.locks ||
    ctx.me.id !== t.assignee_id ||
    !["ASSIGNED", "IN_PROGRESS", "REWORK"].includes(t.state)
  )
    return null;
  if ((t.firm_id ?? "") !== ctx.workspace)
    return <p>Switch to the assigned company workspace to save this visit.</p>;
  return (
    <>
      <button
        onClick={async () => {
          try {
            await fieldBook(ctx.me.id, ctx.workspace).save(t);
            tell("Encrypted copy saved for 12 hours.");
            window.dispatchEvent(new Event(change));
          } catch {
            tell(
              "Could not save this visit. Check storage and sync any pending changes first.",
            );
          }
        }}
      >
        Save for offline use
      </button>
      <p role="status">{status}</p>
    </>
  );
}
export function VisitQueue({
  actor,
  workspace,
  visible,
  refresh,
}: {
  actor: string;
  workspace: string;
  visible: boolean;
  refresh: () => void;
}) {
  const book = useMemo(() => fieldBook(actor, workspace), [actor, workspace]);
  const [visits, set] = useState<Visit[]>([]),
    [busy, tell] = useState(""),
    [error, fail] = useState(""),
    [now, update] = useState(Date.now);
  const controller = useMemo(() => new AbortController(), [book]);
  async function run(work: () => Promise<unknown>) {
    fail("");
    tell("Saving…");
    try {
      await work();
      set(await book.read());
      update(Date.now());
    } catch (e) {
      fail(
        e instanceof Problem
          ? message(e)
          : "Changes could not be confirmed. Check storage and retry the same queue.",
      );
    } finally {
      tell("");
    }
  }
  async function sync() {
    if (!navigator.onLine || controller.signal.aborted) return;
    await run(async () => {
      if ((await book.read()).some((v) => v.status === "Awaiting upload")) {
        await book.sync(tell, controller.signal);
        refresh();
      }
    });
  }
  useEffect(() => {
    if (!window.indexedDB || !crypto.subtle || !navigator.locks) return;
    const read = () => {
      void book
        .read()
        .then(set, () => fail("Local field storage is unavailable."));
    };
    // A company reconnect refreshes membership before this component
    // remounts. Resume sealed entries only after that live read succeeds.
    if (workspace && navigator.onLine) void sync();
    else read();
    const timer = setInterval(() => update(Date.now()), 30000);
    const connect = () => void sync();
    window.addEventListener(change, read);
    if (!workspace) window.addEventListener("online", connect);
    return () => {
      clearInterval(timer);
      controller.abort();
      window.removeEventListener(change, read);
      window.removeEventListener("online", connect);
    };
  }, [book, controller, workspace]);
  if (!visible || (!visits.length && !error)) return null;
  return (
    <section aria-label="Offline visits">
      <h2>Offline visits</h2>
      <p>
        Changes stay on this device until you sync or reconnect with this
        workspace open. Start and finish inspection checklists online.
      </p>
      {error && <p role="alert">{error}</p>}
      <p role="status">{busy}</p>
      <fieldset disabled={!!busy}>
        {visits.some((v) => v.status === "Awaiting upload") && (
          <button onClick={sync} disabled={!navigator.onLine}>
            Sync pending work
          </button>
        )}
        {visits.map((v) => {
          const editable =
            now < v.expires &&
            ["Saved locally", "Awaiting upload"].includes(v.status) &&
            !v.queue.some((o) =>
              ["TASK_START", "TASK_SUBMIT"].includes(o.record.op),
            );
          const inspecting =
            v.state === "IN_PROGRESS" &&
            v.inspection &&
            !v.inspection.finished_at;
          return (
            <details key={v.id}>
              <summary>
                {[
                  "ASSIGNMENT_UNAVAILABLE",
                  "TASK_CHANGED_BEFORE_UPLOAD",
                ].includes(v.reason ?? "")
                  ? "Visit unavailable"
                  : now < v.expires
                    ? v.title
                    : "Expired visit"}{" "}
                · {v.status}
                {v.queue.length ? " (" + v.queue.length + ")" : ""}
              </summary>
              <p>
                {label(v.state)} ·{" "}
                {["Requires reconciliation", "Rejected"].includes(v.status)
                  ? "Local changes are locked."
                  : now < v.expires
                    ? "Available until " +
                      date(new Date(v.expires).toISOString())
                    : "Connect and sync before saving a new copy."}
              </p>
              {v.reason && (
                <p>
                  {label(v.reason)}. Check the latest assignment and your inbox
                  before continuing.
                </p>
              )}
              {v.reference && <p>Receipt · {v.reference}</p>}
              {v.status === "Confirmed" && (
                <p>Check live task details before the next change.</p>
              )}
              {editable && (
                <>
                  {!v.queue.length &&
                    ["ASSIGNED", "REWORK"].includes(v.state) && (
                      <button
                        onClick={() =>
                          run(() => book.enqueue(v.id, "TASK_START"))
                        }
                      >
                        Queue start
                      </button>
                    )}
                  {inspecting &&
                    v.inspection?.items
                      .filter(
                        (i) =>
                          !v.inspection?.responses.some(
                            (r) => r.item_key === i.key,
                          ) &&
                          !v.queue.some(
                            (o) =>
                              (o.record.payload as { item_key?: string })
                                ?.item_key === i.key,
                          ),
                      )
                      .map((i) => (
                        <form
                          key={i.key}
                          onSubmit={(e) => {
                            e.preventDefault();
                            const f = Object.fromEntries(
                              new FormData(e.currentTarget),
                            );
                            if (f.result === "FAIL" && f.severity === "NONE") {
                              fail("Choose a severity for a failed item.");
                              return;
                            }
                            void run(() =>
                              book.enqueue(v.id, "INSPECTION_RESPONSE", {
                                item_key: i.key,
                                ...f,
                              }),
                            );
                          }}
                        >
                          <h3>{i.label}</h3>
                          <label>
                            Offline finding
                            <select name="result" defaultValue="" required>
                              <option value="" disabled>
                                Choose an outcome
                              </option>
                              {[
                                "PASS",
                                "FAIL",
                                "OBSERVATION",
                                "NOT_APPLICABLE",
                              ].map((x) => (
                                <option key={x} value={x}>
                                  {label(x)}
                                </option>
                              ))}
                            </select>
                          </label>
                          <label>
                            Impact
                            <select name="severity">
                              {[
                                "NONE",
                                "LOW",
                                "MEDIUM",
                                "HIGH",
                                "CRITICAL",
                              ].map((x) => (
                                <option key={x} value={x}>
                                  {label(x)}
                                </option>
                              ))}
                            </select>
                          </label>
                          <label>
                            Reading or observation
                            <input
                              name="value"
                              maxLength={200}
                              required={i.type === "READING"}
                            />
                          </label>
                          <label>
                            Field notes
                            <textarea name="note" maxLength={1000} />
                          </label>
                          <button>Queue observation</button>
                        </form>
                      ))}
                  {["IN_PROGRESS", "REWORK"].includes(v.state) &&
                    v.queue.filter((o) => o.photo).length < 3 && (
                      <form
                        onSubmit={(e) => {
                          e.preventDefault();
                          const form = e.currentTarget,
                            fields = new FormData(form),
                            when = Date.parse(String(fields.get("when")));
                          if (!Number.isFinite(when) || when > Date.now()) {
                            fail("Enter the actual capture date and time.");
                            return;
                          }
                          void run(async () => {
                            const file = fields.get("photo") as File;
                            await book.enqueue(
                              v.id,
                              "TASK_EVIDENCE",
                              {
                                kind: "PHOTO",
                                captured_at: new Date(when).toISOString(),
                              },
                              await localPhoto(file),
                            );
                            form.reset();
                          });
                        }}
                      >
                        <label>
                          Visit photo · JPEG or PNG up to 5 MB
                          <input
                            type="file"
                            name="photo"
                            capture="environment"
                            accept="image/jpeg,image/png"
                            required
                          />
                        </label>
                        <label>
                          Photo taken at
                          <input type="datetime-local" name="when" required />
                        </label>
                        <button>Queue photo</button>
                      </form>
                    )}
                  {!v.queue.length &&
                    v.state === "IN_PROGRESS" &&
                    (v.kind !== "INSPECTION" || v.inspection?.finished_at) && (
                      <button
                        onClick={() => {
                          if (
                            window.confirm(
                              "Submit this visit for review when you reconnect?",
                            )
                          )
                            void run(() => book.enqueue(v.id, "TASK_SUBMIT"));
                        }}
                      >
                        Queue submission
                      </button>
                    )}
                </>
              )}
              <button
                onClick={() => {
                  if (
                    !v.queue.length ||
                    window.confirm(
                      "Remove unsent changes? Requests already sent may still complete.",
                    )
                  )
                    void run(() => book.remove(v.id));
                }}
              >
                Remove local copy
              </button>
            </details>
          );
        })}
      </fieldset>
    </section>
  );
}
