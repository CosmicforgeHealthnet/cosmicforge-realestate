"use client";

import {useState,useRef,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Booking,WorkTimeline} from "@/lib/practice-calendar";
import type {Workspace} from "@/lib/contracts";
import {words} from "./dashboard";
import {money} from "./listing-market";
import {Button,Field,Problem} from "./ui";

const local=(v:string)=>new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const windowAt=(b:Booking,mins:number)=>local(new Date(Date.parse(mins<0?b.starts_at:b.ends_at)+mins*60000).toISOString());
type Props={workspace:Workspace;back:()=>void};

export function PracticeCalendar({workspace,back}:Props){
 const workspaceId=workspace.id;
 const [cursor,page]=useState<string>();
 const [entry,choose]=useState<Booking>();
 const [cancel,setCancel]=useState(false);
 const [access,grant]=useState(false);
 const [busy,send]=useState(false);
 const [notice,tell]=useState("");
 const [error,fail]=useState<unknown>();
 const token=useRef({key:"",intent:""});
 const rows=useQuery({queryKey:["professional-calendar",workspaceId,cursor],enabled:!entry,
  queryFn:({signal})=>call<{items:Booking[];next_cursor:string|null}>("practice-calendar",{workspaceId,cursor},signal)});
 function change(b?:Booking,remove=false){choose(b);grant(false);setCancel(remove);fail(undefined);tell("");}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!entry||busy)return;
  const form=new FormData(e.currentTarget);
  const data={workspaceId,record:entry,decision:cancel?"CANCELLED":"CONFIRMED",access,cursor,reason:form.get("reason")??"",scope:form.get("scope")??""};
  const key=JSON.stringify(data);
  if(token.current.key!==key)token.current={key,intent:v7()};
  send(true);fail(undefined);
  try{
   const result=await call<Booking>("practice-answer",{...data,intent:token.current.intent});
   token.current.key="";change();
   tell(result.title+" · "+words(result.state)+" · "+local(result.starts_at));
   await rows.refetch();
  }catch(e){fail(e);}finally{send(false);}
 }
 function details(b:Booking){
  return <>
   <div className="split"><h3>{b.title}</h3><strong className="case-state">{words(b.state)}</strong></div>
   <p>{words(b.kind)} · {words(b.mode)} · Time changes · {b.reschedules}</p>
   <strong>{local(b.starts_at)} – {local(b.ends_at)}</strong>
   <p className="caption muted">Scheduled in {b.timezone} · {b.mandate_id?"Mandate "+b.mandate_id:"Request "+b.request_id}</p>
   {b.attendee_name&&<p>{b.attendee_name} · {b.attendee_authority}</p>}
   {b.directions&&<p>Directions · {b.directions}</p>}{b.access_requirements&&<p>Entry requirements · {b.access_requirements}</p>}
   {b.reason&&<p>{b.reason}</p>}
  </>;
 }
 return <section className="panel stack proposal-review practice-view">
  <div className="split"><h2>Professional appointments</h2><Button variant="ghost" disabled={busy} onClick={back}>Back to professionals</Button></div>
  <p>{workspace.name} · Times shown in {Intl.DateTimeFormat().resolvedOptions().timeZone}</p>
  {notice&&<p role="status">{notice}</p>}
  {entry?<form className="stack" onSubmit={submit}>
   {details(entry)}
   {cancel?<><p>Cancellation revokes existing entry permission for this visit.</p><Field label="Cancellation reason" name="reason" maxLength={500}/></>:entry.kind==="SITE_VISIT"&&<>
    <p>Confirming the visit alone does not grant entry.</p>
    <p>Entry holder · {entry.representative_id??entry.account_id}</p>
    <p>Access window · {windowAt(entry,-30)} – {windowAt(entry,30)}</p>
    <label><input type="checkbox" checked={access} onChange={e=>grant(e.target.checked)}/> I have authority to grant property entry for this visit.</label>
    {access&&<Field name="scope" label="Permitted areas" onChange={e=>{const box=e.currentTarget.form?.elements.namedItem("confirmed");if(box instanceof HTMLInputElement)box.checked=false;}} required minLength={3} maxLength={500}/>}
   </>}
   <label key={String(access)}><input type="checkbox" name="confirmed" required/> I reviewed this {cancel?"cancellation":access?"time and entry grant":"time"} for {workspace.name}.</label>
   <Problem value={error}/>
   <div className="cluster"><Button type="submit" disabled={busy}>{cancel?"Confirm cancellation":access?"Confirm time and grant entry":"Confirm time"}</Button>
   <Button variant="ghost" disabled={busy} onClick={()=>change()}>Go back</Button></div>
  </form>:<>
   {rows.isFetching&&<p role="status">Loading appointments…</p>}
   {rows.isError?<><Problem value={rows.error}/><Button onClick={()=>rows.refetch()}>Retry</Button></>:rows.data&&<>
    {!rows.data.items.length&&<p>No professional appointments on this page.</p>}
    {rows.data.items.map(b=><article className="mandate-entry stack" key={b.id}>
     {details(b)}
     <div className="cluster">
      {b.state==="PROPOSED"&&<Button onClick={()=>change(b)}>Review time</Button>}
      {["PROPOSED","CONFIRMED","IN_PROGRESS"].includes(b.state)&&<Button variant="secondary" onClick={()=>change(b,true)}>Cancel appointment</Button>}
     </div></article>)}
    <div className="cluster">{cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First page</Button>}{rows.data.next_cursor&&<Button onClick={()=>page(rows.data.next_cursor??undefined)}>Next page</Button>}</div>
   </>}
  </>}
 </section>;
}

