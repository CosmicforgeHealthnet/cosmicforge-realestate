"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {jobEvents,repairDrafts,responsibility,type Repair,type RepairCommand,type Variation,type Allocation,type History} from "@/lib/maintenance";
import {maintenancePriorities} from "@/lib/operations-contracts";
import {toMinor} from "@/lib/service-charges";
import {money} from "./listing-market";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";
import {AgreementFile} from "./agreements";

const actions={
 triage:"Save assessment","request-quotes":"Open quoting",quotes:"Record quote",approve:"Confirm quote decision",
 "cost-share":"Offer tenant split","job-events":"Save job update",completion:"Confirm work review",
 "offline-payment":"Record external payment","warranty-claim":"Request warranty work",cancel:"Cancel request",
 "change-orders":"Add extra work",decision:"Decide change order"
};
type Option={kind:RepairCommand;id?:string;choice?:string};
function Select({label,name,options,initial,change}:{label:string;name:string;options:readonly string[];initial?:string;change?:(s:string)=>void}){
 return <label className="field">{label}<select name={name} defaultValue={initial} onChange={e=>change?.(e.target.value)}>
  {options.map(x=><option key={x} value={x}>{words(x)}</option>)}</select></label>;
}
export function RepairDesk({workspaceId,record:r,refresh}:{workspaceId:string;record:Repair;refresh:(target?:string)=>Promise<void>}){
 const ref={workspaceId,recordId:r.id};
 const [editing,edit]=useState<Option>();
 const [extra,setExtra]=useState<"split"|"history"|"changes">();
 const [loading,setLoading]=useState(false);
 const [notice,setNotice]=useState("");
 const job=r.job,shared=r.responsibility==="SHARED";
 const {data,error,isFetching,refetch}=useQuery({
  queryKey:["repair-extra",workspaceId,r.id,r.version,extra],enabled:!!extra,
  queryFn:async({signal})=>extra==="changes"?{changes:await call<Variation[]>("repair-changes",ref,signal)}
   :extra==="history"?{history:await call<History>("repair-history",ref,signal)}
   :{split:await call<Allocation>("repair-split",ref,signal)},retry:false,
 });
 const change=data?.changes?.find(c=>c.id===editing?.id);
 const split=data?.split;
 const editable=["OPEN","TRIAGED","QUOTING","APPROVAL_PENDING"].includes(r.status);
 const assigned=job&&["ASSIGNED","IN_PROGRESS"].includes(job.status);
 function begin(kind:RepairCommand,label:string,id?:string,choice?:string){
  return <Button variant="secondary" onClick={()=>{setNotice("");edit({kind,id,choice});}}>{label}</Button>;
 }
 function inspect(value:typeof extra,label:string){
  return <Button variant="ghost" onClick={()=>extra===value?void refetch():setExtra(value)}>{label}</Button>;
 }
 return <div className="stack">
  {r.budget_minor!=null&&<strong>Budget · {money(r.currency,r.budget_minor)}</strong>}
  {r.responsibility_note&&<p>{r.responsibility_note}</p>}
  {r.cancel_reason&&<p>{words(r.cancel_reason)}</p>}
  {notice&&<p role="status">{notice}</p>}
  {loading?<p role="status">Refreshing work record…</p>:editing?
   <Editor option={editing} r={r} workspaceId={workspaceId} change={change} split={split} close={()=>edit(undefined)}
    done={async target=>{setLoading(true);edit(undefined);setExtra(undefined);
     try{await refresh(target);setNotice("The service recorded your update.");}finally{setLoading(false);}
    }}/>:
  <>
   <div className="cluster">
    {editable&&begin("triage","Assess request")}
    {r.status==="TRIAGED"&&["OWNER","SHARED","WARRANTY"].includes(r.responsibility)&&begin("request-quotes","Choose providers")}
    {r.sourcing==="SELF_SOURCED"&&["QUOTING","APPROVAL_PENDING"].includes(r.status)&&begin("quotes","Add a quote")}
    {shared&&r.status==="APPROVAL_PENDING"&&inspect("split","Check tenant agreement")}
   </div>
   {split&&<p>{words(split.state)} · Owner {money(split.currency,split.owner_minor)} · Tenant {money(split.currency,split.resident_minor)} · Expires {new Date(split.expires_at).toLocaleString("en-NG")}</p>}
   {!!r.quotes?.length&&<h3>Provider quotes</h3>}
   {r.quotes?.map(q=><article className="panel stack" key={q.id}>
    <div className="split"><strong>{q.provider_display_name||"Platform provider"}</strong><strong>{money(q.currency,q.amount_minor)}</strong></div>
    <p>{q.scope}</p><p>{words(q.status)} · {q.warranty_days} warranty days {q.valid_until&&"· Valid until "+new Date(q.valid_until).toLocaleString("en-NG")}</p>
    {r.status==="APPROVAL_PENDING"&&q.status==="SUBMITTED"&&<div className="cluster">
     {shared&&begin("cost-share","Propose split",q.id)}
     {(!shared||(split?.state==="ACCEPTED"&&split.quote_id===q.id&&split.request_version===r.version))&&begin("approve","Review quote",q.id,"APPROVE")}
    </div>}
   </article>)}
   {r.status==="APPROVAL_PENDING"&&begin("approve","Reject all quotes",undefined,"REJECT")}
   {r.approvals?.map((a,i)=><p key={i}>{words(a.decision)} · {words(a.approved_via)} · {new Date(a.created_at).toLocaleString("en-NG")} {a.note}</p>)}
   {job&&<>
    <h3>Work order · {words(job.status)}</h3>
    <dl className="lease-summary">
     <div><dt>Approved</dt><dd>{money(job.currency,job.amount_minor)}</dd></div>
     <div><dt>Invoiced</dt><dd>{job.invoiced_minor?money(job.currency,job.invoiced_minor):"Awaiting invoice"}</dd></div>
     <div><dt>Recorded paid</dt><dd>{money(job.currency,job.paid_minor)} · {words(job.payment_status||job.payment_collection)}</dd></div>
    </dl>
    {job.events?.map((e,i)=><p key={i}><strong>{words(e.event_type)}</strong> · {new Date(e.occurred_at).toLocaleString("en-NG")} {e.amount_minor?money(job.currency,e.amount_minor):""} {e.note} {e.evidence_media_ids?.length? "· "+e.evidence_media_ids.length+" files":""}</p>)}
    <div className="cluster">
     {r.sourcing==="SELF_SOURCED"&&(assigned||job.status==="REWORK_REQUESTED")&&begin("job-events","Record progress")}
     {assigned&&begin("change-orders","Change scope")}
     {inspect("changes","Change orders")}
     {job.provider_ref&&r.asset_id&&inspect("history","Asset history")}
     {["COMPLETION_REVIEW","COMPLETED"].includes(r.status)&&begin("completion",r.status==="COMPLETED"?"Dispute work":"Review work")}
     {job.status==="ACCEPTED"&&job.payment_collection==="OFF_PLATFORM"&&begin("offline-payment","Document payment")}
    </div>
   </>}
   {isFetching&&<p role="status">Checking records…</p>}
   <Problem value={error}/>
   {data?.changes?.length===0&&<p>No change orders yet.</p>}
   {data?.changes?.map(c=><article className="panel stack" key={c.id}>
    <strong>{words(c.status)} · {money(c.currency,c.amount_minor)}</strong><p>{c.reason} · {words(c.proposed_via)}</p>
    {c.status==="PROPOSED"&&assigned&&begin("decision","Review change",c.id)}
   </article>)}
   {data?.history&&<article className="panel stack"><strong>{data.history.name} {data.history.model}</strong>
    <p>Workmanship · {data.history.warranty_state?words(data.history.warranty_state):"Unavailable"} {data.history.workmanship_until}</p>
    {data.history.manufacturer_warranty_until&&<p>Manufacturer coverage until {data.history.manufacturer_warranty_until}</p>}
    {data.history.history?.map((v,i)=><p key={i}>{new Date(v.recorded_at).toLocaleDateString("en-NG")} · {v.report.fault} · {v.report.service} · {v.report.checklist} {v.report.recommendation}</p>)}
   </article>}
   {r.warranty&&<><h3>Workmanship warranty</h3><p>{words(r.warranty.status)} · {r.warranty.starts_on} to {r.warranty.ends_on}</p>
    {r.warranty.status==="ACTIVE"&&!r.warranty.claim_request_id&&begin("warranty-claim","Claim warranty")}</>}
   {(editable||assigned||r.status==="REWORK")&&begin("cancel","Review cancellation")}
  </>}
 </div>;
}

