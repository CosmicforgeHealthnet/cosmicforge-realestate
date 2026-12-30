"use client";

import {ProfessionalQuality} from "./professional-quality";
import {FileHandover} from "./file-handover";
import {RoomDocuments} from "./room-documents";
import {ProfessionalInvoices} from "./professional-invoices";
import {MandateRegister,registers} from "./mandate-register";
import type {DeskSection} from "@/lib/mandate-register";
import {useState,useRef,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Mandate,MandateRow,Revision} from "@/lib/mandate-data";
import type {Workspace} from "@/lib/contracts";
import {money} from "./listing-market";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";

type Review={row:Mandate;change?:Revision;accept?:boolean};
const day=(v:string|null)=>v?.slice(0,10);
export function ProfessionalMandates({workspace,back}:{workspace:Workspace;back:()=>void}){
 const ref={workspaceId:workspace.id};
 const [feedback,quality]=useState(false);
 const [handover,transfer]=useState(false);
 const [room,documents]=useState(false);
 const [billing,invoices]=useState(false);
 const [register,show]=useState<DeskSection>();
 const [cursor,page]=useState<string>();
 const [mandateId,select]=useState<string>();
 const [review,open]=useState<Review>();
 const [error,setError]=useState<unknown>();
 const [notice,tell]=useState("");
 const [pending,sending]=useState(false);
 const token=useRef({key:"",intent:""});
 const key=["mandates",workspace.id,workspace.membership_version];
 const list=useQuery({queryKey:[...key,cursor],enabled:!mandateId,queryFn:({signal})=>call<{items:MandateRow[];next_cursor:string|null}>("mandates",{...ref,cursor},signal)});
 const detail=useQuery({queryKey:[...key,"detail",mandateId],enabled:!!mandateId&&!review&&!register&&!billing&&!room&&!handover&&!feedback,queryFn:({signal})=>call<Mandate>("mandate",{...ref,mandateId},signal)});
 const current=mandateId?detail:list;
 const row=review?.row??detail.data;
 function choose(v?:Review){setError(undefined);tell("");open(v);}
 async function send(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending||!review||mandateId!==review.row.id)return;
  const {change,accept}=review;
  const payload={...ref,mandateId,version:review.row.version,...(change?{changeId:change.id,digest:change.digest,accept}:{reason:new FormData(e.currentTarget).get("reason")})};
  const hash=JSON.stringify(payload);
  if(token.current.key!==hash)token.current={key:hash,intent:v7()};
  sending(true);setError(undefined);
  try{
   await call(change?"mandate-answer":"mandate-end",{...payload,intent:token.current.intent});
   open(undefined);tell(change?(accept?"Change accepted.":"Change declined."):"Mandate terminated.");
   await detail.refetch();
  }catch(e){setError(e);}finally{sending(false);}
 }
 if(feedback&&row)return <ProfessionalQuality workspace={workspace} mandate={row} back={()=>{quality(false);detail.refetch();}}/>;
 if(handover&&row)return <FileHandover workspace={workspace} from={row} back={()=>{transfer(false);detail.refetch();}}/>;
 if(room&&row)return <RoomDocuments workspace={workspace} mandate={row} back={()=>{documents(false);detail.refetch();}}/>;
 if(billing&&row)return <ProfessionalInvoices workspace={workspace} mandate={row} back={()=>{invoices(false);detail.refetch();}}/>;
 if(register&&row)return <MandateRegister key={row.id+register} workspace={workspace} mandate={row} section={register} back={()=>{show(undefined);detail.refetch();}}/>;
 return <section className="panel stack proposal-review">
   <div className="split"><h2>Professional mandates</h2>
    <Button variant="ghost" disabled={pending} onClick={()=>{choose();if(mandateId){select(undefined);list.refetch();}else back();}}>{mandateId?"All mandates":"Back to professionals"}</Button>
   </div>
   <p>{workspace.name}</p>
   {current.isFetching&&<p role="status">Reading mandates…</p>}
   {current.isError&&<><Problem value={current.error}/><Button onClick={()=>current.refetch()}>Reload mandates</Button></>}
   {notice&&<p role="status">{notice}</p>}
   {!mandateId&&list.data&&<>
    {!list.data.items.length&&<p>No mandates on this page.</p>}
    <ul className="section-list">{list.data.items.map(m=><li className="split" key={m.id}>
     <div><strong>{m.title}</strong><p>{words(m.service)} · {words(m.state)} · {money(m.currency,m.fee_minor)}</p></div>
     <Button variant="secondary" data-professional-step="mandate-item" aria-label={"Open mandate "+m.title} onClick={()=>select(m.id)}>Open mandate</Button>
    </li>)}</ul>
    <div className="cluster">
     {cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>First page</Button>}
     {list.data.next_cursor&&<Button onClick={()=>page(list.data.next_cursor??undefined)}>Next page</Button>}
    </div>
   </>}
   {mandateId&&row&&!detail.isError&&<>
    <header className="proposal-brief">
     <div className="split"><span>{words(row.service)} · {row.jurisdiction}</span><strong>{words(row.state)}</strong></div>
     <h3>{row.title}</h3>
     <p>{row.property_label} {row.property_ref}</p>
     <span className="caption muted">Mandate · {row.id}</span>
    </header>
    <dl className="proposal-terms" tabIndex={-1} data-professional-step="mandate-terms">
     <dt>Agreed fee</dt><dd>{money(row.currency,row.fee_minor)}{row.source_fee?" · Set by the original appointment":""}</dd>
     <dt>Expense limit</dt><dd>{money(row.currency,row.expense_cap_minor)}</dd>
     <dt>Term</dt><dd>{day(row.starts_on)??"Start to be agreed"} to {day(row.ends_on)??"No end recorded"}</dd>
     {row.client_accepted_at&&<><dt>Client accepted</dt><dd>{row.client_accepted_by} · {day(row.client_accepted_at)}</dd></>}
     {row.provider_accepted_at&&<><dt>Provider accepted</dt><dd>{day(row.provider_accepted_at)}</dd></>}
    </dl>
    {row.end_reason&&<p>Reason for ending · {row.end_reason}</p>}
    {review?<form className="stack" onSubmit={send}>
      {review.change?<><h3>{review.accept?"Accept change":"Decline change"}</h3>
        <ChangeTerms row={row} change={review.change}/><p>This decision does not authorise a payment.</p></>:
        <><h3>End mandate</h3><p>This ends the appointment. Existing obligations may remain.</p>
         <Field name="reason" label="Reason for ending" minLength={5} maxLength={500} required/></>}
      <label><input type="checkbox" required/> I reviewed this decision for {workspace.name} and have authority to proceed.</label>
      <Problem value={error}/>
      <div className="cluster"><Button type="submit" disabled={pending}>{review.change?"Confirm change decision":"Confirm termination"}</Button>
       <Button variant="ghost" disabled={pending} onClick={()=>choose()}>Cancel</Button></div>
    </form>:<>
     <nav className="cluster" aria-label="Mandate records">
       {(Object.keys(registers) as DeskSection[]).map(name=><Button variant="secondary" key={name} onClick={()=>{tell("");show(name);}}>{registers[name]}</Button>)}
       <Button variant="secondary" onClick={()=>{tell("");invoices(true);}}>Invoices</Button>
       <Button variant="secondary" onClick={()=>{tell("");documents(true);}}>Documents</Button>
       {row.provider_accepted_at&&<Button variant="secondary" onClick={()=>quality(true)}>Service feedback</Button>}
       {row.provider_accepted_at&&["TERMINATED","COMPLETED","CLOSED","EXPIRED"].includes(row.state)&&<Button variant="secondary" onClick={()=>transfer(true)}>Hand over files</Button>}
     </nav>
     <h3>Professional team</h3>
     {!row.members?.length&&<p>No members returned.</p>}
     {row.members?.map((t,i)=><div key={i}><strong>{words(t.discipline)} · {words(t.role)} · {t.active?"Active":"Ended"}</strong><p className="caption muted">{t.account_id}</p></div>)}
     <h3>Proposed changes</h3>
     {!row.changes?.length&&<p>No changes returned.</p>}
     {row.changes?.map(c=><article key={c.id} className="panel stack">
      <ChangeTerms row={row} change={c}/>
      {c.state==="PROPOSED"&&(["ACTIVE","PAUSED"].includes(row.state)||row.state==="EXPIRED"&&c.kind==="EXTENSION")&&<div className="cluster">
       <Button variant="secondary" onClick={()=>choose({row,change:c,accept:true})}>Accept change</Button>
       <Button variant="secondary" onClick={()=>choose({row,change:c,accept:false})}>Decline change</Button></div>}
     </article>)}
     {(row.members?.length===100||row.changes?.length===100)&&<p>The service returns up to 100 team members and 100 changes.</p>}
     <div className="cluster"><Button variant="secondary" onClick={()=>detail.refetch()}>Refresh mandate</Button>
      {["PENDING","ACTIVE","PAUSED"].includes(row.state)&&<Button variant="ghost" onClick={()=>choose({row})}>End mandate</Button>}
     </div>
    </>}
   </>}
 </section>;
}
function ChangeTerms({row,change:c}:{row:Mandate;change:Revision}){
 const cap=c.kind==="EXPENSE_CAP";
 return <div className="stack">
  <strong>{words(c.kind)} · {words(c.state)}</strong><p>{c.description}</p>
  {c.ends_on&&<p>New end date · {day(c.ends_on)}</p>}
  {c.amount_minor>0&&<p>{cap?"Expense limit":"Fee"} increase · {money(row.currency,c.amount_minor)}
   {c.state==="PROPOSED"&&" · Proposed total "+money(row.currency,c.amount_minor+(cap?row.expense_cap_minor:row.fee_minor))}</p>}
 </div>;
}
