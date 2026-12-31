"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {Sale,Transfer} from "@/lib/sale-data";
import {AgreementFile} from "./agreements";
import {ContactStepUp} from "./account-security";
import {money} from "./listing-market";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Task="ACCEPT"|"COUNTER"|"DECLINE"|"ADVANCE"|"ADD"|"WAIVE"|"EVIDENCE"|"TRANSFER";
const labels={ACCEPT:"Accept offer",COUNTER:"Make counter-offer",DECLINE:"Decline offer",ADVANCE:"Advance sale",ADD:"Add milestone",WAIVE:"Waive milestone",EVIDENCE:"Record evidence",TRANSFER:"Open ownership transfer"};
const stages=["OFFER_ACCEPTED","DUE_DILIGENCE","CONTRACTING","CONDITIONS_PENDING","CLOSING","COMPLETED"];
const states=["PENDING","AWAITING_CONFIRMATION"];
const pattern="[A-Z][A-Z0-9_]{1,63}";

export function Closing({workspaceId,sale:s,reload,disabled}:{workspaceId:string;sale:Sale;reload:()=>Promise<unknown>;disabled:boolean}){
 const [task,choose]=useState<Task>(),[target,pick]=useState<string>(),[evidence,attach]=useState<string[]>([]),[count,files]=useState(1);
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState(""),[transfer,show]=useState<Transfer>();
 const ctrl=useRef<AbortController|null>(null),attempt=useRef({key:"",id:""});
 useEffect(()=>()=>ctrl.current?.abort(),[]);
 const [clock,now]=useState(()=>Date.now());
 const formRef=useRef<HTMLFormElement>(null);
 useEffect(()=>{const timer=setInterval(()=>now(Date.now()),1000);return ()=>clearInterval(timer);},[]);
 useEffect(()=>{if(task){formRef.current?.focus();formRef.current?.scrollIntoView({block:"start"});}},[task]);
 const active=!["CANCELLED","FAILED","DISPUTED","COMPLETED"].includes(s.status),index=stages.indexOf(s.status),next=index>=0?stages[index+1]:null;
 const blocking=s.due_diligence.some(d=>d.blocking&&!["WAIVED","RESOLVED"].includes(d.status));
 const unmet=s.milestones.filter(m=>m.required_for_completion&&!["SATISFIED","WAIVED"].includes(m.status));
 const blockers=next==="CONTRACTING"&&blocking?"Resolve or waive the outstanding blocking checks first.":
  next==="CLOSING"&&unmet.some(m=>["DOCUMENT","CONSENT"].includes(m.kind))?"Complete the required documentary and consent milestones.":
  next==="COMPLETED"&&unmet.length?"Finish all required milestones before completing this sale.":"";
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const offer=s.offers.find(o=>o.id===target),mark=s.milestones.find(m=>m.id===target);
 const locked=busy||disabled;
 function edit(action?:Task,reference?:string){fail(undefined);tell("");choose(action);pick(reference);attach([]);files(1);}
 function action(k:Task,ref?:string){return <Button variant="secondary" disabled={locked||!!task} onClick={()=>edit(k,ref)}>{labels[k]}</Button>;}
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||locked||step||ctrl.current)return;
  const form=new FormData(e.currentTarget),v=(k:string)=>String(form.get(k)??"").trim()||undefined;
  const input:Record<string,unknown>={},payload:Record<string,unknown>={workspaceId,saleId:s.id,propertyId:s.property_id,version:s.version,input};
  let name="";
  if(offer){
    name="sales-offer";
    Object.assign(payload,{offerId:offer.id,reviewedAmount:offer.amount_minor,reviewedCurrency:offer.currency});
    input.decision=task;
    if(task==="ACCEPT"){
     const deposit=v("reservation")?Number(v("reservation")):undefined;
     if(deposit!==undefined&&(!Number.isSafeInteger(deposit)||deposit<1||deposit>=offer.amount_minor))return tell("The reservation must be positive and below the offered price.");
     Object.assign(input,{settlement:v("settlement"),reservation_minor:deposit,target_closing_date:v("closing")});
    }else if(task==="COUNTER"){
     const conditions=(v("conditions")??"").split("\n").map(v=>v.trim()).filter(Boolean),amount=Number(v("counter"));
     if(!Number.isSafeInteger(amount)||amount<1||conditions.length>10||conditions.some(v=>v.length>200))return tell("Check the amount and enter up to ten conditions of 200 characters each.");
     Object.assign(input,{counter_amount_minor:amount,counter_conditions:conditions});
    }else input.reason_code=v("reason");
  }else if(task==="ADVANCE"){if(!next||blockers)return;name="sales-advance";input.to=next;}
  else if(task==="TRANSFER"){
   if(v("email")?.toLowerCase()!==v("confirm")?.toLowerCase())return tell("Both buyer email addresses must match.");
   name="sales-transfer";Object.assign(input,{to_email:v("email"),reason:v("reason")});
  }else{
    name="sales-milestone";input.action=task;input.code=mark?.code??v("code");payload.itemVersion=mark?.version;
    if(task==="ADD")Object.assign(input,{title:v("title"),kind:v("kind"),required_for_completion:form.has("required")});
    if(task==="WAIVE")input.reason_code=v("reason");
    if(task==="EVIDENCE"){
     if(new Set(evidence.filter(Boolean)).size!==count)return tell("Wait for each distinct document to pass scanning.");
     Object.assign(input,{attestation:v("attestation")??"OWNER",evidence_media_ids:evidence});
    }
  }
  const key=JSON.stringify([name,payload]);
  if(key!==attempt.current.key)attempt.current={key,id:v7()};
  const request=new AbortController();ctrl.current=request;
  work(true);fail(undefined);tell("");
  try{
   const result=await call<Sale|Transfer>(name,{...payload,intent:attempt.current.id},request.signal);
   if(request.signal.aborted)return;
   edit();attempt.current={key:"",id:""};
   if("case_type" in result)show(result);
   else{tell("Sale updated · "+words(result.status));await reload();}
  }catch(err){if(!request.signal.aborted)fail(err);}
  finally{ctrl.current=null;work(false);}
 }
 return <div className="stack">
  <section className="panel stack"><h2>Offers</h2>
   {!s.offers.length&&<p>No offers received.</p>}
   {s.offers.map(o=><div className="customer-row stack" key={o.id}><h3>{money(o.currency,o.amount_minor)} · {words(o.status)}</h3>
    <p>{o.buyer_display_name} · From {words(o.made_by)} · {words(o.financing)}</p>
    {!!o.conditions.length&&<ul>{o.conditions.map((c,i)=><li key={i}>{c}</li>)}</ul>}
    <p>Expiry · {new Date(o.expires_at).toLocaleString("en-NG")}</p>
    {s.status==="OFFERING"&&o.status==="SUBMITTED"&&o.made_by==="BUYER"&&Date.parse(o.expires_at)>clock&&!task&&<div className="cluster">
     {action("ACCEPT",o.id)}{action("COUNTER",o.id)}{action("DECLINE",o.id)}</div>}
   </div>)}
  </section>
  {(!!s.milestones.length||!!s.accepted_offer_id)&&<section className="panel stack">
   <div className="split"><h2>Closing checklist</h2>{active&&!!s.accepted_offer_id&&!task&&action("ADD")}</div>
   {s.milestones.map(m=><div className="customer-row stack" key={m.id}><h3>{m.title}</h3>
    <p>{words(m.status)} · {m.required_for_completion?"Required":"Optional"} · {words(m.kind)}</p>
    {m.amount_minor!=null&&<p>Amount · {money(s.currency,m.amount_minor)} · {words(m.settlement??"")}</p>}
    {m.settlement==="PLATFORM"&&<p>Recorded by Payment Service · {money(s.currency,m.paid_minor)}</p>}
    {m.due_date&&<p>Due {m.due_date}</p>}{m.waived_reason&&<p>Waiver · {words(m.waived_reason)}</p>}
    {m.evidence_media_ids.length>0&&<p>Evidence files · {m.evidence_media_ids.length}</p>}
    {active&&!task&&states.includes(m.status)&&m.settlement!=="PLATFORM"&&<div className="cluster">{action("EVIDENCE",m.id)}{m.kind!=="PAYMENT"&&action("WAIVE",m.id)}</div>}
   </div>)}
   {next&&!task&&<div className="split"><p>Next stage · {words(next)}</p>{blockers?<p>{blockers}</p>:action("ADVANCE")}</div>}
   {s.status==="COMPLETED"&&!task&&(s.unit_id?<p>A unit sale cannot transfer ownership of the entire property.</p>:transfer?
    <p role="status">Ownership case {transfer.id} · {words(transfer.status)}. Buyer acceptance and platform review are separate steps.</p>:action("TRANSFER"))}
  </section>}
  {task&&<section className="panel stack"><form ref={formRef} tabIndex={-1} aria-label={labels[task]} className="stack" onSubmit={submit}><fieldset disabled={locked} style={{border:0,padding:0,margin:0,minWidth:0}} className="stack">
   <h2>{labels[task]}</h2><p>Property · {s.property_id}</p>
   {offer&&<><h3>{offer.buyer_display_name} · {money(offer.currency,offer.amount_minor)}</h3>
    {task!=="DECLINE"&&<p>This decision can bind you. Review all buyer conditions and co-owner consents before confirming.</p>}</>}
   {offer&&Date.parse(offer.expires_at)<=clock&&<p role="alert">This offer expired. Refresh the sale to review other offers.</p>}
   {mark&&<h3>{mark.title}</h3>}
   {task==="ACCEPT"&&<>
    <p>Accepting supersedes other offers and may pause a published listing. No funds are transferred here.</p>
    <label className="field">Settlement method<select name="settlement" defaultValue="" required><option disabled value="">Select settlement</option>
     <option value="PLATFORM">Payment Service</option><option value="OFF_PLATFORM">External settlement with buyer confirmation</option></select></label>
    <Field name="reservation" label={"Reservation deposit in "+s.currency+" minor units (optional)"} inputMode="numeric" pattern="[1-9][0-9]*"/>
    <Field name="closing" type="date" label="Target closing date"/>
   </>}
   {task==="COUNTER"&&<><Field name="counter" label={"Counter amount in "+s.currency+" minor units"} required pattern="[1-9][0-9]*" inputMode="numeric"/>
    <label className="field">Counter conditions, one per line<textarea name="conditions" rows={4}/></label></>}
   {(task==="WAIVE"||task==="DECLINE")&&<Field name="reason" label="Decision reason code" pattern={pattern} required={task==="WAIVE"}/>}
   {task==="ADD"&&<>
    <Field name="code" label="Milestone code" pattern={pattern} required/><Field name="title" label="Milestone title" maxLength={200} required/>
    <label className="field">Milestone type<select name="kind">{["DOCUMENT","CONSENT","HANDOVER","PERFECTION","OTHER"].map(v=><option key={v} value={v}>{words(v)}</option>)}</select></label>
    <label className="check-label"><input name="required" type="checkbox"/>Require this milestone for completion</label>
   </>}
   {task==="EVIDENCE"&&<>
    {mark?.kind==="PAYMENT"?<p>External settlement stays pending until the buyer confirms payment.</p>:
     <label className="field">Evidence provided by<select name="attestation">{["OWNER","PROFESSIONAL","PROVIDER"].map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>}
    {Array.from({length:count},(_,i)=><AgreementFile key={i} kind="SALE_EVIDENCE" workspaceId={workspaceId} label={"Milestone document "+(i+1)} onFile={id=>attach(list=>{const ids=[...list];ids[i]=id??"";return ids;})}/>)}
    {count<20&&<Button variant="secondary" onClick={()=>files(count+1)}>Attach another file</Button>}
    {count>1&&<Button variant="ghost" onClick={()=>{files(count-1);attach(evidence.slice(0,count-1));}}>Remove last file</Button>}
   </>}
   {task==="ADVANCE"&&<p>Move from {words(s.status)} to {words(next!)}. {next==="COMPLETED"&&"Completing this sale can mark the listing sold and close the data room. This does not transfer ownership."}</p>}
   {task==="TRANSFER"&&<>
    <p>Opening a case puts the whole property on hold, restricts new work and can pause listings. Confirm the buyer’s owner account email. Buyer acceptance, supporting evidence and review are required.</p>
    <Field label="Buyer email address" type="email" name="email" required/><Field label="Confirm buyer address" type="email" name="confirm" required/>
    <Field label="Transfer note" name="reason" maxLength={2000}/></>}
   <label className="check-label"><input required type="checkbox"/>I have checked the sale terms and confirm this decision</label>
   <div className="cluster"><Button type="submit" disabled={locked||step||task==="EVIDENCE"&&new Set(evidence.filter(Boolean)).size!==count||!!offer&&Date.parse(offer.expires_at)<=clock}>Confirm {labels[task].toLowerCase()}</Button>
    <Button variant="ghost" disabled={locked} onClick={()=>edit()}>Go back without changes</Button></div>
  </fieldset></form>
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}</section>}
  {!step&&<Problem value={error}/>} {note&&<p role="status">{note}</p>}
 </div>;
}
