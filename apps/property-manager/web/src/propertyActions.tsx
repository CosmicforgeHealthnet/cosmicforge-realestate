import type { ReactNode } from "react";
import { Problem, label, money } from "./api";
import type { Result } from "./models";
type Data = Record<string, unknown>;
type Values = Record<string, string>;
type Edit = (
  action: string,
  name: string,
  payload: (v: Values) => Data,
  fields?: ReactNode,
) => ReactNode;
type Form = {
  edit: Edit;
  owner: boolean;
  x: Result<"P167">["items"][number];
  minor: (s: string, c: string) => number;
};
const field = (
  name: string,
  title: string,
  type = "text",
  initial = "",
  min?: number,
  max?: number,
) => (
  <label>
    {title}
    <input
      required
      name={name}
      type={type}
      defaultValue={initial}
      min={min}
      max={max}
    />
  </label>
);
const notes = (
  name: string,
  title: string,
  initial = "",
  minLength = 3,
  maxLength = 1000,
) => (
  <label>
    {title}
    <textarea
      required
      minLength={minLength}
      maxLength={maxLength}
      name={name}
      defaultValue={initial}
    />
  </label>
);
const options = (name: string, title: string, keys: string[]) => (
  <label>
    {title}
    <select required name={name} defaultValue="">
      <option value="" disabled>
        Choose an option
      </option>
      {keys.map((k) => (
        <option key={k} value={k}>
          {label(k)}
        </option>
      ))}
    </select>
  </label>
);
const str = (v: unknown) => (typeof v === "string" ? v : "");
const iso = (code: unknown) => (/^[A-Z]{3}$/.test(str(code)) ? str(code) : "");
const currency = (code: string) => (
  <label>
    Currency
    <input
      name="currency"
      defaultValue={code}
      readOnly={!!code}
      required
      placeholder="ISO code"
      pattern="[A-Z]{3}"
      maxLength={3}
    />
  </label>
);
const amount = (code: string, title: string) => (
  <>
    {currency(code)}
    <label>
      {title}
      <input
        name="amount"
        required
        inputMode="decimal"
        pattern="[0-9]+([.][0-9]+)?"
      />
    </label>
  </>
);
const terms = (minor: Form["minor"], v: Values) => {
  const amount_minor = minor(v.amount, v.currency);
  if (amount_minor <= 0) throw new Problem(400, "INVALID_AMOUNT");
  return { currency: v.currency, amount_minor };
};
const copy = (r: Data) => (
  <>
    <label>
      Listing title
      <input
        required
        name="title"
        defaultValue={str(r.title)}
        minLength={5}
        maxLength={160}
      />
    </label>
    {notes("description", "Property description", str(r.description), 5, 2000)}
  </>
);
export function propertyTools({ edit, x, owner }: Form, actions: string[]) {
  return (
    <>
      {owner &&
        edit(
          "LISTING_CREATE",
          "Draft a listing",
          (v) => ({
            property_id: x.property_id,
            title: v.title,
            description: v.description,
            transaction_type: v.transaction_type,
            details: {
              highlights: v.highlights
                .split("\n")
                .map((t) => t.trim())
                .filter(Boolean),
            },
          }),
          <>
            {copy({})}
            {options("transaction_type", "Offer", [
              "RENT_LONG_TERM",
              "SALE",
              "SHORT_LET",
              "COMMERCIAL_LEASE",
              "LAND_LEASE",
            ])}
            <label>
              Highlights, one per line
              <textarea name="highlights" maxLength={500} />
            </label>
          </>,
        )}
      {actions.length > 0 &&
        edit(
          "OWNER_APPROVAL_REQUEST",
          "Ask for a decision",
          (v) => ({ requested_action: v.topic, summary: v.question }),
          <>
            <p>
              This sends a question. Actions needing approval still require a
              separate request with exact terms.
            </p>
            {options("topic", "Subject", actions)}
            {notes("question", "What should the principal decide?", "", 3, 500)}
          </>,
        )}
      {!owner &&
        edit(
          "HOTEL_NIGHT_AUDIT_ACTION",
          "Validate a trading day",
          (v) => ({ step: "VALIDATE", business_date: v.day }),
          field("day", "Hotel business date", "date"),
        )}
    </>
  );
}
export function practitioner(edit: Edit, r: Data) {
  const professional_ref = str(r.account_id),
    professional_label = str(r.display_name);
  if (!professional_ref || !professional_label) return null;
  return (
    <article key={professional_ref}>
      <strong>{professional_label}</strong>
      <p>
        {label(str(r.profession))} {r.verified === true ? "· Verified" : ""}
      </p>
      {edit(
        "PROFESSIONAL_REQUEST",
        "Request a visit",
        (v) => ({
          professional_ref,
          professional_label,
          scope: v.scope,
          purpose: v.purpose,
          currency: v.currency,
          due_by: v.due || undefined,
        }),
        <>
          {options("purpose", "Type of work", [
            "VALUATION",
            "SURVEY",
            "LEGAL_DUE_DILIGENCE",
            "TITLE_SEARCH",
            "INSPECTION",
            "TAX_ADVICE",
            "CONVEYANCING",
            "OTHER",
          ])}
          {notes("scope", "Describe the work", "", 5, 4000)}
          {currency(iso(r.fee_currency))}
          <label>
            Due by (optional)
            <input name="due" type="date" />
          </label>
        </>,
      )}
    </article>
  );
}
export function recordTools(
  { edit, owner, minor, x }: Form,
  target: string,
  r: Data,
  id: string,
  state: string,
) {
  const code = iso(r.currency) || iso((r.pricing as Data | null)?.currency),
    version = Number.isSafeInteger(r.version) ? r.version : undefined;
  const agreement = str(r.agreement_id);
  switch (target) {
    case "P045": {
      if (
        !owner ||
        r.record !== "SERVICE_CHARGE_BUDGET" ||
        !code ||
        state !== "APPROVED" ||
        !version ||
        !Array.isArray(r.categories)
      )
        return null;
      const categories = r.categories.filter(
        (cat) => cat && typeof cat.category === "string",
      );
      const start = str(r.period_start),
        end = str(r.period_end);
      if (!categories.length || !start || !end) return null;
      return (
        <>
          <p>
            {start} – {end}
          </p>
          {categories.map((cat) => (
            <p key={cat.category}>
              {label(cat.category)} ·{" "}
              {Number.isSafeInteger(cat.expected_minor)
                ? money(cat.expected_minor, code)
                : "No estimate"}
            </p>
          ))}
          {edit(
            "COMMERCIAL_SERVICE_CHARGE",
            "Request a billed item",
            (v) => ({
              budget_id: id,
              budget_version: version,
              category: v.category,
              item_type: "BILLED",
              ...terms(minor, v),
              description: v.description,
              incurred_on: v.incurred_on,
            }),
            <>
              <p>
                Ask the owner to approve a billed charge. This records no
                payment.
              </p>
              {options(
                "category",
                "Budget category",
                categories.map((cat) => cat.category),
              )}
              {amount(code, "Billed amount")}
              <label>
                Date incurred
                <input
                  required
                  type="date"
                  name="incurred_on"
                  min={start}
                  max={end}
                />
              </label>
              {notes("description", "Charge description", "", 3, 500)}
            </>,
          )}
        </>
      );
    }
    case "P126":
      return (
        owner && (
          <>
            {version !== undefined &&
              edit(
                "LISTING_EDIT",
                "Edit listing",
                (v) => ({
                  listing_id: id,
                  version,
                  title: v.title,
                  description: v.description,
                }),
                copy(r),
              )}
            {r.transaction_type === "SHORT_LET" &&
              edit(
                "SHORTLET_RATE",
                "Propose nightly rate",
                (v) => {
                  if (v.start > v.end)
                    throw new Problem(400, "INVALID_DATE_RANGE");
                  return {
                    listing_id: id,
                    ...terms(minor, v),
                    start_date: v.start,
                    end_date: v.end,
                    min_nights: Number(v.nights),
                  };
                },
                <>
                  {amount(code, "Nightly price")}
                  {field("start", "From", "date")}
                  {field("end", "Through", "date")}
                  {field("nights", "Minimum nights", "number", "1", 1, 365)}
                </>,
              )}
          </>
        )
      );
    case "P260":
      return (
        <>
          {str(r.tenant_display_name) && (
            <p>
              {str(r.tenant_display_name)} · {str(r.start_date)} –{" "}
              {str(r.end_date) || "Open term"}
            </p>
          )}
          {agreement &&
            edit(
              "AGREEMENT_SIGN",
              "Send agreement for signature",
              () =>
                owner
                  ? { agreement_id: agreement, method: "ESIGN" }
                  : { tenancy_id: id, agreement_id: agreement, version },
              <p>
                Send agreement {agreement} for electronic signature. Each party
                signs separately.
              </p>,
            )}
          {!owner &&
            edit(
              "AGREEMENT_PREPARE",
              "Prepare tenancy agreement",
              (v) => ({
                tenancy_id: id,
                title: v.title,
                agreement_kind: v.kind,
              }),
              <>
                {field("title", "Document title")}
                {options("kind", "Agreement type", [
                  "RESIDENTIAL_TENANCY",
                  "AMENDMENT",
                ])}
              </>,
            )}
          {["ACTIVE", "NOTICE_GIVEN", "EXPIRING"].includes(state) && (
            <>
              {["TENANCY_RENEW", "COMMERCIAL_RENEWAL"].map((k) =>
                edit(
                  k,
                  k === "TENANCY_RENEW"
                    ? "Propose renewal"
                    : "Propose commercial renewal",
                  (v) =>
                    owner
                      ? {
                          tenancy_id: id,
                          rent_minor: terms(minor, v).amount_minor,
                          term_months: Number(v.months),
                          change_explanation: v.terms,
                        }
                      : {
                          tenancy_id: id,
                          ...terms(minor, v),
                          ends_at: new Date(v.until).toISOString(),
                          terms: v.terms,
                        },
                  <>
                    {amount(code, "Rent per payment cycle")}
                    {owner
                      ? field(
                          "months",
                          "Length in months",
                          "number",
                          "",
                          1,
                          600,
                        )
                      : field("until", "Offer expires", "datetime-local")}
                    {notes(
                      "terms",
                      "Terms and reasons for any changes",
                      "",
                      10,
                      2000,
                    )}
                  </>,
                ),
              )}
              {edit(
                "TENANCY_NOTICE",
                "Prepare notice",
                (v) =>
                  owner
                    ? {
                        tenancy_id: id,
                        notice_type: v.kind,
                        summary: v.message,
                        delivery_channel: "PLATFORM",
                      }
                    : {
                        tenancy_id: id,
                        notice_type: v.kind,
                        summary: v.message,
                        version,
                      },
                <>
                  {options(
                    "kind",
                    "Notice type",
                    owner
                      ? [
                          "GENERAL",
                          "RENT_REMINDER",
                          "RENEWAL",
                          "ENTRY",
                          "BREACH",
                          "ARREARS",
                          "RENT_REVIEW",
                          "TERMINATION",
                        ]
                      : ["TERMINATION"],
                  )}
                  {notes("message", "Notice for tenant")}
                  <p>Published through the platform after approval.</p>
                </>,
              )}
            </>
          )}
          {owner
            ? edit(
                "TENANCY_MOVE_OUT",
                "Manage move-out",
                (v) => {
                  if (
                    (v.action === "START" && !v.day) ||
                    (v.action === "SCHEDULE_INSPECTION" && !v.visit)
                  )
                    throw new Problem(400, "DATE_REQUIRED");
                  return {
                    tenancy_id: id,
                    action: v.action,
                    move_out_date: v.action === "START" ? v.day : undefined,
                    inspection_at:
                      v.action === "SCHEDULE_INSPECTION"
                        ? new Date(v.visit).toISOString()
                        : undefined,
                  };
                },
                <>
                  {options("action", "Next step", [
                    "START",
                    "SCHEDULE_INSPECTION",
                    "COMPLETE_INSPECTION",
                    "KEYS_RETURNED",
                    "COMPLETE",
                  ])}
                  <label>
                    Move-out date for start
                    <input name="day" type="date" />
                  </label>
                  <label>
                    Visit time for scheduling
                    <input name="visit" type="datetime-local" />
                  </label>
                </>,
              )
            : version !== undefined &&
              edit("TENANCY_MOVE_OUT", "End tenancy", () => ({
                tenancy_id: id,
                version,
              }))}
        </>
      );
    case "P127":
      return (
        owner &&
        ["ASSIGNED", "IN_PROGRESS"].includes(str(r.status)) &&
        edit(
          "MAINTENANCE_CHANGE_ORDER",
          "Propose cost change",
          (v) => ({ request_id: id, ...terms(minor, v), reason: v.reason }),
          <>
            {amount(code, "Change order amount")}
            {notes("reason", "Why has the cost changed?")}
          </>,
        )
      );
    case "P183":
      return (
        version !== undefined && (
          <>
            <p>
              {str(r.professional_label)} · {str(r.scope)}
            </p>
            {r.access_granted === true && (
              <p>
                Current grant ·{" "}
                {Array.isArray(r.shared_categories) &&
                  r.shared_categories.map((v) => label(str(v))).join(", ")}{" "}
                {r.grant_expires_at
                  ? " · Expires " + str(r.grant_expires_at).slice(0, 10)
                  : ""}
              </p>
            )}
            {r.room_open === true &&
              ["APPOINTED", "IN_PROGRESS"].includes(state) &&
              edit(
                "PROFESSIONAL_DATA_ROOM_GRANT",
                r.access_granted === true
                  ? "Replace document access"
                  : "Grant document access",
                (v) => ({
                  appointment_id: id,
                  version,
                  categories: [v.category],
                  expires_in_days: Number(v.days),
                }),
                <>
                  {options("category", "Share only this category", [
                    "TITLE",
                    "SURVEY",
                    "PLANNING",
                    "VALUATION",
                    "INSPECTION",
                    "TAX",
                    "LEGAL",
                    "FINANCIAL",
                    "OTHER",
                  ])}
                  {field("days", "Days of access", "number", "", 1, 30)}
                </>,
              )}
            {r.access_granted === true &&
              edit(
                "PROFESSIONAL_DATA_ROOM_REVOKE",
                "Revoke document access",
                () => ({ appointment_id: id, version }),
              )}
          </>
        )
      );
    case "P247": {
      if (!owner || typeof version !== "number" || version < 1) return null;
      const common = { version, intent: "RECOMMENDATION" };
      const guidance = (
        <p>
          Recommendations are recorded for the owner. Only the owner can decide
          a buyer offer, advance the sale or complete handover.
        </p>
      );
      if (r.record === "OFFER") {
        const expires = Date.parse(str(r.expires_at)),
          offered = r.amount_minor;
        if (
          state !== "SUBMITTED" ||
          !Number.isFinite(expires) ||
          Date.now() >= expires ||
          !code ||
          !str(r.sale_id) ||
          !Number.isSafeInteger(r.offer_version) ||
          typeof offered !== "number" ||
          !Number.isSafeInteger(offered)
        )
          return <p>Check the latest offer before recommending a decision.</p>;
        return (
          <>
            {guidance}
            <p>
              {label(str(r.financing))} · {Number(r.condition_count)} conditions
              · Expires {new Date(expires).toLocaleString()}
            </p>
            {(["ACCEPT", "DECLINE", "COUNTER"] as const).map((decision) =>
              edit(
                "SALE_OFFER",
                decision === "ACCEPT"
                  ? "Recommend accepting"
                  : decision === "DECLINE"
                    ? "Recommend declining"
                    : "Recommend a counteroffer",
                (v) => {
                  if (Date.now() >= expires)
                    throw new Problem(409, "VERSION_CONFLICT");
                  const amount_minor =
                    decision === "COUNTER" ? minor(v.amount, code) : offered;
                  if (amount_minor <= 0)
                    throw new Problem(422, "INVALID_AMOUNT");
                  return {
                    ...common,
                    decision,
                    offer_id: id,
                    sale_id: r.sale_id,
                    offer_version: r.offer_version,
                    offered_minor: offered,
                    amount_minor,
                    currency: code,
                  };
                },
                decision === "COUNTER"
                  ? field("amount", "Counteroffer in " + code)
                  : null,
              ),
            )}
          </>
        );
      }
      const next: Record<string, string> = {
        OFFER_ACCEPTED: "DUE_DILIGENCE",
        DUE_DILIGENCE: "CONTRACTING",
        CONTRACTING: "CONDITIONS_PENDING",
        CONDITIONS_PENDING: "CLOSING",
        CLOSING: "COMPLETED",
      };
      const to = next[state];
      if (!to)
        return (
          <>
            {guidance}
            {state === "OFFERING" && (
              <p>Open Buyer offers to review current terms.</p>
            )}
          </>
        );
      return (
        <>
          {guidance}
          {edit(
            to === "COMPLETED" ? "SALE_HANDOVER" : "SALE_CONDITION",
            to === "COMPLETED"
              ? "Recommend final handover"
              : "Recommend " + label(to).toLowerCase(),
            () => ({ ...common, sale_id: id, to }),
          )}
        </>
      );
    }
    case "P246":
      if (!owner && r.record === "PHYSICAL_ROOM" && version !== undefined) {
        const next: Record<string, string[]> = {
          UNSET: ["VACANT_DIRTY", "BLOCKED", "OUT_OF_ORDER"],
          VACANT_DIRTY: ["VACANT_CLEAN", "BLOCKED", "OUT_OF_ORDER"],
          VACANT_CLEAN: [
            "INSPECTED",
            "VACANT_DIRTY",
            "BLOCKED",
            "OUT_OF_ORDER",
          ],
          INSPECTED: [
            "VACANT_CLEAN",
            "VACANT_DIRTY",
            "BLOCKED",
            "OUT_OF_ORDER",
          ],
          OCCUPIED: ["BLOCKED", "OUT_OF_ORDER"],
        };
        return (
          <>
            <p>{str(r.room_code)}</p>
            {next[state] ? (
              edit(
                "HOTEL_ROOM_STATUS",
                "Change room status",
                (v) => ({
                  room_id: id,
                  expected_version: version,
                  status: v.status,
                  reason: v.reason,
                }),
                <>
                  {options("status", "New status", next[state])}
                  {notes("reason", "Inspection or maintenance note")}
                  <p>
                    Marking a room ready requires identity confirmation.
                    Blocking a room can stop sales.
                  </p>
                </>,
              )
            ) : (
              <p>Organisation staff must release this room.</p>
            )}
          </>
        );
      }
      if (owner) {
        const booking = { booking_id: id, version };
        return (
          <>
            <p>
              Arrival {str(r.check_in)} · Departure {str(r.check_out)} · Guests{" "}
              {String(r.guests ?? "Unknown")}
            </p>
            {typeof version === "number" && version > 0 && (
              <>
                {state === "PENDING_APPROVAL" && (
                  <>
                    {edit(
                      "SHORTLET_BOOKING_CHANGE",
                      "Approve reservation",
                      () => ({ ...booking, action: "APPROVE" }),
                    )}
                    {edit(
                      "SHORTLET_BOOKING_CHANGE",
                      "Decline reservation",
                      () => ({ ...booking, action: "DECLINE" }),
                    )}
                  </>
                )}
                {["HOLD", "CONFIRMED", "PENDING_PAYMENT"].includes(state) &&
                  edit(
                    "SHORTLET_BOOKING_CHANGE",
                    "Cancel reservation",
                    (v) => ({
                      ...booking,
                      action: "CANCEL",
                      reason_code: v.reason,
                    }),
                    <>
                      <p>
                        Cancellation releases the stay and can trigger a refund.
                      </p>
                      {options("reason", "Reason for cancellation", [
                        "PROPERTY_UNAVAILABLE",
                        "GUEST_REQUEST",
                        "SAFETY_CONCERN",
                      ])}
                    </>,
                  )}
                {state === "CONFIRMED" && (
                  <>
                    {edit("SHORTLET_CHECK_IN", "Check guest in", () => booking)}
                    {edit(
                      "SHORTLET_BOOKING_CHANGE",
                      "Report a no-show",
                      () => ({ ...booking, action: "NO_SHOW" }),
                      <p>Only after the arrival date.</p>,
                    )}
                  </>
                )}
                {state === "CHECKED_IN" &&
                  edit(
                    "SHORTLET_CHECK_OUT",
                    "Check guest out",
                    () => booking,
                    <p>Check-out also schedules cleaning for the owner.</p>,
                  )}
              </>
            )}
            {x.source_assignment_id &&
              ["CONFIRMED", "CHECKED_IN", "CHECKED_OUT", "COMPLETED"].includes(
                state,
              ) &&
              edit(
                "SHORTLET_TURNOVER",
                "Schedule turnover",
                (v) => ({
                  booking_id: id,
                  job_type: v.job,
                  scheduled_for: new Date(v.when).toISOString(),
                  assignee_type: "MANAGER",
                  assignee_ref_id: x.source_assignment_id,
                  checklist: v.checklist
                    .split("\n")
                    .map((line) => line.trim())
                    .filter(Boolean),
                }),
                <>
                  {options("job", "Job type", [
                    "CLEANING",
                    "INSPECTION",
                    "RESTOCK",
                    "MAINTENANCE_CHECK",
                  ])}
                  {field("when", "Scheduled time", "datetime-local")}
                  {notes(
                    "checklist",
                    "Checklist, one item per line (up to 50)",
                  )}
                </>,
              )}
          </>
        );
      }
      return (
        !owner && (
          <>
            {edit(
              "HOTEL_GUEST_REQUEST",
              "Record guest request",
              (v) => ({ reservation_id: id, kind: v.kind, request: v.request }),
              <>
                {options("kind", "Department", [
                  "HOUSEKEEPING",
                  "MAINTENANCE",
                  "SERVICE",
                  "ACCESSIBILITY",
                  "OTHER",
                ])}
                {notes("request", "Guest request")}
              </>,
            )}
            {str(r.room_id) &&
              edit(
                "SHORTLET_TURNOVER",
                "Schedule room turnover",
                (v) => ({ booking_id: id, room_id: r.room_id, title: v.title }),
                field("title", "Turnover instructions"),
              )}
            {str(r.folio_id) &&
              edit(
                "HOTEL_FOLIO_RECOMMEND",
                "Recommend a folio correction",
                (v) => ({ folio_id: r.folio_id, recommendation: v.note }),
                notes("note", "Recommendation for the front desk"),
              )}
          </>
        )
      );
    case "P107":
      return (
        version !== undefined &&
        str(r.reservation_id) &&
        str(r.request) &&
        edit(
          "HOTEL_GUEST_REQUEST",
          "Update guest request",
          (v) => ({
            reservation_id: r.reservation_id,
            request: r.request,
            kind: r.kind,
            guest_request_id: id,
            version,
            state: v.state,
          }),
          options("state", "Next status", [
            "ACKNOWLEDGED",
            "RESOLVED",
            "CANCELLED",
          ]),
        )
      );
    case "P145":
      return (
        state === "VALIDATED" &&
        str(r.snapshot_digest) &&
        str(r.business_date) &&
        edit(
          "HOTEL_NIGHT_AUDIT_ACTION",
          "Close validated day",
          () => ({
            audit_id: id,
            business_date: r.business_date,
            step: "CLOSE",
            snapshot_digest: r.snapshot_digest,
          }),
          <p>
            Close {str(r.business_date)} using the latest validated snapshot.
          </p>,
        )
      );
  }
}
export function recordFacts(r: Data) {
  return (
    <dl>
      {[
        "record",
        "transaction_type",
        "kind",
        "business_date",
        "request",
        "room_number",
        "due_date",
        "last_payment_status",
        "frequency",
        "rent_minor",
        "amount_minor",
        "paid_minor",
        "refunded_minor",
        "asking_price_minor",
        "quote_amount_minor",
      ].map((k) => {
        const n = r[k],
          code = iso(r.currency);
        const value = k.endsWith("_minor")
          ? code && Number.isSafeInteger(n)
            ? money(Number(n), code)
            : ""
          : str(n);
        return value ? (
          <div key={k}>
            <dt>{label(k.replace("_minor", "").toUpperCase())}</dt>
            <dd>{value}</dd>
          </div>
        ) : null;
      })}
    </dl>
  );
}
const approved = [
  "SALE_OFFER",
  "ACCESS_KEY_TRANSFER",
  "COMMERCIAL_SERVICE_CHARGE",
  "SUPPLY_PURCHASE",
  "SUPPLY_RENTAL",
  "SUPPLY_SERVICE",
  "SUPPLY_RETURN",
  "COMMERCIAL_FIT_OUT",
  "APPLICATION_DECIDE",
  "TENANCY_NOTICE",
  "TENANCY_RENEW",
  "COMMERCIAL_RENEWAL",
  "SHORTLET_RATE",
  "AGREEMENT_SIGN",
  "SALE_HANDOVER",
  "MAINTENANCE_CHANGE_ORDER",
  "PROFESSIONAL_REQUEST",
  "MAINTENANCE_APPROVE",
];
export function review(a: Result<"P020">, p: Data, submit: ReactNode) {
  if (
    !approved.includes(a.action) ||
    (a.action.startsWith("SALE_") && p?.intent !== "RECOMMENDATION") ||
    !p ||
    Array.isArray(p) ||
    typeof p !== "object" ||
    !Object.keys(p).length
  )
    return null;
  if (
    a.action.startsWith("SUPPLY_") &&
    (!Number.isSafeInteger(a.amount_minor) ||
      a.amount_minor !== p.amount_minor ||
      a.currency !== p.currency ||
      !str(p.deadline) ||
      Date.parse(str(p.deadline)) <= Date.now())
  )
    return (
      <p>These terms are incomplete or expired. Review the current offer.</p>
    );
  const code = iso(p.currency) || iso(a.currency);
  const rows = Object.entries(p);
  if (
    rows.some(
      ([k, v]) =>
        !["string", "number", "boolean"].includes(typeof v) ||
        (typeof v === "number" && !Number.isSafeInteger(v)) ||
        (k.endsWith("_minor") && !code),
    )
  )
    return (
      <p>These terms cannot be verified here. Check with the principal.</p>
    );
  return (
    <>
      <h3>Approved terms</h3>
      {a.action.startsWith("SALE_") && (
        <p>
          Record the recommendation only. The owner still makes the final sale
          decision.
        </p>
      )}
      <dl>
        {rows.map(([k, v]) => (
          <div key={k}>
            <dt>
              {label(
                k
                  .replace("_minor", "")
                  .replace("_id", " reference")
                  .toUpperCase(),
              )}
            </dt>
            <dd style={{ overflowWrap: "anywhere" }}>
              {k.endsWith("_minor") ? money(Number(v), code) : String(v)}
            </dd>
          </div>
        ))}
      </dl>
      {submit}
    </>
  );
}
