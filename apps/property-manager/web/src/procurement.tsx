import { useState, type ReactNode } from "react";
import { Action, Panel, Row, Rows, type Context } from "./ui";
import { call, label, Problem, money, date } from "./api";
import type { Result } from "./models";
type Data = Record<string, unknown>;
type Form = Record<string, string>;
type Edit = (
  action: string,
  name: string,
  payload: (v: Form) => Data,
  fields?: ReactNode,
) => ReactNode;
type Receipt = Result<"P139">;
type Props = {
  ctx: Context;
  x: Result<"P167">["items"][number];
  edit: Edit;
  can: (k: string) => boolean;
  minor: (s: string, c: string) => number;
};
const text = (s: unknown) => (typeof s === "string" ? s : "");
const object = (o: unknown): Data =>
  o && typeof o === "object" && !Array.isArray(o) ? (o as Data) : {};
const rows = (a: unknown) => (Array.isArray(a) ? a.map(object) : []);
const nonnegative = (n: unknown): n is number =>
  typeof n === "number" && Number.isSafeInteger(n) && n >= 0;
const whole = (name: string, title: string, min = 1, max = 9999) => (
  <label>
    {title}
    <input
      name={name}
      type="number"
      defaultValue={min}
      min={min}
      max={max}
      required
    />
  </label>
);
const terms = (
  <label>
    Scope of work
    <textarea name="scope" minLength={5} maxLength={500} required />
  </label>
);
const deadline = (
  <label>
    Approval and dispatch deadline
    <input name="deadline" type="datetime-local" required />
  </label>
);
function expiry(v: Form) {
  const time = Date.parse(v.deadline);
  if (
    !Number.isFinite(time) ||
    time <= Date.now() ||
    time > Date.now() + 30 * 86400000
  )
    throw new Problem(400, "INVALID_DEADLINE");
  return new Date(time).toISOString();
}
function total(unit: number, count: string, extra: number, vat: number) {
  const result = unit * Number(count) + extra + vat;
  if (!Number.isSafeInteger(result) || result < 1 || result > 9000000000000000)
    throw new Problem(400, "INVALID_AMOUNT");
  return result;
}
const tax = (
  <label>
    Tax quoted by supplier in NGN
    <input
      name="tax"
      inputMode="decimal"
      required
      pattern="[0-9]+([.][0-9]{1,2})?"
    />
  </label>
);
export function Procurement({ ctx, x, edit, can, minor }: Props) {
  const [feedbackVersion, reload] = useState(0);
  const refreshFeedback = () => reload((n) => n + 1);
  const [tab, choose] = useState(""),
    [search, find] = useState<{ region: string; q: string }>(),
    [selected, select] = useState("");
  const [matches, setMatches] = useState<Result<"P232">>();
  const [pages, setPages] = useState<string[]>([]);
  const cursor = pages.at(-1);
  function pager(next?: string) {
    return (
      <div className="actions">
        {pages.length > 0 && (
          <button onClick={() => setPages((p) => p.slice(0, -1))}>
            Previous offers
          </button>
        )}
        {next && !pages.includes(next) && (
          <button onClick={() => setPages((p) => [...p, next])}>
            More offers
          </button>
        )}
      </div>
    );
  }
  const query = {
    mandate_source: x.mandate_source as "OWNER" | "BUSINESS",
    mandate_id: x.mandate_id,
  };
  const supply = [
    "SUPPLY_PURCHASE",
    "SUPPLY_SERVICE",
    "SUPPLY_RENTAL",
    "SUPPLY_RETURN",
  ].some(can);
  const modes = [
    ...(can("MAINTENANCE_CREATE") || can("MAINTENANCE_QUOTE_REQUEST")
      ? ["Artisans"]
      : []),
    ...(supply
      ? [
          "Vendors",
          "Materials",
          "Services",
          "Equipment",
          "Orders",
          "Rentals",
          "Warranties",
        ]
      : []),
  ];
  if (!modes.length) return null;
  const directory = [
    "Vendors",
    "Materials",
    "Services",
    "Equipment",
    "Artisans",
  ].includes(tab);
  const kind =
    tab === "Materials" ? "GOODS" : tab === "Services" ? "SERVICE" : "RENTAL";
  const path = { id: x.mandate_id, command_id: selected };
  const belongs = (r: Receipt) =>
    r.source_command.mandate_id === x.mandate_id &&
    r.source_command.property_id === x.property_id &&
    r.source_command.mandate_source === x.mandate_source &&
    r.source_command.actor_account_id === ctx.me.id;
  function receipt(r: Receipt) {
    const c = r.source_command,
      p = r.provider;
    if (!belongs(r) || c.id !== selected || (p && p.command_id !== selected))
      return <p role="alert">This receipt could not be verified.</p>;
    const src = object(c.payload);
    const amount = src.amount_minor;
    const claim =
      r.remedy === "CLAIM" &&
      c.action === "SUPPLY_PURCHASE" &&
      p?.state === "ACCEPTED" &&
      !!p.delivery_digest;
    const release =
      r.remedy === "RELEASE" &&
      (c.action === "SUPPLY_RENTAL" || c.action === "SUPPLY_PURCHASE") &&
      (p?.state === "HELD" || p?.state === "RESERVED");
    const rental = c.action === "SUPPLY_RENTAL";

    return (
      <>
        <Row
          title={"Source · " + label(c.action)}
          state={c.state}
          sub={date(c.created_at)}
        />
        <Row
          title="Supplier dispatch"
          state={r.dispatch_state || "UNCONFIRMED"}
          sub={r.observed_at ? date(r.observed_at) : "No response recorded"}
        />
        {p && <Row title="Supplier record" state={p.state} sub={p.id} />}
        {nonnegative(amount) && src.currency === "NGN" && (
          <p>
            {c.action === "SUPPLY_SERVICE"
              ? "Approved budget"
              : "Approved amount"}{" "}
            {money(amount, "NGN")}
          </p>
        )}
        {rental && p?.state === "HELD" && (
          <p>
            This hold reserves the equipment. Payment and collection still need
            confirmation from the principal.
          </p>
        )}
        {rental && p?.state === "CANCELLED" && (
          <p>The equipment hold was cancelled. No collection is due.</p>
        )}
        {c.state !== "COMMITTED" && (
          <p>
            Do not repeat this request. Check the original command in the inbox.
          </p>
        )}
        {c.state === "COMMITTED" &&
        p &&
        r.dispatch_state === "ACCEPTED" &&
        (claim || release) &&
        r.source_version &&
        p.version > 0 &&
        src.listing_id &&
        src.listing_version
          ? edit(
              "SUPPLY_RETURN",
              claim
                ? "Request a return or warranty remedy"
                : "Request release of this hold",
              (v) => ({
                original_command_id: c.id,
                source_version: r.source_version,
                listing_id: src.listing_id,
                listing_version: p.version,
                amount_minor: 0,
                currency: "NGN",
                scope: v.scope,
                deadline: expiry(v),
                ...(src.unit_id ? { unit_id: src.unit_id } : {}),
                ...(claim
                  ? { claim_kind: v.remedy, delivery_digest: p.delivery_digest }
                  : {}),
              }),
              <>
                {claim && (
                  <label>
                    Remedy
                    <select name="remedy">
                      <option value="RETURN">Return</option>
                      {!!p.warranty_days && (
                        <option value="WARRANTY">Warranty repair</option>
                      )}
                    </select>
                  </label>
                )}
                {claim ? (
                  terms
                ) : (
                  <label>
                    Reason for release
                    <textarea
                      name="scope"
                      minLength={5}
                      maxLength={500}
                      required
                    />
                  </label>
                )}
                {deadline}
              </>,
            )
          : null}
        {c.action === "SUPPLY_SERVICE" &&
          (p?.state !== "ACCEPTED" ||
            c.state !== "COMMITTED" ||
            r.dispatch_state !== "ACCEPTED") && (
            <p>
              Feedback opens after a confirmed booking. A request alone does not
              authorise entry.
            </p>
          )}
        {p?.state === "ACCEPTED" &&
          c.state === "COMMITTED" &&
          r.dispatch_state === "ACCEPTED" &&
          c.action === "SUPPLY_SERVICE" && (
            <Panel
              key={feedbackVersion}
              ctx={ctx}
              op="P140"
              title="Service feedback"
              args={{ path }}
            >
              {(d) => {
                if (
                  d.command_id !== selected ||
                  d.request_id !== p.id ||
                  d.source_digest !== c.digest
                )
                  return (
                    <p role="alert">
                      Feedback is unavailable for this command.
                    </p>
                  );
                const detail = (
                  <label>
                    What happened?
                    <textarea
                      name="detail"
                      minLength={10}
                      maxLength={1000}
                      required
                    />
                  </label>
                );
                const send = (
                  v: Form,
                  key: string,
                  kind: string,
                  parent_id?: string,
                ) =>
                  call("P141", {
                    key,
                    path,
                    body: {
                      kind,
                      version: d.version,
                      detail: v.detail,
                      report_digest: d.report_digest,
                      parent_id,
                      reason: v.reason,
                      ...(kind === "REVIEW"
                        ? {
                            independent: true,
                            dimensions: { quality: Number(v.score) },
                          }
                        : {}),
                    },
                  });
                return (
                  <>
                    {d.visit_state && <p>Visit · {label(d.visit_state)}</p>}
                    <Rows items={d.items || []}>
                      {(item) => (
                        <article key={item.id}>
                          <Row
                            title={label(item.kind)}
                            state={item.state}
                            sub={date(item.created_at)}
                          />
                          {item.can_appeal && (
                            <details>
                              <summary>Appeal decision</summary>
                              <Action
                                name="Request appeal"
                                confirm
                                done={refreshFeedback}
                                run={(v, key) =>
                                  send(v, key, "APPEAL", item.id)
                                }
                              >
                                {detail}
                              </Action>
                            </details>
                          )}
                        </article>
                      )}
                    </Rows>
                    {d.can_review &&
                      d.visit_state === "COMPLETED" &&
                      d.report_digest?.length === 64 && (
                        <details>
                          <summary>Review completed work</summary>
                          <Action
                            name="Submit review"
                            confirm
                            done={refreshFeedback}
                            run={(v, key) => send(v, key, "REVIEW")}
                          >
                            {whole("score", "Quality out of five", 1, 5)}
                            {detail}
                            <label>
                              <input required type="checkbox" />
                              This is my independent assessment.
                            </label>
                          </Action>
                        </details>
                      )}
                    <details>
                      <summary>Report an issue</summary>
                      <Action
                        name="Submit complaint"
                        confirm
                        done={refreshFeedback}
                        run={(v, key) => send(v, key, "COMPLAINT")}
                      >
                        <label>
                          Reason
                          <select name="reason">
                            {[
                              "QUALITY",
                              "DELIVERY",
                              "PAYMENT",
                              "WARRANTY",
                              "CONTRACT",
                              "UNSAFE_WORK",
                              "WORKMANSHIP",
                              "FRAUD",
                              "ABUSE",
                              "PRIVACY",
                              "REVIEW",
                              "COUNTERFEIT",
                            ].map((k) => (
                              <option key={k} value={k}>
                                {label(k)}
                              </option>
                            ))}
                          </select>
                        </label>
                        {detail}
                      </Action>
                    </details>
                  </>
                );
              }}
            </Panel>
          )}
      </>
    );
  }
  function offer(a: Result<"P259">["items"][number], source_version: number) {
    const propertyTypes = a.property_type || [];
    const termsOf = object(a.terms),
      draft = object((a as Data).draft);
    const rate = termsOf.rate_minor,
      deposit = termsOf.deposit_minor ?? 0;
    const base = {
      source_version,
      listing_id: text(a.id),
      listing_version: a.version,
      currency: "NGN",
    };
    if (!base.listing_id || !nonnegative(a.version) || !source_version)
      return null;
    return (
      <article key={base.listing_id}>
        <Row
          title={a.title || a.scope || a.name || label(kind)}
          sub={
            a.service_areas?.join(" · ") ||
            text(a.region) ||
            text(a.category_key)
          }
        />
        <p>{text(a.description) || text(draft.description)}</p>
        {kind === "GOODS" &&
          a.currency === "NGN" &&
          text(a.unit) &&
          rows(a.variants).map((sku) => {
            const unit = sku.price_minor;
            if (!nonnegative(unit) || !text(sku.id)) return null;
            return (
              <div key={text(sku.id)}>
                <Row
                  title={text(sku.label) || text(a.title)}
                  sub={money(unit, "NGN") + " per " + text(a.unit)}
                  state={sku.in_stock ? "IN_STOCK" : "UNAVAILABLE"}
                />
                {sku.in_stock === true &&
                  edit(
                    "SUPPLY_PURCHASE",
                    "Request purchase",
                    (v) => {
                      const vat = minor(v.tax, "NGN");
                      return {
                        ...base,
                        variant_id: sku.id,
                        unit: a.unit,
                        quantity: v.count,
                        amount_minor: total(unit, v.count, 0, vat),
                        goods_tax_minor: vat,
                        deadline: expiry(v),
                      };
                    },
                    <>
                      {whole("count", "Quantity")}
                      {tax}
                      {deadline}
                      <p>
                        {text(a.delivery_terms)} {text(a.return_terms)}
                      </p>
                    </>,
                  )}
              </div>
            );
          })}
        {kind === "RENTAL" &&
          nonnegative(rate) &&
          nonnegative(deposit) &&
          termsOf.currency === "NGN" && (
            <>
              <p>
                {money(rate, "NGN")} per {label(text(termsOf.rate_unit))} ·
                Deposit {money(deposit, "NGN")}
              </p>
              {edit(
                "SUPPLY_RENTAL",
                "Request equipment",
                (v) => {
                  const vat = minor(v.tax, "NGN");
                  if (Date.parse(v.start) <= Date.parse(v.deadline))
                    throw new Problem(400, "INVALID_DATE_RANGE");
                  return {
                    ...base,
                    amount_minor: total(rate, v.count, deposit, vat),
                    rental_deposit_minor: deposit,
                    rental_tax_minor: vat,
                    starts_at: new Date(v.start).toISOString(),
                    duration_units: Number(v.count),
                    deadline: expiry(v),
                  };
                },
                <>
                  {whole(
                    "count",
                    "Rental duration in " + label(text(termsOf.rate_unit)),
                    Number(termsOf.minimum_units) || 1,
                    Number(termsOf.maximum_units) || 8760,
                  )}
                  {tax}
                  {deadline}
                  <label>
                    Rental starts after deadline
                    <input type="datetime-local" name="start" required />
                  </label>
                </>,
              )}
            </>
          )}
        {kind === "SERVICE" && (
          <>
            {a.name && <p>{a.name}</p>}
            {a.price_model === "QUOTE_ONLY" ? (
              <strong>Price by quotation</strong>
            ) : (
              nonnegative(a.rate_minor) &&
              a.currency && (
                <p>
                  <strong>{money(a.rate_minor, a.currency)}</strong> ·{" "}
                  {label(a.price_model || "RATE")}
                </p>
              )
            )}
            <dl>
              {[
                ["Materials", a.materials],
                ["Exclusions", a.exclusions],
                ["Booking conditions", a.booking_conditions],
                ["Warranty", a.warranty_terms],
                [
                  "Duration",
                  a.duration_minutes && a.duration_minutes + " minutes",
                ],
                ["Crew size", a.crew_size],
                ["Capacity", a.capacity],
              ].map(
                ([k, v]) =>
                  v != null &&
                  v !== "" && (
                    <div key={k}>
                      <dt>{k}</dt>
                      <dd>{v}</dd>
                    </div>
                  ),
              )}
            </dl>
            <p>
              The principal must approve the request and accept the quote
              separately. Entry still needs permission.
            </p>
          </>
        )}
        {kind === "SERVICE" &&
          a.mode === "QUOTE" &&
          a.currency === "NGN" &&
          edit(
            "SUPPLY_SERVICE",
            "Request service",
            (v) => ({
              ...base,
              amount_minor: minor(v.amount, "NGN"),
              property_type: v.type,
              region: search!.region,
              scope: v.scope,
              deadline: expiry(v),
            }),
            <>
              <label>
                Property type
                {propertyTypes.length ? (
                  <select required name="type">
                    {propertyTypes.map((k) => (
                      <option key={k} value={k}>
                        {label(k)}
                      </option>
                    ))}
                  </select>
                ) : (
                  <input required minLength={2} maxLength={50} name="type" />
                )}
              </label>
              {terms}
              <label>
                Authorised budget in NGN
                <input inputMode="decimal" name="amount" required />
              </label>
              <label>
                Service completion deadline
                <input name="deadline" type="datetime-local" required />
              </label>
            </>,
          )}
      </article>
    );
  }
  return (
    <section>
      <h2>Suppliers and trades</h2>
      <div className="actions">
        {modes.map((n) => (
          <button
            key={n}
            aria-pressed={tab === n}
            onClick={() => {
              choose(tab === n ? "" : n);
              find(undefined);
              setPages([]);
              select("");
              setMatches(undefined);
            }}
          >
            {n}
          </button>
        ))}
      </div>
      {directory && (
        <>
          <form
            key={tab}
            onSubmit={(e) => {
              e.preventDefault();
              const f = new FormData(e.currentTarget);
              setMatches(undefined);
              setPages([]);
              find({
                region: String(f.get("region")).trim().toUpperCase(),
                q: String(f.get("term")).trim(),
              });
            }}
          >
            <label>
              Region code
              <input
                name="region"
                minLength={2}
                maxLength={32}
                placeholder="NG-LA"
                required
              />
            </label>
            <label>
              {tab === "Artisans" ? "Trade" : "Search"}
              <input
                name="term"
                maxLength={100}
                required={tab === "Artisans"}
              />
            </label>
            <button>Search {tab.toLowerCase()}</button>
          </form>
          {search &&
            (tab === "Artisans" ? (
              <>
                <Panel
                  ctx={ctx}
                  op="P022"
                  title="Verified artisans"
                  args={{
                    query: {
                      ...query,
                      trade: search.q.toUpperCase(),
                      region: search.region,
                    },
                  }}
                >
                  {(d) =>
                    d.mandate_id === x.mandate_id && (
                      <Rows items={d.items}>
                        {(a) => (
                          <article key={a.account_id}>
                            <Row
                              title={a.display_name}
                              state={label(a.availability)}
                              sub={a.trades.map(label).join(" · ")}
                            />
                            <p>{a.regions.join(" · ")}</p>
                            {a.skills.length > 0 && (
                              <p>
                                {a.skills
                                  .map((s) => label(s.replaceAll("-", " ")))
                                  .join(" · ")}
                              </p>
                            )}
                            {a.fee_currency &&
                              nonnegative(a.callout_fee_minor) && (
                                <p>
                                  Call-out fee ·{" "}
                                  {money(a.callout_fee_minor, a.fee_currency)}
                                </p>
                              )}
                            <p>
                              Completed jobs · {a.completed_jobs} · Rework
                              requests · {a.rework_jobs}
                            </p>
                          </article>
                        )}
                      </Rows>
                    )
                  }
                </Panel>
                <Action
                  name="Compare matches"
                  done={() => {}}
                  run={async (v, key) => {
                    const r = await call("P232", {
                      key,
                      body: {
                        ...query,
                        trade: search.q.toUpperCase(),
                        region: search.region,
                        emergency: !!v.urgent,
                      },
                    });
                    if (
                      r.mandate_id === x.mandate_id &&
                      r.auto_commit === false
                    )
                      setMatches(r);
                    else throw Error();
                  }}
                >
                  <label>
                    <input type="checkbox" name="urgent" />
                    Emergency callout
                  </label>
                </Action>
                {matches && (
                  <>
                    <p>Suggestions only. No work has been assigned.</p>
                    <Rows items={matches.suggestions}>
                      {(a) => (
                        <article key={a.account_id}>
                          <Row
                            title={a.display_name}
                            sub={"Match score · " + a.score}
                          />
                          {a.factors?.map((f) => (
                            <p key={f.name}>
                              {label(f.name)} · {f.detail}
                            </p>
                          ))}
                        </article>
                      )}
                    </Rows>
                  </>
                )}
              </>
            ) : tab === "Vendors" ? (
              <Panel
                ctx={ctx}
                op="P261"
                key={cursor || "vendors"}
                args={{ query: { ...query, ...search, cursor } }}
                title="Vendor directory"
              >
                {(d) =>
                  d.mandate_id === x.mandate_id && (
                    <>
                      <Rows items={d.items}>
                        {(a) => (
                          <Row
                            key={a.product_id}
                            title={a.title}
                            sub={a.region}
                          />
                        )}
                      </Rows>
                      {pager(d.next_cursor)}
                    </>
                  )
                }
              </Panel>
            ) : (
              <Panel
                key={kind + cursor}
                ctx={ctx}
                op="P259"
                args={{ query: { ...query, ...search, kind, cursor } }}
                title="Available offers"
              >
                {(d) =>
                  d.kind === kind &&
                  d.mandate_id === x.mandate_id && (
                    <>
                      <Rows items={d.items}>
                        {(a) => offer(a, d.source_version)}
                      </Rows>
                      {pager(d.next_cursor)}
                    </>
                  )
                }
              </Panel>
            ))}
        </>
      )}
      {!directory && tab && (
        <>
          {selected ? (
            <>
              <button onClick={() => select("")}>
                Back to {tab.toLowerCase()}
              </button>
              <Panel
                op="P139"
                ctx={ctx}
                title="Supplier readback"
                args={{ path }}
              >
                {receipt}
              </Panel>
            </>
          ) : (
            <Panel
              op={
                tab === "Orders" ? "P148" : tab === "Rentals" ? "P238" : "P268"
              }
              ctx={ctx}
              title={tab}
              args={{ query }}
            >
              {(d) => (
                <Rows items={d.items.filter(belongs)}>
                  {(r) => (
                    <Row
                      key={r.source_command.id}
                      title={label(r.source_command.action)}
                      sub={date(r.source_command.created_at)}
                      state={
                        r.provider?.state ||
                        r.dispatch_state ||
                        r.source_command.state
                      }
                      open={() => select(r.source_command.id)}
                    />
                  )}
                </Rows>
              )}
            </Panel>
          )}
        </>
      )}
    </section>
  );
}
