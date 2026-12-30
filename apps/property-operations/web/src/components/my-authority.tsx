"use client";

import {useState,useRef,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import type {Workspace} from "@/lib/contracts";
import {Policies} from "./policies";
import {StaffTransitions} from "./staff-transition";
import {CompanyStructure} from "./company-structure";
import type {ApprovalPage,Authority,Choice,Review} from "@/lib/governance";
import {call} from "@/lib/browser-api";
import {Button,Field,Problem} from "./ui";
import {money} from "./listing-market";
import {words} from "./dashboard";

const date=(v:string)=>new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short",timeZoneName:undefined});
const label={approve:"Approve request",reject:"Reject request",submit:"Submit draft",cancel:"Cancel request"};
const title=(v:string)=>words(v.replaceAll(":"," · "));
const states=["PENDING","DRAFT","APPROVED","REJECTED","CANCELLED","EXPIRED"];

export function MyAuthority({workspace:w}:{workspace:Workspace}){
 const [policies,showPolicies]=useState(false);
 const [people,showPeople]=useState(false);
 const [structure,showStructure]=useState(false);
 const workspaceId=w.id;
 const [filter,select]=useState("PENDING");
 const [offset,move]=useState(0);
 const [reference,open]=useState<string>();
 const [notice,announce]=useState("");
 const me=useQuery({queryKey:["authority",workspaceId],queryFn:({signal})=>call<Authority>("my-authority",{workspaceId},signal)});
 const member=me.data;
 const page=useQuery({queryKey:["approvals",workspaceId,filter,offset],enabled:!policies&&!people&&!structure&&!!member?.read&&!reference,
   queryFn:({signal})=>call<ApprovalPage>("approval-page",{workspaceId,filter,offset},signal)});
 const item=useQuery({queryKey:["approval",workspaceId,reference],enabled:!!member?.read&&!!reference,refetchOnWindowFocus:false,
   queryFn:({signal})=>call<Review>("approval-detail",{workspaceId,reference},signal)});
 if(me.isError||!member)return <section className="panel stack">{me.isError?<><Problem value={me.error}/><Button onClick={()=>me.refetch()}>Check access again</Button></>:<p role="status">Checking membership…</p>}</section>;
 const rights=member.grants.some(g=>g.capability==="policies:read"&&!g.deny);
 if(policies&&rights)return <Policies workspaceId={workspaceId} m={member} back={()=>{showPolicies(false);me.refetch();}}/>;
 const employees=member.grants.some(g=>g.capability==="staff:read"&&!g.deny);
 if(people&&employees)return <StaffTransitions workspace={w} back={()=>{showPeople(false);me.refetch();}}/>;
 const hierarchy=member.grants.some(g=>g.capability==="hierarchy:read"&&!g.deny);
 if(structure&&hierarchy)return <CompanyStructure workspace={w} member={member} back={()=>{showStructure(false);me.refetch();}}/>;
 return <section className="stack mandate-entry">
  <div className="panel stack">
   <div className="split"><div><p className="caption muted">{w.name}</p><h2>{member.role_name}</h2></div>
    {!reference&&<Button variant="secondary" onClick={()=>{me.refetch();if(member.read)page.refetch();}}>Refresh access</Button>}</div>
   {rights&&!reference&&<div className="split"><p>Approvers, thresholds and risk levels</p><Button variant="secondary" onClick={()=>showPolicies(true)}>Approval policies</Button></div>}
   {employees&&!reference&&<div className="split"><p>Employee membership, access and succession</p><Button variant="secondary" onClick={()=>showPeople(true)}>Staff handovers</Button></div>}
   {hierarchy&&!reference&&<div className="split"><p>Regions, branches, departments and teams</p><Button variant="secondary" onClick={()=>showStructure(true)}>Company structure</Button></div>}
   <details><summary>My current grants and limits ({member.grants.length})</summary>
    <p>These are direct grants. Company policy, your role, restrictions and recent verification also apply.</p>
    {member.grants.map((g,i)=><div className="split" key={i}>
     <div><strong>{g.deny?"Denied · ":""}{title(g.capability)}</strong>
      <p className="caption">{words(g.scope_kind)} · {g.scope_id===member.org?w.name:g.scope_id}{g.inherit?" and descendants":""}</p></div>
     <div>{g.amount_limit_minor!=null&&g.currency&&money(g.currency,g.amount_limit_minor)}
      {g.require_mfa&&<p>Recent MFA required</p>}{g.expires_at&&<p>Ends {date(g.expires_at)}</p>}</div>
    </div>)}
   </details>
  </div>
  {notice&&<p role="status">{notice}</p>}
  {!member.read?<p>Your current grants do not include approval records.</p>:reference?
   <div className="panel stack"><div className="split"><h2>Request review</h2><Button variant="secondary" onClick={()=>open(undefined)}>Back to queue</Button></div>
    {item.isError?<><Problem value={item.error}/><Button onClick={()=>item.refetch()}>Reload request</Button></>:item.data?
    <Request key={reference+item.data.version} workspace={w} data={item.data} done={state=>{announce("Company response · "+words(state));open(undefined);move(0);}}/>:
    <p role="status">Loading request…</p>}
   </div>:
   <div className="panel stack">
    <div className="split"><h2>Approval queue</h2><label className="field">Request status
     <select value={filter} onChange={e=>{announce("");select(e.target.value);move(0);}}>{states.map(s=><option key={s} value={s}>{words(s)}</option>)}</select></label></div>
    {page.isError?<><Problem value={page.error}/><Button onClick={()=>page.refetch()}>Retry queue</Button></>:!page.data?<p role="status">Checking requests…</p>:<>
     {!page.data.items.length&&<p role="status">No visible requests on this page.</p>}
     {page.data.items.map(({approval:a})=><div key={a.id} className="split">
      <div><strong>{title(a.policy.action)}</strong><p>{words(a.scope.kind)} · {words(a.state)} · {words(a.policy.risk)} risk</p>
       <p className="caption muted">Deadline {date(a.deadline)} · {a.requester_id===member.account_id?"My request":"Request"} {a.id}</p></div>
      <Button variant="secondary" onClick={()=>{announce("");open(a.id);}}>Review request</Button></div>)}
     <div className="split"><Button variant="ghost" disabled={!offset} onClick={()=>move(offset-20)}>Previous page</Button>
      <Button variant="ghost" disabled={page.data.next===null} onClick={()=>move(page.data!.next!)}>Next page</Button></div>
    </>}
   </div>}
 </section>;
}

function Terms({value}:{value:unknown}){
 if(!value||typeof value!=="object")return <span>{value==null?"Unspecified":String(value)}</span>;
 const entries=Object.entries(value);
 return entries.length?<dl>{entries.map(([key,v])=><div key={key}><dt className="caption muted">{Array.isArray(value)?"Item "+(Number(key)+1):title(key)}</dt>
  <dd><Terms value={v}/></dd></div>)}</dl>:<span>None supplied</span>;
}

function Request({workspace:w,data:r,done}:{workspace:Workspace;data:Review;done:(state:string)=>void}){
 const a=r.approval,c=r.context,p=a.policy;
 const [choice,choose]=useState<Choice>();
 const [busy,send]=useState(false);
 const [problem,fail]=useState<unknown>();
 const token=useRef({key:"",intent:""});
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!choice||busy)return;
  const form=new FormData(e.currentTarget);
  const fields={workspaceId:w.id,reference:a.id,version:r.version,digest:r.operation_digest,level:a.level,choice,
    reason:String(form.get("reason")).trim(),evidence:String(form.get("evidence")??"").split(/[\s,]+/).filter(Boolean)};
  const key=JSON.stringify(fields);
  if(token.current.key!==key)token.current={key,intent:v7()};
  fail(undefined);send(true);
  try{
   const result=await call<{approval:{state:string}}>("approval-update",{...fields,intent:token.current.intent});
   done(result.approval.state);
  }catch(error){fail(error);}finally{send(false);}
 }
 return <>
  <div className="split"><h3>{title(p.action)}</h3><strong>{words(a.state)} · {words(p.risk)} risk</strong></div>
  <p>{w.name} · {words(a.scope.kind)} · {a.scope.id}</p>
  <p>Request · {a.id}<br/>Requested by · {a.requester_id}<br/>Deadline · {date(a.deadline)}</p>
  {c.amount_minor!=null&&c.currency&&<h3>{money(c.currency,c.amount_minor)}</h3>}
  <p>{c.reason}</p><h3>Operation details</h3><Terms value={c.operation}/>
  <p className="caption muted">Reference digest · {r.operation_digest}</p>
  <h3>Approval policy · Version {p.version}</h3>
  {p.levels.map((l,i)=><div key={i} className="split"><strong>{i+1}. {title(l.capability)}{a.level===i&&a.state==="PENDING"?" · Current":""}</strong>
   <span>{l.count} required {l.require_mfa?"· Recent MFA":""}</span></div>)}
  <h3>Decision history</h3>
  {!a.decisions?.length&&<p>No decisions recorded.</p>}
  {a.decisions?.map(d=><div key={d.id}><strong>{words(d.outcome)} · {date(d.at)}</strong><p>{d.reason}</p>
   <p className="caption muted">Level {d.level+1} · {d.actor_id}</p>{d.evidence?.map(v=><p key={v}>Evidence · {v}</p>)}</div>)}
  {!r.choices.length&&<p>No action is available to you at this stage. Check the deadline, previous decisions and your access limits.</p>}
  {choice?<form className="stack" onSubmit={submit}>
    <h3>{label[choice]} · {w.name}</h3>
    <p>This changes the company approval record only. Any payment or other operation requires a separate action.</p>
    <Field name="reason" label="Reason for this action" required minLength={3} maxLength={2000}/>
    {(choice==="approve"||choice==="reject")&&<Field name="evidence" label="Evidence references (optional, up to 20 IDs separated by commas)" maxLength={800}/>}
    <label><input type="checkbox" required/> I reviewed this request and the current approval level.</label>
    <Problem value={problem}/>
    <div className="cluster"><Button type="submit" disabled={busy}>Confirm {label[choice].toLowerCase()}</Button>
    <Button variant="secondary" disabled={busy} onClick={()=>{choose(undefined);fail(undefined);}}>Go back</Button></div>
   </form>:<div className="cluster">{r.choices.map(v=><Button variant={v==="submit"||v==="approve"?"primary":"secondary"} key={v} onClick={()=>choose(v)}>{label[v]}</Button>)}</div>}
 </>;
}
