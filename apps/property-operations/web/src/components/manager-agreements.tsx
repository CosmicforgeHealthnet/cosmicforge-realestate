"use client";
import {useCallback,useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {ManagementAgreement,ManagementChange,Termination,Acceptance} from "@/lib/manager-agreements";
import {initialGrants,serviceRoles} from "@/lib/owner-grants";
import {ManagerOversight} from "./manager-oversight";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {money} from "./listing-market";

type RecordView=ManagementAgreement|ManagementChange;
function Terms({item}:{item:RecordView}){
 const role=serviceRoles[item.terms.service.service_code as keyof typeof serviceRoles];
 const t=item.terms,price=t.price,fee=(n:number)=>money(price.currency,n);
 return <article className="stack">
  <h2>{t.service.name} · {words(item.state)}</h2>
  <p>{t.service.description}</p>
  <p>{t.term.starts_on} to {t.term.ends_on} · {t.term.months} months · {words(t.term.renewal)}</p>
  <p>Owner · {t.parties.source_party_id}<br/>Manager profile · {t.parties.manager.profile_id}</p>
  {t.scope.items.map(s=><details key={s.property_id}><summary>{words(s.property_category)} · {s.region_code} · {s.property_id}</summary><p>{s.unit_ids.join(" · ")}</p></details>)}
  <h3>{price.estimated?"Estimated fee":"Fee"} · {fee(price.total_minor)} · {words(price.interval)}</h3>
  {price.lines.map((l,i)=><div key={i} className="customer-row split"><span>{l.description} · {l.quantity} × {fee(l.unit_amount_minor)}</span><strong>{fee(l.amount_minor)}</strong></div>)}
  <p>{price.formula}<br/>Gross · {fee(price.gross_minor)} · Tax · {fee(price.tax_minor)}</p>
  {!!price.addons?.length&&<p>Extras · {price.addons.join(", ")}</p>}
  {"proration" in item&&<section className="stack">
    <h3>Change {item.number} · {item.effective_on}</h3>
    <p>{item.reason} · Requested by {words(item.requested_by_party)}<br/>{item.changes?.map(words).join(", ")}</p>
    <p>Expires {new Date(item.expires_at).toLocaleString("en-NG")} · {item.state_reason}</p>
    <p>{words(item.proration.method)} · Credit {fee(item.proration.credit_minor)} · Charge {fee(item.proration.charge_minor)}<br/>Adjustment · {fee(item.proration.adjustment_minor)}</p>
    {[item.proration.outgoing,item.proration.incoming].map((p,i)=><p key={i}>{i?"Incoming":"Outgoing"} · {fee(p.total_minor)} · {words(p.interval)}<br/>{p.period_start} – {p.period_end} · {p.remaining_days} of {p.period_days} days · {fee(p.amount_minor)}</p>)}
   </section>}
  <h3>Responsibilities and access</h3>
  <p>{t.obligations.manager}<br/>{t.obligations.owner}<br/>Reports · {words(t.reporting)}</p>
  <p>Package requests · {t.permissions.requested_capabilities?.join(" · ")}<br/>Granted by {t.permissions.granted_by}</p>
  {item.state==="PENDING_SIGNATURES"&&(role?<section className="customer-row stack">
   <h3>Access granted at activation · {words(role)}</h3>
   <p>The role can grant more access than the package requests. Review every permission before signing.</p>
   <ul>{initialGrants[role].map(c=><li key={c}>{c}</li>)}</ul>
  </section>:<p role="alert">This service has no recognised assignment role. Acceptance is unavailable.</p>)}
  {!!t.service.inclusions?.length&&<p>Includes · {t.service.inclusions.join(", ")}</p>}
  {!!t.service.exclusions?.length&&<p>Excludes · {t.service.exclusions.join(", ")}</p>}
  <p>{t.service.terms}</p><p>{t.fees}<br/>{t.cancellation}</p>
  <p>{t.termination.notice_days} days’ notice · {t.termination.handover}</p>
  <p>{t.signature}</p>
  {item.acceptances?.map(a=><p key={a.party}>{words(a.party)} accepted · {new Date(a.accepted_at).toLocaleString("en-NG")}</p>)}
  <details><summary>Full terms and version references</summary><p>Digest · {item.digest}</p><pre style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere"}}>{JSON.stringify(t,null,2)}</pre></details>
 </article>;
}

export function ManagerAgreementReview({workspaceId,initial,back}:{workspaceId:string;initial:string;back:()=>void}){
 const [billing,fees]=useState(false);
 const [item,open]=useState<RecordView>(),[ended,finish]=useState<Termination>(),[assignments,show]=useState<string[]>([]);
 const [busy,work]=useState(!!initial),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const attempt=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const send=useCallback(async(action:string,payload:Record<string,unknown>,write=false)=>{
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");
  const key=JSON.stringify([action,payload]);if(write&&key!==attempt.current.key)attempt.current={key,id:v7()};
  try{
   const r=await call<RecordView|Termination|Acceptance>(action,{workspaceId,...payload,...(write?{intent:attempt.current.id}:{})},ctrl.signal);
   if(ctrl.signal.aborted)return;
   if(write)attempt.current={key:"",id:""};
   show([]);finish(undefined);
   if("pm_termination" in r){finish(r);open(undefined);}
   else if("assignment_ids" in r){open(r.agreement);show(r.assignment_ids);}
   else open(r);
  }catch(e){
   if(ctrl.signal.aborted)return;
   if(e instanceof ApiProblem&&[401,403,404,409].includes(e.status)&&e.code!=="STEP_UP_REQUIRED"){open(undefined);show([]);finish(undefined);}
   fail(e);
  }finally{if(pending.current===ctrl){pending.current=null;work(false);}}
 },[workspaceId]);
 useEffect(()=>{
  const controller=new AbortController();
  if(initial)void call<ManagementAgreement>("pm-agreement",{workspaceId,agreementId:initial},controller.signal)
   .then(data=>{if(!controller.signal.aborted)open(data);})
   .catch(e=>{if(!controller.signal.aborted)fail(e);})
   .finally(()=>{if(!controller.signal.aborted)work(false);});
  return ()=>{controller.abort();pending.current?.abort();pending.current=null;};
 },[initial,workspaceId]);
 const lookup=(agreementId:string,changeId?:string)=>send(changeId?"pm-change":"pm-agreement",{agreementId,changeId});
 const agreementId=item?("agreement_id" in item?item.agreement_id:item.id):ended?.agreement_id??initial;
 const amendment=item&&"agreement_id" in item?item:undefined;
 const owner=item?.acceptances?.some(a=>a.party==="OWNER");
 function confirm(action:string,label:string){
  if(!item)return null;
  const propose=action==="pm-amend",reason=propose||action==="pm-reject-change"||action==="pm-end";
  function submit(e:FormEvent<HTMLFormElement>){
   e.preventDefault();
   const form=new FormData(e.currentTarget),v=(k:string)=>String(form.get(k)??"").trim(),list=(k:string)=>v(k).split(/[\s,]+/).filter(Boolean);
   const payload={agreementId,version:item!.version,digest:item!.digest,changeId:amendment?.id};
   void send(action,{...payload,...(propose?{input:{reason:v("reason"),term_months:Number(v("months")),effective_on:v("date"),
    unit_ids:list("units"),addons:list("addons"),price_book_id:v("price")||undefined}}:reason?{reason:v("reason")}:{})},true);
  }
  return <details key={item.id+action+item.version}><summary>{label}</summary>
   <form onSubmit={submit} className="stack">
    {propose&&<>
     <p>Request a new quote. Review it before accepting a change.</p>
     <Field label="Total term from the original start, in months" type="number" min={1} max={36} name="months" defaultValue={item.terms.term.months} required/>
     <Field label="Effective date" type="date" name="date" required/>
     <Field label="Replacement price book reference (optional)" name="price" maxLength={36}/>
     <Field label="Unit references, separated by commas" name="units" defaultValue={item.terms.scope.items.flatMap(s=>s.unit_ids).join(", ")}/>
     <p>Leave units empty to include all currently active units.</p>
     <Field label="Extra service keys, separated by commas" name="addons" defaultValue={item.terms.price.addons?.join(", ")}/>
    </>}
    {reason&&<Field name="reason" label="Reason" minLength={3} maxLength={500} required/>}
    {action==="pm-end"&&<p>Access ends immediately. Handover and outstanding balances may remain open.</p>}
    <label className="check-label"><input required type="checkbox"/>I confirm this action for the exact version shown.{action==="pm-sign"&&" I authorise the listed role permissions on activation."}</label>
    <Button disabled={busy||step} type="submit">Confirm {label.toLowerCase()}</Button>
   </form>
  </details>;
 }
 if(billing&&item&&"current_version_id" in item)return <ManagerOversight type="fees" workspaceId={workspaceId} agreementId={item.id} payer={item.terms.parties.source_party_id} sites={item.terms.scope.items.map(s=>s.property_id)} back={()=>{fees(false);void lookup(item.id);}}/>;
 return <section className="panel stack" style={{overflowWrap:"anywhere"}}>
  <div className="cluster">
   <Button variant="ghost" disabled={busy} onClick={back}>Back to manager requests</Button>
   {agreementId&&<Button variant="secondary" disabled={busy} onClick={()=>lookup(agreementId)}>{amendment?"Return to agreement":"Refresh agreement"}</Button>}
   {amendment&&<Button disabled={busy} onClick={()=>lookup(agreementId,amendment.id)}>Refresh change</Button>}
  </div>
  {!item&&!ended&&!busy&&<form className="stack" onSubmit={e=>{e.preventDefault();const f=new FormData(e.currentTarget);void lookup(String(f.get("ref")).trim(),String(f.get("change")).trim()||undefined);}}>
   <h2>Review a management agreement</h2>
   <Field name="ref" label="Agreement reference" defaultValue={agreementId} required maxLength={36}/>
   <Field name="change" label="Amendment reference (optional)" maxLength={36}/>
   <Button type="submit">Review terms</Button>
  </form>}
  {ended&&<><h2>Termination · {words(ended.pm_termination)}</h2>
   <p>Agreement · {ended.agreement_id}</p>
   <p>Assignments revoked · {ended.revoked_assignment_ids.length}</p>
   {ended.revoked_assignment_ids.map(x=><p key={x}>{x}</p>)}
   {ended.pm_termination==="PENDING"&&<p>Access on the listed assignments has ended. The manager service is still recording termination.</p>}</>}
  {item&&<><p>Agreement · {agreementId}<br/>{"version_number" in item?"Version "+item.version_number:"Amendment · "+item.id}</p>
   <Terms item={item}/>
   {"bindings" in item&&item.bindings?.map(b=><div key={b.source_assignment_id}><strong>{words(b.status)} · Permission version {b.permission_version}</strong><p>Assignment · {b.source_assignment_id}<br/>Property · {b.property_id}</p></div>)}
   {assignments.map(s=><p key={s}>Assigned · {s}</p>)}
   {"current_version_id" in item&&<>
    {item.termination_requested_by&&<p>Termination requested by {words(item.termination_requested_by)} · {item.termination_effective_on}<br/>{item.termination_reason}</p>}
    {["SIGNED","ACTIVE","EXPIRED","TERMINATED"].includes(item.state)&&<Button disabled={busy} onClick={()=>fees(true)}>Review management fees</Button>}
    {item.handover_case_id&&<p>Handover · {item.handover_case_id}</p>}
    {item.open_amendment_id&&<Button disabled={busy} onClick={()=>lookup(item.id,item.open_amendment_id!)}>Review proposed change</Button>}
    {!owner&&item.state==="PENDING_SIGNATURES"&&Object.hasOwn(serviceRoles,item.terms.service.service_code)&&confirm("pm-sign","Accept agreement")}
    {item.state==="ACTIVE"&&!item.open_amendment_id&&!item.termination_effective_on&&confirm("pm-amend","Propose amendment")}
    {["ACTIVE","SIGNED"].includes(item.state)&&confirm("pm-end","End agreement")}
   </>}
   {amendment&&!owner&&amendment.state==="QUOTED"&&confirm("pm-approve-change","Accept amendment")}
   {amendment&&["QUOTED","PENDING_SOURCE"].includes(amendment.state)&&confirm("pm-reject-change","Decline amendment")}
  </>}
  {busy&&<p role="status">Checking the agreement…</p>}
  {step?<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the version and submit again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
   }}/>:<Problem value={error}/>}
  {note&&<p role="status">{note}</p>}
 </section>;
}
