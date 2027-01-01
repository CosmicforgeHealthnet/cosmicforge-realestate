import { useRef, useState, type ReactNode } from "react";
import { Action, Row, Rows, Panel, StepUp, type Context } from "./ui";
import { Loading } from "./ui";
import { call, useRead, label, date, money, Problem, type Args } from "./api";
import type { Operations, Result } from "./models";
type Path = Operations["P286"]["path"];
type Props = { ctx: Context; path: Path };
type Detail = Props & { id: string };
const amount = (n?: number | null, c?: string | null) =>
  n == null || !c ? "Amount unavailable" : money(n, c);
const stamp = (v?: string | null) => (v ? date(v) : "Date unavailable");
const note = (title: string, name = "note", minLength = 1, maxLength = 500) => (
  <label>
    {title}
    <textarea
      name={name}
      minLength={minLength}
      required
      maxLength={maxLength}
    />
  </label>
);
const confirm = (text: string) => (
  <label>
    <input type="checkbox" required />
    {text}
  </label>
);
type ListOp =
  | "P184"
  | "P188"
  | "P203"
  | "P205"
  | "P207"
  | "P209"
  | "P210"
  | "P214"
  | "P219"
  | "P286";
function Pages<K extends ListOp>({
  op,
  args,
  ctx,
  children,
}: {
  op: K;
  args: Args<K>;
  ctx: Context;
  children: (d: Result<K>) => ReactNode;
}) {
  const [trail, visit] = useState<string[]>([]);
  const read = useRead<K>(
    op,
    { ...args, query: { ...args.query, cursor: trail.at(-1), limit: "15" } },
    ctx.epoch,
  );
  if (!read.data) return <Loading {...read} />;
  const next = read.data.next_cursor;
  return (
    <>
      {children(read.data)}
      <div className="actions">
        {!!trail.length && (
          <button onClick={() => visit(trail.slice(0, -1))}>
            Previous page
          </button>
        )}
        {next && (
          <button onClick={() => visit([...trail, next])}>Next page</button>
        )}
      </div>
    </>
  );
}
export function Professionals({ ctx, path }: Props) {
  const [tab, open] = useState("Requests"),
    [id, focus] = useState(""),
    [query, filter] = useState<Operations["P286"]["query"]>({});
  const [change, reload] = useState(0);
  const local = {
    ...ctx,
    epoch: ctx.epoch + change,
    refresh: () => reload((n) => n + 1),
  };
  const go = (t: string, v = "") => {
    open(t);
    focus(v);
  };
  const list = { path };
  const props = { ctx: local, path, id };
  return (
    <section className="professionals">
      <h2>Professional services</h2>
      <p>
        Request advice or a visit for this property. The owner reviews
        commitments, prices and payments.
      </p>
      <nav aria-label="Professional services">
        {[
          "Requests",
          "Find a service",
          "Visits",
          "Engagements",
          "Reports",
          "Complaints",
          "Timeline",
        ].map((t) => (
          <button key={t} aria-pressed={t === tab} onClick={() => go(t)}>
            {t}
          </button>
        ))}
      </nav>
      {id && (
        <button onClick={() => focus("")}>Back to {tab.toLowerCase()}</button>
      )}
      {tab === "Find a service" &&
        (id ? (
          <Offer {...props} created={(v) => go("Requests", v)} />
        ) : (
          <>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                const f = new FormData(e.currentTarget);
                filter({
                  jurisdiction:
                    String(f.get("region")).trim().toUpperCase() || undefined,
                  language:
                    String(f.get("language")).trim().toLowerCase() || undefined,
                  sort: String(f.get("sort")),
                });
              }}
            >
              <label>
                Region code
                <input name="region" placeholder="NG-LA" maxLength={10} />
              </label>
              <label>
                Language code
                <input name="language" placeholder="en" maxLength={2} />
              </label>
              <label>
                Order by
                <select name="sort">
                  {["relevance", "rating", "fee", "newest"].map((t) => (
                    <option key={t} value={t}>
                      {label(t)}
                    </option>
                  ))}
                </select>
              </label>
              <button>Search services</button>
            </form>
            <Pages
              key={JSON.stringify(query)}
              op="P286"
              args={{ path, query: { ...query, accepting: "true" } }}
              ctx={local}
            >
              {(d) => (
                <Rows
                  items={d.items ?? []}
                  empty="No matching services accepting new work."
                >
                  {(x) => (
                    <Row
                      key={x.id}
                      title={x.title || label(x.service || "Service")}
                      sub={[
                        x.provider_name,
                        x.jurisdictions?.join(", "),
                        x.fee_from_minor != null
                          ? "From " + amount(x.fee_from_minor, x.currency)
                          : "Quote on request",
                        x.rating_average != null
                          ? x.rating_average +
                            " / 5 · " +
                            x.rating_count +
                            " ratings"
                          : "",
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                      open={x.id ? () => focus(x.id!) : undefined}
                    />
                  )}
                </Rows>
              )}
            </Pages>
          </>
        ))}
      {tab === "Requests" &&
        (id ? (
          <Request {...props} />
        ) : (
          <Pages ctx={local} op="P219" args={list}>
            {(d) => (
              <Rows
                items={d.items ?? []}
                empty="No requests yet. Choose Find a service to ask for a quote."
              >
                {(x) => (
                  <Row
                    key={x.id}
                    title={x.purpose || label(x.service || "Request")}
                    sub={stamp(x.created_at)}
                    state={x.state}
                    open={x.id ? () => focus(x.id!) : undefined}
                  />
                )}
              </Rows>
            )}
          </Pages>
        ))}
      {tab === "Visits" && (
        <Pages op="P184" ctx={local} args={list}>
          {(d) => (
            <Rows items={d.items ?? []}>
              {(x) => (
                <article key={x.id}>
                  <Row
                    title={x.title || "Visit"}
                    state={x.state}
                    sub={stamp(x.starts_at) + " – " + stamp(x.ends_at)}
                  />
                  <p>
                    {x.directions} {x.access_requirements}
                  </p>
                  {x.id &&
                    x.version &&
                    ["PROPOSED", "CONFIRMED"].includes(x.state || "") && (
                      <>
                        {x.state === "PROPOSED" && (
                          <Action
                            name="Confirm visit"
                            confirm
                            done={local.refresh}
                            run={(_, key) =>
                              call("P185", {
                                path: { ...path, id: x.id! },
                                key,
                                body: {
                                  version: x.version!,
                                  state: "CONFIRMED",
                                  allows_access: false,
                                },
                              })
                            }
                          >
                            <p>
                              Confirm the appointment only. Access must be
                              arranged separately.
                            </p>
                          </Action>
                        )}
                        <details>
                          <summary>Cancel visit</summary>
                          <Action
                            name="Cancel visit"
                            confirm
                            done={local.refresh}
                            run={(v, key) =>
                              call("P185", {
                                path: { ...path, id: x.id! },
                                key,
                                body: {
                                  version: x.version!,
                                  state: "CANCELLED",
                                  reason: v.note,
                                },
                              })
                            }
                          >
                            {note("Reason")}
                          </Action>
                        </details>
                      </>
                    )}
                </article>
              )}
            </Rows>
          )}
        </Pages>
      )}
      {tab === "Engagements" &&
        (id ? (
          <Engagement {...props} />
        ) : (
          <Pages op="P203" ctx={local} args={list}>
            {(d) => (
              <Rows items={d.items ?? []}>
                {(x) => (
                  <Row
                    key={x.id}
                    title={label(x.service || "Engagement")}
                    state={x.state}
                    sub={amount(x.fee_minor, x.currency)}
                    open={x.id ? () => focus(x.id!) : undefined}
                  />
                )}
              </Rows>
            )}
          </Pages>
        ))}
      {tab === "Reports" &&
        (id ? (
          <ProfessionalReport {...props} />
        ) : (
          <Pages op="P214" ctx={local} args={list}>
            {(d) => (
              <Rows items={d.items ?? []}>
                {(x) => (
                  <Row
                    key={x.id}
                    title={x.title || "Report"}
                    state={x.state}
                    sub={stamp(x.delivered_at || x.created_at)}
                    open={x.id ? () => focus(x.id!) : undefined}
                  />
                )}
              </Rows>
            )}
          </Pages>
        ))}
      {tab === "Complaints" && <Complaints {...props} />}
      {tab === "Timeline" && (
        <Panel op="P226" args={list} ctx={local} title="Engagement history">
          {(d) => (
            <>
              <Rows items={d.steps ?? []}>
                {(x) => (
                  <Row
                    key={x.id + "-" + x.action + "-" + x.at}
                    title={x.title || label(x.action || "Update")}
                    sub={
                      stamp(x.at) +
                      (x.currency
                        ? " · " + amount(x.amount_minor, x.currency)
                        : "")
                    }
                    state={x.state}
                  />
                )}
              </Rows>
              {d.more && (
                <p>
                  Recent activity only. Open the relevant engagement for more.
                </p>
              )}
            </>
          )}
        </Panel>
      )}
    </section>
  );
}
function Offer({
  ctx,
  path,
  id,
  created,
}: Detail & { created: (id: string) => void }) {
  const read = useRead("P287", { path: { ...path, id } }, ctx.epoch),
    x = read.data;
  if (!x) return <Loading {...read} />;
  return (
    <>
      <h3>{x.title}</h3>
      <b>{x.provider_name}</b>
      <p>{x.description}</p>
      <p>
        {x.fee_from_minor != null
          ? "From " + amount(x.fee_from_minor, x.currency)
          : "Price by quotation"}{" "}
        · {label(x.fee_basis || "")}{" "}
        {x.turnaround_days ? " · " + x.turnaround_days + " days" : ""}
      </p>
      {x.practitioners?.map((p) => (
        <Row
          key={p.account_id}
          title={p.name || "Professional"}
          sub={[
            p.profession,
            p.issuing_body,
            p.region,
            "Valid until " + stamp(p.valid_until),
          ].join(" · ")}
        />
      ))}
      <p>{x.notice}</p>
      {!x.accepting || !x.service ? (
        <p>Currently unavailable.</p>
      ) : (
        <Action
          name="Request a quote"
          confirm
          done={() => {}}
          run={async (v, key) => {
            const current = await call("P287", { path: { ...path, id } });
            if (
              !current.accepting ||
              current.id !== id ||
              current.service !== x.service ||
              current.published_version !== x.published_version
            )
              throw new Problem(409, "VERSION_CONFLICT");
            const r = await call("P220", {
              path,
              key,
              body: {
                offering_id: id,
                service: x.service!,
                requester_name: ctx.me.display_name,
                jurisdiction: v.region,
                purpose: v.purpose,
                scope: v.scope,
                currency: v.currency.toUpperCase(),
                confidential: !!v.private,
                deadline: v.deadline || undefined,
                deliverables: v.outputs
                  .split("\n")
                  .map((t) => t.trim())
                  .filter(Boolean),
              },
            });
            created(r.id || "");
          }}
        >
          <label>
            Location
            <select required name="region">
              {x.jurisdictions?.map((j) => (
                <option key={j}>{j}</option>
              ))}
            </select>
          </label>
          <label>
            Currency
            <input
              name="currency"
              defaultValue={x.currency || ""}
              pattern="[A-Za-z]{3}"
              required
            />
          </label>
          <label>
            Purpose
            <input name="purpose" required minLength={5} maxLength={300} />
          </label>
          {note("Scope of work", "scope", 10, 5000)}
          <label>
            Deliverables, one per line
            <textarea
              name="outputs"
              onInput={(e) => {
                const lines = e.currentTarget.value
                  .split("\n")
                  .map((t) => t.trim())
                  .filter(Boolean);
                e.currentTarget.setCustomValidity(
                  lines.length > 30 || lines.some((l) => [...l].length > 200)
                    ? "Use at most 30 deliverables of 200 characters each."
                    : "",
                );
              }}
            />
            <small>Up to 30 deliverables, 200 characters each.</small>
          </label>
          <label>
            Requested deadline
            <input type="date" name="deadline" />
          </label>
          <label>
            <input name="private" type="checkbox" />
            Treat as confidential
          </label>
          <p>Sent by {ctx.me.display_name}. This requests a quote only.</p>
        </Action>
      )}
    </>
  );
}
function Request({ ctx, path: base, id }: Detail) {
  const path = { ...base, id },
    r = useRead("P221", { path }, ctx.epoch),
    x = r.data;
  if (!x) return <Loading {...r} />;
  const active = x.state === "OPEN" || x.state === "QUOTED";
  return (
    <>
      <Row title={x.purpose || "Request"} state={x.state} sub={x.scope} />
      {x.confidential && <p>Confidential request</p>}
      {x.deadline && <p>Requested by {x.deadline.slice(0, 10)}</p>}
      {x.deliverables?.map((t) => (
        <p key={t}>{t}</p>
      ))}
      {x.conflict && (
        <Panel
          op="P222"
          ctx={ctx}
          args={{ path }}
          title="Conflicts of interest"
        >
          {(c) => (
            <>
              <b>{label(c.outcome || "Not reviewed")}</b>
              <p>{c.statement}</p>
              {c.interests?.map((t) => (
                <Row key={t.code} title={label(t.code)} sub={t.detail} />
              ))}
              {c.findings?.map((t) => (
                <Row
                  key={t.code}
                  title={label(t.code || "Finding")}
                  sub={t.detail}
                />
              ))}
              {active && c.digest && c.outcome === "WAIVER_REQUIRED" && (
                <>
                  <StepUp />
                  <Action
                    confirm
                    name="Waive disclosed conflict"
                    done={ctx.refresh}
                    run={(v, key) =>
                      call("P223", {
                        path,
                        key,
                        body: { digest: c.digest!, name: v.name },
                      })
                    }
                  >
                    {confirm(
                      "I have reviewed these conflicts and am authorised to waive them.",
                    )}
                    <label>
                      Full name
                      <input
                        name="name"
                        maxLength={150}
                        minLength={2}
                        required
                      />
                    </label>
                  </Action>
                </>
              )}
            </>
          )}
        </Panel>
      )}
      <h3>Quotes</h3>
      <Rows items={x.quotes ?? []}>
        {(q) => (
          <article key={q.id}>
            <Row
              title={amount(q.amount_minor, q.currency)}
              sub={
                "Expenses up to " +
                amount(q.expense_cap_minor, q.currency) +
                " · Valid until " +
                stamp(q.valid_until)
              }
              state={q.state}
            />
            {q.lines?.map((l) => (
              <Row
                key={l.code}
                title={l.description}
                sub={amount(l.amount_minor, q.currency)}
              />
            ))}
            {q.deliverables?.map((t, i) => (
              <p key={i}>{t}</p>
            ))}
            <details>
              <summary>Scope, expenses and cancellation</summary>
              {q.starts_on && <p>Starts {q.starts_on.slice(0, 10)}</p>}
              {q.ends_on && <p>Ends {q.ends_on.slice(0, 10)}</p>}
              {q.assumptions && <Row title="Assumptions" sub={q.assumptions} />}
              {q.reliance && <Row title="Reliance" sub={q.reliance} />}
              {q.exclusions && <Row title="Exclusions" sub={q.exclusions} />}
              {q.expense_policy && (
                <Row title="Expenses" sub={q.expense_policy} />
              )}
              {q.cancellation_terms && (
                <Row title="Cancellation" sub={q.cancellation_terms} />
              )}
              {q.no_show_fee_minor != null && (
                <Row
                  title="Missed appointment fee"
                  sub={amount(q.no_show_fee_minor, q.currency)}
                />
              )}
            </details>
            {active && q.state === "ISSUED" && (
              <p>
                The property principal must arrange any appointment and
                authorise costs separately. This quote does not engage the
                professional.
              </p>
            )}
            {active && q.id && q.state === "ISSUED" && (
              <Action
                confirm
                name="Decline quote"
                done={ctx.refresh}
                run={(v, key) =>
                  call("P213", {
                    path: { ...base, id: q.id! },
                    key,
                    body: { reason: v.note },
                  })
                }
              >
                {note("Reason")}
              </Action>
            )}
          </article>
        )}
      </Rows>
      {active && <Conversation ctx={ctx} path={base} id={id} />}
      <h3>Messages</h3>
      {x.messages?.map((m) => (
        <Row
          key={m.id}
          title={m.body || ""}
          sub={label(m.side || "") + " · " + stamp(m.created_at)}
        />
      ))}
      {active && (
        <>
          <Action
            name="Send message"
            done={ctx.refresh}
            run={(v, key) =>
              call("P224", { path, key, body: { body: v.note } })
            }
          >
            {note("Message", "note", 2, 3000)}
          </Action>
          <details>
            <summary>Withdraw request</summary>
            <Action
              name="Withdraw request"
              confirm
              done={ctx.refresh}
              run={(v, key) =>
                call("P225", { path, key, body: { reason: v.note } })
              }
            >
              {note("Reason")}
            </Action>
          </details>
        </>
      )}
    </>
  );
}

