"use client";

import {useState,useRef,useEffect,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {BookOpenCheck,ChevronRight,ShieldCheck} from "lucide-react";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {ConstructionHistory,Entry,PassportData,PassportPage,PassportPlace} from "@/lib/passport-data";
import type {Delivered} from "@/lib/delivered-reports";
import {RegisteredRecords} from "./registered-records";
import {AgreementFile} from "./agreements";
import {ContactStepUp} from "./account-security";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";

const label=(p:PassportPlace)=>p.name||"Property · "+p.source_property_id.slice(-8);
const date=(v?:string|null)=>v?new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"}):"";
const tabs={overview:"Records",offers:"Report offers",grants:"Shared access","legal-reviews":"Legal reviews",cases:"Risk cases"};
type Tab=keyof typeof tabs;
type Target={workspaceId:string;propertyId:string;sourceId:string};
const audiences=["OWNER","BUYER","PUBLIC"];
type Task={type:"share"|"review"}|{type:"end";id:string;summary:string}|{type:"answer";id:string;version:number;appeal:boolean;summary:string}|{type:"decide";entry:Entry;decision:"ACCEPT"|"REJECT"|"REVOKE"};
const identifier="[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
export function Passports({workspace:w}:{workspace:Workspace}){
 const [pages,move]=useState<string[]>([]),[place,select]=useState<PassportPlace>();
 const after=pages.at(-1),workspaceId=w.id;
 const list=useQuery({queryKey:["passport-places",workspaceId,after],enabled:!place,gcTime:0,
   queryFn:({signal})=>call<PassportPage>("passport-places",{workspaceId,after},signal)});
 if(place?.property_id)return <Reader key={place.property_id} place={place} back={()=>select(undefined)}
   target={{workspaceId,propertyId:place.property_id,sourceId:place.source_property_id}}/>;
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">{w.name}</p><h2>Property passports</h2></div>
    <Button variant="secondary" disabled={list.isFetching} onClick={()=>list.refetch()}>Refresh properties</Button></div>
  <p>Check ownership records, review professional reports and control who can see the passport. A review does not guarantee legal title.</p>
  {list.isError?<Problem value={list.error}/>:!list.data?<p role="status">Finding properties…</p>:<>
   {!list.data.items.length&&<p>No properties with passport access on this page.</p>}
   {list.data.items.map(p=><div key={p.source_property_id} className="split customer-row">
     <div><h3><BookOpenCheck size={18} aria-hidden/> {label(p)}</h3><p className="caption muted">{p.source_property_id}</p></div>
     {p.property_id?<Button variant="secondary" aria-label={"Passport for "+label(p)} onClick={()=>select(p)}>View passport <ChevronRight size={16}/></Button>:
       <p>Register the verified property in your workspace first.</p>}
   </div>)}
   <div className="cluster">
    {after&&<Button variant="ghost" onClick={()=>move(pages.slice(0,-1))}>Previous properties</Button>}
    {list.data.next_cursor&&<Button variant="secondary" onClick={()=>move([...pages,list.data.next_cursor!])}>More properties</Button>}
   </div>
  </>}
 </section>;
}
function Reader({place,target,back}:{place:PassportPlace;target:Target;back:()=>void}){
 const [records,browse]=useState(false);
 const [tab,go]=useState<Tab>(place.property?"overview":"legal-reviews");
 const [task,edit]=useState<Task>(),[entry,open]=useState<Entry>(),[note,tell]=useState("");
 const q=useQuery({queryKey:["passport",target,tab],enabled:!records,gcTime:0,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<PassportData>("passport-read",{...target,tab},signal)});
 if(records)return <RegisteredRecords name={label(place)} target={target} back={()=>browse(false)}/>;
 if(task)return <Command target={target} task={task} title={label(place)} close={saved=>{
  edit(undefined);tell(saved?"Change recorded. Review the refreshed record.":"");if(saved)void q.refetch();
 }}/>;
 if(entry)return <Report target={target} entry={entry} close={()=>open(undefined)}/>;
 const data=q.isError||q.isFetching?undefined:q.data;
 const offer=(e:Entry)=><article key={e.id} className="customer-row stack">
   <h3>{e.title} · Revision {e.revision}</h3>
   <p>{e.issuer} · {words(e.kind)} · {words(e.state)} · {words(e.standing)}</p>
   <p>{e.public_summary}</p>
   <small>{words(e.visibility)} visibility {e.valid_until&&" · Valid until "+date(e.valid_until)}</small>
   <div className="cluster">
    {e.state==="ACCEPTED"&&<Button variant="secondary" onClick={()=>open(e)}>Read signed report</Button>}
    {data?.write&&e.state==="PROPOSED"&&<>
      {["CURRENT","BLOCKING","INCONCLUSIVE"].includes(e.standing)&&<Button onClick={()=>edit({type:"decide",entry:e,decision:"ACCEPT"})}>Review acceptance</Button>}
      <Button variant="secondary" onClick={()=>edit({type:"decide",entry:e,decision:"REJECT"})}>Reject offer</Button>
    </>}
    {data?.write&&e.state==="ACCEPTED"&&<Button variant="ghost" onClick={()=>edit({type:"decide",entry:e,decision:"REVOKE"})}>Revoke acceptance</Button>}
   </div>
 </article>;
 return <section className="panel stack customer">
   <div className="split"><Button variant="ghost" onClick={back}>All passports</Button>
    <Button variant="secondary" disabled={q.isFetching} onClick={()=>q.refetch()}>Refresh passport</Button></div>
   <div><h2>{label(place)}</h2><p className="caption muted">Workspace reference · {target.propertyId}</p></div>
   <div className="cluster">{(Object.keys(tabs) as Tab[]).filter(t=>t==="legal-reviews"||t==="cases"?place.content:place.property)
    .map(t=><Button key={t} aria-pressed={t===tab} variant={t===tab?"primary":"ghost"} onClick={()=>{go(t);tell("");}}>{tabs[t]}</Button>)}</div>
   {place.property&&place.origin==="OWNER"&&<div><Button variant="secondary" onClick={()=>browse(true)}>Registered property records</Button></div>}
   {note&&<p role="status">{note}</p>}
   <Problem value={q.error}/>
   {q.isFetching&&<p role="status">Checking current access…</p>}
   {data?.tab==="overview"&&<>
    <div className="customer-row stack">
     <h3><ShieldCheck size={18} aria-hidden/> {data.view.sections.ownership_verified?"Ownership evidence verified":"Current ownership verification unavailable"}</h3>
     <p>{data.view.notice}</p>
     {data.view.synced_at&&<small>Professional records synced {date(data.view.synced_at)}</small>}
     <p>Completed maintenance · {data.view.sections.completed_maintenance}</p>
    </div>
    {data.view.legal_review&&<article><h3>Current legal review · {words(data.view.legal_review.intended_use)}</h3>
     <p>Valid until {date(data.view.legal_review.valid_until)} · {data.view.legal_review.limitations}</p><p>{data.view.legal_review.notice}</p></article>}
    {Object.entries(data.view.sections).map(([name,lines])=>Array.isArray(lines)&&lines.length>0&&<details key={name}>
     <summary>{words(name)} · {lines.length} shown</summary>
     <ul className="section-list">{lines.map(line=><li key={line.id}>
      {Object.entries(line).map(([k,v])=>v&&!Array.isArray(v)?<p key={k}><strong>{words(k)}</strong> · {k.endsWith("_at")?date(String(v)):String(v)}</p>:null)}
      {name==="construction"&&<Construction line={line} target={target} mayDownload={data.mayDownload}/>}
     </li>)}</ul></details>)}
    <h3>Professional records</h3>
    {!data.view.components.length&&<p>No professional records have been synced.</p>}
    {data.view.components.map(offer)}
   </>}
   {data&&data.tab!=="overview"&&!data.items.length&&<p>No {tabs[data.tab].toLowerCase()} to display.</p>}
   {data?.tab==="offers"&&data.items.map(offer)}
   {data?.tab==="grants"&&<>
    {data.write&&<div><Button onClick={()=>edit({type:"share"})}>Share passport</Button></div>}
    {data.items.map(g=><article key={g.id} className="stack customer-row">
     <h3>{g.purpose}</h3><p>{g.grantee_domain} · {g.grantee_id}</p>
     <p>{g.ended_at?words(g.end_reason)+" · "+date(g.ended_at):"Expires · "+date(g.expires_at)}</p>
     {!g.ended_at&&Date.parse(g.expires_at)>q.dataUpdatedAt&&data.write&&<Button variant="secondary" onClick={()=>edit({type:"end",id:g.id,summary:g.grantee_domain+" · "+g.grantee_id+" · "+g.purpose})}>End access</Button>}
    </article>)}
   </>}
   {data?.tab==="legal-reviews"&&<>
    {data.write&&<div><Button onClick={()=>edit({type:"review"})}>Request or update review</Button></div>}
    {data.items.map(r=><article key={r.id} className="customer-row stack">
     <h3>{words(r.intended_use)} · {words(r.state)}</h3><small>{date(r.created_at)} {r.valid_until&&" · Valid until "+date(r.valid_until)}</small>
     <p>{r.note}</p><p>{r.reason}</p><p>{r.limitations}</p>
     {r.signals?.map((s,i)=><p key={i}>{words(s.code)}</p>)}
     {r.checks?.map((c,i)=><p key={i}>{words(c.code)} · {words(c.outcome)} · {words(c.method)}</p>)}
     <details><summary>Evidence references</summary>{r.evidence.map(id=><p key={id}>{id}</p>)}</details>
    </article>)}
   </>}
   {data?.tab==="cases"&&data.items.map(r=><article key={r.id} className="customer-row stack">
     <h3>{words(r.category)} · {words(r.state)}</h3>{r.held&&<strong>On hold</strong>}<p>{r.notice}</p>{r.answer&&<p>Your response · {r.answer}</p>}
     {data.write&&(r.can_appeal||r.can_answer)&&<Button onClick={()=>edit({type:"answer",id:r.id,summary:r.notice,appeal:r.can_appeal,version:r.version})}>{r.can_appeal?"Appeal decision":"Answer case"}</Button>}
   </article>)}
   {data&&data.tab!=="overview"&&data.items.length===(["cases","legal-reviews"].includes(data.tab)?50:200)&&<p>Only recent records are available here.</p>}
 </section>;
}
function Report({target,entry,close}:{target:Target;entry:Entry;close:()=>void}){
 const q=useQuery({queryKey:["passport-report",target,entry.id,entry.version],gcTime:0,retry:false,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<Delivered>("passport-report",{...target,componentId:entry.id,reportId:entry.report_id,digest:entry.manifest_digest},signal)});
 const r=q.data,b=r?.content.body;
 return <section className="panel stack customer"><Button variant="ghost" onClick={close}>Back to passport</Button>
  <Problem value={q.error}/>{q.isFetching&&<p role="status">Checking signatures…</p>}
  {r&&(!r.intact?<p role="alert">Report integrity could not be confirmed.</p>:<>
    <h2>{r.content.title}</h2><strong>{r.integrity?.current&&r.state==="SIGNED"?"Current signed report":"Historical report · Check its standing before relying on it"}</strong>
    <p>{r.content.outcome} · {date(r.signed_at)}</p><p>{b?.plain_summary||b?.summary}</p>
    <p>{b?.methodology}</p>{b?.findings?.map((f,i)=><article key={i}><h3>{f.title} · {f.severity}</h3><p>{f.detail}</p><p>{f.recommendation}</p></article>)}
    <p>{b?.conclusion}</p><p>{b?.limitations}</p><p>{b?.reliance}</p>
    {r.signatures?.map(s=><p key={s.id}>{words(s.discipline)} · {date(s.created_at)}</p>)}
  </>)}</section>;
}

function Command({target,title,task:t,close}:{target:Target;title:string;task:Task;close:(done:boolean)=>void}){
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const intent=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 const [files,attach]=useState<string[]>([]),[pendingFile,pick]=useState(false);
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const heading=t.type==="share"?"Share passport":t.type==="end"?"End access":t.type==="review"?"Request legal review":t.type==="answer"?(t.appeal?"Appeal decision":"Answer case"):t.type==="decide"?words(t.decision)+" report":"";
 async function submit(event:FormEvent<HTMLFormElement>){
  event.preventDefault();
  if(pending.current||step)return;
  const form=new FormData(event.currentTarget);
  const read=(k:string)=>String(form.get(k)??"").trim();
  const evidence=[...files,...read("files").split(/[,\s]+/).filter(Boolean)];
  if(evidence.length>20||new Set(evidence).size!==evidence.length||evidence.some(id=>!new RegExp("^"+identifier+"$").test(id))){
   tell("Enter up to 20 different document references from this property.");return;
  }
  const expires=t.type==="share"?new Date(read("expiry")).getTime():0;
  if(t.type==="share"&&(!Number.isFinite(expires)||expires<=Date.now()||expires>Date.now()+90*86400000)){
    tell("Choose a future time within 90 days.");return;
  }
  const payload=t.type==="share"?{grantee_domain:read("domain"),grantee_id:read("recipient"),purpose:read("purpose"),expires_at:new Date(expires).toISOString()}:
    t.type==="end"?{grantId:t.id}:t.type==="answer"?{caseId:t.id,version:t.version,answer:read("answer"),evidence}:
    t.type==="decide"?{componentId:t.entry.id,version:t.entry.version,decision:t.decision,reason:read("reason"),visibility:read("visibility")||undefined}:
    {intended_use:read("use"),note:read("note"),evidence};
  const key=JSON.stringify(payload);
  if(intent.current.key!==key)intent.current={key,id:v7()};
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");
  try{
    await call("passport-"+t.type,{...target,...payload,intent:intent.current.id},ctrl.signal);
    if(!ctrl.signal.aborted)close(true);
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{pending.current=null;if(!ctrl.signal.aborted)work(false);}
 }
 return <section className="panel stack customer">
  <p className="caption muted">{title} · {target.sourceId}</p><h2>{heading}</h2>
  {"summary" in t&&<p>{t.summary}</p>}
  {t.type==="end"&&<p>This ends access immediately.</p>}
  <form className="stack" onSubmit={submit}>
   {t.type==="share"&&<>
    <p>The recipient can view the buyer passport and reports made available to buyers until this access ends. Verify the service and recipient first.</p>
    <label className="field">Recipient service<select name="domain"><option value="marketplace">Marketplace</option><option value="professional-services">Professional services</option><option value="property-manager">Property manager</option></select></label>
    <Field name="recipient" label="Recipient account reference" required pattern={identifier} autoComplete="off"/>
    <Field name="purpose" label="Purpose of access" required minLength={5} maxLength={300}/>
    <Field name="expiry" label="Access ends (local time, within 90 days)" required type="datetime-local"/>
   </>}
   {t.type==="review"&&<>
    <p>Request a new review or reply with the additional evidence requested. A review does not certify ownership.</p>
    <label className="field">Intended use<select name="use">{["RENT","SALE","SHORT_LET","LEASE","OFF_PLAN"].map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
    <Field name="note" label="Note for reviewer" maxLength={2000}/>
   </>}
   {t.type==="answer"&&<label className="field">Your response<textarea required name="answer" minLength={10} maxLength={2000}/></label>}
   {(t.type==="review"||t.type==="answer")&&<>
    <h3>Supporting documents</h3>
    <p>Attach up to 20 PDF, JPEG or PNG files. Only documents with a clean scan can be used.</p>
    {files.map((id,i)=><div className="split" key={id}><span>Document {i+1} · Ready · {id.slice(-8)}</span>
      <Button variant="ghost" disabled={busy} onClick={()=>attach(files.filter(v=>v!==id))}>Remove document {i+1}</Button></div>)}
    {pendingFile?<><AgreementFile kind="PASSPORT_EVIDENCE" workspaceId={target.workspaceId} passport={{propertyId:target.propertyId,sourceId:target.sourceId}}
       label="Passport document" onFile={id=>{if(id){attach(current=>[...new Set([...current,id])]);pick(false);}}}/>
       <Button variant="ghost" onClick={()=>pick(false)}>Discard pending upload</Button></>:
       files.length<20&&<Button variant="secondary" disabled={busy} onClick={()=>pick(true)}>Attach document</Button>}
    <Field name="files" label="Evidence references (up to 20, separated by commas)" required={t.type==="review"&&!files.length} autoComplete="off"/>
   </>}
   {t.type==="decide"&&<>
     <h3>{t.entry.title} · {words(t.entry.standing)}</h3>
     {t.decision==="ACCEPT"&&<>
      <p>Acceptance can replace an earlier revision. Public visibility includes the report summary. Buyer visibility allows people with access to open this report.</p>
      <label className="field">Visibility<select name="visibility">{audiences.slice(0,audiences.indexOf(t.entry.visibility)+1).map(a=><option key={a} value={a}>{words(a)}</option>)}</select></label>
     </>}
     <Field name="reason" label="Reason for decision" minLength={5} maxLength={1000} required/>
   </>}
   <label><input type="checkbox" required/> I have checked the property and confirm this action.</label>
   <Problem value={error}/>{note&&<p role="status">{note}</p>}
   <div className="cluster"><Button type="submit" disabled={busy||step||pendingFile}>Confirm {heading.toLowerCase()}</Button>
    <Button variant="ghost" disabled={busy} onClick={()=>close(false)}>Cancel</Button></div>
  </form>
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);
    try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}
    finally{work(false);}
  }}/>}
 </section>;
}

