import { useState } from "react";
import { call, label, date } from "./api";
import { CursorPanel, Panel, Action, Row, Rows, type Context } from "./ui";
import type { Operations, Result } from "./models";
import { Evidence } from "./evidence";
type Args = { ctx: Context };
const note = (
  <label>
    Details
    <textarea name="note" minLength={3} required maxLength={500} />
  </label>
);
const choices = (name: string, title: string, keys: string[]) => (
  <label>
    {title}
    <select required defaultValue="" name={name}>
      <option value="" disabled>
        Select
      </option>
      {keys.map((k) => (
        <option key={k} value={k}>
          {label(k)}
        </option>
      ))}
    </select>
  </label>
);
export function TeamSelect({
  ctx,
  exclude,
}: {
  ctx: Context;
  exclude?: string;
}) {
  if (!ctx.workspace) return <p>Assign to yourself</p>;
  return (
    <Panel
      ctx={ctx}
      op="P095"
      args={{ path: { firm_id: ctx.workspace } }}
      title="Team member"
    >
      {(d) => (
        <label>
          Choose a colleague
          <select name="member" required defaultValue="">
            <option value="" disabled>
              Select
            </option>
            {d.items
              .filter(
                (x) =>
                  x.state === "ACTIVE" &&
                  x.account_id !== exclude &&
                  Date.parse(x.effective_from) <= Date.now() &&
                  (!x.effective_to || Date.parse(x.effective_to) > Date.now()),
              )
              .map((x) => (
                <option value={x.account_id} key={x.id}>
                  {x.display_name} · {label(x.role_key)}
                </option>
              ))}
          </select>
        </label>
      )}
    </Panel>
  );
}
function OwnerTransfer({
  ctx,
  x,
  item,
}: {
  ctx: Context;
  x: Result<"P167">["items"][number];
  item: Result<"P120">["items"][number];
}) {
  const [open, toggle] = useState(false);
  const scope = { mandate_source: "OWNER" as const, mandate_id: x.mandate_id };
  if (!ctx.workspace || ctx.workspace !== x.firm_id) return null;
  return (
    <details onToggle={(e) => toggle(e.currentTarget.open)}>
      <summary>Transfer custody</summary>
      {open && (
        <Panel
          op="P057"
          title="Owner permission"
          args={{ query: scope }}
          ctx={ctx}
        >
          {(d) =>
            d.items.some((a) => a.action === "ACCESS_KEY_TRANSFER") ? (
              <Panel
                op="P058"
                title="Handover decisions"
                args={{ query: { ...scope, key_id: item.id } }}
                ctx={ctx}
              >
                {(history) => (
                  <Panel
                    op="P095"
                    title="Choose a colleague"
                    args={{ path: { firm_id: ctx.workspace! } }}
                    ctx={ctx}
                  >
                    {(team) => (
                      <>
                        <p>
                          Request the owner’s approval, then submit the approved
                          action in Manage this property. Return here when the
                          recipient is ready to take the key.
                        </p>
                        <Rows
                          items={team.items.filter(
                            (a) =>
                              a.state === "ACTIVE" &&
                              a.account_id !== ctx.me.id &&
                              Date.parse(a.effective_from) <= Date.now() &&
                              (!a.effective_to ||
                                Date.parse(a.effective_to) > Date.now()),
                          )}
                        >
                          {(a) => {
                            const payload = {
                              key_id: item.id,
                              to: a.account_id,
                              version: item.version,
                            };
                            const match = history.items.find((c) => {
                              const p = c.payload as Partial<
                                typeof payload
                              > | null;
                              return (
                                c.action === "ACCESS_KEY_TRANSFER" &&
                                c.mandate_source === "OWNER" &&
                                c.mandate_id === x.mandate_id &&
                                c.property_id === x.property_id &&
                                c.source_assignment_id ===
                                  x.source_assignment_id &&
                                c.actor_account_id === ctx.me.id &&
                                p?.key_id === item.id &&
                                p.to === a.account_id &&
                                p.version === item.version
                              );
                            });
                            const result = match?.result as {
                              state?: string;
                              to?: string;
                              key_id?: string;
                            } | null;
                            return (
                              <details key={a.id}>
                                <summary>
                                  {a.display_name} · {label(a.role_key)}
                                </summary>
                                {match?.state === "COMMITTED" &&
                                match.approval_request_id &&
                                result?.state === "APPROVED_BY_OWNER" &&
                                result.to === a.account_id &&
                                result.key_id === item.id ? (
                                  <Action
                                    name="Confirm physical transfer"
                                    confirm
                                    done={ctx.refresh}
                                    run={(v, key) =>
                                      call("P124", {
                                        path: { key_id: item.id },
                                        key,
                                        body: {
                                          to_account_id: a.account_id,
                                          version: item.version,
                                          note: v.note,
                                        },
                                      })
                                    }
                                  >
                                    <p>
                                      Owner approval recorded. Confirm only
                                      after handing over {item.label} to{" "}
                                      {a.display_name}.
                                    </p>
                                    {note}
                                  </Action>
                                ) : match &&
                                  !["CONFLICT", "DENIED"].includes(
                                    match.state,
                                  ) ? (
                                  <button
                                    onClick={() => ctx.go("inbox/" + match.id)}
                                  >
                                    Check original transfer decision
                                  </button>
                                ) : (
                                  <Action
                                    name="Ask for transfer approval"
                                    confirm
                                    done={ctx.refresh}
                                    run={(v, key) =>
                                      call("P019", {
                                        key,
                                        body: {
                                          ...scope,
                                          action: "ACCESS_KEY_TRANSFER",
                                          payload,
                                          summary: v.note,
                                        },
                                      })
                                    }
                                  >
                                    {note}
                                  </Action>
                                )}
                              </details>
                            );
                          }}
                        </Rows>
                      </>
                    )}
                  </Panel>
                )}
              </Panel>
            ) : (
              <p>The current mandate does not permit this transfer.</p>
            )
          }
        </Panel>
      )}
    </details>
  );
}
export function Custody({
  ctx,
  x,
}: Args & { x: Result<"P167">["items"][number] }) {
  const [active, set] = useState("");
  const scope = {
    mandate_source: x.mandate_source as "OWNER" | "BUSINESS",
    mandate_id: x.mandate_id,
  };
  const matches = (r: {
    mandate_source: string;
    mandate_id: string;
    property_id: string;
  }) =>
    r.mandate_source === x.mandate_source &&
    r.mandate_id === x.mandate_id &&
    r.property_id === x.property_id;
  if (
    ctx.workspace &&
    !ctx.manageFirm &&
    !ctx.capabilities.includes("inspection.perform")
  )
    return null;
  return (
    <section>
      <h2>Access and incidents</h2>
      <div className="actions">
        {["Key custody", "Insurance incidents"].map((n) => (
          <button
            key={n}
            onClick={() => set(active === n ? "" : n)}
            aria-pressed={active === n}
          >
            {n}
          </button>
        ))}
      </div>
      {active === "Key custody" && (
        <>
          <p>Keep PINs, access codes and passwords out of this register.</p>
          <details>
            <summary>Record key received</summary>
            <Action
              name="Record receipt"
              confirm
              done={ctx.refresh}
              run={(v, key) =>
                call("P121", {
                  key,
                  body: {
                    ...scope,
                    kind: v.kind as Operations["P121"]["body"]["kind"],
                    label: v.name,
                  },
                })
              }
            >
              {choices("kind", "Type", [
                "PHYSICAL_KEY",
                "ACCESS_CARD",
                "LOCKBOX",
                "SMART_ACCESS_GRANT",
                "REMOTE_CONTROL",
              ])}
              <label>
                Key label
                <input required minLength={2} maxLength={120} name="name" />
              </label>
            </Action>
          </details>
          <Panel ctx={ctx} title="Keys received or registered by you" op="P120">
            {(d) => (
              <Rows items={d.items.filter(matches)}>
                {(r) => {
                  const path = { key_id: r.id };
                  return (
                    <article key={r.id}>
                      <Row
                        title={r.label}
                        state={r.state}
                        sub={label(r.kind) + " · " + date(r.created_at)}
                      />
                      {r.state === "IN_CUSTODY" &&
                        r.custodian_id === ctx.me.id && (
                          <>
                            {ctx.workspace &&
                              ctx.manageFirm &&
                              (x.mandate_source === "OWNER" ? (
                                <OwnerTransfer {...{ ctx, x, item: r }} />
                              ) : (
                                <details>
                                  <summary>Transfer custody</summary>
                                  <Action
                                    name="Confirm transfer"
                                    confirm
                                    done={ctx.refresh}
                                    run={(v, key) =>
                                      call("P124", {
                                        path,
                                        key,
                                        body: {
                                          to_account_id: v.member,
                                          version: r.version,
                                          note: v.note,
                                        },
                                      })
                                    }
                                  >
                                    <TeamSelect ctx={ctx} exclude={ctx.me.id} />
                                    {note}
                                  </Action>
                                </details>
                              ))}
                            <details>
                              <summary>Return to owner</summary>
                              <Action
                                name="Record return"
                                confirm
                                done={ctx.refresh}
                                run={(v, key) =>
                                  call("P123", {
                                    path,
                                    key,
                                    body: { version: r.version, note: v.note },
                                  })
                                }
                              >
                                {note}
                              </Action>
                            </details>
                            <details>
                              <summary>Lost or compromised</summary>
                              <Action
                                name="Report compromise"
                                confirm
                                done={ctx.refresh}
                                run={(v, key) =>
                                  call("P122", {
                                    path,
                                    key,
                                    body: { version: r.version, note: v.note },
                                  })
                                }
                              >
                                {note}
                              </Action>
                            </details>
                          </>
                        )}
                    </article>
                  );
                }}
              </Rows>
            )}
          </Panel>
        </>
      )}
      {active === "Insurance incidents" && (
        <>
          <p>
            Record the incident here. Only the insurer or property source can
            confirm settlement.
          </p>
          <details>
            <summary>Report an incident</summary>
            <Action
              name="Record incident"
              confirm
              done={ctx.refresh}
              run={(v, key) =>
                call("P118", {
                  key,
                  body: {
                    ...scope,
                    incident_type:
                      v.kind as Operations["P118"]["body"]["incident_type"],
                    occurred_at: new Date(v.time).toISOString(),
                    description: v.description,
                    policy_ref: v.policy || undefined,
                  },
                })
              }
            >
              {choices("kind", "Incident", [
                "WATER_DAMAGE",
                "FIRE",
                "THEFT",
                "STORM",
                "ACCIDENTAL_DAMAGE",
                "LIABILITY",
                "OTHER",
              ])}
              <label>
                When it happened
                <input name="time" type="datetime-local" required />
              </label>
              <label>
                What happened
                <textarea
                  name="description"
                  minLength={10}
                  maxLength={1500}
                  required
                />
              </label>
              <label>
                Policy reference (optional)
                <input name="policy" maxLength={100} />
              </label>
            </Action>
          </details>
          <Panel ctx={ctx} title="Your reports" op="P117">
            {(d) => (
              <Rows items={d.items.filter(matches)}>
                {(r) => (
                  <article key={r.id}>
                    <Row
                      title={label(r.incident_type)}
                      state={r.state}
                      sub={date(r.occurred_at)}
                    />
                    <p>{r.description}</p>
                    <p>
                      {r.evidence_media?.length ?? 0} supporting{" "}
                      {r.evidence_media?.length === 1 ? "file" : "files"}
                    </p>
                    <details>
                      <summary>Add evidence</summary>
                      <Evidence incident={r.id} done={ctx.refresh} />
                    </details>
                  </article>
                )}
              </Rows>
            )}
          </Panel>
        </>
      )}
    </section>
  );
}

