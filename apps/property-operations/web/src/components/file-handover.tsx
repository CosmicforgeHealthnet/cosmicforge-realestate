"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Mandate,MandateRow} from "@/lib/mandate-data";
import type {SharedItem} from "@/lib/room-data";
import type {DeliveredRow} from "@/lib/delivered-reports";
import type {HandoverReceipt} from "@/lib/handover";
import type {Workspace} from "@/lib/contracts";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Page<T>={items:T[];next_cursor:string|null};
function toggle<T extends {id:string}>(list:T[],item:T){return list.some(v=>v.id===item.id)?list.filter(v=>v.id!==item.id):[...list,item];}
export function FileHandover({workspace,from,back}:{workspace:Workspace;from:Mandate;back:()=>void}){
 const workspaceId=workspace.id,mandateId=from.id;
 const [to,choose]=useState<MandateRow>();
 const [cursor,page]=useState<string>();
 const [selected,files]=useState<SharedItem[]>([]);
 const [reports,documents]=useState<DeliveredRow[]>([]);
 const [step,move]=useState<"target"|"files"|"reports"|"review">("target");
 const [busy,sending]=useState(false);
 const [error,fail]=useState<unknown>();
 const [receipt,finish]=useState<HandoverReceipt>();
 const token=useRef({key:"",intent:""});
 const key=["handover",workspaceId,mandateId];
 const recipients=useQuery({queryKey:[...key,"target",cursor],enabled:step==="target",queryFn:({signal})=>call<Page<MandateRow>>("mandates",{workspaceId,cursor},signal)});
 const source=useQuery({queryKey:[...key,"files"],enabled:step==="files",queryFn:({signal})=>call<{items:SharedItem[]}>("room-documents",{workspaceId,mandateId},signal)});
 const history=useQuery({queryKey:[...key,"reports",cursor],enabled:step==="reports",queryFn:({signal})=>call<Page<DeliveredRow>>("delivered-reports",{workspaceId,cursor},signal)});
 const available=recipients.data?.items.filter(t=>t.state==="ACTIVE"&&t.id!==mandateId&&t.lead_id);
 const eligible=source.data?.items.filter(f=>f.media_id&&["PROVIDED","ACCEPTED"].includes(f.state));
 const delivered=history.data?.items.filter(r=>r.mandate_id===from.id);
 const collection=step==="target"?recipients:step==="files"?source:history;
 const next=step==="target"?recipients.data?.next_cursor:history.data?.next_cursor;
 const count=selected.length+reports.length;
 function go(name:typeof step){move(name);page(undefined);fail(undefined);}
 async function confirm(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(!to||busy||!count||receipt)return;
  const action={workspaceId,mandateId,version:from.version,successor:to.id,successorVersion:to.version,lead:to.lead_id,
   reason:new FormData(e.currentTarget).get("reason"),reports:reports.map(r=>r.id),documents:selected.map(({id,version,sha256})=>({id,version,sha256}))};
  const key=JSON.stringify(action);
  if(token.current.key!==key)token.current={key,intent:v7()};
  fail(undefined);sending(true);
  try{finish(await call<HandoverReceipt>("mandate-handover",{...action,intent:token.current.intent}));}
  catch(e){fail(e);}finally{sending(false);}
 }
 return <section className="panel stack proposal-review">
  <div className="split"><h2>File handover</h2><Button variant="ghost" disabled={busy} onClick={back}>Back to mandate</Button></div>
  <header className="proposal-brief"><p>{workspace.name} · From {words(from.state)} mandate</p><h3>{from.title}</h3>
   <p>{from.property_label} · {from.id}</p></header>
  {to&&<div className="mandate-entry"><h3>To {to.title}</h3><p>{words(to.service)} · {to.property_label} {to.property_ref}</p>
   <p>Receiving mandate · {to.id}</p><p>Lead professional · {to.lead_id}</p></div>}
  {receipt?<p role="status">Handover recorded · {receipt.id} · {receipt.evidence_ids.length} documents and {receipt.report_ids.length} reports.</p>:<>
   {step!=="review"&&collection.isFetching&&<p role="status">Checking records…</p>}
   {step!=="review"&&collection.isError?<><Problem value={collection.error}/><Button onClick={()=>collection.refetch()}>Retry</Button></>:<>
    {step==="target"&&<>
     <h3>1 · Choose the receiving appointment</h3><p>Only active mandates in this workspace are eligible. Check the property and lead before sharing.</p>
     {available?.length===0&&<p>No active appointments on this page.</p>}
     {available?.map(m=><div key={m.id} className="split"><div><strong>{m.title}</strong><p>{m.property_label} · {m.id}</p><p>Lead · {m.lead_id}</p></div>
       <Button variant="secondary" onClick={()=>{choose(m);go("files");}}>Choose appointment</Button></div>)}
    </>}
    {step==="files"&&<>
      <h3>2 · Choose provided or accepted documents</h3>
      {eligible?.length===0&&<p>No eligible documents returned.</p>}
      {eligible?.map(d=><label key={d.id}><input type="checkbox" checked={selected.some(f=>f.id===d.id)} onChange={()=>files(toggle(selected,d))}/>
       {d.label} · Revision {d.revision} · {d.id}</label>)}
      <p>{selected.length} of 200 selected</p>
      <div className="cluster"><Button variant="ghost" onClick={()=>go("target")}>Change recipient</Button>
        <Button disabled={!eligible||selected.length>200} onClick={()=>go("reports")}>Choose reports</Button></div>
    </>}
    {step==="reports"&&<>
     <h3>3 · Choose reports delivered under this mandate</h3>
     {delivered?.length===0&&<p>No matching reports on this page.</p>}
     {delivered?.map(r=><label key={r.id}><input type="checkbox" checked={reports.some(f=>f.id===r.id)} onChange={()=>documents(toggle(reports,r))}/>
       {r.title} · Revision {r.revision} · {words(r.state)} · {r.id}</label>)}
     <p>{reports.length} of 100 selected</p>
     <div className="cluster"><Button variant="ghost" onClick={()=>go("files")}>Change documents</Button>
      <Button disabled={!count||reports.length>100} onClick={()=>go("review")}>Review handover</Button></div>
    </>}
    {(step==="target"||step==="reports")&&<div className="cluster">{cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First page</Button>}{next&&<Button onClick={()=>page(next)}>Next page</Button>}</div>}
   </>}
   {step==="review"&&to&&<form className="stack" onSubmit={confirm}>
    <h3>4 · Confirm each item</h3>
    {selected.map(d=><p key={d.id}>{d.label} · Revision {d.revision} · {d.id}</p>)}
    {reports.map(r=><p key={r.id}>{r.title} · Revision {r.revision} · {words(r.state)} · {r.id}</p>)}
    <p>The successor will receive copies. Both professionals are notified. This action cannot be undone here.</p>
    <Field name="reason" label="Reason for handover" required minLength={5} maxLength={1000}/>
    <label><input type="checkbox" required/> I checked the receiving appointment and can share these records.</label>
    <Problem value={error}/>
    <div className="cluster"><Button variant="ghost" disabled={busy} onClick={()=>go("reports")}>Change selection</Button>
     <Button type="submit" disabled={busy}>Confirm file handover</Button></div>
   </form>}
  </>}
 </section>;
}
