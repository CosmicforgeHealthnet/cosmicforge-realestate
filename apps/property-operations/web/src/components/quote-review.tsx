"use client";

import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call} from "@/lib/browser-api";
import type {Workspace} from "@/lib/contracts";
import {proposalActions,type RequestReview,type Proposal,type Disclosure,type ResponseKind} from "@/lib/proposal-contracts";
import {Button,Field,Problem} from "./ui";
import {money} from "./listing-market";
import {words} from "./dashboard";

const verbs={clarify:"Send clarification",withdraw:"Withdraw request",waive:"Consent to disclosure",accept:"Accept quote",decline:"Decline quote"};
const when=(t:string)=>new Date(t).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});

export function QuoteReview({workspace,requestId,back}:{workspace:Workspace;requestId:string;back:()=>void}){
 const ref={workspaceId:workspace.id,requestId};
 const [decision,choose]=useState<{kind:ResponseKind;quote?:Proposal;disclosure?:Disclosure}>();
 const [notice,tell]=useState("");
 const [error,setError]=useState<unknown>();
 const [pending,sending]=useState(false);
 const token=useRef({key:"",intent:""});
 const key=["professional-review",workspace.id,workspace.membership_version,requestId];
 const query=useQuery({queryKey:key,queryFn:({signal})=>call<RequestReview>("proposal-detail",ref,signal),refetchOnWindowFocus:false});
 const r=query.data;
 const conflict=useQuery({queryKey:[...key,"conflict",r?.conflict],enabled:!!r?.conflict,
   queryFn:({signal})=>call<Disclosure>("proposal-disclosure",ref,signal),refetchOnWindowFocus:false});
 const d=conflict.data;
 const active=r?.state==="OPEN"||r?.state==="QUOTED";
 function act(kind:ResponseKind,quote?:Proposal,disclosure?:Disclosure){
  return <Button variant="secondary" disabled={pending} onClick={()=>{choose({kind,quote,disclosure});tell("");setError(undefined);}}>{verbs[kind]}</Button>;
 }
 async function submit(event:FormEvent<HTMLFormElement>){
  event.preventDefault();
  if(pending||!decision)return;
  const {kind,quote,disclosure}=decision;
  const fields=Object.fromEntries(new FormData(event.currentTarget).entries());
  const digest=kind==="accept"?quote?.digest:disclosure?.digest;
  const parsed=proposalActions[kind].safeParse({...fields,...(digest?{digest}:{})});
  if(!parsed.success){tell("Complete the required fields and remove any blank entries.");return;}
  const draft=parsed.data;
  const signature=JSON.stringify([ref,kind,quote?.id,draft]);
  if(signature!==token.current.key)token.current={key:signature,intent:v7()};
  sending(true);setError(undefined);tell("");
  try{
   const receipt=await call<{id:string}>("proposal-"+kind,{...ref,quoteId:quote?.id,intent:token.current.intent,draft});
   choose(undefined);
   token.current={key:"",intent:""};
   tell(kind==="accept"?"Mandate "+receipt.id+" awaits the professional’s acceptance. Payment remains separate.":kind==="clarify"?"Clarification sent.":"Decision recorded.");
   await query.refetch();
  }catch(e){setError(e);}finally{sending(false);}
 }
 const q=decision?.quote;
 const kind=decision?.kind;
 return <section className="panel stack proposal-review">
  <div className="split"><h2>Request review</h2><Button disabled={pending} variant="ghost" onClick={back}>Back to requests</Button></div>
  <p className="caption muted">{workspace.name} · {requestId}</p>
  {query.isFetching&&<p role="status">Reading the latest terms…</p>}
  <Problem value={query.error}/>
  {query.isError&&<Button onClick={()=>query.refetch()}>Reload request</Button>}
  {notice&&<p role="status">{notice}</p>}
  {r&&<>
   <header className="proposal-brief">
    <div className="split"><span>{words(r.service)} · {r.jurisdiction}</span><strong>{words(r.state)}</strong></div>
    <h3>{r.purpose}</h3><p>{r.scope}</p>
    {r.property_ref&&<p className="caption muted">{r.property_label||"Property"} · {r.property_ref}</p>}
   </header>
   {r.mandate_id&&<p>Mandate · {r.mandate_id}</p>}
   {kind?<form className="panel stack" onSubmit={submit}>
    <h3>{verbs[kind]}</h3>
    {q&&<Terms q={q}/>}
    {decision.disclosure&&<Declaration d={decision.disclosure}/>}
    {kind==="clarify"&&<label className="field">Message<textarea name="body" minLength={2} maxLength={3000} required/></label>}
    {(kind==="withdraw"||kind==="decline")&&<><p>This closes the request and its open quotes.</p><Field name="reason" label="Reason (optional)" maxLength={500}/></>}
    {kind==="waive"&&<p>You consent to proceeding despite the disclosed interests.</p>}
    {kind==="accept"&&<>
      <p>Acceptance creates a mandate awaiting the professional’s agreement. No payment is authorised.</p>
      <Field label="Signing capacity" name="capacity" required minLength={2} maxLength={150}/>
      <Field label="Authority reference (optional)" name="authority_reference" maxLength={200}/>
    </>}
    {(kind==="accept"||kind==="waive")&&<Field name="name" label="Full name" autoComplete="name" minLength={2} maxLength={150} required/>}
    {kind!=="clarify"&&<label><input type="checkbox" required/> I reviewed this decision for {workspace.name} and have authority to proceed.</label>}
    <Problem value={error}/>
    <div className="cluster"><Button type="submit" disabled={pending}>{pending?"Submitting…":"Confirm "+verbs[kind].toLowerCase()}</Button>
    <Button variant="ghost" disabled={pending} onClick={()=>{choose(undefined);tell("");}}>Cancel</Button></div>
   </form>:<>
    <div className="split"><h3>Clarifications</h3>{active&&act("clarify")}</div>
    {!r.messages?.length&&<p>No messages on this request.</p>}
    {r.messages?.map(m=><article key={m.id}><strong>{m.side==="CLIENT"?"Client":"Professional"} · {when(m.created_at)}</strong><p>{m.body}</p></article>)}
    {r.messages?.length===200&&<p>The service returns the first 200 messages.</p>}
    <div className="proposal-check stack"><h3>Conflict check</h3>
    {!r.conflict?<p>No disclosure has been issued.</p>:<>
      {conflict.isFetching&&<p role="status">Checking disclosure…</p>}
      <Problem value={conflict.error}/>
      {conflict.isError&&<Button onClick={()=>conflict.refetch()}>Reload disclosure</Button>}
      {d&&<Declaration d={d}/>}
      {active&&d?.outcome==="WAIVER_REQUIRED"&&!d.findings?.some(f=>!f.waivable)&&act("waive",undefined,d)}
    </>}
    </div><h3>Quotes</h3>
    {!r.quotes?.length&&<p>No quotes have been issued.</p>}
    {r.quotes?.map(quote=><article className="panel stack" tabIndex={-1} data-professional-step="terms" key={quote.id}>
     <Terms q={quote}/>
     {r.state==="QUOTED"&&quote.state==="ISSUED"&&<div className="cluster">
       {Date.parse(quote.valid_until)>query.dataUpdatedAt&&d&&d.outcome===r.conflict&&["CLEAR","WAIVED"].includes(d.outcome)&&!conflict.isError&&act("accept",quote)}
       {act("decline",quote)}
     </div>}
    </article>)}
    <div className="cluster">{active&&act("withdraw")}<Button variant="ghost" disabled={pending} onClick={()=>{query.refetch();if(r.conflict)conflict.refetch();}}>Refresh request</Button></div>
   </>}
  </>}
 </section>;
}