function ComplaintEvidence({ ctx, path, id }: Detail) {
  const { data, ...loading } = useRead(
    "P208",
    { path: { ...path, id } },
    ctx.epoch,
  );
  const [picked, select] = useState<string[]>([]);
  if (!data) return <Loading {...loading} />;
  const files = (data.items || []).filter(
    (file) =>
      file.id &&
      file.mandate_id === id &&
      file.client_visible &&
      file.media_id &&
      ["ACCEPTED", "PROVIDED"].includes(file.state || ""),
  );
  if (!files.length)
    return <p>No shared documents are available for this complaint.</p>;
  return (
    <fieldset>
      <legend>Supporting documents (optional)</legend>
      <p>
        Choose only documents relevant to the complaint. They will be retained
        for review.
      </p>
      {files.map((file) => {
        const key = file.id!,
          checked = picked.includes(key);
        return (
          <label key={key}>
            <input
              type="checkbox"
              name={"document-" + key}
              value={key}
              checked={checked}
              disabled={!checked && picked.length >= 30}
              onChange={(event) =>
                select(
                  event.target.checked
                    ? [...picked, key]
                    : picked.filter((v) => v !== key),
                )
              }
            />
            {file.label || "Shared document"} ·{" "}
            {label(file.category || "Other")} · {stamp(file.updated_at)}
          </label>
        );
      })}
      <small role="status">{picked.length} of 30 selected</small>
    </fieldset>
  );
}

