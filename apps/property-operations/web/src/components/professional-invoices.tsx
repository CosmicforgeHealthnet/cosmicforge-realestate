"use client";

import {CompanyChargeApproval} from "./company-charge-approval";
import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Mandate} from "@/lib/mandate-data";
import type {Workspace} from "@/lib/contracts";
import type {Invoice,InvoiceDetail,ProfessionalCharge,ExternalRecord} from "@/lib/professional-billing";
import {money} from "./listing-market";
import {words} from "./dashboard";
import {Button,Problem} from "./ui";

type Choice={action:"consent"|"dispute"|"external"|"sync";title:string;approvalId?:string;approve?:boolean;open?:boolean;external?:ExternalRecord};
type Review=Choice&{item:ProfessionalCharge};
const day=(v:string)=>v.slice(0,10);

export function ProfessionalInvoices({workspace,mandate:m,back}:{workspace:Workspace;mandate:Mandate;back:()=>void}){
 const [pages,turn]=useState<string[]>([]);
 const [invoiceId,view]=useState<string>();
 const [chargeId,inspect]=useState<string>();
 const [pending,sending]=useState(false);
 const [notice,tell]=useState("");
 const [error,setError]=useState<unknown>();
 const [review,select]=useState<Review>();
 const token=useRef({key:"",intent:""});
 const ref={workspaceId:workspace.id,mandateId:m.id};
 const key=["professional-billing",workspace.membership_version,ref];
 const cursor=pages.at(-1);
 const list=useQuery({queryKey:[...key,cursor],enabled:!invoiceId,queryFn:({signal})=>call<{items:Invoice[];next_cursor:string|null}>("professional-invoices",{...ref,cursor},signal)});
 const bill=useQuery({queryKey:[...key,invoiceId,"bill"],enabled:!!invoiceId&&!review,queryFn:({signal})=>call<InvoiceDetail>("professional-invoice",{...ref,invoiceId},signal)});
 const charge=useQuery({queryKey:[...key,invoiceId,chargeId],enabled:!!chargeId&&!review,queryFn:({signal})=>call<ProfessionalCharge>("professional-charge",{...ref,invoiceId,chargeId},signal)});
 const current=!invoiceId?list:bill.isError||!chargeId?bill:charge;
 const c=review?.item??charge.data,i=bill.data;
 const next=list.data?.next_cursor;
 const choose=(v?:Review)=>{select(v);tell("");setError(undefined);};
 function leave(){
   choose();
   if(chargeId){inspect(undefined);bill.refetch();}
   else if(invoiceId){view(undefined);list.refetch();}
   else back();
 }
 async function confirm(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending||!review||!c||!i||c.id!==chargeId||i.id!==invoiceId)return;
  const {action,approve,external,open}=review;
  const payload={...ref,invoiceId,chargeId,version:c.version,digest:c.digest,currency:c.currency,amount:c.amount_minor,
   ...(action==="sync"?{}:{reason:new FormData(e.currentTarget).get("reason")}),
   approve,open,approvalId:review.approvalId,externalId:external?.id,revision:external?.version};
  const hash=JSON.stringify(payload);
  if(token.current.key!==hash)token.current={key:hash,intent:v7()};
  setError(undefined);sending(true);
  try{
   const result=await call<{state:string}>("professional-"+action,{...payload,intent:token.current.intent});
   select(undefined);
   tell(action==="dispute"?open?"Dispute opened.":"Dispute withdrawn.":action==="sync"?"Collection status · "+words(result.state):
      action==="external"?"External record · "+words(result.state):approve?"Charge approved. No payment initiated.":"Charge declined.");
   await Promise.all([charge.refetch(),bill.refetch()]);
  }catch(e){setError(e);}finally{sending(false);}
 }
 const active=c&&i&&c.currency===i.currency&&i.charges?.some(x=>x.id===c.id&&x.digest===c.digest&&x.amount_minor===c.amount_minor);
 const reasonRequired=review?.action==="dispute"||review?.approve===false;
 return <section className="panel stack mandate-register">
  <div className="split"><h2>{chargeId?"Charge review":invoiceId?"Invoice":"Issued invoices"}</h2>
   <Button variant="ghost" disabled={pending} onClick={leave}>{chargeId?"Back to invoice":invoiceId?"All invoices":"Back to mandate"}</Button></div>
  <div className="proposal-brief"><strong>{m.title}</strong><p>{workspace.name} · {words(m.service)}</p><p>{m.property_label} {m.property_ref}</p></div>
  {notice&&<p role="status">{notice}</p>}
  {current.isFetching&&<p role="status">Reading billing records…</p>}
  {current.isError&&<><Problem value={current.error}/><Button onClick={()=>current.refetch()}>Reload billing records</Button></>}
  {!current.isError&&!invoiceId&&list.data&&<>
    {!list.data.items.length&&<p>No issued invoices on this page.</p>}
    {list.data.items.map(x=><div key={x.id} className="split">
      <div><strong>{x.number} · {money(x.currency,x.total_minor)}</strong><p>{day(x.issued_at)} · {words(x.state)}</p></div>
      <Button variant="secondary" aria-label={"Open invoice "+x.number} onClick={()=>view(x.id)}>Open invoice</Button>
    </div>)}
    <div className="cluster">{cursor&&<Button variant="ghost" onClick={()=>turn(pages.slice(0,-1))}>Previous page</Button>}
      {next&&!pages.includes(next)&&<Button onClick={()=>turn([...pages,next])}>Next page</Button>}</div>
  </>}
  {!current.isError&&i&&invoiceId&&<>
   <h3>{i.number} · {day(i.issued_at)} · {words(i.state)}</h3>
   {!chargeId?<InvoiceBody bill={i} inspect={inspect}/>:c&&!active?<p role="alert">Charge details changed. Return to the invoice and check again.</p>:c&&<>
    <div className="stack mandate-entry">
     <h3>{c.label} · {words(c.component)}</h3>
     <strong className="work-amount">{money(c.currency,c.amount_minor)}</strong>
     <span>Due {day(c.due_on)} · {words(c.state)}</span>
     {c.reason&&<p>{c.reason}</p>}
     {c.disputed_at&&<p role="status">Disputed on {day(c.disputed_at)} · {c.dispute}</p>}
     {c.approved_at&&<p>Approved on {day(c.approved_at)}</p>}
     {c.intent_id&&<><p>Payment reference · {c.intent_id}</p><p>{words(c.line_state)} {c.checked_at&&"· Checked "+day(c.checked_at)}</p>
      <dl>{([["Net",c.net_minor],["Released",c.released_minor],["Reserved",c.reserved_minor],["Paid out",c.paid_out_minor],["Refunded",c.refunded_minor]] as const).map(([label,n])=><div key={label}><dt>{label}</dt><dd>{money(c.currency,n)}</dd></div>)}</dl></>}
     <details><summary>Charge references</summary><p>{c.id}</p><p>Terms · {c.digest}</p></details>
    </div>
    {review?<form className="stack" onSubmit={confirm}>
      <h3>{review.title}</h3>
      {review.external&&<External row={review.external}/>}
      {review.approvalId&&<p>One-use company approval · {review.approvalId}</p>}
      <p>{review.action==="external"?"Confirm only a payment already made outside Ownesto. Check the original receipt and reference.":
        review.action==="dispute"?review.open?"Opening a dispute stops pending payouts. It does not issue a refund.":"Withdrawing allows eligible payouts to resume.":
        review.action==="sync"?"Check the existing payment with Payment Service. An uncertain result may still be pending.":"This records your decision. Payment needs a separate authorisation."}</p>
      {review.action!=="sync"&&<label className="field">{reasonRequired?"Reason":"Reason (optional)"}<textarea name="reason" required={reasonRequired} minLength={review.action==="dispute"?5:1} maxLength={review.action==="dispute"?2000:review.external?500:1000}/></label>}
      <label><input type="checkbox" required/> I reviewed this charge and can act for {workspace.name}.</label>
      <Problem value={error}/>
      <div className="cluster"><Button type="submit" disabled={pending}>Confirm {review.title.toLowerCase()}</Button><Button variant="ghost" disabled={pending} onClick={()=>choose()}>Cancel</Button></div>
    </form>:<>
     {i.external_payments?.filter(x=>x.charge_id===c.id).map(x=><div key={x.id} className="panel stack">
       <External row={x}/>
       {x.state==="RECORDED"&&<div className="cluster">
        {!c.disputed_at&&["PROPOSED","APPROVED"].includes(c.state)&&<Button disabled={pending} onClick={()=>choose({item:c,action:"external",external:x,approve:true,title:"External payment"})}>Confirm prior payment</Button>}
        <Button variant="secondary" disabled={pending} onClick={()=>choose({item:c,action:"external",external:x,approve:false,title:"Record rejection"})}>Reject record</Button></div>}
     </div>)}
     {["COLLECTING","UNKNOWN"].includes(c.state)&&<p>Payment outcome pending. Do not start another payment.</p>}
     {c.state==="APPROVED"&&<p>Approved for collection. Checkout requires separate confirmation of beneficiary, fees and total. Those details are unavailable here.</p>}
     {workspace.kind==="BUSINESS"&&c.state==="PROPOSED"&&!c.disputed_at&&<CompanyChargeApproval key={c.id+c.version} workspaceId={workspace.id} charge={c}
       select={approvalId=>choose({item:c,action:"consent",approve:true,approvalId,title:"Charge approval"})}/>}
     <div className="cluster">
      {c.state==="PROPOSED"&&<>
       {workspace.kind==="INDIVIDUAL"&&!c.disputed_at&&<Button disabled={pending} onClick={()=>choose({item:c,action:"consent",approve:true,title:"Charge approval"})}>Approve charge</Button>}
       <Button variant="secondary" disabled={pending} onClick={()=>choose({item:c,action:"consent",approve:false,title:"Charge rejection"})}>Decline charge</Button>
      </>}
      {["COLLECTING","UNKNOWN"].includes(c.state)&&<Button disabled={pending} onClick={()=>choose({item:c,action:"sync",title:"Payment status check"})}>Check collection</Button>}
      {!["CANCELLED","FAILED"].includes(c.state)&&<Button variant="secondary" disabled={pending} onClick={()=>choose({item:c,action:"dispute",open:!c.disputed_at,title:c.disputed_at?"Dispute withdrawal":"Charge dispute"})}>{c.disputed_at?"Withdraw dispute":"Dispute charge"}</Button>}
      <Button variant="ghost" disabled={pending} onClick={()=>{charge.refetch();bill.refetch();}}>Refresh charge</Button>
     </div>
    </>}
   </>}
  </>}
 </section>;
}
function External({row:x}:{row:ExternalRecord}){
 return <div className="stack mandate-entry"><strong>External payment · {words(x.state)}</strong>
  <p>{words(x.method)} · {money(x.currency,x.amount_minor)} · {day(x.paid_on)}</p>
  <p>Reference · {x.reference}</p><p>Receipt · {x.media_id}</p><p>SHA-256 · {x.sha256}</p>{x.reason&&<p>{x.reason}</p>}</div>;
}
function InvoiceBody({bill:i,inspect}:{bill:InvoiceDetail;inspect:(id:string)=>void}){
 const cash=(v:number)=>money(i.currency,v);
 return <div className="stack mandate-entry">
  {i.notes&&<p>{i.notes}</p>}{i.reason&&<p>{i.reason}</p>}
  {i.lines.map((l,n)=><div className="split" key={n}><div><strong>{l.description}</strong><p>{words(l.component)} {l.tax_code}</p></div>
    <div>{cash(l.amount_minor)}<p className="caption muted">Included tax · {cash(l.tax_minor)}</p></div></div>)}
  <dl>{([["Fees",i.fee_minor],["Expenses",i.expense_minor],["Included tax",i.tax_minor],["Original total",i.total_minor],["Credited",i.credited_minor]] as const)
    .map(([label,n])=><div key={label}><dt className="caption muted">{label}</dt><dd><strong>{cash(n)}</strong></dd></div>)}</dl>
  <h3>Instalment schedule</h3>
  {i.instalments.map((s,n)=><p key={n}>{s.label} · {s.due_on} · {cash(s.amount_minor)}</p>)}
  <h3>Charges</h3>
  {i.charges?.map(c=><div className="split" key={c.id}><p>{c.label} · {cash(c.amount_minor)} · {words(c.state)} {c.disputed_at&&"· Disputed"}</p>
    <Button variant="secondary" aria-label={"Review charge "+c.sequence} onClick={()=>inspect(c.id)}>Review charge</Button></div>)}
  {i.credit_notes?.map(x=><p key={x.id}>Credit {x.number} · {cash(x.amount_minor)} · {x.reason} {x.refund_needed&&"· Refund required"}</p>)}
  {i.refunds?.map(x=><p key={x.id}>Refund · {cash(x.amount_minor)} · {words(x.state)} · {day(x.checked_at)}</p>)}
 </div>;
}
