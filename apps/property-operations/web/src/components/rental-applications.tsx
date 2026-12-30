"use client";

import {useRef,useState, type FormEvent} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";
import {money} from "./listing-market";
import {call} from "@/lib/browser-api";
import {applicationStages,applicationCommands,offerCommands,decisions,reasons,evidenceKinds,results,sources,type Application,type Offer} from "@/lib/rental-contracts";

const when=(time:string)=>new Date(time).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const fields=(e:FormEvent<HTMLFormElement>)=>{e.preventDefault();return new FormData(e.currentTarget);};
const options=(items:readonly string[])=>items.map(v=><option key={v} value={v}>{words(v)}</option>);
const lines=(data:FormData)=>String(data.get("conditions")||"").split("\n").map(v=>v.trim()).filter(Boolean);
const name=(row:Application)=>row.participants.find(p=>p.role==="PRIMARY")?.display_name||row.participants[0]?.display_name||"Applicant";
type Command=keyof typeof applicationCommands | keyof typeof offerCommands;
type Send=(action:Command,change:object,offer?:Offer)=>Promise<void>;

export function Applications({workspaceId}:{workspaceId:string}){
 const cache=useQueryClient();
 const [status,setStatus]=useState("");
 const [pages,setPages]=useState<string[]>([]);
 const [selected,select]=useState("");
 const [issue,setIssue]=useState<unknown>();
 const [notice,setNotice]=useState("");
 const [busy,setBusy]=useState(false);
 const retry=useRef<{input:string;intent:string}|undefined>(undefined);
 const cursor=pages.at(-1);
 const queue=useQuery({queryKey:["applications",workspaceId,status,cursor],enabled:!selected,
    queryFn:({signal})=>call<{items:Application[];cursor?:string}>("applications",{workspaceId,status:status||undefined,cursor},signal)});
 const key=["application",workspaceId,selected];
 const detail=useQuery({queryKey:key,enabled:!!selected,
    queryFn:({signal})=>call<Application>("application",{workspaceId,applicationId:selected},signal)});
 const item=detail.data;
 const scope={workspaceId,applicationId:selected};
 async function send(action:Command,change:object,offer?:Offer){
   if(busy||!item)return;
   setIssue(undefined);setNotice("");
   const schema=offer?offerCommands[action as keyof typeof offerCommands]:applicationCommands[action as keyof typeof applicationCommands];
   const input=schema.safeParse(change);
   if(!input.success){
     setNotice("Review the form. Use up to ten short conditions. Other lawful reasons need an explanation of at least ten characters.");
     return;
   }
   const fingerprint=JSON.stringify([action,item.id,item.version,offer?.id,offer?.version,change]);
   if(retry.current?.input!==fingerprint)retry.current={input:fingerprint,intent:crypto.randomUUID()};
   setBusy(true);
   try{
     const updated=await call<Application|Offer>((offer?"offer-":"application-")+action,{...scope,offerId:offer?.id,change:input.data,
       ...(action==="edit"?{version:offer?.version}:{intent:retry.current.intent})});
     if(updated.listing_id!==item.listing_id||updated.customer_ref_id!==item.customer_ref_id)throw Error();
     retry.current=undefined;
     if("application_id" in updated){
        cache.setQueryData(key,{...item,offers:[updated,...item.offers.filter(o=>o.id!==updated.id)]});
        setNotice("Offer updated · "+words(updated.status));
     }else{
        cache.setQueryData(key,updated);
        setNotice("Application updated · "+words(updated.status));
     }
     await cache.invalidateQueries({queryKey:["applications",workspaceId]});
   }catch(e){setIssue(e);}finally{setBusy(false);}
 }

 async function refreshOffer(offer:Offer){
    setBusy(true);setIssue(undefined);setNotice("");
    try{
      const data=await call<Offer>("offer",{...scope,offerId:offer.id});
      if(!item||data.listing_id!==item.listing_id||data.customer_ref_id!==item.customer_ref_id)throw Error();
      cache.setQueryData(key,{...item,offers:item.offers.map(o=>o.id===offer.id?data:o)});
      setNotice("Offer checked · "+words(data.status));
    }catch(e){setIssue(e);}finally{setBusy(false);}
 }
 async function evidence(grantId:string){
    setBusy(true);setIssue(undefined);setNotice("");
    try{
      const access=await call<{url:string}>("application-evidence",{...scope,grantId});
      const a=document.createElement("a");
      a.href=access.url;a.target="_blank";a.rel="noopener noreferrer";a.click();
      await detail.refetch();
    }catch(e){setIssue(e);}finally{setBusy(false);}
 }
 if(!selected)return <section className="panel stack">
   <div className="split"><h2>Rental applications</h2>
   <label className="field">Status<select value={status} onChange={e=>{setStatus(e.target.value);setPages([]);}}>
     <option value="">All statuses</option>{options(applicationStages.options)}
   </select></label></div>
   <Problem value={queue.error}/>
   {queue.isError&&<Button onClick={()=>queue.refetch()}>Retry</Button>}
   {queue.isFetching&&<p role="status">Loading applications…</p>}
   {queue.data?.items.length===0&&<p>No applications match this view. Rental requests from your published listings appear here.</p>}
   <ul className="section-list">{queue.data?.items.map(r=><li key={r.id}>
     <button type="button" className="choice split w-full" onClick={()=>{select(r.id);setNotice("");setIssue(undefined);}}>
       <span><strong>{name(r)}</strong><span className="block">{when(r.submitted_at||r.created_at)} · Listing {r.listing_id.slice(0,8)}</span></span>
       <span>{words(r.status)}</span>
     </button>
   </li>)}</ul>
   <div className="cluster">
     {!!pages.length&&<Button variant="secondary" onClick={()=>setPages(p=>p.slice(0,-1))}>Previous</Button>}
     {queue.data?.cursor&&<Button variant="secondary" onClick={()=>setPages(p=>[...p,queue.data.cursor!])}>Next</Button>}
   </div>
 </section>;
 return <section className="stack">
   <div className="split">
     <Button variant="ghost" disabled={busy} onClick={()=>select("")}>All applications</Button>
     <Button variant="secondary" disabled={busy||detail.isFetching} onClick={()=>{setIssue(undefined);setNotice("");void detail.refetch();}}>Refresh application</Button>
   </div>
   {detail.isFetching&&<p role="status">Loading application…</p>}
   <Problem value={detail.error}/>
   <Problem value={issue}/>
   {notice&&<p role="status">{notice}</p>}
   {item&&!detail.error&&<fieldset className="stack min-w-0" disabled={busy||detail.isFetching}>
     <div className="panel stack">
       <div className="split"><h2>{name(item)}</h2><strong>{words(item.status)}</strong></div>
       <details><summary>Listing {item.listing_id.slice(0,8)} · Show references</summary><p>Listing {item.listing_id}</p><p>Property {item.property_id}</p></details>
       <p>Received {when(item.submitted_at||item.created_at)}{item.expires_at&&" · Expires "+when(item.expires_at)}</p>
       <div className="cluster">{item.desired_move_in&&<span>Move-in {item.desired_move_in}</span>}{item.term_months&&<span>{item.term_months} months</span>}{item.occupants&&<span>Occupants · {item.occupants}</span>}{item.has_pets!=null&&<span>{item.has_pets?"With pets":"No pets"}</span>}</div>
       {item.participants.map(p=><article key={p.id}>
         <h3>{p.display_name} · {words(p.role)}</h3>
         <p>{p.relationship} {p.employment_status&&words(p.employment_status)} · {p.identity_verification_linked?"Identity review linked":"No identity review linked"}</p>
         {p.declared_monthly_income_minor!=null&&p.income_currency&&<details><summary>Declared monthly income</summary>{money(p.income_currency,p.declared_monthly_income_minor)}</details>}
       </article>)}
       {(item.allowed_next_statuses.includes("UNDER_REVIEW")||item.allowed_next_statuses.includes("HUMAN_REVIEW"))&&
         <Button onClick={()=>send("review",{})}>{item.status==="APPEAL"?"Review appeal":"Start review"}</Button>}
     </div>
     <Review key={item.id+item.version+item.status} item={item} send={send} evidence={evidence}/>
     {item.offers.map(o=><OfferPanel key={o.id+o.version+o.status} offer={o} item={item} send={send} refresh={()=>refreshOffer(o)}/>)}
     {["APPROVED","CONDITIONAL"].includes(item.status)&&!item.offers.some(o=>["DRAFT","SENT","ACCEPTED"].includes(o.status))&&
      <div className="panel stack"><h3>New rental offer</h3><Terms item={item} send={send}/></div>}
   </fieldset>}
 </section>;
}