function Declaration({d}:{d:Disclosure}){
 return <article className="stack">
  <strong>{words(d.outcome)}</strong><p>{d.statement}</p>
  {d.parties?.map((p,i)=><p key={i}>{p.name} · {words(p.relationship)}</p>)}
  {d.interests?.map((p,i)=><p key={i}>{words(p.code)} · {p.detail}</p>)}
  {d.findings?.map((f,i)=><p key={i}>{words(f.code)} · {f.detail} · {f.waivable?"Consent possible":"Cannot be waived"}</p>)}
  {d.waived_at&&<p>Consent recorded {when(d.waived_at)} · {d.waived_by}</p>}
 </article>;
}

function Terms({q}:{q:Proposal}){
 const cash=(v:number)=>money(q.currency,v);
 return <div className="stack">
  <strong className="split proposal-total">Revision {q.revision} · {words(q.state)} <span>{cash(q.amount_minor)}</span></strong>
  <div className="split muted"><p>{words(q.basis)} · Valid until {when(q.valid_until)}</p>
  <p>{q.starts_on?.slice(0,10)??"Start to be agreed"} to {q.ends_on.slice(0,10)}</p></div>
  <ul className="section-list">{q.lines.map((l,i)=><li className="split" key={i}>
    <div><strong>{l.description}</strong><p className="caption muted">{l.code} · {words(l.component)}
    {l.hours&&" · "+l.hours+" hours at "+cash(l.rate_minor)}{l.due_on&&" · Due "+l.due_on}</p></div>
    <span>{cash(l.amount_minor)}</span></li>)}</ul>
  <dl className="proposal-terms">
   <dt>Deliverables</dt><dd>{q.deliverables.join(" · ")}</dd>
   <dt>Expenses</dt><dd>{q.expense_policy} · Cap {cash(q.expense_cap_minor)}</dd>
   <dt>Cancellation</dt><dd>{q.cancellation_terms} · No-show fee {cash(q.no_show_fee_minor)}</dd>
   {q.assumptions&&<><dt>Assumptions</dt><dd>{q.assumptions}</dd></>}
   {q.reliance&&<><dt>Reliance</dt><dd>{q.reliance}</dd></>}
   {q.exclusions&&<><dt>Exclusions</dt><dd>{q.exclusions}</dd></>}
  </dl>
 </div>;
}
