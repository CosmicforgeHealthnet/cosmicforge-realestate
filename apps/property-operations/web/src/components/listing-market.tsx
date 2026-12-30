"use client";

import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { call } from "@/lib/browser-api";
import type { ListingDetail } from "@/lib/listing-contracts";
import { ownerStates, type Availability, type Estimate, type Prices, type Publications } from "@/lib/listing-market";
import { Button, Field, Problem } from "./ui";
import { words } from "./dashboard";

export function money(code:string, minor:number) {
  const format = new Intl.NumberFormat("en-NG",{style:"currency",currency:code,currencyDisplay:"code"});
  return format.format(minor / 10 ** format.resolvedOptions().maximumFractionDigits!);
}
const date = (value:string) => new Date(value).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});

export function ListingMarket({listing,workspaceId,disabled,saved}:{
  listing:ListingDetail; workspaceId:string; disabled:boolean; saved:(copy?:ListingDetail)=>Promise<void>;
}) {
  const context = {workspaceId,listingId:listing.id};
  const [panel,setPanel] = useState("");
  const [busy,setBusy] = useState(false);
  const [issue,setIssue] = useState<unknown>();
  const [notice,setNotice] = useState("");
  const [estimate,setEstimate] = useState<Estimate>();
  const [warning,setWarning] = useState("");
  const keys = useRef(new Map<string,string>());
  const open = !["ARCHIVED","WITHDRAWN"].includes(listing.status);
  const availability = useQuery({queryKey:["availability",workspaceId,listing.id,listing.version],
    queryFn:({signal})=>call<Availability>("listing-availability",context,signal), enabled:panel==="Availability"});
  const history = useQuery({queryKey:["publications",workspaceId,listing.id,listing.version],
    queryFn:({signal})=>call<Publications>("listing-versions",context,signal), enabled:panel==="History"});
  const prices = useQuery({queryKey:["price-history",workspaceId,listing.id,listing.version],
    queryFn:({signal})=>call<Prices>("listing-prices",context,signal), enabled:panel==="History"});
  const a = availability.data;
  const allowed = a ? ownerStates.options.filter(s => (s === a.status || a.allowed_next_statuses.includes(s)) &&
    (s !== "SOLD" || listing.transaction_type === "SALE")) : [];
  const cost = estimate?.cost;
  async function submit(action:string, data:object = {}) {
    if (busy || disabled) return;
    setBusy(true);setIssue(undefined);setNotice("");setWarning("");
    try {
      if (action === "listing-cost") {
        setEstimate(undefined);
        setEstimate(await call<Estimate>(action,{...context,...data}));
      } else {
        const intent = keys.current.get(action) ?? crypto.randomUUID();
        keys.current.set(action,intent);
        const result = await call<ListingDetail|Availability>(action,{...context,...data,intent});
        keys.current.delete(action);
        if (action === "listing-copy" && "id" in result) return await saved(result);
        await availability.refetch();
        await saved();
        setNotice("Availability recorded");
      }
    } catch (e) {setIssue(e);}
    finally {setBusy(false);}
  }
  return <section className="stack" aria-label="Listing tools">
    <div className="cluster">{["Availability","Customer cost","History","Copy listing"].map(name =>
      <Button key={name} variant={panel===name?"secondary":"ghost"} disabled={disabled||busy} aria-expanded={panel===name}
        onClick={()=>{setPanel(panel===name?"":name);setNotice("");setIssue(undefined);setEstimate(undefined);setWarning("");}}>
        {name}</Button>)}</div>
    {panel && <fieldset className="stack" disabled={busy||disabled}>
      <legend className="font-bold">{panel}</legend>
      <Problem value={issue}/>
      {notice && <p role="status">{notice}</p>}
      {panel==="Availability" && <>
        <Problem value={availability.error}/>
        {availability.isPending && <p role="status">Checking availability…</p>}
        {availability.isError && <Button onClick={()=>availability.refetch()}>Reload availability</Button>}
        {a && <>
          <p>{words(a.status)}{a.last_confirmed_at && " · Last confirmed "+date(a.last_confirmed_at)}
            {a.next_confirmation_due && " · Confirm by "+date(a.next_confirmation_due)}</p>
          {listing.transaction_type==="SHORT_LET" && <p>These settings affect the listing. Individual nights are managed in the stay calendar.</p>}
          {open && allowed.length > 0 ? <form key={a.version} className="stack" onSubmit={e=>{
            e.preventDefault();
            const fields = new FormData(e.currentTarget);
            const from = String(fields.get("available_from")||"");
            const until = String(fields.get("available_until")||"");
            if(from && until && until<from){setWarning("Choose an end date on or after the start date.");return;}
            void submit("listing-window",{version:a.version,change:{status:fields.get("availability"),
              available_from:from||undefined, available_until:until||undefined,note:fields.get("note")||undefined}});
          }}>
            <div className="cluster">
              <label className="field">Market status<select name="availability" defaultValue={allowed.some(s=>s===a.status)?a.status:""} required>
                <option disabled value="">Choose a new state</option>
                {allowed.map(s=><option key={s} value={s}>{words(s)}</option>)}</select></label>
              <Field name="available_from" type="date" label="Available from" defaultValue={a.available_from??""}/>
              <Field name="available_until" type="date" label="Available until" defaultValue={a.available_until??""}/>
            </div>
            <Field label="Availability note" name="note" maxLength={500} defaultValue={a.note??""}/>
            <p className="muted">Saving confirms availability. Off market, sold or occupied can pause publication. An occupied home can stay listed with a future start date.</p>
            {warning && <p role="alert">{warning}</p>}
            <div><Button type="submit">Save availability</Button></div>
          </form>:<p>{a.available_from} {a.available_until} {a.note}</p>}
          {open && ["AVAILABLE","TEMP_UNAVAILABLE"].includes(a.status) && <div>
            <p className="muted">Confirm the saved details without edits. This may republish a listing paused for a missed check.</p>
            <Button variant="secondary" onClick={()=>submit("listing-confirm")}>Confirm saved availability</Button>
          </div>}
        </>}
      </>}
      {panel==="Customer cost" && <form className="stack" onChange={()=>setEstimate(undefined)} onSubmit={e=>{
        e.preventDefault();
        const fields = new FormData(e.currentTarget);
        const start = fields.get("arrival"), end = fields.get("departure");
        if(start && end && end<=start){setWarning("Choose a departure after arrival.");return;}
        void submit("listing-cost",{scenario:start && end ? {check_in:start+"T00:00:00Z",check_out:end+"T00:00:00Z"}:
          fields.get("months")?{term_months:Number(fields.get("months"))}:{}});
      }}>
        {listing.transaction_type==="SHORT_LET"?<div className="cluster">
          <Field label="Arrival" name="arrival" type="date" required/><Field label="Departure" name="departure" type="date" required/>
        </div>:listing.transaction_type!=="SALE" && <Field label="Term in months" type="number" name="months" min={1} max={600} required
          defaultValue={listing.details?.min_term_months??12}/>}
        {warning && <p role="alert">{warning}</p>}
        <div><Button type="submit">Calculate customer cost</Button></div>
        {cost && <section aria-label="Cost breakdown" className="stack">
          <h4>Due upfront · {money(cost.currency,cost.upfront_total_minor)}</h4>
          {cost.lines.map((l,i)=><div className="split" key={i}><span>{l.label} · {words(l.timing)} · {words(l.payable_to)}{l.refundable?" · Refundable":""}</span><strong>{money(cost.currency,l.amount_minor)}</strong></div>)}
          <p>Recurring per cycle · {money(cost.currency,cost.recurring_per_cycle_minor)} · {words(cost.cycle)}</p>
          <p>Refundable · {money(cost.currency,cost.refundable_total_minor)}</p>
          <p>Term total excluding refundable deposits · {money(cost.currency,cost.term_total_minor)}</p>
          {cost.optional_lines?.map((l,i)=><p key={i}>Optional extra · {l.label} · {money(cost.currency,l.amount_minor)}</p>)}
          {cost.assumptions?.map((s,i)=><p className="muted" key={i}>{s}</p>)}
          <small>Estimate only · Price reference {estimate.pricing_version_id}</small>
        </section>}
      </form>}
      {panel==="History" && <>
        <Problem value={history.error??prices.error}/>
        {(history.isFetching||prices.isFetching)&&<p role="status">Checking revisions…</p>}
        <h4>Publications</h4>
        {history.data?.items.length===0 && <p>No published versions yet.</p>}
        {history.data?.items.map(v=><details key={v.version_no}><summary>Version {v.version_no} · {words(v.reason)} · {date(v.created_at)}</summary>
          <strong>{v.snapshot.title}</strong><p>{v.snapshot.description}</p></details>)}
        <h4>Price history</h4>
        {prices.data?.items.length===0 && <p>No prices yet.</p>}
        {prices.data?.items.map(v=><div key={v.version_no}><strong>Price {v.version_no} · {money(v.currency,v.base_amount_minor)} / {words(v.base_period)}</strong>
          <p>{date(v.created_at)} · {words(v.payment_cycle)} · Deposit {money(v.currency,v.deposit_amount_minor)}{v.active?" · Active":""}{v.accepted?" · Accepted":""}</p></div>)}
      </>}
      {panel==="Copy listing" && <>
        <p>Start another draft for this property with the saved description, photos and price. The original listing stays unchanged.</p>
        <Button onClick={()=>submit("listing-copy")}>Create draft copy</Button>
      </>}
    </fieldset>}
  </section>;
}
