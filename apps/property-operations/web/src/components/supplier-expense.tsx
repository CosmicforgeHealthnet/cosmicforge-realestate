"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {ExpenseCheck,ExpenseReceipt} from "@/lib/supplier-expense";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

type Exposure={reference:string;decision:"PUBLISH"|"AUTHORIZE"|"ACCEPT_QUOTE";version:number;digest:string};
export function ExpenseReview({workspaceId,sourceId,exposure,amount}:{workspaceId:string;sourceId:string;exposure:Exposure;amount:number}){
 const [check,preview]=useState<ExpenseCheck>(),[receipt,record]=useState<ExpenseReceipt>(),[reason,explain]=useState("");
 const [busy,work]=useState(false),[error,fail]=useState<unknown>();
 const pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 useEffect(()=>()=>pending.current?.abort(),[]);
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 async function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending.current||step||receipt)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const body={workspaceId,sourceId,...exposure,reason:reason.trim(),policyId:check?.policy.id,policyVersion:check?.policy.version,operationDigest:check?.operation_digest};
  const key=JSON.stringify(body);
  if(intent.current.key!==key)intent.current={key,id:v7()};
  work(true);fail(undefined);
  try{
   const result=await call<ExpenseCheck|ExpenseReceipt>(check?"supply-expense-create":"supply-expense-evaluate",{...body,intent:intent.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   if("approval" in result)record(result);else preview(result);
  }catch(e){if(!ctrl.signal.aborted){fail(e);if(e instanceof ApiProblem&&e.code!=="STEP_UP_REQUIRED")preview(undefined);}}
  finally{pending.current=null;work(false);}
 }
 return <details className="tender-line">
 <summary>Request independent company approval</summary>
 <div className="stack">
  <p>{words(exposure.decision)} · NGN {Math.floor(amount/100).toLocaleString("en-NG")}.{String(amount%100).padStart(2,"0")} · Revision {exposure.version}</p>
  {receipt?<><p role="status">{words(receipt.approval.state)} · {receipt.approval.id}</p>
  <p>Track the request under My authority. Once approved, use this reference to confirm the decision separately.</p></>:
  <form className="stack" onSubmit={save}>
   <Field name="reason" label="Reason for company approval" value={reason} onChange={e=>{explain(e.target.value);preview(undefined);}} minLength={3} maxLength={2000} required disabled={busy}/>
   {check&&<><h3>Expense policy · Revision {check.policy.version}</h3>
    {check.policy.levels.map((l,i)=><p key={i}>Level {i+1} · {l.count} × {l.capability} · MFA</p>)}
    <label className="check"><input type="checkbox" required/>I reviewed the amount and approval requirements. This sends a request for review only.</label></>}
   <Button variant="secondary" disabled={busy||step} type="submit">{check?"Send for independent review":"Check approval policy"}</Button>
  </form>}
  <Problem value={error}/>
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);}catch(e){fail(e);}finally{work(false);}
  }}/>}
 </div>
 </details>;
}