export function Trust({ ctx }: Args) {
  const [shown, show] = useState(false),
    [reported, mark] = useState<string[]>([]);
  return (
    <section>
      <button aria-expanded={shown} onClick={() => show(!shown)}>
        Complaints and ratings
      </button>
      {shown && (
        <>
          <Panel op="P052" ctx={ctx} title="Complaints">
            {(d) => (
              <Rows items={d.items}>
                {(r) => (
                  <article key={r.id}>
                    <Row
                      title={label(r.category)}
                      sub={r.description}
                      state={r.state}
                    />
                    {r.restricted && <p>Restrictions apply to your profile.</p>}
                    {r.state === "UPHELD" && (
                      <details>
                        <summary>Appeal decision</summary>
                        <Action
                          name="Submit appeal"
                          confirm
                          done={ctx.refresh}
                          run={(v, key) =>
                            call("P053", {
                              key,
                              path: { complaint_id: r.id },
                              body: { note: v.note },
                            })
                          }
                        >
                          {note}
                        </Action>
                      </details>
                    )}
                  </article>
                )}
              </Rows>
            )}
          </Panel>
          <CursorPanel op="P233" ctx={ctx} title="Your ratings">
            {(d) => (
              <>
                <p>
                  {d.average == null
                    ? "No published average"
                    : d.average.toFixed(1) +
                      " average · " +
                      d.published_count +
                      " published"}
                </p>
                <Rows items={d.items}>
                  {(r) => (
                    <article key={r.id}>
                      <Row
                        title={r.score + " · " + label(r.mandate_source)}
                        sub={r.comment || date(r.created_at)}
                        state={r.state}
                      />
                      {r.state !==
                      "PUBLISHED" ? null : r.moderation_requested ||
                        reported.includes(r.id) ? (
                        <p role="status">Moderation requested</p>
                      ) : (
                        <details>
                          <summary>Report this rating</summary>
                          <Action
                            name="Request moderation"
                            confirm
                            done={() => mark((old) => [...old, r.id])}
                            run={(v, key) =>
                              call("P234", {
                                key,
                                path: { rating_id: r.id },
                                body: { note: v.note },
                              })
                            }
                          >
                            {note}
                          </Action>
                        </details>
                      )}
                    </article>
                  )}
                </Rows>
              </>
            )}
          </CursorPanel>
        </>
      )}
    </section>
  );
}
export function TaskActions({ ctx, t }: Args & { t: Result<"P076"> }) {
  const path = { task_id: t.id },
    version = t.version;
  const manage = ctx.workspace
    ? ctx.capabilities.includes("dispatch.assign")
    : t.created_by === ctx.me.id;
  return (
    <>
      {t.evidence?.map((e) => (
        <Row key={e.media_id} title={label(e.kind)} sub={date(e.captured_at)} />
      ))}
      {t.assignee_id === ctx.me.id &&
        ["REWORK", "IN_PROGRESS"].includes(t.state) && (
          <details>
            <summary>Add task evidence</summary>
            <Evidence task={t.id} done={ctx.refresh} />
          </details>
        )}
      {manage &&
        ["PLANNED", "ASSIGNED", "REWORK", "BLOCKED"].includes(t.state) &&
        (ctx.workspace || !t.assignee_id) && (
          <details>
            <summary>Assign work</summary>
            <Action
              name="Confirm assignment"
              confirm
              done={ctx.refresh}
              run={(v, key) =>
                call("P077", {
                  key,
                  path,
                  body: {
                    version,
                    assignee_id: ctx.workspace ? v.member : ctx.me.id,
                  },
                })
              }
            >
              <TeamSelect ctx={ctx} exclude={t.assignee_id || undefined} />
            </Action>
          </details>
        )}
      {manage &&
        [
          "PLANNED",
          "ASSIGNED",
          "IN_PROGRESS",
          "EVIDENCE_SUBMITTED",
          "REVIEW",
          "REWORK",
          "BLOCKED",
        ].includes(t.state) && (
          <details>
            <summary>Cancel task</summary>
            <Action
              name="Confirm cancellation"
              confirm
              done={ctx.refresh}
              run={(v, key) =>
                call("P079", { key, path, body: { version, reason: v.note } })
              }
            >
              {note}
            </Action>
          </details>
        )}
    </>
  );
}
export function Reconcile({ ctx, id }: Args & { id: string }) {
  return (
    <details>
      <summary>Resolve synchronisation issue</summary>
      <Action
        name="Record resolution"
        confirm
        done={ctx.refresh}
        run={(v, key) =>
          call("P236", {
            key,
            path: { reconciliation_id: id },
            body: {
              resolution: v.decision as "RESOLVED" | "DISCARDED",
              note: v.note,
            },
          })
        }
      >
        <p>
          Review the current task first. Closing this issue does not repeat the
          original work.
        </p>
        {choices("decision", "Outcome", ["RESOLVED", "DISCARDED"])}
        {note}
      </Action>
    </details>
  );
}