function Editor({r,workspaceId,option,change,split,close,done}:{r:Repair;workspaceId:string;option:Option;change?:Variation;split?:Allocation;close:()=>void;done:(target?:string)=>Promise<void>}){
 const {kind:k,id,choice}=option;
 const [event,setEvent]=useState("ATTENDED");
 const [party,setParty]=useState(r.responsibility);
 const [review,setReview]=useState(r.status==="COMPLETED"?"DISPUTE":"");
 const [file,setFile]=useState<string>();
 const [error,setError]=useState<unknown>();
 const [message,setMessage]=useState("");
 const [pending,setPending]=useState(false);
 const token=useRef({key:"",id:""});
 const quote=r.quotes?.find(q=>q.id===id);
 const above=!!(quote&&r.budget_minor!=null&&quote.amount_minor>r.budget_minor);
 const shared=r.responsibility==="SHARED";
 const photo=k==="job-events"&&event==="COMPLETION_SUBMITTED";
 const required=photo||["quotes","offline-payment","warranty-claim"].includes(k);
 const needsAmount=["quotes","change-orders","offline-payment","cost-share"].includes(k)||k==="job-events"&&event==="INVOICE";
 const digits=new Intl.NumberFormat("en-NG",{currency:r.currency,style:"currency"}).resolvedOptions().maximumFractionDigits!;
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending)return;
  setMessage("");setError(undefined);
  const fields=new FormData(e.currentTarget);
  const get=(name:string)=>String(fields.get(name)??"").trim();
  const amount=toMinor(get("amount"),r.currency);
  const date=get("expiry")?new Date(get("expiry")).toISOString():undefined;
  const note=get("note")||undefined;
  const proof=file?{evidence_media_ids:[file]}:{};
  const draft={
   triage:{priority:get("priority"),responsibility:party,responsibility_note:note,insurance_claim_id:get("claim")||undefined,
     cfmeet_context_id:r.cfmeet_context_id??undefined,budget_minor:get("amount")?amount:undefined},
   "request-quotes":{sourcing:get("sourcing")},
   quotes:{provider_display_name:get("provider"),scope:get("scope"),warranty_days:Number(get("days")),amount_minor:amount,valid_until:date,...proof},
   approve:choice==="REJECT"?{decision:choice,note}:{decision:choice,note,quote_id:id,payment_collection:"OFF_PLATFORM",
    exceed_budget:above&&fields.has("exceed"),owner_fronts_total:shared&&fields.has("front"),share_digest:shared?split?.digest:undefined},
   "cost-share":{quote_id:id,request_version:r.version,owner_minor:amount,expires_at:date},
   "job-events":{event_type:event,note,...proof,amount_minor:event==="INVOICE"?amount:undefined},
   completion:{decision:review,note,...proof},
   "offline-payment":{amount_minor:amount,...proof},
   "warranty-claim":{description:get("description"),...proof},
   cancel:{reason_code:get("reason").toUpperCase().replace(/ +/g,"_")},
   "change-orders":{reason:get("reason"),amount_minor:amount,currency:r.currency,...proof},
   decision:{decision:get("decision"),note}
  }[k];
  if(required&&!file)return setMessage("Wait for a ready file before continuing.");
  if(k==="cost-share"&&quote&&amount>=quote.amount_minor)return setMessage("Both parties need a positive share.");
  if(k==="offline-payment"&&r.job&&amount>r.job.amount_minor)return setMessage("The recorded total cannot exceed the approved amount.");
  const valid=repairDrafts[k].safeParse(draft);
  if(!valid.success)return setMessage("Check the decision, amount, dates and required fields.");
  const payload={workspaceId,recordId:r.id,version:r.version,draft:valid.data,change:change?.id,revision:change?.version};
  const key=JSON.stringify(payload);
  if(token.current.key!==key)token.current={key,id:crypto.randomUUID()};
  setPending(true);
  try{
   const result=await call<{id:string}>("repair-"+k,{...payload,intent:token.current.id});
   await done(k==="warranty-claim"?result.id:undefined);
  }catch(err){setError(err);}finally{setPending(false);}
 }
 return <form className="stack" onSubmit={submit}>
  <h3>{actions[k]}</h3>
  <fieldset className="stack" disabled={pending}>
   {k==="triage"&&<>
    <Select name="priority" label="Repair priority" options={maintenancePriorities.options} initial={r.priority}/>
    <Select name="party" label="Responsible party" options={responsibility.options.filter(v=>r.status==="OPEN"||v!=="PENDING_REVIEW")} initial={party} change={setParty}/>
    {party==="INSURER"&&<Field name="claim" label="Current insurance claim ID" required/>}
    <Field name="amount" label={"Budget ("+r.currency+")"} inputMode="decimal" defaultValue={r.budget_minor?(r.budget_minor/10**digits).toFixed(digits):""}/>
   </>}
   {k==="request-quotes"&&<><Select name="sourcing" label="Provider source" options={["SELF_SOURCED","PLATFORM"]}/><p>Platform sourcing publishes this request for artisan discovery. Choose self sourced to record your own provider’s written quote.</p></>}
   {k==="quotes"&&<>
    <Field name="provider" label="Provider name" required maxLength={120}/>
    <Field name="scope" label="Work included" required maxLength={4000}/>
    <Field name="days" label="Warranty days" type="number" defaultValue="0" min={0} max={3650} required/>
    <Field name="expiry" label="Quote expiry" type="datetime-local"/>
   </>}
   {quote&&<p><strong>{quote.provider_display_name} · {money(quote.currency,quote.amount_minor)}</strong> · {quote.scope}</p>}
   {k==="approve"&&(choice==="REJECT"?<p>This rejects all submitted quotes.</p>:<>
    <p>Assign this provider for off-platform payment. This decision commits the work without moving funds.</p>
    {above&&<label><input name="exceed" type="checkbox" required/> Approve above the budget of {money(r.currency,r.budget_minor!)}</label>}
    {shared&&<label><input name="front" type="checkbox" required/> I will front the entire invoice under the accepted split. No tenant debit is authorised.</label>}
   </>)}
   {k==="cost-share"&&<><Field name="expiry" label="Offer expiry" type="datetime-local" required/><p>Use a date within seven days and within the quote validity. The reporting tenant must agree to the balance. A recent security check is required.</p></>}
   {k==="job-events"&&<Select label="Work update" name="event" options={jobEvents.options} change={v=>{setEvent(v);setFile(undefined);}}/>}
   {k==="completion"&&<>
    <label className="field">Work decision<select value={review} required onChange={e=>setReview(e.target.value)}>
     <option value="">Select a decision</option>
     {r.status!=="COMPLETED"&&<>{r.job?.payment_collection==="OFF_PLATFORM"&&<option value="ACCEPT">Accept work</option>}<option value="REWORK">Request rework</option></>}
     <option value="DISPUTE">Open a dispute</option></select></label>
    {r.job?.payment_collection==="PLATFORM"&&<p>Acceptance is unavailable here because the service can request payment on acceptance. A separate payment review is required.</p>}
   </>}
   {k==="decision"&&change&&<><p>{change.reason} · {money(change.currency,change.amount_minor)}</p><Select name="decision" label="Change decision" options={["REJECT","APPROVE"]}/></>}
   {k==="change-orders"&&<><Field name="reason" label="Reason for additional work" minLength={3} maxLength={1000} required/><p>An owner change increases the approved cost immediately.</p></>}
   {k==="cancel"&&<Field name="reason" label="Cancellation reason code" placeholder="DUPLICATE_REQUEST" minLength={2} maxLength={64} required/>}
   {k==="offline-payment"&&<p>Enter the total paid outside Ownesto, including previous payments. This records evidence only. Previously recorded · {money(r.currency,r.job!.paid_minor)}</p>}
   {k==="warranty-claim"&&<Field name="description" label="Describe the defect" maxLength={4000} required/>}
   {needsAmount&&<Field label={(k==="cost-share"?"Owner share":"Amount")+" ("+r.currency+")"} inputMode="decimal" name="amount" required/>}
   {["triage","decision","approve","job-events","completion"].includes(k)&&<Field name="note" label="Decision or progress note" defaultValue={k==="triage"?r.responsibility_note??"":""} maxLength={1000} required={k==="completion"&&review!=="ACCEPT"}/>}
   {(required||["job-events","change-orders","completion"].includes(k))&&<AgreementFile key={event} workspaceId={workspaceId} kind={photo?"REPAIR_PHOTO":"MAINTENANCE"} label={photo?"Completion photo":required?"Supporting document":"Supporting document (optional)"} onFile={setFile}/>}
   {!["triage","quotes","job-events"].includes(k)&&<label><input type="checkbox" required/> I reviewed this action for {r.title} in my personal workspace.</label>}
   <Problem value={error}/>{message&&<p role="alert">{message}</p>}
   <div className="cluster"><Button type="submit" disabled={required&&!file}>{pending?"Saving…":actions[k]}</Button><Button variant="ghost" onClick={close}>Back to request</Button></div>
  </fieldset>
 </form>;
}
