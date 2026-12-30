"use client";

import { useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { call } from "@/lib/browser-api";
import {
  category, listingStatus, propertyDraft, propertyStatus, type Listing, type PersonalProperty, type PropertyDetail,
} from "@/lib/portfolio-contracts";
import type { Workspace } from "@/lib/contracts";
import { words } from "./dashboard";
import { IdentityVerification } from "./identity-verification";
import { PropertyControls } from "./property-controls";
import { ListingEditor } from "./listing-editor";
import { Button, Field, Problem } from "./ui";

export function OwnerPortfolio({ accountId, workspace, initialStatus, listings = false }: {
  accountId: string; workspace: Workspace; initialStatus?: string; listings?: boolean;
}) {
  const queryClient = useQueryClient();
  function guide(action: "opened" | "cancelled" | "saved") {
    window.dispatchEvent(new CustomEvent("ownesto:property-guide", { detail: { scope: accountId + ":" + workspace.id, action } }));
  }
  const [status, setStatus] = useState(initialStatus ?? "");
  const [pages, setPages] = useState<(string | undefined)[]>([undefined]);
  const [review, setReview] = useState(false);
  const [propertyId, setPropertyId] = useState<string>();
  const [create, setCreate] = useState(false);
  const [editing, setEditing] = useState<string | "new">();
  const showingRecords = !create && !propertyId && !editing;
  const kind = listings ? "owner-listings" : "owner-properties";
  const cursor = pages.at(-1);
  const records = useQuery({
    queryKey: [kind, accountId, workspace.id, status, cursor],
    queryFn: ({ signal }) => call<{ items: (PersonalProperty | Listing)[]; next_cursor?: string | null }>(kind, {
      workspaceId: workspace.id, status: status || undefined, cursor,
    }, signal),
    enabled: showingRecords,
  });
  const detail = useQuery({
    queryKey: ["owner-property", accountId, workspace.id, propertyId],
    queryFn: ({ signal }) => call<PropertyDetail>("owner-property", { workspaceId: workspace.id, propertyId }, signal),
    enabled: Boolean(propertyId),
  });

  if (editing) {
    return <ListingEditor workspaceId={workspace.id} initialId={editing === "new" ? undefined : editing}
      onBack={() => setEditing(undefined)} onChanged={() => {
        void queryClient.invalidateQueries({ queryKey: [kind, accountId, workspace.id] });
        void queryClient.invalidateQueries({ queryKey: ["personal-overview", accountId, workspace.id] });
      }} />;
  }
  if (create) {
    return <section className="panel stack">
      <div className="split"><h2>New property draft</h2><Button data-guide="back-to-register" variant="ghost" onClick={() => { setCreate(false); guide("cancelled"); }}>Back to portfolio</Button></div>
      <CreateProperty workspaceId={workspace.id} onCreated={(record) => {
        queryClient.setQueryData(["owner-property", accountId, workspace.id, record.id], record);
        void queryClient.invalidateQueries({ queryKey: ["owner-properties", accountId, workspace.id] });
        void queryClient.invalidateQueries({ queryKey: ["personal-overview", accountId, workspace.id] });
        setPropertyId(record.id);
        guide("saved");
        setCreate(false);
      }} />
    </section>;
  }
  if (propertyId && review) {
    return <div className="stack">
      <div className="split"><strong>{detail.data?.title}</strong>
        <Button variant="ghost" onClick={() => { setReview(false); void detail.refetch(); }}>Back to property</Button>
      </div>
      <IdentityVerification accountId={accountId} property={{ workspaceId: workspace.id, propertyId }} />
    </div>;
  }
  if (propertyId) {
    return <section className="panel stack">
      <div className="split"><h2>{detail.data?.title ?? "Property details"}</h2><Button data-guide="back-to-register" variant="ghost" onClick={() => setPropertyId(undefined)}>Back to portfolio</Button></div>
      {detail.isPending && <p role="status">Loading property…</p>}
      <Problem value={detail.error} />
      {detail.data && <dl className="stack">
        <div><dt className="caption muted">Property ID</dt><dd><code>{detail.data.id}</code></dd></div>
        <div><dt className="caption muted">Status</dt><dd>{words(detail.data.status)}</dd></div>
        <div><dt className="caption muted">Type</dt><dd>{words(detail.data.property_type)}</dd></div>
        {detail.data.address && <div><dt className="caption muted">Address</dt><dd>
          {[detail.data.address.line1, detail.data.address.city, detail.data.address.state_region].filter(Boolean).join(", ")}
        </dd></div>}
        {detail.data.description && <div><dt className="caption muted">Description</dt><dd>{detail.data.description}</dd></div>}
      </dl>}
      {detail.data && <div><Button onClick={() => setReview(true)}>Ownership evidence</Button></div>}
      {detail.data && <PropertyControls workspaceId={workspace.id} record={detail.data} changed={(next) => {
        queryClient.setQueryData(["owner-property", accountId, workspace.id, next.id], next);
        for (const section of ["owner-properties", "personal-overview"]) {
          void queryClient.invalidateQueries({ queryKey: [section, accountId, workspace.id] });
        }
      }} />}
    </section>;
  }
  return <section className="panel stack">
    <div className="split">
      <h2>{listings ? "Property listings" : "Personal property records"}</h2>
      {listings && <Button onClick={() => setEditing("new")}><Plus size={18} aria-hidden /> Create listing</Button>}
      {!listings && <Button data-guide="add-property" onClick={() => { setCreate(true); guide("opened"); }}><Plus size={18} aria-hidden /> Add property</Button>}
    </div>
    <label className="field" style={{ maxWidth: 250 }}>Status
      <select value={status} onChange={(event) => { setStatus(event.currentTarget.value); setPages([undefined]); }}>
        <option value="">All statuses</option>
        {(listings ? listingStatus.options : propertyStatus.options).map((value) => <option key={value} value={value}>{words(value)}</option>)}
      </select>
    </label>
    {records.isPending && <p role="status">Loading {listings ? "listings" : "properties"}…</p>}
    <Problem value={records.error} />
    {records.error && <div><Button variant="secondary" onClick={() => records.refetch()}>Reload records</Button></div>}
    {records.data?.items.length === 0 && <p className="muted">No {listings ? "listings" : "properties"} match this filter.</p>}
    <ul className="section-list">
      {records.data?.items.map((item) => <li className="split" key={item.id}>
        <div><strong>{item.title || item.id}</strong><br />
          <span className="caption muted">{words(item.status)}{"property_type" in item ? ` · ${words(item.property_type)}` : item.transaction_type ? ` · ${words(item.transaction_type)}` : ""}</span>
        </div>
        {listings && <Button variant="secondary" onClick={() => setEditing(item.id)}>Open listing<span className="sr-only"> {item.title}</span></Button>}
        {!listings && <Button variant="secondary" onClick={() => setPropertyId(item.id)}>Open property<span className="sr-only"> {item.title}</span></Button>}
      </li>)}
    </ul>
    {(pages.length > 1 || records.data?.next_cursor) && <div className="cluster" aria-label="Page navigation">
      <Button variant="secondary" disabled={pages.length < 2 || records.isFetching} onClick={() => setPages(pages.slice(0, -1))}>Previous</Button>
      <Button variant="secondary" disabled={!records.data?.next_cursor || records.isFetching} onClick={() => {
        const next = records.data?.next_cursor;
        if (next && !pages.includes(next)) setPages([...pages, next]);
      }}>Next</Button>
    </div>}
  </section>;
}

function CreateProperty({ workspaceId, onCreated }: { workspaceId: string; onCreated: (record: PropertyDetail) => void }) {
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const [invalid, setInvalid] = useState(false);
  const intent = useRef<{ body: string; id: string } | undefined>(undefined);

  return <form className="stack" onSubmit={async (event) => {
    event.preventDefault();
    if (busy) return;
    const values = new FormData(event.currentTarget);
    const input = {
      title: values.get("title"), category: values.get("category"), property_type: String(values.get("type")).trim().toUpperCase(),
      address: {
        line1: values.get("line1"), city: values.get("city"), state_region: values.get("region"),
        country_code: String(values.get("country")).trim().toUpperCase(),
      },
    };
    const validated = propertyDraft.safeParse(input);
    setProblem(undefined);
    setInvalid(!validated.success);
    if (!validated.success) return;
    const body = JSON.stringify(validated.data);
    if (intent.current?.body !== body) intent.current = { body, id: crypto.randomUUID() };
    setBusy(true);
    try {
      onCreated(await call<PropertyDetail>("owner-create-property", {
        workspaceId, property: validated.data, intent: intent.current.id,
      }));
    } catch (error) { setProblem(error); }
    finally { setBusy(false); }
  }}>
    <Problem value={problem} />
    {invalid && <p className="error" role="alert">Check the property type and address. Use a two-letter country code.</p>}
    <Field name="title" label="Property name" required minLength={3} maxLength={160} />
    <div className="two-columns">
      <label className="field">Category
        <select name="category" required>
          {category.options.map((value) => <option key={value} value={value}>{words(value)}</option>)}
        </select>
      </label>
      <Field name="type" label="Property type" required placeholder="Apartment" pattern="[A-Za-z][A-Za-z0-9_]{1,39}" maxLength={40} />
    </div>
    <Field name="line1" label="Street address" autoComplete="address-line1" required maxLength={200} />
    <div className="cluster">
      <Field name="city" label="City or town" autoComplete="address-level2" required maxLength={100} />
      <Field name="region" label="State or region" autoComplete="address-level1" required maxLength={100} />
      <Field name="country" label="Country code" autoComplete="country" required maxLength={2} defaultValue="NG" />
    </div>
    <div><Button data-guide="save-property" type="submit" disabled={busy}>{busy ? "Saving…" : "Save property draft"}</Button></div>
  </form>;
}
