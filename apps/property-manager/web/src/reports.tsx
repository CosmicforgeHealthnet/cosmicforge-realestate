import { useState } from "react";
import { call, date, label, money, useRead, Problem } from "./api";
import { Action, Rows, Row, type Context } from "./ui";
import type { Operations, Result } from "./models";
import { Loading } from "./ui";
import { saveDocument } from "./security";
const kinds = [
  "DAILY",
  "WEEKLY",
  "MONTHLY",
  "QUARTERLY",
  "INCIDENT",
  "INSPECTION",
  "MAINTENANCE",
  "BOOKING",
  "FINANCIAL",
  "END_OF_ASSIGNMENT",
  "HOSPITALITY",
] as const;
const display = (n: unknown, currency?: string) =>
  typeof n === "number"
    ? currency
      ? money(n, currency)
      : n.toLocaleString()
    : "Unavailable";
function Counts({
  items,
  title,
}: {
  items: Record<string, number>;
  title: string;
}) {
  return (
    <>
      <h3>{title}</h3>
      <Rows items={Object.entries(items)}>
        {([k, n]) => (
          <Row
            key={k}
            title={k.split(":").map(label).join(" · ")}
            sub={String(n)}
          />
        )}
      </Rows>
    </>
  );
}
export function Reports({ ctx, id }: { ctx: Context; id: string }) {
  const [offset, set] = useState(0),
    [page, browse] = useState(0),
    [selected, choose] = useState(""),
    [kind, pick] = useState<string>("MONTHLY");
  const firm_id = ctx.workspace || undefined;
  const list = useRead(
    "P239",
    {
      query: { firm_id, offset, limit: 20, mandate_id: selected || undefined },
    },
    ctx.epoch,
    !id,
  );
  const record = useRead("P241", { path: { report_id: id } }, ctx.epoch, !!id);
  const portfolio = useRead(
    "P167",
    { query: { firm_id, limit: 40, offset: page } },
    ctx.epoch,
    !id,
  );
  if (id)
    return record.data ? (
      <Report ctx={ctx} r={record.data} />
    ) : (
      <Loading {...record} />
    );
  const unit = portfolio.data?.items.find((i) => i.mandate_id === selected);
  const go = (next: number) => {
    choose("");
    set(0);
    browse(next);
  };
  return (
    <>
      <section>
        <h2>Reporting period</h2>
        {portfolio.data ? (
          <>
            <label>
              Filter by property
              <select
                value={selected}
                onChange={(e) => {
                  choose(e.target.value);
                  set(0);
                }}
              >
                <option value="">All authorised reports</option>
                {portfolio.data.items.map((x) => (
                  <option key={x.mandate_id} value={x.mandate_id}>
                    {label(x.mandate_source)} · {x.property_id.slice(-8)} ·{" "}
                    {label(x.freshness)}
                  </option>
                ))}
              </select>
            </label>
            <div className="actions">
              {page > 0 && (
                <button onClick={() => go(page - 40)}>
                  Previous properties
                </button>
              )}
              {portfolio.data.has_more && (
                <button onClick={() => go(page + 40)}>More properties</button>
              )}
            </div>
            {!unit ? (
              <p>Select a property to generate a report.</p>
            ) : (
              <Action
                key={selected}
                name="Generate draft"
                done={() => {}}
                run={async (v, key) => {
                  if (Date.parse(v.start) >= Date.parse(v.end))
                    throw new Problem(422, "WINDOW");
                  const result = await call("P240", {
                    key,
                    body: {
                      mandate_source: unit.mandate_source as
                        "OWNER" | "BUSINESS",
                      mandate_id: unit.mandate_id,
                      kind: v.kind as Operations["P240"]["body"]["kind"],
                      window_start: new Date(v.start).toISOString(),
                      window_end: new Date(v.end).toISOString(),
                      summary: v.summary || undefined,
                      currency: v.currency?.toUpperCase() || undefined,
                      due_at: v.due ? new Date(v.due).toISOString() : undefined,
                    },
                  });
                  ctx.go("reports/" + result.id);
                }}
              >
                <label>
                  Report type
                  <select
                    name="kind"
                    value={
                      unit.freshness === "NOT_LIVE" ? "END_OF_ASSIGNMENT" : kind
                    }
                    onChange={(e) => pick(e.target.value)}
                  >
                    {kinds
                      .filter(
                        (t) =>
                          unit.freshness !== "NOT_LIVE" ||
                          t === "END_OF_ASSIGNMENT",
                      )
                      .map((k) => (
                        <option key={k} value={k}>
                          {label(k)}
                        </option>
                      ))}
                  </select>
                </label>
                <p>
                  Use local time in{" "}
                  {Intl.DateTimeFormat().resolvedOptions().timeZone}. Maximum
                  400 days.
                </p>
                <label>
                  Period start
                  <input type="datetime-local" name="start" required />
                </label>
                <label>
                  Period end
                  <input type="datetime-local" name="end" required />
                </label>
                <label>
                  Due date (optional)
                  <input type="datetime-local" name="due" />
                </label>
                <label>
                  Currency filter (optional)
                  <input
                    name="currency"
                    pattern="[A-Za-z]{3}"
                    placeholder="NGN"
                  />
                </label>
                <label>
                  Summary
                  <textarea name="summary" maxLength={4000} />
                </label>
              </Action>
            )}
          </>
        ) : (
          <Loading {...portfolio} />
        )}
      </section>
      <section>
        <h2 data-guide="report">Report history</h2>
        {list.data ? (
          <>
            <Rows items={list.data.items}>
              {(x) => (
                <Row
                  key={x.id}
                  title={label(x.kind) + " · " + x.property_id.slice(-8)}
                  state={x.state}
                  sub={[x.summary, date(x.created_at)]
                    .filter(Boolean)
                    .join(" · ")}
                  open={() => ctx.go("reports/" + x.id)}
                />
              )}
            </Rows>
            <div className="actions">
              {offset > 0 && (
                <button onClick={() => set(offset - 20)}>
                  Previous reports
                </button>
              )}
              {list.data.has_more && (
                <button onClick={() => set(offset + 20)}>Next reports</button>
              )}
            </div>
          </>
        ) : (
          <Loading {...list} />
        )}
      </section>
    </>
  );
}
function Report({ ctx, r }: { ctx: Context; r: Result<"P241"> }) {
  const c = r.content,
    path = { report_id: r.id },
    draft = r.state === "DRAFT";
  return (
    <>
      <section>
        <small>
          {label(r.state)} · {label(r.freshness)} · Source version{" "}
          {r.source_version}
        </small>
        <h2>
          {label(r.kind)} · Property {r.property_id.slice(-8)}
        </h2>
        <p>
          {date(r.window_start)} – {date(r.window_end)}
        </p>
        <p>{r.summary}</p>
        <p>Report reference · {r.id}</p>
        {r.due_at && <p>Due {date(r.due_at)}</p>}
        <Counts title="Field tasks" items={c.tasks_by_kind_state} />
        <Counts title="Delegated work" items={c.source_commands} />
        <h3>Inspections</h3>
        <Rows items={c.inspections}>
          {(x) => (
            <article key={x.task_id}>
              <Row
                title={x.title}
                state={x.overall_severity || undefined}
                sub={date(x.finished_at)}
              />
              {x.failed_items.map((t) => (
                <Row
                  key={t.item}
                  title={label(t.item)}
                  sub={t.note || undefined}
                  state={t.severity || undefined}
                />
              ))}
            </article>
          )}
        </Rows>
        <h3>Approval history</h3>
        <Rows items={c.approvals}>
          {(x) => (
            <Row
              key={x.id}
              title={label(x.action)}
              state={x.state}
              sub={[
                x.summary,
                x.currency && display(x.amount_minor, x.currency),
              ]
                .filter(Boolean)
                .join(" · ")}
            />
          )}
        </Rows>
        {c.keys && (
          <>
            <h3>Key custody</h3>
            <Rows items={c.keys}>
              {(x) => <Row key={x.task_id} state={x.state} title={x.title} />}
            </Rows>
          </>
        )}
        {c.open_tasks && (
          <>
            <h3>Outstanding work</h3>
            <Rows items={c.open_tasks}>
              {(x) => <Row key={x.task_id} state={x.state} title={x.title} />}
            </Rows>
          </>
        )}
        {c.source_kpis && (
          <>
            <h3>
              Hospitality · {label(c.source_kpis.status || "Unavailable")}
            </h3>
            <p>{c.source_kpis.reason && label(c.source_kpis.reason)}</p>
            {Object.entries(c.source_kpis.metrics || {}).map(([k, m]) => (
              <Row
                key={k}
                title={label(k)}
                state={m.status}
                sub={
                  m.status !== "SOURCE_VERIFIED"
                    ? label(m.reason || "Unavailable")
                    : m.value && typeof m.value === "object"
                      ? Object.entries(m.value)
                          .map(([currency, value]) => display(value, currency))
                          .join(" · ")
                      : display(m.value, m.currency)
                }
              />
            ))}
          </>
        )}
        <p>
          {r.evidence_media?.length ?? 0} supporting files ·{" "}
          {c.not_held_by_pm_note}
        </p>
      </section>
      {draft ? (
        <section>
          <h2>Review draft</h2>
          <Action
            name="Regenerate snapshot"
            confirm
            run={(_, key) =>
              call("P244", { path, key, body: { version: r.version } })
            }
            done={ctx.refresh}
          />
          {r.freshness === "FRESH" || r.kind === "END_OF_ASSIGNMENT" ? (
            <Action
              name="Submit report"
              confirm
              run={(_, key) =>
                call("P245", { path, key, body: { version: r.version } })
              }
              done={ctx.refresh}
            >
              <label>
                <input type="checkbox" required />I have reviewed this version.
                Submission locks the report and shares it with the owner.
              </label>
            </Action>
          ) : (
            <p>
              Refresh your authority in Portfolio before regenerating this
              draft.
            </p>
          )}
        </section>
      ) : (
        <section>
          <h2>Submitted report</h2>
          <p>
            {r.submitted_at && date(r.submitted_at)} · A PDF may take a moment
            to prepare.
          </p>
          <Action
            name="Download PDF"
            done={() => {}}
            run={async () => {
              const t = await call("P243", { path });
              await saveDocument(
                t.download,
                "report-" + r.id.slice(-8) + ".pdf",
              );
            }}
          />
          <h3>Discussion</h3>
          <Rows items={r.comments ?? []}>
            {(x) => (
              <Row
                key={x.author_id + x.created_at}
                title={x.body}
                sub={label(x.author_party) + " · " + date(x.created_at)}
                state={x.kind}
              />
            )}
          </Rows>
          <Action
            name="Post reply"
            done={ctx.refresh}
            run={(v, key) =>
              call("P242", { path, key, body: { body: v.body } })
            }
          >
            <label>
              Comment
              <textarea name="body" maxLength={4000} required />
            </label>
          </Action>
        </section>
      )}
    </>
  );
}
