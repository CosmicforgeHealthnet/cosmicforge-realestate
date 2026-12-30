import { useState, useRef, type ReactNode, type FormEvent } from "react";
import { ArrowLeft, ChevronRight, ShieldCheck } from "lucide-react";
import { Loading, type Go, type Area, type Me } from "./main";
import {
  call,
  useRead,
  label,
  date,
  money,
  message,
  type Ref,
  type Args,
} from "./api";
import type { Operations, Result } from "./models";

type Context = {
  me: Me;
  epoch: number;
  area: Area;
  route: string;
  go: Go;
  workspace: string;
  refresh: () => void;
  logout: (all?: boolean) => void;
};
type ListProps<K extends Ref> = {
  op: K;
  args?: Args<K>;
  ctx: Context;
  title: string;
  children: (data: Result<K>) => ReactNode;
};
function Panel<K extends Exclude<Ref, "P035">>({
  op,
  args,
  ctx,
  title,
  children,
}: ListProps<K>) {
  const read = useRead(op, args || {}, ctx.epoch);
  return (
    <section>
      <h2>{title}</h2>
      {read.data ? children(read.data) : <Loading {...read} />}
    </section>
  );
}
function Rows<T>({
  items,
  children,
  empty = "No records here yet.",
}: {
  items: T[];
  children: (item: T) => ReactNode;
  empty?: string;
}) {
  const [count, more] = useState(25);
  return items.length ? (
    <>
      {items.slice(0, count).map(children)}
      {count < items.length && (
        <button onClick={() => more(count + 25)}>Show more</button>
      )}
    </>
  ) : (
    <p>{empty}</p>
  );
}
function Row({
  title,
  sub,
  state,
  open,
}: {
  title: string;
  sub?: string;
  state?: string;
  open?: () => void;
}) {
  const inner = (
    <>
      <div>
        <b>{title}</b>
        {sub && <span>{sub}</span>}
      </div>
      {state && <em>{label(state)}</em>}
      {open && <ChevronRight />}
    </>
  );
  return open ? (
    <button className="line" onClick={open}>
      {inner}
    </button>
  ) : (
    <div className="line">{inner}</div>
  );
}
function Action({
  name,
  children,
  run,
  done,
  confirm = false,
}: {
  name: string;
  children?: ReactNode;
  run: (values: Record<string, string>, key: string) => Promise<unknown>;
  done: () => void;
  confirm?: boolean;
}) {
  const [busy, wait] = useState(false),
    [error, fail] = useState("");
  const intent = useRef({ data: "", key: "" });
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (
      busy ||
      !navigator.onLine ||
      (confirm &&
        !window.confirm(name + "? Review the details before proceeding."))
    )
      return;
    const values = Object.fromEntries(new FormData(e.currentTarget)) as Record<
      string,
      string
    >;
    const data = JSON.stringify(values);
    if (intent.current.data !== data)
      intent.current = { data, key: crypto.randomUUID() };
    wait(true);
    fail("");
    try {
      await run(values, intent.current.key);
      done();
    } catch (e) {
      fail(message(e));
    } finally {
      wait(false);
    }
  }
  return (
    <form onSubmit={submit}>
      {children}
      {error && <span role="alert">{error}</span>}
      <button
        disabled={busy || !navigator.onLine}
        className={children ? "primary" : "secondary"}
      >
        {busy ? "Checking…" : name}
      </button>
    </form>
  );
}
const short = (v: string) => v.slice(-8).toUpperCase();
function Portfolio({
  ctx,
  filter,
  id,
}: {
  ctx: Context;
  filter: string;
  id: string;
}) {
  const [q, set] = useState(""),
    [page, move] = useState(0),
    [source, choose] = useState("");
  const { workspace, go } = ctx;
  const args = {
    query: {
      firm_id: workspace || undefined,
      freshness: filter,
      source: source as "OWNER" | "BUSINESS",
      offset: page * 50,
      limit: 50,
    },
  };
  const parts = id.split("/");
  const detail = useRead(
    "P167",
    {
      query: {
        property_id: parts[2],
        source: parts[0] as "OWNER" | "BUSINESS",
        firm_id: workspace || undefined,
      },
    },
    ctx.epoch,
    !!id,
  );
  if (id) {
    if (!detail.data) return <Loading {...detail} />;
    const item = detail.data.items.find(
      (x) => x.mandate_id === parts[1] && x.mandate_source === parts[0],
    );
    if (!item || item.freshness === "NOT_LIVE")
      return <section>Operational access is no longer available.</section>;
    return <Mandate item={item} ctx={ctx} />;
  }
  return (
    <>
      <section className="actions">
        <label>
          Property reference
          <input
            type="search"
            value={q}
            onChange={(e) => set(e.target.value)}
          />
        </label>
        <label>
          Source
          <select
            value={source}
            onChange={(e) => {
              choose(e.target.value);
              move(0);
            }}
          >
            <option value="">All sources</option>
            <option value="OWNER">Owner</option>
            <option value="BUSINESS">Business</option>
          </select>
        </label>
        <label>
          Authority
          <select
            value={filter}
            onChange={(e) => {
              go("portfolio?" + e.target.value);
              move(0);
            }}
          >
            <option value="">All</option>
            {["FRESH", "STALE", "NOT_LIVE"].map((k) => (
              <option value={k} key={k}>
                {label(k)}
              </option>
            ))}
          </select>
        </label>
      </section>
      <Panel op="P167" ctx={ctx} args={args} title="Managed properties">
        {(d) => (
          <>
            <p>
              {d.total} mandates · Search within page {page + 1}
            </p>
            <Rows
              items={d.items.filter((x) =>
                x.property_id.includes(q.trim().toLowerCase()),
              )}
            >
              {(x) => (
                <Row
                  key={x.mandate_source + x.mandate_id}
                  title={"Property · " + short(x.property_id)}
                  state={x.freshness}
                  sub={
                    label(x.mandate_source) +
                    " · " +
                    label(x.source_state) +
                    " · " +
                    x.open_tasks +
                    " open tasks"
                  }
                  open={
                    x.freshness === "NOT_LIVE"
                      ? undefined
                      : () =>
                          go(
                            "portfolio/" +
                              x.mandate_source +
                              "/" +
                              x.mandate_id +
                              "/" +
                              x.property_id,
                          )
                  }
                />
              )}
            </Rows>
            <div className="actions">
              {page > 0 && (
                <button onClick={() => move(page - 1)}>Previous</button>
              )}
              {d.has_more && (
                <button onClick={() => move(page + 1)}>Next page</button>
              )}
            </div>
          </>
        )}
      </Panel>
    </>
  );
}
function Mandate({
  item: x,
  ctx,
}: {
  item: Result<"P167">["items"][number];
  ctx: Context;
}) {
  const mandate = {
    mandate_source: x.mandate_source as "OWNER" | "BUSINESS",
    mandate_id: x.mandate_id,
  };
  const [kind, pick] = useState<Operations["P075"]["body"]["kind"]>("GENERAL");
  return (
    <>
      <section>
        <small>
          {label(x.mandate_source)} mandate · {label(x.source_state)}
        </small>
        <h2>Property {short(x.property_id)}</h2>
        <p>{x.property_id}</p>
        <p>
          Authority checked {date(x.last_synced_at)} · {label(x.freshness)} ·
          Version {x.source_version}
        </p>
        {x.ends_at && <p>Ends {date(x.ends_at)}</p>}
        <details>
          <summary>Delegated permissions</summary>
          {x.capabilities?.map((c) => (
            <p key={c}>{label(c)}</p>
          ))}
        </details>
        <Action
          name="Refresh authority"
          run={async (_, key) => {
            const a = await call("P168", { path: mandate, key });
            if (!a.verified) throw Error();
          }}
          done={ctx.refresh}
        />
      </section>
      {x.freshness === "FRESH" && (
        <section>
          <h2>Plan a visit</h2>
          <Action
            name="Create task"
            done={() => ctx.go("work")}
            run={(v, key) =>
              call("P075", {
                key,
                body: {
                  ...mandate,
                  title: v.title,
                  kind,
                  timezone: Intl.DateTimeFormat().resolvedOptions().timeZone,
                  scheduled_start: new Date(v.start).toISOString(),
                  assignee_id: ctx.me.id,
                  template_version_id: v.template || undefined,
                },
              })
            }
          >
            <label>
              Task title
              <input name="title" required minLength={3} maxLength={200} />
            </label>
            <label>
              Visit type
              <select
                value={kind}
                onChange={(e) => pick(e.target.value as typeof kind)}
              >
                {[
                  "GENERAL",
                  "INSPECTION",
                  "METER_READING",
                  "CLEANING_CHECK",
                  "SECURITY_CHECK",
                  "WASTE_CHECK",
                  "KEY_HANDOVER",
                  "VIEWING_OPENING",
                  "PROVIDER_ACCESS",
                  "MAINTENANCE_FOLLOW_UP",
                ].map((k) => (
                  <option key={k} value={k}>
                    {label(k)}
                  </option>
                ))}
              </select>
            </label>
            {kind === "INSPECTION" && (
              <Panel op="P114" ctx={ctx} title="Checklist">
                {(d) => (
                  <select
                    aria-label="Inspection template"
                    required
                    name="template"
                  >
                    <option value="">Choose template</option>
                    {d.items.map((t) => (
                      <option key={t.version_id} value={t.version_id}>
                        {t.name}
                      </option>
                    ))}
                  </select>
                )}
              </Panel>
            )}
            <label>
              Starts in your local time
              <input type="datetime-local" name="start" required />
            </label>
            <p>Assigned to you · {ctx.me.display_name}</p>
          </Action>
        </section>
      )}
      <Panel
        op="P074"
        ctx={ctx}
        args={{ query: { mandate_id: x.mandate_id } }}
        title="Property tasks"
      >
        {(d) => (
          <Rows
            items={d.items.filter((t) => t.mandate_source === x.mandate_source)}
          >
            {(t) => (
              <Row
                key={t.id}
                title={t.title}
                state={t.state}
                open={() => ctx.go("work/" + t.id)}
              />
            )}
          </Rows>
        )}
      </Panel>
    </>
  );
}
function Work({
  ctx,
  id,
  filter,
}: {
  ctx: Context;
  id: string;
  filter: string;
}) {
  const [page, move] = useState(0);
  if (id)
    return (
      <Panel
        ctx={ctx}
        title="Task details"
        op="P076"
        args={{ path: { task_id: id } }}
      >
        {(t) => {
          const path = { task_id: t.id },
            body = { version: t.version },
            mine = t.assignee_id === ctx.me.id;
          return (
            <>
              <h2>{t.title}</h2>
              <em>{label(t.state)}</em>
              <p>{t.description}</p>
              <p>
                {t.scheduled_start && date(t.scheduled_start)} · {t.timezone} ·{" "}
                {label(t.priority)}
              </p>
              {t.blocked_reason && <p>{t.blocked_reason}</p>}
              <div className="actions">
                {mine && ["ASSIGNED", "REWORK"].includes(t.state) && (
                  <Action
                    name="Start work"
                    run={(_, key) => call("P086", { key, path, body })}
                    done={ctx.refresh}
                  />
                )}
                {t.state === "BLOCKED" && (
                  <Action
                    name="Resume work"
                    run={(_, key) => call("P088", { key, path, body })}
                    done={ctx.refresh}
                  />
                )}
                {mine && t.state === "IN_PROGRESS" && (
                  <Action
                    name="Submit for review"
                    confirm
                    run={(_, key) => call("P087", { key, path, body })}
                    done={ctx.refresh}
                  />
                )}
                {!mine && t.state === "EVIDENCE_SUBMITTED" && (
                  <Action
                    name="Start review"
                    run={(_, key) => call("P085", { key, path, body })}
                    done={ctx.refresh}
                  />
                )}
                {t.state === "REVIEW" && t.reviewer_id === ctx.me.id && (
                  <Action
                    name="Record decision"
                    confirm
                    run={(v, key) =>
                      call("P084", {
                        key,
                        path,
                        body: {
                          ...body,
                          decision: v.decision as "COMPLETE" | "REWORK",
                          note: v.note,
                        },
                      })
                    }
                    done={ctx.refresh}
                  >
                    <label>
                      Decision
                      <select name="decision">
                        <option value="REWORK">Request rework</option>
                        <option value="COMPLETE">Complete</option>
                      </select>
                    </label>
                    <label>
                      Review note
                      <input required name="note" />
                    </label>
                  </Action>
                )}
              </div>
              {["ASSIGNED", "REWORK", "IN_PROGRESS"].includes(t.state) && (
                <details>
                  <summary>Report a blocker</summary>
                  <Action
                    name="Block task"
                    run={(v, key) =>
                      call("P078", {
                        key,
                        path,
                        body: { ...body, reason: v.reason },
                      })
                    }
                    done={ctx.refresh}
                  >
                    <label>
                      Reason
                      <input name="reason" minLength={3} required />
                    </label>
                  </Action>
                </details>
              )}
              {t.evidence?.map((e) => (
                <Row
                  key={e.media_id}
                  title={label(e.kind)}
                  sub={date(e.captured_at)}
                />
              ))}
            </>
          );
        }}
      </Panel>
    );
  const member = filter.includes("-");
  return (
    <Panel
      ctx={ctx}
      op="P074"
      args={{
        query: {
          state: !member && filter !== "overdue" ? filter : undefined,
          limit: 100,
          offset: page * 100,
        },
      }}
      title={
        filter
          ? member
            ? "Assigned work"
            : label(filter)
          : "All visible tasks"
      }
    >
      {(d) => (
        <>
          <Rows
            items={d.items.filter(
              (t) =>
                (!member && filter !== "overdue") ||
                (!["CANCELLED", "COMPLETED"].includes(t.state) &&
                  (member
                    ? t.assignee_id === filter
                    : t.due_at && Date.parse(t.due_at) < Date.now())),
            )}
          >
            {(t) => (
              <Row
                key={t.id}
                title={t.title}
                sub={
                  label(t.kind) +
                  (t.scheduled_start ? " · " + date(t.scheduled_start) : "")
                }
                state={t.state}
                open={() => ctx.go("work/" + t.id)}
              />
            )}
          </Rows>
          {page > 0 && <button onClick={() => move(page - 1)}>Previous</button>}
          {d.has_more && (
            <button onClick={() => move(page + 1)}>Next page</button>
          )}
          <button onClick={() => ctx.go("portfolio")}>
            Plan work from a property <ChevronRight />
          </button>
        </>
      )}
    </Panel>
  );
}
function Appointment({ ctx, id }: { ctx: Context; id: string }) {
  const path = { appointment_id: id };
  return (
    <Panel op="P014" ctx={ctx} args={{ path }} title="Appointment review">
      {(a) => (
        <>
          <em>{label(a.state)}</em>
          <p>
            {label(a.source)} · Expires {date(a.expires_at)}
          </p>
          {a.quote && (
            <>
              <h2>
                {money(a.quote.total_minor, a.quote.currency)} ·{" "}
                {label(a.quote.interval)}
              </h2>
              <p>
                {a.quote.property_count} properties · {a.quote.unit_count} units
                · {a.quote.term_months} months
              </p>
              {a.quote.lines?.map((l, i) => (
                <Row
                  key={i}
                  title={l.description}
                  sub={money(l.amount_minor, a.quote!.currency)}
                />
              ))}
              <p>
                Tax {money(a.quote.tax_minor, a.quote.currency)} ·{" "}
                {a.quote.formula}
              </p>
              {a.quote.scope?.map((s) => (
                <Row
                  key={s.property_id}
                  title={label(s.property_category) + " · " + s.region_code}
                  sub={s.property_id}
                />
              ))}
            </>
          )}
          {a.state === "REQUESTED" &&
            a.quote &&
            Date.parse(a.expires_at) > Date.now() && (
              <>
                <Action
                  name="Accept quoted appointment"
                  confirm
                  run={(_, key) =>
                    call("P015", { key, path, body: { version: a.version } })
                  }
                  done={ctx.refresh}
                />
                <Action
                  name="Send response"
                  confirm
                  run={(v, key) =>
                    call(v.answer === "decline" ? "P016" : "P017", {
                      path,
                      key,
                      body: { reason: v.reason, version: a.version },
                    })
                  }
                  done={ctx.refresh}
                >
                  <label>
                    Alternative response
                    <select name="answer">
                      <option value="change">Request a scope change</option>
                      <option value="decline">Decline</option>
                    </select>
                  </label>
                  <label>
                    Reason
                    <textarea name="reason" required minLength={3} />
                  </label>
                </Action>
              </>
            )}
          {a.agreement_id && (
            <p>
              Agreement {a.agreement_id}. Signed terms still need source
              confirmation before work can begin.
            </p>
          )}
        </>
      )}
    </Panel>
  );
}
function Inbox({
  ctx,
  id,
  filter,
}: {
  ctx: Context;
  id: string;
  filter: string;
}) {
  if (id)
    return (
      <Panel
        op="P060"
        args={{ path: { command_id: id } }}
        ctx={ctx}
        title="Command receipt"
      >
        {(c) => (
          <>
            <h2>{label(c.action)}</h2>
            <p>
              {c.state === "UNKNOWN_PENDING_READBACK"
                ? "We’re checking whether this went through. Do not send it again."
                : label(c.state)}
            </p>
            <p>{c.message}</p>
            <p>
              Reference {c.id} · {date(c.created_at)}
            </p>
            <button onClick={ctx.refresh}>Check progress</button>
          </>
        )}
      </Panel>
    );
  return (
    <>
      {(!filter || filter === "pending") && (
        <Panel ctx={ctx} title="Command outcomes" op="P058">
          {(d) => (
            <Rows
              items={d.items.filter(
                (c) => !filter || c.state === "UNKNOWN_PENDING_READBACK",
              )}
            >
              {(c) => (
                <Row
                  key={c.id}
                  title={label(c.action)}
                  sub={date(c.created_at)}
                  state={
                    c.state === "UNKNOWN_PENDING_READBACK"
                      ? "Checking outcome"
                      : c.state
                  }
                  open={() => ctx.go("inbox/" + c.id)}
                />
              )}
            </Rows>
          )}
        </Panel>
      )}
      {(!filter || filter === "approvals") && (
        <Panel ctx={ctx} op="P018" title="Pending approvals">
          {(d) => (
            <Rows
              items={d.items.filter((x) =>
                ["PENDING", "REQUESTED"].includes(x.state),
              )}
            >
              {(x) => (
                <Row
                  key={x.id}
                  title={x.summary}
                  state={x.state}
                  sub={label(x.action)}
                />
              )}
            </Rows>
          )}
        </Panel>
      )}
      {(!filter || filter === "sync") && (
        <Panel
          ctx={ctx}
          op="P235"
          args={{ query: { state: "OPEN" } }}
          title="Items to reconcile"
        >
          {(d) => (
            <Rows items={d.items}>
              {(x) => (
                <Row
                  key={x.id}
                  title={label(x.reason_code)}
                  sub={date(x.created_at)}
                  open={
                    x.task_id ? () => ctx.go("work/" + x.task_id) : undefined
                  }
                />
              )}
            </Rows>
          )}
        </Panel>
      )}
      {!filter && (
        <Panel ctx={ctx} op="P146" title="Notification history">
          {(d) => (
            <Rows items={d.items}>
              {(x) => (
                <Row
                  key={x.id}
                  title={label(x.template_key)}
                  state={x.state}
                  sub={date(x.created_at)}
                />
              )}
            </Rows>
          )}
        </Panel>
      )}
    </>
  );
}
function Account({ ctx }: { ctx: Context }) {
  return (
    <>
      <section>
        <h2>{ctx.me.display_name}</h2>
        <p>
          {ctx.me.email} · {label(ctx.me.account_type)}
        </p>
        <p>
          {ctx.me.timezone} · {ctx.me.locale}
        </p>
        <div className="actions">
          <button onClick={() => ctx.logout()}>Sign out</button>
          <button
            onClick={() => {
              if (confirm("End all sessions on every device?"))
                ctx.logout(true);
            }}
          >
            Sign out everywhere
          </button>
        </div>
      </section>
      <Panel op="P253" ctx={ctx} title="Sessions">
        {(d) =>
          d.items.map((s) => (
            <div key={s.id}>
              <Row
                title={s.device?.name || "Session " + short(s.id)}
                sub={"Expires " + date(s.expires_at)}
                state={s.current ? "Current" : "Active"}
              />
              {!s.current && (
                <Action
                  name="Revoke session"
                  confirm
                  done={ctx.refresh}
                  run={() => call("P254", { path: { id: s.id } })}
                />
              )}
            </div>
          ))
        }
      </Panel>
      <Panel op="P054" ctx={ctx} title="Privacy choices">
        {(d) =>
          d.items.map((c) => (
            <div className="row" key={c.purpose}>
              <b>{label(c.purpose)}</b>
              <Action
                name={c.granted ? "Withdraw permission" : "Grant permission"}
                confirm
                run={(_, key) =>
                  call("P055", {
                    key,
                    body: {
                      purpose:
                        c.purpose as Operations["P055"]["body"]["purpose"],
                      granted: !c.granted,
                    },
                  })
                }
                done={ctx.refresh}
              />
            </div>
          ))
        }
      </Panel>
      <Panel op="P249" ctx={ctx} title="Recent security events">
        {(d) => (
          <Rows items={d.items}>
            {(e) => (
              <Row key={e.id} title={label(e.kind)} sub={date(e.created_at)} />
            )}
          </Rows>
        )}
      </Panel>
    </>
  );
}
export function Desk(ctx: Context) {
  const { area, route, workspace, refresh } = ctx,
    [path, filter = ""] = route.split("?"),
    id = path.split("/").slice(1).join("/");
  const firm = { firm_id: workspace || undefined };
  const titles: Record<string, string> = {
    portfolio: "Portfolio",
    work: "Work queue",
    inbox: "Inbox",
    account: "Account & security",
    setup: "Your practice",
    team: "Team",
    contracts: "Appointments",
    reports: "Reports",
    finance: "Finance",
  };
  return (
    <>
      {(id || filter) && (
        <button onClick={() => ctx.go(area)}>
          <ArrowLeft />
          All {label(area).toLowerCase()}
        </button>
      )}
      <h1>{titles[area]}</h1>
      {area === "portfolio" && <Portfolio {...{ ctx, id, filter }} />}
      {area === "work" && <Work {...{ ctx, id, filter }} />}
      {area === "inbox" && <Inbox {...{ ctx, id, filter }} />}
      {area === "account" && <Account ctx={ctx} />}
      {area === "contracts" &&
        (id ? (
          <Appointment {...{ ctx, id }} />
        ) : (
          <>
            <Panel op="P013" ctx={ctx} title="Appointment requests">
              {(d) => (
                <Rows items={d.items}>
                  {(a) => (
                    <Row
                      key={a.id}
                      title={label(a.source) + " · " + short(a.id)}
                      state={a.state}
                      sub={"Expires " + date(a.expires_at)}
                      open={() => ctx.go("contracts/" + a.id)}
                    />
                  )}
                </Rows>
              )}
            </Panel>
            <Panel op="P002" ctx={ctx} title="Management agreements">
              {(d) => (
                <Rows items={d.items}>
                  {(g) => (
                    <Row
                      key={g.id}
                      title={label(g.source) + " · " + short(g.id)}
                      sub={g.starts_on + " – " + g.ends_on}
                      state={g.state}
                    />
                  )}
                </Rows>
              )}
            </Panel>
          </>
        ))}
      {area === "reports" && (
        <Panel ctx={ctx} op="P239" title="Report history">
          {(d) => (
            <Rows items={d.items}>
              {(x) => (
                <Row
                  key={x.id}
                  title={label(x.kind) + " · " + short(x.property_id)}
                  state={x.state}
                  sub={x.summary + " · " + date(x.created_at)}
                />
              )}
            </Rows>
          )}
        </Panel>
      )}
      {area === "finance" && (
        <Panel
          ctx={ctx}
          op="P070"
          args={{ query: { ...firm, state: filter } }}
          title={filter ? label(filter) + " fees" : "Fee obligations"}
        >
          {(d) => (
            <Rows items={d.items}>
              {(f) => (
                <Row
                  key={f.id}
                  title={money(f.amount_minor, f.currency)}
                  sub={label(f.charge_type) + " · Due " + f.due_on}
                  state={f.state}
                />
              )}
            </Rows>
          )}
        </Panel>
      )}
      {area === "team" &&
        (workspace ? (
          <>
            <Panel
              ctx={ctx}
              op="P095"
              args={{ path: { firm_id: workspace } }}
              title="Staff"
            >
              {(d) => (
                <Rows items={d.items}>
                  {(m) => (
                    <Row
                      key={m.id}
                      title={m.display_name}
                      state={m.state}
                      sub={label(m.role_key)}
                    />
                  )}
                </Rows>
              )}
            </Panel>
            <Panel
              ctx={ctx}
              op="P255"
              args={{ query: { firm_id: workspace } }}
              title="Shifts"
            >
              {(d) => (
                <Rows items={d.items}>
                  {(s) => (
                    <Row
                      key={s.id}
                      title={label(s.kind)}
                      sub={date(s.starts_at) + " – " + date(s.ends_at)}
                      state={s.state}
                    />
                  )}
                </Rows>
              )}
            </Panel>
          </>
        ) : (
          <section>
            <h2>Register a management company</h2>
            <p>
              Choose an existing firm above or create one to begin company
              verification.
            </p>
            <Action
              name="Create firm"
              done={refresh}
              run={(v, key) =>
                call("P090", {
                  key,
                  body: {
                    legal_name: v.name,
                    registration_number: v.registration,
                    country_code: v.country,
                  },
                })
              }
            >
              <label>
                Legal name
                <input name="name" required minLength={2} />
              </label>
              <label>
                Registration number
                <input name="registration" required />
              </label>
              <label>
                Two-letter country code
                <input
                  name="country"
                  required
                  pattern="[A-Z]{2}"
                  placeholder="NG"
                />
              </label>
            </Action>
          </section>
        ))}
      {area === "setup" && (
        <>
          <Panel ctx={ctx} op="P262" title="Verification">
            {(d) => (
              <>
                <Rows
                  empty="No verification cases submitted."
                  items={d.items.filter((v) => (v.firm_id || "") === workspace)}
                >
                  {(x) => (
                    <Row
                      key={x.id}
                      title={label(x.verification_type)}
                      state={x.status}
                      sub={x.reason_code || date(x.created_at)}
                    />
                  )}
                </Rows>
                <Action
                  name={
                    workspace
                      ? "Open business verification"
                      : "Open identity verification"
                  }
                  confirm
                  run={(_, key) =>
                    call("P263", {
                      key,
                      body: {
                        ...firm,
                        verification_type: workspace ? "BUSINESS" : "IDENTITY",
                      },
                    })
                  }
                  done={refresh}
                />
              </>
            )}
          </Panel>
          <Panel
            ctx={ctx}
            op="P228"
            args={{ query: firm }}
            title="Professional profile"
          >
            {(p) => (
              <>
                <p>
                  <ShieldCheck /> {label(p.state)}
                </p>
                <Action
                  name="Save profile"
                  done={refresh}
                  run={(v, key) =>
                    call("P229", {
                      key,
                      body: {
                        ...firm,
                        version: p.version,
                        display_name: v.name,
                        bio: v.bio,
                      },
                    })
                  }
                >
                  <label>
                    Public name
                    <input
                      name="name"
                      defaultValue={p.display_name}
                      required
                      minLength={2}
                    />
                  </label>
                  <label>
                    Professional introduction
                    <textarea name="bio" defaultValue={p.bio} />
                  </label>
                </Action>
              </>
            )}
          </Panel>
        </>
      )}
    </>
  );
}
