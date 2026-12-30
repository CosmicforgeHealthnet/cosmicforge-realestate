"use client";

import {useEffect,useRef,useState} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";
import {call} from "@/lib/browser-api";
import {visitStages,visitHosts,cancellations,visitInputs,type Viewing,type ViewingAction} from "@/lib/viewing-contracts";

const when=(time:string)=>new Date(time).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});

export function Viewings({workspaceId}:{workspaceId:string}){
 const cache=useQueryClient();
 const [status,setStatus]=useState("");
 const [pages,setPages]=useState<string[]>([]);
 const [selected,select]=useState("");
 const [issue,setIssue]=useState<unknown>();
 const [notice,setNotice]=useState("");
 const [busy,setBusy]=useState(false);
 const retry=useRef<{input:string;intent:string}|undefined>(undefined);
 const cursor=pages.at(-1);
 const queue=useQuery({queryKey:["viewings",workspaceId,status,cursor],enabled:!selected,
    queryFn:({signal})=>call<{items:Viewing[];cursor?:string}>("viewings",{workspaceId,status:status||undefined,cursor},signal)});
 const detail=useQuery({queryKey:["viewing",workspaceId,selected],enabled:!!selected,
    queryFn:({signal})=>call<Viewing>("viewing",{workspaceId,viewingId:selected},signal)});
 const item=detail.data;
 async function send(action:ViewingAction,change:object){
   if(busy||!item)return;
   const input=visitInputs[action].safeParse(change);
   setIssue(undefined);setNotice("");
   if(!input.success){
     setNotice(action==="reschedule"?"Choose a valid slot or a future time window up to four hours long.":"Check the details and try again.");
     return;
   }
   const fingerprint=JSON.stringify([action,item.id,item.version,action==="check-in"?undefined:change]);
   if(retry.current?.input!==fingerprint)retry.current={input:fingerprint,intent:crypto.randomUUID()};
   setBusy(true);
   try{
     const updated=await call<Viewing>("viewing-"+action,{workspaceId,viewingId:item.id,change:input.data,
       ...(action==="notes"?{version:item.version}:{intent:retry.current.intent})});
     if(updated.listing_id!==item.listing_id||updated.customer_ref_id!==item.customer_ref_id)throw Error();
     retry.current=undefined;
     cache.setQueryData(["viewing",workspaceId,item.id],updated);
     setNotice("Viewing updated · "+words(updated.status));
     await Promise.all(["viewings","enquiries","enquiry","viewing-slots"].map(k=>cache.invalidateQueries({queryKey:[k,workspaceId]})));
   }catch(e){setIssue(e);}finally{setBusy(false);}
 }
 if(!selected)return <section className="panel stack">
   <div className="split"><h2>Viewing schedule</h2>
   <label className="field">Status<select value={status} onChange={e=>{setStatus(e.target.value);setPages([]);}}>
     <option value="">All statuses</option>
     {visitStages.options.map(v=><option key={v} value={v}>{words(v)}</option>)}
   </select></label></div>
   <Problem value={queue.error}/>
   {queue.isError&&<Button onClick={()=>queue.refetch()}>Retry</Button>}
   {queue.isFetching&&<p role="status">Loading appointments…</p>}
   {queue.data?.items.length===0&&<p>No appointments match this view. Open viewing slots under a published or paused listing.</p>}
   <ul className="section-list">{queue.data?.items.map(r=><li key={r.id}>
     <button type="button" className="choice split w-full" onClick={()=>{select(r.id);setNotice("");setIssue(undefined);}}>
       <span><strong>{r.customer_display_name}</strong><span className="block">{when(r.starts_at)} · {words(r.mode)}</span></span>
       <span>{words(r.status)}</span>
     </button>
   </li>)}</ul>
   <div className="cluster">
     {!!pages.length&&<Button variant="secondary" onClick={()=>setPages(p=>p.slice(0,-1))}>Previous</Button>}
     {queue.data?.cursor&&<Button variant="secondary" onClick={()=>setPages(p=>[...p,queue.data.cursor!])}>Next</Button>}
   </div>
 </section>;
 return <section className="stack">
   <div className="split">
     <Button variant="ghost" disabled={busy} onClick={()=>select("")}>All viewings</Button>
     <Button variant="secondary" disabled={busy||detail.isFetching} onClick={()=>{setIssue(undefined);setNotice("");void detail.refetch();}}>Refresh viewing</Button>
   </div>
   <Problem value={issue??detail.error}/>
   {notice&&<p role="status">{notice}</p>}
   {detail.isFetching&&<p role="status">Checking appointment…</p>}
   {item&&<Visit key={item.id+item.version} row={item} disabled={busy||detail.isFetching||detail.isError} send={send}/>}
 </section>;
}

