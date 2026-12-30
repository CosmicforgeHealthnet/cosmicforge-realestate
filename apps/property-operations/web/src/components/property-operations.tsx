"use client";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {StayDesk} from "./stay-desk";
import type {Booking} from "@/lib/stay-contracts";
import {RepairDesk} from "./repair-desk";
import type {Repair} from "@/lib/maintenance";
import { call } from "@/lib/browser-api";
import { maintenancePriorities, maintenanceStatuses, stayStatuses, type MaintenanceRecord, type StayRecord } from "@/lib/operations-contracts";
import type { PersonalProperty } from "@/lib/portfolio-contracts";
import { words } from "./dashboard";
import { Button, Field, Problem } from "./ui";

type RecordView = MaintenanceRecord | StayRecord;

export function PropertyOperations({ accountId, workspaceId, maintenance }: {
  accountId: string; workspaceId: string; maintenance: boolean;
}) {
  const [status, setStatus] = useState("");
  const [cursor, setCursor] = useState<string>();
  const [recordId, setRecordId] = useState<string>();
  const [creating, setCreating] = useState(false);
  const action = maintenance ? "owner-maintenance" : "owner-stays";
  const results = useQuery({
    queryKey: [action, accountId, workspaceId, status, cursor],
    queryFn: ({ signal }) => call<{ items: RecordView[]; cursor: string | null }>(action, {
      workspaceId, status: status || undefined, cursor,
    }, signal),
    enabled: !recordId && !creating,
  });
  const detail = useQuery({
    queryKey: [action, "detail", accountId, workspaceId, recordId],
    queryFn: ({ signal }) => call<RecordView>(maintenance ? "owner-maintenance-detail" : "owner-stay", {
      workspaceId, recordId,
    }, signal),
    enabled: Boolean(recordId),
  });

  if (creating) return <section className="panel stack">
    <div className="split"><h2>Report a maintenance need</h2><Button variant="ghost" onClick={() => setCreating(false)}>Back to maintenance</Button></div>
    <MaintenanceForm accountId={accountId} workspaceId={workspaceId} done={(id) => {
      void results.refetch();
      setCreating(false);
      setRecordId(id);
    }} />
  </section>;
  if (recordId) return <section className="panel stack">
    <div className="split"><h2>{detail.data && "title" in detail.data ? detail.data.title : maintenance?"Maintenance request":"Reservation details"}</h2>
      <Button variant="ghost" onClick={() => setRecordId(undefined)}>Back to records</Button>
    </div>
    <Problem value={detail.error} />
    {detail.isPending && <p role="status">Loading record…</p>}
    {detail.data && <dl className="stack">
      <div><dt className="caption muted">Status</dt><dd>{words(detail.data.status)}</dd></div>
      <div><dt className="caption muted">Property ID</dt><dd><code>{detail.data.property_id}</code></dd></div>
      {"title" in detail.data ? <>
        <div><dt className="caption muted">Description</dt><dd>{detail.data.description}</dd></div>
        <div><dt className="caption muted">Priority</dt><dd>{words(detail.data.priority)}</dd></div>
        <div><dt className="caption muted">Responsibility</dt><dd>{words(detail.data.responsibility)}</dd></div>
      </> : <>
        <div><dt className="caption muted">Stay</dt><dd>{detail.data.check_in} to {detail.data.check_out}</dd></div>
        <div><dt className="caption muted">Guests</dt><dd>{detail.data.guests}</dd></div>
        {detail.data.checked_in_at && <div><dt className="caption muted">Check-in recorded</dt><dd>{new Date(detail.data.checked_in_at).toLocaleString("en-NG")}</dd></div>}
        {detail.data.checked_out_at && <div><dt className="caption muted">Checkout recorded</dt><dd>{new Date(detail.data.checked_out_at).toLocaleString("en-NG")}</dd></div>}
      </>}
    </dl>}
    {detail.data&&"listing_id" in detail.data&&<StayDesk key={recordId} workspaceId={workspaceId} row={detail.data as Booking} refresh={async()=>{await detail.refetch();void results.refetch();}}/>}
    {detail.data&&"title" in detail.data&&<RepairDesk key={recordId} workspaceId={workspaceId} record={detail.data as Repair}
      refresh={async target=>{if(target&&target!==recordId)setRecordId(target);else await detail.refetch();void results.refetch();}}/>}
  </section>;
  return <section className="panel stack">
    <div className="split">
      <h2>{maintenance ? "Maintenance requests" : "Short-let reservations"}</h2>
      {maintenance && <Button onClick={() => setCreating(true)}>Report a maintenance need</Button>}
    </div>
    <label className="field" style={{ maxWidth: 250 }}>Status
      <select value={status} onChange={(event) => { setCursor(undefined); setStatus(event.currentTarget.value); }}>
        <option value="">All statuses</option>
        {(maintenance ? maintenanceStatuses : stayStatuses).options.map((value) => <option value={value} key={value}>{words(value)}</option>)}
      </select>
    </label>
    <Problem value={results.error} />
    {results.isPending && <p role="status">Loading records…</p>}
    {results.data?.items.length === 0 && <p className="muted">No records match this filter.</p>}
    <ul className="section-list">
      {results.data?.items.map((item) => <li className="split" key={item.id}>
        <div><strong>{"title" in item ? item.title : `${item.check_in} to ${item.check_out}`}</strong><br />
          <span className="caption muted">{words(item.status)}{"priority" in item ? ` · ${words(item.priority)}` : ` · ${item.guests} guests`}</span></div>
        <Button variant="secondary" onClick={() => setRecordId(item.id)}>Open {"title" in item ? "request" : "reservation"}</Button>
      </li>)}
    </ul>
    <div className="cluster">
      {cursor && <Button variant="ghost" onClick={() => setCursor(undefined)}>First page</Button>}
      {results.data?.cursor && <Button variant="secondary" onClick={() => setCursor(results.data?.cursor ?? undefined)}>Next page</Button>}
    </div>
  </section>;
}

