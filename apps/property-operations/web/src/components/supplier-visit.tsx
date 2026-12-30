"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {SupplyOrder} from "@/lib/supply-data";
import type {Visit,Feedback,Photo} from "@/lib/supplier-visit";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {useSupplyTime} from "./use-supply-time";
import {words} from "./dashboard";

const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const labels={AUTHORIZE:"Issue entry code",REVOKE:"Revoke entry",NO_SHOW:"Report no-show",ACCEPT:"Accept work",REWORK:"Request rework",REVIEW:"Review artisan",COMPLAINT:"Submit complaint",APPEAL:"Appeal decision"};
const topics=["QUALITY","DELIVERY","PAYMENT","WARRANTY","FRAUD","REVIEW","PRIVACY","CONTRACT","UNSAFE_WORK","WORKMANSHIP","ABUSE","COUNTERFEIT"];
const scores=["quality","cost_accuracy","punctuality","communication","safety","warranty","response","cleanliness","workmanship"];
const contacts=["FRONT_DESK","SITE_OFFICE","SECURITY_POST","DUTY_MANAGER"];
type Task=keyof typeof labels;
type Reference={workspaceId:string;sourceId:string;reference:string;booking:string};
export function SupplierVisit({context,order,canApprove,back}:{context:Reference;order:SupplyOrder;canApprove:boolean;back:()=>void}){
 const [visit,show]=useState<Visit>(),[history,report]=useState<Feedback>(),[photo,display]=useState<Photo>(),[code,reveal]=useState<string>();
 const [task,edit]=useState<Task>(),[parent,appeal]=useState<string>(),[error,fail]=useState<unknown>(),[note,tell]=useState(""),[busy,work]=useState(false);
 const pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""}),secret=useRef("");
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 useEffect(()=>()=>pending.current?.abort(),[]);
 useEffect(()=>{
  const hide=()=>{if(document.hidden){display(undefined);reveal(undefined);}};
  document.addEventListener("visibilitychange",hide);
  return ()=>document.removeEventListener("visibilitychange",hide);
 },[]);
 useEffect(()=>{
  if(!photo&&!code)return;
  const timer=setTimeout(()=>{display(undefined);reveal(undefined);},photo?Math.min(300000,Math.max(0,Date.parse(photo.expires_at)-Date.now())):60000);
  return ()=>clearTimeout(timer);
 },[photo,code]);
 function choose(next?:Task,id?:string){
  fail(undefined);tell("");edit(next);appeal(id);reveal(undefined);display(undefined);secret.current="";intent.current={key:"",id:""};
 }
 async function run(action:"visit"|"feedback"|"submit"|"decide"|"evidence",data?:object){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const key=JSON.stringify({action,...data,...(task==="AUTHORIZE"&&{code:undefined})});
  if(data&&key!==intent.current.key)intent.current={key,id:v7()};
  fail(undefined);tell("");work(true);display(undefined);reveal(undefined);
  try{
   const r=await call<Visit|Feedback|Photo|{state:string;version:number}>("supplier-"+action,{...context,data,intent:data?intent.current.id:undefined},ctrl.signal);
   if(ctrl.signal.aborted)return;
   const access=secret.current;
   choose();intent.current={key:"",id:""};
   if("url" in r){if(!document.hidden)display(r);}
   else if("items" in r){report(r);if(action==="submit")tell("Submission received. Refresh feedback to see all decisions.");}
   else if("starts_at" in r){show(r);report(undefined);}
   else{
    show(undefined);report(undefined);
    if(task==="AUTHORIZE"&&!document.hidden)reveal(access);
    tell(words(r.state)+" · Decision recorded. Refresh to check the latest visit.");
   }
  }catch(e){if(!ctrl.signal.aborted){
   fail(e);
   if(e instanceof ApiProblem&&(e.status===403||e.status===404||e.status===409)){show(undefined);report(undefined);edit(undefined);secret.current="";}
   if(action==="decide"&&task==="AUTHORIZE"&&!(e instanceof ApiProblem&&e.code==="STEP_UP_REQUIRED"))tell("Entry status uncertain. Check the visit and revoke any existing code before issuing another.");
  }}finally{pending.current=null;work(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!visit||!task||busy||step)return;
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)||"").trim();
  const detail=v("detail")||undefined,version=visit.version,report_digest=visit.report_digest;
  if(task==="AUTHORIZE"){
   const entry_directions=v("directions")||undefined,contact_role=v("contact")||undefined;
   if(!!entry_directions!==!!contact_role)return tell("Provide both directions and the contact role or leave both empty.");
   if(!secret.current)secret.current=Array.from(crypto.getRandomValues(new Uint8Array(8)),n=>n.toString(16).padStart(2,"0")).join("");
   return run("decide",{action:task,version,code:secret.current,entry_directions,contact_role});
  }
  if(["REVIEW","COMPLAINT","APPEAL"].includes(task)){
   const dimensions=task==="REVIEW"?Object.fromEntries(scores.filter(k=>v(k)).map(k=>[k,Number(v(k))])):undefined;
   return run("submit",{kind:task,version,report_digest,detail,independent:task==="REVIEW"?true:undefined,dimensions,reason:v("reason")||undefined,parent_id:parent});
  }
  run("decide",{action:task,version,detail,report_digest:task==="ACCEPT"||task==="REWORK"?report_digest:undefined});
 }
 const button=(key:Task,id?:string)=><Button disabled={busy} variant="secondary" onClick={()=>choose(key,id)}>{labels[key]}</Button>;
 const now=useSupplyTime();
 const expired=visit&&Date.parse(visit.ends_at)<=now;
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">Artisan appointment</p><h2>{order.terms.scope}</h2></div>
  <Button variant="ghost" disabled={busy} onClick={back}>Back to order</Button></div>
  <p>Booking · {context.booking}</p>
  <Button disabled={busy} onClick={()=>run("visit")}>Refresh visit</Button>
  {busy&&<p role="status">Checking this booking…</p>}<Problem value={error}/>{note&&<p role="status">{note}</p>}
  {code&&<div className="customer-row stack"><h3>One-time entry code</h3><code>{code}</code>
   <p>Give this to the assigned artisan only. It disappears here after one minute and expires within ten minutes or at the end of the visit.</p>
   <Button variant="secondary" onClick={()=>reveal(undefined)}>Hide code</Button></div>}
  {visit&&<>
   <h3>{words(visit.state)}</h3><p>{when(visit.starts_at)} – {when(visit.ends_at)}</p>
   {visit.delay&&<p>{words(visit.delay.reason)} · Expected {when(visit.delay.estimated_arrival)}</p>}
   {visit.report_detail&&<article className="customer-row stack"><h3>Work report</h3><p>{visit.report_detail}</p></article>}
   {visit.report_digest&&<div className="cluster">{(["BEFORE","AFTER"] as const).map(phase=>Array.from({length:phase==="BEFORE"?visit.before_count:visit.after_count},(_,index)=>
    <Button key={phase+index} variant="secondary" disabled={busy} onClick={()=>run("evidence",{phase,index,report_digest:visit.report_digest})}>{words(phase)} photo {index+1}</Button>))}</div>}
   {photo&&<a href={photo.url} rel="noreferrer noopener" referrerPolicy="no-referrer" target="_blank" onClick={e=>{if(Date.parse(photo.expires_at)<=Date.now()){e.preventDefault();display(undefined);}}}>Open private photo before {when(photo.expires_at)}</a>}
   {!task&&<div className="cluster">
   {visit.state==="SCHEDULED"&&(expired?button("NO_SHOW"):<>{button("AUTHORIZE")}{button("REVOKE")}</>)}
   {visit.state==="SUBMITTED"&&visit.report_digest&&(canApprove?<>{button("ACCEPT")}{button("REWORK")}</>:<p>Work decisions require maintenance approval permission.</p>)}
   <Button variant="secondary" disabled={busy} onClick={()=>run("feedback")}>Check feedback</Button>
   {visit.state==="COMPLETED"&&visit.report_digest&&button("REVIEW")}{button("COMPLAINT")}
   </div>}
   {history&&<article className="customer-row stack"><h3>Feedback and complaints</h3>
   {!history.items.length&&<p>No submissions for this booking.</p>}
   {history.items.map(item=><div key={item.id}><p>{words(item.kind)} · {words(item.state)} · {when(item.created_at)}</p>
   {item.reason&&<p>{words(item.reason)}</p>}{item.admin_case_id&&<p>Case · {item.admin_case_id}</p>}
   {!task&&["COMPLAINT:CLEARED","REVIEW:REMOVE","RESPONSE:KEEP"].includes(item.kind+":"+item.state)&&!history.items.some(c=>c.kind==="APPEAL"&&c.parent_id===item.id)&&button("APPEAL",item.id)}
   </div>)}</article>}
   {task&&<form key={task} className="stack" onSubmit={submit}><h3>{labels[task]}</h3>
   {task==="AUTHORIZE"&&<>
    <p>A new code replaces any unused entry code. Issue only when the assigned artisan is ready to arrive.</p>
    <label className="field">On-site contact<select name="contact"><option value="">No instructions</option>{contacts.map(c=><option key={c} value={c}>{words(c)}</option>)}</select></label>
    <Field name="directions" label="On-site directions (optional)" maxLength={220}/><p>No phone numbers, links, access codes or direct handles.</p></>}
   {task==="REVOKE"&&<p>Invalidate any unused code for this visit.</p>}
   {task==="ACCEPT"&&<p>Confirm the work in this report. Payment requires separate authorisation.</p>}
   {task==="COMPLAINT"&&<><label className="field">Complaint reason<select name="reason" required><option value="">Choose a reason</option>{topics.map(t=><option value={t} key={t}>{words(t)}</option>)}</select></label><p>Photos attached to this report can be shared as case evidence.</p></>}
   {task==="REVIEW"&&scores.map(k=><label className="field" key={k}>{words(k)}{k==="quality"?" (required)":""}<select name={k} required={k==="quality"}><option value="">Choose a rating</option>{[1,2,3,4,5].map(s=><option value={s} key={s}>{s} of 5</option>)}</select></label>)}
   {task!=="AUTHORIZE"&&task!=="REVOKE"&&<Field name="detail" label="Visit details or reason" maxLength={1500} minLength={task==="APPEAL"?10:3} required/>}
   <label><input required type="checkbox"/> {task==="REVIEW"?"I confirm this is my independent review.":"I have checked this booking and decision."}</label>
   <Button type="submit" disabled={busy||step}>Confirm {labels[task].toLowerCase()}</Button>
   <Button variant="ghost" disabled={busy} onClick={()=>choose()}>Cancel decision</Button>
   </form>}
  </>}
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}
 </section>;
}
