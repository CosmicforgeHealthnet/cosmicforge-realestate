"use client";

import {useState,useRef,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Mandate} from "@/lib/mandate-data";
import type {DeskSection,DeskItem} from "@/lib/mandate-register";
import type {Workspace} from "@/lib/contracts";
import {money} from "./listing-market";
import {Button,Problem} from "./ui";
import {words} from "./dashboard";

export const registers={escalations:"Safety warnings",approvals:"Work approvals",questions:"Questions"};
type Choice={action:"ask"|"reply"|"acknowledge"|"decide";row?:DeskItem;approve?:boolean};
type Page={items:DeskItem[];next_cursor:string|null};

function Detail({value,currency,name=""}:{value:unknown;currency:string;name?:string}){
 if(Array.isArray(value))return value.length?<ol>{value.map((x,i)=><li key={i}><Detail value={x} currency={currency}/></li>)}</ol>:<>None</>;
 if(value&&typeof value==="object")return <dl>{Object.entries(value).map(([k,v])=><div key={k}>
   <dt className="caption muted">{words(k.replace(/_minor$/,""))}</dt><dd><Detail value={v} currency={currency} name={k}/></dd>
 </div>)}</dl>;
 if(name.endsWith("_minor")&&typeof value==="number"&&currency)return <>{money(currency,value)}</>;
 return <>{value===null||value===""?"Not supplied":value===true?"Yes":value===false?"No":String(value)}</>;
}

function RecordSummary({row:r}:{row:DeskItem}){
 return <div className="stack mandate-entry">
  <span className="caption muted">{words(r.state)} · Version {r.version}</span>
  {"side" in r?<><strong>{r.side==="PROVIDER"?"Professional":"Client"} · {r.question}</strong>
    {r.item_id&&<span>Evidence · {r.item_id}</span>}
    {r.answer&&<p>Answer · {r.answer} {r.answered_at?.slice(0,10)}</p>}</>:
   "advice" in r?<><h3>{r.title}</h3><p>{r.advice}</p>
    <p>Case · {r.case_id}</p>
    {r.acknowledged_at&&<p>Read on {r.acknowledged_at.slice(0,10)}</p>}
    {r.resolution&&<p>Resolution · {r.resolution} {r.resolved_at?.slice(0,10)}</p>}</>:
    <><h3>{r.title}</h3><span>{words(r.subject_type)}</span>
     {r.currency&&<strong className="work-amount">{money(r.currency,r.amount_minor)}</strong>}
     <Detail value={r.detail} currency={r.currency}/>
     {r.decided_at&&<p>Decision · {r.decided_at.slice(0,10)} {r.reason}</p>}</>}
  <details className="caption muted"><summary>Record references</summary><p>Record · {r.id}</p>
   {"digest" in r&&<><p>Subject · {r.subject_id}</p><p>Terms · {r.digest}</p></>}
  </details>
 </div>;
}

