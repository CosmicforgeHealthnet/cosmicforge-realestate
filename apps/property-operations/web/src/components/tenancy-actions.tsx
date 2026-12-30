"use client";

import {useRef,useState,type ReactNode} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {conditions,keyTypes,leaseCommands,type LeaseCommand,type Tenancy,type AccessItem,type Checklist,type Renewal,type Departure,type Obligation} from "@/lib/tenancy-contracts";
import {AgreementFile} from "./agreements";
import {words} from "./dashboard";
import {money} from "./listing-market";
import {Button,Field,Problem} from "./ui";

type Scope={workspaceId:string;tenancyId:string};
type Context=Scope & {target?:string;phase?:string};
type Props={scope:Scope;lease:Tenancy};
type Fields=(data:FormData)=>object;
const display=(s:string)=>new Date(s).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const options=(values:readonly string[])=>values.map(v=><option key={v} value={v}>{words(v)}</option>);
const text=(f:FormData,name:string)=>String(f.get(name)??"").trim()||undefined;
function useRecord<T>(scope:Context,section:string){
 return useQuery({queryKey:["lease-record",scope.workspaceId,scope.tenancyId,section,scope.target,scope.phase],
  queryFn:({signal})=>call<T>("lease-"+section,scope,signal)});
}
function Save({scope,action,label,children,body,confirm,done,blocked=false}:{
 scope:Context;action:LeaseCommand;label:string;children?:ReactNode;body?:Fields;confirm?:string;done?:()=>void;blocked?:boolean;
}){
 const client=useQueryClient();
 const [busy,setBusy]=useState(false);
 const [error,setError]=useState<unknown>();
 const [note,setNote]=useState("");
 const retry=useRef({key:"",intent:""});
 const lock=useRef(false);
 return <form className="stack" onSubmit={async e=>{
   e.preventDefault();
   const form=e.currentTarget;
   if(lock.current||blocked)return;
   setError(undefined);
   const payload=leaseCommands[action].safeParse(body?.(new FormData(form))??{});
   if(!payload.success){setNote("Check the amount, dates and required fields before continuing.");return;}
   const change=payload.data;
   const key=JSON.stringify({scope,action,change});
   if(retry.current.key!==key)retry.current={key,intent:crypto.randomUUID()};
   lock.current=true;setBusy(true);setNote("Saving…");
   try{
    await call("lease-"+action,{...scope,intent:retry.current.intent,change});
    retry.current.key="";
    form.reset();setNote("Saved. Refreshing records…");
    await Promise.all([["lease-record",scope.workspaceId,scope.tenancyId],["tenancies"],["tenancy"],["rent-obligations"],["dashboard"],["agreements"]]
      .map(queryKey=>client.invalidateQueries({queryKey})));
    setNote("Saved");done?.();
   }catch(err){setError(err);setNote("");}
   finally{lock.current=false;setBusy(false);}
 }}>
  <fieldset className="stack" disabled={busy} style={{border:0,padding:0,margin:0,minWidth:0}}>
   {children}
   {confirm&&<label className="cluster"><input type="checkbox" required/>{confirm}</label>}
   <Problem value={error}/>
   {note&&<p role="status">{note}</p>}
   <Button type="submit" disabled={blocked}>{label}</Button>
  </fieldset>
 </form>;
}
export function LeaseActions({scope,lease}:Props){
 const [view,setView]=useState("");
 const pending=lease.status==="PENDING_MOVE_IN";
 const ended=lease.status==="ENDED";
 const choices=["Access inventory",...(!pending?["Arrival inspection","Renewals","Move-out"]:[]),
  ...(lease.status==="MOVE_OUT_PENDING"||ended?["Departure inspection"]:[])];
 return <section className="panel stack">
  <h2>Handover & term</h2>
  {pending&&<>
   <p>Confirm possession on or after the start date. Platform rent and deposits must clear first.</p>
   <Save scope={scope} action="move-in" label="Record move-in" confirm="The tenant has taken possession."/>
   <details><summary>Cancel before move-in</summary>
    <Save scope={scope} action="cancel" label="Cancel tenancy" confirm="End this tenancy before possession. No funds were received."
      body={f=>({reason_code:f.get("reason"),note:text(f,"note")})}>
      <label className="field">Cancellation reason<select name="reason" required><option value="">Select a reason</option>{options(["TERMS_CHANGED","TENANT_WITHDREW","ISSUED_IN_ERROR"])}</select></label>
      <Field label="Cancellation note" name="note" maxLength={500}/>
    </Save>
   </details>
  </>}
  <div className="cluster">{choices.map(v=><Button variant={view===v?"primary":"secondary"} key={v} aria-pressed={view===v} onClick={()=>setView(v===view?"":v)}>{v}</Button>)}</div>
  {view==="Access inventory"&&<Keys scope={scope} lease={lease}/>}
  {view==="Renewals"&&<Renewals scope={scope} lease={lease}/>}
  {view==="Move-out"&&<MoveOut scope={scope} lease={lease}/>}
  {view.endsWith("inspection")&&<Inspection key={view} scope={scope} lease={lease} outgoing={view==="Departure inspection"}/>}
 </section>;
}
function Keys({scope,lease}:Props){
 const list=useRecord<AccessItem[]>(scope,"keys");
 if(!list.data)return list.error?<Problem value={list.error}/>:<p role="status">Loading access inventory…</p>;
 return <>
  <Problem value={list.error}/>
  {!list.data.length&&<p>No access items recorded.</p>}
  {list.data.map(item=><div key={item.id} className="stack">
   <div className="split"><strong>{item.label} · {words(item.item_type)}</strong><span>Issued {item.quantity} · {display(item.issued_at)}</span></div>
   {item.notes&&<p>{item.notes}</p>}
   {item.returned_at?<p>Returned {item.returned_quantity} of {item.quantity} · {display(item.returned_at)}</p>:
    <details><summary>Record return</summary>
     <Save scope={{...scope,target:item.id}} action="return-key" label="Save return"
      confirm="Close this handover, including any missing items."
      body={f=>({returned_quantity:Number(f.get("returned")),notes:text(f,"notes")})}>
      <Field label="Number returned" name="returned" type="number" min={0} max={item.quantity} required/>
      <Field label="Return notes" name="notes" maxLength={500}/>
     </Save>
    </details>}
  </div>)}
  {lease.status!=="ENDED"&&<Save action="issue-key" scope={scope} label="Record handover"
    body={f=>({item_type:f.get("type"),label:text(f,"label"),quantity:Number(f.get("quantity")),access_grant_ref:text(f,"grant"),notes:text(f,"notes")})}>
    <h3>Issue an access item</h3>
    <p className="muted">Use a descriptive label. Never enter access codes or credentials.</p>
    <label className="field">Access type<select name="type">{options(keyTypes)}</select></label>
    <Field label="Item label" name="label" maxLength={120} required/>
    <Field label="Quantity issued" name="quantity" type="number" min={1} max={100} defaultValue={1} required/>
    <Field label="Smart access grant reference (optional)" name="grant"/>
    <Field label="Handover notes" name="notes" maxLength={500}/>
  </Save>}
 </>;
}

