"use client";

import {CompanyAdvice} from "./company-advice";
import {PropertyAdvice} from "./property-advice";
import {PracticeCalendar,PracticeTimeline} from "./practice-calendar";
import {ProfessionalQuality} from "./professional-quality";
import {DeliveredReports} from "./delivered-reports";
import {ProfessionalMandates} from "./professional-mandates";
import {QuoteReview} from "./quote-review";
import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { v7 } from "uuid";
import { call } from "@/lib/browser-api";
import type { Property, Workspace } from "@/lib/contracts";
import type { ProfessionalOffering, ProfessionalRequest } from "@/lib/professional-contracts";
import { words } from "./dashboard";
import { Button, Field, Problem } from "./ui";

import {ReportConsents} from "./report-consents";

export function Professionals({ accountId, workspace }: { accountId: string; workspace: Workspace }) {
  const [view, setView] = useState<"directory" | "requests">("directory");
  const [advice,showAdvice]=useState(false);
  const [agenda,open]=useState<"visits"|"timeline">();
  const [cases,showCases]=useState(false);
  const [consents,showConsents]=useState(false);
  const [reports,showReports]=useState(false);
  const [mandates, showMandates]=useState(false);
  const [review, setReview] = useState<string>();
  const [selected, setSelected] = useState<string>();
  const [jurisdiction, setJurisdiction] = useState("");
  const [cursor, setCursor] = useState<string>();
  const records = useQuery({
    queryKey: ["professionals", accountId, workspace.id, view, jurisdiction, cursor],
    queryFn: ({ signal }) => call<{ items: (ProfessionalOffering | ProfessionalRequest)[]; next_cursor: string | null }>(
      view === "directory" ? "professional-directory" : "professional-requests",
      { workspaceId: workspace.id, jurisdiction: jurisdiction || undefined, cursor }, signal,
    ),
    enabled: !advice && !selected && !review && !mandates && !reports && !consents && !cases && !agenda,
  });

  if(advice&&workspace.kind==="BUSINESS")return <CompanyAdvice workspace={workspace} back={()=>showAdvice(false)}/>;
  if(advice)return <PropertyAdvice workspace={workspace} back={()=>showAdvice(false)}/>;
  if(agenda==="visits")return <PracticeCalendar workspace={workspace} back={()=>open(undefined)}/>;
  if(agenda==="timeline")return <PracticeTimeline workspace={workspace} back={()=>open(undefined)}/>;
  if(cases)return <ProfessionalQuality workspace={workspace} back={()=>showCases(false)}/>;
  if(consents)return <ReportConsents workspace={workspace} back={()=>showConsents(false)}/>;
  if(reports)return <DeliveredReports workspace={workspace} back={()=>showReports(false)}/>;
  if(mandates)return <ProfessionalMandates workspace={workspace} back={()=>showMandates(false)}/>;
  if(review)return <QuoteReview workspace={workspace} requestId={review} back={()=>{setReview(undefined);records.refetch();}}/>;
  if (selected) return <ProfessionalDetail accountId={accountId} workspace={workspace} id={selected} close={(requested) => {
    setSelected(undefined);
    if (requested) {
      window.dispatchEvent(new CustomEvent("ownesto:professional-requested",{detail:accountId+":"+workspace.id}));
      setCursor(undefined);
      setView("requests");
    }
  }} />;
  return <section className="panel stack">
    <div className="split">
      <h2>{view === "directory" ? "Professional directory" : "Quote requests"}</h2>
    </div>
    <div className="cluster">
      <Button variant="secondary" onClick={()=>open("visits")}>Professional appointments</Button>
      {workspace.kind==="BUSINESS"&&<Button variant="secondary" onClick={()=>showAdvice(true)}>Company advice and diligence</Button>}
      {workspace.kind==="INDIVIDUAL"&&workspace.role==="OWNER"&&<Button variant="secondary" onClick={()=>showAdvice(true)}>Property and sale advice</Button>}
      <Button variant="secondary" onClick={()=>open("timeline")}>Work timeline</Button>
      <Button variant="secondary" onClick={()=>showCases(true)}>My complaints</Button>
      <Button variant="secondary" onClick={()=>showConsents(true)}>Report consent</Button>
      <Button variant="secondary" onClick={()=>showReports(true)}>Delivered reports</Button>
      <Button variant="secondary" data-professional-step="mandates" onClick={()=>showMandates(true)}>Mandates</Button>
      <Button variant="secondary" data-professional-step={view==="directory"?"requests":undefined} onClick={() => {
        setCursor(undefined);
        setView(view === "directory" ? "requests" : "directory");
      }}>{view === "directory" ? "My quote requests" : "Find professionals"}</Button>
    </div>
    {view === "directory" && <form className="cluster" onSubmit={(event) => {
      event.preventDefault();
      const value = new FormData(event.currentTarget).get("region");
      setCursor(undefined);
      setJurisdiction(String(value ?? "").trim().toUpperCase());
    }}>
      <Field label="Country or state code" name="region" defaultValue={jurisdiction} placeholder="NG or NG-LA"
        maxLength={6} pattern="[A-Za-z]{2}(-[A-Za-z0-9]{1,3})?" />
      <Button type="submit" variant="secondary">Search directory</Button>
    </form>}
    <Problem value={records.error} />
    {records.isPending && <p role="status">Loading {view === "directory" ? "professional services" : "requests"}…</p>}
    {records.data?.items.length === 0 && <p className="muted">{view === "directory" ? "No services match these filters." : "This workspace has no quote requests on this page."}</p>}
    <ul className="section-list">
      {records.data?.items.map((item) => "provider_name" in item ?
        <li className="split" key={item.id}>
          <div><strong>{item.title}</strong><br /><span className="muted">{item.provider_name} · {words(item.service)}</span></div>
          <Button variant="secondary" data-professional-step="service" onClick={() => setSelected(item.id)}>View service<span className="sr-only"> {item.title}</span></Button>
        </li> :
        <li key={item.id} className="stack"><div className="split"><strong>{item.purpose}</strong><span>{words(item.state)}</span></div>
          <p className="caption muted">{words(item.service)} · {item.jurisdiction}</p><p>{item.scope}</p><Button variant="secondary" data-professional-step="request-item" aria-label={"Review request "+item.purpose} onClick={()=>setReview(item.id)}>Review request</Button></li>)}
    </ul>
    <div className="cluster">
      {cursor && <Button variant="ghost" onClick={() => setCursor(undefined)}>First page</Button>}
      {records.data?.next_cursor && <Button variant="secondary" onClick={() => setCursor(records.data?.next_cursor ?? undefined)}>Next page</Button>}
    </div>
  </section>;
}

