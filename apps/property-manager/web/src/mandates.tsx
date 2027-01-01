import { quoteMatches, chargesMatch } from "./quote";
import { useState } from "react";
import { call, label, date, money, priceFormula } from "./api";
import { Action, Panel, CursorPanel, Rows, Row, type Context } from "./ui";
import type { Operations, Result } from "./models";
type Offer = Result<"P130">["mandate"] | Result<"P150">["mandate"];

function Terms({
  ctx,
  m,
  readDecision,
}: {
  ctx: Context;
  m: Offer;
  readDecision: () => void;
}) {
  const owner = "owner_status" in m;
  const path = { id: m.id };
  const [capability, choose] = useState("");
  const canReply = owner ? m.can_respond : m.state === "OFFERED";
  const active = owner ? m.can_record_activity : m.state === "ACTIVE";
  const capabilityResult = (allowed: boolean) => (
    <p role="status">
      {allowed
        ? "The source permits this capability now. Other checks still apply."
        : "The source did not grant this capability."}
    </p>
  );
  return (
    <>
      <h3>{owner ? label(m.role_type) : m.title}</h3>
      <p>Property {m.property_id}</p>
      <p>
        {owner
          ? label(m.owner_status)
          : label(m.state) +
            " · Organisation status " +
            label(m.business_state)}
        {m.ends_at ? " · Ends " + date(m.ends_at) : ""}
      </p>
      {owner && (
        <>
          <p>
            Starts {date(m.starts_at)} · Reports {label(m.report_schedule)}
          </p>
          <p>
            Spending limit {money(m.spend_limit_minor, m.currency)} · Emergency
            limit {money(m.emergency_limit_minor, m.currency)} ·{" "}
            {label(m.emergency_rule)}
          </p>
          {m.response && <p>Your response · {label(m.response)}</p>}
        </>
      )}
      {m.agreement_id ? (
        <button
          type="button"
          onClick={() => ctx.go("contracts/agreement/" + m.agreement_id)}
        >
          Review agreement
        </button>
      ) : (
        <p>
          Terms are unconfirmed. This mandate does not qualify for fee
          deductions.
        </p>
      )}
      <h3>Delegated permissions</h3>
      <ul>
        {m.capabilities?.map((c) => (
          <li key={c}>{label(c.replaceAll(":", " "))}</li>
        ))}
      </ul>
      {active && !!m.capabilities?.length && (
        <>
          <label>
            Check live permission
            <select value={capability} onChange={(e) => choose(e.target.value)}>
              <option value="">Select a permission</option>
              {m.capabilities.map((c) => (
                <option key={c} value={c}>
                  {label(c.replaceAll(":", " "))}
                </option>
              ))}
            </select>
          </label>
          {capability &&
            m.capabilities.includes(capability) &&
            (owner ? (
              <Panel
                ctx={ctx}
                key={capability}
                op="P153"
                title="Owner authority"
                args={{ path, query: { capability } }}
              >
                {(d) => (
                  <>
                    {capabilityResult(
                      d.allowed && d.assignment_id === m.owner_assignment_id,
                    )}
                    <p>
                      {label(d.state)} · Permissions v{d.permission_version} ·
                      Ends {date(d.expires_at)}
                    </p>
                  </>
                )}
              </Panel>
            ) : (
              <Panel
                ctx={ctx}
                key={capability}
                op="P132"
                title="Organisation authority"
                args={{ path, query: { capability } }}
              >
                {(d) =>
                  capabilityResult(
                    d.allowed &&
                      d.mandate_id === m.id &&
                      d.capability === capability,
                  )
                }
              </Panel>
            ))}
        </>
      )}
      {canReply && (
        <>
          <p>
            Accepting records your decision. The principal must still authorise
            operational access.
          </p>
          <Action
            name="Accept mandate"
            confirm
            done={ctx.refresh}
            run={(_, key) =>
              owner
                ? call("P151", { key, path, body: { version: m.version } })
                : call("P131", { key, path, body: { version: m.version } })
            }
          />
          <details>
            <summary>Decline mandate</summary>
            <Action
              name="Confirm decline"
              confirm
              done={readDecision}
              run={(v, key) =>
                owner
                  ? call("P154", {
                      key,
                      path,
                      body: { reason: v.reason, version: m.version },
                    })
                  : call("P133", {
                      key,
                      path,
                      body: { reason: v.reason, version: m.version },
                    })
              }
            >
              <label>
                Reason
                <textarea name="reason" maxLength={500} required />
              </label>
            </Action>
          </details>
        </>
      )}
      {active && !owner && m.capabilities?.includes("maintenance:write") && (
        <details>
          <summary>Request property maintenance</summary>
          <Action
            name="Send maintenance request"
            confirm
            done={ctx.refresh}
            run={(v, key) =>
              call("P134", {
                key,
                path,
                body: {
                  kind: v.kind as Operations["P134"]["body"]["kind"],
                  title: v.title.trim(),
                  reason: v.reason.trim(),
                },
              })
            }
          >
            <label>
              Maintenance category
              <select name="kind" required defaultValue="CORRECTIVE">
                <option value="CORRECTIVE">Corrective repair</option>
                <option value="GUEST_REQUEST">Guest request</option>
                <option value="SAFETY">Safety issue</option>
                <option value="INSPECTION_FINDING">Inspection finding</option>
                <option value="QUALITY_ISSUE">Quality issue</option>
              </select>
            </label>
            <label>
              What needs attention?
              <input name="title" required minLength={3} maxLength={200} />
            </label>
            <label>
              Reason for maintenance
              <textarea name="reason" required minLength={3} maxLength={2000} />
            </label>
          </Action>
        </details>
      )}
      {active && owner && (
        <details>
          <summary>Record an activity</summary>
          <Action
            name="Share activity with owner"
            confirm
            done={ctx.refresh}
            run={(v, key) =>
              call("P152", {
                key,
                path,
                body: { activity_type: v.type, summary: v.note },
              })
            }
          >
            <label>
              Activity
              <select name="type">
                {[
                  "SITE_VISIT",
                  "INSPECTION",
                  "MAINTENANCE",
                  "OWNER_UPDATE",
                ].map((k) => (
                  <option key={k} value={k}>
                    {label(k)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Activity summary
              <textarea name="note" maxLength={1000} required />
            </label>
          </Action>
        </details>
      )}
    </>
  );
}
export function SourceOffers({ ctx }: { ctx: Context }) {
  const [mode, show] = useState(""),
    [id, select] = useState("");
  const [decision, revise] = useState(0);
  const readDecision = () => revise((n) => n + 1);
  const path = { id };
  function tab(name: string) {
    return (
      <button
        aria-pressed={mode === name}
        onClick={() => {
          show(mode === name ? "" : name);
          select("");
        }}
      >
        {name} mandates
      </button>
    );
  }
  return (
    <section>
      <h2>Offers and terms</h2>
      <div className="actions">
        {tab("Owner")}
        {tab("Business")}
        {id && <button onClick={() => select("")}>Back to offers</button>}
      </div>
      {mode === "Owner" &&
        (id ? (
          <Panel
            key={decision}
            ctx={ctx}
            title="Owner mandate"
            op="P150"
            args={{ path }}
          >
            {(d) =>
              d.mandate.id === id && (
                <>
                  <Terms m={d.mandate} ctx={ctx} readDecision={readDecision} />
                  <h3>Activity history</h3>
                  <Rows items={d.activities}>
                    {(r) => (
                      <Row
                        key={r.id}
                        title={r.summary}
                        sub={
                          label(r.activity_type) + " · " + date(r.created_at)
                        }
                      />
                    )}
                  </Rows>
                </>
              )
            }
          </Panel>
        ) : (
          <CursorPanel ctx={ctx} title="Individual owners" op="P149">
            {(d) => (
              <Rows items={d.items}>
                {(m) => (
                  <Row
                    key={m.id}
                    title={label(m.role_type)}
                    state={m.response || m.owner_status}
                    sub={m.property_id}
                    open={() => select(m.id)}
                  />
                )}
              </Rows>
            )}
          </CursorPanel>
        ))}
      {mode === "Business" &&
        (id ? (
          <Panel
            key={decision}
            ctx={ctx}
            title="Business mandate"
            op="P130"
            args={{ path }}
          >
            {(d) =>
              d.mandate.id === id && (
                <>
                  <Terms m={d.mandate} ctx={ctx} readDecision={readDecision} />
                  <h3>Action history</h3>
                  <Rows items={d.actions}>
                    {(r) => (
                      <Row
                        key={r.id}
                        title={label(r.action)}
                        sub={date(r.created_at) + " · " + r.business_record_id}
                      />
                    )}
                  </Rows>
                </>
              )
            }
          </Panel>
        ) : (
          <CursorPanel ctx={ctx} title="Organisations" op="P129">
            {(d) => (
              <Rows items={d.items}>
                {(m) => (
                  <Row
                    key={m.id}
                    title={m.title}
                    state={m.state}
                    sub={m.property_id}
                    open={() => select(m.id)}
                  />
                )}
              </Rows>
            )}
          </CursorPanel>
        ))}
    </section>
  );
}
export function QuoteDetail({
  ctx,
  quote,
  appointment,
}: {
  ctx: Context;
  appointment: Result<"P014">;
  quote: NonNullable<Result<"P014">["quote"]>;
}) {
  const [expanded, show] = useState(false);
  const path = { quote_id: quote.id };
  return (
    <>
      <button aria-expanded={expanded} onClick={() => show(!expanded)}>
        Check quote and breakdown
      </button>
      {expanded && (
        <Panel op="P178" args={{ path }} ctx={ctx} title="Quoted terms">
          {(q) =>
            !quoteMatches(appointment, q) ? (
              <p role="alert">
                These terms changed. Refresh the appointment before deciding.
              </p>
            ) : (
              <>
                <p>
                  {label(q.state)} · {q.estimated ? "Estimate" : "Quote"} ·
                  {q.state === "ACCEPTED"
                    ? "Principal accepted the quote"
                    : "Quote expires " + date(q.expires_at)}
                </p>
                <Panel
                  op="P179"
                  ctx={ctx}
                  args={{ path }}
                  title="Charge breakdown"
                >
                  {(b) =>
                    chargesMatch(q, b) ? (
                      <>
                        <p>{priceFormula(b.formula, b.currency)}</p>
                        {b.lines?.map((l, i) => (
                          <Row
                            key={i}
                            title={l.description}
                            sub={
                              l.quantity +
                              " × " +
                              money(l.unit_amount_minor, b.currency) +
                              " · " +
                              money(l.amount_minor, b.currency)
                            }
                          />
                        ))}
                        <p>
                          Tax {money(b.tax_minor, b.currency)} · Total{" "}
                          {money(b.total_minor, b.currency)}
                        </p>
                        {appointment.state === "REQUESTED" &&
                          q.state === "ACCEPTED" &&
                          Date.parse(appointment.expires_at) > Date.now() && (
                            <Action
                              name="Accept quoted appointment"
                              confirm
                              run={(_, key) =>
                                call("P015", {
                                  key,
                                  path: { appointment_id: appointment.id },
                                  body: { version: appointment.version },
                                })
                              }
                              done={ctx.refresh}
                            />
                          )}
                      </>
                    ) : (
                      <p role="alert">
                        The breakdown does not match the quote.
                      </p>
                    )
                  }
                </Panel>
              </>
            )
          }
        </Panel>
      )}
    </>
  );
}
