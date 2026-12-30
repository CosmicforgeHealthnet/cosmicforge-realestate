"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {StaffPage,EmployeeView,ExitAction,StaffSummary} from "@/lib/staff-transition";
import type {Workspace} from "@/lib/contracts";
import {Button,Field,Problem} from "./ui";
import {money} from "./listing-market";
import {words} from "./dashboard";

const titles={start:"Start handover",acknowledge:"Acknowledge handover",complete:"Complete handover",suspend:"Suspend access",terminate:"End membership"};
const hints={
 start:"This moves the employee to handover pending and restricts access. The successor must already have the required scope. No permissions transfer automatically.",
 acknowledge:"Confirm that you received the handover as the designated successor.",
 complete:"Confirm that the handover has been reviewed. Ending membership is a separate action.",
 suspend:"Suspension revokes the employee’s sessions and pending invitations. It can also cancel a pending handover.",
 terminate:"This permanently ends this membership and revokes sessions and pending invitations."
};
export function StaffTransitions({workspace,back}:{workspace:Workspace;back:()=>void}){
 const workspaceId=workspace.id;
 const [status,filter]=useState("");
 const [offset,page]=useState(0);
 const [reference,open]=useState<string>();
 const [choice,choose]=useState<ExitAction>();
 const [to,pick]=useState<StaffSummary>();
 const [busy,send]=useState(false);
 const [error,fail]=useState<unknown>();
 const [notice,tell]=useState("");
 const token=useRef({key:"",intent:""});
 const searching=choice==="start"&&!to;
 const listStatus=searching?"ACTIVE":status||undefined;
 const rows=useQuery({queryKey:["staff-transitions",workspaceId,offset,listStatus],enabled:!reference||searching,
  queryFn:({signal})=>call<StaffPage>("staff-directory",{workspaceId,offset,status:listStatus},signal)});
 const item=useQuery({queryKey:["staff-record",workspaceId,reference],enabled:!!reference&&!choice,refetchOnWindowFocus:false,
  queryFn:({signal})=>call<EmployeeView>("staff-record",{workspaceId,reference},signal)});
 const r=item.data?.record,h=item.data?.transfer;
 function reset(v?:ExitAction){choose(v);pick(undefined);page(0);fail(undefined);tell("");}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!r||!choice||busy||searching)return;
  const form=new FormData(e.currentTarget);
  const fields={workspaceId,reference,version:r.version,choice,handover:h?.handover_id,revision:h?.version,
   reason:form.get("reason"),successor:to?.staff_id,successorVersion:to?.version,
   evidence:String(form.get("evidence")??"").split(/[\s,]+/).filter(Boolean)};
  const key=JSON.stringify(fields);
  if(token.current.key!==key)token.current={key,intent:v7()};
  fail(undefined);send(true);
  try{
   const result=await call<{state:string;reference:string}>("staff-decision",{...fields,intent:token.current.intent});
   token.current.key="";reset();tell(titles[choice]+" · "+words(result.state)+" · "+result.reference);await item.refetch();
  }catch(e){fail(e);}finally{send(false);}
 }
 const visible=rows.data?.items.filter(v=>v.staff_id!==reference)??[];
 return <section className="panel stack practice-view proposal-review">
  <div className="split"><h2>Staff handovers</h2><Button variant="ghost" disabled={busy} onClick={back}>Back to my authority</Button></div>
  <p>{workspace.name} · Access and membership history</p>
  {notice&&<p role="status">{notice}</p>}
  {reference&&<>
   <Button variant="ghost" disabled={busy} onClick={()=>{reset();open(undefined);}}>All employees</Button>
   {item.isFetching&&<p role="status">Reading membership…</p>}
   {item.isError?<><Problem value={item.error}/><Button onClick={()=>item.refetch()}>Retry</Button></>:r&&<>
    <div className="proposal-brief"><div className="split"><h3>{r.display_name||r.email}</h3><strong>{words(r.status)}</strong></div>
     <p>{r.role_name} · {words(r.kind)} · {r.email}</p><p>{words(r.scope_kind)} · {r.scope_id}</p>
     <p>Membership · {r.staff_id} · Revision {r.version}</p></div>
    <details><summary>Assignment and grants ({r.grants.length})</summary>
     <p>Effective {new Date(r.effective_at).toLocaleString("en-NG")}{r.expires_at&&" until "+new Date(r.expires_at).toLocaleString("en-NG")}</p>
     {r.department_id&&<p>Department · {r.department_id}</p>}{r.team_id&&<p>Team · {r.team_id}</p>}
     <ul className="section-list">{r.grants.map((g,i)=><li key={i}>
      <strong>{g.deny?"Deny":"Grant"} · {g.capability}</strong>
      <p>{words(g.scope_kind)} · {g.scope_id}{g.inherit?" and descendants":""}{g.require_mfa?" · Recent MFA required":""}</p>
      {g.currency&&g.amount_limit_minor!=null&&<p>Limit · {money(g.currency,g.amount_limit_minor)}</p>}
      {g.expires_at&&<p>Ends {new Date(g.expires_at).toLocaleString("en-NG")}</p>}
     </li>)}</ul>
    </details>
    {h?<article className="mandate-entry stack"><h3>Last handover · {words(h.status)}</h3>
     <p>Successor membership · {h.successor_membership_id}</p><p>{h.reason}</p>
     {h.evidence_ids?.map(id=><p key={id}>Evidence · {id}</p>)}{h.completion_reason&&<p>{h.completion_reason}</p>}
     <p>{new Date(h.created_at).toLocaleString("en-NG")} · {h.handover_id}</p></article>:<p>No handover on file.</p>}
    {!choice?<div className="cluster">{item.data?.choices.map(k=><Button variant="secondary" key={k} onClick={()=>reset(k)}>{titles[k]}</Button>)}</div>:<>
     <h3>{titles[choice]}</h3><p>{hints[choice]}</p>
     {to&&<strong>Successor · {to.display_name} · {to.email} · {to.role_name} · {to.staff_id}</strong>}
     {!searching&&<form className="stack" onSubmit={submit}>
      <Field label="Written reason" name="reason" required minLength={3} maxLength={2000}/>
      {choice==="start"&&<Field name="evidence" label="Evidence references (optional, up to 30)" placeholder="Separate references with commas"/>}
      <label><input type="checkbox" required/> I reviewed this action for {r.email} at {workspace.name}.</label>
      <Problem value={error}/>
      <Button type="submit" disabled={busy}>Confirm {titles[choice].toLowerCase()}</Button>
     </form>}
     <Button variant="ghost" disabled={busy} onClick={()=>reset()}>Cancel</Button>
    </>}
   </>}
  </>}
  {(!reference||searching)&&<>
   {searching?<h3>Choose an active successor</h3>:<label className="field">Membership status<select value={status} onChange={e=>{filter(e.target.value);page(0);}}>
    <option value="">All statuses</option>{["ACTIVE","SUSPENDED","HANDOVER_PENDING","INVITED","TERMINATED"].map(v=><option key={v} value={v}>{words(v)}</option>)}
   </select></label>}
   {rows.isFetching&&<p role="status">Reading employees…</p>}
   {rows.isError?<><Problem value={rows.error}/><Button onClick={()=>rows.refetch()}>Retry</Button></>:rows.data&&<>
    {!visible.length&&<p>No visible employees on this page.</p>}
    <ul className="section-list">{visible.map(v=><li className="split" key={v.staff_id}>
     <div><strong>{v.display_name||v.email}</strong><p>{v.email} · {v.role_name} · {words(v.status)}</p></div>
     <Button variant="secondary" aria-label={(searching?"Choose ":"Open employee ")+v.email} onClick={()=>searching?pick(v):open(v.staff_id)}>{searching?"Choose":"View membership"}</Button>
    </li>)}</ul>
    <div className="cluster">{offset>0&&<Button variant="ghost" onClick={()=>page(offset-20)}>Previous page</Button>}{rows.data.next!=null&&<Button onClick={()=>page(rows.data!.next!)}>Next page</Button>}</div>
   </>}
  </>}
 </section>;
}
