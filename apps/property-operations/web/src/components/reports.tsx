"use client";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import { reportPeriod, reportTypes, type PortfolioReport, type Report, type ReportDetail, type ReportPeriod } from "@/lib/report-contracts";
import { words } from "./dashboard";
import { Button, Field, Problem } from "./ui";

export function Reports({ accountId, workspaceId }: { accountId: string; workspaceId: string }) {
  const [period, setPeriod] = useState<ReportPeriod>();
  const [cursor, setCursor] = useState<string>();
  const [record, setRecord] = useState<ReportDetail>();
  const [problem, setProblem] = useState<unknown>();
  const [busy, setBusy] = useState(false);
  const intent = useRef<{ input: string; key: string } | undefined>(undefined);
  const rows = useQuery({
    queryKey: ["reports", accountId, workspaceId, cursor],
    queryFn: ({ signal }) => call<{ items: Report[]; cursor: string | null }>("owner-reports", { workspaceId, cursor }, signal),
  });
  const figures = useQuery({
    queryKey: ["portfolio-report", accountId, workspaceId, period],
    queryFn: ({ signal }) => call<PortfolioReport>("owner-report-portfolio", { workspaceId, ...period }, signal),
    enabled: Boolean(period),
  });

  async function perform(task: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setProblem(undefined);
    try { await task(); } catch (error) { setProblem(error); }
    finally { setBusy(false); }
  }

  return <div className="stack">
    <section className="panel stack">
      <h2>Portfolio performance</h2>
      <form className="cluster" onSubmit={(event) => {
        event.preventDefault();
        const fields = new FormData(event.currentTarget);
        const parsed = reportPeriod.safeParse({ from: fields.get("from"), to: fields.get("to") });
        if (parsed.success) setPeriod(parsed.data);
        else setProblem(new Error("Invalid reporting period"));
      }}>
        <Field type="date" name="from" label="From" required />
        <Field type="date" name="to" label="To" required />
        <Button type="submit" disabled={figures.isFetching}>Run report</Button>
      </form>
      <Problem value={figures.error} />
      {figures.isFetching && <p role="status">Loading report…</p>}
      {figures.data && <>
        <p className="caption muted">Personal workspace · {figures.data.from} to {figures.data.to}</p>
        <dl className="section-list">
          <div className="split metric-row"><dt>Properties</dt><dd>{figures.data.properties}</dd></div>
          <div className="split metric-row"><dt>Occupancy</dt><dd>{figures.data.rentable_units ? `${figures.data.occupancy_bps / 100}% · ${figures.data.occupied_units} of ${figures.data.rentable_units} units` : "Unavailable"}</dd></div>
          {([
            ["Rent due", figures.data.rent_due], ["Rent collected", figures.data.rent_collected],
            ["Arrears", figures.data.arrears], ["Held deposits", figures.data.deposits_held],
            ["Maintenance spend", figures.data.maintenance_spend], ["Professional fees", figures.data.professional_fees],
            ["Net income", figures.data.net_income],
          ] as const).map(([label, values]) => <div className="split metric-row" key={label}>
            <dt>{label}</dt><dd>{Object.entries(values).map(([currency, value]) => {
              const format = new Intl.NumberFormat("en-NG", { style: "currency", currency, currencyDisplay: "code" });
              return format.format(value / 10 ** format.resolvedOptions().maximumFractionDigits!);
            }).join(" · ") || "No amount reported"}</dd>
          </div>)}
        </dl>
        <p className="caption muted">{figures.data.sources}</p>
        <form className="cluster" onSubmit={(event) => {
          event.preventDefault();
          const fields = new FormData(event.currentTarget);
          const input = { period, type: fields.get("type") };
          void perform(async () => {
            const serialized = JSON.stringify(input);
            if (intent.current?.input !== serialized) intent.current = { input: serialized, key: crypto.randomUUID() };
            const queued = await call<Report>("owner-export-report", { ...input, workspaceId, intent: intent.current.key });
            intent.current = undefined;
            setRecord(queued);
            await rows.refetch();
          });
        }}>
          <label className="field">PDF report type
            <select name="type">{reportTypes.options.map((value) => <option key={value} value={value}>{words(value)}</option>)}</select>
          </label>
          <Button type="submit" variant="secondary" disabled={busy || figures.isFetching}>Generate PDF</Button>
        </form>
      </>}
      <Problem value={problem} />
    </section>
    <section className="panel stack">
      <h2>Saved reports</h2>
      <Problem value={rows.error} />
      {rows.isPending && <p role="status">Loading saved reports…</p>}
      {rows.data?.items.length === 0 && <p className="muted">No reports on this page.</p>}
      <ul className="section-list">{rows.data?.items.map((item) => <li className="split" key={item.id}>
        <div><strong>{words(item.report_type)}</strong><br />
          <span className="caption muted">{item.from ?? "Period unavailable"}{item.to ? ` to ${item.to}` : ""} · {words(item.status)}</span></div>
        <Button variant="secondary" disabled={busy} onClick={() => perform(async () => {
          setRecord(await call("owner-report", { reportId: item.id, workspaceId }));
        })}>Check report status</Button>
      </li>)}</ul>
      <div className="cluster">
        {cursor && <Button variant="ghost" onClick={() => setCursor(undefined)}>First page</Button>}
        {rows.data?.cursor && <Button variant="secondary" onClick={() => setCursor(rows.data?.cursor ?? undefined)}>Next page</Button>}
      </div>
      {record && <div className="panel stack" aria-label="Report status">
        <p role="status"><strong>{words(record.report_type)}</strong> · {words(record.status)}</p>
        {record.failure_reason && <p>Report generation could not finish.</p>}
        {record.download_url && record.download_expires_at &&
          <div><a className="button primary" href={record.download_url} target="_blank" rel="noopener noreferrer">Open authorised PDF</a></div>}
        <div><Button variant="secondary" disabled={busy} onClick={() => perform(async () => {
          setRecord(await call("owner-report", { reportId: record.id, workspaceId }));
          await rows.refetch();
        })}>Refresh report</Button></div>
      </div>}
    </section>
  </div>;
}
