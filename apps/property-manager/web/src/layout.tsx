import { useRef, useState } from "react";
import { ArrowUp, ArrowDown, SlidersHorizontal } from "lucide-react";
import { call, message } from "./api";
import type { Operations, Result } from "./models";

type Layout = Operations["P289"]["body"];
const labels: Record<string, string> = {
  SCHEDULE: "Schedule",
  MANDATES: "Mandate health",
  TASKS: "Tasks by state",
  WORKLOAD: "Open work by assignee",
  PERFORMANCE: "Performance",
  EARNINGS: "Net earnings",
};
const all = Object.keys(labels);
export const defaults: Layout = {
  sections: all,
  revision: 0,
  days: 30,
  density: "COMFORTABLE",
  compare: false,
};
export function normalize(input?: Result<"P288">): Layout {
  if (!input?.sections?.length) return defaults;
  return {
    ...input,
    sections: input.sections.filter((k) => labels[k]),
    density: input.density === "COMPACT" ? "COMPACT" : "COMFORTABLE",
  };
}

export function Preferences({
  initial,
  firm,
  finance,
  saved,
}: {
  initial: Layout;
  firm: string;
  finance: boolean;
  saved: (v: Layout) => void;
}) {
  const ref = useRef<HTMLDetailsElement>(null);
  const [v, set] = useState(initial),
    [busy, lock] = useState(false),
    [error, fail] = useState("");
  const intent = useRef({ key: "", fingerprint: "" });
  const eligible = (k: string) =>
    finance || !["PERFORMANCE", "EARNINGS"].includes(k);
  const visible = v.sections.filter(eligible);
  function move(i: number, by: number) {
    const order = [...visible];
    [order[i], order[i + by]] = [order[i + by], order[i]];
    set({
      ...v,
      sections: order.concat(v.sections.filter((k) => !eligible(k))),
    });
  }
  async function save() {
    lock(true);
    fail("");
    const fingerprint = JSON.stringify(v);
    if (intent.current.fingerprint !== fingerprint)
      intent.current = { fingerprint, key: crypto.randomUUID() };
    try {
      const answer = await call("P289", {
        query: { firm_id: firm || undefined },
        body: v,
        key: intent.current.key,
      });
      saved(normalize(answer));
    } catch (e) {
      fail(message(e));
    } finally {
      lock(false);
    }
  }
  return (
    <details ref={ref} className="layout-picker">
      <summary>
        <SlidersHorizontal />
        Customise dashboard
      </summary>
      <fieldset disabled={busy}>
        <legend>Sections in display order</legend>
        <p>Alerts and the top totals always stay visible.</p>
        {[
          ...visible,
          ...all.filter((k) => eligible(k) && !visible.includes(k)),
        ].map((k, i) => (
          <div className="row" key={k}>
            <label className="layout-toggle">
              <input
                type="checkbox"
                checked={visible.includes(k)}
                onChange={(e) =>
                  set({
                    ...v,
                    sections: e.target.checked
                      ? [...v.sections, k]
                      : v.sections.filter((s) => s !== k),
                  })
                }
              />
              {labels[k]}
            </label>
            {visible.includes(k) && (
              <div className="actions">
                <button
                  aria-label={"Move " + labels[k] + " up"}
                  disabled={!i}
                  onClick={() => move(i, -1)}
                >
                  <ArrowUp />
                </button>
                <button
                  aria-label={"Move " + labels[k] + " down"}
                  disabled={i === visible.length - 1}
                  onClick={() => move(i, 1)}
                >
                  <ArrowDown />
                </button>
              </div>
            )}
          </div>
        ))}
        <label>
          Display density
          <select
            value={v.density}
            onChange={(e) =>
              set({
                ...v,
                density:
                  e.target.value === "COMPACT" ? "COMPACT" : "COMFORTABLE",
              })
            }
          >
            <option value="COMFORTABLE">Comfortable</option>
            <option value="COMPACT">Compact</option>
          </select>
        </label>
        {finance && (
          <>
            <label>
              Default reporting window
              <select
                value={v.days}
                onChange={(e) => set({ ...v, days: Number(e.target.value) })}
              >
                {[7, 30, 90, 365].map((n) => (
                  <option key={n} value={n}>
                    {n} days
                  </option>
                ))}
              </select>
            </label>
            <label className="layout-toggle">
              <input
                type="checkbox"
                checked={!!v.compare}
                onChange={(e) => set({ ...v, compare: e.target.checked })}
              />
              Compare periods by default
            </label>
          </>
        )}
        {!visible.length && <p role="alert">Choose at least one section.</p>}
        {error && <p role="alert">{error}</p>}
        <div className="actions">
          <button className="primary" disabled={!visible.length} onClick={save}>
            {busy ? "Saving…" : "Save dashboard"}
          </button>
          <button
            onClick={() => set({ ...defaults, revision: initial.revision })}
          >
            Restore defaults
          </button>
          <button
            onClick={() => {
              set(initial);
              fail("");
              if (ref.current) ref.current.open = false;
            }}
          >
            Cancel
          </button>
        </div>
      </fieldset>
    </details>
  );
}
