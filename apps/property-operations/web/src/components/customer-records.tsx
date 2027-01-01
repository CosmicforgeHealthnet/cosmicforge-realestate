"use client";

import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {KeyRound,Files,Handshake,Landmark} from "lucide-react";
import {ApiProblem,call} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {AccessPass,Financing,Remedy,SharedFile} from "@/lib/customer-records";
import {Button,Field,Problem} from "./ui";
import {AgreementFile} from "./agreements";
import {words} from "./dashboard";
import {money} from "./listing-market";
import {ContactStepUp} from "./account-security";

const tabs=[["passes","Access passes",KeyRound],["files","Shared files",Files],["remedies","Remedies",Handshake],["financing","Financing",Landmark]] as const;
type Tab=typeof tabs[number][0];
type Props={workspace:Workspace;propertyId:string;title:string;back:()=>void};
type Row=AccessPass|Remedy|SharedFile|Financing;
const when=(d:string)=>new Date(d).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const live=(r:AccessPass)=>["VALID","NOT_YET"].includes(r.state);
function actions(r:AccessPass){
 return [...(live(r)?["HANDED_OVER","MANUAL_ACCESS","COMPROMISED",...(!r.device_failed_at?["DEVICE_FAILED"]:[]),"REVOKE"]:[]),
  ...(["KEY","CARD"].includes(r.method)&&(live(r)||r.reset_due)?["RETURNED"]:[]),
  ...(r.device_failed_at?["DEVICE_WORKS"]:[]),...(r.reset_due&&!live(r)?["RESET_DONE"]:[])];
}
function History({items}:{items:AccessPass["history"]}){
 return items?.length?<details><summary>History</summary><ol>{items.map((e,i)=><li className="customer-row" key={i}>
  <strong>{words(e.action)}</strong> · {words(e.by)} · {when(e.at)}<p>{e.note}</p></li>)}</ol></details>:null;
}
function Choice({name,label,values,onChange}:{name:string;label:string;values:string[];onChange?:(value:string)=>void}){
 return <label className="field">{label}<select name={name} defaultValue="" required onChange={e=>onChange?.(e.target.value)}>
  <option disabled value="">Choose</option>{values.map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>;
}
export function CustomerRecords({workspace:w,propertyId,title,back}:Props){
 const [tab,select]=useState<Tab>("passes"),[passId,open]=useState(""),[method,choose]=useState(""),[task,edit]=useState(""),[mediaId,file]=useState<string>();
 const [busy,working]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const attempt=useRef(""),active=useRef<AbortController|null>(null);
 useEffect(()=>()=>active.current?.abort(),[]);
 const scope={workspaceId:w.id,propertyId},biz=w.kind==="BUSINESS";
 const list=useQuery({queryKey:["holder",w.id,propertyId,tab,passId],gcTime:0,retry:false,refetchOnWindowFocus:false,
  queryFn:async({signal})=>passId?call<{items:AccessPass[];write:boolean}>("holder-pass",{...scope,passId},signal):
   call<{items:Row[];write:boolean}>("holder-"+tab,scope,signal)});
 const data=list.isError?undefined:list.data;
 const proof=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 function clear(){tell("");fail(undefined);choose("");edit("");file(undefined);attempt.current="";}
 function go(t:Tab,id=""){clear();select(t);open(id);}
 async function send(action:string,params:object){
  if(active.current)return;
  const ctrl=new AbortController();active.current=ctrl;working(true);fail(undefined);tell("");
  attempt.current||=v7();
  try{
   const result=await call<AccessPass|Remedy|SharedFile>("holder-"+action,{...scope,...params,intent:attempt.current},ctrl.signal);
   if(ctrl.signal.aborted)return;
   clear();
   if(action==="issue")open(result.id);
   else await list.refetch();
   if(!ctrl.signal.aborted)tell("state" in result?"Recorded · "+words(result.state):result.withdrawn_at?"File access withdrawn.":"File shared until "+when(result.expires_at));
  }catch(e){if(!ctrl.signal.aborted){
   if(e instanceof ApiProblem&&[401,403,404].includes(e.status)&&e.code!=="STEP_UP_REQUIRED"){go(tab);void list.refetch();}
   fail(e);
  }}finally{active.current=null;if(!ctrl.signal.aborted)working(false);}
 }
 function form(key:string,label:string,fields:React.ReactNode,submit:(read:(n:string)=>string)=>void){
  return task!==key?<Button variant="secondary" disabled={busy||!!task} onClick={()=>{clear();edit(key);}}>{label}</Button>:
   <form className="stack customer-row" autoComplete="off" onChange={()=>{attempt.current="";}} onSubmit={(e:FormEvent<HTMLFormElement>)=>{
    e.preventDefault();const f=new FormData(e.currentTarget);submit(k=>String(f.get(k)??"").trim());
   }}>
    <h3>{label}</h3>
    <fieldset className="stack" disabled={busy}>{fields}
     <label className="check-label"><input type="checkbox" required/>I confirm this action for {title} in {w.name}.</label>
     <div className="cluster"><Button type="submit" disabled={proof||list.isFetching||key==="share"&&!mediaId}>Confirm {label.toLowerCase()}</Button>
      <Button variant="ghost" onClick={clear}>Cancel</Button></div></fieldset>
   </form>;
 }
 const recordFields=(values:string[])=><><Choice label="Customer record" name="kind" values={values}/><Field label="Record reference" name="record_id" pattern="[0-9a-fA-F-]{36}" required/>
  <p className="caption muted">Use the reference from the selected property’s record. Check the recipient before continuing.</p></>;
 return <section className="panel stack customer" style={{overflowWrap:"anywhere"}}>
  <div className="split"><div><p className="caption muted">{w.name}</p><h2>{title}</h2></div>
    <Button variant="ghost" onClick={back} disabled={busy}>Change property</Button></div>
  <div className="cluster">{tabs.map(([t,label,Icon])=><Button key={t} variant={t===tab?"primary":"secondary"} disabled={busy} aria-pressed={t===tab} onClick={()=>go(t)}><Icon size={16}/>{label}</Button>)}</div>
  <div className="cluster">{passId&&<Button variant="ghost" onClick={()=>go("passes")} disabled={busy}>All passes</Button>}
   <Button variant="secondary" disabled={busy||list.isFetching} onClick={()=>{clear();void list.refetch();}}>Refresh records</Button></div>
  {tab==="financing"&&<p>Customers decide whether to share a financing condition. This status gives no assurance of payment.</p>}
  {data?.write&&tab==="passes"&&!passId&&form("issue","Issue access pass",<>
   {recordFields(biz?["viewing","tenancy"]:["viewing","tenancy","shortlet"])}
   <Choice label="Purpose" name="purpose" values={["VIEWING","CHECK_IN","OCCUPANCY","MAINTENANCE","MOVE_IN","MOVE_OUT"]}/>
   <Choice label="Entry method" name="method" values={["KEY","CARD","IN_PERSON","CODE","LOCKBOX","DIGITAL_KEY"]} onChange={choose}/>
   <Field name="device" label="Entrance or device" maxLength={200}/>
   {["CODE","LOCKBOX"].includes(method)&&<Field label="Private entry code" name="code" autoComplete="off" required maxLength={64} style={{WebkitTextSecurity:"disc"} as React.CSSProperties}/>}
   <Field name="manual_fallback" label="Fallback instructions" required={["CODE","LOCKBOX","DIGITAL_KEY"].includes(method)} minLength={5} maxLength={1000}/>
   <p>Use local time. Visits, maintenance and moves last up to 24 hours. Never put a code in the instructions. Configure the lock separately.</p>
   <Field type="datetime-local" name="starts_at" label="Access starts" required/><Field type="datetime-local" name="ends_at" label="Access ends" required/>
   <label className="check-label"><input type="checkbox" name="one_time"/>Single use</label>
  </>,v=>send("issue",{request:{kind:v("kind"),record_id:v("record_id"),purpose:v("purpose"),method:v("method"),device:v("device"),code:v("code"),
   manual_fallback:v("manual_fallback"),one_time:!!v("one_time"),starts_at:new Date(v("starts_at")).toISOString(),ends_at:new Date(v("ends_at")).toISOString()}}))}
  {data?.write&&tab==="files"&&form("share","Share document",<>
   {recordFields(biz?["tenancy","sale_transaction","land_transaction","development_allocation"]:["sale","tenancy","shortlet"])}
   <Choice label="Category" name="category" values={["TITLE","SURVEY","PLANNING","VALUATION","INSPECTION","TAX","LEGAL","FINANCIAL","SPECIFICATION","PROGRESS","OTHER"]}/>
   <Field label="Document title" name="title" minLength={3} maxLength={200} required/>
   <Field label="Access expires (local time)" name="expires_at" type="datetime-local" required/>
   <p>Choose an expiry within a year. A customer can keep a downloaded copy.</p>
   <AgreementFile workspaceId={w.id} deal={{propertyId}} kind="SALE_EVIDENCE" label="Customer document" onFile={id=>{attempt.current="";file(id);}}/>
  </>,v=>send("share",{request:{kind:v("kind"),record_id:v("record_id"),media_id:mediaId,category:v("category"),title:v("title"),expires_at:new Date(v("expires_at")).toISOString()}}))}
  {note&&<p role="status">{note}</p>}
  {list.isError?<Problem value={list.error}/>:list.isFetching?<p role="status">Checking records…</p>:data&&<>
   {!data.items.length?<p>No {tabs.find(t=>t[0]===tab)?.[1].toLowerCase()} records available for this property.</p>:!passId&&<p className="caption muted">Up to 200 recent records</p>}
   {data.items.map(r=>{
    if("request_id" in r)return <article key={r.request_id} className="customer-row stack"><h3>{words(r.kind)} · {words(r.status)}</h3>
     <p>Record · {r.record_id}<br/>Request · {r.request_id}</p><p>Updated {when(r.updated_at)}</p></article>;
    if("deal" in r)return <article key={r.id} className="customer-row stack">
     <h3>{r.title} · {words(r.category)}</h3><p>{words(r.deal.kind)} · {r.deal.record_id}</p>
     <p>{r.withdrawn_at?"Withdrawn "+when(r.withdrawn_at):"Access ends "+when(r.expires_at)}</p>
     <p>Reads · {r.reads}{r.last_read_at&&" · Last opened "+when(r.last_read_at)}</p>
     {data.write&&!r.withdrawn_at&&form(r.id,"Withdraw access",<p>Block future downloads of {r.title}. The customer may have saved earlier copies.</p>,()=>send("withdraw",{fileId:r.id}))}
    </article>;
    if("wanted" in r)return <article key={r.id} className="customer-row stack">
     <h3>{r.title} · {words(r.state)}</h3><p>{words(r.kind)} · {r.record_id}</p>
     <p>{words(r.reason)} · Requested {words(r.wanted)}<br/>Respond by {when(r.answer_by)}</p>
     <blockquote>{r.statement}</blockquote>
     <details><summary>Recorded facts</summary><p>{r.facts_support_it?"The recorded facts support the request.":"The recorded facts do not establish this reason. You can still offer a remedy."}</p>
      <pre style={{whiteSpace:"pre-wrap"}}>{JSON.stringify(r.facts,null,2)}</pre></details>
     {r.answer&&<p>{r.answer}</p>}{r.amount_minor&&r.currency&&<strong>{money(r.currency,r.amount_minor)}</strong>}
     {r.due_on&&<p>Due {r.due_on.slice(0,10)}</p>}{r.reference&&<p>Reference · {r.reference}</p>}
     <History items={r.history}/>
     {data.write&&(["ASKED","OFFERED"].includes(r.state)?["OFFER","REFUSE"]:r.state==="ACCEPTED"?["DONE"]:[]).map(action=>
      <div key={action}>{form(r.id+action,action==="DONE"?"Record completion":action==="OFFER"?"Offer remedy":"Refuse request",<>
       {action==="OFFER"&&<>
        <p>For a monetary remedy, specify an amount and currency or a due date. This offer moves no funds.</p>
        <Field type="number" label="Amount in minor units (kobo for NGN)" name="amount" min={1} step={1} max={Number.MAX_SAFE_INTEGER}/>
        <Field label="Currency" name="currency" defaultValue={r.currency??"NGN"} pattern="[A-Z]{3}" required/>
        <Field label="Due date" name="due" type="date" min={new Date().toISOString().slice(0,10)}/>
       </>}
       {action==="DONE"&&<Field name="ref" label="Refund or evidence reference" minLength={3} maxLength={200} required/>}
       <Field label="Explanation" name="note" minLength={action==="DONE"?0:10} maxLength={2000} required={action!=="DONE"}/>
      </>,v=>send("answer",{remedyId:r.id,step:{action,version:r.version,note:v("note"),reference:v("ref")||undefined,
        amount_minor:v("amount")?Number(v("amount")):undefined,currency:v("amount")?v("currency"):undefined,due_on:v("due")||undefined}}))}</div>)}
    </article>;
    return <article key={r.id} className="customer-row stack">
     <h3>{words(r.purpose)} · {words(r.state)}</h3><p>{r.title} · {words(r.kind)} · {r.record_id}</p>
     <p>{when(r.starts_at)} – {when(r.ends_at)}</p><p>{words(r.method)} · {r.one_time?"Single use":"Multiple entry"} {r.device}</p>
     {r.reset_due&&<strong>Reset the lock or collect the key, then record completion.</strong>}
     {r.device_failed_at&&<p>Device failed {when(r.device_failed_at)}</p>}
     {passId?<><p>Pass · {r.id}</p>{r.manual_fallback&&<p>Fallback · {r.manual_fallback}</p>}<History items={r.history}/>
      {data.write&&actions(r).length>0&&form("step","Update pass",<>
       <Choice name="action" label="Action" values={actions(r)} onChange={choose}/>
       {method==="REVOKE"&&<p>Arrange replacement access first for residents and guests. Update the physical lock separately.</p>}
       <Field name="note" label="Reason or note" maxLength={1000} required={method==="REVOKE"} minLength={method==="REVOKE"?5:0}/>
      </>,v=>send("step",{passId,step:{action:v("action"),note:v("note"),version:r.version}}))}
     </>:<Button variant="secondary" disabled={busy} onClick={()=>go("passes",r.id)}>Review pass · {r.id.slice(-8)}</Button>}
    </article>;
   })}
  </>}
  {busy&&<p role="status">Checking your request…</p>}
  {proof?<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    working(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check your choices before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{working(false);}
  }}/>:<Problem value={error}/>}
 </section>;
}
