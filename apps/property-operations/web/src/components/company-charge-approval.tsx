"use client";

import {useState,useRef,type FormEvent} from "react";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {ProfessionalCharge} from "@/lib/professional-billing";
import type {CompanyApproval} from "@/lib/charge-approval";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";
import {money} from "./listing-market";

export function CompanyChargeApproval({workspaceId,charge:c,select}:{workspaceId:string;charge:ProfessionalCharge;select:(id:string)=>void}){
 const [mode,show]=useState<"read"|"ask"|"approve"|"reject">("read");
 const [data,set]=useState<CompanyApproval>();
 const [pending,sending]=useState(false);
 const [error,setError]=useState<unknown>();
 const token=useRef({key:"",intent:""});
 const a=data?.approval;
 const level=a?.policy.levels[a.level];
 function change(next:typeof mode){show(next);setError(undefined);}
 async function send(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending)return;
  const form=new FormData(e.currentTarget);
  const action=mode==="read"?"charge-approval-read":mode==="ask"?"charge-approval-request":"charge-approval-vote";
  const fields={workspaceId,invoiceId:c.invoice_id,mandateId:c.mandate_id,chargeId:c.id,version:c.version,digest:c.digest,
    ...(mode==="read"?{approvalId:form.get("reference")}:{reason:form.get("reason")}),
    ...(["approve","reject"].includes(mode)?{approvalId:a?.id,approvalVersion:data?.version,approve:mode==="approve"}:{})};
  const key=JSON.stringify(fields);
  if(token.current.key!==key)token.current={key,intent:v7()};
  setError(undefined);sending(true);
  if(mode==="read")set(undefined);
  try{
   const result=await call<CompanyApproval>(action,{...fields,...(mode==="read"?{}:{intent:token.current.intent})});
   set(result);change("read");
  }catch(e){setError(e);}finally{sending(false);}
 }
 return <div className="panel stack mandate-entry">
  <h3>Independent company approval</h3>
  <p>A different authorised member must review the exact charge. A company decision does not initiate payment.</p>
  {a&&<>
    <strong>{words(a.state)} · {money(c.currency,c.amount_minor)}</strong>
    <p>Approval reference · {a.id}</p>
    <p>Requested by · {a.requester_id}</p>
    <p>Deadline · {new Date(a.deadline).toLocaleString("en-NG")}</p>
    {level&&<p>Level {a.level+1} · {level.capability} · {level.count} required</p>}
    {data?.context&&<p>{data.context.reason}</p>}
    {mode==="read"&&data?.context&&a.state==="PENDING"&&<div className="cluster">
     <Button variant="secondary" disabled={pending} onClick={()=>change("approve")}>Support request</Button>
     <Button variant="ghost" disabled={pending} onClick={()=>change("reject")}>Reject request</Button>
    </div>}
    {mode==="read"&&a.state==="APPROVED"&&<Button disabled={pending} onClick={()=>select(a.id)}>Use approval for charge</Button>}
  </>}
  <form className="stack" key={mode+(a?.id??"")} onSubmit={send}>
    {mode==="read"?<Field label="Company approval reference" defaultValue={a?.id} name="reference" required maxLength={36} minLength={36}/>:<>
      <Field label="Reason for this decision" name="reason" minLength={3} maxLength={2000} required/>
      <label><input type="checkbox" required/> I reviewed this company request and my authority to proceed.</label>
    </>}
    <Problem value={error}/>
    <div className="cluster">
     <Button type="submit" disabled={pending}>{mode==="read"?"Check request":mode==="ask"?"Submit approval request":mode==="approve"?"Confirm support":"Confirm rejection"}</Button>
     <Button variant="ghost" disabled={pending} onClick={()=>{if(mode==="read")set(undefined);change(mode==="read"?"ask":"read");}}>{mode==="read"?"Request company approval":"Cancel"}</Button>
    </div>
  </form>
 </div>;
}
