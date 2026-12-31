"use client";

import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {ChargeReview,ChargeProposal,Payable,ChargeStatus,ChargeRefund,ChargeReceipt,ChargeCheckout} from "@/lib/project-payments";
import type {ProjectPlace,ProjectGrant} from "@/lib/project-data";
import type {Workspace} from "@/lib/contracts";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

const money=(n:number)=>"NGN "+Math.floor(n/100).toLocaleString("en-NG")+"."+String(n%100).padStart(2,"0");
const label=(s:string)=>s==="INSTALLMENT"?"Instalment":s==="IN_APP"?"CosmicForge Pay":words(s);
const selected=(p:Payable)=>label(p.kind)+" · "+p.category_key.replaceAll("_"," ")+" · "+p.reference_id;
const uuid="[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}";
const actions={authorize:"Authorise charge",checkout:"Start or resume checkout",external:"Record external payment",allocate:"Allocate verified funds",release:"Release earnings"};
type Decision=keyof typeof actions;
type Action=Decision|"preview"|"payables"|"status"|"refund";
function PaymentReceipt({r}:{r:ChargeReceipt}){
 return <div className="customer-row stack">
  <h3>Payment receipt</h3>
  <p>Collection · {r.collection_state?label(r.collection_state):"Awaiting confirmation"}<br/>
   Settlement · {r.settlement_state?label(r.settlement_state):"Awaiting confirmation"}</p>
  <strong>{r.funding_confirmed?"Funding confirmed":"Funding unconfirmed"}</strong>
  {r.remedy_review_required&&<p role="alert">This payment requires review before further action.</p>}
  <p>Refunded · {money(r.refunded_minor)}<br/>Refund pending · {money(r.refund_pending_minor)}<br/>Reversed · {money(r.reversed_minor)}</p>
  {r.allocation&&<><h4>Allocation · version {r.allocation.version}</h4>
   {r.allocation.lines.map(l=><p key={l.line_id}>{label(l.kind)} · {money(l.amount_minor)}<br/>Released · {money(l.released_minor)}</p>)}</>}
 </div>;
}
export function ProjectPayments({workspace:w,place,grant:g,back}:{workspace:Workspace;place:ProjectPlace;grant:ProjectGrant;back:()=>void}){
 const [items,list]=useState<Payable[]>(),[item,pick]=useState<Payable>(),[preview,display]=useState<ChargeReview>(),[status,show]=useState<ChargeStatus>();
 const [proposal,prepare]=useState<ChargeProposal>(),[checkout,link]=useState<ChargeCheckout>(),[refund,returns]=useState<ChargeRefund>();
 const [decision,choose]=useState<Decision>(),[error,fail]=useState<unknown>(),[note,tell]=useState(""),[busy,work]=useState(false),[uncertain,hold]=useState("");
 const [mode,route]=useState("IN_APP"),[phase,stage]=useState("INSTALLMENT");
 const current=useRef<AbortController|null>(null),intent=useRef({key:"",id:""}),reference=useRef("");
 const c=status?.charge??preview?.charge,r=status?.payment,company=w.kind==="BUSINESS";
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const [now,tick]=useState(Date.now);
 useEffect(()=>{const timer=setInterval(()=>tick(Date.now()),5000);return ()=>{clearInterval(timer);current.current?.abort();};},[]);
 const active=c&&Date.parse(c.expires_at)>now,canWrite=place.create&&(!company||!c||place.actor===c.approved_payer_account_id);
 const clean=r&&!r.remedy_review_required&&!r.refunded_minor&&!r.reversed_minor&&!r.refund_pending_minor;
 const verified=clean&&r?.funding_confirmed&&r.collection_state==="VERIFIED_SUCCESS";
 const beneficiary=r?.allocation?.lines.find(l=>l.kind==="BENEFICIARY"&&l.component_ref==="payee");
 const allowed:Decision[]=[];
 if(canWrite&&c&&!uncertain&&!checkout){
  if(preview&&active)allowed.push("authorize");
  if(status&&active&&c.mode==="EXTERNAL"&&!r)allowed.push("external");
  if(status&&c.mode==="IN_APP"){
   if(active&&(!r||clean&&!r.funding_confirmed&&r.collection_state!=="VERIFIED_SUCCESS"))allowed.push("checkout");
   if(verified&&!r?.allocation)allowed.push("allocate");
   if(verified&&c.phase!=="DEPOSIT"&&r?.settlement_state==="SETTLED"&&beneficiary&&beneficiary.released_minor===0)allowed.push("release");
  }
 }
 function start(action?:Decision){choose(action);fail(undefined);tell("");link(undefined);returns(undefined);}
 function reset(){start();pick(undefined);display(undefined);show(undefined);prepare(undefined);reference.current="";stage("INSTALLMENT");route("IN_APP");}
 async function run(action:Action,data:object){
  if(current.current)return;
  const ctrl=new AbortController();current.current=ctrl;
  const key=JSON.stringify([action,data]);
  if(key!==intent.current.key)intent.current={key,id:v7()};
  const write=Object.hasOwn(actions,action);
  work(true);fail(undefined);tell("");link(undefined);returns(undefined);
  const target={workspaceId:w.id,propertyId:place.property_id,sourceId:place.source_property_id,reference:g.id,projectId:g.project_id,contractId:g.contract_id};
  const go=<T,>()=>call<T>("project-"+action,{...target,...data,intent:write||action==="preview"?intent.current.id:undefined},ctrl.signal);
  try{
   if(action==="payables"){const page=await go<{items:Payable[]}>();list(page.items);}
   if(action==="preview"){
    const review=await go<ChargeReview>();
    if(!item||review.charge.payable.evidence_digest!==item.evidence_digest||review.charge.payable.payee_account_id!==item.payee_account_id||
      review.charge.payable.payee_workspace_id!==item.payee_workspace_id||review.charge.payable.amount_minor!==item.amount_minor)
      throw new ApiProblem(409,"PROJECT_CHARGE_CHANGED");
    display(review);pick(undefined);
   }
   if(action==="authorize"||action==="status"){
    const value=await go<ChargeStatus>();reset();show(value);hold("");
   }
   if(action==="refund"){const result=await go<ChargeRefund>();returns(result);show({charge:c!,payment:result.receipt});}
   if(action==="checkout"){link(await go<ChargeCheckout>());choose(undefined);tell("Checkout requested. Refresh the charge to confirm collection.");}
   if(action==="external"){show(await go<ChargeStatus>());choose(undefined);tell("External reference submitted. Check the provider receipt for confirmation.");}
   if(action==="allocate"||action==="release"){const payment=await go<ChargeReceipt>();show({charge:c!,payment});choose(undefined);}
   intent.current={key:"",id:""};
  }catch(e){
   if(ctrl.signal.aborted)return;
   if(write&&c&&(!(e instanceof ApiProblem)||!e.status||e.status>=500||e.status===408)){
    hold(c.charge_id);choose(undefined);
   }
   fail(e);
  }finally{work(false);current.current=null;}
 }
 function propose(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!item||step||busy)return;
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)||"").trim();
  const minor=(k:string)=>{const [w,d=""]=v(k).split(".");return Number(w+d.padEnd(2,"0"));};
  const total=minor("amount"),tax=minor("tax"),fee=minor("fee");
  if(![total,tax,fee].every(Number.isSafeInteger)||total<=tax+fee||total>item.amount_minor)return tell("Keep the total within the payable and above included tax and fees.");
  const end=Date.parse(v("expiry"));
  if(!(end>Date.now()&&end<=Math.min(Date.parse(g.expires_at),Date.now()+86400000)))return tell("Choose a future time within 24 hours and before the authority ends.");
  const p:ChargeProposal={reference_id:item.reference_id,charge_id:reference.current,payer_wallet_id:v("wallet"),policy_id:v("policy"),policy_version:v("version"),
   amount_minor:total,fee_minor:fee,tax_minor:tax,requires_custody:f.has("custody"),phase:phase as ChargeProposal["phase"],mode:mode as ChargeProposal["mode"],expires_at:new Date(end).toISOString()};
  prepare(p);run("preview",{proposal:p});
 }
 function decide(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!decision||!allowed.includes(decision)||!c||busy||step)return;
  const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)||"").trim();
  run(decision,decision==="authorize"?{proposal,approval_digest:preview!.approval_digest,approval_id:company?v("approval"):undefined}:
   {chargeId:c.charge_id,digest:c.digest,...(decision==="external"?{externalRef:v("external"),provider_account_id:v("provider")}:{})});
 }
 const field=(k:string,title:string)=><Field name={k} label={title} pattern={uuid} required autoComplete="off"/>;
 const cash=(k:string,title:string,disabled=false)=><Field key={k+disabled} name={k} label={title} pattern="[0-9]{1,14}([.][0-9]{1,2})?" inputMode="decimal" defaultValue={k==="amount"?"":"0"} disabled={disabled} required/>;
 return <section className="stack">
  <div className="split"><h3>Project payments</h3><Button disabled={busy} variant="ghost" onClick={back}>Back to project</Button></div>
  <p>{w.name} · {place.name||place.source_property_id}</p><strong>{g.scope}</strong><p>Project · {g.project_id}</p>
  {!item&&!c&&<>
   <form className="stack" onSubmit={e=>{e.preventDefault();run("status",{chargeId:new FormData(e.currentTarget).get("charge")});}}>
    {field("charge","Charge reference")}<Button disabled={busy} variant="secondary" type="submit">Find charge</Button>
   </form>
   <Button disabled={busy} onClick={()=>run("payables",{})}>View approved payables</Button>
   {items?.length===0&&<p>No current payables for this project.</p>}
   {items?.map(p=><div key={p.reference_id} className="customer-row stack">
    <strong>{selected(p)}</strong><p>Payable ceiling · {money(p.amount_minor)}</p><p>Beneficiary · {p.payee_account_id}</p>
    {place.create&&<Button disabled={busy} variant="secondary" onClick={()=>{start();reference.current=v7();pick(p);}}>Prepare charge</Button>}
   </div>)}
  </>}
  {item&&<form className="stack" onSubmit={propose}>
   <p>{selected(item)} · Up to {money(item.amount_minor)}</p>
   <p>Use your approved wallet and current payment policy. The total includes tax. The fee comes from the beneficiary’s share.</p>
   {field("wallet","Payer wallet")}{field("policy","Payment policy")}<Field name="version" label="Policy version" maxLength={100} required/>
   <label className="field">Method<select value={mode} onChange={e=>{route(e.target.value);if(phase==="DEPOSIT")stage("INSTALLMENT");}}>
    <option value="IN_APP">CosmicForge Pay</option><option value="EXTERNAL">Verified external payment</option></select></label>
   <label className="field">Phase<select value={phase} onChange={e=>stage(e.target.value)}>
    {mode==="IN_APP"&&<option value="DEPOSIT">Deposit</option>}<option value="INSTALLMENT">Instalment</option>
    {item.receipt_digest&&<><option value="MILESTONE">Milestone</option><option value="FINAL">Final after handover</option></>}</select></label>
   {cash("amount","Total payable (NGN)")}{cash("tax","Included tax (NGN)",phase==="DEPOSIT")}{cash("fee","Deducted fee (NGN)",phase==="DEPOSIT"||mode==="EXTERNAL")}
   <Field name="expiry" label="Charge expires (local time, within 24 hours)" type="datetime-local" required/>
   <label><input name="custody" type="checkbox"/> Custody required by the agreed terms</label>
   <div className="cluster"><Button type="submit" disabled={busy||step}>Preview charge</Button><Button disabled={busy} variant="ghost" onClick={reset}>Cancel</Button></div>
  </form>}
  {c&&<>
   <h3>{preview?"Review charge":r?"Payment status":"Authorised · collection unconfirmed"}</h3>
   <p>{selected(c.payable)}<br/>{label(c.phase)} · {label(c.mode)} · {c.requires_custody?"Custody required":"No custody requested"}</p>
   <section aria-label="Payment breakdown" className="charge-breakdown">
    <strong>Total payable · {money(c.amount_minor)}</strong>
    <div><p>Included tax · {money(c.tax_minor)}</p><p>Deducted fee · {money(c.fee_minor)}</p>
     <p>{c.phase==="DEPOSIT"?"Refundable deposit":"Net beneficiary amount"} · {money(c.amount_minor-c.tax_minor-c.fee_minor)}</p></div>
   </section>
   <p>Charge reference · {c.charge_id}<br/>Expires {new Date(c.expires_at).toLocaleString("en-NG")}</p>
   <dl className="lease-summary">
    <div><dt>Payer</dt><dd>{c.approved_payer_account_id}</dd></div>
    <div><dt>Payer wallet</dt><dd>{c.payer_wallet_id}</dd></div>
    <div><dt>Beneficiary</dt><dd>{c.payable.payee_account_id}</dd></div>
    <div><dt>Supplier workspace</dt><dd>{c.payable.payee_workspace_id}</dd></div>
   </dl>
   <p>Policy · {c.policy_id} · {c.policy_version}</p>
   {preview&&<><p>Authorisation requires fresh security confirmation{company?" and a separate company approval":""}.</p>
    <p>Approval digest · {preview.approval_digest}</p>
    {preview.operation&&<p>{preview.approval_action} · Budget {preview.operation.budget_id} · Line {preview.operation.budget_line_no}</p>}</>}
   {r&&<PaymentReceipt r={r}/>}
   {uncertain&&<p role="alert">Outcome unconfirmed. Keep reference {uncertain} and refresh this charge before taking another action.</p>}
   {checkout&&<><p>Checkout · {label(checkout.state)} · {checkout.intent_id}</p>
    {checkout.checkout_url&&<a href={checkout.checkout_url} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">Continue on {new URL(checkout.checkout_url).hostname}</a>}</>}
   {!decision&&<div className="cluster">
    {allowed.map(a=><Button disabled={busy} variant="secondary" key={a} onClick={()=>start(a)}>{actions[a]}</Button>)}
    {(status||uncertain)&&<Button disabled={busy} onClick={()=>run("status",{chargeId:c.charge_id})}>Refresh charge</Button>}
    {!uncertain&&<Button disabled={busy} variant="ghost" onClick={()=>{reset();list(undefined);}}>Other charge</Button>}
   </div>}
   {decision&&<form className="stack" onSubmit={decide}>
    <h4>{actions[decision]}</h4>
    {decision==="authorize"&&company&&field("approval","Company payment approval")}
    {decision==="external"&&<>{field("provider","Provider account")}<Field label="External payment reference" name="external" required minLength={3} maxLength={160}/></>}
    <label><input required type="checkbox"/> I confirm this payment action for the amount and parties above.</label>
    <div className="cluster"><Button type="submit" disabled={busy||step||!allowed.includes(decision)}>Confirm {actions[decision].toLowerCase()}</Button>
    <Button disabled={busy} variant="ghost" onClick={()=>start()}>Cancel</Button></div>
   </form>}
   {!active&&<p>Charge expiry reached. Refresh before continuing.</p>}
   {r&&!decision&&<form className="cluster" onSubmit={e=>{e.preventDefault();run("refund",{chargeId:c.charge_id,refundId:new FormData(e.currentTarget).get("refund")});}}>
    {field("refund","Refund reference")}<Button type="submit" variant="secondary" disabled={busy}>Check refund</Button>
   </form>}
   {refund&&<p>Refund · {label(refund.state)} · {money(refund.amount_minor)}<br/>Case · {refund.case_id}</p>}
  </>}
  {busy&&<p role="status">Checking project payment…</p>}<Problem value={error}/>{note&&<p role="status">{note}</p>}
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}
 </section>;
}