function Visit({row:r,disabled,send}:{row:Viewing;disabled:boolean;send:(a:ViewingAction,input:object)=>Promise<void>}){
 const [host,setHost]=useState(r.host_type);
 const active=["REQUESTED","CONFIRMED","RESCHEDULED"].includes(r.status);
 const moves=r.allowed_next_statuses;
 const complete=moves.includes("COMPLETED");
 const [past,setPast]=useState(()=>Date.parse(r.starts_at)<=Date.now());
 useEffect(()=>{
   if(past)return;
   let timer:number;
   function check(){
     const left=Date.parse(r.starts_at)-Date.now();
     if(left<=0)setPast(true);
     else timer=window.setTimeout(check,Math.min(left,2147483647));
   }
   timer=window.setTimeout(check,0);
   return ()=>window.clearTimeout(timer);
 },[past,r.starts_at]);
 return <fieldset className="stack" disabled={disabled}>
  <section className="panel stack">
   <h2>{r.customer_display_name}</h2>
   <strong>{words(r.status)} · {words(r.mode)}</strong>
   <p>{when(r.starts_at)} – {when(r.ends_at)} · {Intl.DateTimeFormat().resolvedOptions().timeZone}</p>
   <p>Host · {words(r.host_type)} {r.host_ref_id}</p>
   {r.proposed_starts_at&&r.proposed_ends_at&&<p>Awaiting customer response · {when(r.proposed_starts_at)} – {when(r.proposed_ends_at)}</p>}
   {r.cancel_reason&&<p>Cancelled · {words(r.cancel_reason)}</p>}
   {r.mode==="VIRTUAL_LIVE"&&<p>CF Meet · {words(r.video_session)}</p>}
   <p className="muted">Property <code>{r.property_id}</code><br/>Listing <code>{r.listing_id}</code></p>
   {r.occupied&&<p>{r.occupant_consent_recorded?"Occupant consent recorded":"Occupied property · consent pending"}</p>}
   {active&&r.occupied&&!r.occupant_consent_recorded&&<form className="stack" onSubmit={e=>{
     e.preventDefault();void send("occupant-consent",{consent_ref:new FormData(e.currentTarget).get("ref")});
   }}>
     <Field label="Occupant consent reference" name="ref" required maxLength={128}/>
     <Button type="submit">Record consent</Button>
   </form>}
   {r.status==="REQUESTED"&&moves.includes("CONFIRMED")&&!past&&<div><Button onClick={()=>send("approve",{})}>Approve viewing</Button></div>}
   {moves.includes("CHECKED_IN")&&<form className="stack" onSubmit={e=>{
     e.preventDefault();const code=new FormData(e.currentTarget).get("code");
     e.currentTarget.reset();void send("check-in",code?{access_code:code}:{});
   }}>
     {r.access_code_issued&&<Field name="code" label="Visitor access code" autoComplete="off" inputMode="numeric" pattern="[0-9]{6}" maxLength={6} required/>}
     <Button type="submit">Check in visitor</Button>
   </form>}
  </section>
  {(complete||moves.includes("NO_SHOW")&&past)&&<form className="panel stack" onSubmit={e=>{
    e.preventDefault();const f=new FormData(e.currentTarget);
    void send("outcome",{outcome:complete?"COMPLETED":"NO_SHOW",rating:Number(f.get("rating"))||undefined,
     feedback:String(f.get("feedback")).trim()||undefined,safety_flag:f.has("flag")});
  }}>
    <h3>Attendance</h3>
    <Field type="number" label="Rating out of five" name="rating" min={1} max={5}/>
    <Field label="Visit feedback" name="feedback" maxLength={2000}/>
    <label><input type="checkbox" name="flag"/> Flag a safety concern for review</label>
    <Button type="submit">{complete?"Complete viewing":"Confirm no-show"}</Button>
  </form>}
  {active&&<section className="panel stack">
    <details><summary>Assign a host</summary>
      <form className="stack" onSubmit={e=>{
        e.preventDefault();void send("representative",{host_type:host,host_ref_id:new FormData(e.currentTarget).get("host")||undefined});
      }}>
       <label className="field">Host type<select value={host} onChange={e=>setHost(visitHosts.parse(e.target.value))}>
        {visitHosts.options.map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
       {host!=="OWNER"&&<Field key={host} label={host==="MANAGER"?"Manager assignment ID":"Authorised representative ID"} name="host" required/>}
       <Button type="submit">Save host</Button>
      </form>
    </details>
    {moves.includes("RESCHEDULED")&&<details><summary>Propose a new time</summary>
      <form className="stack" onSubmit={e=>{
        e.preventDefault();const f=new FormData(e.currentTarget);
        void send("reschedule",{starts_at:new Date(String(f.get("from"))).toISOString(),ends_at:new Date(String(f.get("to"))).toISOString()});
      }}>
       <p>Choose up to four hours in local time. The customer needs to accept the proposal.</p>
       <Field label="Proposed start" name="from" type="datetime-local" required/>
       <Field label="Proposed end" name="to" type="datetime-local" required/>
       <Button type="submit">Send time proposal</Button>
      </form>
    </details>}
    {moves.includes("CANCELLED")&&<details><summary>Cancel viewing</summary>
      <form className="stack" onSubmit={e=>{
        e.preventDefault();void send("cancel",{reason_code:new FormData(e.currentTarget).get("reason")});
      }}>
       <label className="field">Cancellation reason<select name="reason" required defaultValue="">
         <option disabled value="">Choose a reason</option>
         {cancellations.options.map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
       <Button type="submit">Confirm viewing cancellation</Button>
      </form>
    </details>}
  </section>}
  <form className="panel stack" onSubmit={e=>{
    e.preventDefault();void send("notes",{owner_notes:new FormData(e.currentTarget).get("note")});
  }}>
    <label className="field">Owner notes<textarea name="note" maxLength={2000} defaultValue={r.owner_notes??""}/></label>
    <Button type="submit" variant="secondary">Save viewing notes</Button>
  </form>
  {!!r.attendance.length&&<section className="panel stack"><h3>Visit history</h3>
    {r.attendance.map((a,i)=><div key={i}>
      <strong>{words(a.party)} · {words(a.outcome)} · {when(a.occurred_at)}</strong>
      <p>{a.feedback} {a.rating&&a.rating+"/5"} {a.safety_flag&&"Safety concern flagged"}</p>
    </div>)}
  </section>}
 </fieldset>;
}
