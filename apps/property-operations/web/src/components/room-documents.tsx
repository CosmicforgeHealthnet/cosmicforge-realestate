"use client";

import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {Mandate} from "@/lib/mandate-data";
import type {SharedItem,Parts,FileLink} from "@/lib/room-data";
import type {Workspace} from "@/lib/contracts";
import {inspectEvidence,sendEvidence} from "@/lib/media-upload";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

export function RoomDocuments({workspace,mandate,back}:{workspace:Workspace;mandate:Mandate;back:()=>void}){
 const ref={workspaceId:workspace.id,mandateId:mandate.id};
 const [selected,open]=useState<SharedItem>();
 const [notice,tell]=useState("");
 const query=useQuery({queryKey:["room",ref],enabled:!selected,queryFn:({signal})=>call<{items:SharedItem[]}>("room-documents",ref,signal)});
 if(selected)return <DocumentReview workspace={workspace} mandate={mandate} item={selected} back={msg=>{open(undefined);tell(msg??"");query.refetch();}}/>;
 return <section className="panel stack proposal-review">
  <div className="split"><h2>Mandate documents</h2><Button variant="ghost" onClick={back}>Back to mandate</Button></div>
  <p>{workspace.name} · {mandate.title}</p>
  {notice&&<p role="status">{notice}</p>}
  {query.isFetching&&<p role="status">Checking shared documents…</p>}
  {query.isError?<><Problem value={query.error}/><Button onClick={()=>query.refetch()}>Retry</Button></>:query.data&&<>
    {!query.data.items.length&&<p>No documents shared or requested.</p>}
    {query.data.items.length===500&&<p>Showing the latest 500 records supplied by the service.</p>}
    {query.data.items.map(v=><div key={v.id} className="split">
     <div><strong>{v.label}</strong><p>{words(v.category)} · {words(v.state)} {v.required&&"· Required"}</p>
     {v.due_on&&<p>Due {v.due_on.slice(0,10)}</p>}</div>
     <Button variant="secondary" disabled={query.isFetching} aria-label={"Review document "+v.label} onClick={()=>open(v)}>Review document</Button>
    </div>)}
   </>}
 </section>;
}
type Ticket={mediaId:string;digest:string};
type Scan={media_id:string;status:string};
function DocumentReview({workspace,mandate,item,back}:{workspace:Workspace;mandate:Mandate;item:SharedItem;back:(message?:string)=>void}){
 const base={workspaceId:workspace.id,mandateId:mandate.id};
 const ref={...base,documentId:item.id,version:item.version};
 const [file,pick]=useState<File>();
 const [ticket,reserve]=useState<Ticket>();
 const [progress,setProgress]=useState(0);
 const [scan,status]=useState<string>();
 const [link,permit]=useState<FileLink>();
 const [error,fail]=useState<unknown>();
 const [busy,sending]=useState(false);
 const control=useRef<AbortController|null>(null);
 const keys=useRef(new Map<string,string>());
 const intent=(s:string)=>{if(!keys.current.has(s))keys.current.set(s,v7());return keys.current.get(s)!;};
 useEffect(()=>()=>{control.current?.abort();},[]);
 async function perform(task:(signal:AbortSignal)=>Promise<void>){
  if(control.current)return;
  const controller=new AbortController();
  control.current=controller;sending(true);fail(undefined);
  try{await task(controller.signal);}
  catch(e){fail(controller.signal.aborted?new ApiProblem(0,"UPLOAD_CANCELLED"):e);}
  finally{control.current=null;sending(false);}
 }
 async function upload(signal:AbortSignal){
  if(!file)return;
  const {bytes,...meta}=await inspectEvidence(file);
  const digest=meta.checksum_sha256;
  let mediaId=ticket?.digest===digest?ticket.mediaId:undefined;
  if(!mediaId){
   const response=await call<{media_id:string}>("room-upload",{...ref,...meta,intent:intent("upload:"+file.name+digest)},signal);
   mediaId=response.media_id;reserve({mediaId,digest});
  }
  const data={...base,mediaId};
  const parts=await call<Parts>("room-parts",data,signal);
  const count=parts.part_count,size=parts.part_size_bytes,received=parts.received??[];
  const numbers=new Set([...received,...parts.next.map(v=>v.number)]);
  if(Math.ceil(bytes.byteLength/size)!==count||numbers.size!==count||received.length+parts.next.length!==count||
     [...numbers].some(n=>n>count)||Date.parse(parts.expires_at)<=Date.now())throw new ApiProblem(409,"PARTS_CHANGED");
  let done=received.length;
  setProgress(done/count);
  for(const part of parts.next){
   const start=(part.number-1)*size;
   if(part.size_bytes!==Math.min(size,bytes.byteLength-start)||Date.parse(part.expires_at)<=Date.now()||
     Object.keys(part.headers??{}).some(k=>/^(authorization|proxy-authorization|cookie|host|transfer-encoding)$/i.test(k)))throw new ApiProblem(409,"PARTS_CHANGED");
   await sendEvidence({...part,headers:part.headers??undefined},bytes.slice(start,start+part.size_bytes),signal);
   setProgress(++done/count);
  }
  const result=await call<Scan>("room-complete",{...data,intent:intent("complete:"+mediaId)},signal);
  status(result.status);pick(undefined);
 }
 function attach(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!ticket||scan!=="READY")return;
  const provenance=String(new FormData(e.currentTarget).get("source")).trim();
  perform(async signal=>{
   const record=await call<SharedItem>("room-attach",{...ref,mediaId:ticket.mediaId,provenance,intent:intent(ticket.mediaId+provenance)},signal);
   back(record.label+" · "+words(record.state)+" · Revision "+record.revision);
  });
 }
 function access(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  const purpose=String(new FormData(e.currentTarget).get("purpose")).trim();
  permit(undefined);
  perform(async signal=>permit(await call<FileLink>("room-file",{...ref,purpose,intent:v7()},signal)));
 }
 const canProvide=item.requested_from==="CLIENT"&&["ACTIVE","PAUSED"].includes(mandate.state);
 return <section className="panel stack proposal-review">
  <div className="split"><h2>{item.label}</h2><Button disabled={busy} variant="ghost" onClick={()=>back()}>All documents</Button></div>
  <p>{workspace.name} · {mandate.title}</p>
  <p>{words(item.category)} · {words(item.state)} · Revision {item.revision}</p>
  {item.reason&&<p role="status">{item.reason}</p>}
  {item.provenance&&<p>Source · {item.provenance}</p>}
  {item.state==="QUARANTINED"?<p role="alert">This file is locked. Only a different, scanned copy can be provided.</p>:item.media_id&&<>
   <form onSubmit={access} className="cluster">
    <Field name="purpose" label="Reason for opening" required minLength={3} maxLength={100}/>
    <Button disabled={busy} variant="secondary" type="submit">Request document access</Button>
   </form>
   {link&&<><p>{link.watermark} · Expires {new Date(link.expires_at).toLocaleString("en-NG")}</p>
    <a className="button secondary" href={link.url} target="_blank" rel="noopener noreferrer" onClick={e=>{if(Date.parse(link.expires_at)<=Date.now()){e.preventDefault();permit(undefined);fail(new ApiProblem(409,"LINK_EXPIRED"));}}}>Open private document</a></>}
  </>}
  <Problem value={error}/>
  {canProvide&&<>
   <h3>{item.media_id?"Provide a new revision":"Provide requested document"}</h3>
   <p>PDF, JPEG or PNG up to 15 MB. After scanning, confirm sharing with the appointed professional.</p>
   {!scan&&<><Field label="Choose private document" type="file" accept=".pdf,.jpg,.jpeg,.png" disabled={busy} onChange={e=>{pick(e.target.files?.[0]);setProgress(0);fail(undefined);}}/>
    {busy&&file&&<progress aria-label="Upload progress" value={progress} max={1}/>}
    <div className="cluster"><Button disabled={busy||!file} onClick={()=>perform(upload)}>{ticket?"Resume upload":"Upload for scanning"}</Button>
    {busy&&file&&<Button variant="ghost" onClick={()=>control.current?.abort()}>Cancel upload</Button>}</div></>}
   {scan&&ticket&&<>
    <p role="status">Scan status · {words(scan)}</p>
    {scan!=="READY"?<Button disabled={busy} onClick={()=>perform(async signal=>status((await call<Scan>("room-scan",{...base,mediaId:ticket.mediaId},signal)).status))}>Check scan status</Button>:
     <form className="stack" onSubmit={attach}>
      <Field name="source" label="Document source" minLength={3} maxLength={500} required/>
      <label><input type="checkbox" required/> I can share this file for {mandate.title}.</label>
      <Button disabled={busy} type="submit">Share document</Button>
     </form>}
    <Button disabled={busy} variant="ghost" onClick={()=>{reserve(undefined);status(undefined);keys.current.clear();setProgress(0);}}>Choose another file</Button>
   </>}
  </>}
 </section>;
}
