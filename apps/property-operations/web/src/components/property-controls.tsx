"use client";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import {Facilities} from "./facilities";
import { ServiceCharges } from "./service-charges";
import { Utilities } from "./utilities";
import { unitKind, type PropertyDetail } from "@/lib/portfolio-contracts";
import type { Unit, PropertyEvent } from "@/lib/property-data";
import { Button, Field, Problem } from "./ui";
import { words } from "./dashboard";

type Action = "facilities" | "charges" | "utilities" | "edit" | "archive" | "history" | "units" | "add" | "change" | "retire";
const sizes = ["bedrooms", "bathrooms", "floor_area_sqm"] as const;

export function PropertyControls({ workspaceId, record, changed }: {
  workspaceId: string; record: PropertyDetail; changed: (next: PropertyDetail) => void;
}) {
  const [registered, setRegistered] = useState<{ id: string; title: string }>();
  const [action, setAction] = useState<Action>();
  const [selected, setSelected] = useState<Unit>();
  const [archived, setArchived] = useState(false);
  const [cursor, setCursor] = useState<string>();
  const [limit, setLimit] = useState(20);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const intent = useRef<{ key: string; draft: string } | undefined>(undefined);
  const target = { workspaceId, propertyId: record.id };
  const editable = record.status !== "ARCHIVED";
  const history = useQuery({
    queryKey: ["property-history", workspaceId, record.id, cursor],
    queryFn: ({ signal }) => call<{ items: PropertyEvent[]; next: string | null }>("property-history", { ...target, cursor }, signal),
    enabled: action === "history",
  });
  const units = useQuery({
    queryKey: ["property-units", workspaceId, record.id, archived],
    queryFn: ({ signal }) => call<Unit[]>("unit-list", { ...target, archived }, signal),
    enabled: action === "units",
  });
  const titles = new Map(units.data?.map((row) => [row.id, row.label]));
  function show(next?: Action, item?: Unit) {
    setError(undefined);
    setAction(next);
    setSelected(item);
    setCursor(undefined);
  }
  function key(data: unknown) {
    const draft = JSON.stringify([action, data]);
    if (intent.current?.draft !== draft) intent.current = { draft, key: crypto.randomUUID() };
    return intent.current.key;
  }
  async function submit(form: FormData) {
    if (busy) return;
    setBusy(true);
    setError(undefined);
    try {
      const numbers = Object.fromEntries([...sizes, action === "edit" ? "year_built" : "floor_number"]
        .filter((name) => form.get(name)).map((name) => [name, Number(form.get(name))]));
      if (action === "edit" || action === "archive") {
        const reason = form.get("reason");
        const next = action === "edit"
          ? await call<PropertyDetail>("property-update", { ...target, version: record.version,
              draft: { title: form.get("title"), description: form.get("description"), ...numbers } })
          : await call<PropertyDetail>("property-archive", { ...target, reason, intent: key(reason) });
        changed(next);
        show();
      } else {
        if (action === "add") {
          const draft = { ...numbers, label: form.get("label"), unit_type: form.get("unit_type"), parent_unit_id: selected?.id };
          await call<Unit>("unit-add", { ...target, draft, intent: key(draft) });
        } else if (selected) {
          const draft = action === "retire" ? { label: selected.label, status: "ARCHIVED" } : { ...numbers, label: form.get("label") };
          await call<Unit>("unit-edit", { ...target, unitId: selected.id, version: selected.version, draft });
        }
        show("units");
        await units.refetch();
      }
      intent.current = undefined;
    } catch (problem) { setError(problem); }
    finally { setBusy(false); }
  }
  const editing = action === "edit";
  const unit = action === "change" ? selected : undefined;
  const values = editing ? record : unit;
  return <section className="stack">
    <div className="cluster">
      {editable && <Button variant="secondary" disabled={busy} onClick={() => show("edit")}>Edit property</Button>}
      <Button variant="secondary" disabled={busy} onClick={() => show("units")}>Buildings and units</Button>
      <Button variant="secondary" disabled={busy} onClick={() => show("utilities")}>Utilities</Button>
      <Button variant="secondary" disabled={busy} onClick={()=>show("facilities")}>Assets and servicing</Button>
      <Button variant="secondary" disabled={busy} onClick={()=>show("charges")}>Service charges</Button>
      <Button variant="ghost" disabled={busy} onClick={() => show("history")}>Property history</Button>
      {editable && <Button variant="ghost" disabled={busy} onClick={() => show("archive")}>Archive property</Button>}
    </div>
    <Problem value={error} />
    {action==="facilities"&&<Facilities key={record.id} {...target} editable={editable}/>}
    {action==="charges"&&<ServiceCharges key={record.id} {...target} editable={editable}/>}
    {action==="utilities"&&<Utilities key={record.id} {...target} editable={editable}/>}
    {editable && <details className="stack">
      <summary>Use this property for professional services</summary>
      <p>Register this exact record in your personal workspace after ownership review. The service checks your current authority and preserves the original identifier.</p>
      <Button disabled={busy} variant="secondary" onClick={async () => {
        setBusy(true);
        setError(undefined);
        setRegistered(undefined);
        try {
          setRegistered(await call<{ id: string; title: string }>("property-register", target));
        } catch (problem) { setError(problem); }
        finally { setBusy(false); }
      }}>Register verified property</Button>
      {registered && <p role="status">{registered.title} · Workspace reference <code>{registered.id}</code></p>}
    </details>}
    {action === "history" ? <>
      <h3>Property history</h3>
      <Problem value={history.error} />
      {history.isFetching && <p role="status">Loading history…</p>}
      {history.data?.items.length === 0 && <p>No events recorded.</p>}
      <ol className="section-list">{history.data?.items.map((event) => <li key={event.id}>
        <strong>{words(event.event_type)}</strong> · <time dateTime={event.occurred_at}>{new Date(event.occurred_at).toLocaleString("en-NG", { timeZone: record.timezone })} {record.timezone}</time>
        <p>{event.summary}</p></li>)}</ol>
      <div className="cluster">
        {cursor && <Button variant="ghost" onClick={() => setCursor(undefined)}>Most recent</Button>}
        {history.data?.next && <Button variant="ghost" onClick={() => setCursor(history.data!.next!)}>Earlier events</Button>}
      </div>
    </> : action === "units" ? <>
      <h3>Buildings and units</h3>
      <div className="cluster">
        {editable && <Button onClick={() => show("add")}>Add unit</Button>}
        <label><input type="checkbox" checked={archived} onChange={(e) => { setArchived(e.target.checked); setLimit(20); }} /> Include archived</label>
      </div>
      <Problem value={units.error} />
      {units.isFetching && <p role="status">Loading units…</p>}
      {units.data?.length === 0 && <p>No units in this view.</p>}
      <ul className="section-list">{units.data?.slice(0, limit).map((child) =>
        <li key={child.id} className="stack"><div>
          {child.parent_unit_id && <span className="muted">{titles.get(child.parent_unit_id) ?? child.parent_unit_id} / </span>}
          <strong>{child.label}</strong> · {words(child.unit_type)} · {words(child.status)}
          {child.floor_number != null && <span> · Floor {child.floor_number}</span>}
        </div>
        {editable && child.status === "ACTIVE" && <div className="cluster">
          <Button variant="secondary" onClick={() => show("change", child)}>Edit unit</Button>
          <Button variant="ghost" onClick={() => show("add", child)}>Add inside</Button>
          <Button variant="ghost" onClick={() => show("retire", child)}>Archive unit</Button>
        </div>}
      </li>)}</ul>
      {(units.data?.length ?? 0) > limit && <Button onClick={() => setLimit(limit + 20)}>Show more units</Button>}
    </> : action && ["edit","add","change","retire","archive"].includes(action) && <form className="stack" key={action + selected?.id} onSubmit={(event) => {
      event.preventDefault();
      void submit(new FormData(event.currentTarget));
    }}>
      {action === "archive" || action === "retire" ? <>
        <h3>Archive {selected?.label ?? record.title}?</h3>
        <p>This will retire the record from active use. The service checks for ongoing activity before archiving.</p>
        {action === "archive" && <Field label="Reason for archiving" name="reason" required minLength={3} maxLength={500} />}
      </> : <>
        {editing ? <>
          <Field label="Property name" name="title" defaultValue={record.title} required minLength={3} maxLength={160} />
          <label className="field">Description<textarea name="description" rows={4} maxLength={10000} defaultValue={record.description ?? ""} /></label>
          <Field label="Year built" name="year_built" type="number" min={1600} max={2200} defaultValue={record.year_built ?? ""} />
        </> : <>
          {action === "add" && <>
            <h3>Add to {selected?.label ?? record.title}</h3>
            <label className="field">Unit type<select name="unit_type" defaultValue="UNIT">
              {unitKind.options.map((kind) => <option value={kind} key={kind}>{words(kind)}</option>)}
            </select></label>
          </>}
          <Field label="Unit name" name="label" required maxLength={80} defaultValue={unit?.label} />
          <Field label="Floor number" name="floor_number" type="number" min={-10} max={300} defaultValue={unit?.floor_number ?? ""} />
        </>}
        <div className="cluster">{sizes.map((name) => <Field key={name}
          label={name === "floor_area_sqm" ? "Floor area (m²)" : words(name)} type="number" name={name}
          min={name === "floor_area_sqm" ? 1 : 0} max={name === "floor_area_sqm" ? (editing ? 100000000 : 10000000) : (editing ? 500 : 100)}
          defaultValue={values?.[name] ?? ""} />)}</div>
      </>}
      <div className="cluster">
        <Button type="submit" disabled={busy}>{editing ? "Save property changes" : action === "add" || action === "change" ? "Save unit" : "Confirm archive"}</Button>
        <Button variant="ghost" disabled={busy} onClick={() => show(editing || action === "archive" ? undefined : "units")}>Cancel</Button>
      </div>
    </form>}
  </section>;
}
