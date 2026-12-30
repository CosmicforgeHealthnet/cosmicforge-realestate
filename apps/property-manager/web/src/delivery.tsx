import { useState } from "react";
import { date, label } from "./api";
import type { Operations } from "./models";
import { Panel, Rows, type Context } from "./ui";

const topics: Record<string, string> = {
  "manager.mandate_updated": "Management authority changed",
  "manager.report_due": "Report due",
  "manager.handover_opened": "Handover started",
  "manager.privacy_request_updated": "Privacy request updated",
};
const explanation: Record<string, string> = {
  CHANNEL_DISABLED: "Email is off in your preferences.",
  QUIET_HOURS: "Paused during quiet hours.",
  RETRY: "Delivery will be retried.",
  NOT_ACCEPTED: "The email service did not accept this message.",
  DELIVERY_FAILED: "The email service reported a delivery failure.",
};
type Delivery = Operations["P146"]["query"]["delivery_state"];
export function DeliveryHistory({ ctx }: { ctx: Context }) {
  const [state, choose] = useState<Delivery>();
  const [pages, set] = useState<string[]>([]);
  const can = (cap: string) =>
    ctx.workspace
      ? ctx.capabilities.includes(cap)
      : ctx.me.account_type !== "STAFF";
  const cursor = pages.at(-1);
  return (
    <section>
      <h2>Personal email history</h2>
      <p>
        These updates follow your account across workspaces. Sent emails still
        await delivery confirmation.
      </p>
      <label>
        Delivery status
        <select
          value={state || ""}
          onChange={(e) => {
            set([]);
            choose((e.target.value || undefined) as Delivery);
          }}
        >
          <option value="">All statuses</option>
          {["QUEUED", "SENT", "DELIVERED", "SUPPRESSED", "FAILED"].map((s) => (
            <option key={s} value={s}>
              {label(s)}
            </option>
          ))}
        </select>
      </label>
      <Panel
        key={[state, cursor].join("-")}
        ctx={ctx}
        title="Operational updates"
        op="P146"
        args={{ query: { delivery_state: state, cursor, limit: 20 } }}
      >
        {(d) => (
          <>
            <Rows items={d.items}>
              {(x) => (
                <details key={x.id}>
                  <summary>
                    {topics[x.template_key] ?? "Account update"} ·{" "}
                    {label(x.state)} · {date(x.created_at)}
                  </summary>
                  {x.reason_code && (
                    <p>{explanation[x.reason_code] ?? label(x.reason_code)}</p>
                  )}
                  {x.state === "QUEUED" && x.next_attempt_at && (
                    <p>Next check · {date(x.next_attempt_at)}</p>
                  )}
                  <p>
                    Attempts · {x.attempts}
                    <br />
                    Last update · {date(x.updated_at)}
                  </p>
                  <p>
                    Reference · <code>{x.notification_id ?? x.id}</code>
                  </p>
                  {x.template_key === "manager.mandate_updated" && (
                    <button onClick={() => ctx.go("portfolio")}>
                      Open portfolio
                    </button>
                  )}
                  {x.template_key === "manager.handover_opened" &&
                    can("mandate.respond") && (
                      <button onClick={() => ctx.go("contracts")}>
                        Open agreements
                      </button>
                    )}
                  {x.template_key === "manager.report_due" &&
                    can("report.submit") && (
                      <button onClick={() => ctx.go("reports")}>
                        Open reports
                      </button>
                    )}
                  {x.template_key === "manager.privacy_request_updated" && (
                    <button onClick={() => ctx.go("account")}>
                      Open settings
                    </button>
                  )}
                </details>
              )}
            </Rows>
            {(pages.length > 0 || d.next_cursor) && (
              <div className="actions">
                <button
                  disabled={!pages.length}
                  onClick={() => set(pages.slice(0, -1))}
                >
                  Newer emails
                </button>
                <span>Page {pages.length + 1}</span>
                <button
                  disabled={!d.next_cursor}
                  onClick={() => {
                    if (d.next_cursor) set([...pages, d.next_cursor]);
                  }}
                >
                  Older emails
                </button>
              </div>
            )}
          </>
        )}
      </Panel>
    </section>
  );
}