export function RentRecord({scope}: {scope:Context}){
 const query=useRecord<Obligation>(scope,"history");
 const row=query.data;
 if(!row)return query.error?<Problem value={query.error}/>:<p role="status">Loading ledger…</p>;
 const choices=[
  ...(["DUE","PARTIAL","OVERDUE","PAID"].includes(row.status)?["DISPUTE"]:[]),
  ...(row.status==="DISPUTED"?["REINSTATE"]:[]),
  ...(!row.paid_minor&&["SCHEDULED","DUE","OVERDUE","DISPUTED"].includes(row.status)?["WAIVE"]:[])];
 return <>
  <Problem value={query.error}/>
  <p>{row.period_start} – {row.period_end} · {row.status_reason||words(row.status)}</p>
  {row.last_payment_status&&<p>Last payment · {words(row.last_payment_status)} {row.payment_intent_ref}</p>}
  {row.history?.length?<ol className="section-list">{row.history.map((v,i)=><li className="stack" key={i}>
    <strong>{display(v.occurred_at)} · {words(v.to_status)}</strong>
    <span>{words(v.source)} {v.reason} {v.paid_minor!=null&&money(row.currency,v.paid_minor)} {v.payment_ref}</span>
  </li>)}</ol>:<p>No status changes recorded.</p>}
  {choices.length>0&&<details key={row.status}><summary>Review an obligation decision</summary>
   <Save scope={scope} action="decision" label="Record decision" confirm={"Apply this decision to the "+money(row.currency,row.amount_minor)+" obligation due "+row.due_date+"."}
    body={f=>({action:f.get("action"),reason_code:f.get("reason")})}>
    <label className="field">Decision<select name="action" required><option value="">Choose a decision</option>{options(choices)}</select></label>
    <label className="field">Reason<select name="reason" required><option value="">Choose a reason</option>{options(["AMOUNT_QUERY","DUPLICATE_CHARGE","AGREED_CONCESSION","DISPUTE_RESOLVED","ISSUED_IN_ERROR"])}</select></label>
    <p>Waiving removes the charge. Reinstatement returns a disputed obligation to its calculated status. Payment receipts come from the payment service.</p>
   </Save>
  </details>}
 </>;
}

