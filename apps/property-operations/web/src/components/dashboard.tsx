"use client";

import { Team } from "./team";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, Eye, EyeOff, House, ShieldCheck } from "lucide-react";
import { call } from "@/lib/browser-api";
import type { Property, Workspace } from "@/lib/contracts";
import { dashboardWidget, type DashboardWidget, type DashboardPrefs, listingStatus, propertyStatus, type BusinessDashboard, type PersonalDashboard } from "@/lib/portfolio-contracts";
import { Button, Field, Problem } from "./ui";

const actionLabels: Record<string, string> = {
  new_inquiries: "New enquiries",
  viewing_requests: "Viewing requests",
  applications_to_review: "Applications to review",
  maintenance_awaiting_decision: "Maintenance decisions",
  bookings_awaiting_approval: "Bookings to review",
  overdue_rent: "Overdue rent obligations",
  availability_confirmations_due: "Availability checks due",
  co_owner_consents: "Co-owner consents",
  open_disputes: "Disputes needing information",
};

export function words(value: string) {
  const clean = value.toLowerCase().replaceAll("_", " ");
  return clean.charAt(0).toUpperCase() + clean.slice(1);
}

export function Dashboard({ accountId, workspace, open }: {
  accountId: string; workspace: Workspace;
  open: (page: "portfolio" | "listings", filter?: string) => void;
}) {
  if (workspace.kind === "BUSINESS") return <CompanyOverview accountId={accountId} workspace={workspace} open={() => open("portfolio")} />;
  return <PersonalOverview accountId={accountId} workspace={workspace} open={open} />;
}

