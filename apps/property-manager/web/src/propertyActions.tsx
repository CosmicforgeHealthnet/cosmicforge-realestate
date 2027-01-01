import { scannedMedia, type MediaTicket } from "./evidence";
import { useState, useRef, type ReactNode } from "react";
import { Problem, date, label, money } from "./api";
import type { Result } from "./models";
type Data = Record<string, unknown>;
type Values = Record<string, string>;
type Edit = (
  action: string,
  name: string,
  payload: (v: Values) => Data | Promise<Data>,
  fields?: ReactNode,
  requestApproval?: boolean,
) => ReactNode;
type Form = {
  actor: string;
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
const offers = [
  "RENT_LONG_TERM",
  "SALE",
  "SHORT_LET",
  "COMMERCIAL_LEASE",
  "LAND_LEASE",
];
const termsInMonths = ["RENT_LONG_TERM", "COMMERCIAL_LEASE", "LAND_LEASE"];
function ListingDraft() {
  const [type, setType] = useState("");
  return (
    <>
      {copy({})}
      <label>
        Offer
        <select
          name="transaction_type"
          required
          value={type}
          onChange={(e) => setType(e.target.value)}
        >
          <option disabled value="">
            Choose an offer
          </option>
          {offers.map((t) => (
            <option key={t} value={t}>
              {label(t)}
            </option>
          ))}
        </select>
      </label>
      <div key={type}>
        {type === "RENT_LONG_TERM" &&
          options("furnishing", "Furnishing", [
            "UNFURNISHED",
            "SEMI_FURNISHED",
            "FURNISHED",
          ])}
        {termsInMonths.includes(type) &&
          field(
            "min_term_months",
            "Minimum term in months",
            "number",
            "",
            1,
            600,
          )}
        {(type === "COMMERCIAL_LEASE" || type === "LAND_LEASE") &&
          notes("permitted_use", "Permitted use", "", 1, 200)}
        {type === "SALE" && (
          <label>
            Title document
            <input
              required
              name="title_document_type"
              pattern="[A-Za-z][A-Za-z0-9 _]{1,39}"
              maxLength={40}
              placeholder="Certificate of occupancy"
            />
          </label>
        )}
        {type === "SHORT_LET" && (
          <>
            {field("max_guests", "Maximum guests", "number", "", 1, 100)}
            {field("min_nights", "Minimum nights", "number", "", 1, 365)}
            {field("check_in_time", "Check-in time", "time")}
            {field("check_out_time", "Check-out time", "time")}
          </>
        )}
      </div>
      <label>
        Highlights, up to 10 lines
        <textarea name="highlights" maxLength={500} />
      </label>
      <p>
        The owner must select ready photos and confirm the price before
        publication.
      </p>
    </>
  );
}
function listingDetails(v: Values) {
  const highlights = v.highlights
    .split("\n")
    .map((t) => t.trim())
    .filter(Boolean);
  if (highlights.length > 10) throw new Problem(400, "TOO_MANY_HIGHLIGHTS");
  const code = v.transaction_type;
  return {
    highlights,
    ...(code === "RENT_LONG_TERM" ? { furnishing: v.furnishing } : {}),
    ...(termsInMonths.includes(code)
      ? { min_term_months: Number(v.min_term_months) }
      : {}),
    ...(["COMMERCIAL_LEASE", "LAND_LEASE"].includes(code)
      ? { permitted_use: v.permitted_use.trim() }
      : {}),
    ...(code === "SALE"
      ? {
          title_document_type: v.title_document_type
            .trim()
            .replace(/\s+/g, "_")
            .toUpperCase(),
        }
      : {}),
    ...(code === "SHORT_LET"
      ? {
          max_guests: Number(v.max_guests),
          min_nights: Number(v.min_nights),
          check_in_time: v.check_in_time,
          check_out_time: v.check_out_time,
        }
      : {}),
  };
}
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
            details: listingDetails(v),
          }),
          <ListingDraft />,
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
export function practitioner(edit: Edit, r: Result<"P227">["items"][number]) {
  const professional_ref = str(r.account_id),
    professional_label = str(r.display_name);
  if (!professional_ref || !professional_label || r.verified !== true)
    return null;
  return (
    <article key={professional_ref}>
      <strong>{professional_label}</strong>
      <p>
        {label(r.profession)} · Verified · {r.completed_appointments} completed
        appointments
      </p>
      <p>
        {r.regions.join(", ")}
        {r.languages?.length ? " · " + r.languages.join(", ") : ""}
      </p>
      {r.fee_from_minor != null && r.fee_currency && (
        <p>
          From {money(r.fee_from_minor, r.fee_currency)}. Confirm the full quote
          with the owner.
        </p>
      )}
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
  { edit, owner, minor, x, actor }: Form,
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
          {!owner &&
            agreement &&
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
            </>
          )}
          {owner ? (
            <OwnerTenancy record={r} id={id} state={state} edit={edit} />
          ) : (
            Number.isSafeInteger(version) &&
            ["ACTIVE", "NOTICE_GIVEN"].includes(state) && (
              <BusinessExit
                key={id + state}
                id={id}
                version={Number(version)}
                actor={actor}
                notice={state === "ACTIVE"}
                edit={edit}
              />
            )
          )}
        </>
      );
    case "P127":
      return (
        owner &&
        ["ASSIGNED", "IN_PROGRESS"].includes(str(r.status)) &&
        edit(
          "MAINTENANCE_CHANGE_ORDER",
          "Propose cost change",
          (v) => ({
            request_id: id,
            version: r.version,
            ...terms(minor, v),
            reason: v.reason,
          }),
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
              {label(str(r.purpose))} · {str(r.professional_label)} ·{" "}
              {str(r.scope)}
            </p>
            {typeof r.due_by === "string" && <p>Due by {r.due_by}</p>}
            {typeof r.quote_valid_until === "string" && (
              <p>Quote expiry · {date(r.quote_valid_until)}</p>
            )}
            {state === "REQUESTED" && (
              <p>Waiting for the professional to quote.</p>
            )}
            {state === "QUOTING" && (
              <p>
                The owner must review the quote and appoint the professional.
              </p>
            )}
            {typeof r.report_submitted_at === "string" && (
              <p>Report submitted · {date(r.report_submitted_at)}</p>
            )}
            {state === "REPORT_SUBMITTED" && (
              <p>The owner must review the report.</p>
            )}
            {state === "ACCEPTED" && <p>The owner accepted the report.</p>}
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
    case "P246": {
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
                  ...booking,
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
      if (owner) return null;
      const stays = applicationList(r.active_stays);
      const folios = applicationList(r.open_folios);
      return (
        <>
          {stays.map((stay) => (
            <div key={str(stay.stay_id)}>
              <strong>{str(stay.room)}</strong>
              {edit(
                "HOTEL_GUEST_REQUEST",
                "Record guest request",
                (v) => ({
                  reservation_id: id,
                  stay_id: stay.stay_id,
                  kind: v.kind,
                  request: v.request,
                }),
                <>
                  {options("kind", "Department", [
                    "HOUSEKEEPING",
                    "MAINTENANCE",
                    "SERVICE",
                    "ACCESSIBILITY",
                    "OTHER",
                  ])}
                  {notes("request", "Guest request", "", 5)}
                </>,
              )}
            </div>
          ))}
          {folios.map((f) => {
            const room = str(stays.find((s) => s.stay_id === f.stay_id)?.room);
            return (
              <div key={str(f.id)}>
                {edit(
                  "HOTEL_FOLIO_RECOMMEND",
                  "Recommend a folio correction · " +
                    (room || str(f.id).slice(-8)),
                  (v) => ({
                    folio_id: f.id,
                    recommendation: v.note,
                    ...(v.amount
                      ? {
                          amount_minor: minor(v.amount, str(f.currency)),
                          currency: f.currency,
                        }
                      : {}),
                  }),
                  <>
                    <p>
                      The front desk reviews your recommendation. The balance
                      stays unchanged.
                    </p>
                    {notes(
                      "note",
                      "Recommendation for the front desk",
                      "",
                      5,
                      500,
                    )}
                    <label>
                      Amount to review ({str(f.currency)}, optional)
                      <input name="amount" inputMode="decimal" />
                    </label>
                  </>,
                )}
              </div>
            );
          })}
        </>
      );
    }
    case "P107":
      return (
        <>
          {version !== undefined &&
            str(r.reservation_id) &&
            ["OPEN", "ACKNOWLEDGED"].includes(state) &&
            edit(
              "HOTEL_GUEST_REQUEST",
              "Update guest request",
              (v) => ({
                reservation_id: r.reservation_id,
                request: v.request,
                guest_request_id: id,
                version,
                state: v.state,
              }),
              <>
                {options(
                  "state",
                  "Next status",
                  state === "OPEN"
                    ? ["ACKNOWLEDGED", "RESOLVED", "CANCELLED"]
                    : ["RESOLVED", "CANCELLED"],
                )}
                {notes("request", "What did you do?", "", 5)}
              </>,
            )}
        </>
      );
    case "P145":
      return (
        <>
          {applicationList(r.exceptions).map((e) => (
            <p key={str(e.code)}>
              {label(str(e.code))} · {Number(e.quantity)}
            </p>
          ))}
          {state === "EXCEPTIONS" && (
            <p>
              The organisation must resolve these exceptions before closing the
              day.
            </p>
          )}
          {state === "READY" &&
            r.can_request_close === true &&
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
                Request organisation approval for the latest snapshot on{" "}
                {str(r.business_date)}. A changed snapshot requires a new
                review.
              </p>,
              true,
            )}
        </>
      );
  }
}
export function publication(r: Data) {
  const price = r.pricing as Data | null;
  return price &&
    str(price.pricing_version_id) &&
    iso(price.currency) &&
    Number.isSafeInteger(price.base_amount_minor)
    ? { pricing_version_id: str(price.pricing_version_id) }
    : undefined;
}
export function ListingSummary({ r }: { r: Data }) {
  const price = r.pricing as Data | null,
    availability = r.availability as Data | null,
    facts = r.details as Data | null;
  const code = iso(price?.currency);
  const photos = Array.isArray(r.media)
    ? r.media.filter((m) => m?.media_status === "READY").length
    : null;
  const fees = Array.isArray(price?.fees) ? (price.fees as Data[]) : [];
  return (
    <div className="listing-summary">
      {r.description && typeof r.description === "string" ? (
        <p>{r.description}</p>
      ) : null}
      <dl>
        {price && publication(r) ? (
          <>
            <div>
              <dt>Base price · {label(str(price.base_period))}</dt>
              <dd>{money(Number(price.base_amount_minor), code)}</dd>
            </div>
            {Number.isSafeInteger(price.deposit_amount_minor) && (
              <div>
                <dt>Deposit</dt>
                <dd>{money(Number(price.deposit_amount_minor), code)}</dd>
              </div>
            )}
            {price.payment_cycle && typeof price.payment_cycle === "string" ? (
              <div>
                <dt>Payment cycle</dt>
                <dd>{label(price.payment_cycle)}</dd>
              </div>
            ) : null}
          </>
        ) : (
          <div>
            <dt>Price</dt>
            <dd>Awaiting owner pricing</dd>
          </div>
        )}
        {photos !== null && (
          <div>
            <dt>Ready media</dt>
            <dd>{photos}</dd>
          </div>
        )}
        {availability && str(availability.status) && (
          <div>
            <dt>Availability</dt>
            <dd>{label(str(availability.status))}</dd>
          </div>
        )}
        {facts && str(facts.furnishing) && (
          <div>
            <dt>Furnishing</dt>
            <dd>{label(str(facts.furnishing))}</dd>
          </div>
        )}
        {facts && Number.isSafeInteger(facts.min_term_months) && (
          <div>
            <dt>Minimum term</dt>
            <dd>{Number(facts.min_term_months)} months</dd>
          </div>
        )}
      </dl>
      {fees.map((f, i) => (
        <p key={i}>
          {str(f.label) || label(str(f.category))} ·{" "}
          {f.mandatory ? "Required" : "Optional"} · {label(str(f.frequency))} ·{" "}
          {f.calculation === "FIXED" && Number.isSafeInteger(f.amount_minor)
            ? money(Number(f.amount_minor), code)
            : f.calculation === "PERCENT_OF_BASE" &&
                Number.isSafeInteger(f.rate_bps)
              ? Number(f.rate_bps) / 100 + "% of base price"
              : "Check charge with owner"}
        </p>
      ))}
    </div>
  );
}
const estateTermLabels: Record<string, string> = {
  permitted_uses: "Permitted uses",
  lease_type: "Lease type",
  max_lease_years: "Maximum lease in years",
  restoration_required: "Restoration required",
  restoration_terms: "Restoration terms",
  sublease_allowed: "Sublease allowed",
  access_rights: "Access rights",
  environmental_restrictions: "Environmental restrictions",
  zoning_class: "Zoning class",
  floor_area_sqm: "Floor area in m²",
  parking_spaces: "Parking spaces",
  facilities: "Facilities",
  fit_out_allowed: "Fit-out allowed",
  max_fit_out_days: "Maximum fit-out days",
  max_rent_free_months: "Maximum rent-free months",
  signage_allowed: "Signage allowed",
  subletting_allowed: "Subletting allowed",
  service_charge_by: "Service charges paid by",
  insurance_by: "Insurance paid by",
  repairs_by: "Repairs paid by",
};
function estateTerm(value: unknown) {
  if (typeof value === "boolean") return value ? "Yes" : "No";
  if (typeof value === "string")
    return /^[A-Z_]+$/.test(value) ? label(value) : value;
  if (Array.isArray(value))
    return value.filter((v) => typeof v === "string").join(", ");
  if (Number.isSafeInteger(value)) return String(value);
  return "";
}
export function EstateTerms({ r }: { r: Data }) {
  if (r.record === "LETTER_OF_INTENT")
    return (
      <dl>
        <div>
          <dt>Negotiation round</dt>
          <dd>{estateTerm(r.current_round)}</dd>
        </div>
        {typeof r.respond_by === "string" && (
          <div>
            <dt>Respond by</dt>
            <dd>{date(r.respond_by)}</dd>
          </div>
        )}
        <div>
          <dt>Listing reference</dt>
          <dd>{str(r.listing_id)}</dd>
        </div>
      </dl>
    );
  if (!r.terms || typeof r.terms !== "object" || Array.isArray(r.terms))
    return null;
  const terms = r.terms as Data;
  return (
    <>
      <dl>
        <div>
          <dt>Version</dt>
          <dd>{estateTerm(r.version_no)}</dd>
        </div>
        {typeof r.parcel_id === "string" && (
          <div>
            <dt>Parcel</dt>
            <dd>{r.parcel_id}</dd>
          </div>
        )}
        {typeof r.unit_id === "string" && (
          <div>
            <dt>Unit</dt>
            <dd>{r.unit_id}</dd>
          </div>
        )}
        {Object.entries(estateTermLabels).map(([field, name]) => {
          const value = estateTerm(terms[field]);
          return value ? (
            <div key={field}>
              <dt>{name}</dt>
              <dd style={{ overflowWrap: "anywhere" }}>{value}</dd>
            </div>
          ) : null;
        })}
      </dl>
      {[
        ...applicationList(terms.obligations),
        ...applicationList(terms.development_obligations),
      ].map((o, i) => (
        <section key={i}>
          <strong>{str(o.description)}</strong>
          <p>
            {[
              estateTerm(o.responsible),
              o.first_due && "First due " + str(o.first_due),
              Number.isSafeInteger(o.recurrence_months) &&
                "Every " + estateTerm(o.recurrence_months) + " months",
              Number.isSafeInteger(o.deadline_months) &&
                "Within " + estateTerm(o.deadline_months) + " months",
            ]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </section>
      ))}
    </>
  );
}

export function SourceReceipt({ r }: { r: Data }) {
  const deposit = r.kind === "DEPOSIT";
  const code = iso(r.currency);
  const payment = Object.hasOwn(r, "payment_readback");
  const amount = (name: string, value: unknown) =>
    code && Number.isSafeInteger(value) ? (
      <div>
        <dt>{name}</dt>
        <dd>{money(Number(value), code)}</dd>
      </div>
    ) : null;
  const time = (name: string, value: unknown) =>
    typeof value === "string" && Number.isFinite(Date.parse(value)) ? (
      <div>
        <dt>{name}</dt>
        <dd>{date(value)}</dd>
      </div>
    ) : null;
  return (
    <dl>
      {payment && (
        <>
          {amount(deposit ? "Funded" : "Paid", r.settled_minor)}
          {deposit && amount("Released", r.released_minor)}
          <div>
            <dt>Payment status</dt>
            <dd>
              {str(r.payment_readback)
                ? label(str(r.payment_readback))
                : "No payment update yet"}
            </dd>
          </div>
        </>
      )}
      {str(r.action) && (
        <div>
          <dt>Supply activity</dt>
          <dd>{label(str(r.action))}</dd>
        </div>
      )}
      {time("Starts", r.starts_at)}
      {time("Ends", r.ends_at)}
      {time("Closed", r.closed_at)}
      {time("Observed", r.observed_at)}
      {time("Last checked", r.last_checked_at)}
      {time("Access expires", r.expires_at)}
    </dl>
  );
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
        ...(r.kind === "DEPOSIT" ? [] : ["refunded_minor"]),
        "asking_price_minor",
        "quote_amount_minor",
      ].map((k) => {
        const n = r[k],
          code = iso(r.currency);
        const value = k.endsWith("_minor")
          ? code && Number.isSafeInteger(n)
            ? money(Number(n), code)
            : ""
          : [
                "record",
                "transaction_type",
                "kind",
                "last_payment_status",
                "frequency",
              ].includes(k)
            ? label(str(n))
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
const applicationList = (v: unknown): Data[] =>
  Array.isArray(v)
    ? v.filter((x) => x && typeof x === "object" && !Array.isArray(x))
    : [];
const decisions = ["APPROVED", "WAITLISTED", "CONDITIONAL", "DECLINED"];
const reasons = [
  "INCOME_BELOW_POLICY",
  "INCOMPLETE_APPLICATION",
  "REFERENCES_UNSATISFACTORY",
  "OCCUPANCY_LIMIT",
  "MOVE_IN_DATE_MISMATCH",
  "PROPERTY_NO_LONGER_AVAILABLE",
  "OTHER_LAWFUL_REASON",
];
function DecisionFields({ choices }: { choices: string[] }) {
  const [choice, choose] = useState(""),
    [reason, why] = useState("");
  return (
    <>
      <label>
        Decision
        <select
          name="decision"
          required
          value={choice}
          onChange={(e) => choose(e.target.value)}
        >
          <option value="" disabled>
            Choose decision
          </option>
          {choices.map((v) => (
            <option key={v} value={v}>
              {label(v)}
            </option>
          ))}
        </select>
      </label>
      {choice === "CONDITIONAL" && notes("condition", "Condition for approval")}
      {choice === "DECLINED" && (
        <>
          <label>
            Reason for declining
            <select
              name="decline"
              required
              value={reason}
              onChange={(e) => why(e.target.value)}
            >
              <option value="" disabled>
                Select reason
              </option>
              {reasons.map((v) => (
                <option key={v} value={v}>
                  {label(v)}
                </option>
              ))}
            </select>
          </label>
          {reason === "OTHER_LAWFUL_REASON" &&
            notes("explanation", "Explain the reason", "", 10)}
        </>
      )}
    </>
  );
}
export function applicationTools(
  { owner, edit }: Form,
  r: Data,
  id: string,
  state: string,
) {
  const policy = r.screening_policy as Data | undefined;
  const criteria = applicationList(policy?.criteria).filter((c) => str(c.type));
  const results = applicationList(r.screening_results);
  const target = {
    application_id: id,
    ...(Number.isSafeInteger(r.version) ? { version: r.version } : {}),
    ...(owner && Array.isArray(r.screening_results)
      ? { screening_count: results.length }
      : {}),
  };
  const ready = owner
    ? ["UNDER_REVIEW", "HUMAN_REVIEW"].includes(state)
    : state === "SCREENING";
  const choices = owner
    ? decisions.filter(
        (v) =>
          Array.isArray(r.allowed_next_statuses) &&
          r.allowed_next_statuses.includes(v),
      )
    : state === "SCREENING"
      ? ["APPROVE", "REJECT"]
      : state === "SUBMITTED"
        ? ["REJECT"]
        : [];
  return (
    <>
      {owner && (
        <div className="listing-summary">
          {Number.isInteger(r.term_months) && (
            <p>Requested term · {String(r.term_months)} months</p>
          )}
          {Number.isInteger(r.occupants) && (
            <p>Occupants · {String(r.occupants)}</p>
          )}
          {typeof r.has_pets === "boolean" && (
            <p>Pets · {r.has_pets ? "Yes" : "No"}</p>
          )}
          {criteria.length > 0 && (
            <>
              <h4>Screening policy · Version {String(policy?.version_no)}</h4>
              <ul>
                {criteria.map((c) => (
                  <li key={str(c.type)}>
                    {label(str(c.type))} ·{" "}
                    {typeof c.bool_value === "boolean"
                      ? c.bool_value
                        ? "Yes"
                        : "No"
                      : c.type === "MIN_INCOME_MULTIPLE"
                        ? Number(c.int_value) / 10000 + " × monthly rent"
                        : String(c.int_value)}
                  </li>
                ))}
              </ul>
            </>
          )}
          {results.length > 0 && (
            <>
              <h4>Review history</h4>
              {results.map((c, i) => (
                <p key={i}>
                  {label(str(c.criterion))} · {label(str(c.outcome))} ·{" "}
                  {label(str(c.source))}
                </p>
              ))}
            </>
          )}
        </div>
      )}
      {(state === "SUBMITTED" ||
        (owner && ["RECEIVED", "APPEAL"].includes(state))) &&
        edit("APPLICATION_REVIEW", "Start review", () => ({
          ...target,
        }))}
      {ready &&
        (!owner || criteria.length > 0) &&
        edit(
          "APPLICATION_RECOMMEND",
          "Record a recommendation",
          (v) => ({
            ...target,
            criterion: v.criterion.trim(),
            outcome: v.outcome,
          }),
          <>
            <label>
              Screening criterion
              {owner ? (
                <select name="criterion" defaultValue="" required>
                  <option value="" disabled>
                    Select a criterion
                  </option>
                  {criteria.map((c) => (
                    <option key={str(c.type)} value={str(c.type)}>
                      {label(str(c.type))}
                    </option>
                  ))}
                </select>
              ) : (
                <input
                  name="criterion"
                  required
                  minLength={2}
                  maxLength={120}
                />
              )}
            </label>
            <label>
              Outcome
              <select name="outcome" defaultValue="" required>
                <option value="" disabled>
                  Choose outcome
                </option>
                {(owner
                  ? ["MET", "NOT_MET", "UNKNOWN", "WAIVED"]
                  : ["MEETS", "DOES_NOT_MEET"]
                ).map((v) => (
                  <option key={v} value={v}>
                    {label(v)}
                  </option>
                ))}
              </select>
            </label>
          </>,
        )}
      {choices.length > 0 &&
        edit(
          "APPLICATION_DECIDE",
          "Recommend a decision",
          (v) => ({
            ...target,
            decision: v.decision,
            ...(v.decision === "DECLINED"
              ? {
                  reason_codes: [v.decline],
                  ...(v.decline === "OTHER_LAWFUL_REASON"
                    ? { note: v.explanation.trim() }
                    : {}),
                }
              : v.decision === "CONDITIONAL"
                ? { conditions: [v.condition.trim()] }
                : {}),
          }),
          <DecisionFields choices={choices} />,
        )}
    </>
  );
}
const approved = [
  "TENANCY_MOVE_OUT",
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
export function review(
  a: Result<"P020">,
  p: Data,
  supplyVersion: number,
  submit: ReactNode,
) {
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
    (!Number.isSafeInteger(supplyVersion) ||
      supplyVersion < 1 ||
      p.source_version !== supplyVersion ||
      !Number.isSafeInteger(a.amount_minor) ||
      a.amount_minor !== p.amount_minor ||
      a.currency !== p.currency ||
      !str(p.deadline) ||
      !Number.isFinite(Date.parse(str(p.deadline))) ||
      Date.parse(str(p.deadline)) <= Date.now())
  )
    return (
      <p>
        These terms are incomplete, expired or out of date. Refresh authority
        and review the current offer.
      </p>
    );
  const code = iso(p.currency) || iso(a.currency);
  const rows = Object.entries(p);
  if (
    rows.some(
      ([k, v]) =>
        (!["string", "number", "boolean"].includes(typeof v) &&
          !(
            (a.action === "TENANCY_NOTICE" &&
              k === "evidence_refs" &&
              Array.isArray(v) &&
              v.length === 1 &&
              typeof v[0] === "string") ||
            (a.action === "APPLICATION_DECIDE" &&
              ["reason_codes", "conditions"].includes(k) &&
              Array.isArray(v) &&
              v.length > 0 &&
              v.every((x) => typeof x === "string" && x.trim()))
          )) ||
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
              {k.endsWith("_minor")
                ? money(Number(v), code)
                : Array.isArray(v)
                  ? v
                      .map((x) => (k === "reason_codes" ? label(x) : x))
                      .join(" · ")
                  : String(v)}
            </dd>
          </div>
        ))}
      </dl>
      {submit}
    </>
  );
}

function OwnerTenancy({
  record: r,
  id,
  state,
  edit,
}: {
  record: Data;
  id: string;
  state: string;
  edit: Edit;
}) {
  const [kind, pick] = useState("");
  const notices = applicationList(r.recent_notices);
  const templates = applicationList(r.notice_options);
  const required = Array.isArray(r.template_required)
    ? r.template_required
    : [];
  const base = { tenancy_id: id, version: r.version };
  const departure = r.move_out as Data | undefined;
  const checks = applicationList(r.checklists);
  const inspected = checks.some(
    (c) =>
      c.phase === "MOVE_OUT" &&
      ["SUBMITTED", "ACKNOWLEDGED"].includes(str(c.status)),
  );
  const running = ["ACTIVE", "RENEWAL_PENDING", "TERMINATION_PENDING"].includes(
    state,
  );
  const canGiveNotice =
    running && !!r.customer_ref_id && Array.isArray(r.template_required);
  const complete =
    departure?.status === "INSPECTED" ||
    departure?.status === "SETTLEMENT_PENDING";
  if (!Number.isSafeInteger(r.version)) return null;
  return (
    <>
      {state === "PENDING_MOVE_IN" &&
        edit(
          "TENANCY_MOVE_IN",
          "Record move-in",
          () => base,
          <p>Confirm the tenant has moved in. Occupancy starts now.</p>,
        )}
      {checks.map((c) => (
        <p key={str(c.phase)}>
          {label(str(c.phase))} checklist · {label(str(c.status))}
        </p>
      ))}
      {canGiveNotice &&
        edit(
          "TENANCY_NOTICE",
          "Prepare notice",
          (v) => ({
            ...base,
            stage: "DRAFT",
            notice_type: v.kind,
            summary: v.message.trim(),
            delivery_channel: "PLATFORM",
            ...(v.template ? { template_id: v.template } : {}),
          }),
          <>
            <p>
              Request approval for a draft. Sending it requires a separate
              decision.
            </p>
            <label>
              Notice type
              <select
                name="kind"
                required
                value={kind}
                onChange={(e) => pick(e.target.value)}
              >
                <option value="" disabled>
                  Choose a notice
                </option>
                {[
                  "GENERAL",
                  "RENT_REMINDER",
                  "RENEWAL",
                  "ENTRY",
                  "BREACH",
                  "ARREARS",
                  "RENT_REVIEW",
                  "TERMINATION",
                ].map((v) => (
                  <option
                    key={v}
                    value={v}
                    disabled={
                      required.includes(v) &&
                      !templates.some((t) => t.notice_type === v)
                    }
                  >
                    {label(v)}
                  </option>
                ))}
              </select>
            </label>
            {required.includes(kind) && (
              <label>
                Approved template
                <select name="template" key={kind} defaultValue="" required>
                  <option value="" disabled>
                    Choose a template
                  </option>
                  {templates
                    .filter((t) => t.notice_type === kind)
                    .map((t) => (
                      <option key={str(t.id)} value={str(t.id)}>
                        {str(t.title)} · v{Number(t.version)} · minimum{" "}
                        {Number(t.min_notice_days)} days
                      </option>
                    ))}
                </select>
              </label>
            )}
            {notes("message", "Notice for tenant")}
          </>,
        )}
      {notices.length > 0 && <h4>Recent notices</h4>}
      {notices.map((n) => (
        <div key={str(n.id)} className="listing-summary">
          <strong>
            {label(str(n.notice_type))} · {label(str(n.status))}
          </strong>
          <p>{str(n.summary)}</p>
          {str(n.effective_date) && <p>Effective {str(n.effective_date)}</p>}
          {canGiveNotice &&
            n.can_issue === true &&
            edit(
              "TENANCY_NOTICE",
              "Issue notice",
              () => ({
                ...base,
                notice_type: n.notice_type,
                summary: n.summary,
                stage: "ISSUE",
                notice_id: n.id,
                notice_version: n.version,
                ...(n.template_id ? { template_id: n.template_id } : {}),
              }),
              <p>
                Ask the owner to authorise issuing this exact draft to the
                tenant through the platform.
              </p>,
            )}
        </div>
      ))}
      {state === "TERMINATION_PENDING" && (
        <p>Termination effective {str(r.termination_effective_date)}</p>
      )}
      {(state === "TERMINATION_PENDING" ||
        (state === "ACTIVE" && !!r.end_date)) &&
        edit(
          "TENANCY_MOVE_OUT",
          "Start move-out",
          (v) => ({ ...base, action: "START", move_out_date: v.day }),
          <label>
            Agreed move-out date
            <input
              type="date"
              name="day"
              required
              min={str(
                state === "TERMINATION_PENDING"
                  ? r.termination_effective_date
                  : r.end_date,
              )}
            />
          </label>,
        )}
      {departure && (
        <div className="listing-summary">
          <h4>Move-out · {label(str(departure.status))}</h4>
          <p>
            {str(departure.move_out_date)} ·{" "}
            {departure.keys_returned
              ? "Keys returned"
              : "Key return unconfirmed"}
          </p>
          {typeof departure.return_to_market === "boolean" && (
            <p>
              {departure.return_to_market
                ? "Return to market approved"
                : "Keep off market"}
            </p>
          )}
          {state === "MOVE_OUT_PENDING" && (
            <>
              {["OPEN", "INSPECTION_SCHEDULED"].includes(
                str(departure.status),
              ) && (
                <>
                  {edit(
                    "TENANCY_MOVE_OUT",
                    "Schedule move-out inspection",
                    (v) => ({
                      ...base,
                      action: "SCHEDULE_INSPECTION",
                      move_out_version: departure.version,
                      inspection_at: new Date(v.start).toISOString(),
                    }),
                    field("start", "Visit time", "datetime-local"),
                  )}
                  {inspected ? (
                    edit(
                      "TENANCY_MOVE_OUT",
                      "Complete move-out inspection",
                      () => ({
                        ...base,
                        action: "COMPLETE_INSPECTION",
                        move_out_version: departure.version,
                      }),
                    )
                  ) : (
                    <p>
                      The owner must submit the move-out condition checklist
                      before inspection can be completed.
                    </p>
                  )}
                </>
              )}
              {complete &&
                !departure.keys_returned &&
                edit("TENANCY_MOVE_OUT", "Confirm key return", () => ({
                  ...base,
                  action: "KEYS_RETURNED",
                  move_out_version: departure.version,
                }))}
              {complete &&
                departure.keys_returned === true &&
                edit(
                  "TENANCY_MOVE_OUT",
                  "Complete move-out",
                  (v) => ({
                    ...base,
                    action: "COMPLETE",
                    move_out_version: departure.version,
                    return_to_market: v.market === "RETURN",
                  }),
                  <>
                    <p>
                      The owner must approve this choice. Deposit settlement is
                      checked separately.
                    </p>
                    <label>
                      After move-out
                      <select name="market" required defaultValue="">
                        <option value="" disabled>
                          Choose availability
                        </option>
                        <option value="OFF">Keep off market</option>
                        <option value="RETURN">Return to market</option>
                      </select>
                    </label>
                  </>,
                  true,
                )}
            </>
          )}
        </div>
      )}
    </>
  );
}

function BusinessExit({
  actor,
  id,
  version,
  notice,
  edit,
}: {
  actor: string;
  id: string;
  version: number;
  notice: boolean;
  edit: Edit;
}) {
  const input = useRef<HTMLInputElement>(null),
    ticket = useRef<MediaTicket | null>(null),
    key = useRef("");
  const [status, tell] = useState("");
  return edit(
    notice ? "TENANCY_NOTICE" : "TENANCY_MOVE_OUT",
    notice ? "Propose termination notice" : "End tenancy",
    async (v) => {
      const file = input.current?.files?.[0];
      if (
        !file?.size ||
        file.size > 15 * 1024 * 1024 ||
        !["image/png", "image/jpeg", "application/pdf"].includes(file.type)
      )
        throw new Problem(422, "INVALID_DOCUMENT");
      const media = await scannedMedia(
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
        tenancy_id: id,
        version,
        evidence_refs: [media],
        reason: v.message,
        ...(notice ? { notice_type: "TERMINATION", summary: v.message } : {}),
      };
    },
    <>
      {notes(
        "message",
        notice ? "Reason for notice" : "Reason for ending tenancy",
        "",
        10,
        500,
      )}
      <label>
        {notice ? "Signed notice" : "Handover evidence"}
        <input
          type="file"
          accept="image/png,image/jpeg,application/pdf"
          ref={input}
          required
          onChange={() => {
            key.current = crypto.randomUUID();
            ticket.current = null;
            tell("");
          }}
        />
      </label>
      <p role="status">{status}</p>
    </>,
  );
}
