import { useState } from "react";
import { Action, Panel, Rows, Row, type Context } from "./ui";
import type { Operations, Result } from "./models";
import { call, label, date } from "./api";
type Template = Result<"P114">["items"][number];
type Item = Operations["P115"]["body"]["items"][number];
function blank() {
  return {
    key: "item_" + crypto.randomUUID().replaceAll("-", ""),
    label: "",
    type: "PASS_FAIL",
    required: true,
  };
}
function Checklist({ ctx, old }: { ctx: Context; old?: Template }) {
  const [rows, set] = useState(() => old?.items || [blank()]);
  const [code] = useState(
    () => "PM_" + crypto.randomUUID().replaceAll("-", "").toUpperCase(),
  );
  return (
    <details>
      <summary>
        {old ? old.name + " · v" + old.version_number : "New checklist"}
      </summary>
      <Action
        name={old ? "Publish new version" : "Create checklist"}
        confirm
        done={ctx.refresh}
        run={(v, key) => {
          const items = rows.map(({ key: k }) => ({
            key: k,
            label: v["label-" + k],
            type: v["type-" + k] as Item["type"],
            required: !!v["required-" + k],
          }));
          if (old)
            return call("P116", {
              key,
              path: { template_id: old.id },
              body: { base_version_id: old.version_id, items },
            });
          return call("P115", {
            key,
            body: {
              name: v.name,
              key: code,
              kind: v.kind as Operations["P115"]["body"]["kind"],
              items,
              firm_id: ctx.workspace || undefined,
            },
          });
        }}
      >
        {old ? (
          <p>
            Existing inspections retain their original questions. A new version
            applies to future visits.
          </p>
        ) : (
          <>
            <label>
              Checklist name
              <input name="name" minLength={3} maxLength={120} required />
            </label>
            <label>
              Visit type
              <select name="kind">
                {[
                  "ROUTINE",
                  "MOVE_IN",
                  "MOVE_OUT",
                  "COMMON_AREA",
                  "UTILITY",
                  "SAFETY",
                  "CLEANING",
                  "SECURITY",
                  "CONDITION",
                ].map((k) => (
                  <option key={k} value={k}>
                    {label(k)}
                  </option>
                ))}
              </select>
            </label>
          </>
        )}
        {rows.map((r, i) => (
          <fieldset key={r.key}>
            <legend>Question {i + 1}</legend>
            <label>
              What should be checked?
              <input
                name={"label-" + r.key}
                defaultValue={r.label}
                minLength={3}
                maxLength={200}
                required
              />
            </label>
            <label>
              Response
              <select name={"type-" + r.key} defaultValue={r.type}>
                {["PASS_FAIL", "READING", "TEXT", "PHOTO"].map((k) => (
                  <option key={k} value={k}>
                    {label(k)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              <input
                type="checkbox"
                name={"required-" + r.key}
                defaultChecked={r.required}
              />
              Required
            </label>
            <div className="actions">
              <button
                type="button"
                disabled={!i}
                onClick={() => {
                  const next = [...rows];
                  next.splice(i, 1);
                  next.splice(i - 1, 0, r);
                  set(next);
                }}
              >
                Move up
              </button>
              <button
                type="button"
                disabled={rows.length === 1}
                onClick={() => set(rows.filter((x) => x.key !== r.key))}
              >
                Remove
              </button>
            </div>
          </fieldset>
        ))}
        <button
          type="button"
          disabled={rows.length >= 200}
          onClick={() => set([...rows, blank()])}
        >
          Add a question
        </button>
      </Action>
    </details>
  );
}
export function Templates({ ctx }: { ctx: Context }) {
  const [visible, toggle] = useState(false);
  if (ctx.workspace && !ctx.manageFirm) return null;
  return (
    <>
      <button aria-expanded={visible} onClick={() => toggle(!visible)}>
        Manage checklists
      </button>
      {visible && (
        <Panel op="P114" ctx={ctx} title="Inspection checklists">
          {(d) => (
            <>
              <Checklist ctx={ctx} />
              {d.items
                .filter((x) => x.owner_id === (ctx.workspace || ctx.me.id))
                .map((x) => (
                  <Checklist key={x.version_id} ctx={ctx} old={x} />
                ))}
            </>
          )}
        </Panel>
      )}
    </>
  );
}
const roles = {
  OWNER: "individual-owner",
  MANAGER: "property-manager",
  STAFF: "property-manager",
  TENANT: "marketplace",
  GUEST: "marketplace",
  PROVIDER: "artisan",
  PROFESSIONAL: "professional-services",
  ORGANISATION: "business-operations",
} as const;
const reason = (
  <label>
    Reason
    <input name="reason" required minLength={3} maxLength={200} />
  </label>
);
export function Conversations({
  ctx,
  x,
}: {
  ctx: Context;
  x: Result<"P167">["items"][number];
}) {
  const [pages, setPages] = useState<string[]>([]),
    cursor = pages.at(-1);
  const [show, toggle] = useState(false),
    [selected, select] = useState("");
  const query = {
    mandate_source: x.mandate_source as "OWNER" | "BUSINESS",
    mandate_id: x.mandate_id,
  };
  const matches = (c: Result<"P048">) =>
    c.property_id === x.property_id &&
    c.mandate_id === x.mandate_id &&
    c.mandate_source === x.mandate_source;
  if (
    ctx.workspace &&
    !ctx.manageFirm &&
    !ctx.capabilities.includes("report.submit")
  )
    return null;
  const path = { context_id: selected };
  return (
    <section>
      <button aria-expanded={show} onClick={() => toggle(!show)}>
        CF Meet conversations
      </button>
      {show && (
        <>
          <p>
            Prepare a participant list for this property. Joining is unavailable
            until CF Meet is connected.
          </p>
          <details>
            <summary>New conversation</summary>
            <Action
              name="Create conversation"
              confirm
              done={ctx.refresh}
              run={(v, key) =>
                call("P047", {
                  key,
                  body: {
                    ...query,
                    title: v.title,
                    purpose: v.purpose as Operations["P047"]["body"]["purpose"],
                  },
                })
              }
            >
              <label>
                Title
                <input name="title" minLength={3} maxLength={200} required />
              </label>
              <label>
                Purpose
                <select name="purpose">
                  {[
                    "GENERAL",
                    "MAINTENANCE",
                    "VIEWING",
                    "TENANCY",
                    "INSPECTION",
                    "INCIDENT",
                    "HANDOVER",
                    "BOOKING",
                  ].map((k) => (
                    <option key={k} value={k}>
                      {label(k)}
                    </option>
                  ))}
                </select>
              </label>
            </Action>
          </details>
          {selected ? (
            <>
              <button onClick={() => select("")}>All conversations</button>
              <Panel
                op="P048"
                ctx={ctx}
                title="Conversation details"
                args={{ path }}
              >
                {(c) =>
                  matches(c) && c.id === selected ? (
                    <>
                      <Row
                        title={c.title}
                        sub={label(c.purpose)}
                        state={c.state}
                      />
                      <Rows items={c.participants || []}>
                        {(p) => (
                          <article key={p.id}>
                            <Row
                              title={
                                label(p.role) +
                                " · " +
                                p.participant_ref.slice(-8)
                              }
                              sub={date(p.granted_at)}
                              state={p.revoked_at ? "REVOKED" : "REGISTERED"}
                            />
                            {!p.revoked_at && c.state !== "CLOSED" && (
                              <details>
                                <summary>Remove participant</summary>
                                <Action
                                  name="Revoke access"
                                  confirm
                                  done={ctx.refresh}
                                  run={(v, key) =>
                                    call("P051", {
                                      key,
                                      path: { ...path, participant_id: p.id },
                                      body: { reason: v.reason },
                                    })
                                  }
                                >
                                  {reason}
                                </Action>
                              </details>
                            )}
                          </article>
                        )}
                      </Rows>
                      {c.state !== "CLOSED" && (
                        <>
                          <details>
                            <summary>Add participant</summary>
                            <Action
                              name="Grant participant access"
                              confirm
                              done={ctx.refresh}
                              run={(v, key) => {
                                const role = v.role as keyof typeof roles;
                                return call("P050", {
                                  key,
                                  path,
                                  body: {
                                    participant_domain: roles[role],
                                    participant_ref: v.ref,
                                    role,
                                  },
                                });
                              }}
                            >
                              <label>
                                Role
                                <select required defaultValue="" name="role">
                                  <option disabled value="">
                                    Choose role
                                  </option>
                                  {Object.keys(roles).map((r) => (
                                    <option key={r} value={r}>
                                      {label(r)}
                                    </option>
                                  ))}
                                </select>
                              </label>
                              <label>
                                Account reference from the relevant service
                                <input
                                  required
                                  name="ref"
                                  pattern="[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-7[0-9a-fA-F]{3}-[89aAbB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}"
                                />
                              </label>
                            </Action>
                          </details>
                          <details>
                            <summary>Close conversation</summary>
                            <Action
                              name="Close and revoke everyone"
                              confirm
                              done={ctx.refresh}
                              run={(v, key) =>
                                call("P049", {
                                  key,
                                  path,
                                  body: { reason: v.reason },
                                })
                              }
                            >
                              {reason}
                            </Action>
                          </details>
                        </>
                      )}
                    </>
                  ) : (
                    <p role="alert">
                      This conversation belongs to another assignment.
                    </p>
                  )
                }
              </Panel>
            </>
          ) : (
            <Panel
              op="P046"
              ctx={ctx}
              title="Property conversations"
              key={cursor ?? "start"}
              args={{ query: { ...query, limit: 20, cursor } }}
            >
              {(d) => (
                <>
                  <Rows items={d.items.filter(matches)}>
                    {(c) => (
                      <Row
                        key={c.id}
                        title={c.title}
                        sub={label(c.purpose)}
                        state={c.state}
                        open={() => select(c.id)}
                      />
                    )}
                  </Rows>
                  {(pages.length > 0 || d.next_cursor) && (
                    <nav aria-label="Conversation pages" className="actions">
                      <button
                        disabled={!pages.length}
                        onClick={() => setPages(pages.slice(0, -1))}
                      >
                        Newer conversations
                      </button>
                      <span>Page {pages.length + 1}</span>
                      <button
                        disabled={!d.next_cursor}
                        onClick={() =>
                          d.next_cursor && setPages([...pages, d.next_cursor])
                        }
                      >
                        Older conversations
                      </button>
                    </nav>
                  )}
                </>
              )}
            </Panel>
          )}
        </>
      )}
    </section>
  );
}
