"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {ManagementProposal as Proposal,ManagementAssignment as Assignment,ManagerActivity,ManagerDecision,ManagerPage} from "@/lib/management-data";
import type {PersonalProperty} from "@/lib/portfolio-contracts";
import {ManagerOversight} from "./manager-oversight";
import {ManagerDirectory} from "./manager-directory";
import {managerRoles} from "@/lib/owner-grants";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {money} from "./listing-market";
import {Button,Field,Problem} from "./ui";

const labels={propose:"New proposal",withdraw:"Withdraw proposal",assign:"Create assignment",edit:"Change authority",revoke:"Revoke assignment",
 suspend:"Suspend access",resume:"Resume access",approve:"Approve action",reject:"Reject action"};
type Task=keyof typeof labels;
type Screen="assignments"|"properties"|"proposals"|"approvals"|"record"|"activity";
const options=(items:readonly string[])=>items.map(v=><option key={v} value={v}>{words(v)}</option>);
const dated=(t:string)=>new Date(t).toLocaleString("en-NG");
function Fee({row:r}:{row:Proposal}){
 return <p>{words(r.fee_type)} {r.fee_bps!=null?(r.fee_bps/100).toFixed(2)+"%":r.fee_currency&&r.fee_amount_minor!=null?money(r.fee_currency,r.fee_amount_minor):""}</p>;
}
function Limits({value:p}:{value:Assignment["permissions"]}){
 return <div className="stack"><strong>Permission version {p.version_no} · {dated(p.created_at)}</strong>
 <p>Per job · {money(p.currency,p.spend_limit_minor)}<br/>Emergency · {money(p.currency,p.emergency_limit_minor)} · {words(p.emergency_rule)}
 <br/>Monthly cap · {p.period_limit_minor==null?"No additional monthly limit":money(p.currency,p.period_limit_minor)}</p>
 <p>{p.capabilities.join(" · ")}</p></div>;
}
function Review({value:v}:{value:ManagerDecision}){
 return <><h3>{words(v.action)} · {words(v.state)}</h3><p>{v.summary}</p>
  {v.amount_minor!=null&&v.currency&&<strong>{money(v.currency,v.amount_minor)}</strong>}
  <p>Assignment · {v.assignment_id}<br/>Manager · {v.manager_ref_id}<br/>Expires {dated(v.expires_at)}</p>
  <dl>{Object.entries(v.payload).map(([k,item])=><div key={k}><dt>{words(k.toUpperCase())}</dt><dd>{typeof item==="string"?item:JSON.stringify(item)}</dd></div>)}</dl>
  <p>Action digest · {v.digest}</p></>;
}
export function Managers({workspaceId}:{workspaceId:string}){
 const [finding,find]=useState(false),[oversight,reviewWork]=useState<"reports"|"feedback">();
 const [screen,navigate]=useState<Screen>("assignments"),[pages,move]=useState<string[]>([]),[site,pick]=useState<PersonalProperty>();
 const [record,select]=useState<Assignment>(),[proposal,choose]=useState<Proposal>(),[decision,review]=useState<ManagerDecision>(),[task,edit]=useState<Task>();
 const [role,setRole]=useState<keyof typeof managerRoles>("INSPECTION_ONLY"),[fee,setFee]=useState("NONE");
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const attempt=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId},cursor=pages.at(-1),config={retry:false,refetchOnWindowFocus:false,gcTime:0};
 const results=useQuery({...config,queryKey:["manager-office",workspaceId,screen,site?.id,record?.id,cursor],enabled:!task&&!finding&&!oversight,queryFn:async({signal})=>{
   const propertyId=site?.id,assignmentId=record?.id;
   switch(screen){
    case "assignments":return {assignments:await call<ManagerPage<Assignment>>("managers-assignments",{...scope,cursor},signal)};
    case "properties":return {properties:await call<{items:PersonalProperty[];next_cursor:string|null}>("owner-properties",{...scope,cursor},signal)};
    case "proposals":return {offers:await call<ManagerPage<Proposal>>("managers-proposals",{...scope,propertyId},signal)};
    case "approvals":return {requests:await call<ManagerDecision[]>("managers-approvals",{...scope,propertyId},signal)};
    case "record":return {detail:await call<Assignment>("managers-assignment",{...scope,assignmentId},signal)};
    case "activity":return {activity:await call<ManagerPage<ManagerActivity>>("managers-activity",{...scope,assignmentId,cursor},signal)};
   }
 }});
 const data=results.isError||results.isFetching?undefined:results.data;
 const next=data?.assignments?.next??data?.properties?.next_cursor??data?.activity?.next;
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 function begin(action?:Task,p?:Proposal,d?:ManagerDecision){
   edit(action);choose(p);review(d);setRole("INSPECTION_ONLY");setFee("NONE");tell("");fail(undefined);
   if(data?.detail)select(data.detail);
 }
 function go(to:Screen,history:string[]=[]){navigate(to);move(history);edit(undefined);fail(undefined);tell("");}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||pending.current)return;
  const f=new FormData(e.currentTarget),v=(name:string)=>String(f.get(name)??"").trim(),n=(name:string)=>Number(v(name));
  const capabilities=f.getAll("capability").map(String),propertyId=site?.id;
  let action:string="managers-"+task;
  const payload:Record<string,unknown>={...scope};
  if(task==="propose"||task==="assign"||task==="edit"){
   if(!capabilities.length)return tell("Select at least one responsibility.");
  }
  if(task==="propose"){
   payload.input={property_id:propertyId,manager_domain:v("domain"),manager_ref_id:v("ref"),manager_display_name:v("name"),role_type:role,
    capabilities,fee_type:fee,fee_bps:fee==="PERCENT_OF_RENT"?n("bps"):undefined,fee_amount_minor:v("amount")?n("amount"):undefined,
    fee_currency:v("currency").toUpperCase()||undefined,message:v("message")||undefined,expires_in_days:n("days")};
  }else if(decision){
   action="managers-decide";Object.assign(payload,{propertyId,requestId:decision.id,digest:decision.digest,input:{decision:task.toUpperCase(),version:decision.version,note:v("note")||undefined}});
  }else if(task==="withdraw"){
   Object.assign(payload,{propertyId,proposalId:proposal!.id});
  }else if(task==="assign"||task==="edit"){
   if(n("emergency")>n("spend"))return tell("Emergency authority cannot exceed the per-job limit.");
   const terms={capabilities,spend_limit_minor:n("spend"),emergency_limit_minor:n("emergency"),period_limit_minor:v("period")?n("period"):undefined,
    emergency_rule:v("rule"),report_schedule:v("schedule"),ends_at:v("end")?new Date(v("end")).toISOString():undefined};
   if(task==="assign")Object.assign(payload,{propertyId,proposalId:proposal!.id,input:{...terms,proposal_id:proposal!.id,currency:v("currency").toUpperCase(),starts_at:new Date(v("start")).toISOString()}});
   else Object.assign(payload,{assignmentId:record!.id,version:record!.version,input:terms});
  }else Object.assign(payload,{assignmentId:record!.id,version:record!.version,input:{reason_code:v("reason"),note:v("note")||undefined}});
  const key=JSON.stringify([action,payload]);if(key!==attempt.current.key)attempt.current={key,id:v7()};
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");
  try{
   const result=await call<Proposal|Assignment|ManagerDecision>(action,{...payload,intent:attempt.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   attempt.current={key:"",id:""};begin();
   if("permissions" in result){select(result);go("record");}
   tell(("state" in result?"Decision · "+words(result.state):result.manager_display_name+" · "+words(result.status)));
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{pending.current=null;work(false);}
 }
 const detail=data?.detail,p=task==="edit"?record?.permissions:undefined;
 const available=task==="assign"?proposal!.capabilities:managerRoles[task==="edit"?record!.role_type:role];
 const selected=p?.capabilities??proposal?.capabilities??[];
 if(oversight==="reports"&&site)return <ManagerOversight type="reports" title={site.title} propertyId={site.id} workspaceId={workspaceId} back={()=>reviewWork(undefined)}/>;
 if(oversight==="feedback"&&record)return <ManagerOversight type="feedback" title={record.manager_display_name} assignmentId={record.id} workspaceId={workspaceId} back={()=>reviewWork(undefined)}/>;
 if(finding)return <ManagerDirectory workspaceId={workspaceId} back={()=>{find(false);go("assignments");}}/>;
 return <section className="panel stack">
  {!task&&<>
   <div className="cluster">
    <Button data-manager-step="pm-find" variant="secondary" onClick={()=>find(true)}>Find a manager</Button>
    <Button variant={screen==="assignments"?"primary":"secondary"} onClick={()=>{pick(undefined);go("assignments");}}>Assignments</Button>
    <Button data-manager-step="pm-sites" variant="secondary" onClick={()=>{pick(undefined);go("properties");}}>Choose property</Button>
    <Button variant="ghost" disabled={results.isFetching} onClick={()=>results.refetch()}>Refresh</Button>
   </div>
   {site&&(screen==="proposals"||screen==="approvals")&&<>
    <h2>{site.title}</h2><p>{site.id}</p>
    <div className="cluster"><Button variant="secondary" onClick={()=>go("proposals")}>Proposals</Button>
    <Button variant="secondary" onClick={()=>go("approvals")}>Manager approvals</Button><Button data-manager-step="pm-reports" variant="secondary" onClick={()=>reviewWork("reports")}>Manager reports</Button></div>
   </>}
   {results.isFetching?<p role="status">Loading management records…</p>:results.isError?<Problem value={results.error}/>:<>
    {data?.assignments&&<>
     <h2>Management assignments</h2><p>Choose a property to propose a mandate or review a manager’s requests.</p>
     {!data.assignments.items.length&&<p>No assignments to display.</p>}
     {data.assignments.items.map(v=><div className="customer-row split" key={v.id}>
       <div><h3>{v.manager_display_name} · {words(v.status)}</h3><p>{words(v.role_type)} · {dated(v.ends_at)}<br/>Property · {v.property_id}</p></div>
       <Button variant="secondary" onClick={()=>{select(v);go("record");}}>Review {v.manager_display_name}</Button></div>)}
    </>}
    {data?.properties&&<>
     <h2>Select a property</h2>
     {!data.properties.items.length&&<p>Register a property to propose management.</p>}
     {data.properties.items.map(s=><div key={s.id} className="customer-row split"><p>{s.id}</p><Button data-manager-step="pm-site" variant="secondary" onClick={()=>{pick(s);go("proposals");}}>Manage {s.title}</Button></div>)}
    </>}
    {data?.offers&&<>
     <div><Button onClick={()=>begin("propose")}>New proposal</Button></div>
     {!data.offers.items.length&&<p>No proposals for this property.</p>}
     {data.offers.items.map(v=><article className="customer-row stack" key={v.id}>
      <h3>{v.manager_display_name} · {words(v.status)}</h3><p>{words(v.role_type)} · {v.manager_ref_id}</p>
      <Fee row={v}/><p>{v.message}</p><p>{v.capabilities.join(" · ")}</p><p>Expires {dated(v.expires_at)}</p>
      {v.status==="SUBMITTED"&&<div className="cluster"><Button onClick={()=>begin("assign",v)}>Create assignment</Button>
      <Button variant="secondary" onClick={()=>begin("withdraw",v)}>Withdraw proposal</Button></div>}
     </article>)}
    </>}
    {data?.requests&&<>
     {!data.requests.length&&<p>No manager approval requests for this property.</p>}
     {data.requests.map(v=><article key={v.id} className="customer-row stack"><Review value={v}/>
      {v.state==="PENDING"&&<div className="cluster"><Button onClick={()=>begin("approve",undefined,v)}>Approve action</Button>
      <Button variant="secondary" onClick={()=>begin("reject",undefined,v)}>Reject action</Button></div>}</article>)}
    </>}
    {detail&&<>
     <h2>{detail.manager_display_name} · {words(detail.status)}</h2>
     <p>{words(detail.role_type)} · {detail.manager_domain} · {detail.manager_ref_id}</p>
     <p>Assignment · {detail.id}<br/>Property · {detail.property_id}</p>
     <p>{dated(detail.starts_at)} – {dated(detail.ends_at)} · {words(detail.report_schedule)} reporting</p>
     {detail.status==="PROPOSED"&&<p>Waiting for the manager to respond. Delegated access is inactive.</p>}
     {detail.revoke_reason&&<p>Revocation · {words(detail.revoke_reason)}</p>}
     <Limits value={detail.permissions}/>
     <details><summary>Permission history</summary>{detail.permission_history.map(v=><Limits key={v.version_no} value={v}/>)}</details>
     <div className="cluster"><Button variant="secondary" onClick={()=>go("activity")}>Assignment activity</Button>
      {!["PROPOSED","DECLINED"].includes(detail.status)&&detail.manager_domain==="property-manager"&&<Button variant="secondary" onClick={()=>{select(detail);reviewWork("feedback");}}>Rate or report manager</Button>}
      {!!detail.allowed_next_statuses.length&&<Button onClick={()=>begin("edit")}>Change authority</Button>}
      {detail.allowed_next_statuses.includes("SUSPENDED")&&<Button variant="secondary" onClick={()=>begin("suspend")}>Suspend access</Button>}
      {detail.status==="SUSPENDED"&&detail.allowed_next_statuses.includes("ACTIVE")&&<Button onClick={()=>begin("resume")}>Resume access</Button>}
      {detail.allowed_next_statuses.includes(detail.status==="PROPOSED"?"TERMINATED":"REVOKED")&&<Button variant="secondary" onClick={()=>begin("revoke")}>Revoke assignment</Button>}
     </div>
    </>}
    {data?.activity&&<>
     <h2>{record?.manager_display_name} · Activity</h2><Button variant="ghost" onClick={()=>go("record")}>Assignment details</Button>
     {!data.activity.items.length&&<p>No recorded activity.</p>}
     {data.activity.items.map(v=><article className="customer-row stack" key={v.id}><h3>{words(v.activity_type)}</h3>
      <p>{dated(v.occurred_at)} · {v.ref_service} · {v.ref_id}</p><p>{v.summary}</p></article>)}
    </>}
    <div className="cluster">{!!pages.length&&<Button variant="secondary" onClick={()=>move(pages.slice(0,-1))}>Previous page</Button>}
    {next&&<Button variant="secondary" onClick={()=>move([...pages,next])}>Next page</Button>}</div>
   </>}
  </>}
  {task&&<>
   <h2>{labels[task]}</h2>
   {screen==="record"&&record?<><p>{record.manager_display_name} · {record.id}<br/>Property · {record.property_id}</p><Limits value={record.permissions}/></>:<p>{site?.title} · {site?.id}</p>}
   {proposal&&<><p>{proposal.manager_display_name} · {words(proposal.role_type)}<br/>{proposal.manager_ref_id}</p><Fee row={proposal}/></>}
   <form onSubmit={submit}><fieldset disabled={busy} className="stack">
    {task==="propose"&&<>
     <p>Use the exact manager or organisation reference supplied by the recipient.</p>
     <label className="field">Recipient type<select name="domain"><option value="property-manager">Property manager</option><option value="business-operations">Company</option></select></label>
     <Field required label="Recipient reference" name="ref" maxLength={36}/><Field required label="Manager name" name="name" maxLength={160}/>
     <label className="field">Management role<select value={role} onChange={e=>setRole(e.target.value as typeof role)}>{options(Object.keys(managerRoles))}</select></label>
     <label className="field">Fee terms<select value={fee} onChange={e=>setFee(e.target.value)}>{options(["NONE","FIXED_MONTHLY","PERCENT_OF_RENT","PER_TASK"])}</select></label>
     {fee==="PERCENT_OF_RENT"?<Field label="Rent share in basis points (100 equals 1%)" name="bps" type="number" min={0} max={10000} required/>:
      fee!=="NONE"&&<><Field label="Currency code" name="currency" defaultValue="NGN" pattern="[A-Za-z]{3}" required/>
      <Field label="Fee in minor units" type="number" name="amount" min={0} required/></>}
     <Field label="Message (optional)" name="message" maxLength={2000}/><Field label="Offer validity in days" name="days" type="number" defaultValue={14} min={1} max={30} required/>
    </>}
    {(task==="edit"||task==="assign"||task==="propose")&&<fieldset key={role} className="stack">
     <legend>Responsibilities</legend><p>Only selected permissions are included. Access revocation and pricing require explicit selection.</p>
     {available.map(c=><label key={c} className="check-label"><input type="checkbox" name="capability" value={c} defaultChecked={selected.some(v=>v===c)}/>{c}</label>)}
    </fieldset>}
    {(task==="edit"||task==="assign")&&<>
     {task==="assign"&&<><p>The manager must respond before work can begin. The term can be up to three years.</p>
      <Field label="Start (local time)" name="start" type="datetime-local" required/>
      <Field label="Currency code" name="currency" defaultValue={proposal?.fee_currency??"NGN"} pattern="[A-Za-z]{3}" required/></>}
     <Field label={task==="edit"?"New end (optional, local time)":"End (local time)"} name="end" type="datetime-local" required={task==="assign"}/>
     <p>Enter limits in minor units. For NGN, 100 kobo equals ₦1. These limits confer spending authority.</p>
     <Field label="Per job" name="spend" type="number" min={0} required defaultValue={p?.spend_limit_minor??0}/>
     <Field label="Emergency limit" name="emergency" type="number" min={0} required defaultValue={p?.emergency_limit_minor??0}/>
     <Field label="Monthly limit" name="period" type="number" min={0} required={p?.period_limit_minor!=null} defaultValue={p?.period_limit_minor??""}/>
     <label className="field">Emergency rule<select name="rule" defaultValue={p?.emergency_rule}>{options(["OWNER_APPROVAL","NOTIFY_OWNER","ACT_WITHIN_LIMIT"])}</select></label>
     <label className="field">Reporting<select name="schedule" defaultValue={task==="edit"?record?.report_schedule:"MONTHLY"}>{options(["WEEKLY","MONTHLY","QUARTERLY"])}</select></label>
    </>}
    {decision&&<><Review value={decision}/><p>Your decision covers only the exact request shown.</p></>}
    {["revoke","suspend","resume"].includes(task)&&<>
     <p>{task==="resume"?"Resume the listed permissions.":"The manager loses access immediately. Revoking a proposed assignment terminates the proposal."}</p>
     <label className="field">Reason<select required name="reason" defaultValue=""><option value="">Select a reason</option>{options(["OWNER_REQUEST","SERVICE_CHANGE","SECURITY_REVIEW","REVIEW_COMPLETE","OTHER"])}</select></label>
    </>}
    {(decision||["revoke","suspend","resume"].includes(task))&&<Field name="note" label="Decision note" maxLength={1000}/>}
    <label className="check-label"><input required type="checkbox"/>I confirm this management action and its scope</label>
    <div className="cluster"><Button type="submit" disabled={step}>Confirm {labels[task].toLowerCase()}</Button>
    <Button variant="ghost" onClick={()=>begin()}>Cancel changes</Button></div>
   </fieldset></form>
   {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
   }}/>}
  </>}
  {!step&&<Problem value={error}/>}{note&&<p role="status">{note}</p>}
 </section>;
}
