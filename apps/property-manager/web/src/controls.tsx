import { useState, useRef, type ReactNode } from "react";
import { money, label, Problem } from "./api";
import { scannedMedia, type MediaTicket } from "./evidence";
import type { Result } from "./models";
export const controls = [
  ["REQUEST", "ACCESS_ISSUE", "Temporary access"],
  ["REVOKE", "ACCESS_REVOKE", "Review access"],
  ["POLICY", "INSURANCE_INCIDENT", "Insurance claims"],
] as const;
type Values = Record<string, string>;
type Data = Record<string, unknown>;
type Choices = Result<"P290">;
type Item = Choices["items"][number];
type Props = {
  data: Choices;
  actor: string;
  minor: (v: string, c: string) => number;
  edit: (
    code: string,
    name: string,
    payload: (v: Values) => Data | Promise<Data>,
    fields: ReactNode,
  ) => ReactNode;
};
const period = (x: Item) =>
  [
    x.starts_at ? new Date(x.starts_at).toLocaleString() : x.starts_on,
    x.ends_at ? new Date(x.ends_at).toLocaleString() : x.ends_on,
  ]
    .filter(Boolean)
    .join(" – ");
const title = (x: Item) =>
  [
    x.label,
    x.purpose && label(x.purpose),
    period(x),
    label(x.state),
    x.id.slice(-6),
  ]
    .filter(Boolean)
    .join(" · ");