function Engagement({ ctx, path: base, id }: Detail) {
  const [view, set] = useState("Overview"),
    [invoice, review] = useState(""),
    [charge, inspect] = useState("");
  const path = { ...base, id },
    args = { path };
  return (
    <>
      <label>
        Engagement details
        <select value={view} onChange={(e) => set(e.target.value)}>
          {[
            "Overview",
            "Questions",
            "Data room",
            "Approvals",
            "Invoices",
            "Escalations",
            "Raise a complaint",
          ].map((v) => (
            <option key={v}>{v}</option>
          ))}
        </select>
      </label>
      {view === "Overview" && (
        <Panel op="P204" ctx={ctx} args={args} title="Terms & changes">
          {(d) => (
            <>
              <Row
                title={d.title || label(d.service || "Engagement")}
                state={d.state}
                sub={d.jurisdiction}
              />
              <Row title="Fee" sub={amount(d.fee_minor, d.currency)} />
              <Row
                title="Expense limit"
                sub={amount(d.expense_cap_minor, d.currency)}
              />
              {d.starts_on && (
                <p>
                  From {d.starts_on.slice(0, 10)}{" "}
                  {d.ends_on && "to " + d.ends_on.slice(0, 10)}
                </p>
              )}
              {d.changes?.map((c) => (
                <Row
                  key={c.id}
                  title={c.description || "Change"}
                  state={c.state}
                  sub={amount(c.amount_minor, d.currency)}
                />
              ))}
            </>
          )}
        </Panel>
      )}
      {view === "Questions" && (
        <>
          <Pages op="P210" args={args} ctx={ctx}>
            {(d) => (
              <Rows items={d.items ?? []}>
                {(q) => (
                  <article key={q.id}>
                    <Row
                      title={q.question || "Question"}
                      state={q.state}
                      sub={q.answer || stamp(q.created_at)}
                    />
                    {q.id && q.side === "PROVIDER" && q.state === "OPEN" && (
                      <Action
                        name="Reply"
                        done={ctx.refresh}
                        run={(v, key) =>
                          call("P212", {
                            path: { ...path, question_id: q.id! },
                            key,
                            body: { answer: v.note },
                          })
                        }
                      >
                        {note("Your answer", "note", 1, 5000)}
                      </Action>
                    )}
                  </article>
                )}
              </Rows>
            )}
          </Pages>
          <Action
            name="Ask the professional"
            done={ctx.refresh}
            run={(v, key) =>
              call("P211", { path, key, body: { question: v.note } })
            }
          >
            {note("New question", "note", 5, 3000)}
          </Action>
        </>
      )}
      {view === "Data room" && (
        <Panel op="P208" args={args} ctx={ctx} title="Evidence">
          {(d) => (
            <Rows items={d.items ?? []}>
              {(x) => (
                <article key={x.id}>
                  <Row
                    key={x.id}
                    title={x.label || "Document"}
                    state={x.state}
                    sub={[
                      x.category,
                      x.confidentiality,
                      x.provenance,
                      x.due_on && "Due " + x.due_on.slice(0, 10),
                    ]
                      .filter(Boolean)
                      .join(" · ")}
                  />
                  {x.id &&
                    x.media_id &&
                    ["PROVIDED", "ACCEPTED"].includes(x.state || "") && (
                      <Download path={{ ...base, id: x.id }} />
                    )}
                  {x.id &&
                    x.requested_from === "CLIENT" &&
                    ["REQUESTED", "UNAVAILABLE", "REJECTED"].includes(
                      x.state || "",
                    ) && (
                      <Upload
                        path={{ ...base, id: x.id }}
                        engagement={id}
                        ctx={ctx}
                      />
                    )}
                </article>
              )}
            </Rows>
          )}
        </Panel>
      )}
      {view === "Approvals" && (
        <Pages op="P205" args={args} ctx={ctx}>
          {(d) => (
            <Rows items={d.items ?? []}>
              {(x) => (
                <Row
                  key={x.id}
                  title={x.title || "Decision"}
                  state={x.state}
                  sub={[
                    x.detail,
                    x.reason,
                    x.currency && amount(x.amount_minor, x.currency),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                />
              )}
            </Rows>
          )}
        </Pages>
      )}
      {view === "Escalations" && (
        <Pages op="P207" args={args} ctx={ctx}>
          {(d) => (
            <Rows items={d.items ?? []}>
              {(x) => (
                <article key={x.id}>
                  <Row
                    title={x.title || "Escalation"}
                    sub={x.advice}
                    state={x.state}
                  />
                  <p>{x.resolution}</p>
                  {!x.resolved_at && (
                    <p>
                      {x.acknowledged_at
                        ? "Receipt confirmed. The issue is still open."
                        : "Acknowledging confirms you read the warning. The issue stays open until it is resolved."}
                    </p>
                  )}
                  {x.id && !x.acknowledged_at && !x.resolved_at && (
                    <Action
                      name="Acknowledge escalation"
                      confirm
                      done={ctx.refresh}
                      run={(_, key) =>
                        call("P195", { path: { ...base, id: x.id! }, key })
                      }
                    />
                  )}
                </article>
              )}
            </Rows>
          )}
        </Pages>
      )}
      {view === "Invoices" &&
        (!invoice ? (
          <Pages op="P209" args={args} ctx={ctx}>
            {(d) => (
              <Rows items={d.items ?? []}>
                {(x) => (
                  <Row
                    key={x.id}
                    title={x.number || "Invoice"}
                    sub={amount(x.total_minor, x.currency)}
                    state={x.state}
                    open={() => review(x.id!)}
                  />
                )}
              </Rows>
            )}
          </Pages>
        ) : (
          <>
            <button
              onClick={() => {
                review("");
                inspect("");
              }}
            >
              All invoices
            </button>
            <Panel
              op="P202"
              args={{ path: { ...base, id: invoice } }}
              ctx={ctx}
              title="Invoice"
            >
              {(d) => (
                <>
                  <Row
                    title={d.number || "Invoice"}
                    state={d.state}
                    sub={amount(d.total_minor, d.currency)}
                  />
                  {d.lines?.map((l, i) => (
                    <Row
                      key={i}
                      title={l.description || label(l.component || "Line")}
                      sub={amount(l.amount_minor, d.currency)}
                    />
                  ))}
                  <Row title="Tax" sub={amount(d.tax_minor, d.currency)} />
                  <Row
                    title="Credits"
                    sub={amount(d.credited_minor, d.currency)}
                  />
                  <h3>Charges</h3>
                  {d.charges?.map((c) => (
                    <Row
                      key={c.id}
                      title={c.label || "Charge"}
                      sub={amount(c.amount_minor, c.currency)}
                      state={c.state}
                      open={() => inspect(c.id!)}
                    />
                  ))}
                </>
              )}
            </Panel>
            {charge && (
              <Panel
                op="P186"
                ctx={ctx}
                args={{ path: { ...base, id: charge } }}
                title="Charge details"
              >
                {(c) => (
                  <>
                    <Row
                      title={c.label || "Charge"}
                      state={c.state}
                      sub={amount(c.amount_minor, c.currency)}
                    />
                    <p>
                      {c.reason} {c.dispute}
                    </p>
                    {c.disputed_at && !c.disputed_by_manager ? (
                      <p>
                        The principal opened this dispute. Only they can change
                        it.
                      </p>
                    ) : (
                      !["FAILED", "CANCELLED"].includes(c.state || "") && (
                        <Action
                          name={
                            c.disputed_at
                              ? "Withdraw dispute"
                              : "Dispute charge"
                          }
                          confirm
                          done={ctx.refresh}
                          run={(v, key) =>
                            call("P187", {
                              path: { ...base, id: charge },
                              key,
                              body: { open: !c.disputed_at, reason: v.note },
                            })
                          }
                        >
                          {note("Reason for this decision", "note", 5, 2000)}
                        </Action>
                      )
                    )}
                  </>
                )}
              </Panel>
            )}
          </>
        ))}
      {view === "Raise a complaint" && (
        <Action
          name="Submit complaint"
          confirm
          done={() => {
            set("Overview");
            ctx.refresh();
          }}
          run={(v, key) =>
            call("P206", {
              path,
              key,
              body: {
                kind: v.kind as Operations["P206"]["body"]["kind"],
                statement: v.statement,
                wanted: v.wanted,
                evidence_ids: Object.entries(v)
                  .filter(([k]) => k.startsWith("document-"))
                  .map(([, value]) => value),
              },
            })
          }
        >
          <label>
            Category
            <select name="kind">
              {[
                "SERVICE",
                "DELAY",
                "BILLING",
                "CONDUCT",
                "CONFLICT_OF_INTEREST",
                "CONFIDENTIALITY",
                "REPORT_QUALITY",
                "OTHER",
              ].map((v) => (
                <option key={v} value={v}>
                  {label(v)}
                </option>
              ))}
            </select>
          </label>
          {note("What happened?", "statement", 20, 5000)}
          {note("What would resolve the issue?", "wanted", 5, 1000)}
          <ComplaintEvidence key={id} ctx={ctx} path={base} id={id} />
        </Action>
      )}
    </>
  );
}
function ProfessionalReport({ ctx, path: base, id }: Detail) {
  const path = { ...base, id };
  return (
    <Panel ctx={ctx} op="P215" args={{ path }} title="Professional report">
      {(r) => {
        const ok =
          r.integrity?.content_intact &&
          r.integrity.current &&
          r.integrity.manifest_intact &&
          r.integrity.signatures_valid;
        return (
          <>
            <Row
              title={r.title || "Report"}
              state={r.state}
              sub={"Revision " + r.revision + " · " + stamp(r.delivered_at)}
            />
            {!ok && (
              <p role="status">
                This copy has not been confirmed current and intact. Check with
                the professional.
              </p>
            )}
            <p>{r.body?.plain_summary || r.body?.summary || r.content}</p>
            <p>{r.body?.methodology}</p>
            {r.body?.findings?.map((x, i) => (
              <article key={i}>
                <Row title={x.title} state={x.severity} sub={x.detail} />
                <p>{x.recommendation}</p>
              </article>
            ))}
            {r.body?.attachments?.map((e, i) => (
              <details key={e}>
                <summary>Attachment {i + 1}</summary>
                <Download path={path} evidence={e} />
              </details>
            ))}
            <h3>Conclusion</h3>
            <p>{r.body?.conclusion}</p>
            <p>{r.body?.limitations}</p>
            <p>{r.body?.reliance}</p>
            {r.acknowledged_at ? (
              <p>Receipt acknowledged {stamp(r.acknowledged_at)}</p>
            ) : (
              ok &&
              r.manifest_digest &&
              r.state === "SIGNED" && (
                <Action
                  name="Acknowledge report"
                  confirm
                  done={ctx.refresh}
                  run={(_, key) =>
                    call("P216", {
                      path,
                      key,
                      body: { manifest_digest: r.manifest_digest! },
                    })
                  }
                >
                  {confirm("I have read this revision.")}
                </Action>
              )
            )}
            {r.state === "SIGNED" && (
              <Action
                name="Query report"
                done={ctx.refresh}
                run={(v, key) =>
                  call("P218", { path, key, body: { notes: v.note } })
                }
              >
                {note("Question or correction", "note", 5, 3000)}
              </Action>
            )}
          </>
        );
      }}
    </Panel>
  );
}
function Complaints({ ctx, path }: Props) {
  return (
    <Pages op="P188" ctx={ctx} args={{ path }}>
      {(d) => (
        <Rows items={d.items ?? []}>
          {(x) => (
            <article key={x.id}>
              <Row
                title={label(x.kind || "Complaint")}
                state={x.state}
                sub={stamp(x.created_at)}
              />
              <p>{x.statement}</p>
              {x.wanted && (
                <p>
                  <strong>Requested outcome</strong> · {x.wanted}
                </p>
              )}
              {!!x.evidence_ids?.length && (
                <p>
                  {x.evidence_ids.length === 1
                    ? "1 supporting document"
                    : x.evidence_ids.length + " supporting documents"}
                </p>
              )}
              {x.state === "OPEN" && x.respond_by && (
                <p>Response due {stamp(x.respond_by)}</p>
              )}
              {x.response && (
                <p>
                  <strong>Professional’s response</strong> · {x.response}
                </p>
              )}
              {x.proposal && (
                <p>
                  <strong>Proposal</strong> · {x.proposal}
                </p>
              )}
              {x.resolution && (
                <p>
                  <strong>Decision</strong> · {x.resolution}
                </p>
              )}
              {x.id &&
                x.version &&
                (x.state === "OPEN" || x.state === "ANSWERED") && (
                  <Action
                    name="Submit decision"
                    confirm
                    done={ctx.refresh}
                    run={(v, key) =>
                      call("P190", {
                        path: { ...path, id: x.id! },
                        key,
                        body: {
                          version: x.version!,
                          note: v.note,
                          action:
                            v.decision as Operations["P190"]["body"]["action"],
                        },
                      })
                    }
                  >
                    <label>
                      Decision
                      <select required name="decision" defaultValue="">
                        <option value="">Choose a decision</option>
                        {x.state === "ANSWERED" && (
                          <option value="ACCEPT">
                            Accept proposed resolution
                          </option>
                        )}
                        <option value="WITHDRAW">Withdraw complaint</option>
                        {(x.state === "ANSWERED" ||
                          (x.respond_by &&
                            Date.parse(x.respond_by) < Date.now())) && (
                          <option value="ESCALATE">Escalate for review</option>
                        )}
                      </select>
                    </label>
                    {note("Reason", "note", 1, 2000)}
                  </Action>
                )}
              {x.appeal_state && <Row title="Appeal" state={x.appeal_state} />}
              {x.id && !x.appeal_state && x.state === "DISMISSED" && (
                <Action
                  name="Appeal dismissal"
                  confirm
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P189", {
                      path: { ...path, id: x.id! },
                      key,
                      body: {
                        statement: v.note,
                        reason: v.reason as "WRONG_DECISION" | "NEW_EVIDENCE",
                      },
                    })
                  }
                >
                  <label>
                    Basis
                    <select name="reason">
                      <option value="WRONG_DECISION">Incorrect decision</option>
                      <option value="NEW_EVIDENCE">New evidence</option>
                    </select>
                  </label>
                  {note("Appeal statement", "note", 20, 3000)}
                </Action>
              )}
            </article>
          )}
        </Rows>
      )}
    </Pages>
  );
}

