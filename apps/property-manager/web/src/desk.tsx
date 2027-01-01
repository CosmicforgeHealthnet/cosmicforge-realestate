import { matchesPayout } from "./payout";
import { CursorPanel } from "./ui";
import { DeliveryHistory } from "./delivery";
import { ControlChoices, controls } from "./controls";
import { InspectionStart } from "./inspectionStart";
import { DownloadVisit } from "./field";
import { Procurement } from "./procurement";
import {
  PublicProfile,
  PackageHistory,
  Area as ServiceRegion,
  Capacity,
} from "./catalogue";
import { Templates, Conversations } from "./coordination";
import { Custody, Trust, TaskActions, Reconcile } from "./custody";
import { SourceOffers, QuoteDetail } from "./mandates";
import {
  applicationTools,
  ListingSummary,
  publication,
  propertyTools,
  practitioner,
  recordTools,
  recordFacts,
  SourceReceipt,
  EstateTerms,
  review,
} from "./propertyActions";
import { Reports } from "./reports";
import { AccountSettings } from "./security";
import { Professionals } from "./professionals";
import { useState, useRef, type ReactNode } from "react";
import { ArrowLeft, ChevronRight, ShieldCheck } from "lucide-react";
import { Loading, StepUp, Row, Rows, Panel, Action, type Context } from "./ui";
import {
  call,
  Problem,
  useRead,
  label,
  date,
  money,
  priceFormula,
} from "./api";
import { execute, uncertain, acknowledge } from "./intent";
import { Evidence } from "./evidence";
import type { Operations, Result } from "./models";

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
    [term, search] = useState(""),
    [page, move] = useState(0),
    [source, choose] = useState("");
  const { workspace, go } = ctx;
  const args = {
    query: {
      firm_id: workspace || undefined,
      freshness: filter,
      q: term || undefined,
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
    return <Mandate key={id} item={item} ctx={ctx} />;
  }
  return (
    <>
      {!workspace && <SourceOffers ctx={ctx} />}
      <section className="actions">
        <form
          role="search"
          className="actions"
          onSubmit={(e) => {
            e.preventDefault();
            search(q.trim());
            move(0);
          }}
        >
          <label>
            Property or mandate reference
            <input
              type="search"
              maxLength={36}
              value={q}
              onChange={(e) => set(e.target.value)}
            />
          </label>
          <button type="submit">Search</button>
          {term && (
            <button
              type="button"
              onClick={() => {
                set("");
                search("");
                move(0);
              }}
            >
              Clear search
            </button>
          )}
        </form>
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
              {d.total} {d.total === 1 ? "mandate" : "mandates"} · Page{" "}
              {page + 1}
              {term && " · Matching " + term}
            </p>
            <Rows items={d.items}>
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
type Assignment = Result<"P167">["items"][number];

type Values = Record<string, string>;
const requestReason = (
  <label>
    Reason
    <textarea name="reason" maxLength={500} required minLength={3} />
  </label>
);
const textOf = (row: Record<string, unknown>, ...keys: string[]) => {
  for (const key of keys) {
    const v = row[key];
    if (typeof v === "string" && v.trim()) return v;
  }
  return "";
};
function SavedFinding({ operation }: { operation: Record<string, unknown> }) {
  const values = operation.payload;
  if (!values || typeof values !== "object" || Array.isArray(values))
    return null;
  const fields = values as Record<string, unknown>;
  const finding = textOf(fields, "result", "kind"),
    note = textOf(fields, "note"),
    reading = textOf(fields, "value");
  return (
    <>
      {finding && (
        <p>
          <b>Saved finding</b> · {label(finding)}
        </p>
      )}
      {reading && (
        <p>
          <b>Reading</b> · {reading}
        </p>
      )}
      {note && <blockquote>{note}</blockquote>}
    </>
  );
}
function RepairUpdates({
  record: r,
}: {
  record: Result<"P127">["items"][number];
}) {
  const { job, warranty } = r;
  return (
    <>
      <p>
        {[
          r.category && label(r.category),
          r.priority && label(r.priority) + " priority",
          r.responsibility && "Responsibility · " + label(r.responsibility),
        ]
          .filter(Boolean)

          .join(" · ")}
      </p>
      {r.description && <p>{r.description}</p>}
      {job && (
        <section aria-label="Assigned repair">
          <Row
            title="Assigned work"
            state={job.status}
            sub={
              money(job.amount_minor, job.currency) +
              " · " +
              label(job.payment_collection)
            }
          />
          <p>Rework requests · {job.rework_count}</p>
          {job.payment_status ? (
            <p>
              Payment · {label(job.payment_status)} ·{" "}
              {money(job.paid_minor, job.currency)} recorded
            </p>
          ) : (
            <p>Payment has not been confirmed.</p>
          )}
          {job.events.length > 0 && (
            <details open={r.status === "COMPLETION_REVIEW"}>
              <summary>Recent work updates</summary>
              {job.events.map((e, i) => (
                <div key={i}>
                  <Row
                    title={label(e.event_type)}
                    sub={label(e.source) + " · " + date(e.occurred_at)}
                  />
                  {e.note && <p>{e.note}</p>}
                  {e.evidence_media_ids.length > 0 && (
                    <small>
                      Evidence files · {e.evidence_media_ids.length}
                    </small>
                  )}
                </div>
              ))}
            </details>
          )}
        </section>
      )}
      {warranty && (
        <Row
          title="Workmanship warranty"
          state={warranty.status}
          sub={warranty.starts_on + " – " + warranty.ends_on}
        />
      )}
    </>
  );
}
function OperationsDesk({ x, ctx }: { x: Assignment; ctx: Context }) {
  const source = x.mandate_source as "OWNER" | "BUSINESS";
  const owner = source === "OWNER",
    query = { mandate_id: x.mandate_id, mandate_source: source };
  const list = useRead("P057", { query }, ctx.epoch);
  const [view, setView] = useState("");
  const [positions, setPositions] = useState<string[]>([]);
  function choose(next: string) {
    setPositions([]);
    setView(next);
  }
  const cursor = positions.at(-1);
  const pager =
    view === "P258" ? {} : { limit: 25, ...(cursor ? { cursor } : {}) };
  const [approval, show] = useState("");
  const [revision, recheck] = useState(0);
  const [search, findProfessional] = useState<
    Pick<Operations["P227"]["query"], "profession" | "region" | "language">
  >({});
  const [quoteFor, compare] = useState("");
  const [reservation, chooseRoom] = useState("");
  if (!list.data) return <Loading {...list} />;
  const registry = list.data.items;
  const can = (action: string) => registry.some((a) => a.action === action);
  const dispatch = async (
    action: string,
    payload: Record<string, unknown>,
    key: string,
    approval_request_id?: string,
  ) => {
    const c = await execute(
      ctx.me.id,
      { ...query, action, payload, approval_request_id },
      key,
    );
    ctx.go("inbox/" + c.id);
  };
  const edit = (
    a: string,
    name: string,
    payload: (
      v: Values,
    ) => Record<string, unknown> | Promise<Record<string, unknown>>,
    fields?: ReactNode,
    approvalRequired = false,
  ) => {
    const rule = registry.find((r) => r.action === a);
    if (!rule) return null;
    const needs = rule.approval === "ALWAYS" || approvalRequired;
    const canRefer =
      rule.approval === "ABOVE_LIMIT" &&
      a !== "HOTEL_NIGHT_AUDIT_ACTION" &&
      !(owner && a === "MAINTENANCE_APPROVE");
    return (
      <details key={a + name}>
        <summary
          data-guide={a === "MAINTENANCE_CREATE" ? "maintenance" : undefined}
        >
          {name}
        </summary>
        {(rule.mfa || !!rule.mfa_when || (!owner && rule.business_mfa)) && (
          <p>Confirm your identity above first.</p>
        )}
        <Action
          name={needs ? "Request approval" : name}
          confirm
          done={() => {}}
          run={async (v, key) => {
            const values = await payload(v);
            if (!needs && !v.seekApproval) return dispatch(a, values, key);
            const value = values.amount_minor ?? values.rent_minor;
            const code = values.currency ?? v.currency;
            show("");
            const r = await call("P019", {
              key,
              body: {
                ...query,
                action: a,
                payload: values,
                ...(typeof value === "number" && typeof code === "string"
                  ? { amount_minor: value, currency: code }
                  : {}),
                summary: v.approvalNote,
              },
            });
            show(r.id);
          }}
        >
          {fields}
          {canRefer && (
            <label>
              <input type="checkbox" name="seekApproval" />
              Seek approval first if the cost exceeds your authority
            </label>
          )}
          {(needs || canRefer) && (
            <label>
              Summary for the owner
              <textarea
                name="approvalNote"
                minLength={3}
                maxLength={500}
                required={needs}
              />
            </label>
          )}
        </Action>
      </details>
    );
  };
  const tools = { edit, owner, x, minor: feeValue, actor: ctx.me.id };
  const tabs = [
    ["P126", "Listings", "LISTING", "listings"],
    ["P267", "Viewings", "VIEWING", "viewings"],
    ["P012", "Applications", "APPLICATION", "applications"],
    ["P260", "Tenancies", "TENANCY", "tenancies"],
    ["P127", "Maintenance", "MAINTENANCE", "maintenance"],

    ["P125", "Land", "LAND", "land"],
    ["P045", "Commercial", "COMMERCIAL", "commercial"],
    ["P247", "Sales", "SALE", "sales"],
    [
      "P183",
      "Professional visits",
      "PROFESSIONAL",
      "professional-appointments",
    ],
    ["P246", "Reservations", owner ? "SHORTLET" : "HOTEL", "reservations"],
    ["P107", "Guest requests", "HOTEL", "guest-requests"],
    ["P113", "Housekeeping", "HOTEL", "housekeeping-tasks"],
    ["P145", "Night audits", "HOTEL", "night-audits"],
    ["P061", "Deposits", "TENANCY", "deposit-obligations"],
    ["P237", "Rent", "TENANCY", "rent-obligations"],
    ["P258", "Supply handovers", "SUPPLY", "supply-handovers"],
  ] as const;
  const views = list.data.record_views;
  const available = tabs.filter(([, , category, path]) =>
    views
      ? views.includes(path)
      : registry.some(
          (a) => a.category === category || a.action.startsWith(category + "_"),
        ),
  );
  const offers = owner && view === "offers" && can("SALE_OFFER");
  const orders = view === "orders" && !owner;
  const budgets =
    view === "budgets" && owner && can("COMMERCIAL_SERVICE_CHARGE");
  const rooms = view === "rooms" && !owner && can("HOTEL_ROOM_STATUS");
  const active = (offers || rooms || orders || budgets ? tabs : available).find(
    ([op]) =>
      op ===
      (offers
        ? "P247"
        : rooms
          ? "P246"
          : orders
            ? "P127"
            : budgets
              ? "P045"
              : view),
  );
  const control = controls.find(
    ([id, code]) => owner && id === view && can(code),
  );
  const approvalId = approval;
  return (
    <section>
      <h2>Manage this property</h2>
      {!registry.length && !available.length ? (
        <p>
          No delegated actions available. Refresh your authority or check your
          assignment.
        </p>
      ) : (
        <>
          {registry.length > 0 && <StepUp />}
          <Procurement {...tools} ctx={ctx} can={can} />
          {edit(
            "MAINTENANCE_CREATE",
            "Request maintenance",
            (v) =>
              owner
                ? {
                    title: v.title,
                    description: v.description,
                    category: v.category,
                    priority: v.priority,
                  }
                : {
                    title: v.title,
                    reason: v.description,
                    kind: v.kind,
                  },
            <>
              <label>
                Issue
                <input required name="title" minLength={3} maxLength={160} />
              </label>
              <label>
                Describe the problem
                <textarea required name="description" maxLength={1500} />
              </label>
              {owner && (
                <label>
                  Trade
                  <select name="category">
                    {[
                      "PLUMBING",
                      "ELECTRICAL",
                      "MASONRY",
                      "CARPENTRY",
                      "PAINTING",
                    ].map((k) => (
                      <option key={k} value={k}>
                        {label(k)}
                      </option>
                    ))}
                  </select>
                </label>
              )}
              {owner ? (
                <label>
                  Priority
                  <select name="priority">
                    {["NORMAL", "LOW", "HIGH", "EMERGENCY"].map((k) => (
                      <option key={k} value={k}>
                        {label(k)}
                      </option>
                    ))}
                  </select>
                </label>
              ) : (
                <label>
                  Request type
                  <select name="kind">
                    {[
                      "CORRECTIVE",
                      "INSPECTION_FINDING",
                      "SAFETY",
                      "GUEST_REQUEST",
                      "QUALITY_ISSUE",
                    ].map((k) => (
                      <option key={k} value={k}>
                        {label(k)}
                      </option>
                    ))}
                  </select>
                </label>
              )}
            </>,
          )}
          {["LAND_INSPECT", "COMMERCIAL_INSPECT"].map((a) =>
            edit(
              a,
              a === "LAND_INSPECT"
                ? "Record a land inspection"
                : "Record a commercial inspection",
              (v) => ({ observations: v.notes }),
              <label>
                Observations
                <textarea required minLength={5} name="notes" />
              </label>,
            ),
          )}
          {edit(
            "LAND_ISSUE_REPORT",
            "Report encroachment",
            (v) => ({ issue_type: "ENCROACHMENT", description: v.description }),
            <label>
              Describe the encroachment
              <textarea required name="description" />
            </label>,
          )}
          {edit(
            "COMMERCIAL_FIT_OUT",
            "Request a fit-out",
            (v) => ({ scope: v.scope }),
            <label>
              Proposed work
              <textarea required name="scope" />
            </label>,
          )}
          {propertyTools(
            tools,
            registry
              .map((r) => r.action)
              .filter((k) => k !== "OWNER_APPROVAL_REQUEST"),
          )}
          {!owner && available.some((t) => t[2] === "HOTEL") && (
            <p>
              The organisation handles check-in, checkout and booking changes at
              its front desk.
            </p>
          )}
          {owner && can("PROFESSIONAL_REQUEST") && (
            <details
              onToggle={(e) =>
                choose(e.currentTarget.open ? "practitioners" : "")
              }
              open={view === "practitioners"}
            >
              <summary>Find a professional for a visit</summary>
              {view === "practitioners" && (
                <>
                  <form
                    onSubmit={(e) => {
                      e.preventDefault();
                      const f = new FormData(e.currentTarget);
                      findProfessional({
                        profession: (String(f.get("profession")).trim() ||
                          undefined) as Operations["P227"]["query"]["profession"],
                        region:
                          String(f.get("region")).trim().toUpperCase() ||
                          undefined,
                        language:
                          String(f.get("language")).trim().toLowerCase() ||
                          undefined,
                      });
                    }}
                  >
                    <label>
                      Profession
                      <select name="profession">
                        <option value="">All professions</option>
                        {[
                          "VALUER",
                          "SURVEYOR",
                          "LAWYER",
                          "INSPECTOR",
                          "ARCHITECT",
                          "ENGINEER",
                          "AUDITOR",
                          "QUANTITY_SURVEYOR",
                          "PRINCIPAL_CONTRACTOR",
                        ].map((v) => (
                          <option key={v} value={v}>
                            {label(v)}
                          </option>
                        ))}
                      </select>
                    </label>
                    <label>
                      Region
                      <input
                        name="region"
                        placeholder="NG-LA"
                        pattern="[a-zA-Z]{2}(-[a-zA-Z0-9]{1,3})?"
                      />
                    </label>
                    <label>
                      Language code
                      <input
                        name="language"
                        placeholder="en"
                        pattern="[a-zA-Z]{2}"
                      />
                    </label>
                    <button>Search directory</button>
                    <small>
                      Up to 20 verified professionals. Narrow your search by
                      region or language.
                    </small>
                  </form>
                  <Panel
                    ctx={ctx}
                    op="P227"
                    title="Available professionals"
                    args={{ query: { ...query, ...search } }}
                  >
                    {(d) =>
                      d.mandate_id === x.mandate_id ? (
                        <Rows items={d.items}>
                          {(r) => practitioner(edit, r)}
                        </Rows>
                      ) : (
                        <p role="alert">Cannot confirm this assignment.</p>
                      )
                    }
                  </Panel>
                </>
              )}
            </details>
          )}
          <div className="actions">
            {!owner && can("HOTEL_ROOM_STATUS") && (
              <button
                aria-pressed={rooms}
                className={rooms ? "primary" : "secondary"}
                onClick={() => choose(rooms ? "" : "rooms")}
              >
                Room status
              </button>
            )}
            {owner && can("COMMERCIAL_SERVICE_CHARGE") && (
              <button
                aria-pressed={budgets}
                className={budgets ? "primary" : "secondary"}
                onClick={() => choose(budgets ? "" : "budgets")}
              >
                Service charges
              </button>
            )}
            {!owner && available.some(([op]) => op === "P127") && (
              <button
                aria-pressed={orders}
                className={orders ? "primary" : "secondary"}
                onClick={() => choose(orders ? "" : "orders")}
              >
                Work orders
              </button>
            )}
            {owner &&
              controls.map(
                ([key, code, title]) =>
                  can(code) && (
                    <button
                      key={key}
                      aria-pressed={key === view}
                      className={key === view ? "primary" : "secondary"}
                      onClick={() => choose(key === view ? "" : key)}
                    >
                      {title}
                    </button>
                  ),
              )}
            {owner && can("SALE_OFFER") && (
              <button
                aria-pressed={offers}
                className={offers ? "primary" : "secondary"}
                onClick={() => choose(offers ? "" : "offers")}
              >
                Buyer offers
              </button>
            )}
            {available.map(([ref, name]) => (
              <button
                key={ref}
                aria-pressed={ref === view}
                className={ref === view ? "primary" : "secondary"}
                onClick={() => choose(ref === view ? "" : ref)}
              >
                {name}
              </button>
            ))}
          </div>
          {control && (
            <Panel
              key={view}
              op="P290"
              title={control[2]}
              ctx={ctx}
              args={{
                query: {
                  ...query,
                  mandate_source: "OWNER",
                  control: control[0],
                },
              }}
            >
              {(d) =>
                d.control === view &&
                d.mandate_source === "OWNER" &&
                d.mandate_id === x.mandate_id &&
                d.property_id === x.property_id ? (
                  <ControlChoices
                    data={d}
                    edit={edit}
                    actor={ctx.me.id}
                    minor={feeValue}
                  />
                ) : (
                  <p role="alert">
                    This information doesn’t match the assignment. Refresh the
                    property.
                  </p>
                )
              }
            </Panel>
          )}
          {active && (
            <Panel
              key={view + ":" + cursor}
              ctx={ctx}
              op={active[0]}
              args={{
                query: offers
                  ? {
                      ...query,
                      ...pager,
                      mandate_source: "OWNER" as const,
                      section: "OFFERS" as const,
                    }
                  : rooms
                    ? { ...query, room_view: "ROOMS" as const }
                    : budgets
                      ? { ...query, ...pager, section: "BUDGETS" as const }
                      : orders
                        ? {
                            ...query,
                            ...pager,
                            record_kind: "WORK_ORDER" as const,
                          }
                        : { ...query, ...pager },
              }}
              title={
                offers
                  ? "Buyer offers"
                  : rooms
                    ? "Room status"
                    : orders
                      ? "Work orders"
                      : budgets
                        ? "Approved service charge budgets"
                        : active[1]
              }
            >
              {(d) => {
                if (
                  d.property_id !== x.property_id ||
                  d.mandate_id !== query.mandate_id ||
                  d.mandate_source !== source
                )
                  return (
                    <p role="alert">
                      The source did not confirm this property.
                    </p>
                  );
                const next =
                  "page" in d && d.page?.has_more ? d.page.next_cursor : null;
                return (
                  <>
                    {(positions.length > 0 || next) && (
                      <div
                        role="group"
                        aria-label="Property record pages"
                        className="actions"
                      >
                        <button
                          disabled={!positions.length}
                          onClick={() => setPositions(positions.slice(0, -1))}
                        >
                          Previous page
                        </button>
                        <span role="status">Page {positions.length + 1}</span>
                        <button
                          disabled={!next}
                          onClick={() => {
                            if (next) setPositions([...positions, next]);
                          }}
                        >
                          Next page
                        </button>
                      </div>
                    )}
                    <Rows<(typeof d.items)[number]> items={d.items}>
                      {(r) => {
                        const id = textOf(
                          r,
                          "id",
                          "reservation_id",
                          "booking_id",
                          "appointment_id",
                          "sale_id",
                          "obligation_id",
                          "audit_id",
                          "guest_request_id",
                          "handover_id",
                          "listing_id",
                          "viewing_id",
                          "application_id",
                          "tenancy_id",
                          "request_id",
                        );
                        const state = textOf(r, "status", "state");
                        const dateValue = textOf(r, "starts_at", "created_at");
                        const recordVersion =
                          "version" in r ? r.version : undefined;
                        const version = Number.isSafeInteger(recordVersion)
                          ? { version: recordVersion }
                          : {};
                        const target = active[0];
                        if (!id) return null;
                        return (
                          <article key={id}>
                            <Row
                              title={
                                textOf(
                                  r,
                                  "title",
                                  "name",
                                  "summary",
                                  "description",
                                  "reference",
                                ) || active[1] + " · " + short(id)
                              }
                              state={state}
                              sub={dateValue ? date(dateValue) : short(id)}
                            />
                            {recordFacts(r)}
                            {["P061", "P113", "P237", "P258"].includes(
                              target,
                            ) && <SourceReceipt r={r} />}
                            {(target === "P045" || target === "P125") && (
                              <EstateTerms r={r} />
                            )}
                            {target === "P127" && owner && (
                              <RepairUpdates
                                record={r as Result<"P127">["items"][number]}
                              />
                            )}
                            {target === "P126" && owner && (
                              <ListingSummary r={r} />
                            )}
                            {recordTools(tools, target, r, id, state)}
                            {target === "P246" &&
                              !rooms &&
                              !owner &&
                              can("HOTEL_ROOM_ASSIGN") &&
                              ["CONFIRMED", "CHECKED_IN"].includes(state) &&
                              Number.isSafeInteger(recordVersion) && (
                                <>
                                  <p>
                                    {textOf(r, "date_from")} –{" "}
                                    {textOf(r, "date_to")}
                                  </p>
                                  <button
                                    onClick={() =>
                                      chooseRoom(reservation === id ? "" : id)
                                    }
                                    aria-expanded={reservation === id}
                                  >
                                    Find a room
                                  </button>
                                  {reservation === id && (
                                    <Panel
                                      op="P246"
                                      ctx={ctx}
                                      args={{
                                        query: {
                                          ...query,
                                          room_view: "OPTIONS",
                                          reservation_id: id,
                                        },
                                      }}
                                      title="Compatible rooms"
                                    >
                                      {(d) =>
                                        d.property_id === x.property_id &&
                                        d.mandate_id === query.mandate_id &&
                                        d.mandate_source === "BUSINESS" ? (
                                          <Rows
                                            items={d.items.filter(
                                              (y) =>
                                                y.reservation_id === id &&
                                                y.reservation_version ===
                                                  recordVersion &&
                                                y.record ===
                                                  "ASSIGNMENT_OPTION" &&
                                                [
                                                  "VACANT_CLEAN",
                                                  "INSPECTED",
                                                ].includes(
                                                  textOf(y, "state"),
                                                ) &&
                                                typeof y.room_id === "string" &&
                                                typeof y.reservation_room_id ===
                                                  "string" &&
                                                Number.isSafeInteger(y.slot) &&
                                                Number.isSafeInteger(
                                                  y.room_status_version,
                                                ),
                                            )}
                                          >
                                            {(y) => (
                                              <div
                                                key={[
                                                  y.room_id,
                                                  y.reservation_room_id,
                                                  y.slot,
                                                ].join(".")}
                                              >
                                                <p>
                                                  {textOf(y, "room_code")} ·{" "}
                                                  {textOf(y, "date_from")} –{" "}
                                                  {textOf(y, "date_to")} ·{" "}
                                                  {label(textOf(y, "state"))}
                                                </p>
                                                {edit(
                                                  "HOTEL_ROOM_ASSIGN",
                                                  "Assign " +
                                                    textOf(
                                                      y,
                                                      "name",
                                                      "room_code",
                                                    ) +
                                                    " · slot " +
                                                    String(y.slot),
                                                  (v) => ({
                                                    reservation_id: id,
                                                    reservation_version:
                                                      recordVersion,
                                                    reservation_room_id:
                                                      y.reservation_room_id,
                                                    room_status_version:
                                                      y.room_status_version,
                                                    room_id: y.room_id,
                                                    slot: y.slot,
                                                    reason: v.reason,
                                                  }),
                                                  requestReason,
                                                )}
                                              </div>
                                            )}
                                          </Rows>
                                        ) : (
                                          <p role="alert">
                                            Refresh the reservation before
                                            assigning a room.
                                          </p>
                                        )
                                      }
                                    </Panel>
                                  )}
                                </>
                              )}
                            {target === "P126" && (
                              <>
                                {state === "PUBLISHED" &&
                                  edit(
                                    "LISTING_PAUSE",
                                    "Pause listing",
                                    () => ({
                                      listing_id: id,
                                      ...version,
                                      reason_code: "VIEWINGS_FULL",
                                    }),
                                    <p>
                                      Pause because all viewing slots are full.
                                    </p>,
                                  )}
                                {[
                                  "PAUSED",
                                  "DRAFT",
                                  "READY",
                                  "READY_FOR_REVIEW",
                                ].includes(state) &&
                                  (owner
                                    ? !!publication(r) && !!version.version
                                    : !!version.version) &&
                                  edit(
                                    "LISTING_PUBLISH",
                                    "Submit for publication",
                                    () => ({
                                      listing_id: id,
                                      ...version,
                                      ...(owner ? publication(r) : {}),
                                    }),
                                  )}
                                {edit(
                                  "LISTING_AVAILABILITY_CONFIRM",
                                  "Confirm availability",
                                  () => ({ listing_id: id, ...version }),
                                )}
                                {edit(
                                  "VIEWING_CREATE",
                                  owner
                                    ? "Offer a viewing slot"
                                    : "Arrange a viewing",
                                  (v) => ({
                                    listing_id: id,
                                    starts_at: new Date(v.start).toISOString(),
                                    ends_at: new Date(
                                      new Date(v.start).getTime() + 3600000,
                                    ).toISOString(),
                                    ...(owner
                                      ? {
                                          capacity: Number(v.capacity),
                                          mode: "PHYSICAL",
                                        }
                                      : {
                                          prospect_reference: v.prospect.trim(),
                                          kind: v.kind,
                                        }),
                                  }),
                                  <>
                                    <label>
                                      One-hour visit · local start
                                      <input
                                        type="datetime-local"
                                        name="start"
                                        required
                                      />
                                    </label>
                                    {owner ? (
                                      <label>
                                        Places
                                        <input
                                          type="number"
                                          min={1}
                                          max={20}
                                          name="capacity"
                                          required
                                        />
                                      </label>
                                    ) : (
                                      <>
                                        <label>
                                          Lead reference
                                          <input
                                            required
                                            minLength={3}
                                            maxLength={300}
                                            name="prospect"
                                          />
                                        </label>
                                        <p>
                                          Use the assigned reference. Omit
                                          personal details.
                                        </p>
                                        <label>
                                          Format
                                          <select name="kind">
                                            <option value="IN_PERSON">
                                              In person
                                            </option>
                                            <option value="VIRTUAL">
                                              Virtual
                                            </option>
                                          </select>
                                        </label>
                                      </>
                                    )}
                                  </>,
                                )}
                              </>
                            )}
                            {target === "P267" && (
                              <>
                                {state === "REQUESTED" &&
                                  edit(
                                    "VIEWING_CONFIRM",
                                    "Confirm viewing",
                                    () => ({ viewing_id: id, ...version }),
                                  )}
                                {["REQUESTED", "CONFIRMED"].includes(state) && (
                                  <>
                                    {edit(
                                      "VIEWING_CANCEL",
                                      "Cancel viewing",
                                      (v) => ({
                                        viewing_id: id,
                                        ...version,
                                        reason: owner
                                          ? label(v.reason_code)
                                          : v.reason,
                                        ...(owner
                                          ? { reason_code: v.reason_code }
                                          : {}),
                                      }),
                                      owner ? (
                                        <label>
                                          Reason for cancellation
                                          <select
                                            required
                                            name="reason_code"
                                            defaultValue=""
                                          >
                                            <option value="" disabled>
                                              Choose a reason
                                            </option>
                                            {[
                                              "OWNER_UNAVAILABLE",
                                              "PROPERTY_UNAVAILABLE",
                                              "SAFETY_CONCERN",
                                              "CUSTOMER_REQUEST",
                                              "DUPLICATE",
                                              "OTHER",
                                            ].map((v) => (
                                              <option key={v} value={v}>
                                                {label(v)}
                                              </option>
                                            ))}
                                          </select>
                                        </label>
                                      ) : (
                                        requestReason
                                      ),
                                    )}
                                    {edit(
                                      "VIEWING_RESCHEDULE",
                                      "Reschedule visit",
                                      (v) => ({
                                        viewing_id: id,
                                        ...version,
                                        ends_at: new Date(
                                          new Date(v.start).getTime() + 3600000,
                                        ).toISOString(),
                                        starts_at: new Date(
                                          v.start,
                                        ).toISOString(),
                                      }),
                                      <label>
                                        New local start · one hour
                                        <input
                                          type="datetime-local"
                                          name="start"
                                          required
                                        />
                                      </label>,
                                    )}
                                  </>
                                )}
                                {state === "CONFIRMED" &&
                                  edit(
                                    "VIEWING_ATTEND",
                                    "Check in visitor",
                                    (v) => ({
                                      viewing_id: id,
                                      ...version,
                                      ...(v.code
                                        ? { access_code: v.code }
                                        : {}),
                                    }),
                                    <label>
                                      {"access_code_issued" in r &&
                                      r.access_code_issued === true
                                        ? "Visitor code"
                                        : "Visitor code if issued"}
                                      <input
                                        name="code"
                                        required={
                                          "access_code_issued" in r &&
                                          r.access_code_issued === true
                                        }
                                        type="password"
                                        inputMode="numeric"
                                        pattern="[0-9]{6}"
                                        autoComplete="off"
                                      />
                                    </label>,
                                  )}
                                {["CHECKED_IN", "ATTENDED"].includes(state) &&
                                  edit(
                                    "VIEWING_COMPLETE",
                                    "Record completed visit",
                                    () => ({
                                      viewing_id: id,
                                      ...version,
                                      outcome: "COMPLETED",
                                    }),
                                  )}
                              </>
                            )}
                            {target === "P012" &&
                              applicationTools(tools, r, id, state)}
                            {target === "P127" && !owner && !orders && (
                              <p>
                                Use Work orders to compare and recommend vendor
                                quotes.
                              </p>
                            )}
                            {target === "P127" && (owner || orders) && (
                              <>
                                <button
                                  onClick={() =>
                                    compare(quoteFor === id ? "" : id)
                                  }
                                >
                                  Compare quotes
                                </button>
                                {quoteFor === id && (
                                  <Panel
                                    op="P128"
                                    ctx={ctx}
                                    args={{
                                      query: { ...query, request_id: id },
                                    }}
                                    title="Quotes for this request"
                                  >
                                    {(q) =>
                                      q.mandate_id === query.mandate_id &&
                                      q.request_id === id &&
                                      q.source === source.toLowerCase() ? (
                                        <Rows items={q.quotes}>
                                          {(offer) => (
                                            <div key={offer.id}>
                                              <Row
                                                title={offer.provider}
                                                state={
                                                  offer.expired
                                                    ? "EXPIRED"
                                                    : offer.status
                                                }
                                                sub={
                                                  offer.amount_minor === null
                                                    ? "Amount unavailable"
                                                    : money(
                                                        offer.amount_minor,
                                                        offer.currency,
                                                      )
                                                }
                                              />
                                              <p>
                                                {offer.scope ||
                                                  label(
                                                    offer.labour_material_breakdown,
                                                  )}
                                              </p>
                                              <p>
                                                {offer.warranty_days !== null &&
                                                  offer.warranty_days +
                                                    " days of warranty · "}
                                                {offer.valid_until &&
                                                  "Valid to " +
                                                    date(offer.valid_until)}
                                              </p>
                                              {offer.flags?.map((flag) => (
                                                <p key={flag}>{label(flag)}</p>
                                              ))}
                                              {owner &&
                                                state === "APPROVAL_PENDING" &&
                                                !offer.expired &&
                                                offer.status === "SUBMITTED" &&
                                                offer.source ===
                                                  "ARTISAN_SERVICE" &&
                                                offer.provider_ref &&
                                                offer.amount_minor !== null &&
                                                Number.isSafeInteger(
                                                  offer.amount_minor,
                                                ) &&
                                                offer.amount_minor >= 0 &&
                                                /^[A-Z]{3}$/.test(
                                                  offer.currency,
                                                ) && (
                                                  <>
                                                    {[
                                                      "MAINTENANCE_APPROVE",
                                                      "MAINTENANCE_ASSIGN",
                                                    ].filter(can).length >
                                                      0 && (
                                                      <p>
                                                        Either choice commits
                                                        the quoted cost through
                                                        platform payment. If the
                                                        cost exceeds your limit,
                                                        recommend the quote for
                                                        owner review.
                                                      </p>
                                                    )}
                                                    {[
                                                      "MAINTENANCE_APPROVE",
                                                      "MAINTENANCE_ASSIGN",
                                                    ].map((code) =>
                                                      edit(
                                                        code,
                                                        (code ===
                                                        "MAINTENANCE_APPROVE"
                                                          ? "Approve quote from "
                                                          : "Assign work to ") +
                                                          offer.provider +
                                                          " · " +
                                                          money(
                                                            offer.amount_minor!,
                                                            offer.currency,
                                                          ),
                                                        (v) => ({
                                                          request_id: id,
                                                          ...(owner
                                                            ? version
                                                            : {}),
                                                          quote_id: offer.id,
                                                          ...(code ===
                                                          "MAINTENANCE_ASSIGN"
                                                            ? {
                                                                provider_id:
                                                                  offer.provider_ref,
                                                              }
                                                            : {
                                                                decision:
                                                                  "APPROVE",
                                                              }),
                                                          payment_collection:
                                                            "PLATFORM",
                                                          amount_minor:
                                                            offer.amount_minor,
                                                          currency:
                                                            offer.currency,
                                                          note: v.reason,
                                                        }),
                                                        requestReason,
                                                      ),
                                                    )}
                                                  </>
                                                )}
                                              {!offer.expired &&
                                                offer.status ===
                                                  (owner
                                                    ? "SUBMITTED"
                                                    : "RECEIVED") &&
                                                edit(
                                                  "MAINTENANCE_QUOTE_RECOMMEND",
                                                  "Recommend quote",
                                                  (v) => ({
                                                    request_id: id,
                                                    ...(owner ? version : {}),
                                                    quote_id: offer.id,
                                                    note: v.reason,
                                                  }),
                                                  requestReason,
                                                )}
                                            </div>
                                          )}
                                        </Rows>
                                      ) : (
                                        <p>
                                          The source did not confirm this
                                          request.
                                        </p>
                                      )
                                    }
                                  </Panel>
                                )}
                                {state === (owner ? "TRIAGED" : "DRAFT") &&
                                  edit(
                                    "MAINTENANCE_QUOTE_REQUEST",
                                    "Request quotes",
                                    () => ({
                                      request_id: id,
                                      ...(owner ? version : {}),
                                      ...(owner
                                        ? { sourcing: "PLATFORM" }
                                        : {}),
                                    }),
                                  )}
                                {owner && state === "COMPLETION_REVIEW" && (
                                  <>
                                    {edit(
                                      "MAINTENANCE_REWORK",
                                      "Request rework",
                                      (v) => ({
                                        request_id: id,
                                        ...(owner ? version : {}),
                                        reason: v.reason,
                                      }),
                                      requestReason,
                                    )}
                                    {edit(
                                      "MAINTENANCE_COMPLETE",
                                      "Accept work and request payment",
                                      () => ({
                                        request_id: id,
                                        ...(owner ? version : {}),
                                        decision: "ACCEPT",
                                      }),
                                      <p>
                                        Acceptance starts the warranty and
                                        requests payment for platform work.
                                      </p>,
                                    )}
                                    {edit(
                                      "MAINTENANCE_COMPLETE",
                                      "Dispute completion",
                                      (v) => ({
                                        request_id: id,
                                        ...(owner ? version : {}),
                                        decision: "DISPUTE",
                                        note: v.reason,
                                      }),
                                      requestReason,
                                    )}
                                  </>
                                )}
                                {orders && state === "QUOTED" && (
                                  <p>
                                    Organisation staff must approve this work
                                    order before assignment.
                                  </p>
                                )}
                              </>
                            )}
                          </article>
                        );
                      }}
                    </Rows>
                  </>
                );
              }}
            </Panel>
          )}
          {registry.some(
            (a) =>
              ["ALWAYS", "ABOVE_LIMIT"].includes(a.approval) ||
              (owner && a.action === "TENANCY_MOVE_OUT"),
          ) && (
            <Panel
              ctx={ctx}
              key={approvalId + ":" + revision}
              op="P018"
              title="Owner decisions"
              args={{ query: { mandate_id: x.mandate_id } }}
            >
              {(d) => (
                <Rows
                  items={d.items.filter(
                    (r) => r.mandate_source === source && can(r.action),
                  )}
                >
                  {(r) => (
                    <Row
                      key={r.id}
                      title={r.summary}
                      sub={label(r.action)}
                      state={r.state}
                      open={() => show(r.id)}
                    />
                  )}
                </Rows>
              )}
            </Panel>
          )}
          {approvalId && (
            <Panel
              ctx={ctx}
              key={approvalId + ":" + revision}
              op="P020"
              title="Latest approval"
              args={{ path: { approval_request_id: approvalId } }}
            >
              {(a) => {
                if (
                  a.id !== approvalId ||
                  a.mandate_source !== source ||
                  a.mandate_id !== x.mandate_id ||
                  !can(a.action)
                )
                  return null;
                const payload = a.payload as Record<string, unknown>;
                return (
                  <>
                    <Row
                      title={a.summary}
                      state={a.state}
                      sub={label(a.action)}
                    />
                    {["REQUESTED", "PENDING"].includes(a.state) && (
                      <Action
                        name="Withdraw request"
                        confirm
                        done={ctx.refresh}
                        run={(v, key) =>
                          call("P021", {
                            key,
                            path: { approval_request_id: a.id },
                            body: { reason: v.reason },
                          })
                        }
                      >
                        {requestReason}
                      </Action>
                    )}
                    {a.state === "APPROVED" &&
                      payload &&
                      review(
                        a,
                        payload,
                        x.supply_version,
                        <Action
                          name="Submit approved action"
                          confirm
                          done={() => {}}
                          run={(_, key) =>
                            dispatch(a.action, payload, key, a.id)
                          }
                        />,
                      )}
                    <button onClick={() => recheck((n) => n + 1)}>
                      Check decision
                    </button>
                  </>
                );
              }}
            </Panel>
          )}
        </>
      )}
    </section>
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
  const [check, setCheck] = useState<"ready" | "pending" | "denied">("ready");
  const available = x.freshness === "FRESH" && check === "ready";
  async function refresh() {
    if (check === "pending") return;
    setCheck("pending");
    try {
      const current = await call("P168", {
        path: mandate,
        key: crypto.randomUUID(),
      });
      if (
        !current.verified ||
        current.mandate_id !== mandate.mandate_id ||
        current.mandate_source !== mandate.mandate_source ||
        !["ACTIVE", "EXPIRING"].includes(current.source_state)
      ) {
        setCheck("denied");
        return;
      }
      ctx.refresh();
      setCheck("ready");
    } catch {
      setCheck("denied");
    }
  }
  return (
    <>
      <section>
        <small>
          {label(x.mandate_source)} mandate · {label(x.source_state)}
        </small>
        <h2>Property {short(x.property_id)}</h2>
        <p>{x.property_id}</p>
        <p>
          Last update {date(x.last_synced_at)} ·{" "}
          {check === "denied" ? "Unconfirmed" : label(x.freshness)} · Version{" "}
          {x.source_version}
        </p>
        {x.ends_at && <p>Ends {date(x.ends_at)}</p>}
        {available && (
          <details>
            <summary data-guide="authority">Delegated permissions</summary>
            {x.capabilities?.map((c) => (
              <p key={c}>{label(c)}</p>
            ))}
          </details>
        )}
        {check === "denied" && (
          <p role="alert">
            We couldn’t confirm your authority for this property. Actions are
            hidden. Check your connection and refresh, or contact the owner.
          </p>
        )}
        <button
          type="button"
          className="secondary"
          disabled={check === "pending"}
          onClick={refresh}
        >
          {check === "pending" ? "Checking authority…" : "Refresh authority"}
        </button>
      </section>
      {available && x.capabilities?.includes("professionals.appoint") && (
        <Professionals ctx={ctx} path={mandate} />
      )}
      {available && (
        <>
          <OperationsDesk
            key={x.mandate_source + x.mandate_id}
            ctx={ctx}
            x={x}
          />
          <Custody ctx={ctx} x={x} />
          <Conversations ctx={ctx} x={x} />
        </>
      )}
      {available && (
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
                    {d.items
                      .filter(
                        (t) => t.owner_id === (ctx.workspace || ctx.me.id),
                      )
                      .map((t) => (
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
      {check === "ready" && (
        <Panel
          op="P074"
          ctx={ctx}
          args={{ query: { mandate_id: x.mandate_id } }}
          title="Property tasks"
        >
          {(d) => (
            <Rows
              items={d.items.filter(
                (t) => t.mandate_source === x.mandate_source,
              )}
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
      )}
    </>
  );
}
function Inspection({
  task: t,
  ctx,
  mine,
}: {
  task: Result<"P076">;
  ctx: Context;
  mine: boolean;
}) {
  const path = { task_id: t.id },
    current = t.inspection;
  const editable = mine && ["IN_PROGRESS", "REWORK"].includes(t.state);
  if (!current)
    return editable ? (
      <InspectionStart key={t.id} task={t.id} refresh={ctx.refresh} />
    ) : null;
  return (
    <section>
      <h2 data-guide="inspection">Inspection checklist</h2>
      <p>
        {current.location_consented && "Location included · "}
        {current.responses.length} of {current.items.length} recorded · Started{" "}
        {date(current.started_at)}
      </p>
      {current.items.map((item) => {
        const r = current.responses.find((v) => v.item_key === item.key);
        return (
          <details key={item.key}>
            <summary>
              {item.label} {item.required ? "· Required" : ""} ·{" "}
              {r ? label(r.result) : "Pending"}
            </summary>
            {r && (
              <p>
                {r.value} {r.note} · {label(r.severity)} · {date(r.recorded_at)}
              </p>
            )}
            {editable &&
              (!current.finished_at ||
                t.history?.some((h) => h.to_state === "REWORK")) && (
                <Action
                  name="Save observation"
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P083", {
                      path,
                      key,
                      body: {
                        item_key: item.key,
                        result:
                          v.result as Operations["P083"]["body"]["result"],
                        severity:
                          v.severity as Operations["P083"]["body"]["severity"],
                        note: v.note,
                        value: v.value,
                      },
                    })
                  }
                >
                  <label>
                    Result
                    <select
                      aria-label="Result"
                      required
                      name="result"
                      defaultValue={r?.result || ""}
                    >
                      <option value="" disabled>
                        Choose an outcome
                      </option>
                      {["PASS", "FAIL", "OBSERVATION", "NOT_APPLICABLE"].map(
                        (v) => (
                          <option key={v} value={v}>
                            {label(v)}
                          </option>
                        ),
                      )}
                    </select>
                  </label>
                  <label>
                    Severity (required for failures)
                    <select
                      name="severity"
                      defaultValue={r?.severity || "NONE"}
                    >
                      {["NONE", "LOW", "MEDIUM", "HIGH", "CRITICAL"].map(
                        (v) => (
                          <option key={v} value={v}>
                            {label(v)}
                          </option>
                        ),
                      )}
                    </select>
                  </label>
                  <label>
                    {item.type === "READING"
                      ? "Meter reading and units"
                      : "Observed value"}
                    <input
                      name="value"
                      defaultValue={r?.value || ""}
                      maxLength={200}
                    />
                  </label>
                  <label>
                    Notes
                    <textarea
                      name="note"
                      defaultValue={r?.note || ""}
                      maxLength={1000}
                    />
                  </label>
                </Action>
              )}
          </details>
        );
      })}
      {current.finished_at ? (
        <p>
          Finished {date(current.finished_at)} ·{" "}
          {label(current.overall_severity || "NONE")}
        </p>
      ) : (
        editable &&
        current.items.every(
          (i) =>
            !i.required || current.responses.some((r) => r.item_key === i.key),
        ) && (
          <Action
            name="Finish inspection"
            confirm
            done={ctx.refresh}
            run={(_, key) => call("P082", { key, path })}
          />
        )
      )}
    </section>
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
            mine = t.assignee_id === ctx.me.id,
            dispatch = ctx.workspace
              ? ctx.capabilities.includes("dispatch.assign")
              : t.created_by === ctx.me.id,
            review = ctx.workspace
              ? ctx.capabilities.includes("report.submit")
              : ctx.me.account_type !== "STAFF";
          return (
            <>
              <h2>{t.title}</h2>
              <em>{label(t.state)}</em>
              <p>{t.description}</p>
              <p>
                {t.scheduled_start && date(t.scheduled_start)} · {t.timezone} ·{" "}
                {label(t.priority)}
              </p>
              <DownloadVisit ctx={ctx} t={t} />
              <TaskActions ctx={ctx} t={t} />
              {t.blocked_reason && <p>{t.blocked_reason}</p>}
              {t.state === "REWORK" && (
                <p role="status">
                  Review requested changes ·{" "}
                  {
                    t.history?.filter((h) => h.to_state === "REWORK").at(-1)
                      ?.reason
                  }
                  {t.kind === "INSPECTION" &&
                    " You can correct an observation before resubmitting. Finish the inspection again after any changes."}
                </p>
              )}
              {t.history?.length ? (
                <details>
                  <summary>Task history</summary>
                  {t.history.map((h, index) => (
                    <Row
                      key={index}
                      title={label(h.to_state)}
                      sub={[date(h.created_at), h.reason]
                        .filter(Boolean)
                        .join(" · ")}
                    />
                  ))}
                </details>
              ) : null}
              {t.kind === "INSPECTION" && (
                <Inspection task={t} ctx={ctx} mine={mine} />
              )}
              <div className="actions">
                {mine && ["ASSIGNED", "REWORK"].includes(t.state) && (
                  <Action
                    name="Start work"
                    run={(_, key) => call("P086", { key, path, body })}
                    done={ctx.refresh}
                  />
                )}
                {(mine || dispatch) &&
                  t.assignee_id &&
                  t.state === "BLOCKED" && (
                    <Action
                      name="Resume work"
                      run={(_, key) => call("P088", { key, path, body })}
                      done={ctx.refresh}
                    />
                  )}
                {mine &&
                  t.state === "IN_PROGRESS" &&
                  (t.kind !== "INSPECTION" || t.inspection?.finished_at) && (
                    <Action
                      name="Submit for review"
                      confirm
                      run={(_, key) => call("P087", { key, path, body })}
                      done={ctx.refresh}
                    />
                  )}
                {review && !mine && t.state === "EVIDENCE_SUBMITTED" && (
                  <Action
                    name="Start review"
                    run={(_, key) => call("P085", { key, path, body })}
                    done={ctx.refresh}
                  />
                )}
                {review &&
                  !mine &&
                  t.state === "REVIEW" &&
                  t.reviewer_id === ctx.me.id && (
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
              {(mine || dispatch) &&
                ["ASSIGNED", "REWORK", "IN_PROGRESS"].includes(t.state) && (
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
            </>
          );
        }}
      </Panel>
    );
  const byDay = /^(CREATED|COMPLETED)@(\d{4}-\d{2}-\d{2})$/.exec(filter);
  const member = !byDay && filter.includes("-");
  const unassigned = filter === "unassigned";
  return (
    <Panel
      ctx={ctx}
      op="P074"
      args={{
        query: {
          activity: byDay?.[1] as "CREATED" | "COMPLETED" | undefined,
          activity_day: byDay?.[2],
          state:
            !byDay && !member && !unassigned && filter !== "overdue"
              ? filter
              : undefined,
          firm_id: ctx.workspace || undefined,
          assignee_id: member ? filter : undefined,
          open: member || unassigned ? "only" : undefined,
          assigned: unassigned ? "unassigned" : undefined,
          overdue: filter === "overdue" ? "only" : undefined,
          limit: 100,
          offset: page * 100,
        },
      }}
      title={
        byDay
          ? label(byDay[1]) + " on " + byDay[2] + " UTC"
          : filter
            ? member
              ? "Open assigned work"
              : unassigned
                ? "Open unassigned work"
                : label(filter)
            : "All visible tasks"
      }
    >
      {(d) => (
        <>
          <Templates ctx={ctx} />
          <Rows items={d.items}>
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
function handoverReason(reason: string) {
  return /^[A-Z][A-Z_]+$/.test(reason) ? label(reason) : reason;
}
function Handover({ ctx, id }: { ctx: Context; id: string }) {
  const path = { case_id: id };
  return (
    <Panel ctx={ctx} op="P109" args={{ path }} title="Handover checklist">
      {(h) => (
        <>
          <Row
            title={handoverReason(h.reason)}
            sub={"Due " + date(h.due_at)}
            state={h.state}
          />
          <button
            onClick={() => ctx.go("contracts/agreement/" + h.agreement_id)}
          >
            Review agreement
          </button>
          {h.residual_until && (
            <p>
              {Date.parse(h.residual_until) > Date.now()
                ? "Limited handover work until "
                : "Limited work expired "}
              {date(h.residual_until)}
            </p>
          )}
          {h.items.map((item) => (
            <div key={item.kind}>
              <Row
                title={label(item.kind)}
                sub={item.description}
                state={item.state}
              />
              {h.state === "OPEN" && item.state === "PENDING" && (
                <details>
                  <summary>Resolve {label(item.kind).toLowerCase()}</summary>
                  <Action
                    name="Record decision"
                    confirm
                    done={ctx.refresh}
                    run={(v, key) =>
                      call("P111", {
                        path,
                        key,
                        body: {
                          item: item.kind,
                          state:
                            v.result === "DONE" ? "DONE" : "NOT_APPLICABLE",
                          note: v.note,
                        },
                      })
                    }
                  >
                    <label>
                      Outcome
                      <select required name="result" defaultValue="">
                        <option value="" disabled>
                          Choose an outcome
                        </option>
                        <option value="DONE">Completed</option>
                        <option value="NOT_APPLICABLE">Does not apply</option>
                      </select>
                    </label>
                    <label>
                      Handover note
                      <textarea name="note" maxLength={1000} required />
                    </label>
                  </Action>
                </details>
              )}
            </div>
          ))}
          {h.state === "OPEN" && (
            <>
              <details>
                <summary>Allow time for remaining work</summary>
                <p>
                  Limited to handover work for up to 14 days. This does not
                  restore management authority.
                </p>
                <Action
                  name="Allow residual work"
                  confirm
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P112", {
                      key,
                      path,
                      body: {
                        until: new Date(v.until).toISOString(),
                        version: h.version,
                        reason: v.reason,
                      },
                    })
                  }
                >
                  <label>
                    Until (local time)
                    <input type="datetime-local" name="until" required />
                  </label>
                  <label>
                    Reason
                    <textarea name="reason" maxLength={500} required />
                  </label>
                </Action>
              </details>
              {h.items.length === 4 &&
                h.items.every((i) => i.state !== "PENDING") && (
                  <Action
                    name="Complete handover"
                    confirm
                    done={ctx.refresh}
                    run={(_, key) => call("P110", { path, key })}
                  />
                )}
            </>
          )}
          <h3>History</h3>
          <Rows items={h.events || []}>
            {(e) => (
              <Row
                key={e.created_at + e.kind}
                title={label(e.kind) + (e.item ? " · " + label(e.item) : "")}
                sub={date(e.created_at) + (e.note ? " · " + e.note : "")}
              />
            )}
          </Rows>
        </>
      )}
    </Panel>
  );
}
function ReviewTerms({ terms: t }: { terms: Result<"P003">["terms"] }) {
  if (t?.schema !== "pm-management-agreement-v1")
    return <p role="alert">This version needs a newer agreement reader.</p>;
  const p = t.price,
    am = t.amendment;
  return (
    <>
      <Row
        title={t.service.name}
        sub={
          t.term.starts_on +
          " – " +
          t.term.ends_on +
          " · " +
          t.term.months +
          " months"
        }
        state={t.service.property_category}
      />
      <p>{t.service.description}</p>
      <p>
        {label(t.parties.source)} · {t.parties.source_party_id}
      </p>
      <p>Manager · {t.parties.manager.owner_id}</p>
      {am && (
        <>
          <h3>Changes from {am.effective_on}</h3>
          <p>{am.reason}</p>
          <p>{am.changes?.map(label).join(" · ")}</p>
          {am.removed_property_ids?.map((id) => (
            <p key={id}>Removing {id}</p>
          ))}
          {am.added_property_ids?.map((id) => (
            <p key={id}>Adding {id}</p>
          ))}
          <Row
            title={
              "Credit " +
              money(am.proration.credit_minor, am.proration.currency)
            }
            sub={am.proration.outgoing.remaining_days + " days remaining"}
          />
          <Row
            title={
              "Charge " +
              money(am.proration.charge_minor, am.proration.currency)
            }
            sub={am.proration.incoming.remaining_days + " days remaining"}
          />
          <Row
            title={
              "Net adjustment " +
              money(am.proration.adjustment_minor, am.proration.currency)
            }
            sub={label(am.proration.method)}
          />
        </>
      )}
      <h3>Property scope</h3>
      {t.scope.items?.map((i) => (
        <Row
          key={i.property_id}
          title={label(i.property_category) + " · " + i.region_code}
          sub={[i.property_id, ...(i.unit_ids || [])].join(" · ")}
        />
      ))}
      <h3>
        {p.estimated ? "Estimated fees" : "Fees"} · {label(p.interval)}
      </h3>
      {p.lines?.map((l, i) => (
        <Row
          key={i}
          title={l.description || label(l.kind)}
          sub={
            l.quantity +
            " × " +
            money(l.unit_amount_minor, p.currency) +
            " · " +
            money(l.amount_minor, p.currency)
          }
        />
      ))}
      <Row
        title={"Total " + money(p.total_minor, p.currency)}
        sub={
          "Gross " +
          money(p.gross_minor, p.currency) +
          " · Tax " +
          money(p.tax_minor, p.currency)
        }
      />
      <p>{priceFormula(p.formula, p.currency)}</p>
      <p>{p.addons?.map(label).join(", ")}</p>
      <p>
        {t.fees} {t.cancellation}
      </p>
      <h3>Responsibilities</h3>
      <p>{t.obligations.manager}</p>
      <p>{t.obligations.owner}</p>
      {t.service.inclusions?.length ? (
        <p>Includes {t.service.inclusions.join(", ")}</p>
      ) : null}
      {t.service.exclusions?.length ? (
        <p>Excludes {t.service.exclusions.join(", ")}</p>
      ) : null}
      <p>{t.service.terms}</p>
      <p>
        Requested access ·{" "}
        {t.permissions.requested_capabilities?.map(label).join(", ")}
      </p>
      <p>Granted by {t.permissions.granted_by}</p>
      <p>Renewal · {label(t.term.renewal)}</p>
      <p>
        Termination · {t.termination.notice_days} days’ notice.{" "}
        {t.termination.handover}
      </p>
      <p>{t.signature}</p>
    </>
  );
}
function Agreement({
  ctx,
  id,
  amendment,
}: {
  ctx: Context;
  id: string;
  amendment?: string;
}) {
  const path = { agreement_id: id },
    amPath = { ...path, amendment_id: amendment || "" };
  const current = "contracts/agreement/" + id;
  const reason = (
    <label>
      Reason
      <textarea name="reason" required minLength={3} maxLength={500} />
    </label>
  );
  const consent = (
    <label>
      <input
        style={{ width: 22, verticalAlign: "middle" }}
        type="checkbox"
        required
      />{" "}
      I have reviewed these terms and accept this exact version.
    </label>
  );
  return (
    <Panel ctx={ctx} op="P003" args={{ path }} title="Management agreement">
      {(g) => {
        if ((g.firm_id || "") !== ctx.workspace)
          return <p>Switch to this agreement’s workspace to review it.</p>;
        const active = g.state === "ACTIVE" && !g.termination_effective_on;
        if (amendment)
          return (
            <Panel
              ctx={ctx}
              op="P007"
              args={{ path: amPath }}
              title="Amendment"
            >
              {(a) => {
                const pending =
                  active &&
                  a.state === "QUOTED" &&
                  a.id === g.open_amendment_id &&
                  a.base_version_id === g.current_version_id &&
                  Date.parse(a.expires_at) > Date.now();
                return (
                  <>
                    <button onClick={() => ctx.go(current)}>
                      Current terms
                    </button>
                    <Row
                      title={"Amendment " + a.number}
                      sub={"Expires " + date(a.expires_at)}
                      state={a.state}
                    />
                    <ReviewTerms terms={a.terms} />
                    <p>Version reference · {a.digest}</p>
                    {pending && (
                      <>
                        {!a.acceptances?.some((v) => v.party === "MANAGER") &&
                          a.terms?.schema === "pm-management-agreement-v1" && (
                            <Action
                              name="Accept amendment"
                              confirm
                              done={ctx.refresh}
                              run={(_, key) =>
                                call("P008", {
                                  key,
                                  path: amPath,
                                  body: { digest: a.digest },
                                })
                              }
                            >
                              {consent}
                            </Action>
                          )}
                        <Action
                          name="Reject amendment"
                          confirm
                          done={ctx.refresh}
                          run={(v, key) =>
                            call("P009", {
                              key,
                              path: amPath,
                              body: { reason: v.reason },
                            })
                          }
                        >
                          {reason}
                        </Action>
                      </>
                    )}
                  </>
                );
              }}
            </Panel>
          );
        return (
          <>
            <Row
              title={"Version " + g.version_number}
              sub={
                g.termination_effective_on
                  ? "Termination on " + g.termination_effective_on
                  : g.starts_on + " – " + g.ends_on
              }
              state={g.state}
            />
            <ReviewTerms terms={g.terms} />
            <p>Version reference · {g.digest}</p>
            {g.acceptances?.map((a) => (
              <Row
                key={a.party + a.digest}
                title={label(a.party) + " accepted"}
                sub={date(a.accepted_at)}
              />
            ))}
            {g.state === "PENDING_SIGNATURES" &&
              g.terms?.schema === "pm-management-agreement-v1" &&
              !g.acceptances?.some((a) => a.party === "MANAGER") && (
                <Action
                  name="Accept agreement"
                  confirm
                  done={ctx.refresh}
                  run={(_, key) =>
                    call("P004", { key, path, body: { digest: g.digest } })
                  }
                >
                  {consent}
                </Action>
              )}
            <Panel op="P006" ctx={ctx} title="Amendments" args={{ path }}>
              {(d) => (
                <Rows items={d.items}>
                  {(a) => (
                    <Row
                      key={a.id}
                      title={a.reason}
                      sub={a.effective_on}
                      state={a.state}
                      open={() => ctx.go(current + "/" + a.id)}
                    />
                  )}
                </Rows>
              )}
            </Panel>
            {active && !g.open_amendment_id && (
              <details>
                <summary>Propose a price or term change</summary>
                <p>
                  Request a quote using the latest published price for this
                  service. Review the calculation and any credit before signing.
                  Both parties must accept the same version.
                </p>
                <Action
                  name="Request amendment"
                  confirm
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P005", {
                      key,
                      path,
                      body: {
                        ...(v.months ? { term_months: Number(v.months) } : {}),
                        effective_on: v.day,
                        reason: v.reason,
                      },
                    })
                  }
                >
                  <label>
                    Total months from the original start (optional)
                    <small>
                      Leave blank to keep the current term and request updated
                      pricing only.
                    </small>
                    <input type="number" min={1} max={120} name="months" />
                  </label>
                  <label>
                    Effective date
                    <input required type="date" name="day" />
                  </label>
                  {reason}
                </Action>
              </details>
            )}
            <Panel ctx={ctx} op="P011" args={{ path }} title="Version history">
              {(d) => (
                <Rows items={d.items}>
                  {(v) => (
                    <details key={v.id}>
                      <summary>
                        Version {v.number} · {label(v.status)} ·{" "}
                        {date(v.created_at)}
                      </summary>
                      <ReviewTerms terms={v.terms} />
                      <p>{v.digest}</p>
                    </details>
                  )}
                </Rows>
              )}
            </Panel>
            {(active ||
              (g.state === "SUSPENDED" && !g.termination_effective_on)) && (
              <details>
                <summary>Give termination notice</summary>
                <p>
                  Notice starts the handover process. Check the effective date
                  after submitting.
                </p>
                <Action
                  name="Give termination notice"
                  confirm
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P010", { key, path, body: { reason: v.reason } })
                  }
                >
                  {reason}
                </Action>
              </details>
            )}
          </>
        );
      }}
    </Panel>
  );
}
type ContractListProps = { title: string; ctx: Context } & (
  | {
      op: "P002";
      active?: boolean;
      children: (data: Result<"P002">) => ReactNode;
    }
  | { op: "P013"; children: (data: Result<"P013">) => ReactNode }
);
function ContractList(props: ContractListProps) {
  const { ctx, title } = props;
  const [pages, setPages] = useState<string[]>([]);
  const query = {
    manager_owner_id: ctx.workspace || ctx.me.id,
    limit: 20,
    cursor: pages.at(-1),
  };
  const navigation = (next?: string | null) =>
    pages.length > 0 || next ? (
      <div role="group" aria-label={title + " pages"} className="actions">
        <button
          disabled={!pages.length}
          onClick={() => setPages(pages.slice(0, -1))}
        >
          Newer {props.op === "P013" ? "requests" : "agreements"}
        </button>
        <span>Page {pages.length + 1}</span>
        <button
          disabled={!next}
          onClick={() => next && setPages([...pages, next])}
        >
          Older {props.op === "P013" ? "requests" : "agreements"}
        </button>
      </div>
    ) : null;
  return props.op === "P013" ? (
    <Panel
      key={pages.length}
      op="P013"
      ctx={ctx}
      title={title}
      args={{ query }}
    >
      {(data) => (
        <>
          {props.children(data)}
          {navigation(data.next_cursor)}
        </>
      )}
    </Panel>
  ) : (
    <Panel
      key={pages.length}
      op="P002"
      ctx={ctx}
      title={title}
      args={{ query: { ...query, view: props.active ? "ACTIVE" : "ALL" } }}
    >
      {(data) => (
        <>
          {props.children(data)}
          {navigation(data.next_cursor)}
        </>
      )}
    </Panel>
  );
}
function Appointment({ ctx, id }: { ctx: Context; id: string }) {
  const path = { appointment_id: id };
  return (
    <Panel op="P014" ctx={ctx} args={{ path }} title="Appointment review">
      {(a) =>
        a.id !== id ||
        a.manager_owner_type !== (ctx.workspace ? "FIRM" : "ACCOUNT") ||
        a.manager_owner_id !== (ctx.workspace || ctx.me.id) ? (
          <p role="alert">This appointment is unavailable in this workspace.</p>
        ) : (
          <>
            <em>{label(a.state)}</em>
            <p>
              {label(a.source)} · Respond by {date(a.expires_at)}
            </p>
            {a.reason && <p>{a.reason}</p>}
            {a.state === "REQUOTE_REQUIRED" && (
              <p>
                The owner will need a new quote before you can accept a revised
                appointment.
              </p>
            )}
            {a.quote && (
              <>
                <h2>
                  {money(a.quote.total_minor, a.quote.currency)} ·{" "}
                  {label(a.quote.interval)}
                </h2>
                <p>
                  {a.quote.property_count} properties · {a.quote.unit_count}{" "}
                  units · {a.quote.term_months} months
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
                  {priceFormula(a.quote.formula, a.quote.currency)}
                </p>
                <QuoteDetail ctx={ctx} appointment={a} quote={a.quote} />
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
                      <textarea
                        name="reason"
                        required
                        minLength={3}
                        maxLength={500}
                      />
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
        )
      }
    </Panel>
  );
}
function CommandHistory({ ctx, pending }: { ctx: Context; pending: boolean }) {
  const [page, go] = useState(0);
  type Outcome = Operations["P058"]["query"]["outcome"];
  const [choice, choose] = useState<Outcome>(pending ? "UNCERTAIN" : undefined);
  const limit = 25;
  return (
    <section>
      <label>
        Action status
        <select
          value={choice || ""}
          onChange={(e) => {
            go(0);
            choose((e.target.value || undefined) as Outcome);
          }}
        >
          <option value="">All outcomes</option>
          <option value="UNCERTAIN">Awaiting confirmation</option>
          <option value="COMMITTED">Confirmed</option>
          <option value="DENIED">Denied</option>
          <option value="CONFLICT">Conflicts</option>
        </select>
      </label>
      <Panel
        key={[choice, page].join("-")}
        ctx={ctx}
        title="Command outcomes"
        op="P058"
        args={{
          query: {
            ...(ctx.workspace
              ? { firm_id: ctx.workspace }
              : { workspace: "PERSONAL" }),
            view: "SUMMARY",
            outcome: choice,
            limit,
            offset: page * limit,
          },
        }}
      >
        {(d) => (
          <>
            <Rows
              items={d.items.filter(
                (c) =>
                  (c.firm_id || "") === ctx.workspace &&
                  c.actor_account_id === ctx.me.id &&
                  (!choice ||
                    (choice === "UNCERTAIN"
                      ? uncertain(c.state)
                      : choice === c.state)),
              )}
              empty="No matching actions in this workspace."
            >
              {(c) => (
                <Row
                  key={c.id}
                  title={label(c.action)}
                  sub={
                    label(c.mandate_source) +
                    " · " +
                    short(c.property_id) +
                    " · " +
                    date(c.created_at)
                  }
                  state={uncertain(c.state) ? "Checking outcome" : c.state}
                  open={() => ctx.go("inbox/" + c.id)}
                />
              )}
            </Rows>
            {(page > 0 || d.has_more) && (
              <div className="actions">
                <button disabled={!page} onClick={() => go(page - 1)}>
                  Newer actions
                </button>
                <span role="status">Page {page + 1}</span>
                <button disabled={!d.has_more} onClick={() => go(page + 1)}>
                  Older actions
                </button>
              </div>
            )}
          </>
        )}
      </Panel>
    </section>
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
        {(c) =>
          c.actor_account_id !== ctx.me.id ||
          c.id !== id ||
          (c.firm_id || "") !== ctx.workspace ? (
            <p role="alert">
              This receipt is not available in the selected workspace.
            </p>
          ) : (
            <>
              <h2>{label(c.action)}</h2>
              {c.details_withheld && (
                <p>
                  Only the outcome is available. You need current property
                  access to see further details.
                </p>
              )}
              <p>
                {uncertain(c.state)
                  ? "We’re checking whether this went through. Do not send it again."
                  : label(c.state)}
              </p>
              {!c.details_withheld && c.state === "COMMITTED" && (
                <>
                  {(c.result as { state?: string } | null)?.state ===
                    "RECOMMENDATION_RECORDED" && (
                    <p>
                      The recommendation was recorded. The owner must make the
                      sale decision.
                    </p>
                  )}
                  {c.action === "ACCESS_KEY_TRANSFER" && (
                    <p>
                      Owner approval recorded. Return to Key custody to confirm
                      physical transfer.
                    </p>
                  )}
                  {c.action === "ACCESS_ISSUE" && (
                    <p>Awaiting owner approval. Access has not been issued.</p>
                  )}
                  {c.action === "HOTEL_FOLIO_RECOMMEND" && (
                    <p>
                      Recommendation sent for organisation review. No charges
                      changed.
                    </p>
                  )}
                  {c.action === "INSURANCE_INCIDENT" && (
                    <p>
                      Incident recorded. The owner must contact the insurer
                      separately.
                    </p>
                  )}
                </>
              )}
              <p>{c.message}</p>
              <p>
                Reference {c.id} · {date(c.created_at)}
              </p>
              <button onClick={ctx.refresh}>Check progress</button>
              {!uncertain(c.state) && (
                <button
                  onClick={async () => {
                    await acknowledge(ctx.me.id, c);
                    ctx.go("inbox");
                  }}
                >
                  Return to inbox
                </button>
              )}
            </>
          )
        }
      </Panel>
    );
  return (
    <>
      {(!filter || filter === "pending") && (
        <CommandHistory
          key={ctx.workspace + "." + filter}
          ctx={ctx}
          pending={filter === "pending"}
        />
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
        <CursorPanel
          ctx={ctx}
          op="P235"
          args={{
            query: { state: "OPEN", firm_id: ctx.workspace || undefined },
          }}
          title="Items to reconcile"
        >
          {(d) => (
            <Rows items={d.items}>
              {(x) => (
                <article key={x.id}>
                  <Row
                    key={x.id}
                    title={label(x.operation) + " · " + label(x.reason_code)}
                    sub={"Recorded " + date(x.recorded_at)}
                    open={
                      x.task_id ? () => ctx.go("work/" + x.task_id) : undefined
                    }
                  />
                  <small>Receipt · {x.id}</small>
                  {x.task_id && <SavedFinding operation={x.payload} />}
                  {x.task_id ? (
                    <p>
                      Open the task to compare your saved work with the current
                      record.
                    </p>
                  ) : (
                    <p>
                      Task details are unavailable. Review your access before
                      continuing.
                    </p>
                  )}
                  <Reconcile ctx={ctx} id={x.id} />
                </article>
              )}
            </Rows>
          )}
        </CursorPanel>
      )}
      {!filter && !ctx.workspace && <Trust ctx={ctx} />}
      {!filter && <DeliveryHistory ctx={ctx} />}
    </>
  );
}
function Account({ ctx }: { ctx: Context }) {
  return (
    <>
      <section>
        <h2 data-guide="registration">{ctx.me.display_name}</h2>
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
      <AccountSettings ctx={ctx} />
      <LinkCenter ctx={ctx} />
      <CursorPanel op="P253" ctx={ctx} title="Sessions">
        {(d) =>
          d.items.map((s) => (
            <div key={s.id}>
              <Row
                title={
                  s.current
                    ? "This session"
                    : (s.device?.name || "Session") +
                      " · " +
                      (s.device?.id || s.id).slice(-6)
                }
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
      </CursorPanel>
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
      <CursorPanel op="P249" ctx={ctx} title="Recent security events">
        {(d) => (
          <Rows items={d.items}>
            {(e) => (
              <Row key={e.id} title={label(e.kind)} sub={date(e.created_at)} />
            )}
          </Rows>
        )}
      </CursorPanel>
    </>
  );
}
export function Desk(ctx: Context) {
  const { area, route, workspace, refresh } = ctx,
    [path, filter = ""] = route.split("?"),
    id = path.split("/").slice(1).join("/");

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
          id.startsWith("handover/") ? (
            <Handover ctx={ctx} id={id.split("/")[1]} />
          ) : id.startsWith("agreement/") ? (
            <Agreement
              ctx={ctx}
              id={id.split("/")[1]}
              amendment={id.split("/")[2]}
            />
          ) : (
            <Appointment {...{ ctx, id }} />
          )
        ) : (
          <>
            <ContractList op="P013" ctx={ctx} title="Appointment requests">
              {(d) => (
                <Rows
                  items={d.items.filter(
                    (a) =>
                      a.manager_owner_type ===
                        (ctx.workspace ? "FIRM" : "ACCOUNT") &&
                      a.manager_owner_id === (ctx.workspace || ctx.me.id),
                  )}
                >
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
            </ContractList>
            <Panel
              op="P108"
              ctx={ctx}
              title="Handovers across your authorised workspaces"
            >
              {(d) => (
                <Rows items={d.items}>
                  {(h) => (
                    <Row
                      key={h.id}
                      title={label(h.source) + " · " + handoverReason(h.reason)}
                      sub={"Due " + date(h.due_at)}
                      state={h.state}
                      open={() => ctx.go("contracts/handover/" + h.id)}
                    />
                  )}
                </Rows>
              )}
            </Panel>
            <ContractList op="P002" ctx={ctx} title="Management agreements">
              {(d) => (
                <Rows
                  items={d.items.filter(
                    (g) => (g.firm_id || "") === ctx.workspace,
                  )}
                >
                  {(g) => (
                    <Row
                      key={g.id}
                      title={label(g.source) + " · " + short(g.id)}
                      sub={g.starts_on + " – " + g.ends_on}
                      state={g.state}
                      open={() => ctx.go("contracts/agreement/" + g.id)}
                    />
                  )}
                </Rows>
              )}
            </ContractList>
          </>
        ))}
      {area === "reports" && <Reports ctx={ctx} id={id} />}
      {area === "finance" && <Finance ctx={ctx} id={id} filter={filter} />}
      {area === "team" &&
        (workspace ? (
          <Company key={workspace} ctx={ctx} />
        ) : (
          <section>
            <h2 data-guide="firm">Register a management company</h2>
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
          <Verification ctx={ctx} />
          <Catalogue ctx={ctx} />
        </>
      )}
    </>
  );
}

function Verification({ ctx }: { ctx: Context }) {
  const [chosen, set] = useState("");
  const firm = { firm_id: ctx.workspace || undefined };
  return (
    <Panel ctx={ctx} op="P262" title="Verification">
      {(d) => (
        <>
          <Rows
            items={d.items.filter((c) => (c.firm_id || "") === ctx.workspace)}
            empty="No verification cases submitted."
          >
            {(x) => (
              <Row
                key={x.id}
                title={label(x.verification_type)}
                state={x.status}
                sub={x.reason_code || date(x.created_at)}
                open={() => set(x.id)}
              />
            )}
          </Rows>
          <Action
            name="Open verification case"
            confirm
            done={() => {}}
            run={async (v, key) => {
              const r = await call("P263", {
                key,
                body: {
                  ...firm,
                  verification_type:
                    v.type as Operations["P263"]["body"]["verification_type"],
                  reference: v.ref || undefined,
                },
              });
              set(r.id);
            }}
          >
            <label>
              Verification type
              <select name="type">
                {[
                  ctx.workspace ? "BUSINESS" : "IDENTITY",
                  "PROFESSIONAL_CREDENTIAL",
                  "INSURANCE_COVER",
                ].map((k) => (
                  <option key={k} value={k}>
                    {label(k)}
                  </option>
                ))}
              </select>
            </label>
            <label>
              Credential reference if applicable
              <input name="ref" />
            </label>
          </Action>
          {chosen && (
            <Panel
              key={chosen}
              ctx={ctx}
              op="P264"
              args={{ path: { id: chosen } }}
              title="Case details"
            >
              {(c) => (
                <>
                  <Row
                    title={label(c.verification_type)}
                    sub={
                      c.reason_code || "Last checked " + date(c.last_synced_at)
                    }
                    state={c.status}
                  />
                  {c.status === "DRAFT" && (
                    <>
                      <Evidence record={c} />
                      <Action
                        name="Submit verification"
                        confirm
                        done={ctx.refresh}
                        run={(_, key) =>
                          call("P266", {
                            key,
                            path: { id: c.id },
                            body: { version: c.version },
                          })
                        }
                      />
                    </>
                  )}
                  {c.status !== "VERIFIED" && (
                    <button onClick={() => ctx.refresh()}>
                      Check review status
                    </button>
                  )}
                </>
              )}
            </Panel>
          )}
        </>
      )}
    </Panel>
  );
}
function feeValue(amount: string, currency: string) {
  const digits =
    new Intl.NumberFormat("en", {
      style: "currency",
      currency,
    }).resolvedOptions().maximumFractionDigits ?? 2;
  const [whole, fraction = ""] = amount.split(".");
  if (!/^[0-9]+([.][0-9]+)?$/.test(amount) || fraction.length > digits)
    throw new Problem(400, "INVALID_AMOUNT");
  const value = Number(whole + fraction.padEnd(digits, "0"));
  if (!Number.isSafeInteger(value) || value < 0)
    throw new Problem(400, "INVALID_AMOUNT");
  return value;
}
function Pricing({
  ctx,
  pkg,
}: {
  ctx: Context;
  pkg: Result<"P155">["items"][number];
}) {
  const revision = useRef(0);
  const [bookId, choose] = useState("");
  const [preview, save] = useState<{
    body: Operations["P174"]["body"];
    response: Result<"P174">;
    id: string;
  }>();
  const [model, set] = useState("FIXED_PER_UNIT");
  const field = (name: string, text: string) => (
    <label>
      {text}
      <input inputMode="decimal" name={name} required maxLength={16} />
    </label>
  );
  const region = (
    <label>
      Pricing region
      <input required name="region" placeholder="NG-LA" />
    </label>
  );
  return (
    <Panel
      op="P171"
      ctx={ctx}
      args={{ query: { package_id: pkg.id } }}
      title="Price books"
    >
      {(d) => (
        <>
          <Rows items={d.items}>
            {(b) => (
              <article key={b.id}>
                <Row
                  title={b.region_code + " · " + b.currency}
                  state={b.state}
                />
                <Panel
                  ctx={ctx}
                  title="Prices and versions"
                  op="P173"
                  args={{ path: { price_book_id: b.id } }}
                >
                  {(book) => (
                    <>
                      <Rows items={book.versions || []}>
                        {(v) => (
                          <Row
                            key={v.id}
                            title={
                              "Version " +
                              v.number +
                              " · " +
                              label(v.rule.model || "")
                            }
                            sub={
                              (v.from_price_minor != null
                                ? "From " +
                                  money(v.from_price_minor, b.currency)
                                : "Variable fee") +
                              " · " +
                              label(v.rule.interval || "")
                            }
                            state={v.state}
                          />
                        )}
                      </Rows>
                      {book.versions?.some((v) => v.state === "DRAFT") && (
                        <Action
                          name="Publish price"
                          confirm
                          done={ctx.refresh}
                          run={(_, key) =>
                            call("P175", { key, path: { price_book_id: b.id } })
                          }
                        />
                      )}
                    </>
                  )}
                </Panel>
                {b.state !== "RETIRED" && (
                  <Action
                    name="Retire price book"
                    confirm
                    done={ctx.refresh}
                    run={(_, key) =>
                      call("P176", { key, path: { price_book_id: b.id } })
                    }
                  />
                )}
              </article>
            )}
          </Rows>
          <details>
            <summary>Add a price book</summary>
            <label>
              Price book
              <select
                value={bookId}
                onChange={(e) => {
                  revision.current++;
                  choose(e.target.value);
                  save(undefined);
                }}
              >
                <option value="">New price book</option>
                {d.items
                  .filter((b) => b.state !== "RETIRED")
                  .map((b) => (
                    <option key={b.id} value={b.id}>
                      {b.region_code} · {b.currency} · revise
                    </option>
                  ))}
              </select>
            </label>
            <div
              key={bookId}
              onChange={() => {
                revision.current++;
                save(undefined);
              }}
            >
              <Action
                name={bookId ? "Preview revision" : "Save price"}
                done={bookId ? () => {} : ctx.refresh}
                run={(v, key) => {
                  const currency = (
                    d.items.find((b) => b.id === bookId)?.currency || v.currency
                  ).toUpperCase();
                  const unit = (name: string) => feeValue(v[name], currency);
                  const rate =
                    model === "PERCENTAGE"
                      ? {
                          percent: {
                            basis: v.basis,
                            basis_points: Number(v.points),
                          },
                        }
                      : model === "VOLUME"
                        ? {
                            mode: v.mode,
                            tiers: [
                              {
                                from: 1,
                                to: Number(v.threshold),
                                amount_minor: unit("amount"),
                              },
                              {
                                from: Number(v.threshold) + 1,
                                amount_minor: unit("next"),
                              },
                            ],
                          }
                        : model === "PORTFOLIO_BUNDLE"
                          ? {
                              bundle: {
                                amount_minor: unit("amount"),
                                included_units: Number(v.included),
                                overflow: "PER_UNIT",
                                overflow_unit_minor: unit("next"),
                              },
                            }
                          : { unit_amount_minor: unit("amount") };
                  const rule = {
                    model,
                    currency,
                    interval: model === "ONE_OFF" ? "ONE_TIME" : v.interval,
                    ...rate,
                  };
                  if (bookId) {
                    const body = { rule };
                    const current = ++revision.current;
                    return call("P174", {
                      key,
                      path: { price_book_id: bookId },
                      body,
                    }).then((response) => {
                      if (current === revision.current)
                        save({ id: bookId, response, body });
                    });
                  }
                  return call("P172", {
                    key,
                    body: { package_id: pkg.id, region_code: v.region, rule },
                  });
                }}
              >
                {!bookId && (
                  <>
                    {region}
                    <label>
                      Currency
                      <input
                        name="currency"
                        defaultValue="NGN"
                        pattern="[A-Z]{3}"
                        required
                      />
                    </label>
                  </>
                )}
                <label>
                  Pricing method
                  <select value={model} onChange={(e) => set(e.target.value)}>
                    {[
                      "FIXED_PER_UNIT",
                      "WHOLE_PROPERTY",
                      "ONE_OFF",
                      "PERCENTAGE",
                      "VOLUME",
                      "PORTFOLIO_BUNDLE",
                    ].map((k) => (
                      <option key={k} value={k}>
                        {label(k)}
                      </option>
                    ))}
                  </select>
                </label>
                {model !== "ONE_OFF" && (
                  <label>
                    Billing cycle
                    <select name="interval">
                      {["MONTHLY", "QUARTERLY", "ANNUAL"].map((k) => (
                        <option key={k} value={k}>
                          {label(k)}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                {model === "PERCENTAGE" ? (
                  <>
                    <label>
                      Revenue basis
                      <select name="basis">
                        <option value="VERIFIED_COLLECTED_RENT">
                          Verified collected rent
                        </option>
                        <option value="SETTLED_BOOKING_REVENUE">
                          Settled booking revenue
                        </option>
                      </select>
                    </label>
                    <label>
                      Basis points (100 equals 1%)
                      <input
                        type="number"
                        min={1}
                        max={10000}
                        required
                        name="points"
                      />
                    </label>
                  </>
                ) : (
                  field(
                    "amount",
                    model === "VOLUME"
                      ? "First tier rate"
                      : "Fee in selected currency",
                  )
                )}
                {model === "VOLUME" && (
                  <>
                    <label>
                      Tier calculation
                      <select name="mode">
                        <option value="MARGINAL">Marginal</option>
                        <option value="ALL_UNITS">All units</option>
                      </select>
                    </label>
                    <label>
                      Last unit of first tier
                      <input type="number" min={1} required name="threshold" />
                    </label>
                    {field("next", "Next tier rate")}
                  </>
                )}
                {model === "PORTFOLIO_BUNDLE" && (
                  <>
                    <label>
                      Units included
                      <input name="included" type="number" min={1} required />
                    </label>
                    {field("next", "Each additional unit")}
                  </>
                )}
              </Action>
            </div>
            {preview && preview.id === bookId && (
              <section>
                <h3>Proposed pricing</h3>
                {preview.response.problems?.map((r) => (
                  <p key={r.code} role="alert">
                    {r.message}
                  </p>
                ))}
                {preview.response.points?.map((p) => (
                  <Row
                    key={p.units}
                    title={
                      p.units +
                      " units · " +
                      money(p.gross_minor, preview.body.rule.currency!)
                    }
                    sub={priceFormula(p.formula, preview.body.rule.currency!)}
                  />
                ))}
                {preview.response.valid && (
                  <Action
                    name="Save new price version"
                    confirm
                    done={ctx.refresh}
                    run={(_, key) =>
                      call("P177", {
                        key,
                        path: { price_book_id: bookId },
                        body: preview.body,
                      })
                    }
                  >
                    <p>
                      This replaces the current draft. The published price stays
                      in place until you publish this version. Taxes and add-ons
                      are not carried forward.
                    </p>
                  </Action>
                )}
              </section>
            )}
          </details>
        </>
      )}
    </Panel>
  );
}
function Catalogue({ ctx }: { ctx: Context }) {
  const firm = { firm_id: ctx.workspace || undefined };
  const profile = useRead("P228", { query: firm }, ctx.epoch);
  if (!profile.data && profile.code !== "PROFILE_NOT_FOUND")
    return <Loading {...profile} />;
  const p = profile.data;
  const choices = (
    <>
      <label>
        Service
        <select name="service">
          {[
            "LONG_LET_MANAGEMENT",
            "SHORT_LET_MANAGEMENT",
            "COMMERCIAL_MANAGEMENT",
            "LAND_MANAGEMENT",
            "HOSPITALITY_OPERATIONS",
            "INSPECTION",
          ].map((k) => (
            <option key={k} value={k}>
              {label(k)}
            </option>
          ))}
        </select>
      </label>
      <label>
        Property category
        <select name="category">
          {["RESIDENTIAL", "COMMERCIAL", "LAND", "HOSPITALITY", "MIXED"].map(
            (k) => (
              <option key={k} value={k}>
                {label(k)}
              </option>
            ),
          )}
        </select>
      </label>
    </>
  );
  const scope = (v: Values) => ({
    service_code: v.service as Operations["P043"]["body"]["service_code"],
    property_category:
      v.category as Operations["P043"]["body"]["property_category"],
  });
  return (
    <>
      <section>
        <h2 data-guide="profile">Professional profile</h2>
        <p>
          <ShieldCheck /> {p ? label(p.state) : "Create your public profile"}
        </p>
        <Action
          name="Save profile"
          done={ctx.refresh}
          run={(v, key) =>
            call("P229", {
              key,
              body: {
                ...firm,
                version: p?.version,
                display_name: v.name,
                bio: v.bio,
                languages: v.languages
                  .split(",")
                  .map((x) => x.trim())
                  .filter(Boolean),
              },
            })
          }
        >
          <label>
            Public name
            <input
              name="name"
              required
              defaultValue={p?.display_name || ctx.me.display_name}
              minLength={2}
              maxLength={120}
            />
          </label>
          <label>
            Professional introduction
            <textarea name="bio" defaultValue={p?.bio} maxLength={2000} />
          </label>
          <label>
            Language codes, separated by commas
            <input
              required
              name="languages"
              defaultValue={p?.languages?.join(", ") || "en"}
            />
          </label>
        </Action>
        {p && p.state === "PUBLISHED" ? (
          <Action
            name="Pause public profile"
            confirm
            done={ctx.refresh}
            run={(_, key) => call("P230", { key, body: firm })}
          />
        ) : (
          p &&
          ["DRAFT", "PAUSED"].includes(p.state) && (
            <Action
              name="Publish profile"
              confirm
              done={ctx.refresh}
              run={(_, key) =>
                call("P231", {
                  key,
                  body: { ...firm, version: p.version, consent: true },
                })
              }
            >
              <label>
                <input type="checkbox" required style={{ width: 22 }} /> I
                consent to public directory visibility for this profile and its
                published services.
              </label>
            </Action>
          )
        )}
      </section>
      {p && (
        <>
          {p.state === "PUBLISHED" && <PublicProfile ctx={ctx} id={p.id} />}
          <Panel
            op="P250"
            ctx={ctx}
            title="Service areas"
            args={{ query: firm }}
          >
            {(d) => (
              <>
                <Rows items={d.items}>
                  {(a) => <ServiceRegion ctx={ctx} key={a.id} a={a} />}
                </Rows>
                <Action
                  name="Add service area"
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P251", {
                      key,
                      body: {
                        ...firm,
                        region_code: v.region,
                        city: v.city || undefined,
                      },
                    })
                  }
                >
                  <label>
                    Service region
                    <input name="region" required placeholder="NG-LA" />
                  </label>
                  <label>
                    City (optional)
                    <input name="city" />
                  </label>
                </Action>
              </>
            )}
          </Panel>
          <Panel op="P042" ctx={ctx} title="Capacity" args={{ query: firm }}>
            {(d) => (
              <>
                <Rows items={d.items}>
                  {(c) => <Capacity ctx={ctx} key={c.id} c={c} />}
                </Rows>
                <Action
                  name="Set capacity"
                  done={ctx.refresh}
                  run={(v, key) =>
                    call("P043", {
                      key,
                      body: {
                        ...firm,
                        ...scope(v),
                        region_code: v.region,
                        max_units: Number(v.units),
                      },
                    })
                  }
                >
                  {choices}
                  <label>
                    Capacity region
                    <input required name="region" placeholder="NG-LA" />
                  </label>
                  <label>
                    Maximum units
                    <input name="units" required type="number" min={1} />
                  </label>
                </Action>
              </>
            )}
          </Panel>
          <Panel
            op="P155"
            ctx={ctx}
            title="Service packages"
            args={{ query: firm }}
          >
            {(d) => (
              <>
                <Rows items={d.items}>
                  {(pkg) => (
                    <article key={pkg.id}>
                      <Row
                        title={pkg.current_version?.name || label(pkg.key)}
                        state={pkg.state}
                        sub={pkg.current_version?.description}
                      />
                      <PackageHistory id={pkg.id} ctx={ctx} />
                      {pkg.current_version?.state === "DRAFT" && (
                        <Action
                          name="Publish package"
                          confirm
                          done={ctx.refresh}
                          run={(_, key) =>
                            call("P159", { key, path: { package_id: pkg.id } })
                          }
                        />
                      )}
                      {pkg.state === "PUBLISHED" && (
                        <>
                          <Pricing ctx={ctx} pkg={pkg} />
                          <Action
                            name="Retire package"
                            confirm
                            done={ctx.refresh}
                            run={(_, key) =>
                              call("P160", {
                                key,
                                path: { package_id: pkg.id },
                              })
                            }
                          />
                        </>
                      )}
                    </article>
                  )}
                </Rows>
                <details>
                  <summary>Create service package</summary>
                  <Action
                    name="Save package"
                    done={ctx.refresh}
                    run={(v, key) =>
                      call("P156", {
                        key,
                        body: {
                          ...firm,
                          ...scope(v),
                          key: v.code,
                          name: v.name,
                          description: v.description,
                          terms: v.terms,
                        },
                      })
                    }
                  >
                    {choices}
                    <label>
                      Package name
                      <input name="name" required minLength={3} />
                    </label>
                    <label>
                      Short code
                      <input
                        name="code"
                        required
                        placeholder="LONG_LET"
                        pattern="[A-Z][A-Z0-9_]{1,63}"
                      />
                    </label>
                    <label>
                      Service description
                      <textarea name="description" />
                    </label>
                    <label>
                      Package terms
                      <textarea name="terms" />
                    </label>
                  </Action>
                </details>
              </>
            )}
          </Panel>
        </>
      )}
    </>
  );
}

type Product = Exclude<
  Operations["P278"]["body"]["target_product"],
  "property-manager"
>;
const scopes: Record<string, string> = {
  "profile.basic": "Basic profile",
  "identity.status": "Verification status",
  "properties.read": "Read property details",
  "acquisitions.read": "Read acquisitions",
  "projects.read": "Read projects",
  "records.read": "Read property records",
  "engagements.read": "Read professional engagements",
};
const products: Record<Product, string> = {
  marketplace: "Marketplace",
  "property-operations": "Property Operations",
  "professional-services": "Professional Services",
  artisan: "Artisan",
};
function LinkRequest({ refresh }: { refresh: () => void }) {
  const [product, setProduct] = useState<Product>("property-operations");
  const [field, choose] = useState("ownesto_id");
  const [address, change] = useState("");
  const [challenge, issue] = useState<Result<"P279">>();
  const [proof, verify] = useState<Result<"P280">>();
  const [notice, setNotice] = useState("");
  const contact = field !== "ownesto_id";
  function reset() {
    issue(undefined);
    verify(undefined);
    change("");
    setNotice("");
  }
  return (
    <details>
      <summary>Link another Ownesto account</summary>
      <p>
        Choose your other app and what you want to share. Only request a link to
        your own account. Accept it in the other app within ten minutes. A link
        does not grant management, company or payment authority.
      </p>
      <label>
        Other application
        <select
          value={product}
          onChange={(e) => {
            setProduct(e.target.value as Product);
            reset();
          }}
        >
          {Object.entries(products).map(([v, n]) => (
            <option key={v} value={v}>
              {n}
            </option>
          ))}
        </select>
      </label>
      <label>
        Find by
        <select
          value={field}
          onChange={(e) => {
            choose(e.target.value);
            reset();
          }}
        >
          <option value="ownesto_id">Ownesto ID</option>
          <option value="email">Verified email</option>
          <option value="phone">Verified phone</option>
        </select>
      </label>
      {contact && !challenge && (
        <Action
          name="Send contact code"
          done={() => {}}
          run={async (v) => {
            const target = v.contact.trim();
            const r = await call("P279", { body: { [field]: target } });
            change(target);
            issue(r);
          }}
        >
          <label>
            {field === "phone" ? "Phone with country code" : "Email address"}
            <input
              name="contact"
              type={field === "email" ? "email" : "tel"}
              required
              pattern={field === "phone" ? "\\+[0-9]{7,15}" : undefined}
            />
          </label>
        </Action>
      )}
      {challenge && !proof && (
        <Action
          name="Verify contact"
          done={() => {}}
          run={async (v) =>
            verify(
              await call("P280", {
                body: { challenge_id: challenge.challenge_id, code: v.code },
              }),
            )
          }
        >
          <label>
            Code sent to {address}
            <input
              name="code"
              required
              inputMode="numeric"
              pattern="[0-9]{6}"
              autoComplete="one-time-code"
            />
          </label>
          <p>Expires {date(challenge.expires_at)}</p>
        </Action>
      )}
      {challenge && <button onClick={reset}>Use a new contact code</button>}
      {(!contact || proof) && (
        <Action
          key={product + field + (proof?.contact_challenge_id || "")}
          name="Request link"
          confirm
          done={refresh}
          run={async (v, key) => {
            const selected = Object.keys(scopes).filter((s) => v[s] === "on");
            if (!selected.length) throw new Problem(400, "NO_SCOPES");
            const r = await call("P278", {
              key,
              body: {
                target_product: product,
                scopes: selected,
                purpose: v.purpose.trim(),
                ...(contact
                  ? {
                      [field]: address,
                      contact_challenge_id: proof!.contact_challenge_id,
                    }
                  : { ownesto_id: v.own.toUpperCase() }),
              },
            });
            reset();
            setNotice(
              "Request recorded. Check your other account before " +
                date(r.expires_at) +
                ".",
            );
          }}
        >
          {!contact && (
            <label>
              Other Ownesto ID
              <input
                name="own"
                required
                maxLength={10}
                pattern="[a-zA-Z0-9]{1,10}"
              />
            </label>
          )}
          <label>
            Reason for sharing
            <input name="purpose" minLength={3} maxLength={200} required />
          </label>
          <fieldset>
            <legend>What to share</legend>
            {Object.entries(scopes)
              .filter(([id]) =>
                [
                  "profile.basic",
                  "identity.status",
                  "properties.read",
                  ...{
                    marketplace: [
                      "acquisitions.read",
                      "projects.read",
                      "records.read",
                    ],
                    "property-operations": ["projects.read", "records.read"],
                    artisan: ["engagements.read"],
                    "professional-services": ["engagements.read"],
                  }[product],
                ].includes(id),
              )
              .map(([id, text]) => (
                <label key={id}>
                  <input type="checkbox" name={id} />
                  {text}
                </label>
              ))}
          </fieldset>
        </Action>
      )}
      {notice && <p role="status">{notice}</p>}
    </details>
  );
}
function LinkCenter({ ctx: parent }: { ctx: Context }) {
  // Refetch the active list after consent changes without dismissing it.
  const [updates, setUpdates] = useState(0);
  const ctx = { ...parent, epoch: parent.epoch + updates };
  const tabs = {
    P277: "Requests",
    P271: "Linked accounts",
    P273: "Alerts",
    P272: "Consent history",
  };
  const [tab, select] = useState<keyof typeof tabs>("P277");
  const [pages, setPages] = useState<string[]>([]);
  const query = { limit: 10, before: pages.at(-1) };
  function refresh() {
    setPages([]);
    setUpdates((value) => value + 1);
  }
  function pager(rows: { id: string }[]) {
    return (
      <div className="actions">
        {pages.length > 0 && (
          <button onClick={() => setPages(pages.slice(0, -1))}>Newer</button>
        )}
        {rows.length === 10 && (
          <button onClick={() => setPages([...pages, rows[9].id])}>
            Older
          </button>
        )}
      </div>
    );
  }
  function decision(
    row: { id: string; version: number },
    ref: "P274" | "P275" | "P276" | "P281" | "P282" | "P283" | "P284",
    name: string,
    consent_hash?: string,
  ) {
    return (
      <Action
        name={name}
        confirm
        done={refresh}
        run={(_, key) =>
          call(ref, {
            path: { id: row.id },
            key,
            body: {
              version: row.version,
              consent_hash,
              reason:
                ref === "P276"
                  ? "NOT_NEEDED"
                  : ref === "P274" || ref === "P284"
                    ? "NOT_ME"
                    : undefined,
            },
          })
        }
      />
    );
  }
  const describe = (list: string[] | null) =>
    list?.map((k) => scopes[k] || k).join(" · ");
  return (
    <>
      <Panel op="P285" ctx={ctx} title="Your Ownesto ID">
        {(id) => (
          <>
            <h3>{id.ownesto_id || label(id.status)}</h3>
            <p>
              This permanent ID identifies your account. Keep sign-in codes
              private.
            </p>
            <StepUp />
            {id.can_link && <LinkRequest refresh={refresh} />}
          </>
        )}
      </Panel>
      <section>
        <h2>Account connections</h2>
        <div className="actions">
          {(Object.keys(tabs) as Array<keyof typeof tabs>).map((k) => (
            <button
              key={k}
              aria-pressed={tab === k}
              className={tab === k ? "primary" : ""}
              onClick={() => {
                select(k);
                setPages([]);
              }}
            >
              {tabs[k]}
            </button>
          ))}
        </div>
        {tab === "P277" && (
          <Panel op="P277" args={{ query }} ctx={ctx} title={tabs[tab]}>
            {(rows) => (
              <>
                <Rows items={rows}>
                  {(r) => (
                    <article key={r.id}>
                      <Row
                        title={label(r.direction) + " · " + label(r.product)}
                        state={r.state}
                        sub={[r.masked_name, r.ownesto_id]
                          .filter(Boolean)
                          .join(" · ")}
                      />
                      <p>{r.purpose}</p>
                      <p>{describe(r.scopes)}</p>
                      {r.state === "PENDING" && (
                        <>
                          <p>Expires {date(r.expires_at)}</p>
                          <div className="actions">
                            {r.direction === "INCOMING" ? (
                              <>
                                {r.consent_hash && r.scopes?.length
                                  ? decision(
                                      r,
                                      "P281",
                                      "Approve sharing",
                                      r.consent_hash,
                                    )
                                  : null}
                                {decision(r, "P283", "Decline request")}
                                {decision(r, "P284", "Report and block")}
                              </>
                            ) : (
                              decision(r, "P282", "Cancel request")
                            )}
                          </div>
                        </>
                      )}
                    </article>
                  )}
                </Rows>
                {pager(rows)}
              </>
            )}
          </Panel>
        )}
        {tab === "P271" && (
          <Panel
            op="P271"
            args={{ query: { ...query, ended: "true" } }}
            ctx={ctx}
            title={tabs[tab]}
          >
            {(rows) => (
              <>
                <Rows items={rows}>
                  {(r) => (
                    <article key={r.id}>
                      <Row
                        title={label(r.product) + " · " + r.ownesto_id}
                        state={r.state}
                        sub={r.masked_name}
                      />
                      <p>
                        {label(r.sharing)} · {describe(r.scopes)}
                      </p>
                      <div className="actions">
                        {r.can_restore &&
                          decision(r, "P275", "Restore sharing")}
                        {r.state === "ACTIVE" &&
                          decision(r, "P274", "Report unknown link")}
                        {r.state !== "REVOKED" &&
                          decision(r, "P276", "End sharing")}
                      </div>
                    </article>
                  )}
                </Rows>
                {pager(rows)}
              </>
            )}
          </Panel>
        )}
        {tab === "P273" && (
          <Panel op="P273" args={{ query }} ctx={ctx} title={tabs[tab]}>
            {(rows) => (
              <>
                <Rows items={rows}>
                  {(r) => (
                    <Row
                      key={r.id}
                      title={r.message}
                      sub={date(r.occurred_at)}
                    />
                  )}
                </Rows>
                {pager(rows)}
              </>
            )}
          </Panel>
        )}
        {tab === "P272" && (
          <Panel op="P272" args={{ query }} ctx={ctx} title={tabs[tab]}>
            {(rows) => (
              <>
                <Rows items={rows}>
                  {(r) => (
                    <Row
                      key={r.id}
                      title={label(r.action) + " · " + label(r.product)}
                      sub={[
                        date(r.occurred_at),
                        r.ownesto_id,
                        describe(r.scopes),
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    />
                  )}
                </Rows>
                {pager(rows)}
              </>
            )}
          </Panel>
        )}
      </section>
    </>
  );
}

function payoutUpdate(p: {
  id: string;
  created_at: string;
  state: string;
  reason_code?: string | null;
}) {
  const notes: Record<string, string> = {
    PENDING_APPROVAL:
      "Awaiting independent review. No transfer has been approved.",
    APPROVED: "Approved for transfer. Check back for payment confirmation.",
    INITIATED:
      "Transfer in progress. Refresh for an update without submitting again.",
    PENDING_READBACK:
      "Transfer unconfirmed. Refresh this request and do not submit again.",
    PAID: "Payment confirmed by the payment service.",
    REVERSED:
      "Payment reversed. Contact support with this reference before taking further action.",
    FAILED: "The transfer failed. Contact support with this reference.",
    REJECTED:
      "Request declined. Review the decision with support before taking further action.",
  };
  const note =
    p.reason_code === "PAYMENT_CONTEXT_MISMATCH"
      ? "Transfer details need review. Contact support with this reference. Do not submit again."
      : (notes[p.state] ?? notes.PENDING_READBACK);
  return date(p.created_at) + " · " + note + " Reference " + p.id;
}

function Finance({
  ctx,
  id,
  filter,
}: {
  ctx: Context;
  id: string;
  filter: string;
}) {
  const query = { firm_id: ctx.workspace || undefined };
  const canManage = ctx.manageFirm;
  const wallets = useRead("P162", { query }, ctx.epoch);
  const [feePage, setFeePage] = useState(0);
  const [payoutPage, setPayoutPage] = useState(0);
  const limit = 25;
  const pages = (
    page: number,
    hasMore: boolean,
    setPage: (n: number) => void,
    items: string,
  ) =>
    (page > 0 || hasMore) && (
      <nav aria-label={items + " pages"} className="actions">
        <button disabled={!page} onClick={() => setPage(page - 1)}>
          Newer {items}
        </button>
        <span aria-live="polite">Page {page + 1}</span>
        <button disabled={!hasMore} onClick={() => setPage(page + 1)}>
          Older {items}
        </button>
      </nav>
    );
  const payouts = useRead(
    "P164",
    {
      query: {
        ...query,
        ...(id ? { obligation_id: id } : { limit, offset: payoutPage * limit }),
      },
    },
    ctx.epoch,
  );
  const [range, choose] = useState<{ from?: string; to?: string }>({});
  const [tab, set] = useState("Fees");
  const [status, tell] = useState("");
  const refresh = ctx.refresh;
  async function financial(kind: string, send: (key: string) => Promise<void>) {
    if (!navigator.locks) throw new Problem(503, "LOCK_UNAVAILABLE");
    const salt = JSON.stringify([ctx.me.id, ctx.workspace, kind]);
    const digest = await crypto.subtle.digest(
      "SHA-256",
      new TextEncoder().encode(salt),
    );
    const slot =
      "pm.finance." +
      Array.from(new Uint8Array(digest), (n) =>
        n.toString(16).padStart(2, "0"),
      ).join("");
    return navigator.locks.request(slot, async () => {
      const key = localStorage.getItem(slot) || crypto.randomUUID();
      localStorage.setItem(slot, key);
      try {
        await send(key);
        localStorage.removeItem(slot);
      } catch (error) {
        if (
          error instanceof Problem &&
          [400, 403, 404, 422].includes(error.status)
        )
          localStorage.removeItem(slot);
        throw error;
      }
    });
  }
  if (id)
    return (
      <Panel
        op="P072"
        ctx={ctx}
        args={{ query, path: { obligation_id: id } }}
        title="Fee details"
      >
        {({ obligation: f, history }) => {
          const c = f.collection,
            amount = available(c);
          const wallet = wallets.data?.items.find(
            (w) =>
              w.currency === f.currency &&
              w.state === "PAYOUT_READY" &&
              w.payout_account_id,
          );
          const existing = payouts.data?.items.find(
            (p) => p.obligation_id === id,
          );
          return (
            <>
              <button onClick={() => ctx.go("finance")}>All fees</button>
              <Row
                title={money(f.amount_minor, f.currency)}
                sub={f.description || label(f.charge_type)}
                state={f.state}
              />
              <p>
                {f.period_start} – {f.period_end} · Due {f.due_on}
              </p>
              {c.read_at && <p>Last confirmed by Payment {date(c.read_at)}</p>}
              {(
                [
                  ["Commission", c.commission_minor],
                  ["Net earnings", c.net_minor],
                  ["Released", c.released_minor],
                  ["Reserved, including paid", c.reserved_minor],
                  ["Paid", c.paid_minor],
                  ["Refunded", c.refunded_minor],
                ] as const
              ).map(
                ([name, value]) =>
                  value !== undefined && (
                    <Row
                      key={name}
                      title={name}
                      sub={money(value, f.currency)}
                    />
                  ),
              )}
              {c.allocation_id ? (
                <Action
                  name="Refresh payment status"
                  done={refresh}
                  run={(_, key) =>
                    call("P073", { key, query, path: { obligation_id: id } })
                  }
                />
              ) : (
                <p>No allocation has been confirmed.</p>
              )}
              {existing ? (
                <Row
                  title={
                    "Payout · " +
                    money(existing.amount_minor, existing.currency)
                  }
                  state={existing.state}
                  sub={payoutUpdate(existing)}
                />
              ) : (
                f.state === "SETTLED" &&
                canManage && (
                  <>
                    {!wallets.data ? (
                      <Loading {...wallets} />
                    ) : !wallet ? (
                      <p>Set up a verified payout account in Finance first.</p>
                    ) : !payouts.data ? (
                      <Loading {...payouts} />
                    ) : amount === null ? (
                      <p>
                        Refresh your payment status to confirm what is
                        available.
                      </p>
                    ) : amount === 0 ? (
                      <p>No unreserved earnings are available on this fee.</p>
                    ) : (
                      <>
                        <p>
                          Request the released balance for the verified
                          destination ending{" "}
                          {wallet.payout_account_id?.slice(-4)}. Payment
                          requires separate approval.
                        </p>
                        <Action
                          name={
                            "Request payout of " + money(amount, f.currency)
                          }
                          confirm
                          done={refresh}
                          run={() =>
                            financial("payout." + id, async (key) => {
                              const live = await call("P073", {
                                key: key + "_check",
                                query,
                                path: { obligation_id: id },
                              });
                              if (
                                live.id !== id ||
                                f.id !== id ||
                                live.agreement_id !== f.agreement_id ||
                                live.agreement_version_id !==
                                  f.agreement_version_id ||
                                live.state !== "SETTLED" ||
                                live.currency !== f.currency ||
                                available(live.collection) !== amount ||
                                live.collection.line_id !== c.line_id
                              )
                                throw new Problem(409, "VERSION_CONFLICT");
                              const lookup = {
                                query: { ...query, obligation_id: id },
                              };
                              const before = await call("P164", lookup);
                              if (before.has_more || before.items.length)
                                throw new Problem(409, "PAYOUT_REVIEW");
                              let accepted = false;
                              try {
                                const receipt = await call("P165", {
                                  key,
                                  body: {
                                    ...query,
                                    obligation_id: id,
                                    expected_line_id: c.line_id,
                                    expected_currency: f.currency,
                                    expected_amount_minor: amount,
                                    expected_payout_account_id:
                                      wallet.payout_account_id!,
                                  },
                                });
                                accepted = true;
                                const after = await call("P164", lookup);
                                if (
                                  !matchesPayout(receipt, after, {
                                    obligation_id: id,
                                    line_id: c.line_id!,
                                    beneficiary_id: wallet.id,
                                    amount_minor: amount,
                                    currency: f.currency,
                                  })
                                )
                                  throw new Problem(409, "PAYOUT_REVIEW");
                              } catch (error) {
                                if (
                                  !accepted &&
                                  error instanceof Problem &&
                                  [400, 403, 404, 422].includes(error.status)
                                )
                                  throw error;
                                throw new Problem(409, "PAYOUT_REVIEW");
                              }
                            })
                          }
                        />
                      </>
                    )}
                  </>
                )
              )}
              <h3>Fee history</h3>
              <Rows items={history}>
                {(h) => (
                  <Row
                    key={h.created_at + h.to_state}
                    title={label(h.to_state)}
                    sub={
                      date(h.created_at) +
                      (h.reason_code ? " · " + label(h.reason_code) : "")
                    }
                  />
                )}
              </Rows>
            </>
          );
        }}
      </Panel>
    );
  return (
    <>
      <div className="actions">
        {["Fees", "Statements", "Earnings", "Payouts", "Wallets"].map(
          (name) => (
            <button
              key={name}
              data-guide={name}
              aria-pressed={tab === name}
              className={tab === name ? "primary" : ""}
              onClick={() => {
                set(name);
                tell("");
              }}
            >
              {name}
            </button>
          ),
        )}
      </div>
      {status && <p role="status">{status}</p>}
      {tab === "Fees" && (
        <>
          <Panel
            ctx={ctx}
            op="P070"
            args={{
              query: {
                ...query,
                state: filter,
                limit,
                offset: feePage * limit,
              },
            }}
            title={filter ? label(filter) + " fees" : "Fee obligations"}
          >
            {(d) => (
              <>
                {filter && (
                  <button onClick={() => ctx.go("finance")}>
                    Clear filter
                  </button>
                )}
                <Rows items={d.items}>
                  {(f) => (
                    <Row
                      key={f.id}
                      title={money(f.amount_minor, f.currency)}
                      sub={label(f.charge_type) + " · Due " + f.due_on}
                      state={f.state}
                      open={() => ctx.go("finance/" + f.id)}
                    />
                  )}
                </Rows>
                {pages(feePage, d.has_more, setFeePage, "fees")}
              </>
            )}
          </Panel>
          <details>
            <summary>Request an additional service fee</summary>
            <ContractList ctx={ctx} op="P002" active title="Active agreements">
              {(d) => (
                <Rows
                  items={d.items.filter(
                    (a) =>
                      a.state === "ACTIVE" &&
                      (a.firm_id || "") === ctx.workspace,
                  )}
                >
                  {(a) => (
                    <details key={a.id}>
                      <summary>
                        {a.terms.service.name} · {a.starts_on} · {short(a.id)}
                      </summary>
                      <p>
                        The payer must approve this request before it becomes
                        payable.
                      </p>
                      <Action
                        name="Request fee"
                        confirm
                        done={refresh}
                        run={(v) =>
                          financial("extra." + a.id, async (key) => {
                            const currency = a.terms.price.currency;
                            const amount_minor = feeValue(v.amount, currency);
                            if (!amount_minor)
                              throw new Problem(400, "INVALID_AMOUNT");
                            const request = await call("P071", {
                              key,
                              body: {
                                ...query,
                                currency,
                                amount_minor,
                                agreement_id: a.id,
                                expected_version_id: a.current_version_id,
                                description: v.description.trim(),
                              },
                            });
                            ctx.go("finance/" + request.id);
                          })
                        }
                      >
                        <label>
                          Work provided
                          <textarea
                            minLength={3}
                            maxLength={300}
                            name="description"
                            required
                          />
                        </label>
                        <label>
                          Amount in {a.terms.price.currency}
                          <input
                            required
                            name="amount"
                            inputMode="decimal"
                            maxLength={16}
                          />
                        </label>
                      </Action>
                    </details>
                  )}
                </Rows>
              )}
            </ContractList>
          </details>
        </>
      )}
      {tab === "Statements" && (
        <>
          <section>
            <h2>Statement dates</h2>
            <p>
              Includes fees whose service period starts within these UTC dates.
            </p>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                const f = new FormData(e.currentTarget);
                const from = f.get("from") + "T00:00:00Z",
                  to = f.get("to") + "T23:59:59Z";
                if (from >= to) {
                  tell("Choose an end date on or after the start date.");
                  return;
                }
                tell("");
                choose({ from, to });
              }}
            >
              <label>
                From
                <input type="date" name="from" required />
              </label>
              <label>
                Through
                <input type="date" name="to" required />
              </label>
              <button>Apply dates</button>
            </form>
          </section>
          <Panel
            op="P069"
            ctx={ctx}
            args={{ query: { ...query, ...range } }}
            title="Statement"
          >
            {(d) => (
              <>
                <p>
                  {d.period.from.slice(0, 10)} – {d.period.to.slice(0, 10)}
                </p>
                <Rows items={d.lines}>
                  {(l) => (
                    <Row
                      key={l.currency + l.state + l.charge_type}
                      title={money(l.amount_minor, l.currency)}
                      sub={label(l.charge_type) + " · " + l.count + " fees"}
                      state={l.state}
                    />
                  )}
                </Rows>
              </>
            )}
          </Panel>
        </>
      )}
      {tab === "Earnings" && (
        <Panel
          op="P068"
          ctx={ctx}
          args={{ query }}
          title="Earnings by currency"
        >
          {(d) => (
            <>
              <p>
                Payment balances · {label(d.balances_status)}. Net fees may
                still be awaiting release.
              </p>
              <Rows items={d.fees}>
                {(l) => (
                  <Row
                    key={l.currency + l.state}
                    title={money(l.net_minor, l.currency) + " net"}
                    sub={
                      money(l.gross_minor, l.currency) +
                      " gross · " +
                      money(l.commission_minor, l.currency) +
                      " commission"
                    }
                    state={l.state}
                    open={() => {
                      set("Fees");
                      ctx.go("finance?" + l.state);
                    }}
                  />
                )}
              </Rows>
            </>
          )}
        </Panel>
      )}
      {tab === "Payouts" && (
        <section>
          <h2 data-guide="payout">Payout requests</h2>
          {payouts.data ? (
            <Rows items={payouts.data.items}>
              {(p) => (
                <Row
                  key={p.id}
                  title={money(p.amount_minor, p.currency)}
                  sub={payoutUpdate(p)}
                  state={p.state}
                  open={() => ctx.go("finance/" + p.obligation_id)}
                />
              )}
            </Rows>
          ) : (
            <Loading {...payouts} />
          )}
          {payouts.data &&
            pages(payoutPage, payouts.data.has_more, setPayoutPage, "payouts")}
        </section>
      )}
      {tab === "Wallets" && (
        <section>
          <h2>Earnings wallets</h2>
          {wallets.data ? (
            <Rows items={wallets.data.items}>
              {(w) => (
                <Row
                  key={w.id}
                  title={w.currency + " · " + label(w.role)}
                  state={w.state}
                  sub={
                    w.payout_account_id
                      ? "Destination ending " + w.payout_account_id.slice(-4)
                      : "No payout destination"
                  }
                />
              )}
            </Rows>
          ) : (
            <Loading {...wallets} />
          )}
          {canManage && (
            <details>
              <summary>Open an earnings wallet</summary>
              <p>
                Verify your identity or business first. This lets you receive
                management fees in one currency. A payout needs a separate
                verified destination and approval.
              </p>
              <Action
                name="Open wallet"
                confirm
                done={refresh}
                run={(v) =>
                  financial(
                    "wallet." + v.currency.toUpperCase(),
                    async (key) => {
                      const currency = v.currency.toUpperCase();
                      const read = await call("P163", {
                        key,
                        body: { ...query, currency },
                      });
                      if (
                        read.currency !== currency ||
                        read.owner_id !== (ctx.workspace || ctx.me.id)
                      )
                        throw new Problem(409, "VERSION_CONFLICT");
                    },
                  )
                }
              >
                <label>
                  Wallet currency
                  <input
                    name="currency"
                    defaultValue="NGN"
                    pattern="[A-Za-z]{3}"
                    required
                  />
                </label>
              </Action>
            </details>
          )}
          {canManage && (
            <details>
              <summary>Register a verified payout destination</summary>
              <p>
                Use a verified recipient reference from CosmicForge Pay. Never
                enter bank or card details.
              </p>
              <Action
                name="Register destination"
                done={refresh}
                confirm
                run={(v) =>
                  financial(
                    "beneficiary." + v.currency.toUpperCase(),
                    async (key) => {
                      const read = await call("P163", {
                        key,
                        body: {
                          ...query,
                          currency: v.currency.toUpperCase(),
                          beneficiary_ref: v.ref.trim(),
                          jurisdiction: v.country.toUpperCase(),
                        },
                      });
                      if (
                        read.currency !== v.currency.toUpperCase() ||
                        read.owner_id !== (ctx.workspace || ctx.me.id)
                      )
                        throw new Problem(409, "VERSION_CONFLICT");
                    },
                  )
                }
              >
                <label>
                  Currency code
                  <input
                    name="currency"
                    defaultValue="NGN"
                    pattern="[A-Za-z]{3}"
                    required
                  />
                </label>
                <label>
                  Country code
                  <input
                    name="country"
                    defaultValue="NG"
                    pattern="[A-Za-z]{2}"
                    required
                  />
                </label>
                <label>
                  Verified recipient reference
                  <input
                    name="ref"
                    maxLength={128}
                    autoComplete="off"
                    required
                  />
                </label>
              </Action>
            </details>
          )}
        </section>
      )}
    </>
  );
}
function available(c: Result<"P072">["obligation"]["collection"]) {
  const {
    released_minor: r,
    reserved_minor: s,
    paid_minor: p,
    net_minor: n,
  } = c;
  if (
    !c.line_id ||
    r === undefined ||
    s === undefined ||
    p === undefined ||
    n === undefined ||
    ![r, s, p, n].every(Number.isSafeInteger) ||
    p < 0 ||
    s < p ||
    r < s ||
    n < r ||
    n <= 0
  )
    return null;
  if (c.line_state === "PAID_OUT") return 0;
  return ["RELEASED", "AVAILABLE", "WITHDRAWAL_RESERVED"].includes(
    c.line_state || "",
  )
    ? r - s
    : null;
}

const teamPermissions: Record<string, string> = {
  "firm.manage": "Manage company details and payouts",
  "staff.manage": "Invite staff and manage access",
  "roles.manage": "Create team roles",
  "capacity.manage": "Edit capacity",
  "catalogue.publish": "Publish packages and pricing",
  "finance.view": "Review finance and request fees",
  "mandate.respond": "Respond to appointments",
  "shifts.manage": "Schedule staff",
  "listing.manage": "Manage listings",
  "viewing.coordinate": "Arrange viewings",
  "inspection.perform": "Perform inspections",
  "maintenance.coordinate": "Coordinate maintenance",
  "tenancy.coordinate": "Coordinate tenancies",
  "shortlet.operate": "Operate short stays",
  "dispatch.assign": "Assign field work",
  "report.submit": "Submit reports",
};
function Permissions({ caps }: { caps: string[] }) {
  return (
    <fieldset>
      <legend>Permissions</legend>
      {caps.length ? (
        caps.map((k) => (
          <label key={k}>
            <input type="checkbox" name={k} />
            {teamPermissions[k] || label(k)}
          </label>
        ))
      ) : (
        <p>No shared permissions for this selection.</p>
      )}
    </fieldset>
  );
}
const pickCaps = (caps: string[], v: Record<string, string>) =>
  caps.filter((c) => v[c] === "on");
const iso = (value: string) =>
  value ? new Date(value).toISOString() : undefined;
type Staff = Result<"P095">["items"][number];
const activeMember = (m: Staff) =>
  m.state === "ACTIVE" &&
  Date.parse(m.effective_from) <= Date.now() &&
  (!m.effective_to || Date.parse(m.effective_to) > Date.now());
function Company({ ctx }: { ctx: Context }) {
  const path = { firm_id: ctx.workspace };
  const [tab, open] = useState("Members");
  const [scheduleVersion, refreshSchedule] = useState(0);
  const change = ctx.refresh;
  const can = (permission: string) => ctx.capabilities.includes(permission);
  const staff = can("staff.manage");
  const sections = [
    "Members",
    "Company",
    "Roles",
    "Schedule",
    ...(staff ? ["Invitations", "Property access"] : []),
  ];
  const details = useRead("P091", { path }, ctx.epoch),
    members = useRead("P095", { path }, ctx.epoch),
    roles = useRead("P098", { path }, ctx.epoch),
    branches = useRead("P093", { path }, ctx.epoch),
    teams = useRead("P105", { path }, ctx.epoch);
  for (const read of [details, members, roles, branches, teams])
    if (!read.data) return <Loading {...read} />;
  const firm = details.data!;
  const live = members.data!.items.filter(activeMember);
  const who = (id: string) =>
    members.data!.items.find((m) => m.id === id)?.display_name ||
    "Former member";
  const assignable = roles.data!.items.filter((r) =>
    r.capabilities?.every(can),
  );
  const rolePicker = (required: boolean) => (
    <label>
      Role
      <select required={required} name="role">
        <option value="">
          {required ? "Select role" : "Keep current role"}
        </option>
        {assignable.map((r) => (
          <option key={r.id} value={r.id}>
            {r.name}
          </option>
        ))}
      </select>
    </label>
  );
  const branchPicker = (
    <label>
      Branch
      <select name="branch">
        <option value="">No change</option>
        {branches
          .data!.items.filter((b) => b.active)
          .map((b) => (
            <option key={b.id} value={b.id}>
              {b.name} · {b.city}
            </option>
          ))}
      </select>
    </label>
  );
  const teamPicker = (
    <label>
      Team
      <select name="team">
        <option value="">No change</option>
        {teams
          .data!.items.filter((b) => b.active)
          .map((b) => (
            <option key={b.id} value={b.id}>
              {b.name}
            </option>
          ))}
      </select>
    </label>
  );
  const staffOptions = (exclude?: string) =>
    live
      .filter((m) => m.id !== exclude)
      .map((m) => (
        <option key={m.id} value={m.id}>
          {m.display_name} · {label(m.role_key)}
        </option>
      ));
  return (
    <>
      <section>
        <Row
          title={firm.legal_name}
          sub={firm.trading_name || firm.country_code}
          state={firm.state}
        />
        <StepUp />
        <div className="actions">
          {sections.map((t) => (
            <button
              key={t}
              aria-pressed={tab === t}
              className={tab === t ? "primary" : ""}
              onClick={() => open(t)}
            >
              {t}
            </button>
          ))}
        </div>
      </section>
      {tab === "Company" && (
        <>
          <section>
            <h2>Company profile</h2>
            <p>
              {firm.country_code} · Registration {firm.registration_number}
            </p>
            {ctx.manageFirm && (
              <Action
                name="Save trading name"
                done={change}
                run={(v, key) =>
                  call("P092", {
                    key,
                    path,
                    body: { trading_name: v.name, version: firm.version },
                  })
                }
              >
                <label>
                  Trading name
                  <input
                    name="name"
                    defaultValue={firm.trading_name}
                    maxLength={120}
                    required
                  />
                </label>
              </Action>
            )}
          </section>
          <section>
            <h2>Branches</h2>
            <Rows items={branches.data!.items}>
              {(b) => (
                <Row
                  key={b.id}
                  title={b.name}
                  sub={[b.city, b.region_code].filter(Boolean).join(" · ")}
                  state={b.active ? "Active" : "Inactive"}
                />
              )}
            </Rows>
            {ctx.manageFirm && (
              <details>
                <summary>Add a branch</summary>
                <Action
                  name="Create branch"
                  done={change}
                  run={(v, key) =>
                    call("P094", {
                      key,
                      path,
                      body: {
                        name: v.name,
                        city: v.city || undefined,
                        region_code: v.region.toUpperCase(),
                      },
                    })
                  }
                >
                  <label>
                    Branch name
                    <input name="name" required />
                  </label>
                  <label>
                    Region code
                    <input name="region" placeholder="NG-LA" required />
                  </label>
                  <label>
                    City
                    <input name="city" />
                  </label>
                </Action>
              </details>
            )}
          </section>
          <section>
            <h2>Teams</h2>
            <Rows items={teams.data!.items}>
              {(t) => (
                <Row
                  key={t.id}
                  title={t.name}
                  sub={
                    branches.data!.items.find((b) => b.id === t.branch_id)?.name
                  }
                  state={t.active ? "Active" : "Inactive"}
                />
              )}
            </Rows>
            {ctx.manageFirm && (
              <details>
                <summary>Add a team</summary>
                <Action
                  name="Create team"
                  done={change}
                  run={(v, key) =>
                    call("P106", {
                      key,
                      path,
                      body: { name: v.name, branch_id: v.branch || undefined },
                    })
                  }
                >
                  <label>
                    Team name
                    <input name="name" required />
                  </label>
                  {branchPicker}
                </Action>
              </details>
            )}
          </section>
        </>
      )}
      {tab === "Roles" && (
        <section>
          <h2>Team roles</h2>
          <Rows items={roles.data!.items}>
            {(r) => (
              <details key={r.id}>
                <summary>
                  {r.name} ·{" "}
                  {r.all_mandates ? "All mandates" : "Assigned properties"}
                </summary>
                <ul>
                  {r.capabilities?.map((c) => (
                    <li key={c}>{teamPermissions[c] || label(c)}</li>
                  ))}
                </ul>
                {r.currency && r.approval_limit_minor !== null && (
                  <p>
                    Approval limit {money(r.approval_limit_minor, r.currency)}
                  </p>
                )}
              </details>
            )}
          </Rows>
          {can("roles.manage") && (
            <details>
              <summary>Create a role</summary>
              <Action
                name="Create role"
                confirm
                done={change}
                run={(v, key) =>
                  call("P099", {
                    key,
                    path,
                    body: {
                      key: v.code.toUpperCase(),
                      name: v.name,
                      capabilities: pickCaps(ctx.capabilities, v),
                      ...(v.limit
                        ? {
                            approval_limit_minor: feeValue(
                              v.limit,
                              v.currency.toUpperCase(),
                            ),
                            currency: v.currency.toUpperCase(),
                          }
                        : {}),
                    },
                  })
                }
              >
                <label>
                  Role name
                  <input name="name" minLength={2} maxLength={120} required />
                </label>
                <label>
                  Short code
                  <input
                    name="code"
                    pattern="[A-Za-z][A-Za-z0-9_]{1,63}"
                    required
                  />
                </label>
                <Permissions caps={ctx.capabilities} />
                <label>
                  Approval limit, if applicable
                  <input name="limit" inputMode="decimal" />
                </label>
                <label>
                  Currency
                  <input
                    name="currency"
                    defaultValue="NGN"
                    pattern="[a-zA-Z]{3}"
                    required
                  />
                </label>
              </Action>
            </details>
          )}
        </section>
      )}
      {tab === "Members" && (
        <section>
          <h2 data-guide="team">Staff</h2>
          <Rows items={members.data!.items}>
            {(m) => (
              <details key={m.id}>
                <summary>
                  {m.display_name} · {label(m.role_key)} ·{" "}
                  {activeMember(m) ? "Active" : "Outside active term"}
                </summary>
                <p>{m.email}</p>
                <p>
                  From {date(m.effective_from)}{" "}
                  {m.effective_to && "until " + date(m.effective_to)}
                </p>
                <p>
                  {[
                    branches.data!.items.find((b) => b.id === m.branch_id)
                      ?.name,
                    teams.data!.items.find((t) => t.id === m.team_id)?.name,
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
                {staff && m.account_id !== ctx.me.id && (
                  <>
                    <Action
                      name="Update membership"
                      confirm
                      done={change}
                      run={(v, key) =>
                        call("P096", {
                          path: { ...path, member_id: m.id },
                          key,
                          body: {
                            role_id: v.role || undefined,
                            branch_id: v.branch || undefined,
                            team_id: v.team || undefined,
                            effective_to: iso(v.end),
                            version: m.version,
                          },
                        })
                      }
                    >
                      {rolePicker(false)}
                      {branchPicker}
                      {teamPicker}
                      <label>
                        End date and time
                        <input name="end" type="datetime-local" />
                      </label>
                    </Action>
                    <details>
                      <summary>Remove member</summary>
                      <p>
                        Access ends immediately. Review custody and open tasks
                        before continuing.
                      </p>
                      <Action
                        name={"Remove " + m.display_name}
                        confirm
                        done={change}
                        run={(v, key) =>
                          call("P097", {
                            path: { ...path, member_id: m.id },
                            key,
                            body: {
                              reason: v.reason,
                              successor_member_id: v.next || undefined,
                            },
                          })
                        }
                      >
                        <label>
                          Successor
                          <select name="next">
                            <option value="">No successor</option>
                            {staffOptions(m.id)}
                          </select>
                        </label>
                        <label>
                          Reason
                          <textarea
                            name="reason"
                            minLength={3}
                            maxLength={500}
                            required
                          />
                        </label>
                      </Action>
                    </details>
                  </>
                )}
              </details>
            )}
          </Rows>
        </section>
      )}
      {tab === "Schedule" && (
        <>
          <section>
            <h2>Shift schedule</h2>
            <p>Times use {Intl.DateTimeFormat().resolvedOptions().timeZone}.</p>
            {can("shifts.manage") && (
              <details key={scheduleVersion}>
                <summary>Schedule a shift</summary>
                <Action
                  name="Schedule shift"
                  done={() => refreshSchedule((value) => value + 1)}
                  run={(v, key) =>
                    call("P256", {
                      key,
                      body: {
                        ...path,
                        membership_id: v.member,
                        kind: v.kind as Operations["P256"]["body"]["kind"],
                        starts_at: iso(v.start)!,
                        ends_at: iso(v.end)!,
                      },
                    })
                  }
                >
                  <label>
                    Staff member
                    <select name="member" required>
                      <option value="">Choose a member</option>
                      {staffOptions()}
                    </select>
                  </label>
                  <label>
                    Shift type
                    <select name="kind">
                      {["REGULAR", "ON_CALL", "BACKUP", "EMERGENCY"].map(
                        (t) => (
                          <option key={t} value={t}>
                            {label(t)}
                          </option>
                        ),
                      )}
                    </select>
                  </label>
                  <label>
                    Starts
                    <input name="start" type="datetime-local" required />
                  </label>
                  <label>
                    Ends within 24 hours
                    <input name="end" type="datetime-local" required />
                  </label>
                </Action>
              </details>
            )}
          </section>
          <Panel
            ctx={{ ...ctx, epoch: ctx.epoch + scheduleVersion }}
            op="P255"
            args={{ query: path }}
            title="Upcoming shifts"
          >
            {(d) => (
              <Rows items={d.items}>
                {(s) => (
                  <Row
                    key={s.id}
                    title={who(s.membership_id) + " · " + label(s.kind)}
                    sub={date(s.starts_at) + " – " + date(s.ends_at)}
                    state={s.state}
                  />
                )}
              </Rows>
            )}
          </Panel>
        </>
      )}
      {staff && tab === "Invitations" && (
        <>
          <section>
            <h2>Invite a colleague</h2>
            {firm.state === "ACTIVE" ? (
              <Action
                name="Send staff invitation"
                done={change}
                confirm
                run={(v, key) =>
                  call("P103", {
                    key,
                    path,
                    body: {
                      email: v.email,
                      role_id: v.role,
                      team_id: v.team || undefined,
                      branch_id: v.branch || undefined,
                    },
                  })
                }
              >
                <label>
                  Work email
                  <input type="email" name="email" required />
                </label>
                {rolePicker(true)}
                {branchPicker}
                {teamPicker}
              </Action>
            ) : (
              <p>The company must be active before you can invite staff.</p>
            )}
          </section>
          <Panel op="P102" ctx={ctx} args={{ path }} title="Invitation history">
            {(d) => (
              <Rows items={d.items}>
                {(r) => (
                  <article key={r.id}>
                    <Row
                      title={r.email}
                      state={r.state}
                      sub={
                        roles.data!.items.find((role) => role.id === r.role_id)
                          ?.name +
                        " · Expires " +
                        date(r.expires_at)
                      }
                    />
                    {r.state === "PENDING" && (
                      <Action
                        name="Withdraw invitation"
                        done={change}
                        confirm
                        run={(_, key) =>
                          call("P104", {
                            key,
                            path: { ...path, invitation_id: r.id },
                          })
                        }
                      />
                    )}
                  </article>
                )}
              </Rows>
            )}
          </Panel>
        </>
      )}
      {staff && tab === "Property access" && (
        <>
          <Panel op="P100" ctx={ctx} args={{ path }} title="Assignments">
            {(d) => (
              <Rows items={d.items}>
                {(r) => (
                  <article key={r.id}>
                    <Row
                      title={
                        who(r.membership_id) + " · " + label(r.assignment_type)
                      }
                      sub={[
                        label(r.mandate_source) + " " + short(r.mandate_id),
                        ...(r.capabilities?.map(
                          (c) => teamPermissions[c] || label(c),
                        ) || []),
                      ].join(" · ")}
                      state={r.state}
                    />
                    {r.state === "ACTIVE" && (
                      <Action
                        name="Revoke assignment"
                        confirm
                        done={change}
                        run={(_, key) =>
                          call("P248", { key, path: { grant_id: r.id } })
                        }
                      />
                    )}
                  </article>
                )}
              </Rows>
            )}
          </Panel>
          <GrantAccess ctx={ctx} members={live} roles={roles.data!.items} />
        </>
      )}
    </>
  );
}
function GrantAccess({
  ctx,
  members,
  roles,
}: {
  ctx: Context;
  members: Staff[];
  roles: Result<"P098">["items"];
}) {
  const [id, select] = useState(""),
    [assignment, change] = useState("PRIMARY"),
    [page, move] = useState(0);
  const role = roles.find(
    (r) => r.id === members.find((m) => m.id === id)?.role_id,
  );
  const caps = (role?.capabilities || []).filter(
    (c) =>
      ctx.capabilities.includes(c) &&
      [
        "listing.manage",
        "viewing.coordinate",
        "inspection.perform",
        "maintenance.coordinate",
        "tenancy.coordinate",
        "shortlet.operate",
        "dispatch.assign",
        "report.submit",
      ].includes(c) &&
      (assignment !== "INSPECTION_ONLY" ||
        ["inspection.perform", "report.submit"].includes(c)) &&
      (assignment !== "VIEWING_ONLY" ||
        ["viewing.coordinate", "report.submit"].includes(c)),
  );
  return (
    <Panel
      ctx={ctx}
      op="P167"
      args={{
        query: {
          firm_id: ctx.workspace,
          freshness: "FRESH",
          limit: 25,
          offset: page * 25,
        },
      }}
      title="Assign a property"
    >
      {(p) => (
        <>
          <label>
            Staff member
            <select value={id} onChange={(e) => select(e.target.value)}>
              <option value="">Choose a colleague</option>
              {members.map((m) => (
                <option key={m.id} value={m.id}>
                  {m.display_name} · {label(m.role_key)}
                </option>
              ))}
            </select>
          </label>
          {role?.all_mandates ? (
            <p>This role already includes every mandate.</p>
          ) : (
            !!role && (
              <>
                <label>
                  Assignment
                  <select
                    value={assignment}
                    onChange={(e) => change(e.target.value)}
                  >
                    {[
                      "PRIMARY",
                      "BACKUP",
                      "TEMPORARY",
                      "INSPECTION_ONLY",
                      "VIEWING_ONLY",
                      "EMERGENCY",
                    ].map((t) => (
                      <option key={t} value={t}>
                        {label(t)}
                      </option>
                    ))}
                  </select>
                </label>
                <Rows
                  items={p.items.filter(
                    (m) =>
                      m.firm_id === ctx.workspace && m.freshness === "FRESH",
                  )}
                >
                  {(m) => (
                    <details
                      key={m.mandate_source + m.mandate_id + id + assignment}
                    >
                      <summary>
                        Property {short(m.property_id)} ·{" "}
                        {label(m.mandate_source)}
                      </summary>
                      <p>
                        Access is limited by the live source permissions for
                        this property.
                      </p>
                      <Action
                        name="Grant access"
                        confirm
                        done={ctx.refresh}
                        run={(v, key) =>
                          call("P101", {
                            key,
                            path: { firm_id: ctx.workspace },
                            body: {
                              membership_id: id,
                              mandate_id: m.mandate_id,
                              mandate_source: m.mandate_source as
                                "OWNER" | "BUSINESS",
                              assignment_type:
                                assignment as Operations["P101"]["body"]["assignment_type"],
                              capabilities: pickCaps(caps, v),
                              reason: v.reason || undefined,
                              effective_to: iso(v.end),
                            },
                          })
                        }
                      >
                        <Permissions caps={caps} />
                        <label>
                          Access ends{" "}
                          {assignment === "EMERGENCY"
                            ? "within 72 hours"
                            : assignment === "TEMPORARY"
                              ? "within 90 days"
                              : ""}
                          <input
                            name="end"
                            type="datetime-local"
                            required={["TEMPORARY", "EMERGENCY"].includes(
                              assignment,
                            )}
                          />
                        </label>
                        <label>
                          Reason
                          <textarea
                            name="reason"
                            minLength={3}
                            required={assignment === "EMERGENCY"}
                            maxLength={500}
                          />
                        </label>
                      </Action>
                    </details>
                  )}
                </Rows>
                <div className="actions">
                  {page > 0 && (
                    <button onClick={() => move(page - 1)}>
                      Earlier properties
                    </button>
                  )}
                  {p.has_more && (
                    <button onClick={() => move(page + 1)}>
                      More properties
                    </button>
                  )}
                </div>
              </>
            )
          )}
        </>
      )}
    </Panel>
  );
}
