"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import {type Booking,type StayCommand,type Extension,type Claim,type Job,transitions,stayWrites,jobKinds,turnoverStates} from "@/lib/stay-contracts";
import {toMinor} from "@/lib/service-charges";
import {money} from "./listing-market";
import {AgreementFile} from "./agreements";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Editor={command:StayCommand;choice:string;target?:Extension|Claim|Job};
const labels={status:"Confirm stay decision",extend:"Propose extension",answer:"Send decision",schedule:"Schedule job",progress:"Save job",damage:"Send damage claim",settle:"Confirm claim update"};
const tabs={extensions:"Extensions",jobs:"Turnover",claims:"Damage claims"};
type Tab=keyof typeof tabs;

export function StayDesk({workspaceId,row:r,refresh}:{workspaceId:string;row:Booking;refresh:()=>Promise<void>}){
 const ref={workspaceId,recordId:r.id,listingId:r.listing_id};
 const [panel,setPanel]=useState<Tab>();
 const [editor,setEditor]=useState<Editor>();
 const [busy,setBusy]=useState(false);
 const [notice,setNotice]=useState("");
 const query=useQuery({queryKey:["stays",workspaceId,r.id,r.version,panel],enabled:!!panel,
  queryFn:async({signal})=>panel==="claims"?{claims:await call<Claim[]>("stay-claims",ref,signal)}:
   panel==="jobs"?{jobs:await call<Job[]>("stay-jobs",ref,signal)}:{extensions:await call<Extension[]>("stay-extensions",ref,signal)}});
 const data=query.data;
 const available=jobKinds.options.filter(kind=>!data?.jobs?.some(j=>j.job_type===kind&&j.status!=="CANCELLED"));
 const price=(n:number)=>money(r.currency,n);
 function start(command:StayCommand,label:string,choice="",target?:Editor["target"]){
  return <Button key={label} variant="secondary" onClick={()=>{setEditor({command,choice,target});setNotice("");}}>{label}</Button>;
 }
 return <div className="stack">
  <dl className="lease-summary">
   <div><dt>Original stay</dt><dd>{price(r.total_minor)}</dd></div>
   <div><dt>Applied extensions</dt><dd>{price(r.extensions_total_minor)}</dd></div>
   <div><dt>Original payment reported</dt><dd>{price(r.paid_minor)} · {words(r.payment_collection)}</dd></div>
   <div><dt>Refund due</dt><dd>{price(r.refund_due_minor)}</dd></div>
   <div><dt>Refunded</dt><dd>{price(r.refunded_minor)} {r.refund_status&&words(r.refund_status)}</dd></div>
  </dl>
  {r.hold_expires_at&&<p>Hold expiry · {new Date(r.hold_expires_at).toLocaleString("en-NG")}</p>}
  {r.cancel_reason&&<p>{words(r.cancel_reason)}</p>}
  {r.guest_list?.map(g=><p key={g.id}>{g.display_name} · {g.primary?"Primary guest":"Guest"} · {words(g.verification_status)}</p>)}
  {notice&&<p role="status">{notice}</p>}
  {busy?<p role="status">Refreshing reservation…</p>:editor?<StayForm available={available} r={r} workspaceId={workspaceId} editor={editor} close={()=>setEditor(undefined)} done={async()=>{
   setEditor(undefined);setBusy(true);
   try{await refresh();if(panel)await query.refetch();setNotice("The service recorded your update.");}finally{setBusy(false);}
  }}/>:<>
   <div className="cluster">{transitions[r.status]?.map(v=>start("status",words(v),v))}</div>
   <div className="cluster">{(Object.keys(tabs) as Tab[]).map(t=><Button key={t} variant={panel===t?"primary":"ghost"} onClick={()=>setPanel(t)}>{tabs[t]}</Button>)}</div>
   {query.isFetching&&<p role="status">Loading stay records…</p>}
   <Problem value={query.error}/>{query.isError&&<Button onClick={()=>query.refetch()}>Reload stay records</Button>}
   {data?.extensions&&<>
    {r.status==="CHECKED_IN"&&start("extend","Offer a later checkout")}
    {!data.extensions.length&&<p>No extensions recorded.</p>}
    {data.extensions.map(e=><article key={e.id} className="panel stack">
     <strong>{e.previous_check_out} to {e.new_check_out} · {words(e.status)}</strong>
     <p>Requested by {words(e.requested_by)} · {money(e.currency,e.amount_minor)} · Paid {money(e.currency,e.paid_minor)}</p>
     {e.awaiting&&<p>Waiting for {words(e.awaiting)} by {new Date(e.respond_by).toLocaleString("en-NG")}</p>}
     {e.awaiting==="OWNER"&&e.status==="REQUESTED"&&<div className="cluster">{start("answer","Accept extension","ACCEPT",e)}{start("answer","Decline extension","DECLINE",e)}</div>}
    </article>)}
   </>}
   {data?.jobs&&<>
    {!["CANCELLED","NO_SHOW"].includes(r.status)&&(available.length?start("schedule","Add turnover job"):<p>All task types have been scheduled for this stay.</p>)}
    {!data.jobs.length&&<p>No turnover tasks recorded.</p>}
    {data.jobs.map(j=><article key={j.id} className="panel stack">
     <strong>{words(j.job_type)} · {words(j.status)}</strong>
     <p>{new Date(j.scheduled_for).toLocaleString("en-NG")} · {words(j.assignee_type)}</p><p>{j.notes}</p>
     {!!j.checklist.length&&<ul>{j.checklist.map((line,i)=><li key={i}>{line}</li>)}</ul>}
     {!["CANCELLED","COMPLETED"].includes(j.status)&&start("progress","Update task","",j)}
    </article>)}
   </>}
   {data?.claims&&<>
    {r.status==="CHECKED_OUT"&&start("damage","Report damage")}
    {!data.claims.length&&<p>No damage claims recorded.</p>}
    {data.claims.map(c=><article key={c.id} className="panel stack">
     <strong>{words(c.status)} · Claimed {money(c.currency,c.claimed_minor)}</strong>
     {c.items.map((item,i)=><p key={i}>{item.description} · {money(c.currency,item.amount_minor)}</p>)}
     {c.respond_by&&<p>Response deadline · {new Date(c.respond_by).toLocaleString("en-NG")}</p>}
     {c.guest_response_note&&<p>{c.guest_response_note}</p>}
     {c.awarded_minor!=null&&<p>Awarded {money(c.currency,c.awarded_minor)} · Paid {money(c.currency,c.paid_minor)}</p>}
     {["OPEN","GUEST_ACCEPTED","DISPUTED","RESPONSE_OVERDUE"].includes(c.status)&&start("settle","Withdraw claim","WITHDRAW",c)}
     {c.settlement==="OFF_PLATFORM"&&["GUEST_ACCEPTED","RESOLVED"].includes(c.status)&&start("settle","Record settlement","RECORD_SETTLEMENT",c)}
    </article>)}
   </>}
  </>}
 </div>;
}