type FilePath = Path & { id: string };
async function checksum(blob: Blob) {
  return Array.from(
    new Uint8Array(
      await crypto.subtle.digest("SHA-256", await blob.arrayBuffer()),
    ),
    (n) => n.toString(16).padStart(2, "0"),
  ).join("");
}
function Download({ path, evidence }: { path: FilePath; evidence?: string }) {
  const [status, tell] = useState("");
  return (
    <Action
      name="Download securely"
      done={() => {}}
      run={async (v, key) => {
        tell("Checking document access…");
        try {
          const body = { purpose: v.reason };
          const ticket = evidence
            ? await call("P217", {
                key,
                path: { ...path, evidence_id: evidence },
                body,
              })
            : await call("P196", { key, path, body });
          if (!ticket.url || ticket.method !== "GET" || !ticket.sha256)
            throw new Problem(502, "INVALID_TRANSFER");
          const file = await fetch(ticket.url, {
            credentials: "omit",
            referrerPolicy: "no-referrer",
            redirect: "error",
            cache: "no-store",
            signal: AbortSignal.timeout(90000),
          });
          if (!file.ok) throw new Problem(502, "TRANSFER_FAILED");
          const blob = await file.blob();
          if ((await checksum(blob)) !== ticket.sha256.toLowerCase())
            throw new Problem(502, "CHECKSUM_FAILED");
          const a = document.createElement("a");
          const extension =
            (
              {
                "application/pdf": "pdf",
                "image/jpeg": "jpg",
                "image/png": "png",
              } as Record<string, string>
            )[blob.type] || "bin";
          a.href = URL.createObjectURL(
            new Blob([blob], { type: "application/octet-stream" }),
          );
          a.download = "ownesto-document." + extension;
          a.click();
          setTimeout(() => URL.revokeObjectURL(a.href), 60000);
          tell(ticket.watermark || "Download requested");
        } catch (e) {
          tell("");
          throw e;
        }
      }}
    >
      <label>
        Purpose of access
        <input name="reason" required minLength={3} maxLength={100} />
      </label>
      <span role="status">{status}</span>
    </Action>
  );
}
type Ticket = {
  url?: string;
  method?: string;
  headers?: Record<string, unknown>;
};
async function put(ticket: Ticket, file: Blob) {
  if (!ticket.url || ticket.method !== "PUT")
    throw new Problem(502, "INVALID_TRANSFER");
  const headers = new Headers();
  for (const [k, v] of Object.entries(ticket.headers || {})) {
    if (
      typeof v !== "string" ||
      /^(authorization|cookie|proxy-authorization)$/i.test(k)
    )
      throw new Problem(502, "INVALID_TRANSFER");
    headers.set(k, v);
  }
  const r = await fetch(ticket.url, {
    method: "PUT",
    body: file,
    headers,
    credentials: "omit",
    redirect: "error",
    referrerPolicy: "no-referrer",
    signal: AbortSignal.timeout(90000),
  });
  if (!r.ok) throw new Problem(502, "TRANSFER_FAILED");
}
function Upload({
  ctx,
  path,
  engagement,
}: {
  ctx: Context;
  path: FilePath;
  engagement: string;
}) {
  const [status, tell] = useState(""),
    input = useRef<HTMLInputElement>(null);
  const attempt = useRef({
    key: crypto.randomUUID(),
    id: "",
    uploaded: false,
    finished: false,
  });
  return (
    <Action
      name="Attach document"
      confirm
      done={ctx.refresh}
      run={async (v) => {
        const file = input.current?.files?.[0];
        if (
          !file ||
          !file.size ||
          file.size > 50 * 1024 * 1024 ||
          !["image/png", "image/jpeg", "application/pdf"].includes(file.type)
        )
          throw new Problem(422, "INVALID_FILE");
        const s = attempt.current,
          large = file.size > 8 * 1024 * 1024;
        const active = () => {
          if (s !== attempt.current || input.current?.files?.[0] !== file)
            throw new Problem(409, "VERSION_CONFLICT");
        };
        const digest = await checksum(file);
        active();
        try {
          if (!s.uploaded) {
            tell("Preparing secure upload…");
            const ticket = await call("P198", {
              key: s.key,
              path: {
                mandate_source: path.mandate_source,
                mandate_id: path.mandate_id,
              },
              body: {
                mime_type: file.type,
                filename:
                  "evidence." +
                  (file.type === "application/pdf"
                    ? "pdf"
                    : file.type.split("/")[1]),
                size_bytes: file.size,
                checksum_sha256: digest,
                resumable: large,
              },
            });
            if (!ticket.media_id || (s.id && ticket.media_id !== s.id))
              throw new Problem(502, "WRONG_DOCUMENT");
            active();
            s.id = ticket.media_id;
            if (ticket.parts) {
              let last = -1;
              while (true) {
                active();
                const plan = await call("P201", {
                  path: {
                    mandate_source: path.mandate_source,
                    mandate_id: path.mandate_id,
                    media_id: s.id,
                  },
                });
                const received = plan.received ?? [];
                const count = received.length;
                const size = plan.part_size_bytes,
                  total = plan.part_count;
                if (
                  !size ||
                  !total ||
                  !Number.isSafeInteger(size) ||
                  size <= 0 ||
                  total !== Math.ceil(file.size / size) ||
                  new Set(received).size !== count ||
                  received.some(
                    (n) => !Number.isSafeInteger(n) || n < 1 || n > total,
                  )
                )
                  throw new Problem(502, "INCOMPLETE_PLAN");
                if (count === total) break;
                if (
                  count <= last ||
                  !plan.next?.length ||
                  !plan.part_size_bytes
                )
                  throw new Problem(502, "TRANSFER_FAILED");
                last = count;
                const sent = new Set(received);
                for (const part of plan.next) {
                  active();
                  if (
                    !part.number ||
                    !Number.isSafeInteger(part.number) ||
                    sent.has(part.number) ||
                    part.number < 1 ||
                    part.number > total ||
                    part.size_bytes !==
                      Math.min(size, file.size - (part.number - 1) * size)
                  )
                    throw new Problem(502, "INCOMPLETE_PLAN");
                  tell(
                    "Uploading part " + part.number + " of " + plan.part_count,
                  );
                  sent.add(part.number);
                  const start = (part.number - 1) * size;
                  await put(part, file.slice(start, start + part.size_bytes));
                }
              }
            } else await put(ticket, file);
            s.uploaded = true;
          }
          const media = {
            mandate_source: path.mandate_source,
            mandate_id: path.mandate_id,
            media_id: s.id,
          };
          if (!s.finished) {
            active();
            const finished = await call("P200", {
              key: s.key + "-finish",
              path: media,
            });
            if (finished.media_id !== s.id)
              throw new Problem(502, "WRONG_DOCUMENT");
            s.finished = true;
          }
          tell("Waiting for the document security scan…");
          for (let i = 0; i < 30; i++) {
            active();
            const check = await call("P199", { path: media });
            if (check.media_id !== s.id)
              throw new Problem(502, "WRONG_DOCUMENT");
            if (check.status === "READY") {
              active();
              const receipt = await call("P197", {
                key: s.key + "-link",
                path,
                body: { media_id: s.id, provenance: v.source },
              });
              if (
                receipt.id !== path.id ||
                receipt.mandate_id !== engagement ||
                receipt.media_id !== s.id ||
                receipt.state !== "PROVIDED" ||
                receipt.sha256?.toLowerCase() !== digest ||
                receipt.size_bytes !== file.size
              )
                throw new Problem(502, "WRONG_DOCUMENT");
              return;
            }
            if (
              ["FAILED", "QUARANTINED", "REJECTED", "DELETED"].includes(
                check.status || "",
              )
            )
              throw new Problem(422, "DOCUMENT_UNAVAILABLE");
            await new Promise((resolve) => setTimeout(resolve, 1500));
          }
          throw new Problem(503, "SCAN_PENDING");
        } catch (e) {
          tell("Review the file and status before retrying.");
          throw e;
        }
      }}
    >
      <label>
        PDF or image up to 50 MB
        <input
          type="file"
          ref={input}
          accept="image/png,image/jpeg,application/pdf"
          required
          onChange={() => {
            attempt.current = {
              key: crypto.randomUUID(),
              id: "",
              uploaded: false,
              finished: false,
            };
            tell("");
          }}
        />
      </label>
      <label>
        Where did the document come from?
        <input required name="source" minLength={3} maxLength={500} />
      </label>
      <span role="status">{status}</span>
    </Action>
  );
}
function Conversation({ ctx, path, id }: Detail) {
  const [room, open] = useState(""),
    [epoch, refresh] = useState(0);
  const r = useRead(
    "P192",
    { path: { ...path, id: room } },
    ctx.epoch + epoch,
    !!room,
  );
  const fields = (v: Record<string, string>) => ({
    messages: !!v.messages,
    voice: !!v.voice,
    video: !!v.video,
  });
  const modes = (["messages", "voice", "video"] as const).map((m) => (
    <label key={m}>
      <input
        type="checkbox"
        name={m}
        defaultChecked={r.data?.consent?.[m] ?? false}
      />
      {label(m)}
    </label>
  ));
  return (
    <details>
      <summary>Conversation permissions</summary>
      {!room ? (
        <Action
          name="Open conversation"
          confirm
          done={() => {}}
          run={async (v, key) => {
            const d = await call("P191", {
              path,
              key,
              body: { ...fields(v), subject_id: id, subject_type: "REQUEST" },
            });
            if (!d.id) throw new Problem(502, "NO_CONTEXT");
            open(d.id);
          }}
        >
          {modes}
        </Action>
      ) : !r.data ? (
        <Loading {...r} />
      ) : (
        <>
          <Row
            title={r.data.join?.provider || "Communication"}
            sub={
              r.data.join?.available
                ? r.data.join.modes?.map(label).join(" · ")
                : r.data.join?.reason
            }
            state={r.data.member_state}
          />
          <Action
            name="Update consent"
            done={() => refresh(epoch + 1)}
            run={(v, key) =>
              call("P193", {
                key,
                path: { ...path, id: room },
                body: fields(v),
              })
            }
          >
            {modes}
          </Action>
          <Action
            name="Leave conversation"
            confirm
            done={() => open("")}
            run={(_, key) => call("P194", { key, path: { ...path, id: room } })}
          />
        </>
      )}
    </details>
  );
}
