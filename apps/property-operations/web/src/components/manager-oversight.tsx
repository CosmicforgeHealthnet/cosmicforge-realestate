"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {useQuery} from "@tanstack/react-query";
import {ApiProblem,call} from "@/lib/browser-api";
import type {ManagerFee,ManagerInvoice,ManagerReport,ManagerPDF,ManagerFeedback,ManagerPayment} from "@/lib/manager-oversight";
import {canCollect,disputeAllowed} from "@/lib/fee-eligibility";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {money} from "./listing-market";

type Props={workspaceId:string;back:()=>void}&(
 {type:"reports";propertyId:string;title:string}|
 {type:"fees";agreementId:string;sites:string[];payer:string}|
 {type:"feedback";assignmentId:string;title:string}
);
const when=(d:string)=>new Date(d).toLocaleString("en-NG");
function FeeLine({fee:f}:{fee:ManagerFee}){
 return <><h3 className="font-semibold">{words(f.charge_type)} · {money(f.currency,f.amount_minor)}</h3>
  <p>{f.period_start} to {f.period_end} · Due {f.due_on}<br/>{words(f.state)} {f.reason_code&&" · "+words(f.reason_code)}</p>
  {f.description&&<p>{f.description}</p>}</>;
}
function Evidence({data}:{data:unknown}){
 if(Array.isArray(data))return <ol>{data.map((v,i)=><li key={i}><Evidence data={v}/></li>)}</ol>;
 if(data&&typeof data==="object")return <dl>{Object.entries(data).map(([k,v])=><div className="customer-row" key={k}><dt className="font-semibold">{words(k)}</dt><dd><Evidence data={v}/></dd></div>)}</dl>;
 return <span>{data==null?"Unavailable":String(data)}</span>;
}
export function ManagerOversight(p:Props){
 const [id,select]=useState(""),[busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const [pdf,link]=useState<ManagerPDF>(),[result,save]=useState<ManagerFeedback|ManagerFee|ManagerPayment>(),[uncertain,lock]=useState(false);
 const [acknowledged,resetResponse]=useState(0);
 const pending=useRef<AbortController|null>(null),attempt=useRef({key:"",id:""});
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId:p.workspaceId},step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const base=p.type==="reports"?{...scope,propertyId:p.propertyId}:p.type==="fees"?{...scope,agreementId:p.agreementId}:{...scope,assignmentId:p.assignmentId};
 const query=useQuery({queryKey:["pm-review",p.type,base,id],enabled:p.type!=="feedback",retry:false,gcTime:0,refetchOnWindowFocus:false,
  queryFn:async({signal})=>{
   if(p.type==="reports")return id?{report:await call<ManagerReport>("pm-report",{...base,reportId:id},signal)}:{reports:await call<ManagerReport[]>("pm-reports",base,signal)};
   return id?{invoice:await call<ManagerInvoice>("pm-invoice",{...base,obligationId:id},signal)}:{fees:await call<ManagerFee[]>("pm-fees",base,signal)};
  }});
 const data=query.isError?undefined:query.data,invoice=data?.invoice,fee=invoice?.obligation,r=data?.report;
 function go(key:string){select(key);save(undefined);link(undefined);fail(undefined);tell("");lock(false);}
 async function send(action:string,payload:Record<string,unknown>){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");link(undefined);
  const key=JSON.stringify([action,payload]);if(key!==attempt.current.key)attempt.current={key,id:v7()};
  try{
   const body={...base,...payload,intent:attempt.current.id};
   if(action==="pm-pdf"){
    const out=await call<ManagerPDF>(action,{...base,reportId:id},ctrl.signal);
    if(!ctrl.signal.aborted)link(out);
   }else if(action==="pm-comment"){
    await call<ManagerReport>(action,body,ctrl.signal);
    if(ctrl.signal.aborted)return;
    resetResponse(n=>n+1);tell("Report response recorded.");await query.refetch();
   }else{
    const out=await call<ManagerFeedback|ManagerFee|ManagerPayment>(action,body,ctrl.signal);
    if(!ctrl.signal.aborted)save(out);
   }
   attempt.current={key:"",id:""};
  }catch(e){
   if(ctrl.signal.aborted)return;
   if(action==="pm-pdf"&&e instanceof ApiProblem&&e.code==="DOCUMENT_NOT_READY"){tell("The report PDF is still being prepared. Request it again shortly.");return;}
   if(e instanceof ApiProblem&&[401,403,404,409].includes(e.status)&&e.code!=="STEP_UP_REQUIRED")go("");
   if(action==="pm-checkout"&&(!(e instanceof ApiProblem)||!e.status||e.status>=500)){lock(true);tell("Payment status is unknown. Refresh the invoice and check for a pending collection before trying again.");}
   fail(e);
  }finally{pending.current=null;work(false);}
 }
 function form(action:string,label:string,children:React.ReactNode){
  function submit(e:FormEvent<HTMLFormElement>){
   e.preventDefault();
   const f=new FormData(e.currentTarget),v=(k:string)=>String(f.get(k)??"").trim();
   if(action==="pm-rate")return void send(action,{score:Number(v("score")),comment:v("comment")});
   if(action==="pm-complain")return void send(action,{category:v("category"),description:v("description")});
   if(action==="pm-comment"&&r)return void send(action,{reportId:id,version:r.version,digest:r.content_digest,kind:v("kind"),body:v("body")});
   if(!fee||!invoice)return;
   const review={obligationId:id,version:fee.version,agreementVersion:fee.agreement_version_id,currency:fee.currency,amount:fee.amount_minor,state:fee.state};
   if(action==="pm-dispute")void send(action,{...review,reason:v("reason")});
   if(action==="pm-decision")void send(action,{...review,decision:v("decision"),reason_code:v("reason_code")||undefined});
   if(action==="pm-checkout"&&invoice.beneficiary)void send(action,{...review,email:v("email"),account:invoice.beneficiary.account_id,wallet:invoice.beneficiary.wallet_id});
  }
  return <details key={action+id+(r?.version??fee?.version??"")+"-"+acknowledged}><summary>{label}</summary><form onSubmit={submit} className="stack">
   {children}<label className="check-label"><input type="checkbox" required/>I confirm this action in my personal workspace.</label>
   <Button type="submit" disabled={busy||query.isFetching||step}>Confirm {label.toLowerCase()}</Button>
  </form></details>;
 }
 const choices=(label:string,name:string,options:string[])=><label className="field">{label}<select name={name} defaultValue="" required><option value="" disabled>Choose</option>{options.map(x=><option key={x} value={x}>{words(x)}</option>)}</select></label>;
 return <section className="panel stack" style={{overflowWrap:"anywhere"}}>
  <div className="cluster">
   <Button variant="ghost" onClick={p.back} disabled={busy}>Back</Button>
   {!!id&&<Button variant="secondary" disabled={busy} onClick={()=>go("")}>All {p.type}</Button>}
   {p.type!=="feedback"&&<Button disabled={busy||query.isFetching} onClick={()=>{go(id);void query.refetch();}}>Refresh {p.type==="reports"?"reports":"fees"}</Button>}
  </div>
  {p.type==="feedback"&&<>
   <h2>{p.title} · Feedback</h2><p>Assignment · {p.assignmentId}</p>
   {!result&&<>
    {form("pm-rate","Publish rating",<><p>One public rating per verified relationship. Keep personal details out of the review.</p>
     {choices("Score out of five","score",["1","2","3","4","5"])}<Field label="Public comment" name="comment" maxLength={2000}/></>)}
    {form("pm-complain","File complaint",<><p>An administrator reviews this complaint.</p>
     {choices("Issue","category",["SERVICE_QUALITY","CONDUCT","FINANCIAL","SAFETY","DATA_PRIVACY","OTHER"])}
     <Field label="What happened?" name="description" minLength={10} maxLength={4000} required/></>)}
   </>}
  </>}
  {p.type==="reports"&&<>
   <h2>{p.title} · Manager reports</h2>
   {data?.reports&&<>
    <p>Up to 200 recent submitted reports.</p>
    {!data.reports.length&&<p>No submitted reports available.</p>}
    {data.reports.map(x=><article key={x.id} className="stack customer-row"><strong>{words(x.kind)} · {words(x.state)}</strong><p>{x.summary}</p>
     <Button data-manager-step="pm-read" onClick={()=>go(x.id)}>Read report · {when(x.submitted_at)}</Button></article>)}
   </>}
   {r&&<>
    <h3>{words(r.kind)} · {words(r.state)}</h3><p>{when(r.window_start)} to {when(r.window_end)} · {words(r.freshness)} · {r.currency}</p>
    <p tabIndex={-1} data-manager-step="pm-summary">{r.summary}</p><Evidence data={r.content}/>
    <details><summary>Evidence and version</summary><p>{r.content_digest}</p>{r.evidence_media?.map(x=><p key={x}>{x}</p>)}</details>
    <Button disabled={busy} onClick={()=>send("pm-pdf",{})}>Request report PDF</Button>
    {pdf&&<a href={pdf.download.url} onClick={e=>{if(Date.parse(pdf.download.expires_at)<=Date.now()){e.preventDefault();link(undefined);tell("This link has expired. Request a new PDF.");}}} rel="noreferrer noopener" target="_blank" referrerPolicy="no-referrer">Open PDF · Expires {when(pdf.download.expires_at)}</a>}
    {r.comments?.map((c,i)=><article key={i}><strong>{words(c.author_party)} · {words(c.kind)} · {when(c.created_at)}</strong><p>{c.body}</p></article>)}
    {form("pm-comment","Respond to report",<>{choices("Response","kind",["COMMENT","ACKNOWLEDGEMENT","ESCALATION"])}<Field name="body" label="Message" maxLength={4000} required/></>)}
   </>}
  </>}
  {p.type==="fees"&&<>
   <h2>Management fees</h2><p>Personal workspace · Agreement {p.agreementId}</p>
   {data?.fees&&<>
    <p>Up to 500 recent obligations. A charge can remain open during handover.</p>
    {!data.fees.length&&<p>No charges available for this agreement.</p>}
    {data.fees.map(x=><article key={x.id} className="customer-row stack"><FeeLine fee={x}/><Button onClick={()=>go(x.id)}>Review invoice · {x.id.slice(-8)}</Button></article>)}
   </>}
   {invoice&&fee&&<>
    <FeeLine fee={fee}/>
    <p>Invoice · {fee.id}<br/>Payer · {p.payer}<br/>Property · {p.sites.join(", ")}</p>
    {invoice.beneficiary&&<p>Beneficiary · {words(invoice.beneficiary.role)} · {invoice.beneficiary.account_id}<br/>Wallet · {invoice.beneficiary.wallet_id}</p>}
    <p>Reference · {invoice.component_ref}</p>
    {invoice.reason&&<p>{words(invoice.reason)}</p>}
    {invoice.payments?.map(v=><div key={v.id} className="customer-row stack">
     <strong>{words(v.state)} · {money(v.currency,v.amount_minor)}</strong><p>{when(v.created_at)} · {v.intent_id}</p>
     {v.reason_code&&<p>{words(v.reason_code)}</p>}
     {v.state==="CHECKOUT_PENDING"&&v.checkout_url&&<a href={v.checkout_url} target="_blank" referrerPolicy="no-referrer" rel="noreferrer noopener">Continue on {new URL(v.checkout_url).hostname}</a>}
    </div>)}
    {!result&&!uncertain&&<>
     {fee.state==="AWAITING_APPROVAL"&&form("pm-decision","Review additional service",<>
      <p>Approval makes this fee due. Payment needs a separate authorisation.</p>
      {choices("Decision","decision",["APPROVE","REJECT"])}<Field label="Reason code (optional)" name="reason_code" pattern="[A-Z][A-Z0-9_]{1,63}"/></>)}
     {disputeAllowed(fee.state)&&form("pm-dispute","Dispute fee",<><p>Only this fee will be held for review.</p><Field label="Reason" name="reason" minLength={3} maxLength={500} required/></>)}
     {canCollect(invoice)&&form("pm-checkout","Authorise checkout",<>
      <p>Management fee · {money(fee.currency,fee.amount_minor)}<br/><strong>Total payable · {money(fee.currency,fee.amount_minor)}</strong></p>
      <p>Use your owner authority to open CosmicForge Pay. Refresh this invoice to verify collection after checkout.</p>
      <Field label="Payer email" name="email" type="email" required maxLength={254}/>
     </>)}
    </>}
   </>}
  </>}
  {result&&<div role="status" className="stack">
   <strong>{words(result.state)} · {result.id}</strong>
   {"intent_id" in result&&<>
    <p>Payment reference · {result.intent_id}. Refresh the invoice to verify collection.</p>
    {result.state==="CHECKOUT_PENDING"&&result.checkout_url&&<a href={result.checkout_url} target="_blank" referrerPolicy="no-referrer" rel="noreferrer noopener">Continue on {new URL(result.checkout_url).hostname}</a>}
   </>}
  </div>}
  {(query.isFetching||busy)&&<p role="status">Checking records…</p>}
  {query.isError&&<Problem value={query.error}/>}
  {step?<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
   }}/>:<Problem value={error}/>}
  {note&&<p role="status">{note}</p>}
 </section>;
}