function PersonalOverview({ accountId, workspace, open }: {
  accountId: string; workspace: Workspace;
  open: (page: "portfolio" | "listings", filter?: string) => void;
}) {
  const overview = useQuery({
    queryKey: ["personal-overview", accountId, workspace.id],
    queryFn: ({ signal }) => call<PersonalDashboard>("owner-dashboard", { workspaceId: workspace.id }, signal),
  });
  const [mask, setMask] = useState(false);
  if (!overview.data) return <section className="panel stack">
    <h2>Portfolio overview</h2>
    {overview.isPending && <p role="status">Loading your overview…</p>}
    <Problem value={overview.error} />
    {overview.error && <div><Button variant="secondary" onClick={() => overview.refetch()}>Reload overview</Button></div>}
    <div><Button variant="secondary" onClick={() => open("portfolio")}>Open portfolio</Button></div>
  </section>;
  const data = overview.data;
  const attention = Object.entries(data.action_items).filter(([, value]) => value > 0).sort((a, b) => b[1] - a[1]);
  const visible = selectedWidgets(data.preferences.widgets);
  const panels = {
    PORTFOLIO: <section className="panel stack">
          <h2>Properties by status</h2>
          <p className="caption muted">Current records in your personal portfolio</p>
          <Breakdown values={data.portfolio.properties_by_status} choose={(status) => {
            if (propertyStatus.safeParse(status).success) return () => open("portfolio", status);
          }} />
          <h3>Authority reviews</h3><Breakdown values={data.portfolio.property_verification} choose={() => undefined} /></section>,
    INSIGHTS: <section className="panel stack">          <h2>Listings by status</h2>
          <Breakdown values={data.listings_by_status} choose={(status) => {
            if (listingStatus.safeParse(status).success) return () => open("listings", status);
          }} />
        </section>,
    RENT: <section className="panel stack">
          <div className="split">
            <h2>Rent and deposits</h2>
            <Button variant="ghost" aria-pressed={mask} onClick={() => setMask(!mask)}>
              {mask ? <Eye size={18} aria-hidden /> : <EyeOff size={18} aria-hidden />}
              {mask ? "Show amounts" : "Hide amounts"}
            </Button>
          </div>
          <ul className="section-list">
            <MoneyRow title="Rent collected · last 30 days" values={data.rent_collected_30d} mask={mask} />
            <MoneyRow title="Rent due · next 30 days" values={data.obligations_due_next_30d} mask={mask} />
            <MoneyRow title="Arrears · last 30 days" values={data.arrears} mask={mask} />
            <MoneyRow title="Deposits held" values={data.deposits_held} mask={mask} />
          </ul>
          <p className="caption muted">{data.money_basis}</p>
        </section>,
    CALENDAR: <section className="panel stack">
          <h2>Next 14 days</h2>
          {data.upcoming.length ? <ul className="section-list">{data.upcoming.map((event) => (
            <li key={event.ref_id + event.date + event.kind}><strong>{event.title}</strong><br />
              <span className="caption muted">{event.date} · {words(event.kind)}</span></li>
          ))}</ul> : <p className="muted">Your portfolio has no upcoming events in this period.</p>}
        </section>,
    LEADS: <section className="panel stack"><h2>Sales and rental pipeline</h2>
      <Breakdown values={data.portfolio.pipeline} choose={() => undefined} /></section>,
    MAINTENANCE: <section className="panel stack"><h2>Operations</h2>
      <Breakdown values={data.portfolio.operations} choose={() => undefined} /></section>,
    SHORTLET: <section className="panel stack"><h2>Short lets</h2>
      <ul><MoneyRow title="Revenue less refunds · last 30 days" values={data.shortlet_revenue_30d} mask={mask} /></ul>
      <Button variant="ghost" onClick={() => setMask(!mask)}>{mask ? "Show amounts" : "Hide amounts"}</Button>
    </section>,
  };
  return (
    <div className="stack">
      <section className="overview-glance" aria-label="Portfolio snapshot">
        <button className="panel stack metric-link" onClick={() => open("portfolio")}>
          <span className="split"><span>Properties</span><ArrowUpRight size={17} aria-hidden /></span>
          <strong>{data.properties.toLocaleString("en-NG")}</strong>
        </button>
        <div className="panel stack"><p>Active tenancies</p><strong>{data.active_tenancies.toLocaleString("en-NG")}</strong></div>
        <div className="panel stack">
          <p>Identity verification</p>
          <p className="cluster font-bold"><ShieldCheck size={18} aria-hidden /> {words(data.portfolio.identity_verification)}</p>
        </div>
      </section>
      <LayoutEditor workspaceId={workspace.id} current={data.preferences} refresh={async () => {
        if ((await overview.refetch()).error) throw new Error("Layout readback failed");
      }} />
      <section className="panel stack">
          <h2>Needs attention</h2>
          {attention.length === 0 ? <p className="muted">No items are awaiting your attention in this summary.</p> :
            <ul className="section-list">{attention.map(([key, value]) => (
              <li className="split" key={key}><span>{actionLabels[key] ?? words(key)}</span><strong>{value}</strong></li>
            ))}</ul>}
        </section>
      <div className="dashboard-widgets">
        {visible.map((key) => <div key={key}>{panels[key]}</div>)}
      </div>
    </div>
  );
}

function Breakdown({ values, choose }: { values: Record<string, number>; choose: (status: string) => (() => void) | undefined }) {
  const rows = Object.entries(values).sort((a, b) => b[1] - a[1]);
  const largest = Math.max(1, ...rows.map(([, count]) => count));
  if (!rows.length) return <p className="muted">There are no records in this breakdown.</p>;
  return <table className="breakdown-table">
    <thead className="sr-only"><tr><th scope="col">Status</th><th scope="col">Count</th></tr></thead>
    <tbody>{rows.map(([status, value]) => {
      const action = choose(status);
      return <tr key={status}>
        <th scope="row">
          {action ? <button className="inline-link" onClick={action}>{words(status)}</button> : words(status)}
          <div className="bar-track" aria-hidden="true"><div className="bar-value" style={{ width: `${100 * value / largest}%` }} /></div>
        </th>
        <td>{value.toLocaleString("en-NG")}</td>
      </tr>;
    })}</tbody>
  </table>;
}