function MaintenanceForm({ accountId, workspaceId, done }: {
  accountId: string; workspaceId: string; done: (id: string) => void;
}) {
  const [cursor, setCursor] = useState<string>();
  const [problem, setProblem] = useState<unknown>();
  const [submitting, setSubmitting] = useState(false);
  const intent = useRef<{ data: string; key: string } | undefined>(undefined);
  const properties = useQuery({
    queryKey: ["maintenance-properties", accountId, workspaceId, cursor],
    queryFn: ({ signal }) => call<{ items: PersonalProperty[]; next_cursor: string | null }>(
      "owner-properties", { workspaceId, cursor }, signal,
    ),
  });
  return <>
    <Problem value={problem ?? properties.error} />
    {properties.isPending && <p role="status">Loading properties…</p>}
    {properties.data?.items.length === 0 && <p className="muted">No properties are available on this page.</p>}
    {Boolean(properties.data?.items.length) && <form className="stack" onSubmit={async (event) => {
      event.preventDefault();
      if (submitting) return;
      const fields = new FormData(event.currentTarget);
      const draft = {
        property_id: fields.get("property"), title: fields.get("title"), description: fields.get("description"),
        category: fields.get("category"), priority: fields.get("priority"),
      };
      const data = JSON.stringify(draft);
      if (intent.current?.data !== data) intent.current = { data, key: crypto.randomUUID() };
      setSubmitting(true);
      setProblem(undefined);
      try {
        const response = await call<MaintenanceRecord>("owner-create-maintenance", { workspaceId, draft, intent: intent.current.key });
        done(response.id);
      } catch (error) { setProblem(error); }
      finally { setSubmitting(false); }
    }}>
      <label className="field">Property
        <select name="property" required>
          {properties.data?.items.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
        </select>
      </label>
      <div className="cluster">
        {cursor && <Button variant="ghost" disabled={submitting} onClick={() => setCursor(undefined)}>First property page</Button>}
        {properties.data?.next_cursor && <Button variant="ghost" disabled={submitting} onClick={() => setCursor(properties.data?.next_cursor ?? undefined)}>More properties</Button>}
      </div>
      <Field label="Issue title" name="title" required maxLength={120} />
      <div className="cluster">
        <label className="field">Category
          <select name="category">{["PLUMBING", "ELECTRICAL", "ROOFING", "HVAC", "PEST_CONTROL", "OTHER"].map((kind) =>
            <option key={kind} value={kind}>{words(kind)}</option>)}</select>
        </label>
        <label className="field">Priority
          <select name="priority" defaultValue="NORMAL">{maintenancePriorities.options.map((value) =>
            <option key={value} value={value}>{words(value)}</option>)}</select>
        </label>
      </div>
      <label className="field">Describe the issue
        <textarea className="listing-description" name="description" rows={4} maxLength={4000} required />
      </label>
      <div><Button type="submit" disabled={submitting}>Create maintenance request</Button></div>
    </form>}
  </>;
}
