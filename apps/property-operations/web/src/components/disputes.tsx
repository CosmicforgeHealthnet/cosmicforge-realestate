"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {OwnerDispute} from "@/lib/dispute-data";
import {disputeTargets,disputeCategories,activeCases,caseStates} from "@/lib/dispute-types";
import type {PersonalProperty} from "@/lib/portfolio-contracts";
import {AgreementFile} from "./agreements";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Task="open"|"reply"|"withdraw";
const titles={open:"Open dispute",reply:"Add information",withdraw:"Withdraw dispute"};
const date=(v:string)=>new Date(v).toLocaleString("en-NG");
function options(items:readonly string[]){return items.map(v=><option key={v} value={v}>{words(v.toUpperCase())}</option>);}
export function Disputes({workspaceId}:{workspaceId:string}){
 const [status,filter]=useState(""),[task,edit]=useState<Task>(),[target,choose]=useState("property"),[pages,move]=useState<string[]>([]);
 const [caseId,select]=useState<string>(),[uploaded,attach]=useState<string[]>([]),[busy,work]=useState(false),[error,fail]=useState<unknown>();
 const [note,tell]=useState(""),[reference,bind]=useState<OwnerDispute>();
 const attempt=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId},cursor=pages.at(-1),config={retry:false,refetchOnWindowFocus:false,gcTime:0};
 const list=useQuery({...config,queryKey:["case-list",workspaceId,status],enabled:!caseId&&!task,
   queryFn:({signal})=>call<OwnerDispute[]>("case-list",{...scope,status:status||undefined},signal)});
 const item=useQuery({...config,queryKey:["case-read",workspaceId,caseId],enabled:!!caseId&&!task,
   queryFn:({signal})=>call<OwnerDispute>("case-read",{...scope,caseId},signal)});
 const sites=useQuery({...config,queryKey:["dispute-sites",workspaceId,cursor],enabled:task==="open"&&target==="property",
   queryFn:({signal})=>call<{items:PersonalProperty[];next_cursor:string|null}>("owner-properties",{...scope,cursor},signal)});
 const r=item.isError?undefined:item.data;
 function begin(next?:Task,id?:string){
  fail(undefined);tell("");edit(next);attach([]);choose("property");move([]);select(id);bind(next&&id?r:undefined);
 }
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||pending.current)return;
  const form=new FormData(e.currentTarget),value=(k:string)=>String(form.get(k)??"").trim()||undefined;
  const details=value("details");
  if(task==="reply"&&!details&&!uploaded.length)return tell("Add a note or a document.");
  const input=task==="open"?{target_type:target,target_id:value("target"),category:value("category"),summary:details,desired_outcome:value("outcome"),evidence_media_ids:uploaded}
   :task==="reply"?{action:"ADD_INFORMATION",note:details,evidence_media_ids:uploaded}:{action:"WITHDRAW"};
  const payload={...scope,caseId,version:reference?.version,input},key=JSON.stringify(payload);
  if(attempt.current.key!==key)attempt.current={key,id:v7()};
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");
  try{
   const saved=await call<OwnerDispute>(task==="open"?"case-open":"case-update",{...payload,intent:attempt.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   attempt.current={key:"",id:""};begin(undefined,saved.id);tell("Case recorded · "+words(saved.status));
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{pending.current=null;work(false);}
 }
 return <section className="panel stack">
  <h2>Disputes</h2><p>Personal workspace · Track concerns, share evidence and check the review team’s decision.</p>
  {!task&&!caseId&&<>
   <div className="split"><label className="field">Case status<select value={status} onChange={e=>filter(e.target.value)}><option value="">All statuses</option>{options(caseStates)}</select></label>
   <Button onClick={()=>begin("open")}>New dispute</Button></div>
   {list.isFetching?<p role="status">Finding cases…</p>:list.isError?<><Problem value={list.error}/><Button onClick={()=>list.refetch()}>Retry cases</Button></>:<>
    {!list.data?.length&&<p>No disputes match this view.</p>}
    {list.data?.map(v=><article className="customer-row split" key={v.id}>
     <div><h3>{words(v.category)} · {words(v.status)}</h3><p>{v.urgent?"Priority review · ":""}{words(v.target_type.toUpperCase())} · {date(v.created_at)}</p></div>
     <Button variant="secondary" onClick={()=>begin(undefined,v.id)}>View dispute {v.id.slice(-8)}</Button>
    </article>)}
   </>}
  </>}
  {!task&&caseId&&<>
   <div className="cluster"><Button variant="ghost" onClick={()=>begin()}>All disputes</Button>
    <Button variant="secondary" disabled={item.isFetching} onClick={()=>item.refetch()}>Refresh case</Button></div>
   {item.isFetching?<p role="status">Checking case…</p>:item.isError?<Problem value={item.error}/>:r&&<>
    <h3>{words(r.category)} · {words(r.status)}</h3><p>Case {r.id} · {date(r.created_at)}</p>
    <p>{words(r.target_type.toUpperCase())} · {r.target_id}</p>
    {r.urgent&&<strong>Priority review</strong>}<p>{r.summary}</p>
    {r.desired_outcome&&<p>Requested outcome · {r.desired_outcome}</p>}
    {r.admin_case_ref&&<p>Review reference · {r.admin_case_ref}</p>}
    {r.information_request&&<p>Reviewer request · {r.information_request}</p>}
    {r.resolution_code&&<p>Decision · {words(r.resolution_code)}</p>}
    {r.resolution_note&&<p>{r.resolution_note}</p>}{r.resolved_at&&<p>Closed {date(r.resolved_at)}</p>}
    <h3>Case evidence</h3>{!r.evidence.length&&<p>No evidence submitted.</p>}
    {r.evidence.map((v,i)=><div className="customer-row" key={i}><strong>{words(v.submitted_by)} · {date(v.created_at)}</strong>
      {v.note&&<p>{v.note}</p>}{v.media_id&&<p>Private file · {v.media_id}</p>}</div>)}
    {activeCases.some(s=>s===r.status)&&<div className="cluster"><Button onClick={()=>begin("reply",r.id)}>Add information</Button>
     <Button variant="secondary" onClick={()=>begin("withdraw",r.id)}>Withdraw dispute</Button></div>}
   </>}
  </>}
  {task&&<form className="stack" onSubmit={submit}>
   <h3>{titles[task]}</h3>
   {reference&&<p>{words(reference.category)} · {reference.id}<br/>{reference.summary}</p>}
   {task==="open"&&<>
    <label className="field">Related record<select value={target} onChange={e=>choose(e.target.value)}>{options(disputeTargets)}</select></label>
    {target==="account"?<p>This concerns your personal owner account.</p>:target==="property"?<>
     {sites.isError?<><Problem value={sites.error}/><Button type="button" onClick={()=>sites.refetch()}>Retry properties</Button></>:sites.isFetching?<p role="status">Loading properties…</p>:<>
      <label className="field">Property<select required name="target" defaultValue="" key={cursor||"first"}><option value="">Select a property</option>
       {sites.data?.items.map(s=><option key={s.id} value={s.id}>{s.title} · {s.id.slice(-8)}</option>)}</select></label>
      <div className="cluster">{!!pages.length&&<Button type="button" onClick={()=>move(pages.slice(0,-1))}>Previous properties</Button>}
      {sites.data?.next_cursor&&<Button type="button" onClick={()=>move([...pages,sites.data!.next_cursor!])}>Next properties</Button>}</div>
     </>}
    </>:<Field key={target} name="target" label={words(target.toUpperCase())+" reference"} required/>}
    <label className="field">Issue category<select name="category" defaultValue="" required><option value="">Choose an issue</option>{options(disputeCategories)}</select></label>
    <Field name="outcome" label="Requested outcome (optional)" maxLength={1000}/>
   </>}
   {task==="withdraw"?<p>Withdrawing closes this dispute. Previously submitted evidence stays on file.</p>:<>
    <label className="field">{task==="open"?"What happened?":"Additional information"}<textarea required={task==="open"} name="details" rows={4} maxLength={task==="open"?4000:2000}/></label>
    <p>Evidence becomes part of the case history. Leave out passcodes and unrelated personal details.</p>
    {uploaded.map((_,i)=><AgreementFile key={i} kind="DISPUTE_EVIDENCE" workspaceId={workspaceId} label={"Case document "+(i+1)}
      onFile={id=>attach(a=>a.map((v,k)=>i===k?id??"":v))}/>)}
    <div className="cluster">{uploaded.length<20&&<Button type="button" variant="secondary" disabled={busy} onClick={()=>attach([...uploaded,""])}>Attach evidence</Button>}
    {!!uploaded.length&&<Button type="button" variant="ghost" disabled={busy} onClick={()=>attach(uploaded.slice(0,-1))}>Remove last document</Button>}</div>
   </>}
   <label className="check-label"><input required type="checkbox"/>I confirm this case action</label>
   <div className="cluster"><Button type="submit" disabled={busy||uploaded.includes("")||task==="open"&&target==="property"&&!sites.data?.items.length}>Confirm {titles[task].toLowerCase()}</Button>
   <Button type="button" variant="ghost" disabled={busy} onClick={()=>begin(undefined,caseId)}>Cancel changes</Button></div>
  </form>}
  <Problem value={error}/>{note&&<p role="status">{note}</p>}
 </section>;
}
