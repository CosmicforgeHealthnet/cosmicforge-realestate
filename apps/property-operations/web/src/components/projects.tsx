"use client";

import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {ProjectPayments} from "./project-payments";
import {SiteHandover} from "./site-handover";
import {HardHat} from "lucide-react";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import type {ProjectGrant,ProjectPage,ProjectPlace,Schedule} from "@/lib/project-data";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

const label=(p:ProjectPlace)=>p.name||"Property · "+p.source_property_id.slice(-8);
const identifier="[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
const price=(minor:number)=>"NGN "+Math.floor(minor/100).toLocaleString("en-NG")+"."+String(minor%100).padStart(2,"0");
const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const actions={propose:"Propose project",approve:"Approve ceiling",revoke:"Revoke authority","accept-schedule":"Approve schedule"};
type Task=keyof typeof actions;
export function Projects({workspace:w}:{workspace:Workspace}){
 const [pages,move]=useState<string[]>([]),[place,select]=useState<ProjectPlace>();
 const after=pages.at(-1),workspaceId=w.id;
 const list=useQuery({queryKey:["project-places",workspaceId,after],enabled:!place,gcTime:0,
   queryFn:({signal})=>call<ProjectPage>("project-places",{workspaceId,after},signal)});
 if(place?.property_id)return <ProjectDesk key={place.property_id} place={place} w={w} back={()=>select(undefined)}/>;
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">{w.name}</p><h2>Construction projects</h2></div>
    <Button variant="secondary" disabled={list.isFetching} onClick={()=>list.refetch()}>Refresh properties</Button></div>
  <p>Choose the site for your project. Set a spending ceiling, name the contractor and review the independent inspector’s bill of quantities.</p>
  {list.isError?<Problem value={list.error}/>:!list.data?<p role="status">Finding project sites…</p>:<>
   {!list.data.items.length&&<p>No properties with project access on this page.</p>}
   {list.data.items.map(p=><div key={p.source_property_id} className="split customer-row">
     <div><h3><HardHat size={18} aria-hidden/> {label(p)}</h3><p className="caption muted">{p.source_property_id}</p></div>
     {p.property_id?<Button variant="secondary" aria-label={"Projects at "+label(p)} onClick={()=>select(p)}>Open site</Button>:<p>First register the verified property in this workspace.</p>}
   </div>)}
   <div className="cluster">
    {after&&<Button variant="ghost" onClick={()=>move(pages.slice(0,-1))}>Previous properties</Button>}
    {list.data.next_cursor&&<Button variant="secondary" onClick={()=>move([...pages,list.data.next_cursor!])}>More properties</Button>}
   </div>
  </>}
 </section>;
}
function ProjectDesk({place:p,w,back}:{place:ProjectPlace;w:Workspace;back:()=>void}){
 const [pay,payments]=useState(false);
 const [site,open]=useState<{workspaceId:string;propertyId:string;sourceId:string;reference:string}>();
 const [g,show]=useState<ProjectGrant>(),[s,review]=useState<Schedule>(),[task,choose]=useState<Task>();
 const [error,fail]=useState<unknown>(),[note,tell]=useState(""),[busy,work]=useState(false),[accepted,record]=useState("");
 const company=w.kind==="BUSINESS",pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 useEffect(()=>()=>pending.current?.abort(),[]);
 function start(t?:Task){choose(t);fail(undefined);tell("");}
 async function run(action:Task|"read"|"schedule",payload:object){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const write=action!=="read"&&action!=="schedule",key=JSON.stringify([action,payload]);
  if(write&&key!==intent.current.key)intent.current={key,id:v7()};
  work(true);fail(undefined);tell("");
  try{
   const data=await call<ProjectGrant|Schedule>("project-"+action,{workspaceId:w.id,propertyId:p.property_id,sourceId:p.source_property_id,...payload,
    intent:write?intent.current.id:undefined},ctrl.signal);
   if(ctrl.signal.aborted)return;
   if("grant" in data){
    if(data.grant.digest!==g?.digest){review(undefined);tell("Authority changed. Refresh the project before reviewing the schedule.");return;}
    review(data);
    if(write){record(data.digest);tell("Schedule approved. Payments require separate authorisation.");}
   }else{show(data);review(undefined);record("");}
   choose(undefined);intent.current={key:"",id:""};
  }catch(e){if(!ctrl.signal.aborted){fail(e);if(action==="schedule")review(undefined);}}
  finally{pending.current=null;work(false);}
 }
 function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||busy||step)return;
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)||"").trim();
  if(task==="propose"){
    const [whole,fraction=""]=v("amount").split("."),budget=Number(whole+fraction.padEnd(2,"0"));
    const contractor=v("contractor"),inspector=v("inspector"),org=v("company");
    if(new Set([contractor,inspector,org]).size<3)return tell("Use different references for the contractor, company and inspector.");
    if(!!v("design")!==!!v("report"))return tell("Include both the appointment and design report references.");
    if(!Number.isSafeInteger(budget)||budget<=0||budget>9000000000000000)return tell("Enter a positive amount up to NGN 90 trillion.");
    if(!(Date.parse(v("expiry"))>Date.now()))return tell("Choose a future expiry.");
    return run(task,{proposal:{scope:v("scope"),budget_minor:budget,currency:"NGN",expires_at:new Date(v("expiry")).toISOString(),
     contractor_account_id:contractor,inspector_account_id:inspector,contractor_company_id:org||undefined,
     design_appointment_id:v("design")||undefined,design_report_id:v("report")||undefined,
     budget_id:v("budget")||undefined,budget_line_no:company?Number(v("line")):undefined}});
  }
  if(!g)return;
  const bill=task==="accept-schedule"?s:null;
  return run(task,{reference:g.id,digest:bill?.digest??g.digest,version:bill?.boq_version??g.version,reason:v("reason"),approval_id:v("approval")||undefined});
 }
 const idField=(name:string,text:string,required=true)=><Field name={name} label={text} required={required} pattern={identifier} autoComplete="off"/>;
 const [now,tick]=useState(Date.now);
 useEffect(()=>{const timer=setInterval(()=>tick(Date.now()),15000);return ()=>clearInterval(timer);},[]);
 const active=g&&Date.parse(g.expires_at)>now;
 const handover=(reference:string)=>{start();show(undefined);review(undefined);record("");open({workspaceId:w.id,propertyId:p.property_id!,sourceId:p.source_property_id,reference});};
 if(g&&pay)return <section className="panel stack customer"><ProjectPayments workspace={w} place={p} grant={g} back={()=>payments(false)}/></section>;
 if(site)return <section className="panel stack customer"><p className="caption muted">{w.name} · {label(p)}</p><SiteHandover target={site} company={company} place={p} back={()=>open(undefined)}/></section>;
 return <section className="panel stack customer">
  <p className="caption muted">{w.name} · Construction projects</p>
  <div className="split"><h2>{label(p)}</h2><Button disabled={busy} variant="ghost" onClick={back}>Change site</Button></div>
  {!g&&!task&&<>
   <form className="stack" onSubmit={e=>{e.preventDefault();const reference=String(new FormData(e.currentTarget).get("reference"));
     if((e.nativeEvent as SubmitEvent).submitter?.getAttribute("name")==="receipt")handover(reference);else run("read",{reference});}}>
    {idField("reference","Project authority reference")}
    <Button disabled={busy} variant="secondary" type="submit">Open project</Button>
    <Button disabled={busy} name="receipt" variant="ghost" type="submit">Find handover by reference</Button>
   </form>
   {p.create&&<Button disabled={busy} onClick={()=>start("propose")}>New project</Button>}
  </>}
  {g&&<>
   <div className="split"><h3>{g.scope}</h3><strong>{words(g.state)} · version {g.version}</strong></div>
   <div className="customer-row stack"><span>Spending ceiling</span><strong>{price(g.budget_minor)}</strong><span>Expires {when(g.expires_at)}</span></div>
   <p>Keep this authority reference to reopen the project.</p><strong>{g.id}</strong>
   <details><summary>Project, contract and approval references</summary><p>Project · {g.project_id}</p><p>Contract · {g.contract_id}</p>
   {!g.approval_id.startsWith("00000000-0000-")&&<p>Approval · {g.approval_id}</p>}<p>Decision digest · {g.digest}</p></details>
   <p>Contractor · {g.contractor_account_id}</p>{g.contractor_company_id&&<p>Contracting company · {g.contractor_company_id}</p>}
   <p>Independent inspector · {g.inspector_account_id}</p>
   {g.design_appointment_id&&<p>Design appointment · {g.design_appointment_id}<br/>Design digest · {g.design_digest}</p>}
   {!task&&<div className="cluster">
    {p.decide&&g.state==="PENDING"&&active&&<Button disabled={busy} onClick={()=>start("approve")}>Review ceiling</Button>}
    {g.state==="APPROVED"&&active&&<Button disabled={busy} onClick={()=>run("schedule",{reference:g.id})}>Review bill of quantities</Button>}
    {g.state==="APPROVED"&&<Button disabled={busy} variant="secondary" onClick={()=>payments(true)}>Project payments</Button>}
    {g.state==="APPROVED"&&<Button disabled={busy} variant="secondary" onClick={()=>handover(g.id)}>Review handover</Button>}
    {p.decide&&g.state!=="REVOKED"&&<Button disabled={busy} variant="secondary" onClick={()=>start("revoke")}>Revoke authority</Button>}
    <Button variant="ghost" disabled={busy} onClick={()=>run("read",{reference:g.id})}>Refresh project</Button>
    <Button variant="ghost" disabled={busy} onClick={()=>{start();show(undefined);review(undefined);record("");}}>Other project</Button>
   </div>}
  </>}
  {s&&task!=="revoke"&&<>
    <h3>Bill of quantities · version {s.boq_version}</h3>
    {s.variation&&<p>Variation · {s.variation.reason}<br/>Earlier schedule · {s.variation.previous_digest}</p>}
    {s.lines.map((l,i)=><div className="customer-row stack" key={l.id}><h4>{i+1}. {words(l.kind)} · {l.specification}</h4>
     <p>{l.quantity} {l.unit} · Up to {price(l.ceiling_minor)}{l.invoice_required?" · Invoice required":""}</p>
     {l.equipment&&<p>Equipment {l.equipment.equipment_id} · version {l.equipment.listing_version}<br/>{when(l.equipment.starts_at)} – {when(l.equipment.deadline)}<br/>Rental deposit {price(l.equipment.rental_deposit_minor)} · Tax {price(l.equipment.rental_tax_minor)}</p>}
    </div>)}
    <strong>Scheduled ceiling · {price(s.lines.reduce((a,l)=>a+l.ceiling_minor,0))}</strong><p>Schedule digest · {s.digest}</p>
    {!task&&p.decide&&accepted!==s.digest&&<Button disabled={busy} onClick={()=>start("accept-schedule")}>Review schedule approval</Button>}
  </>}
  {task&&<form key={task} className="stack" onSubmit={submit}>
   <h3>{actions[task]}</h3>
   {task==="propose"?<>
    <p>Current identity and verified ownership are required. Co-owners may need to consent.</p>
    <Field name="scope" label="Scope of work" required minLength={3} maxLength={1500}/>
    {idField("contractor","Contractor account")}{idField("inspector","Independent inspector account")}{idField("company","Contractor company (optional)",false)}
    <Field name="amount" label="Spending ceiling (NGN)" inputMode="decimal" pattern="[0-9]{1,14}([.][0-9]{1,2})?" required/>
    <Field name="expiry" label="Authority ends (local time)" type="datetime-local" required/>
    {company&&<>{idField("budget","Active budget reference")}<Field type="number" label="Budget line" name="line" min={1} required/></>}
    <details><summary>Attach an accepted design</summary>{idField("design","Design appointment",false)}{idField("report","Design report",false)}</details>
   </>:<>
    {company&&task!=="revoke"&&idField("approval","Commercial expense approval")}
    <Field name="reason" label="Decision reason" minLength={3} maxLength={1000} required/>
   </>}
   <p>{task==="revoke"?"Existing commitments may remain after revocation.":task==="approve"?"Approval commits the ceiling. Payment requires a separate decision.":task==="propose"?"The proposal requires a separate approval.":"This approves the displayed schedule. No payment will be started."}</p>
   <label><input type="checkbox" required/> I have checked the project and confirm this action.</label>
   <div className="cluster"><Button type="submit" disabled={busy||step}>{actions[task]}</Button>
    <Button disabled={busy} variant="ghost" onClick={()=>start()}>Cancel</Button></div>
  </form>}
  {busy&&<p role="status">Checking project authority…</p>}<Problem value={error}/>{note&&<p role="status">{note}</p>}
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}
 </section>;
}
