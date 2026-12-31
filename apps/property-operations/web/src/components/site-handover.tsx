"use client";

import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {SiteReceipt,SiteCare,SiteDefects} from "@/lib/site-handover";
import type {ProjectPlace} from "@/lib/project-data";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

const price=(minor:number)=>"NGN "+Math.floor(minor/100).toLocaleString("en-NG")+"."+String(minor%100).padStart(2,"0");
const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const uuid="[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
type Target={workspaceId:string;propertyId:string;sourceId:string;reference:string};
type Entry=SiteReceipt["handover"]["outcome"]["lines"][number];
const names={close:"Accept handover",link:"Link aftercare",defect:"Report defect"};
type Task=keyof typeof names;
export function SiteHandover({target,company,place,back}:{target:Target;company:boolean;place:ProjectPlace;back:()=>void}){
 const [receipt,show]=useState<SiteReceipt>(),[items,issues]=useState<SiteDefects>(),[care,setCare]=useState<SiteCare>();
 const [task,choose]=useState<Task>(),[busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const [pages,move]=useState<(string|undefined)[]>([]),[milestone,attach]=useState(false);
 const [photo,display]=useState<{url:string;expires_at:string;name:string}>();
 const current=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const h=receipt?.handover,accepted=receipt?.acceptance_id;
 const bound={acceptance_id:accepted,digest:h?.digest};
 function start(action?:Task){choose(action);attach(false);display(undefined);fail(undefined);tell("");}
 useEffect(()=>{
  const ctrl=new AbortController();
  call<SiteReceipt>("project-handover",target,ctrl.signal).then(data=>{if(!ctrl.signal.aborted)show(data);}).catch(e=>{if(!ctrl.signal.aborted)fail(e);});
  return ()=>{ctrl.abort();current.current?.abort();};
 },[target]);
 useEffect(()=>{
  if(!photo)return;
  const timer=setTimeout(()=>display(undefined),Math.min(300000,Math.max(0,Date.parse(photo.expires_at)-Date.now())));
  return ()=>clearTimeout(timer);
 },[photo]);
 async function run(action:Task|"care"|"defects"|"photo",payload:object,trail?:(string|undefined)[],caption?:string){
  if(current.current)return;
  const ctrl=new AbortController();current.current=ctrl;
  const write=Object.hasOwn(names,action),key=JSON.stringify([action,payload]);
  if(write&&key!==intent.current.key)intent.current={key,id:v7()};
  work(true);fail(undefined);tell("");display(undefined);
  try{
   const body={...target,...payload,intent:write?intent.current.id:undefined};
   const fetchData=<T,>()=>call<T>("project-"+action,body,ctrl.signal);
   if(action==="photo"){
    const link=await fetchData<{url:string;expires_at:string}>();
    display({...link,name:caption!});
   }else if(action==="close"){
    show(await fetchData<SiteReceipt>());start();tell("Handover accepted. Project spending authority has closed.");
   }else if(action==="care"||action==="link"){
    setCare(await fetchData<SiteCare>());start();
   }else{
    issues(await fetchData<SiteDefects>());move(trail??[]);start();
    if(action==="defect")tell("Defect reported. Open the list to see other reports.");
   }
   if(write)intent.current={key:"",id:""};
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{current.current=null;work(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||busy||step)return;
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)||"").trim();
  if(task==="close")return run(task,{reason:v("reason"),digest:h!.digest,version:h!.version,approval_id:company?v("approval"):undefined,
   development_milestone:milestone?Object.fromEntries(["development","milestone","certification"].flatMap(k=>[[k+"_id",v(k)],[k+"_version",Number(v(k+"_version"))]])):undefined});
  if(task==="defect")return run(task,{...bound,issue:v("issue")});
  if(v("cleaning")===v("schedule"))return tell("Choose separate cleaning and preventive maintenance records.");
  return run(task,{...bound,cleaning_id:v("cleaning"),schedule_id:v("schedule")});
 }
 function evidence(l:Entry,i:number,e:FormEvent<HTMLFormElement>){
   e.preventDefault();
   const f=new FormData(e.currentTarget),phase=String(f.get("phase")),index=Number(f.get("number"))-1;
   run("photo",{request_id:l.request_id,booking_id:l.booking_id,report_digest:l.evidence_digest,phase,index},undefined,
    "Line "+(i+1)+" · "+words(phase)+" · Photo "+(index+1));
 }
 const read=(trail:(string|undefined)[])=>run("defects",{...bound,before:trail.at(-1)},trail);
 return <section className="stack">
  <div className="split"><h3>Project handover</h3><Button disabled={busy} variant="ghost" onClick={back}>Back to projects</Button></div>
  <p>Authority · {target.reference}</p>
  {!h&&!error&&<p role="status">Checking handover…</p>}
  {h&&<>
   <h3>{accepted?"Handover accepted":"Inspector approved"} · version {h.version}</h3>
   <p>{h.summary}</p><p>Contractor · {h.contractor_account_id}</p><p>Inspector · {h.inspector_account_id}</p>
   <strong>Independent finding</strong><p>{h.finding}</p>
   <div className="customer-row stack"><strong>Agreed supply total · {price(h.outcome.supply_total_minor)}</strong>
   <p>This amount records the agreed supply price. Payments and settlement are tracked separately.</p></div>
   <details><summary>Inspection references</summary><p>Contract · {h.outcome.contract_id}</p><p>Report · {h.id}</p>
   <p>Schedule digest · {h.outcome.schedule_digest}</p><p>Handover digest · {h.digest}</p>{h.outcome.design_digest&&<p>Design digest · {h.outcome.design_digest}</p>}</details>
   {h.outcome.lines.map((l,i)=><div key={l.line_id} className="customer-row stack">
    <strong>Line {i+1} · {price(l.amount_minor)}</strong><p>Request · {l.request_id}</p>
    {l.received_orders&&<p>Received orders · {l.received_orders}<br/>Consumed {l.consumed} · Waste {l.waste} · Loss {l.loss} · Returned {l.returned}</p>}
    {l.invoice_matches?.map(r=><details key={r.invoice_id}><summary>Invoice · {price(r.amount_minor)} · Quantity {r.quantity}</summary><p>{r.invoice_id}</p><p>Order · {r.order_id}</p><p>Receipt digest · {r.receipt_digest}</p></details>)}
    {l.hire&&<p>Usage · {l.hire.usage_minutes} minutes<br/>Deposit refunded · {price(l.hire.refunded_deposit_minor)}</p>}
    {l.workmanship&&<p>Warranty · {l.workmanship.warranty_id}<br/>{when(l.workmanship.starts_at)} – {when(l.workmanship.ends_at)}<br/>{l.workmanship.terms}</p>}
    {l.booking_id&&!accepted&&!task&&<form className="cluster" onSubmit={e=>evidence(l,i,e)}>
      <label className="field">Work phase<select name="phase"><option value="BEFORE">Before</option><option value="AFTER">After</option></select></label>
      <Field label="Photo number" name="number" type="number" min={1} max={8} required defaultValue={1}/>
      <Button disabled={busy} type="submit" variant="secondary">Request private photo</Button>
    </form>}
   </div>)}
   {photo&&<a href={photo.url} rel="noreferrer noopener" referrerPolicy="no-referrer" target="_blank">{photo.name} · Open before {when(photo.expires_at)}</a>}
   {accepted&&<><p>Accepted {when(receipt!.accepted_at!)} · {accepted}</p>
    {receipt?.development_milestone&&<p>Development · {receipt.development_milestone.development_id}<br/>Milestone · {receipt.development_milestone.milestone_id}<br/>Certification · {receipt.development_milestone.certification_id}</p>}
   </>}
   {!task&&<div className="cluster">
    {accepted?<>
     <Button disabled={busy} variant="secondary" onClick={()=>read([])}>View defects</Button>
     {place.report&&<Button disabled={busy} onClick={()=>start("defect")}>New defect</Button>}
     {place.care&&<Button disabled={busy} variant="secondary" onClick={()=>run("care",bound)}>View aftercare</Button>}
     {place.link&&!care&&<Button disabled={busy} onClick={()=>start("link")}>Connect aftercare</Button>}
    </>:place.decide&&<Button disabled={busy} onClick={()=>start("close")}>Review acceptance</Button>}
   </div>}
   {task&&<form className="stack" key={task} onSubmit={submit}>
    <h3>{names[task]}</h3>
    {task==="close"?<>
      <p>Acceptance closes spending authority and ends access to the private site photos. Check each line and the inspector’s finding first. This does not start a payment.</p>
      {company&&<>
       <Field label="Commercial expense approval" name="approval" required pattern={uuid}/>
       <label><input type="checkbox" checked={milestone} onChange={e=>attach(e.target.checked)}/> Attach a certified development milestone</label>
       {milestone&&["development","milestone","certification"].map(k=><div className="cluster" key={k}>
        <Field label={words(k)+" reference"} name={k} required pattern={uuid}/>
        <Field label={words(k)+" version"} name={k+"_version"} type="number" min={1} required/>
       </div>)}
      </>}
      <Field label="Acceptance reason" name="reason" minLength={3} maxLength={1000} required/>
    </>:task==="defect"?<Field label="Describe the defect" name="issue" minLength={3} maxLength={1500} required/>:<>
     <p>Choose existing work opened for this property after acceptance.</p>
     <Field label="Cleaning reference" name="cleaning" required pattern={uuid}/>
     <Field label="Preventive schedule reference" name="schedule" required pattern={uuid}/>
    </>}
    <label><input type="checkbox" required/> I confirm this handover action for the selected property.</label>
    <div className="cluster"><Button disabled={busy||step} type="submit">{names[task]}</Button>
     <Button variant="ghost" disabled={busy} onClick={()=>start()}>Cancel</Button></div>
   </form>}
  </>}
  <Problem value={error}/>{note&&<p role="status">{note}</p>}
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}
  {items&&!task&&<>
   <h3>Defects</h3>{!items.items.length&&<p>No reports on this page.</p>}
   {items.items.map(d=><div key={d.report.reference} className="customer-row stack"><strong>{words(d.state)} · version {d.version}</strong>
    <p>{d.report.issue}</p><p>{d.report.reference}</p>{d.remedy&&<p>Remedy · {d.remedy}</p>}{d.finding&&<p>Finding · {d.finding}</p>}</div>)}
   {!!pages.length&&<Button disabled={busy} variant="ghost" onClick={()=>read(pages.slice(0,-1))}>Newer defects</Button>}
   {items.items.length===100&&<Button disabled={busy} variant="secondary" onClick={()=>read([...pages,items.items.at(-1)?.report.reference])}>Older defects</Button>}
  </>}
  {care&&!task&&<>
   <h3>Aftercare</h3><p>Cleaning · {words(care.cleaning_state)} · {care.work.cleaning_id}</p>
   <p>Preventive work · {words(care.schedule_state)} · {care.work.schedule_id}</p>
   <p>Every {care.interval_days} days · Next due {care.next_due_on}</p>
   {care.latest_occurrence_id&&<p>Latest work · {care.latest_occurrence_id} · {care.latest_occurrence_state} · {care.latest_due_on}</p>}
  </>}
 </section>;
}