function MoneyRow({ title, values, mask }: { title: string; values: Record<string, number>; mask: boolean }) {
  const display = Object.entries(values).map(([currency, value]) => {
    const formatter = new Intl.NumberFormat("en-NG", { style: "currency", currency, currencyDisplay: "code" });
    return formatter.format(value / (10 ** formatter.resolvedOptions().maximumFractionDigits!));
  });
  return <li className="split"><span>{title}</span>
    <strong>{mask ? "Amounts hidden" : display.length ? display.join(" · ") : "No amount reported"}</strong>
  </li>;
}

type CompanyMetrics = BusinessDashboard & { property_name: string };

function CompanyOverview({ accountId, workspace, open }: { accountId: string; workspace: Workspace; open: () => void }) {
  const [team, setTeam] = useState(false);
  const [filters, setFilters] = useState<{ propertyId: string; from: string; to: string }>();
  const [after, setAfter] = useState<string>();
  const records = useQuery({
    queryKey: ["business-analytics-properties", accountId, workspace.id, after],
    queryFn: ({ signal }) => call<{ items: Property[]; next_cursor?: string }>("properties", {
      workspaceId: workspace.id, after,
    }, signal),
  });
  const overview = useQuery({
    queryKey: ["business-analytics", accountId, workspace.id, filters],
    queryFn: ({ signal }) => call<CompanyMetrics>("business-dashboard", {
      workspaceId: workspace.id, ...filters,
    }, signal),
    enabled: Boolean(filters),
  });
  if (team && workspace.role === "REPRESENTATIVE") return <Team key={workspace.id} workspace={workspace} close={() => setTeam(false)} />;
  const today = new Date();
  const prior = new Date(today);
  prior.setUTCDate(today.getUTCDate() - 29);
  return (
    <div className="two-columns">
      <section className="panel stack">
        {workspace.role === "REPRESENTATIVE" && <div><Button variant="secondary" onClick={() => setTeam(true)}>Team and access</Button></div>}
        <h2>Property performance</h2>
        <p className="muted">Choose one company property and a reporting period.</p>
        <Problem value={records.error} />
        {records.isPending && <p role="status">Loading available properties…</p>}
        {records.data?.items.length === 0 && <p className="muted">No property records are available on this page.</p>}
        {records.data?.items.length ? <form className="stack" onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          setFilters({ propertyId: String(fields.get("property")), from: String(fields.get("from")), to: String(fields.get("to")) });
        }}>
          <label className="field">Property record
            <select name="property" required>
              {records.data.items.map((row) => <option key={row.id} value={row.id}>{row.id}</option>)}
            </select>
          </label>
          <div className="cluster">
            <Field label="From" name="from" type="date" defaultValue={prior.toISOString().slice(0, 10)} required />
            <Field label="To" name="to" type="date" defaultValue={today.toISOString().slice(0, 10)} required />
          </div>
          <div className="cluster">
            <Button type="submit" disabled={overview.isFetching}>Apply period</Button>
            {records.data.next_cursor && <Button variant="secondary" onClick={() => setAfter(records.data?.next_cursor)}>More properties</Button>}
            {after && <Button variant="ghost" onClick={() => setAfter(undefined)}>First page</Button>}
          </div>
        </form> : null}
        <Problem value={overview.error} />
        {overview.isFetching && <p role="status">Loading property performance…</p>}
        {overview.data && <div className="stack">
          <p className="muted">{overview.data.property_name} · {overview.data.date_from} to {overview.data.date_to}</p>
          <dl className="section-list">
            {([
              ["Available room nights", overview.data.available_room_nights, false],
              ["Sold room nights", overview.data.sold_room_nights, false],
              ["Occupancy", overview.data.occupancy_bps, true],
              ["Cancellation rate", overview.data.cancellation_rate_bps, true],
              ["No-show rate", overview.data.no_show_rate_bps, true],
            ] as const).map(([label, amount, rate]) => <div className="split metric-row" key={label}>
              <dt>{label}</dt><dd className="font-bold">{amount == null ? "Unavailable" : rate ? `${amount / 100}%` : amount.toLocaleString("en-NG")}</dd>
            </div>)}
          </dl>
        </div>}
      </section>
      <section className="panel stack">
        <House size={24} aria-hidden />
        <h2>Company portfolio</h2>
        <p className="muted">Open the property records available in {workspace.name}.</p>
        <div><Button variant="secondary" onClick={open}>Open portfolio</Button></div>
      </section>
    </div>
  );
}