function Inspection({scope,lease,outgoing}:Props & {outgoing:boolean}){
 const ctx={...scope,phase:outgoing?"MOVE_OUT":"MOVE_IN"};
 const query=useRecord<Checklist>(ctx,"checklist");
 const [file,setFile]=useState<string>();
 const [adding,setAdding]=useState(false);
 const [ack,setAck]=useState<string>();
 const sheet=query.data;
 if(!sheet)return query.error?<Problem value={query.error}/>:<p role="status">Loading inspection…</p>;
 const writable=outgoing?lease.status==="MOVE_OUT_PENDING":!["MOVE_OUT_PENDING","ENDED"].includes(lease.status);
 const offline=!lease.customer_ref_id&&sheet.status==="OPEN";
 return <>
  <Problem value={query.error}/>
  <h3>{outgoing?"Departure":"Arrival"} · {words(sheet.status)}</h3>
  {sheet.items.map(v=><div className="stack" key={v.id}>
    <div className="split"><strong>{v.room} · {v.item}</strong><span>{words(v.condition)}</span></div>
    <p>{v.notes} · {words(v.recorded_by_party)} · {display(v.recorded_at)} {v.addendum&&"· Addendum"} {v.supersedes_id&&"· Correction"} {v.media_ids?.length? "· Evidence attached":""}</p>
  </div>)}
  {writable&&["OPEN","ACKNOWLEDGED"].includes(sheet.status)&&
   <Save key={sheet.items.length} scope={ctx} action="condition-items" label="Save inspection item" blocked={adding&&!file} done={()=>{setFile(undefined);setAdding(false);}}
    body={f=>({items:[{room:text(f,"room"),item:text(f,"item"),condition:f.get("condition"),notes:text(f,"notes"),supersedes_id:text(f,"earlier"),media_ids:file?[file]:undefined}]})}>
    <h3>{sheet.status==="OPEN"?"Record condition":"Append a signed-record addendum"}</h3>
    {sheet.items.length>0&&<label className="field">Entry<select name="earlier"><option value="">New item</option>{sheet.items.map(v=><option key={v.id} value={v.id}>Correct {v.room} · {v.item} · {display(v.recorded_at)}</option>)}</select></label>}
    <Field label="Room or area" name="room" required maxLength={80}/>
    <Field label="Inspected item" name="item" required maxLength={120}/>
    <label className="field">Condition<select required name="condition"><option value="">Choose condition</option>{options(conditions)}</select></label>
    <Field label="Inspection notes" name="notes" maxLength={1000}/>
    <AgreementFile kind="TENANCY" workspaceId={scope.workspaceId} label="Condition evidence" onFile={id=>{setAdding(true);setFile(id);}}/>
    {adding&&!file&&<Button variant="ghost" onClick={()=>setAdding(false)}>Continue without attachment</Button>}
   </Save>}
  {sheet.status==="SUBMITTED"&&<p>Waiting for the tenant to review this record.</p>}
  {writable&&sheet.items.length>0&&["OPEN","DISPUTED"].includes(sheet.status)&&
    <Save scope={ctx} action="condition-submit" label="Submit inspection" blocked={offline&&!ack}
      confirm={sheet.status==="DISPUTED"?"Accept the disputed record with the tenant’s additions.":"I confirm the recorded condition."}
      body={()=>offline?{tenant_ack_evidence_media_id:ack}:{}}>
      {offline&&<AgreementFile kind="TENANCY" workspaceId={scope.workspaceId} label="Checklist signed by tenant" onFile={setAck}/>}
    </Save>}
 </>;
}

