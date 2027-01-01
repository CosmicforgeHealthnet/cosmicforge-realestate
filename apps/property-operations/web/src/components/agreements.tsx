"use client";

import {useEffect,useRef,useState, type FormEvent} from "react";
import {useQuery,useQueryClient} from "@tanstack/react-query";
import {Button,Field,Problem} from "./ui";
import {words} from "./dashboard";
import {money} from "./listing-market";
import {call} from "@/lib/browser-api";
import {inspectEvidence,sendEvidence,signedUpload} from "@/lib/media-upload";
import type {EvidenceFile} from "@/lib/verification-data";
import {agreementStates,commands,createAgreement,kinds,roles,signing,collection,deposits,frequencies,type Agreement,type Terms,type Template,type Revision,type Action} from "@/lib/agreement-contracts";

type Send=(action:Action|"create",change:object)=>Promise<void>;
const when=(time:string)=>new Date(time).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
const options=(items:readonly string[])=>items.map(v=><option key={v} value={v}>{words(v)}</option>);
const name=(row:Agreement)=>row.participants.find(p=>p.role==="TENANT")?.display_name||words(row.agreement_kind);
const form=(e:FormEvent<HTMLFormElement>)=>{e.preventDefault();return new FormData(e.currentTarget)};
const lines=(data:FormData,key:string)=>String(data.get(key)||"").split("\n").map(v=>v.trim()).filter(Boolean);
const decimal=(currency:string)=>new Intl.NumberFormat("en-NG",{style:"currency",currency}).resolvedOptions().maximumFractionDigits!;
const number=(data:FormData,key:string)=>data.get(key)?Number(data.get(key)):undefined;

