"use client";
import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Advice} from "@/lib/property-advice";
import type {Property,Workspace} from "@/lib/contracts";
import type {ProfessionalOffering} from "@/lib/professional-contracts";
import type {Sale} from "@/lib/sale-data";
import {money} from "./listing-market";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

const purposes=["VALUATION","SURVEY","LEGAL_DUE_DILIGENCE","TITLE_SEARCH","INSPECTION","TAX_ADVICE","CONVEYANCING","OTHER"];
const stages=["REQUESTED","QUOTING","APPOINTED","IN_PROGRESS","REPORT_SUBMITTED","ACCEPTED","DISPUTED","CANCELLED"];
function choices(a:Advice){
 const allowed:string[]=[];
 if(a.status==="QUOTING"&&a.licence_ref&&a.quote_amount_minor!=null&&(!a.quote_valid_until||Date.parse(a.quote_valid_until)>Date.now()))allowed.push("APPOINT");
 if(a.sale_id&&["APPOINTED","IN_PROGRESS"].includes(a.status))allowed.push("GRANT_DATA_ROOM");
 if(a.data_room_grant_id)allowed.push("REVOKE_DATA_ROOM");
 if(["REPORT_SUBMITTED","DISPUTED"].includes(a.status)&&a.report_signed&&a.report_media_id)allowed.push("ACCEPT_REPORT");
 if(a.status==="REPORT_SUBMITTED")allowed.push("DISPUTE_REPORT");
 if(a.status==="ACCEPTED")allowed.push("RATE");
 if(stages.slice(0,4).includes(a.status))allowed.push("CANCEL");
 return allowed;
}
function ref(a:Advice){return {appointmentId:a.id,property:a.property_id,sale:a.sale_id,professional:a.professional_ref};}
const options=(items:string[])=>items.map(v=><option key={v} value={v}>{words(v)}</option>);
export function PropertyAdvice({workspace,card,back}:{workspace:Workspace;card?:ProfessionalOffering;back:()=>void}){
 const workspaceId=workspace.id;
 const [current,select]=useState<Advice>(),[status,filter]=useState(""),[sale,mode]=useState(false);
 const [cursor,page]=useState<string>(),[busy,wait]=useState(false),[error,fail]=useState<unknown>();
 const [action,choose]=useState(""),[finding,link]=useState(""),[saved,mark]=useState(false);
 const [offset,setOffset]=useState(0);
 const last=useRef({key:"",intent:""}),box=useRef<HTMLHeadingElement>(null);
 const list=useQuery({queryKey:["advice",workspaceId,status,cursor],enabled:!card&&!current,
  queryFn:({signal})=>call<{items:Advice[];cursor?:string}>("advice-list",{workspaceId,status:status||undefined,cursor},signal)});
 const properties=useQuery({queryKey:["advice-place",workspaceId,cursor],enabled:!!card&&!current&&!sale,
  queryFn:({signal})=>call<{items:Property[];next_cursor?:string}>("properties",{workspaceId,after:cursor},signal)});
 const sales=useQuery({queryKey:["advice-sale",workspaceId,cursor],enabled:!!card&&!current&&sale,
  queryFn:({signal})=>call<{items:Sale[];cursor?:string}>("sales-list",{workspaceId,cursor},signal)});
 function reset(){choose("");link("");fail(undefined);mark(false);}
 async function send(name:string,data:object,write=true){
  if(busy)return;
  wait(true);fail(undefined);
  const key=JSON.stringify([workspaceId,name,data]);
  if(write&&key!==last.current.key)last.current={key,intent:v7()};
  try{
   const item=await call<Advice>(name,{workspaceId,...data,...(write?{intent:last.current.intent,confirmed:true}:{})});
   reset();select(item);mark(write);last.current={key:"",intent:""};box.current?.focus();
  }catch(e){fail(e);}finally{wait(false);}
 }
 function submit(event:FormEvent<HTMLFormElement>){
  event.preventDefault();
  const data=new FormData(event.currentTarget);
  const text=(k:string)=>String(data.get(k)??"").trim();
  if(!current&&card){
   const person=card.practitioners.find(p=>p.account_id===text("person"));
   if(person)void send("advice-request",{offering:card.id,professional:person.account_id,professionalName:person.name,[sale?"sale":"property"]:text("subject"),purpose:text("purpose"),scope:text("scope"),currency:text("currency"),due:text("due")||undefined});
  }else if(current){
   const base={...ref(current),version:current.version};
   if(finding)return void send("advice-link",{...base,findingId:finding,target_type:text("target"),target_id:text("reference")});
   const command={action,...(action==="APPOINT"?{fee_collection:text("fee"),acknowledge_conflict:data.has("ack")}:
    action==="CANCEL"?{reason_code:text("reason")}:action==="RATE"?{rating:Number(text("rating")),note:text("note")||undefined}:
    action==="DISPUTE_REPORT"?{note:text("note")}:action==="GRANT_DATA_ROOM"?{categories:data.getAll("category"),expires_in_days:Number(text("days"))}:{})};
   void send("advice-act",{...base,command});
  }
 }
 const next=sale?sales.data?.cursor:properties.data?.next_cursor;
 const places=sale?sales.data?.items:properties.data?.items;
 const a=current,allowed=a?choices(a):[];
 return <section className="panel stack wrap-anywhere">
  <div className="split"><div><p className="caption muted">{workspace.name} · Professionals</p><h2 ref={box} tabIndex={-1}>Property and sale advice</h2></div>
   <Button variant="ghost" disabled={busy} onClick={()=>{if(a&&!card){reset();select(undefined);}else back();}}>{a&&!card?"Back to advice":card?"Back to service":"Back to professionals"}</Button></div>
  {busy&&<p role="status">Checking the current record…</p>}
  {saved&&<p role="status">Recorded · {words(a!.status)}</p>}
  <Problem value={error??(a?null:card?sale?sales.error:properties.error:list.error)}/>
  {!a&&!card&&<>
   <p>Request a named practitioner from an available directory service. Check their quote, report and document access here.</p>
   <label className="field">Appointment status<select value={status} onChange={e=>{filter(e.target.value);page(undefined);setOffset(0);}}><option value="">All recent appointments</option>{options(stages)}</select></label>
   {list.isPending&&<p role="status">Loading appointments…</p>}
   {list.isError&&<Button onClick={()=>list.refetch()}>Try again</Button>}
   {list.data?.items.length===0&&<p>No appointments in this view.</p>}
   {list.data?.items.length===200&&<p>Showing the latest 200 matches. Choose a status to narrow the results.</p>}
   <ul className="section-list">{list.data?.items.slice(offset,offset+20).map(r=><li key={r.id} className="split">
    <div><strong>{r.professional_label} · {words(r.purpose)}</strong><p>{words(r.status)} · {r.created_at.slice(0,10)}</p>{r.due_by&&<p>Due {r.due_by}</p>}</div>
    <Button disabled={busy} variant="secondary" onClick={()=>send("advice-read",ref(r),false)}>Review appointment<span className="sr-only"> {r.professional_label}</span></Button></li>)}</ul>
   <div className="cluster">{offset>0&&<Button onClick={()=>setOffset(offset-20)}>Previous appointments</Button>}
    {(list.data?.items.length??0)>offset+20?<Button onClick={()=>setOffset(offset+20)}>More appointments</Button>:list.data?.cursor&&<Button onClick={()=>{setOffset(0);page(list.data?.cursor);}}>Next page</Button>}
    {cursor&&<Button onClick={()=>{page(undefined);setOffset(0);}}>First page</Button>}</div>
  </>}
  <fieldset className="stack min-w-0" disabled={busy}>
  {!a&&card&&<form className="stack" onSubmit={submit}>
   <h3>{card.title}</h3><p>This sends the scope to the selected practitioner. You can decide on their quote later.</p>
   <label className="field">Practitioner<select required name="person" defaultValue=""><option value="">Select a practitioner</option>{card.practitioners.map((p,i)=><option key={i} value={p.account_id}>{p.name} · {words(p.profession)} · {p.region} · {p.issuing_body}</option>)}</select></label>
   <label className="field">Advice for<select value={sale?"sale":"property"} onChange={e=>{mode(e.target.value==="sale");page(undefined);}}><option value="property">Registered property</option><option value="sale">Sale due diligence</option></select></label>
   <label className="field">{sale?"Sale record":"Property record"}<select key={String(sale)+cursor} name="subject" required defaultValue=""><option value="">Choose a record</option>
    {places?.map(p=><option value={p.id} key={p.id}>{"sale_kind" in p?words(p.sale_kind)+" · "+words(p.status):words(p.state)} · {p.id}</option>)}</select></label>
   {places?.length===0&&<p>No eligible records here. Check your workspace register.</p>}
   {next&&<Button variant="ghost" onClick={()=>page(next)}>More records</Button>}{cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First records</Button>}
   <label className="field">Reason for advice<select required name="purpose" defaultValue=""><option value="">Select a purpose</option>{options(purposes)}</select></label>
   <label className="field">Scope of advice<textarea required name="scope" maxLength={4000} rows={4}/></label>
   <div className="cluster"><Field label="Quote currency" name="currency" defaultValue="NGN" pattern="[A-Z]{3}" required/><Field label="Due date (optional)" name="due" type="date"/></div>
   <Button type="submit" disabled={!places?.length}>Send advice request</Button>
  </form>}
  {a&&<>
   <header className="advice-head"><div><p className="caption muted">{words(a.purpose)} · {a.sale_id?"Sale due diligence":"Property"}</p>
    <h3>{a.professional_label}</h3></div><strong>{words(a.status)}</strong></header>
   <p>{a.scope}</p>
   {a.quote_amount_minor!=null&&<dl className="advice-quote">
    <div><dt>Quoted fee</dt><dd>{money(a.currency,a.quote_amount_minor)}</dd></div>
    <div><dt>Paid</dt><dd>{money(a.currency,a.paid_minor)}</dd></div>
    {a.quote_valid_until&&<div><dt>Quote expires</dt><dd><time dateTime={a.quote_valid_until}>{new Intl.DateTimeFormat("en-NG",{day:"numeric",month:"short",year:"numeric",hour:"2-digit",minute:"2-digit",timeZoneName:"short"}).format(new Date(a.quote_valid_until))}</time></dd></div>}
   </dl>}
   {a.due_by&&<p>Due {a.due_by}</p>}
   {a.payment_status&&<p>Payment · {words(a.payment_status)}</p>}
   {a.fee_collection&&<p>Collection · {words(a.fee_collection)}</p>}
   {a.quote_amount_minor!=null&&<p>{a.licence_ref?"Licence reference · "+a.licence_ref:"Licence confirmation pending"}</p>}
   <details className="advice-refs"><summary>Record references</summary><p>{a.sale_id?"Sale":"Property"} · {a.sale_id||a.property_id}<br/>Appointment · {a.id}</p></details>
   {a.conflict_declared&&<p className="alert">Declared conflict · {a.conflict_note||"Ask the professional for details before appointing."}</p>}
   {a.status==="QUOTING"&&!allowed.includes("APPOINT")&&<p>A current quote and confirmed licence are needed to appoint.</p>}
   {a.data_room_grant_id&&<p>Data room grant · {a.data_room_grant_id}</p>}
   {a.report_media_id&&<p>{a.report_signed?"Signed report":"Report"} · {a.report_media_id}</p>}
   {a.cancel_reason&&<p>{words(a.cancel_reason)}</p>}{a.rating&&<p>Rating · {a.rating}/5 {a.feedback}</p>}
   {a.findings.map(f=><div key={f.id}><strong>{words(f.category)} · {words(f.severity)}</strong><p>{f.summary}</p>
   {f.used_in_id?<p>{words(f.used_in_type??"Linked")} · {f.used_in_id}</p>:["REPORT_SUBMITTED","ACCEPTED"].includes(a.status)&&<Button variant="secondary" onClick={()=>{reset();link(f.id);}}>Link finding</Button>}</div>)}
   <div className="cluster"><Button variant="ghost" onClick={()=>send("advice-read",ref(a),false)}>Refresh appointment</Button>
   {allowed.map(v=><Button variant="secondary" key={v} onClick={()=>{reset();choose(v);}}>{words(v)}</Button>)}</div>
   {(action||finding)&&<form key={action+finding} className="stack advice-decision" onSubmit={submit} onChange={event=>{const box=event.currentTarget.querySelector<HTMLInputElement>('input[name="reviewed"]');if(box&&event.nativeEvent.target!==box)box.checked=false;}}>
    <h3>{finding?"Link finding":words(action)}</h3>
    {finding&&<><p>{a.findings.find(f=>f.id===finding)?.summary}</p><label className="field">Apply to<select name="target"><option value="maintenance_request">Maintenance request</option><option value="due_diligence_item">Due diligence item</option></select></label><Field required name="reference" label="Record reference on this property" pattern="[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}"/></>}
    {action==="APPOINT"&&<><label className="field">Fee collection<select name="fee" required defaultValue=""><option value="">Choose how to pay</option><option value="PLATFORM">Payment Service</option><option value="OFF_PLATFORM">Off platform</option></select></label><p>Appointing accepts the quoted fee. Payment requires separate authorisation.</p>{a.conflict_declared&&<label><input type="checkbox" required name="ack"/> I acknowledge the declared conflict</label>}</>}
    {action==="CANCEL"&&<label className="field">Cancellation reason<select name="reason" required defaultValue=""><option value="">Choose a reason</option>{options(["NO_LONGER_NEEDED","SCOPE_CHANGED","OTHER"])}</select></label>}
    {action==="GRANT_DATA_ROOM"&&<><p>Replace any existing access. Choose only the document categories this practitioner needs.</p><div className="cluster">{["TITLE","SURVEY","PLANNING","VALUATION","INSPECTION","TAX","LEGAL","FINANCIAL","OTHER"].map(c=><label key={c}><input type="checkbox" name="category" value={c}/> {words(c)}</label>)}</div><Field required name="days" label="Days of access" type="number" min={1} max={30}/></>}
    {action==="RATE"&&<Field name="rating" label="Rating out of five" type="number" min={1} max={5} required/>}
    {["DISPUTE_REPORT","RATE"].includes(action)&&<label className="field">{action==="RATE"?"Feedback (optional)":"Explain the dispute"}<textarea maxLength={2000} name="note" required={action==="DISPUTE_REPORT"}/></label>}
    <label><input type="checkbox" name="reviewed" required/> I have reviewed this action for {a.professional_label}</label>
    <div className="cluster"><Button type="submit">{action==="APPOINT"?"Confirm appointment":finding?"Confirm link":"Confirm "+words(action).toLowerCase()}</Button><Button variant="ghost" onClick={reset}>Go back</Button></div>
   </form>}
  </>}
  </fieldset>
 </section>;
}
