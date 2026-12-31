"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Delivered,DeliveredRow,FileGrant} from "@/lib/delivered-reports";
import type {Workspace} from "@/lib/contracts";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";

type Mode="receipt"|"question"|"attachment";
const date=(v:string)=>new Date(v).toLocaleString("en-NG");
const label={receipt:"Confirm receipt",question:"Send question",attachment:"Request file access"};
export function DeliveredReports({workspace,back}:{workspace:Workspace;back:()=>void}){
 const workspaceId=workspace.id;
 const [row,open]=useState<DeliveredRow>();
 const [cursor,page]=useState<string>();
 const [mode,show]=useState<Mode>();
 const [fileId,choose]=useState<string>();
 const [grant,permit]=useState<FileGrant>();
 const [busy,send]=useState(false);
 const [notice,tell]=useState("");
 const [error,fail]=useState<unknown>();
 const token=useRef({key:"",intent:""});
 const list=useQuery({queryKey:["delivered-reports",workspaceId,cursor],enabled:!row,
  queryFn:({signal})=>call<{items:DeliveredRow[];next_cursor:string|null}>("delivered-reports",{workspaceId,cursor},signal)});
 const input={workspaceId,reportId:row?.id,mandateId:row?.mandate_id,digest:row?.manifest_digest};
 const item=useQuery({queryKey:["delivered-report",input],enabled:!!row,refetchOnWindowFocus:false,refetchOnReconnect:false,
  queryFn:({signal})=>call<Delivered>("delivered-report",input,signal)});
 const r=item.data,c=r?.content,b=c?.body;
 const current=r?.intact&&r.integrity?.current&&r.state==="SIGNED";
 const result=row?item:list;
 function reset(v?:Mode,id?:string){show(v);choose(id);tell("");fail(undefined);permit(undefined);}
 async function confirm(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!mode||!r||busy)return;
  const form=new FormData(e.currentTarget);
  const fields={...input,fileId,notes:form.get("notes")??undefined,purpose:form.get("purpose")??undefined};
  const key=JSON.stringify(fields);
  if(token.current.key!==key)token.current={key,intent:v7()};
  fail(undefined);send(true);
  try{
   const response=await call<FileGrant|{id:string}>("report-"+mode,{...fields,intent:token.current.intent});
   reset();
   if("url" in response){permit(response);return;}
   token.current.key="";
   tell(mode==="receipt"?"Receipt recorded.":"Question sent to the report author.");
   await item.refetch();
  }catch(e){fail(e);}finally{send(false);}
 }
 return <section className="panel stack proposal-review">
  <div className="split"><h2>Delivered reports</h2><Button variant="ghost" disabled={busy} onClick={()=>{reset();if(row)open(undefined);else back();}}>{row?"All delivered reports":"Back to professionals"}</Button></div>
  <p>{workspace.name} · Report access is recorded.</p>
  {result.isFetching&&<p role="status">Reading reports…</p>}
  {result.isError&&<><Problem value={result.error}/><Button onClick={()=>result.refetch()}>Try again</Button></>}
  {!row&&list.data&&!list.isError&&<>
   {!list.data.items.length&&<p>No reports delivered on this page.</p>}
   {list.data.items.map(v=><div key={v.id} className="split">
    <div><strong>{v.title}</strong><p>{words(v.kind)} · Revision {v.revision} · {words(v.state)}</p><p className="caption muted">Delivered {date(v.delivered_at)}</p></div>
    <Button variant="secondary" aria-label={"Read report "+v.title} onClick={()=>open(v)}>Read report</Button></div>)}
   <div className="cluster">{cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First page</Button>}
    {list.data.next_cursor&&<Button onClick={()=>page(list.data.next_cursor??undefined)}>Next page</Button>}</div>
  </>}
  {row&&r&&c&&b&&!item.isError&&<>
   <header className="proposal-brief"><div className="split"><span>{words(c.kind)} · Revision {r.revision}</span><strong>{words(r.state)}</strong></div>
    <h3>{c.title}</h3><p>{c.mandate.title} · {c.mandate.property_label} {c.mandate.property_ref}</p>
    <p className="caption">Mandate · {r.mandate_id}</p><p className="caption">Report · {r.id}</p></header>
   {current?<strong>Current · Content and signatures checked</strong>:<p role="alert">This report is out of date or its integrity could not be confirmed. Ask the author before relying on it.</p>}
   <p>{c.outcome&&words(c.outcome)} {c.blocking&&" · Blocking finding"} {c.valid_until&&" · Valid through "+c.valid_until.slice(0,10)}</p>
   <p>Signature checks do not establish ownership or legal equivalence.</p>
   <h3>Summary</h3><p>{b.plain_summary}</p><p>{b.summary}</p>
   <details><summary>Method and assumptions</summary><p>{b.methodology}</p>{b.assumptions?.map((t,i)=><p key={i}>{t}</p>)}</details>
   {b.findings?.map((f,i)=><article key={i} className="mandate-entry"><h3>{f.title} · {words(f.severity)}</h3><p>{f.detail}</p><strong>{f.recommendation}</strong></article>)}
   <h3>Conclusion</h3><p>{b.conclusion}</p><h3>Limits and permitted use</h3><p>{b.limitations}</p><p>{b.reliance}</p>
   <details className="mandate-entry"><summary>Signatures and report reference</summary>
    {r.signatures?.map(s=><p key={s.id}>{words(s.discipline)} · {s.account_id} · {date(s.created_at)}</p>)}
    <p>Manifest digest · {r.manifest_digest}</p></details>
   {r.files.map(f=><div className="split" key={f.evidence_id}><p>{f.label} · {f.mime_type} · {f.size_bytes} bytes</p>
    <Button disabled={!current||!!mode} variant="secondary" onClick={()=>reset("attachment",f.evidence_id)}>Request access</Button></div>)}
   {grant&&<><p>{grant.watermark} · Expires {date(grant.expires_at)}</p>
    <a className="button secondary" href={grant.url} target="_blank" rel="noopener noreferrer" onClick={e=>{if(Date.parse(grant.expires_at)<=Date.now()){e.preventDefault();reset();tell("File access expired. Request a new link.");}}}>Open authorised file</a></>}
   {r.reviews?.map(v=><article key={v.id}><strong>{words(v.outcome)} · {date(v.created_at)}</strong><p>{v.notes}</p></article>)}
   {notice&&<p role="status">{notice}</p>}
   {r.acknowledged_at&&<p>Receipt confirmed · {date(r.acknowledged_at)}</p>}
   {!mode?<div className="cluster"><Button variant="secondary" onClick={()=>reset("question")}>Ask for correction</Button>
    {current&&!r.acknowledged_at&&<Button onClick={()=>reset("receipt")}>Acknowledge report</Button>}</div>:
    <form className="stack" onSubmit={confirm}>
     {mode==="receipt"?<label><input type="checkbox" required/> I received revision {r.revision}. This confirms receipt only.</label>:
      mode==="question"?<Field label="Question or correction" name="notes" required minLength={5} maxLength={3000}/>:
      <Field label={"Reason for opening "+r.files.find(f=>f.evidence_id===fileId)?.label} name="purpose" required minLength={3} maxLength={100}/>}
     <Problem value={error}/><div className="cluster"><Button type="submit" disabled={busy}>{label[mode]}</Button>
     <Button variant="ghost" disabled={busy} onClick={()=>reset()}>Cancel</Button></div>
    </form>}
  </>}
 </section>;
}