export function Agreements({workspaceId}:{workspaceId:string}){
 const cache=useQueryClient();
 const [status,setStatus]=useState("");
 const [pages,setPages]=useState<string[]>([]);
 const [selected,select]=useState("");
 const [issue,setIssue]=useState<unknown>();
 const [notice,setNotice]=useState("");
 const [busy,setBusy]=useState(false);
 const retry=useRef<{input:string;intent:string}|undefined>(undefined);
 const cursor=pages.at(-1);
 const queue=useQuery({queryKey:["agreements",workspaceId,status,cursor],enabled:!selected,
    queryFn:({signal})=>call<{items:Agreement[];cursor?:string}>("agreements",{workspaceId,status:status||undefined,cursor},signal)});
 const key=["agreement",workspaceId,selected];
 const detail=useQuery({queryKey:key,enabled:!!selected&&selected!=="new",
    queryFn:({signal})=>call<Agreement>("agreement",{workspaceId,agreementId:selected},signal)});
 const row=detail.data;
 function open(value:string){select(value);setNotice("");setIssue(undefined);retry.current=undefined;}
 async function send(action:Action|"create",change:object){
   if(busy||(!row&&action!=="create"))return;
   setIssue(undefined);setNotice("");
   const input=(action==="create"?createAgreement:commands[action]).safeParse(change);
   if(!input.success){
     setNotice("Review "+input.error.issues.map(i=>i.path.join(" ").replaceAll("_"," ")||"the agreement").join(", ")+". Check the deposit matches its handling, email addresses and required amounts.");
     return;
   }
   const fingerprint=JSON.stringify([action,selected,row?.version,input.data]);
   if(retry.current?.input!==fingerprint)retry.current={input:fingerprint,intent:crypto.randomUUID()};
   setBusy(true);
   try{
     const updated=await call<Agreement>("agreement-"+action,{workspaceId,agreementId:action==="create"?undefined:selected,change:input.data,
       ...(action==="edit"?{version:row?.version}:{intent:retry.current.intent})});
     if(row&&(row.property_id!==updated.property_id||row.offer_id!==updated.offer_id))throw Error();
     retry.current=undefined;
     cache.setQueryData(["agreement",workspaceId,updated.id],updated);
     select(updated.id);
     setNotice("Agreement updated · "+words(updated.status));
     await Promise.all(["agreements","agreement-versions","tenancies","tenancy","rent-obligations","personal-overview"].map(k=>cache.invalidateQueries({queryKey:[k]})));
   }catch(e){setIssue(e);}finally{setBusy(false);}
 }
 if(!selected)return <section className="panel stack">
   <div className="split"><h2>Lease agreements</h2><Button onClick={()=>open("new")}>New direct agreement</Button></div>
   <p>Accepted rental offers appear here as drafts. For an existing tenant, create a direct agreement.</p>
   <label className="field">Status<select value={status} onChange={e=>{setStatus(e.target.value);setPages([]);}}>
     <option value="">All statuses</option>{options(agreementStates.options)}
   </select></label>
   <Problem value={queue.error}/>
   {queue.isError&&<Button onClick={()=>queue.refetch()}>Retry</Button>}
   {queue.isFetching&&<p role="status">Loading agreements…</p>}
   {queue.data?.items.length===0&&<p>No agreements match this view.</p>}
   <ul className="section-list">{queue.data?.items.map(r=><li key={r.id}>
     <button type="button" className="choice split w-full" onClick={()=>open(r.id)}>
       <span><strong>{name(r)}</strong><span className="block">{words(r.agreement_kind)} · {r.current_version?.terms.start_date||when(r.created_at)}</span></span>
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
     <Button variant="ghost" disabled={busy} onClick={()=>open("")}>All agreements</Button>
     {selected!=="new"&&<Button variant="secondary" disabled={busy||detail.isFetching} onClick={()=>{setIssue(undefined);setNotice("");void detail.refetch();}}>Refresh agreement</Button>}
   </div>
   {detail.isFetching&&<p role="status">Loading agreement…</p>}
   <Problem value={detail.error}/>
   <Problem value={issue}/>
   {notice&&<p role="status">{notice}</p>}
   <fieldset className="stack min-w-0" disabled={busy||detail.isFetching}>
     {selected==="new"&&<Draft workspaceId={workspaceId} send={send}/>}
     {row&&!detail.error&&<AgreementReview key={row.id+row.version+row.status} workspaceId={workspaceId} row={row} send={send}/>}
   </fieldset>
 </section>;
}

export function AgreementFile({workspaceId,label,onFile,kind="AGREEMENT",conversation,passport,ownership,deal}:{deal?:{propertyId:string};ownership?:{propertyId:string};passport?:{propertyId:string;sourceId:string};conversation?:{propertyId:string;threadId:string};kind?:"DEED_OF_ASSIGNMENT"|"POWER_OF_ATTORNEY"|"SURVEY_PLAN"|"CERTIFICATE_OF_OCCUPANCY"|"DISPUTE_EVIDENCE"|"SALE_EVIDENCE"|"PASSPORT_EVIDENCE"|"CONVERSATION"|"AGREEMENT"|"TENANCY"|"PROPERTY_CLAIM"|"METER_READING"|"UTILITY_BILL"|"SERVICE_CHARGE"|"STAY_PHOTO"|"STAY_RECEIPT"|"MAINTENANCE"|"REPAIR_PHOTO";workspaceId:string;label:string;onFile:(id?:string)=>void}){
 const group=deal?"deal":ownership?"ownership":passport?"passport":conversation?"customer":kind==="PROPERTY_CLAIM"?"claim":"agreement";
 const scope=deal??ownership??passport??conversation;
 const active=useRef<AbortController|null>(null);
 const [file,setFile]=useState<EvidenceFile>();
 const [progress,setProgress]=useState("");
 const [error,setError]=useState<unknown>();
 const [receipt,setReceipt]=useState<{mediaId:string;intent:string}|null>(null);
 const intent=useRef({key:"",id:""});
 useEffect(()=>()=>active.current?.abort(),[]);
 async function upload(f?:File){
  if(active.current)return;
  const controller=new AbortController();
  active.current=controller;
  let pending=receipt;
  const signal=controller.signal;
  setError(undefined);
  try{
   if(f){
    setFile(undefined);onFile();setReceipt(null);pending=null;
    setProgress("Preparing document…");
    const {bytes,...meta}=await inspectEvidence(f);
    const key=meta.filename+meta.checksum_sha256;
    if(intent.current.key!==key)intent.current={key,id:crypto.randomUUID()};
    const result=await call<{media:EvidenceFile;upload:unknown}>(group+"-upload",{workspaceId,...scope,...meta,evidence_type:kind,intent:intent.current.id},signal);
    setProgress("Uploading document…");
    await sendEvidence(signedUpload.parse(result.upload),bytes,signal);
    pending={mediaId:result.media.media_id,intent:crypto.randomUUID()};setReceipt(pending);
   }
   setProgress("Checking document…");
   const id=pending?.mediaId??file?.media_id;
   const result=pending?await call<EvidenceFile>(group+"-upload-complete",{workspaceId,...scope,...pending},signal)
     :await call<EvidenceFile>(group+"-file",{workspaceId,...scope,mediaId:id},signal);
   if(result.media_id!==id)throw Error();
   setReceipt(null);setFile(result);onFile(result.status==="READY"&&((!ownership&&!passport&&kind!=="DISPUTE_EVIDENCE"&&kind!=="SALE_EVIDENCE")||result.scan_status==="CLEAN")?result.media_id:undefined);
  }catch(e){if(!signal.aborted)setError(e);}
  finally{setProgress("");active.current=null;}
 }
 return <div className="stack">
   <label className="field">{label}
    <input type="file" accept={kind==="STAY_PHOTO"||kind==="METER_READING"||kind==="REPAIR_PHOTO"?"image/jpeg,image/png":"application/pdf,image/jpeg,image/png"} disabled={!!progress} onChange={e=>{
     const f=e.currentTarget.files?.[0];e.currentTarget.value="";if(f)void upload(f);
    }}/>
   </label>
   <Problem value={error}/>
   {progress?<><p role="status">{progress}</p><Button variant="ghost" onClick={()=>active.current?.abort()}>Cancel upload</Button></>:<>
    {file&&<p role="status">Document · {words(file.status)} · Scan {words(file.scan_status)}</p>}
    {receipt&&<Button variant="secondary" onClick={()=>upload()}>Retry confirmation</Button>}
    {file&&(file.status!=="READY"||(ownership||passport||kind==="DISPUTE_EVIDENCE"||kind==="SALE_EVIDENCE")&&file.scan_status!=="CLEAN")&&<Button variant="secondary" onClick={()=>upload()}>Check document status</Button>}
   </>}
 </div>;
}

function Draft({workspaceId,row,send}:{workspaceId:string;row?:Agreement;send:Send}){
 const rev=row?.current_version,t=rev?.terms;
 const [kind,setKind]=useState<Agreement["agreement_kind"]>(row?.agreement_kind??"RESIDENTIAL_LEASE");
 const [country,setCountry]=useState("NG");
 const [currency,setCurrency]=useState(t?.currency??"NGN");
 const [template,setTemplate]=useState(rev?.template_id??"");
 const [replacing,setReplacing]=useState(false);
 const [document,setDocument]=useState<string|undefined>(rev?.document_media_id??undefined);
 const [property,setProperty]=useState("");
 const [pages,setPages]=useState<string[]>([]);
 const [error,setError]=useState("");
 const cursor=pages.at(-1);
 const properties=useQuery({queryKey:["agreement-properties",workspaceId,cursor],enabled:!row,
   queryFn:({signal})=>call<{items:{id:string;title:string}[];next_cursor?:string}>("owner-properties",{workspaceId,cursor},signal)});
 const templates=useQuery({queryKey:["agreement-templates",workspaceId,kind,country],enabled:/^[A-Z]{2}$/.test(country),
   queryFn:({signal})=>call<Template[]>("agreement-templates",{workspaceId,kind,country},signal)});
 const current=templates.data?.find(v=>v.id===template);
 const digits=/^[A-Z]{3}$/.test(currency)?decimal(currency):2;
 const asAmount=(n?:number)=>n==null?"":(n/10**digits).toFixed(digits);
 function save(e:FormEvent<HTMLFormElement>){
  const data=form(e);
  const text=(key:string)=>String(data.get(key)||"").trim()||undefined;
  const amount=(key:string)=>{
    const value=text(key);
    if(!value)return undefined;
    const [whole,fraction=""]=value.split(".");
    if(!/^\d+(\.\d+)?$/.test(value)||fraction.length>digits)return NaN;
    return Number(whole+fraction.padEnd(digits,"0"));
  };
  if(replacing&&!document){setError("Wait for a ready document or select another file.");return;}
  if(!current&&template){setError("Select an active template for the lease jurisdiction.");return;}
  const clauses=data.getAll("clauses");
  if(current?.clauses?.some(c=>c.required&&!clauses.includes(c.code))){setError("Review and select all required clauses.");return;}
  const terms={
    start_date:text("start"),term_months:number(data,"months"),currency,rent_minor:amount("rent"),frequency:text("frequency"),due_day:number(data,"due"),
    recurring_fees_minor:amount("fees"),rent_collection:text("collection"),deposit_handling:text("deposit"),deposit_minor:amount("depositAmount"),
    deposit_release_days:number(data,"release"),escalation_after_months:number(data,"after"),escalation_bps:number(data,"bps"),
    rent_free_months:number(data,"free"),late_fee_minor:amount("late"),late_fee_grace_days:number(data,"grace"),
    inventory_notes:text("inventory"),house_rules:lines(data,"rules"),special_conditions:lines(data,"conditions"),clauses,
    commercial:kind==="COMMERCIAL_LEASE"?{
      permitted_use:text("use"),fit_out_days:number(data,"fit"),break_after_months:number(data,"break"),break_notice_days:number(data,"notice"),
      service_charge_by:text("service"),insurance_by:text("insurance"),repairs_by:text("repairs"),
      subletting_allowed:data.has("sublet"),signage_allowed:data.has("signage"),parking_spaces:number(data,"parking"),
    }:undefined,
  };
  setError("");
  const draft={terms,template_id:template||undefined,document_media_id:document};
  if(row)void send("edit",{...draft,change_note:text("note")});
  else void send("create",{...draft,property_id:property,agreement_kind:kind,unit_id:text("unit"),listing_id:text("listing"),
    tenant:{display_name:text("tenant"),customer_ref_id:text("customer"),signing_email:text("email")}});
 }
 const c=t?.commercial;
 return <div className="panel stack">
  <h3>{row?"Prepare the next version":"Direct tenancy agreement"}</h3>
  <form className="stack" onSubmit={save}>
    {!row&&<>
      <Problem value={properties.error}/>{properties.isError&&<Button onClick={()=>properties.refetch()}>Reload properties</Button>}
      <label className="field">Property<select required value={property} onChange={e=>setProperty(e.target.value)}>
        <option value="">Select a property</option>{properties.data?.items.map(r=><option key={r.id} value={r.id}>{r.title} · {r.id.slice(0,8)}</option>)}
      </select></label>
      <div className="cluster">
        {!!pages.length&&<Button variant="ghost" onClick={()=>{setProperty("");setPages(p=>p.slice(0,-1));}}>Previous properties</Button>}
        {properties.data?.next_cursor&&<Button variant="ghost" onClick={()=>{setProperty("");setPages(p=>[...p,properties.data.next_cursor!]);}}>More properties</Button>}
      </div>
      <label className="field">Lease type<select value={kind} onChange={e=>{setKind(kinds.parse(e.target.value));setTemplate("");}}>{options(kinds.options.filter(k=>k!=="RENEWAL_ADDENDUM"))}</select></label>
      <Field label="Tenant name" required maxLength={120} name="tenant"/>
      <Field label="Signing email" type="email" name="email"/>
      <details><summary>Existing records</summary>
       <Field label="Unit reference" name="unit"/><Field label="Listing reference" name="listing"/><Field label="Marketplace tenant reference" name="customer"/>
      </details>
    </>}
    <div className="two-columns">
      <Field label="Template country code" required pattern="[A-Z]{2}" maxLength={2} value={country} onChange={e=>{setCountry(e.target.value.toUpperCase());setTemplate("");}}/>
      <label className="field">Agreement template<select value={template} required={!!rev?.template_id} onChange={e=>setTemplate(e.target.value)}>
        <option value="">Choose a template</option>{templates.data?.map(v=><option key={v.id} value={v.id}>{v.title} · v{v.version_no}</option>)}
      </select></label>
    </div>
    <p className="caption">The property jurisdiction controls which templates can be used. An active template and completed document are required before review.</p>
    <Problem value={templates.error}/>{templates.isError&&<Button onClick={()=>templates.refetch()}>Retry templates</Button>}
    {templates.data?.length===0&&<p>No active template is available for this country and agreement type.</p>}
    <div key={template} className="stack">{current?.clauses?.map(cl=><label key={cl.code}><input type="checkbox" name="clauses" value={cl.code} defaultChecked={t?.clauses?.includes(cl.code)} required={cl.required}/> {cl.title}{cl.required&&" · Required"}</label>)}</div>
    <h3>Lease terms</h3>
    <div className="two-columns">
      <Field label="Start date" name="start" type="date" defaultValue={t?.start_date} required/>
      <Field label="Term in months" name="months" type="number" defaultValue={t?.term_months} min={1} max={600} required/>
      <Field label="Currency code" required pattern="[A-Z]{3}" maxLength={3} value={currency} readOnly={!!row} onChange={e=>setCurrency(e.target.value.toUpperCase())}/>
      <Field label="Rent per cycle" name="rent" inputMode="decimal" defaultValue={asAmount(t?.rent_minor)} required/>
      <label className="field">Frequency<select name="frequency" defaultValue={t?.frequency}>{options(frequencies.options)}</select></label>
      <Field label="Due day" name="due" type="number" min={1} max={28} required defaultValue={t?.due_day}/>
      <label className="field">Rent collection<select name="collection" defaultValue={t?.rent_collection??""} required><option value="">Choose how to collect</option>{options(collection.options)}</select></label>
      <label className="field">Deposit handling<select name="deposit" defaultValue={t?.deposit_handling??""} required><option value="">Choose how to handle</option>{options(deposits.options)}</select></label>
      <Field label="Deposit amount" name="depositAmount" inputMode="decimal" defaultValue={asAmount(t?.deposit_minor)}/>
      <Field label="Release within days" name="release" type="number" min={1} max={180} defaultValue={t?.deposit_release_days}/>
    </div>
    <details><summary>Fees and rent adjustments</summary><div className="two-columns">
      <Field label="Recurring fees per cycle" name="fees" inputMode="decimal" defaultValue={asAmount(t?.recurring_fees_minor)}/>
      <Field label="Late fee" name="late" inputMode="decimal" defaultValue={asAmount(t?.late_fee_minor)}/>
      <Field label="Grace period in days" name="grace" type="number" min={0} max={60} defaultValue={t?.late_fee_grace_days}/>
      <Field label="Rent-free months" name="free" type="number" min={1} max={120} defaultValue={t?.rent_free_months}/>
      <Field label="Adjust after months" name="after" type="number" min={1} max={600} defaultValue={t?.escalation_after_months}/>
      <Field label="Adjustment in basis points" name="bps" type="number" min={-10000} max={10000} defaultValue={t?.escalation_bps}/>
    </div></details>
    {kind==="COMMERCIAL_LEASE"&&<div className="stack">
      <h3>Commercial terms</h3>
      <Field label="Permitted use" name="use" maxLength={200} required defaultValue={c?.permitted_use}/>
      <Field label="Fit-out days" name="fit" type="number" min={1} max={730} defaultValue={c?.fit_out_days}/>
      <Field label="Break after months" name="break" type="number" min={1} max={600} defaultValue={c?.break_after_months}/>
      <Field label="Break notice in days" name="notice" type="number" min={1} max={730} defaultValue={c?.break_notice_days}/>
      <Field label="Parking spaces" name="parking" type="number" min={1} max={10000} defaultValue={c?.parking_spaces}/>
      {([["service",c?.service_charge_by],["insurance",c?.insurance_by],["repairs",c?.repairs_by]] as const).map(([field,value])=>
        <label key={field} className="field">{words(field)} paid by<select name={field} defaultValue={value??""} required><option value="">Choose a party</option>{options(["OWNER","TENANT","SHARED"])}</select></label>)}
      <label><input type="checkbox" name="sublet" defaultChecked={c?.subletting_allowed}/> Subletting allowed</label>
      <label><input type="checkbox" name="signage" defaultChecked={c?.signage_allowed}/> Signage allowed</label>
    </div>}
    <label className="field">House rules · one per line<textarea name="rules" defaultValue={t?.house_rules?.join("\n")}/></label>
    <label className="field">Special conditions · one per line<textarea name="conditions" defaultValue={t?.special_conditions?.join("\n")}/></label>
    <Field label="Inventory notes" name="inventory" maxLength={4000} defaultValue={t?.inventory_notes}/>
    {row&&<Field label="Reason for revision" name="note" maxLength={1000}/>}
    {rev?.document_media_id===document&&document&&<p>Current attachment retained · {document}</p>}
    <AgreementFile workspaceId={workspaceId} label="Completed agreement" onFile={id=>{setReplacing(true);setDocument(id);}}/>
    {error&&<p role="alert">{error}</p>}
    <Button type="submit">{row?"Save agreement version":"Create agreement draft"}</Button>
  </form>
 </div>;
}

function AgreementReview({workspaceId,row,send}:{workspaceId:string;row:Agreement;send:Send}){
 const rev=row.current_version;
 const [history,show]=useState(false);
 const [changed,setChanged]=useState(false);
 const versions=useQuery({queryKey:["agreement-versions",workspaceId,row.id],enabled:history,
    queryFn:({signal})=>call<Revision[]>("agreement-versions",{workspaceId,agreementId:row.id},signal)});
 return <>
  <div className="panel stack">
    <div className="split"><h2>{name(row)}</h2><strong>{words(row.status)}</strong></div>
    <p>{words(row.agreement_kind)} · {words(row.source)} · Last updated {when(row.updated_at)}</p>
    <details><summary>Agreement and property references</summary><p>Agreement {row.id}</p><p>Property {row.property_id}</p>
      {row.offer_id&&<p>Offer {row.offer_id}</p>}{row.unit_id&&<p>Unit {row.unit_id}</p>}{row.tenancy_id&&<p>Tenancy {row.tenancy_id}</p>}</details>
    {rev&&<Version item={rev}/>}
    {row.cancel_reason&&<p>Cancellation · {words(row.cancel_reason)}</p>}
    <Button variant="secondary" onClick={()=>show(!history)}>{history?"Hide history":"Version history"}</Button>
    {history&&<><Problem value={versions.error}/>{versions.isFetching&&<p role="status">Loading versions…</p>}
     {versions.isError&&<Button onClick={()=>versions.refetch()}>Retry</Button>}
     {versions.data?.map(v=><details key={v.version_no}><summary>Version {v.version_no} · {when(v.created_at)}</summary><Version item={v}/></details>)}</>}
  </div>
  <div className="panel stack">
    <h3>Parties and signatures</h3>
    {row.signing_method&&<p>{words(row.signing_method)} · Version {row.signing_version_no}</p>}
    {row.participants.map(p=>{
      const signature=row.signatures.find(s=>s.participant_id===p.id);
      return <article key={p.id} className="stack">
       <strong>{p.display_name} · {words(p.role)}</strong>
       <p>{words(p.party_domain)} · {signature?words(signature.status):p.sign_required?"Signature required":"No signature required"}</p>
       {signature?.signed_at&&<p>Signed {when(signature.signed_at)} · {signature.attested_by&&words(signature.attested_by)}</p>}
       {signature?.declined_reason&&<p>{signature.declined_reason}</p>}
       {row.status==="SIGNING"&&row.signing_method==="OFFLINE"&&signature&&["PENDING","AWAITING_CONFIRMATION"].includes(signature.status)&&
        <SignedPage key={signature.status} workspaceId={workspaceId} party={p} send={send}/>}
      </article>;
    })}
    {row.status==="DRAFT"&&<Signers row={row} send={send}/>}
  </div>
  {row.status==="DRAFT"&&<div onChangeCapture={()=>setChanged(true)}><Draft workspaceId={workspaceId} row={row} send={send}/></div>}
  {changed&&<p role="status">Save your changes before sharing the agreement for review.</p>}
  {row.status==="DRAFT"&&!changed&&rev?.document_media_id&&rev.template_id&&<Confirmation title="Share for review" statement="I reviewed the saved version and want to share it with the other party." confirm={()=>send("submit-review",{})}/>}
  {row.status==="REVIEW"&&<div className="panel stack">
    <Button variant="secondary" onClick={()=>send("reopen",{})}>Return to draft</Button>
    <form className="stack" onSubmit={e=>{const data=form(e);void send("send-for-signature",{method:data.get("method")});}}>
      <label className="field">Signing method<select name="method" required><option value="">Choose a method</option>{options(signing.options)}</select></label>
      <p>Electronic signing requires a configured provider. Offline signing requires signed pages and independent confirmation from Marketplace signers.</p>
      <label><input type="checkbox" required/> I confirm the parties and version {rev?.version_no} for signature.</label>
      <Button type="submit">Request signatures</Button>
    </form>
  </div>}
  {row.status==="FULLY_SIGNED"&&<Confirmation title="Activate agreement" statement="I reviewed all signatures, dates, deposit and rent terms. Make this agreement effective and apply its obligations." confirm={()=>send("activate",{})}/>}
  {["DRAFT","REVIEW","SIGNING","FULLY_SIGNED"].includes(row.status)&&<details className="panel"><summary>Cancel agreement</summary>
    <form className="stack" onSubmit={e=>{const data=form(e);void send("cancel",{reason_code:data.get("reason"),note:data.get("note")||undefined});}}>
      <label className="field">Reason<select required name="reason"><option value="">Select a reason</option>{options(["PARTIES_WITHDREW","TERMS_CHANGED","ISSUED_IN_ERROR","OTHER"])}</select></label>
      <Field label="Cancellation note" name="note" maxLength={1000}/>
      <label><input required type="checkbox"/> Cancel this agreement and stop any pending signing request.</label>
      <Button type="submit">Confirm cancellation</Button>
    </form>
  </details>}
 </>;
}

function Confirmation({title,statement,confirm}:{title:string;statement:string;confirm:()=>void}){
 return <form className="panel stack" onSubmit={e=>{e.preventDefault();confirm();}}>
   <label><input type="checkbox" required/> {statement}</label>
   <Button type="submit">{title}</Button>
 </form>;
}

function Version({item}:{item:Revision}){
 const t:Terms=item.terms;
 return <div className="stack">
  <h3>Version {item.version_no} · {money(t.currency,t.rent_minor)} · {words(t.frequency)}</h3>
  <p>{t.start_date} · {t.term_months} months · Due day {t.due_day}</p>
  <p>Rent · {words(t.rent_collection)}<br/>Deposit · {words(t.deposit_handling)} {t.deposit_minor!=null&&money(t.currency,t.deposit_minor)}</p>
  {item.change_note&&<p>{item.change_note}</p>}
  <details><summary>All saved terms</summary>
    {item.document_media_id&&<p>Document {item.document_media_id}</p>}
    {item.template_id&&<p>Template {item.template_id} · v{item.template_version_no}</p>}
    <dl>{Object.entries({...t,...t.commercial}).filter(([k])=>k!=="commercial").map(([key,v])=>
     <div key={key} className="split"><dt>{words(key.replace(/_minor$/,""))}</dt><dd>{typeof v==="boolean"?v?"Yes":"No":Array.isArray(v)?v.join(" · "):key.endsWith("_minor")?money(t.currency,Number(v)):String(v)}</dd></div>)}</dl>
  </details>
 </div>;
}

function SignedPage({workspaceId,party,send}:{workspaceId:string;party:Agreement["participants"][number];send:Send}){
 const [media,setMedia]=useState<string>();
 return <form className="stack" onSubmit={e=>{
    const f=form(e);
    const date=new Date(String(f.get("date")));
    if(!media||!Number.isFinite(date.getTime()))return;
    void send("signatures",{participant_id:party.id,evidence_media_id:media,signed_at:date.toISOString()});
 }}>
    {party.party_domain==="marketplace"&&<p>The tenant confirms this signature separately in Marketplace.</p>}
    <AgreementFile workspaceId={workspaceId} label={"Signed page for "+party.display_name} onFile={setMedia}/>
    <Field type="datetime-local" label={"Signed on · "+party.display_name} name="date" required/>
    <label><input type="checkbox" required/> I have checked the signed page for {party.display_name}.</label>
    <Button disabled={!media} type="submit">Record signature for {party.display_name}</Button>
 </form>;
}

function Signers({row,send}:{row:Agreement;send:Send}){
 const [parties,setParties]=useState(row.participants.map(p=>({...p,key:p.id})));
 return <details>
   <summary>Manage signers</summary>
   <form className="stack" onSubmit={e=>{
      const data=form(e);
      void send("invite-signers",{participants:parties.map((p,i)=>({
       participant_id:p.id||undefined,display_name:data.get("name"+i),role:data.get("role"+i),party_domain:data.get("domain"+i),
       party_ref_id:data.get("ref"+i)||undefined,signing_email:data.get("email"+i)||undefined,sign_required:data.has("required"+i)
      }))});
   }}>
     <p>Keep at least one signing owner or representative and the primary tenant. Existing platform identities must match the property and accepted offer.</p>
     {parties.map((p,i)=><fieldset key={p.key} className="stack">
       <legend>Party {i+1}</legend>
       <Field label="Full name" name={"name"+i} required maxLength={120} defaultValue={p.display_name}/>
       <label className="field">Role<select name={"role"+i} defaultValue={p.role}>{options(roles.options)}</select></label>
       <label className="field">Party account<select name={"domain"+i} defaultValue={p.party_domain}>{options(["individual-owner","marketplace","external"])}</select></label>
       <Field label="Account reference · leave blank for external" name={"ref"+i} defaultValue={p.party_ref_id??""}/>
       <Field label="Signing email" name={"email"+i} type="email" defaultValue={p.signing_email??""}/>
       <label><input type="checkbox" name={"required"+i} defaultChecked={p.sign_required}/> Signature required</label>
       <Button variant="ghost" onClick={()=>setParties(parties.filter(v=>v.key!==p.key))}>Remove party {i+1}</Button>
     </fieldset>)}
     <Button variant="secondary" disabled={parties.length>=20} onClick={()=>setParties([...parties,{key:crypto.randomUUID(),id:"",display_name:"",party_domain:"external",role:"WITNESS",sign_required:true}])}>Add a party</Button>
     <label><input type="checkbox" required/> Replace the participant list with these parties.</label>
     <Button type="submit">Save parties</Button>
   </form>
 </details>;
}