function ProfessionalDetail({ accountId, workspace, id, close }: {
  accountId: string; workspace: Workspace; id: string; close: (requested: boolean) => void;
}) {
  const [advice,showAdvice]=useState(false);
  const [form, setForm] = useState(false);
  const [cursor, setCursor] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<unknown>();
  const request = useRef<{ data: string; key: string } | undefined>(undefined);
  const selected = useQuery({
    queryKey: ["professional-offering", accountId, workspace.id, id],
    queryFn: ({ signal }) => call<ProfessionalOffering>("professional-offering", { workspaceId: workspace.id, offeringId: id }, signal),
  });
  const properties = useQuery({
    queryKey: ["professional-properties", accountId, workspace.id, cursor],
    queryFn: ({ signal }) => call<{ items: Property[]; next_cursor?: string }>("properties", {
      workspaceId: workspace.id, after: cursor,
    }, signal),
    enabled: form,
  });
  const card = selected.data;
  if(advice&&card&&workspace.kind==="BUSINESS")return <CompanyAdvice workspace={workspace} card={card} back={()=>showAdvice(false)}/>;
  if(advice&&card)return <PropertyAdvice workspace={workspace} card={card} back={()=>showAdvice(false)}/>;
  return <section className="panel stack">
    <div className="split">
      <h2>{card?.title ?? "Professional service"}</h2>
      <Button variant="ghost" disabled={busy} onClick={() => close(false)}>Back to directory</Button>
    </div>
    <Problem value={problem ?? selected.error ?? properties.error} />
    {selected.isPending && <p role="status">Loading the service…</p>}
    {card && <>
      <p className="muted">{card.provider_name}{card.verified_firm ? " · Firm verified" : ""}</p>
      <p>{card.description}</p>
      <p className="caption muted">{card.jurisdictions.join(", ")} · {card.consultation_modes.map(words).join(", ")}</p>
      {card.practitioners.map((p,i)=><div key={i}><strong>{p.name} · {words(p.profession)}</strong><p className="caption muted">{p.issuing_body} · {p.region} · Credential expires {p.valid_until.slice(0,10)}</p></div>)}
      {!form&&card.accepting&&card.practitioners.length>0&&workspace.kind==="BUSINESS"&&<div><Button variant="secondary" onClick={()=>showAdvice(true)}>Request company appointment</Button></div>}
      {!form&&card.accepting&&card.practitioners.length>0&&workspace.kind==="INDIVIDUAL"&&workspace.role==="OWNER"&&<div><Button variant="secondary" onClick={()=>showAdvice(true)}>Request property or sale advice</Button></div>}
      {card.notice && <p className="caption muted">{card.notice}</p>}
      {card.accepting && !form && <div><Button data-professional-step="brief" onClick={() => setForm(true)}>Request a quote</Button></div>}
      {form && <>
        <hr className="separator" />
        <h3 className="font-bold">Request a quote in {workspace.name}</h3>
        {properties.isPending && <p role="status">Loading available property records…</p>}
        {properties.data?.items.length === 0 && <p className="muted">A registered property record in this workspace is needed to request a quote.</p>}
        {Boolean(properties.data?.items.length) && <form className="stack" onSubmit={async (event) => {
          event.preventDefault();
          if (busy) return;
          const values = new FormData(event.currentTarget);
          const draft = {
            offering_id: card.id, service: card.service, jurisdiction: values.get("jurisdiction"),
            property_ref: values.get("property"), requester_name: values.get("name"),
            purpose: values.get("purpose"), scope: values.get("scope"),
          };
          const data = JSON.stringify(draft);
          if (request.current?.data !== data) request.current = { data, key: v7() };
          setBusy(true);
          setProblem(undefined);
          try {
            await call<ProfessionalRequest>("professional-request", {
              workspaceId: workspace.id, draft, intent: request.current.key,
            });
            close(true);
          } catch (error) { setProblem(error); }
          finally { setBusy(false); }
        }}>
          <label className="field">Registered property
            <select name="property" data-professional-step="send" required>
              {properties.data?.items.map((property) => <option value={property.id} key={property.id}>{property.id}</option>)}
            </select>
          </label>
          {properties.data?.next_cursor && <div><Button variant="ghost" disabled={busy} onClick={() => setCursor(properties.data?.next_cursor)}>More properties</Button></div>}
          <label className="field">Jurisdiction
            <select name="jurisdiction" required>
              {card.jurisdictions.map((region) => <option value={region} key={region}>{region}</option>)}
            </select>
          </label>
          <Field label="Your name" name="name" autoComplete="name" required minLength={2} maxLength={150} />
          <Field label="Purpose of the work" name="purpose" required minLength={5} maxLength={300} />
          <label className="field">Scope of work
            <textarea name="scope" className="listing-description" rows={4} minLength={10} maxLength={5000} required />
          </label>
          <div><Button type="submit" disabled={busy}>Send quote request</Button></div>
        </form>}
      </>}
    </>}
  </section>;
}