function Claim({ x, edit, minor, actor }: { x: Item } & Omit<Props, "data">) {
  const input = useRef<HTMLInputElement>(null),
    ticket = useRef<MediaTicket | null>(null),
    key = useRef("");
  const [status, tell] = useState("");
  const currency = x.currency;
  if (!currency || !x.version)
    return <p>Refresh the policy to review the cover.</p>;
  return (
    <>
      {edit(
        "INSURANCE_INCIDENT",
        "Record a claim",
        async (v) => {
          const date = v.occurred.slice(0, 10),
            time = new Date(v.occurred);
          const amount = minor(v.claim, currency);
          if (
            time.getTime() > Date.now() ||
            (x.starts_on && date < x.starts_on) ||
            (x.ends_on && date > x.ends_on)
          )
            throw new Problem(422, "INCIDENT_OUTSIDE_COVER");
          if (
            amount <= 0 ||
            (x.coverage_minor !== null && amount > x.coverage_minor)
          )
            throw new Problem(422, "ABOVE_COVERAGE");
          const file = input.current?.files?.[0];
          if (
            !file ||
            !file.size ||
            file.size > 15 * 1024 * 1024 ||
            !["image/png", "image/jpeg", "application/pdf"].includes(file.type)
          )
            throw new Problem(422, "INVALID_DOCUMENT");
          const id = await scannedMedia(
            file,
            "WORK_EVIDENCE",
            key.current,
            ticket,
            tell,
            undefined,
            actor,
          );
          tell("Security scan passed");
          return {
            policy_id: x.id,
            version: x.version,
            incident_type: v.incident,
            incident_date: date,
            occurred_at: time.toISOString(),
            description: v.description,
            claimed_minor: amount,
            currency,
            evidence_refs: [id],
          };
        },
        <>
          <p>
            Record the incident against the owner’s policy. Contact the insurer
            separately to submit a claim.
          </p>
          {x.coverage_minor !== null && (
            <p>Policy cover · {money(x.coverage_minor, currency)}</p>
          )}
          <label>
            Incident
            <select name="incident" required>
              <option value="">Select type</option>
              {["FIRE", "FLOOD", "THEFT", "DAMAGE", "OTHER"].map((v) => (
                <option key={v} value={v}>
                  {label(v)}
                </option>
              ))}
            </select>
          </label>
          <label>
            When it happened, local time
            <input
              type="datetime-local"
              name="occurred"
              required
              min={x.starts_on ? x.starts_on + "T00:00" : undefined}
              max={x.ends_on ? x.ends_on + "T23:59" : undefined}
            />
          </label>
          <label>
            What happened
            <textarea
              name="description"
              required
              minLength={5}
              maxLength={4000}
            />
          </label>
          <label>
            Amount claimed in {currency}
            <input
              name="claim"
              required
              inputMode="decimal"
              pattern="[0-9]+([.][0-9]+)?"
            />
          </label>
          <label>
            Incident evidence · PDF, JPEG or PNG up to 15 MB
            <input
              ref={input}
              type="file"
              accept="image/jpeg,image/png,application/pdf"
              required
              onChange={() => {
                key.current = crypto.randomUUID();
                ticket.current = null;
                tell("");
              }}
            />
          </label>
          <span role="status">{status}</span>
        </>,
      )}
    </>
  );
}
export function ControlChoices({ data, edit, actor, minor }: Props) {
  const rows = data.items;
  if (data.control === "REQUEST") {
    const devices = rows.filter((x) => x.kind === "DEVICE");
    const visits = rows.filter((x) =>
      [
        "viewing_request",
        "tenancy",
        "shortlet_booking",
        "maintenance_job",
      ].includes(x.kind),
    );
    if (!devices.length || !visits.length)
      return (
        <p>
          Temporary access needs an active device and a confirmed visit,
          tenancy, stay or assigned job.
        </p>
      );
    return (
      <>
        {edit(
          "ACCESS_ISSUE",
          "Ask the owner for access",
          (v) => {
            const start = new Date(v.start),
              end = new Date(v.end);
            const visit = visits.find((x) => x.id === v.visit);
            if (
              !visit ||
              !devices.some((x) => x.id === v.device) ||
              end <= start ||
              end.getTime() <= Date.now() ||
              (visit.kind === "maintenance_job" &&
                +end - +start > 14 * 86400000) ||
              (visit.starts_at &&
                +start < Date.parse(visit.starts_at) - 1800000) ||
              (visit.ends_at && +end > Date.parse(visit.ends_at) + 1800000)
            )
              throw new Problem(422, "OUTSIDE_RELATION_PERIOD");
            return {
              device_id: v.device,
              relation_type: visit.kind,
              relation_id: visit.id,
              starts_at: start.toISOString(),
              ends_at: end.toISOString(),
            };
          },
          <>
            <p>
              The owner must approve before access is issued. Choose a window
              within the booking or tenancy. Viewings allow 30 minutes on either
              side. Contractor visits can last up to 14 days.
            </p>
            <label>
              Access device
              <select required name="device">
                <option value="">Choose device</option>
                {devices.map((x) => (
                  <option key={x.id} value={x.id}>
                    {title(x)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Visit or occupancy
              <select required name="visit">
                <option value="">Choose a record</option>
                {visits.map((x) => (
                  <option key={x.id} value={x.id}>
                    {title(x)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Access starts, local time
              <input type="datetime-local" required name="start" />
            </label>
            <label>
              Access ends, local time
              <input type="datetime-local" required name="end" />
            </label>
          </>,
        )}
      </>
    );
  }
  const list = rows.filter(
    (x) => x.kind === (data.control === "REVOKE" ? "GRANT" : "POLICY"),
  );
  return (
    <>
      {!list.length && <p>No eligible records for this property.</p>}
      {list.map((x) => (
        <article key={x.id + "." + x.version}>
          <h3>{title(x)}</h3>
          {x.kind === "POLICY" ? (
            <Claim {...{ actor, x, edit, minor }} />
          ) : (
            x.version &&
            edit(
              "ACCESS_REVOKE",
              "Revoke access",
              (v) => ({
                grant_id: x.id,
                version: x.version,
                reason_code: v.reason,
                compromised: v.reason === "CREDENTIAL_COMPROMISED",
              }),
              <>
                <p>
                  The owner is notified. Only report a compromise for a genuine
                  security incident. Active residents and guests have additional
                  protection.
                </p>
                <label>
                  Reason for revocation
                  <select required name="reason">
                    <option value="">Choose reason</option>
                    <option value="ACCESS_NO_LONGER_NEEDED">
                      Access no longer needed
                    </option>
                    <option value="ISSUED_IN_ERROR">Issued in error</option>
                    {["ISSUED", "ACTIVE"].includes(x.state) && (
                      <option value="CREDENTIAL_COMPROMISED">
                        Credential compromised · send security alert
                      </option>
                    )}
                  </select>
                </label>
              </>,
            )
          )}
        </article>
      ))}
    </>
  );
}
