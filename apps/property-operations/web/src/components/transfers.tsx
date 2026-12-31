"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {TitleCase} from "@/lib/transfer-data";
import type {PersonalProperty} from "@/lib/portfolio-contracts";
import {AgreementFile} from "./agreements";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Task="open"|"submit"|"cancel"|"accept";
const labels={open:"Open transfer",submit:"Submit evidence for review",cancel:"Cancel transfer",accept:"Accept invitation"};
const kinds=["CERTIFICATE_OF_OCCUPANCY","DEED_OF_ASSIGNMENT","SURVEY_PLAN","POWER_OF_ATTORNEY"] as const;
type FileSlot={kind:typeof kinds[number];id?:string};

export function Transfers({workspaceId}:{workspaceId:string}){
 const [status,filter]=useState(""),[pages,move]=useState<string[]>([]),[site,pick]=useState<PersonalProperty>();
 const [task,edit]=useState<Task>(),[row,select]=useState<TitleCase>(),[files,attach]=useState<FileSlot[]>([]);
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const attempt=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId},cursor=pages.at(-1),options={retry:false,refetchOnWindowFocus:false};
 const incoming=useQuery({...options,queryKey:["transfer-incoming",workspaceId],enabled:!status&&!task,
   queryFn:({signal})=>call<TitleCase[]>("transfer-incoming",scope,signal)});
 const properties=useQuery({...options,queryKey:["transfer-sites",workspaceId,status,cursor],enabled:!!status&&!site,
   queryFn:({signal})=>call<{items:PersonalProperty[];next_cursor:string|null}>("owner-properties",{...scope,status,cursor},signal)});
 const current=useQuery({...options,queryKey:["transfer-current",workspaceId,site?.id],enabled:!!site&&!task,
   queryFn:({signal})=>call<{item:TitleCase|null}>("transfer-current",{...scope,propertyId:site!.id},signal)});
 const active=site?current:status?properties:incoming;
 const locked=busy||active.isFetching,step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 function change(action?:Task,r?:TitleCase){
   edit(action);select(r);fail(undefined);tell("");attach([{kind:"DEED_OF_ASSIGNMENT"}]);
 }
 function browse(value:string){change();pick(undefined);filter(value);move([]);}
 function action(a:Task,r?:TitleCase){return <Button variant="secondary" disabled={locked} onClick={()=>change(a,r)}>{labels[a]}</Button>;}
 function summary(r:TitleCase){
   return <div key={r.id} className="customer-row stack">
    <div className="split"><h3>{words(r.case_type)} · {words(r.status)}</h3><span>{new Date(r.created_at).toLocaleDateString("en-NG")}</span></div>
    <p>Property · {r.property_id}</p><p>Case · {r.id}</p>
    {r.sale_id&&<p>Sale · {r.sale_id}</p>}
    <p>Recipient · {r.to_email} · {r.recipient_accepted?"Accepted":"Acceptance not recorded"}</p>
    {r.reason&&<p>{r.reason}</p>}{r.decision_note&&<p>Review note · {r.decision_note}</p>}
    {r.status==="UNDER_REVIEW"&&<p>The case is with the review team. Ownership is still pending.</p>}
    {!task&&<div className="cluster">
     {!site&&r.status==="OPEN"&&!r.recipient_accepted&&action("accept",r)}
     {site&&r.status==="EVIDENCE_PENDING"&&r.recipient_accepted&&action("submit",r)}
     {site&&["OPEN","EVIDENCE_PENDING"].includes(r.status)&&action("cancel",r)}
    </div>}
   </div>;
 }
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||locked||step||pending.current)return;
  const form=new FormData(e.currentTarget),v=(k:string)=>String(form.get(k)??"").trim();
  const data:Record<string,unknown>={...scope,propertyId:site?.id??row?.property_id,caseId:row?.id,version:row?.version};
  if(task==="open"){
    if(!site||v("email").toLowerCase()!==v("confirm").toLowerCase())return tell("Enter the same recipient address twice.");
    data.propertyVersion=site.version;
    data.input={case_type:v("kind"),to_email:v("email"),reason:v("reason")||undefined};
  }
  if(task==="submit"){
    if(files.some(f=>!f.id)||new Set(files.map(f=>f.id)).size!==files.length)return tell("Wait for each distinct document to pass scanning.");
    data.documents=files.map(f=>({media_id:f.id,document_type:f.kind}));
  }
  const key=JSON.stringify([task,data]);
  if(key!==attempt.current.key)attempt.current={key,id:v7()};
  const ctrl=new AbortController();pending.current=ctrl;
  work(true);fail(undefined);tell("");
  try{
    const reply=await call<TitleCase>("transfer-"+task,{...data,intent:attempt.current.id},ctrl.signal);
    if(ctrl.signal.aborted)return;
    attempt.current={key:"",id:""};
    if(task==="open"||task==="cancel")browse(task==="open"?"TRANSFER_PENDING":"ACTIVE");
    else change();
    tell("Case "+reply.id+" · "+words(reply.status));
  }catch(err){if(!ctrl.signal.aborted)fail(err);}
  finally{pending.current=null;work(false);}
 }
 return <section className="stack customer">
  <header className="split"><p className="caption muted">Personal workspace · Ownership changes</p>
   {!task&&<Button variant="secondary" disabled={locked} onClick={()=>{tell("");void active.refetch();}}>Refresh transfers</Button>}
  </header>
  {!task&&!site&&<div className="cluster">
   {Object.entries({"":"Received invitations",TRANSFER_PENDING:"Pending transfers",ACTIVE:"Active properties"}).map(([v,label])=>
    <Button key={v} disabled={busy} aria-pressed={status===v} variant={status===v?"primary":"secondary"} onClick={()=>browse(v)}>{label}</Button>)}
  </div>}
  {site&&<div className="split"><h2>{site.title}</h2>{!task&&<Button variant="ghost" disabled={busy} onClick={()=>{change();pick(undefined);}}>Back to properties</Button>}</div>}
  {locked&&<p role="status">Checking ownership records…</p>}
  {!task&&active.error&&<Problem value={active.error}/>}
  {!task&&!active.error&&!active.isFetching&&<div className="panel stack">
    {!status&&incoming.data&&<>
     <h2>Transfers addressed to you</h2>
     <p>Only invitations addressed to your verified email appear here.</p>
     {!incoming.data.length&&<p>No incoming ownership transfers.</p>}
     {incoming.data.map(summary)}
    </>}
    {status&&!site&&properties.data&&<>
     <h2>{status==="ACTIVE"?"Select an active property":"Review a pending transfer"}</h2>
     {properties.data.items.length===0&&<p>No matching properties on this page.</p>}
     {properties.data.items.filter(p=>p.status===status).map(p=>
      <div key={p.id} className="customer-row split"><div><h3>{p.title}</h3><p>{p.id}</p></div>
       <Button variant="secondary" onClick={()=>{change();pick(p);}}>Review {p.title}</Button></div>)}
     <div className="cluster">
       {pages.length>0&&<Button variant="ghost" onClick={()=>move(pages.slice(0,-1))}>Previous properties</Button>}
       {properties.data.next_cursor&&<Button variant="secondary" onClick={()=>move([...pages,properties.data.next_cursor!])}>More properties</Button>}
     </div>
    </>}
    {site&&current.data&&<>
     {current.data.item?summary(current.data.item):<p>No ownership change case has been opened for this property.</p>}
     {site.status==="ACTIVE"&&(!current.data.item||["REJECTED","CANCELLED","COMPLETED"].includes(current.data.item.status))&&action("open")}
    </>}
  </div>}
  {task&&<section className="panel stack">
    <h2>{labels[task]}</h2>
    {row&&summary(row)}
    <form className="stack" onSubmit={submit}>
     <fieldset disabled={locked} className="stack" style={{border:0,margin:0,padding:0,minWidth:0}}>
      {task==="open"&&<>
       <p>Property · {site!.id}</p>
       <p>Opening a case puts the property on hold and can pause listings. The recipient must accept before you can submit evidence. Completed sales have a separate option in Sales.</p>
       <label className="field">Transfer type<select name="kind">{["TRANSFER","SUCCESSION","INCAPACITY"].map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>
       <Field label="Recipient account email" type="email" name="email" required/>
       <Field label="Confirm recipient email" type="email" name="confirm" required/>
       <Field label="Reason for transfer" name="reason" maxLength={2000}/>
      </>}
      {task==="accept"&&<p>Confirm the exact property and case with the sender. Acceptance lets them submit evidence. Ownership still requires an independent review.</p>}
      {task==="cancel"&&<p>Cancellation closes this case and releases the hold. Check any paused listings separately.</p>}
      {task==="submit"&&<>
       <p>Submit up to 20 private documents for review. Once submitted you cannot cancel the case here.</p>
       {files.map((f,i)=><div className="stack customer-row" key={i}>
        <label className="field">Document type {i+1}<select value={f.kind} onChange={e=>attach(files.map((file,n)=>i===n?{kind:e.target.value as FileSlot["kind"]}:file))}>
         {kinds.map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>
        <AgreementFile key={f.kind} ownership={{propertyId:site!.id}} workspaceId={workspaceId} kind={f.kind} label={"Transfer document "+(i+1)}
          onFile={id=>attach(prev=>prev.map((r,n)=>n===i&&r.kind===f.kind?{...r,id}:r))}/>
       </div>)}
       <div className="cluster">{files.length<20&&<Button variant="secondary" onClick={()=>attach([...files,{kind:"DEED_OF_ASSIGNMENT"}])}>Add a document</Button>}
       {files.length>1&&<Button variant="ghost" onClick={()=>attach(files.slice(0,-1))}>Remove last document</Button>}</div>
      </>}
      <label className="check-label"><input required type="checkbox"/>I have checked the property, recipient and consequences</label>
      <div className="cluster"><Button type="submit" disabled={locked||step||task==="submit"&&files.some(f=>!f.id)}>Confirm {labels[task].toLowerCase()}</Button>
       <Button variant="ghost" onClick={()=>change()}>Go back without changes</Button></div>
     </fieldset>
    </form>
    {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
      work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
      catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
    }}/>}
  </section>}
  {!step&&<Problem value={error}/>} {note&&<p role="status">{note}</p>}
 </section>;
}