function Proposal({scope,lease,counter=false}:Props & {counter?:boolean}){
 const digits=new Intl.NumberFormat("en-NG",{style:"currency",currency:lease.currency}).resolvedOptions().maximumFractionDigits!;
 return <Save scope={scope} action={counter?"response":"renewal"} label={counter?"Send counterproposal":"Propose renewal"}
  confirm="Share these terms with the tenant." body={f=>{
    const value=text(f,"rent")||"";
    const [whole,fraction=""]=value.split(".");
    const rent=/^\d+(\.\d+)?$/.test(value)&&fraction.length<=digits?Number(whole+fraction.padEnd(digits,"0")):NaN;
    const terms={rent_minor:rent,term_months:Number(f.get("months")),change_explanation:text(f,"why")};
    return counter?{decision:"COUNTER",counter:terms}:terms;
  }}>
  <p>The new term starts the day after {lease.end_date}. Accepted terms require a signed addendum.</p>
  <Field label={"New cycle rent · "+lease.currency} name="rent" inputMode="decimal" required/>
  <Field label="Renewal months" name="months" type="number" min={1} max={600} required/>
  <Field label="Explain any rent change (at least 10 characters)" name="why" minLength={10} maxLength={2000}/>
 </Save>;
}
function Renewals({scope,lease}:Props){
 const query=useRecord<Renewal[]>(scope,"renewals");
 return <>
  <Problem value={query.error}/>
  {query.isLoading&&<p role="status">Checking renewal history…</p>}
  {query.data?.length===0&&<p>No renewals yet.</p>}
  {query.data?.map(row=>{
    const ctx={...scope,target:row.id};
    const counter=row.status==="COUNTERED";
    return <div key={row.id} className="stack">
      <h3>{words(row.status)} · Response deadline {display(row.respond_by)}</h3>
      {row.rounds.map(r=><p key={r.round_no}>Round {r.round_no} · {words(r.proposed_by)} · {money(r.currency,r.rent_minor)} · {r.term_months} months from {r.start_date}<br/>{r.change_explanation}</p>)}
      {row.addendum_agreement_id&&<p>Review in Agreements · {row.addendum_agreement_id}</p>}
      {counter&&<details><summary>Counter these terms</summary><Proposal scope={ctx} lease={lease} counter/></details>}
      {(counter||row.status==="PROPOSED")&&<Save action="response" scope={ctx} label="Confirm renewal decision"
        confirm="I have reviewed the latest terms and confirm my response." body={f=>({decision:f.get("decision")})}>
        <label className="field">Renewal decision<select name="decision" required><option value="">Choose a response</option>{options(counter?["ACCEPT","DECLINE","WITHDRAW"]:["WITHDRAW"])}</select></label>
      </Save>}
    </div>;
  })}
  {query.data&&lease.status==="ACTIVE"&&lease.end_date&&<Proposal scope={scope} lease={lease}/>}
  {!lease.end_date&&<p>Open-ended tenancies have no renewal date.</p>}
 </>;
}
function MoveOut({scope,lease}:Props){
 if(["ACTIVE","TERMINATION_PENDING"].includes(lease.status))return <Save scope={scope} action="move-out" label="Start move-out"
   confirm="The parties have agreed on this date." body={f=>({action:"START",move_out_date:f.get("date"),notice_id:text(f,"notice")})}>
   <p>Early departure requires a termination notice. Close open renewals before ending a fixed term.</p>
   <Field type="date" name="date" label="Agreed move-out date" min={lease.status==="ACTIVE"?lease.end_date??undefined:undefined} required/>
   <Field label="Termination notice reference (optional)" name="notice"/>
 </Save>;
 if(lease.status==="RENEWAL_PENDING")return <p>Close the open renewal before starting move-out.</p>;
 return <DepartureCase scope={scope}/>;
}
function DepartureCase({scope}:{scope:Scope}){
 const query=useRecord<Departure>(scope,"departure");
 const row=query.data;
 if(!row)return query.error?<Problem value={query.error}/>:<p role="status">Loading move-out…</p>;
 return <>
  <Problem value={query.error}/>
  <h3>{words(row.status)} · {row.move_out_date}</h3>
  {row.inspection_at&&<p>Appointment · {display(row.inspection_at)}</p>}
  {row.inspected_at&&<p>Inspected · {display(row.inspected_at)}</p>}
  {row.keys_returned_at&&<p>Access reconciled · {display(row.keys_returned_at)}</p>}
  {row.completed_at?<p>Closed {display(row.completed_at)} · {row.return_to_market?"Returned to market":"Kept off market"}</p>:<>
   {!row.inspected_at&&<>
    <Save action="move-out" scope={scope} label="Schedule inspection" body={f=>({action:"SCHEDULE_INSPECTION",inspection_at:new Date(String(f.get("time"))).toISOString()})}>
     <Field type="datetime-local" name="time" label="Appointment in your local time" required/>
    </Save>
    <Save action="move-out" scope={scope} label="Finish inspection" body={()=>({action:"COMPLETE_INSPECTION"})}
      confirm="I completed and submitted the departure inspection."/>
   </>}
   {!row.keys_returned_at&&<Save action="move-out" scope={scope} label="Confirm access returns" body={()=>({action:"KEYS_RETURNED"})}
     confirm="All access items have been accounted for in Access inventory."/>}
   {row.inspected_at&&row.keys_returned_at&&<Save action="move-out" scope={scope} label="Complete move-out"
     confirm="End the tenancy with the selected availability." body={f=>({action:"COMPLETE",return_to_market:f.get("market")==="yes"})}>
     <p>Check the deposit settlement before closing. The service verifies outstanding payment requirements.</p>
     <label className="field">Property availability<select name="market" required><option value="">Choose availability</option>
       <option value="no">Keep off market</option><option value="yes">Return to market</option></select></label>
   </Save>}
  </>}
 </>;
}