function StayForm({r,workspaceId,editor,close,done,available}:{available:string[];r:Booking;workspaceId:string;editor:Editor;close:()=>void;done:()=>Promise<void>}){
 const {command:k,choice,target}=editor;
 const job=target&&"job_type" in target?target:undefined;
 const token=useRef({key:"",id:""});
 const [busy,setBusy]=useState(false);
 const [warning,warn]=useState("");
 const [error,setError]=useState<unknown>();
 const [assignee,assign]=useState("OWNER");
 const [status,setStatus]=useState(job?.status??"");
 const [files,attach]=useState<Record<number,string|undefined>>({});
 const [items,setItems]=useState([0]);
 const counter=useRef(0);
 const proof=k==="progress"&&status==="COMPLETED"&&!job?.evidence_media_ids?.length||choice==="RECORD_SETTLEMENT";
 const missing=proof&&!files[0]||k==="damage"&&items.some(i=>!files[i]);
 const onFile=(i:number)=>(id?:string)=>attach(v=>({...v,[i]:id}));
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(busy||missing)return;
  warn("");setError(undefined);
  const fields=new FormData(e.currentTarget);
  const read=(k:string)=>String(fields.get(k)??"").trim();
  const reason_code=read("reason").toUpperCase().replace(/ +/g,"_")||undefined;
  const notes=read("notes")||undefined;
  const checklist=read("list").split("\n").map(v=>v.trim()).filter(Boolean);
  const evidence_media_ids=files[0]?[files[0]]:undefined;
  const input={
   status:{action:choice,reason_code,access_grant_ref:read("grant")||undefined},
   extend:{new_check_out:read("date")},
   answer:{decision:choice,reason_code},
   schedule:{job_type:read("job"),scheduled_for:read("when")?new Date(read("when")).toISOString():undefined,
    assignee_type:assignee,assignee_ref_id:read("assignee")||undefined,checklist,notes},
   progress:{status,notes,checklist,evidence_media_ids},
   settle:{action:choice,evidence_media_ids},
   damage:{items:items.map(i=>({description:read("description"+i),amount_minor:toMinor(read("amount"+i),r.currency),media_ids:[files[i]]}))}
  }[k];
  const result=stayWrites[k].safeParse(input);
  if(!result.success)return warn("Check the amount, dates, reason code, reference and photo evidence.");
  if(k==="extend"&&read("date")<=r.check_out)return warn("Choose a date after the current checkout.");
  const payload={workspaceId,recordId:r.id,listingId:r.listing_id,child:target?.id,version:target?.version??r.version,draft:result.data};
  const key=JSON.stringify(payload);
  if(token.current.key!==key)token.current={key,id:crypto.randomUUID()};
  setBusy(true);
  try{await call("stay-"+k,{...payload,intent:token.current.id});await done();}
  catch(err){setError(err);}finally{setBusy(false);}
 }
 return <form className="stack" onSubmit={submit}><fieldset disabled={busy} className="stack">
  <h3>{choice?words(choice):labels[k]}</h3>
  <p>Personal workspace · {r.check_in} to {r.check_out} · {r.guests} guests</p>
  {choice==="CANCEL"&&<p>Owner cancellation releases the booking and makes the full amount paid refundable. Recorded payment · {money(r.currency,r.paid_minor)}. Check the refund status for settlement.</p>}
  {choice==="NO_SHOW"&&<p>Use this only after the arrival date. The service applies its cancellation policy.</p>}
  {choice==="CHECK_OUT"&&<p>Checkout closes open extensions and schedules a cleaning task.</p>}
  {choice==="CHECK_IN"&&<Field name="grant" label="Access grant ID (optional)"/>}
  {["CANCEL","DECLINE"].includes(choice)&&<Field name="reason" label="Reason code" placeholder="UNAVAILABLE" maxLength={64} required/>}
  {k==="extend"&&<><Field name="date" type="date" label="Proposed checkout" min={r.check_out} required/>
   <p>The guest must agree to the added nights. The service checks price and availability.</p></>}
  {target&&"new_check_out" in target&&<p>{target.new_check_out} · {money(target.currency,target.amount_minor)} · {words(target.payment_collection)}</p>}
  {target&&"claimed_minor" in target&&<p>{money(target.currency,target.claimed_minor)} claimed · {words(target.status)}. Record only a payment already made outside Ownesto.</p>}
  {k==="schedule"&&<>
   <label className="field">Task<select name="job">{available.map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
   <Field name="when" label="Scheduled time (device time)" type="datetime-local" required/>
   <label className="field">Assigned to<select value={assignee} onChange={e=>assign(e.target.value)}>
    {["OWNER","MANAGER","ARTISAN"].map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
   {assignee!=="OWNER"&&<Field name="assignee" label={assignee==="MANAGER"?"Manager assignment ID":"Artisan job ID"} required/>}
  </>}
  {job&&<label className="field">Task status<select value={status} onChange={e=>setStatus(e.target.value)}>
   {turnoverStates.options.map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>}
  {(k==="schedule"||job)&&<>
   <label className="field">Checklist, one item per line<textarea name="list" rows={4} defaultValue={job?.checklist.join("\n")}/></label>
   <Field name="notes" label="Task notes" defaultValue={job?.notes??""} maxLength={2000}/>
  </>}
  {(job||choice==="RECORD_SETTLEMENT")&&<AgreementFile workspaceId={workspaceId} kind={job?"STAY_PHOTO":"STAY_RECEIPT"} label={job?"Task photo":"Settlement receipt"} onFile={onFile(0)}/>}
  {k==="damage"&&<>
   {items.map((id,i)=><div className="panel stack" key={id}>
    <Field name={"description"+id} label={"Damage item "+(i+1)} required maxLength={500}/>
    <Field name={"amount"+id} label={"Claim amount ("+r.currency+")"} inputMode="decimal" required/>
    <AgreementFile workspaceId={workspaceId} kind="STAY_PHOTO" label="Damage photo" onFile={onFile(id)}/>
    {items.length>1&&<Button variant="ghost" onClick={()=>setItems(items.filter(v=>v!==id))}>Remove item</Button>}
   </div>)}
   {items.length<30&&<Button variant="secondary" onClick={()=>setItems([...items,++counter.current])}>Add damage item</Button>}
  </>}
  <label><input type="checkbox" required/> I reviewed this action for the selected reservation.</label>
  {warning&&<p role="alert">{warning}</p>}<Problem value={error}/>
  <div className="cluster"><Button type="submit" disabled={missing}>{busy?"Saving…":labels[k]}</Button>
   <Button variant="ghost" onClick={close}>Back to reservation</Button></div>
 </fieldset></form>;
}