function Review({item,send,evidence}:{item:Application;send:Send;evidence:(id:string)=>void}){
 const [decision,decide]=useState("");
 const choices=decisions.options.filter(v=>item.allowed_next_statuses.includes(v));
 return <>
  <div className="panel stack">
    <h3>Supporting documents</h3>
    {!item.evidence.length&&<p>No evidence requested.</p>}
    {item.evidence.map(g=><article key={g.id} className="stack">
       <strong>{words(g.evidence_type)} · {words(g.status)}</strong>
       <p>{item.participants.find(p=>p.id===g.participant_id)?.display_name||"Application"} · {g.request_note}</p>
       {g.due_at&&<p>Due {when(g.due_at)}</p>}
       {g.expires_at&&<p>Access expires {when(g.expires_at)}</p>}
       {g.status==="GRANTED"&&<>
         <p>Access is recorded and limited to this review. Access count · {g.access_count}</p>
         <Button variant="secondary" onClick={()=>evidence(g.id)}>Open evidence in new tab</Button>
       </>}
    </article>)}
    {item.allowed_next_statuses.includes("INFO_REQUESTED")&&<details><summary>Request evidence</summary>
      <form className="stack" onSubmit={e=>{const f=fields(e);void send("request-info",{items:[{participant_id:f.get("participant")||undefined,evidence_type:f.get("kind"),note:f.get("note")||undefined,due_in_days:Number(f.get("days"))}]});}}>
        <label className="field">Request from<select name="participant"><option value="">All applicants</option>{item.participants.map(p=><option key={p.id} value={p.id}>{p.display_name}</option>)}</select></label>
        <label className="field">Document<select name="kind" required><option value="">Choose evidence</option>{options(evidenceKinds.options)}</select></label>
        <Field name="note" label="What do you need to verify?" required maxLength={1000}/>
        <Field name="days" label="Days to respond" type="number" defaultValue={7} min={1} max={30} required/>
        <Button type="submit">Send evidence request</Button>
      </form>
    </details>}
  </div>
  {(item.screening_policy||item.screening_results.length>0)&&<div className="panel stack">
    <h3>Screening · policy {item.screening_policy?.version_no}</h3>
    <p>Assess each criterion independently. Automated flags are advisory.</p>
    {item.screening_results.map((r,i)=><p key={i}>{words(r.criterion)} · {words(r.outcome)} · {words(r.source)}<br/>{when(r.recorded_at)} {r.note}</p>)}
    {item.screening_policy?.criteria.map(c=><details key={c.type}>
      <summary>{words(c.type)} · {c.type==="MIN_INCOME_MULTIPLE"&&c.int_value!=null?c.int_value/10000+"× monthly rent":c.int_value??(c.bool_value?"Yes":"No")}</summary>
      {!!choices.length&&<form className="stack" onSubmit={e=>{const f=fields(e);void send("screening",{results:[{criterion:c.type,outcome:f.get("outcome"),source:f.get("source"),note:f.get("note")||undefined}]});}}>
        <label className="field">Finding<select required name="outcome"><option value="">Choose a result</option>{options(results.options)}</select></label>
        <label className="field">Basis<select required name="source"><option value="">Choose a source</option>{options(sources.options)}</select></label>
        <Field name="note" label="Assessment note" maxLength={500}/>
        <Button type="submit">Record assessment</Button>
      </form>}
    </details>)}
  </div>}
  {(!!choices.length||item.decisions.length>0)&&<div className="panel stack">
    <h3>Decision history</h3>
    {item.decisions.map((r,i)=><article key={i}>
      <strong>{words(r.decision)} · {when(r.decided_at)}</strong>
      <p>{r.reason_codes?.map(words).join(", ")} {r.conditions?.join(" · ")} {r.note}</p>
      <p>Policy {r.policy_version}{r.human_review&&" · Appeal review"}</p>
    </article>)}
    {!!choices.length&&<form className="stack" onSubmit={e=>{
       const f=fields(e);
       void send("decision",{decision,conditions:decision==="CONDITIONAL"?lines(f):undefined,reason_codes:decision==="DECLINED"?f.getAll("reason"):undefined,note:f.get("note")||undefined});
    }}>
      <label className="field">Your decision<select required value={decision} onChange={e=>decide(e.target.value)}>
        <option value="">Choose after reviewing</option>{options(choices)}
      </select></label>
      {decision&&<div className="stack" key={decision}>
        {decision==="DECLINED"&&<fieldset className="stack"><legend>Choose one to five reasons</legend>
          {reasons.options.map(v=><label key={v}><input type="checkbox" name="reason" value={v}/> {words(v)}</label>)}
        </fieldset>}
        {decision==="CONDITIONAL"&&<Conditions required/>}
        <Field label="Decision note" name="note" maxLength={2000}/>
        <label><input type="checkbox" required/> I reviewed this application and confirm my decision for {name(item)}.</label>
        <Button type="submit">Record decision</Button>
      </div>}
    </form>}
  </div>}
 </>;
}
function Conditions({value,required}:{value?:string[];required?:boolean}){
 return <label className="field">Conditions · one per line, up to ten
  <textarea name="conditions" required={required} defaultValue={value?.join("\n")} rows={3}/>
 </label>;
}
function Terms({item,offer,send}:{item:Application;offer?:Offer;send:Send}){
 return <form className="stack" onSubmit={e=>{
   const f=fields(e);
   void send(offer?"edit":"offer",{start_date:f.get("start"),term_months:Number(f.get("months")),conditions:lines(f),
     expires_in_days:f.get("expires")?Number(f.get("expires")):undefined},offer);
 }}>
   <div className="cluster">
     <Field label="Lease start" name="start" type="date" defaultValue={offer?.start_date??item.desired_move_in??""} required/>
     <Field label="Lease months" name="months" type="number" min={1} max={600} defaultValue={offer?.term_months??item.term_months??""} required/>
     <Field label="Offer validity in days" name="expires" type="number" min={1} max={30} placeholder={offer?"Keep current expiry":"Policy default"}/>
   </div>
   <Conditions value={offer?.conditions??item.decisions.find(d=>d.decision==="CONDITIONAL")?.conditions??[]}/>
   <p>Saving recalculates the price. You can review it before sending.</p>
   <Button type="submit">{offer?"Save and reprice":"Draft rental offer"}</Button>
 </form>;
}
function OfferPanel({offer,item,send,refresh}:{offer:Offer;item:Application;send:Send;refresh:()=>void}){
 const [dirty,setDirty]=useState(false);
 const c=offer.cost;
 const amount=(minor:number)=>money(c.currency,minor);
 return <article className="panel stack">
   <div className="split"><h3>Offer · {words(offer.status)}</h3><Button variant="secondary" onClick={refresh}>Check offer status</Button></div>
   <p>{offer.start_date} · {offer.term_months} months · Expires {when(offer.expires_at)}</p>
   <dl className="stack">
    <div className="split"><dt>Upfront</dt><dd>{amount(c.upfront_total_minor)}</dd></div>
    <div className="split"><dt>Recurring · {words(c.cycle)}</dt><dd>{amount(c.recurring_per_cycle_minor)}</dd></div>
    <div className="split"><dt>Refundable</dt><dd>{amount(c.refundable_total_minor)}</dd></div>
    <div className="split"><dt>Full term</dt><dd><strong>{amount(c.term_total_minor)}</strong></dd></div>
   </dl>
   <details><summary>Price breakdown</summary>
    {c.lines.map((l,i)=><p key={i}>{l.label} · {words(l.timing)} · {amount(l.amount_minor)} · {words(l.payable_to)} {l.refundable&&"· Refundable"}</p>)}
    {c.optional_lines?.map((l,i)=><p key={i}>Optional · {l.label} · {amount(l.amount_minor)}</p>)}
    {c.assumptions?.map((s,i)=><p key={i}>{s}</p>)}
   </details>
   {offer.conditions.map((s,i)=><p key={i}>{s}</p>)}
   {offer.status==="DRAFT"&&<>
    <details onChange={()=>setDirty(true)}><summary>Edit offer</summary><Terms item={item} offer={offer} send={send}/></details>
    {dirty?<p role="status">Save your changes to review the recalculated price before sending.</p>:<form className="stack" onSubmit={e=>{e.preventDefault();void send("send",{},offer);}}>
      <label><input type="checkbox" required/> I confirm these terms for {name(item)}.</label>
      <Button type="submit">Send rental offer</Button>
    </form>}
   </>}
   {["DRAFT","SENT"].includes(offer.status)&&<details><summary>Withdraw offer</summary>
     <form className="stack" onSubmit={e=>{const f=fields(e);void send("withdraw",{reason_code:f.get("reason"),note:f.get("note")||undefined},offer);}}>
       <label className="field">Reason<select required name="reason"><option value="">Select a reason</option>{options(["TERMS_CHANGED","PROPERTY_NO_LONGER_AVAILABLE","ISSUED_IN_ERROR","OTHER"])}</select></label>
       <Field label="Withdrawal note" name="note" maxLength={1000}/>
       <Button type="submit">Confirm withdrawal</Button>
     </form>
   </details>}
 </article>;
}