const layoutTitles = {
  PORTFOLIO: "Portfolio", RENT: "Rent and deposits", INSIGHTS: "Listings",
  CALENDAR: "Calendar", LEADS: "Sales and rental pipeline", MAINTENANCE: "Operations", SHORTLET: "Short lets",
};
type OptionalWidget = keyof typeof layoutTitles;
const defaultWidgets: OptionalWidget[] = ["PORTFOLIO", "RENT", "INSIGHTS", "CALENDAR", "LEADS", "MAINTENANCE", "SHORTLET"];
function selectedWidgets(input: DashboardWidget[]): OptionalWidget[] {
  return input.length ? Array.from(new Set(input.filter((entry): entry is OptionalWidget => entry !== "ACTION_ITEMS"))) : defaultWidgets;
}

function LayoutEditor({ workspaceId, current, refresh }: {
  workspaceId: string; current: DashboardPrefs; refresh: () => Promise<void>;
}) {
  const [widgets, setWidgets] = useState<OptionalWidget[]>();
  const [working, setWorking] = useState(false);
  const [error, setError] = useState<unknown>();
  const key = useRef("");
  if (!widgets) return <div><Button variant="secondary" onClick={() => setWidgets(selectedWidgets(current.widgets))}>Customise dashboard</Button></div>;
  const edit = (value: OptionalWidget[]) => { key.current = ""; setWidgets(value); };
  return <section className="panel stack">
    <h2>Choose your dashboard</h2>
    <p className="muted">Items needing attention always stay visible. Your personal layout follows your account.</p>
    <Problem value={error} />
    <ul className="section-list">{widgets.map((item, index) => <li key={item} className="split">
      <strong>{layoutTitles[item]}</strong>
      <div className="cluster">
        <Button variant="ghost" disabled={working || index === 0} aria-label={"Move up " + layoutTitles[item]} onClick={() => {
          const order = widgets.slice(); order.splice(index, 1); order.splice(index - 1, 0, item); edit(order);
        }}>Move up</Button>
        <Button variant="ghost" disabled={working} aria-label={"Remove " + layoutTitles[item]} onClick={() => edit(widgets.filter((key) => key !== item))}>Remove</Button>
      </div>
    </li>)}</ul>
    <div className="cluster">{dashboardWidget.options.map((item) => item !== "ACTION_ITEMS" && !widgets.includes(item) &&
      <Button key={item} variant="secondary" disabled={working} onClick={() => edit([...widgets, item])}>Add {layoutTitles[item]}</Button>)}</div>
    <div className="cluster">
      <Button disabled={working} onClick={async () => {
        setWorking(true); setError(undefined);
        key.current ||= crypto.randomUUID();
        try {
          await call("dashboard-layout", { workspaceId, intent: key.current, preferences: { ...current, widgets: ["ACTION_ITEMS", ...widgets] } });
          await refresh(); key.current = ""; setWidgets(undefined);
        } catch (issue) { setError(issue); } finally { setWorking(false); }
      }}>Save layout</Button>
      <Button variant="secondary" disabled={working} onClick={() => edit(defaultWidgets)}>Restore defaults</Button>
      <Button variant="ghost" disabled={working} onClick={() => { key.current = ""; setError(undefined); setWidgets(undefined); }}>Cancel</Button>
    </div>
  </section>;
}
