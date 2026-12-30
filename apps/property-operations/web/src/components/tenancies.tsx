"use client";

import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import { tenancyStatus, type Obligation, type Tenancy } from "@/lib/tenancy-contracts";
import { LeaseActions, RentRecord } from "./tenancy-actions";
import { words } from "./dashboard";
import { Button, Problem } from "./ui";

type Page<T> = { items: T[]; cursor: string | null };

function money(amount: number, currency: string) {
  const formatter = new Intl.NumberFormat("en-NG", { style: "currency", currency, currencyDisplay: "code" });
  return formatter.format(amount / 10 ** formatter.resolvedOptions().maximumFractionDigits!);
}

export function Tenancies({ accountId, workspaceId }: { accountId: string; workspaceId: string }) {
  const [detail, setDetail] = useState<string>();
  const [status, setStatus] = useState("");
  const [history, setHistory] = useState<(string | undefined)[]>([undefined]);
  const cursor = history.at(-1);
  const rows = useQuery({
    queryKey: ["tenancies", accountId, workspaceId, status, cursor],
    queryFn: ({ signal }) => call<Page<Tenancy>>("owner-tenancies", { workspaceId, cursor, status: status || undefined }, signal),
    enabled: !detail,
  });
  if (detail) return <TenancyRecord accountId={accountId} workspaceId={workspaceId} id={detail} close={() => setDetail(undefined)} />;
  return <section className="panel stack">
    <h2>Tenancy records</h2>
    <label className="field" style={{ maxWidth: 250 }}>Lifecycle status
      <select value={status} onChange={(event) => {
        setStatus(event.currentTarget.value);
        setHistory([undefined]);
      }}>
        <option value="">All statuses</option>
        {tenancyStatus.options.map((value) => <option value={value} key={value}>{words(value)}</option>)}
      </select>
    </label>
    <Problem value={rows.error} />
    {rows.isPending && <p role="status">Loading tenancies…</p>}
    {rows.data?.items.length === 0 && <p className="muted">No tenancies match this filter.</p>}
    <ul className="section-list">
      {rows.data?.items.map((item) => <li className="split" key={item.id}>
        <div><strong>{item.tenant_display_name || "Tenancy"}</strong><br />
          <span className="caption muted">{words(item.status)} · Started {item.start_date}</span>
        </div>
        <Button variant="secondary" onClick={() => setDetail(item.id)}>Open tenancy<span className="sr-only"> {item.tenant_display_name}</span></Button>
      </li>)}
    </ul>
    <PageButtons history={history} setHistory={setHistory} next={rows.data?.cursor} />
  </section>;
}

function TenancyRecord({ accountId, workspaceId, id, close }: { accountId: string; workspaceId: string; id: string; close: () => void }) {
  const [history, setHistory] = useState<(string | undefined)[]>([undefined]);
  const cursor = history.at(-1);
  const [ledger,showLedger]=useState<string>();
  const scope={workspaceId,tenancyId:id};
  const tenant = useQuery({
    queryKey: ["tenancy", accountId, workspaceId, id],
    queryFn: ({ signal }) => call<Tenancy>("owner-tenancy", { workspaceId, tenancyId: id }, signal),
  });
  const rent = useQuery({
    queryKey: ["rent-obligations", accountId, workspaceId, id, cursor],
    queryFn: ({ signal }) => call<Page<Obligation>>("owner-tenancy-rent", { workspaceId, tenancyId: id, cursor }, signal),
    enabled: Boolean(tenant.data),
  });
  return <div className="stack">
    <section className="panel stack">
      <div className="split">
        <h2>{tenant.data?.tenant_display_name || "Tenancy details"}</h2>
        <Button variant="ghost" onClick={close}>Back to tenancies</Button>
      </div>
      <Problem value={tenant.error} />
      {tenant.isPending && <p role="status">Loading tenancy…</p>}
      {tenant.data && <dl className="lease-summary">
        <div><dt className="caption muted">Status</dt><dd>{words(tenant.data.status)}</dd></div>
        <div><dt className="caption muted">Agreement period</dt><dd>{tenant.data.start_date}{tenant.data.end_date ? ` to ${tenant.data.end_date}` : ""}</dd></div>
        <div><dt className="caption muted">Rent</dt><dd>{money(tenant.data.rent_minor, tenant.data.currency)} · {words(tenant.data.frequency)}</dd></div>
        {tenant.data.outstanding && <div><dt className="caption muted">Outstanding rent</dt>
          <dd>{money(tenant.data.outstanding.outstanding_minor, tenant.data.currency)} · {tenant.data.outstanding.open_obligations} open {tenant.data.outstanding.open_obligations===1?"obligation":"obligations"}</dd>
        </div>}
      </dl>}
    </section>
    {tenant.data&&<LeaseActions scope={scope} lease={tenant.data}/>}
    <section className="panel stack">
      <h2>Rent obligations</h2>
      <Problem value={rent.error} />
      {rent.isLoading && <p role="status">Loading rent obligations…</p>}
      {rent.data?.items.length === 0 && <p className="muted">No rent obligations on this page.</p>}
      <ul className="section-list">{rent.data?.items.map((item) => <li className="stack" key={item.id}>
        <div className="split"><strong>{words(item.kind)}</strong><span>{words(item.status)}</span></div>
        <div className="split caption">
          <span>Due {item.due_date} · {money(item.amount_minor, item.currency)}</span>
          <span>Paid {money(item.paid_minor, item.currency)} · Refunded {money(item.refunded_minor, item.currency)}</span>
        </div>
        <Button variant="secondary" aria-expanded={ledger===item.id} onClick={()=>showLedger(ledger===item.id?undefined:item.id)}>Payment history · {item.due_date}</Button>
        {ledger===item.id&&<RentRecord scope={{...scope,target:item.id}}/>}
      </li>)}</ul>
      <PageButtons history={history} setHistory={setHistory} next={rent.data?.cursor} />
    </section>
  </div>;
}

function PageButtons({ history, setHistory, next }: {
  history: (string | undefined)[]; setHistory: (value: (string | undefined)[]) => void; next?: string | null;
}) {
  if (history.length === 1 && !next) return null;
  return <div className="cluster">
    <Button variant="secondary" disabled={history.length < 2} onClick={() => setHistory(history.slice(0, -1))}>Previous</Button>
    <Button variant="secondary" disabled={!next || history.includes(next)} onClick={() => { if (next) setHistory([...history, next]); }}>Next</Button>
  </div>;
}
