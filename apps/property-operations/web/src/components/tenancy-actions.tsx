"use client";

import {useRef,useState,type ReactNode} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {conditions,keyTypes,leaseCommands,type LeaseCommand,type Tenancy,noticeKinds,channels,type Notice,type NoticeTemplate,type Deposit,type Deduction,type AccessItem,type Checklist,type Renewal,type Departure,type Obligation,type LegalPolicy,type FeeReview} from "@/lib/tenancy-contracts";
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
 const choices=["Property policy","Access inventory",...(lease.deposit_handling==="PLATFORM"?["Deposit"]:[]),...(!pending?["Arrival inspection","Renewals","Notices","Move-out"]:[]),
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
  {view==="Property policy"&&<PropertyPolicy scope={scope}/>}
  {view==="Notices"&&<Notices scope={scope} lease={lease}/>}
  {view==="Deposit"&&lease.deposit_handling==="PLATFORM"&&<DepositReview scope={scope} lease={lease}/>}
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

function Policy({policy:p}:{policy:LegalPolicy}){
 const r=p.rules;
 return <div className="stack">
  <h3>{[p.region,p.country].filter(Boolean).join(" · ")} · {p.approved?"Approved policy v"+p.version_no:"Operational defaults"}</h3>
  {!p.approved&&<p>No approved local policy is on file. Consequential decisions need manual review.</p>}
  <dl className="lease-summary">
   <div><dt>Deposit response</dt><dd>{r.deposit_response_days} days</dd></div>
   <div><dt>Maximum release window</dt><dd>{r.deposit_release_days_max} days</dd></div>
   <div><dt>No tenant response</dt><dd>{r.deposit_silence_acceptance?"Deductions accepted at deadline":"Manual review"}</dd></div>
   <div><dt>Late fee cap</dt><dd>{r.max_late_fee_bps/100}% of rent · {r.automatic_late_fees?"Automatic":"Manual"}</dd></div>
  </dl>
 </div>;
}
function PropertyPolicy({scope}:{scope:Context}){
 const q=useRecord<LegalPolicy>(scope,"policy");
 return q.error?<Problem value={q.error}/>:q.data?<Policy policy={q.data}/>:<p role="status">Checking policy…</p>;
}
function LateFee({scope}:{scope:Context}){
 const q=useRecord<FeeReview>(scope,"fee-review");
 const [saved,setSaved]=useState(false);
 if(saved)return <p role="status">Late fee recorded. Check the rent schedule for its payment status.</p>;
 if(q.error)return <Problem value={q.error}/>;
 if(!q.data)return <p role="status">Checking the agreement and policy…</p>;
 const {policy,snapshot:v,reason}=q.data;
 return <>
  <Policy policy={policy}/>
  {!v?<p>{reason}</p>:<Save key={JSON.stringify(v)} scope={scope} action="late-fee" label="Record late fee" body={()=>v}
    blocked={q.isFetching} done={()=>setSaved(true)} confirm={"Add "+money(v.currency,v.amount)+" to "+v.tenant+"’s obligations for this period."}>
   <h3>Personal workspace · {v.tenant}</h3>
   <p>{v.start} – {v.end} · Property {v.property}</p>
   <p>Agreement v{v.version} · {v.agreement}</p>
   <p>Agreed fee <strong>{money(v.currency,v.amount)}</strong> · Maximum {money(v.currency,v.cap)}</p>
   <p>This creates one obligation for the period. No money moves now. If the result is uncertain, check the rent schedule before retrying.</p>
  </Save>}
 </>;
}
export function RentRecord({scope}: {scope:Context}){
 const [review,setReview]=useState(false);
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
  {row.kind==="RENT"&&row.status==="OVERDUE"&&<>
    <Button variant="secondary" aria-expanded={review} onClick={()=>setReview(!review)}>Review late fee</Button>
    {review&&<LateFee scope={scope}/>}
  </>}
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
    <p>{v.notes&&v.notes+" · "}{words(v.recorded_by_party)} · {display(v.recorded_at)} {v.addendum&&"· Addendum"} {v.supersedes_id&&"· Correction"} {v.media_ids?.length? "· Evidence attached":""}</p>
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

function DepositReview({scope,lease}:Props){
 const query=useRecord<Deposit>(scope,"deposit");
 const row=query.data;
 if(!row)return query.error?<Problem value={query.error}/>:<p role="status">Loading deposit…</p>;
 if(row.currency!==lease.currency)return <p role="alert">Check the deposit currency against the lease before continuing.</p>;
 const format=(n:number)=>money(row.currency,n);
 return <>
  <div className="split"><h3>Deposit · {words(row.status)}</h3><Button variant="ghost" onClick={()=>query.refetch()}>Refresh deposit</Button></div>
  <Problem value={query.error}/>
  <dl className="stack">
   <div className="split"><dt>Agreed deposit</dt><dd>{format(row.amount_minor)}</dd></div>
   <div className="split"><dt>Funding confirmed</dt><dd>{format(row.funded_minor)}</dd></div>
   <div className="split"><dt>Deductions proposed</dt><dd>{format(row.deduction_total_minor)}</dd></div>
   <div className="split"><dt>Disputed</dt><dd>{format(row.disputed_minor)}</dd></div>
   <div className="split"><dt>Release confirmed</dt><dd>{format(row.released_minor)}</dd></div>
  </dl>
  <p>Release window · {row.release_due_days} days after move-out</p>
  {row.deductions?.map((d,i)=><p key={i}>{words(d.code)} · {d.description} · {format(d.amount_minor)} · {d.media_ids.length} attached</p>)}
  {row.response_due_at&&<p>Tenant response due {display(row.response_due_at)}</p>}
  {row.tenant_response&&<p>Tenant response · {words(row.tenant_response)}</p>}
  {row.resolution_owner_minor!=null&&<p>Owner award on dispute · {format(row.resolution_owner_minor)}</p>}
  {row.status==="DISPUTED"&&row.resolution_owner_minor==null&&
   <Save scope={{...scope,target:row.id}} action="concede" label="Concede disputed deductions" blocked={!!query.error}
    confirm={"Give up the disputed "+format(row.disputed_minor)+" for "+lease.tenant_display_name+". This decision is final."}/>}
  {row.status==="HELD"&&lease.status==="MOVE_OUT_PENDING"&&!query.error&&
    <Settlement key={row.id+"/"+row.version} row={row} lease={lease} scope={scope}/>}
 </>;
}
function Settlement({scope,row,lease}:Props & {row:Deposit}){
 const move=useRecord<Departure>(scope,"departure");
 const [lines,setLines]=useState<Deduction[]>([]);
 const [adding,setAdding]=useState(false);
 const [proof,setProof]=useState<string>();
 const [error,setError]=useState("");
 const total=lines.reduce((n,d)=>n+d.amount_minor,0);
 const format=(n:number)=>money(row.currency,n);
 if(move.error)return <Problem value={move.error}/>;
 if(!move.data)return <p role="status">Checking inspection…</p>;
 if(move.data.status!=="INSPECTED")return <p>Finish the departure inspection before proposing settlement.</p>;
 return <>
  <h3>Review settlement</h3>
  <p>The payment service confirms the final release. The tenant may dispute deductions.</p>
  {lines.map((d,i)=><div className="split" key={i}><span>{words(d.code)} · {d.description} · {format(d.amount_minor)}</span>
    <Button variant="ghost" onClick={()=>setLines(lines.filter((_,k)=>k!==i))}>Remove deduction {i+1}</Button></div>)}
  {adding?<form className="stack" onSubmit={e=>{
    e.preventDefault();
    const data=new FormData(e.currentTarget);
    const raw=text(data,"amount")??"";
    const [whole,fraction=""]=raw.split(".");
    const digits=new Intl.NumberFormat("en-NG",{style:"currency",currency:row.currency}).resolvedOptions().maximumFractionDigits!;
    const amount=Number(whole+fraction.padEnd(digits,"0"));
    if(!/^\d+(\.\d+)?$/.test(raw)||fraction.length>digits||!Number.isSafeInteger(amount)||amount<1||amount>row.amount_minor-total){
     setError("Enter a positive amount within the remaining deposit.");return;
    }
    const description=text(data,"description");
    if(!description||!proof){setError("Describe this item and attach evidence that has passed scanning.");return;}
    setLines([...lines,{code:String(data.get("code")),amount_minor:amount,description,media_ids:[proof]}]);
    setAdding(false);setProof(undefined);setError("");
  }}>
    <label className="field">Reason<select name="code">{options(["DAMAGE","MISSING_ITEM","CLEANING","UNPAID_RENT","UTILITY_BALANCE","OTHER"])}</select></label>
    <Field label="Deduction description" name="description" maxLength={500} required/>
    <Field label={"Amount · "+row.currency} name="amount" inputMode="decimal" required/>
    <AgreementFile kind="TENANCY" workspaceId={scope.workspaceId} label="Deduction evidence" onFile={setProof}/>
    {error&&<p role="alert">{error}</p>}
    <Button type="submit" disabled={!proof}>Include deduction</Button>
    <Button variant="ghost" onClick={()=>{setAdding(false);setProof(undefined);setError("");}}>Discard item</Button>
  </form>:<>
   {lines.length<50&&total<row.amount_minor&&<Button variant="secondary" onClick={()=>setAdding(true)}>Add deduction</Button>}
   <Save key={JSON.stringify(lines)} scope={{...scope,target:row.id}} action="settlement" label="Propose settlement"
     body={()=>({deductions:lines})} confirm={"Personal workspace · "+lease.tenant_display_name+" · Deductions "+format(total)+" · Proposed return "+format(row.amount_minor-total)}>
     <p>Agreement {lease.agreement_id} · Deposit {row.id}</p>
   </Save>
  </>}
 </>;
}

function Notices({scope,lease}:Props){
 const query=useRecord<Notice[]>(scope,"notices");
 const [country,setCountry]=useState("NG");
 const [kind,setKind]=useState("GENERAL");
 const [file,setFile]=useState<string>();
 const [adding,setAdding]=useState(false);
 const templates=useQuery({queryKey:["notice-templates",scope.workspaceId,country,kind],enabled:/^[A-Z]{2}$/.test(country),
   queryFn:({signal})=>call<NoticeTemplate[]>("lease-templates",{...scope,country,kind},signal)});
 return <>
  <Problem value={query.error}/>
  {query.isLoading&&<p role="status">Loading notices…</p>}
  {query.data?.length===0&&<p>No notices have been recorded.</p>}
  {query.data?.map(row=><NoticeRecord key={row.id+"/"+row.status} scope={scope} row={row}/>)}
  {query.data&&lease.status!=="ENDED"&&<Save action="draft" scope={scope} label="Save notice draft" key={query.data.length}
   blocked={adding&&!file} done={()=>{setFile(undefined);setAdding(false);}}
   body={f=>({notice_type:kind,summary:text(f,"summary"),template_id:text(f,"template"),delivery_channel:f.get("channel"),
    requested_effective_date:text(f,"effective"),document_media_id:file})}>
   <h3>Draft a notice</h3>
   <label className="field">Notice type<select value={kind} onChange={e=>setKind(e.target.value)}>{options(noticeKinds)}</select></label>
   <Field label="Property country code" required pattern="[A-Z]{2}" maxLength={2} value={country} onChange={e=>setCountry(e.target.value.toUpperCase())}/>
   <Problem value={templates.error}/>
   <label className="field">Legal template<select name="template" key={kind+country}>
    <option value="">No template where policy allows</option>
    {templates.data?.map(t=><option key={t.id} value={t.id}>{t.title} · v{t.version_no} · Minimum {t.min_notice_days} days</option>)}
   </select></label>
   <label className="field">Notice summary<textarea name="summary" maxLength={2000} required/></label>
   <Field label="Requested effective date" name="effective" type="date"/>
   <label className="field">Delivery channel<select name="channel">{options(lease.customer_ref_id?channels:channels.slice(1))}</select></label>
   <AgreementFile workspaceId={scope.workspaceId} label="Notice document" kind="TENANCY" onFile={id=>{setAdding(true);setFile(id);}}/>
   {adding&&!file&&<Button variant="ghost" onClick={()=>setAdding(false)}>Continue without attachment</Button>}
  </Save>}
 </>;
}
function NoticeRecord({scope,row}:{scope:Scope;row:Notice}){
 const ctx={...scope,target:row.id};
 const [proof,setProof]=useState<string>();
 const [pending,setPending]=useState(false);
 return <article className="stack">
  <h3>{words(row.notice_type)} · {words(row.status)}</h3>
  <span>{words(row.issued_by)} · {words(row.delivery_channel)} · {row.id}</span>
  <p>{row.summary}</p>
  {row.document_media_id&&<p>Document · {row.document_media_id}</p>}
  {row.requested_effective_date&&<p>Requested · {row.requested_effective_date}</p>}
  {row.effective_date&&<p>Effective · {row.effective_date} · {row.policy_version}</p>}
  {row.issued_at&&<p>Issued · {display(row.issued_at)}</p>}
  {row.delivered_at&&<p>Delivered · {display(row.delivered_at)} {row.delivery_ref}</p>}
  {row.acknowledged_at&&<p>Acknowledged · {display(row.acknowledged_at)}</p>}
  {row.dispute_reason&&<p>Dispute · {row.dispute_reason}</p>}
  {row.failure_reason&&<p>Delivery failure · {row.failure_reason}</p>}
  {row.issued_by==="TENANT"&&row.status==="DELIVERED"&&<Save action="acknowledge" scope={ctx} label="Acknowledge notice" confirm="Confirm receipt of this tenant notice."/>}
  {row.issued_by==="OWNER"&&["DRAFT","DELIVERY_FAILED"].includes(row.status)&&<Save action="issue" scope={ctx} label="Issue notice"
    confirm="I reviewed this notice and authorise issue under the applicable policy.">
    <p>Policy sets the effective date on issue. Delivery is recorded separately.</p>
    {row.notice_type==="TERMINATION"&&<p role="alert">Issuing a termination notice can close an open renewal and start termination.</p>}
  </Save>}
  {row.status==="ISSUED"&&row.issued_by==="OWNER"&&(row.delivery_channel==="PLATFORM"?
    <p>Delivery is confirmed when the tenant views this notice in Marketplace.</p>:<>
   <Save action="delivery" scope={ctx} label="Record delivery" blocked={pending&&!proof}
    confirm="This notice reached the tenant." body={f=>({outcome:"DELIVERED",delivery_ref:text(f,"ref"),evidence_media_id:proof})}>
    <Field label="Delivery reference" name="ref" maxLength={200} required={!proof}/>
    <AgreementFile workspaceId={scope.workspaceId} label="Proof of service" kind="TENANCY" onFile={id=>{setPending(true);setProof(id);}}/>
    {pending&&!proof&&<Button variant="ghost" onClick={()=>setPending(false)}>Use reference only</Button>}
   </Save>
   <details><summary>Delivery failed</summary>
    <Save action="delivery" scope={ctx} label="Record delivery failure" body={f=>({outcome:"FAILED",failure_reason:text(f,"reason")})}>
     <Field label="Reason for failed delivery" name="reason" maxLength={500} required/>
    </Save>
   </details>
  </>)}
 </article>;
}