export function PracticeTimeline({workspace,back}:Props){
 const [filters,filter]=useState<{property?:string;project?:string}>({});
 const [limit,more]=useState(20);
 const rows=useQuery({queryKey:["professional-timeline",workspace.id,filters],
  queryFn:({signal})=>call<WorkTimeline>("practice-timeline",{workspaceId:workspace.id,...filters},signal)});
 const data=rows.data;
 const works=new Map(data?.mandates.map(m=>[m.id,m]));
 return <section className="panel stack proposal-review practice-view">
  <div className="split"><h2>Work timeline</h2><Button variant="ghost" onClick={back}>Back to professionals</Button></div>
  <p>{workspace.name} · Up to 200 recent mandates and 300 events per selection. Times are local to this device.</p>
  <form className="cluster" onSubmit={e=>{e.preventDefault();const fields=new FormData(e.currentTarget);more(20);filter({property:String(fields.get("property")).trim()||undefined,project:String(fields.get("project")).trim()||undefined});}}>
   {["property","project"].map(k=><Field key={k} label={words(k)+" reference"} name={k} pattern="[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-7[a-fA-F0-9]{3}-[89aAbB][a-fA-F0-9]{3}-[a-fA-F0-9]{12}"/>)}
   <Button type="submit" disabled={rows.isFetching}>Apply references</Button>
   <Button type="reset" variant="ghost" onClick={()=>{more(20);filter({});}}>Clear</Button>
  </form>
  {rows.isFetching&&<p role="status">Reading timeline…</p>}
  {rows.isError?<><Problem value={rows.error}/><Button onClick={()=>rows.refetch()}>Retry</Button></>:data&&<>
   {data.more&&<p role="status">Earlier events are omitted. Narrow the selection with a property or project reference.</p>}
   {!data.mandates.length&&<p>No professional work found for this selection.</p>}
   {data.money.map(m=><article className="mandate-entry" key={m.currency}>
    <h3>Professional charges · {m.currency}</h3>
    <p>For mandates returned here. Disputes can overlap other amounts.</p>
    <dl>{([["Awaiting approval",m.awaiting_approval_minor],["Approved or collecting",m.approved_minor],["Paid",m.paid_minor],["Refunded",m.refunded_minor],["Disputed",m.disputed_minor]] as const).map(([label,n])=><div key={label}><dt>{label}</dt><dd>{money(m.currency,n)}</dd></div>)}</dl>
   </article>)}
   <p className="caption muted">{data.decisions}</p>
   <ol className="section-list work-events">{data.steps.slice(0,limit).map(s=>{
    const m=works.get(s.mandate_id);
    return <li key={s.kind+s.id} className="stack">
     <div className="split"><strong>{s.title}</strong><time dateTime={s.at}>{local(s.at)}</time></div>
     <p>{words(s.kind)} · {words(s.state)}{s.remote&&" · Remote"} {s.currency&&money(s.currency,s.amount_minor)}</p>
     <p>{m?.practice} · {m?.title}</p>
     {s.action&&<strong>Next action · {words(s.action)}</strong>}
     <details><summary>Record references</summary><p>{s.id}</p><p>Mandate · {s.mandate_id}</p>
     {m?.property_ref&&<p>Property · {m.property_ref}</p>}{m?.project_ref&&<p>Project · {m.project_ref}</p>}</details>
    </li>;
   })}</ol>
   {limit<data.steps.length&&<Button variant="secondary" onClick={()=>more(limit+20)}>Earlier events</Button>}
  </>}
 </section>;
}