function Construction({line,target,mayDownload}:{line:ConstructionHistory;target:Target;mayDownload:boolean}){
 return <div className="stack">
  {!!line.units?.length&&<details><summary>Built units · {line.units.length}</summary>
   {line.units.map(u=><div key={u.code} className="customer-row"><strong>{u.code} · {u.name}</strong>
    <p>{[words(u.kind),u.floor!=null&&"Floor "+u.floor,u.bedrooms!=null&&u.bedrooms+" bedrooms",u.area_sqm!=null&&u.area_sqm+" m²"].filter(Boolean).join(" · ")}</p>
    {u.record_id&&<p>Record · {u.record_id}</p>}</div>)}</details>}
  {line.warranties?.map((v,i)=><details key={i}><summary>Workmanship warranty · {v.warranty_id??i+1}</summary>
   <p>{v.terms}</p><p>{v.starts_at&&"From "+date(v.starts_at)} {v.ends_at&&"Until "+date(v.ends_at)}</p></details>)}
  {line.papers?.map(f=><div className="customer-row stack" key={f.id}>
    <strong>{f.title}</strong><p>{words(f.kind)} · {words(f.standing)} · {date(f.given_at)}</p>
    {mayDownload?<BuildingPaper title={f.title} target={target} projectId={line.id} fileId={f.id}/>:<p>Property management read access is required to open this document.</p>}
  </div>)}
 </div>;
}

function BuildingPaper({title,target,projectId,fileId}:{title:string;target:Target;projectId:string;fileId:string}){
 const link=useQuery({queryKey:["construction-paper",target,projectId,fileId],enabled:false,retry:false,gcTime:0,
  queryFn:({signal})=>call<{url:string;expires_at:string}>("passport-construction",{...target,projectId,fileId},signal)});
 const [expired,expire]=useState(false);
 const data=link.isFetching||link.isError?undefined:link.data;
 return <>
  <Button variant="secondary" disabled={link.isFetching} onClick={()=>{expire(false);void link.refetch();}}>{link.isFetching?"Checking access…":"Request access link for "+title}</Button>
  {link.isError&&<Problem value={link.error}/>}
  {expired?<p role="status">This link expired. Request a new one.</p>:data&&<a href={data.url} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer"
   onClick={e=>{if(Date.parse(data.expires_at)<=Date.now()){e.preventDefault();expire(true);}}}>Open {title} · Expires {date(data.expires_at)}</a>}
 </>;
}