export function MandateRegister({workspace,mandate,section,back}:{workspace:Workspace;mandate:Mandate;section:DeskSection;back:()=>void}){
 const [pages,setPages]=useState<string[]>([]);
 const [choice,select]=useState<Choice>();
 const [pending,sending]=useState(false);
 const [notice,tell]=useState("");
 const [error,setError]=useState<unknown>();
 const token=useRef({key:"",intent:""});
 const cursor=pages.at(-1);
 const ref={workspaceId:workspace.id,mandateId:mandate.id,section,cursor};
 const list=useQuery({queryKey:["mandate-register",workspace.membership_version,ref],enabled:!choice,queryFn:({signal})=>call<Page>("mandate-register",ref,signal)});
 const title=registers[section];
 const next=list.data?.next_cursor;
 const current=choice?.row;
 const options=choice?.action;
 function choose(v?:Choice){select(v);setError(undefined);tell("");}
 async function send(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending||!choice)return;
  const text=new FormData(e.currentTarget).get("message");
  const payload={...ref,...(current?{recordId:current.id,version:current.version}:{}),
   ...(text!==null?{text}:{}),...(current&&"digest" in current?{digest:current.digest,approve:choice.approve}:{})};
  const key=JSON.stringify(payload);
  if(token.current.key!==key)token.current={key,intent:v7()};
  setError(undefined);sending(true);
  try{
   await call("mandate-"+choice.action,{...payload,intent:token.current.intent});
   select(undefined);token.current={key:"",intent:""};
   tell(({ask:"Question sent.",reply:"Answer sent.",acknowledge:"Warning marked as read.",decide:choice.approve?"Work approved. No payment authorised.":"Work declined."})[choice.action]);
   if(choice.action==="ask"&&cursor)setPages([]);
   else await list.refetch();
  }catch(e){setError(e);}finally{sending(false);}
 }
 return <section className="panel stack mandate-register">
  <div className="split"><h2>{title}</h2><Button variant="ghost" disabled={pending} onClick={back}>Back to mandate</Button></div>
  <div className="proposal-brief"><strong>{mandate.title}</strong><p>{workspace.name} · {words(mandate.state)}</p><details className="caption"><summary>Mandate reference</summary>{mandate.id}</details></div>
  {section==="approvals"&&<p>Check the exact work, version and cost. This decision does not authorise payment.</p>}
  {section==="escalations"&&<p>Marking a warning as read leaves resolution with the professional.</p>}
  {notice&&<p role="status">{notice}</p>}
  {choice?<form onSubmit={send} className="stack">
   {current&&<RecordSummary row={current}/>}
   {options!=="acknowledge"&&<label className="field">{options==="decide"?"Decision reason (optional)":options==="ask"?"Your question":"Your answer"}
     <textarea name="message" rows={4} minLength={options==="ask"?5:1} maxLength={options==="ask"?3000:options==="reply"?5000:1000} required={options!=="decide"}/></label>}
   {(options==="acknowledge"||options==="decide")&&<label><input type="checkbox" required/> {options==="acknowledge"?"I read this safety warning.":"I reviewed these terms and have authority to decide for "+workspace.name+"."}</label>}
   <Problem value={error}/>
   <div className="cluster"><Button type="submit" disabled={pending}>{options==="decide"?choice.approve?"Confirm work approval":"Confirm decline":options==="ask"?"Send question":options==="reply"?"Send answer":"Confirm read"}</Button>
   <Button variant="ghost" disabled={pending} onClick={()=>choose()}>Cancel</Button></div>
  </form>:<>
   <div className="cluster">
    {section==="questions"&&<Button disabled={pending||list.isError||list.isFetching} onClick={()=>choose({action:"ask"})}>Ask a question</Button>}
    <Button variant="secondary" disabled={list.isFetching||pending} onClick={()=>list.refetch()}>Refresh records</Button>
   </div>
   {list.isFetching&&<p role="status">Reading records…</p>}
   <Problem value={list.error}/>
   {!list.isError&&list.data&&<>
    {!list.data.items.length&&<p>No {title.toLowerCase()} on this page.</p>}
    {list.data.items.map(r=><article className="stack panel" key={r.id}>
     <RecordSummary row={r}/>
     <div className="cluster">
      {"side" in r&&r.side==="PROVIDER"&&r.state==="OPEN"&&<Button disabled={pending} onClick={()=>choose({action:"reply",row:r})}>Answer question</Button>}
      {"advice" in r&&r.state==="OPEN"&&<Button disabled={pending} onClick={()=>choose({action:"acknowledge",row:r})}>Mark as read</Button>}
      {"digest" in r&&r.state==="PENDING"&&["ACTIVE","PAUSED"].includes(mandate.state)&&<>
       <Button disabled={pending} onClick={()=>choose({action:"decide",row:r,approve:true})}>Approve work</Button>
       <Button disabled={pending} variant="secondary" onClick={()=>choose({action:"decide",row:r,approve:false})}>Decline work</Button></>}
     </div>
    </article>)}
    <div className="cluster">
     {cursor&&<Button variant="ghost" onClick={()=>setPages(pages.slice(0,-1))}>Previous page</Button>}
     {next&&!pages.includes(next)&&<Button variant="secondary" onClick={()=>setPages([...pages,next])}>Next page</Button>}
    </div>
   </>}
  </>}
 </section>;
}
