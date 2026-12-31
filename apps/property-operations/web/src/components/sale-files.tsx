"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {Sale,SaleRoom} from "@/lib/sale-data";
import {AgreementFile} from "./agreements";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

const categories=["TITLE","SURVEY","PLANNING","VALUATION","INSPECTION","TAX","LEGAL","FINANCIAL","OTHER"];
type Action="document"|"remove"|"grant"|"revoke"|"open";
export function SaleFiles({workspaceId,sale,editable}:{workspaceId:string;sale:Sale;editable:boolean}){
 const [room,show]=useState<SaleRoom|null>(),[choice,choose]=useState<Action>(),[reference,target]=useState("");
 const [file,attach]=useState<string>(),[error,fail]=useState<unknown>(),[note,tell]=useState(""),[busy,work]=useState(false);
 const [now,tick]=useState(()=>Date.now());
 useEffect(()=>{
  if(!room?.grants.length)return;
  const timers=room.grants.flatMap(g=>{
    const delay=Date.parse(g.expires_at)-Date.now();
    return g.revoked_at||delay<=0||delay>2147483000?[]:[window.setTimeout(()=>tick(Date.now()),delay+100)];
  });
  return ()=>timers.forEach(id=>window.clearTimeout(id));
 },[room]);
 const pending=useRef<AbortController|null>(null),attempt=useRef({key:"",id:""});
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId,saleId:sale.id,propertyId:sale.property_id};
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 function edit(next?:Action,id=""){choose(next);target(id);attach(undefined);tell("");fail(undefined);}
 async function load(){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  edit();work(true);show(undefined);
  try{
   const result=await call<{room:SaleRoom|null}>("sales-room",scope,ctrl.signal);
   if(!ctrl.signal.aborted){tick(Date.now());show(result.room);}
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{pending.current=null;work(false);}
 }
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(pending.current||!choice||step||!editable)return;
  const data=new FormData(e.currentTarget),v=(k:string)=>String(data.get(k)??"").trim();
  const change={...scope,version:sale.version,roomId:room?.id,reference:reference||undefined,input:choice==="document"?{
   media_id:file,title:v("title"),category:v("category")}:choice==="grant"?{grantee_label:v("recipient"),grantee_ref_id:v("id"),
   grantee_domain:v("domain"),purpose:v("purpose"),expires_in_days:Number(v("days")),categories:data.getAll("access")}:undefined};
  if(choice==="grant"&&!data.getAll("access").length)return tell("Select at least one category to share.");
  const key=JSON.stringify([choice,change]);
  if(key!==attempt.current.key)attempt.current={key,id:v7()};
  const ctrl=new AbortController();pending.current=ctrl;
  work(true);fail(undefined);tell("");
  try{
   const result=await call<SaleRoom>("sales-room-"+choice,{...change,intent:attempt.current.id},ctrl.signal);
   if(!ctrl.signal.aborted){
    attempt.current={key:"",id:""};tick(Date.now());show(result);edit();
    tell({open:"Data room opened.",document:"Document added.",remove:"Document removed from this room.",grant:"Access granted.",revoke:"Access revoked."}[choice]);
   }
  }catch(err){
   if(ctrl.signal.aborted)return;
   if(err instanceof ApiProblem&&err.code!=="STEP_UP_REQUIRED"&&[401,403,404,409].includes(err.status)){show(undefined);edit();}
   fail(err);
  }finally{pending.current=null;work(false);}
 }
 const can=editable&&room?.status==="OPEN"&&!choice;
 return <section className="panel stack">
  <div className="split"><h2>Sale data room</h2><Button variant="secondary" disabled={busy||!!choice} onClick={load}>{room===undefined?"Check data room":"Refresh data room"}</Button></div>
  {room===undefined&&<p>Review restricted documents and time-limited access for this sale.</p>}
  {room===null&&<><p>No data room has been opened for this sale.</p>
   {editable&&!choice&&<Button onClick={()=>edit("open")}>Open data room</Button>}</>}
  {room&&<>
   <p>{words(room.status)} · Created {new Date(room.created_at).toLocaleDateString("en-NG")}</p>
   <div className="split"><h3>Documents</h3>{can&&<Button variant="secondary" onClick={()=>edit("document")}>Add room document</Button>}</div>
   {!room.documents.length&&<p>No files in this room.</p>}
   {room.documents.map(d=><div key={d.id} className="split customer-row"><div><strong>{d.title}</strong><p>{words(d.category)}</p></div>
    {can&&<Button variant="ghost" onClick={()=>edit("remove",d.id)}>Remove {d.title}</Button>}</div>)}
   <div className="split"><h3>Shared access</h3>{can&&<Button variant="secondary" onClick={()=>edit("grant")}>Grant room access</Button>}</div>
   {!room.grants.length&&<p>No access grants recorded.</p>}
   {room.grants.map(g=><div key={g.id} className="split customer-row"><div>
    <strong>{g.grantee_label}</strong><p>{g.grantee_domain} · {g.purpose}</p><p>{g.categories.map(words).join(", ")||"All categories"}</p>
    <p>{g.revoked_at?"Revoked":Date.parse(g.expires_at)<=now?"Expired":"Expires"} · {new Date(g.revoked_at??g.expires_at).toLocaleString("en-NG")}</p>
    <p>Access count · {g.access_count}</p></div>
    {can&&!g.revoked_at&&Date.parse(g.expires_at)>now&&<Button variant="ghost" onClick={()=>edit("revoke",g.id)}>Revoke {g.grantee_label}</Button>}</div>)}
  </>}
  {choice&&<form key={choice} onSubmit={submit} className="stack">
   {choice==="open"&&<p>Opening the room creates a restricted record for this sale. Access must be granted separately.</p>}
   {choice==="remove"&&<p>Remove {room?.documents.find(d=>d.id===reference)?.title} from the shared room?</p>}
   {choice==="revoke"&&<p>End access for {room?.grants.find(g=>g.id===reference)?.grantee_label}?</p>}
   {choice==="document"&&<>
    <Field name="title" label="Room document title" maxLength={200} required/>
    <label className="field">Document category<select name="category">{categories.map(c=><option key={c} value={c}>{words(c)}</option>)}</select></label>
    <p>Existing recipients with this category may also see newly added documents.</p>
    <AgreementFile workspaceId={workspaceId} kind="SALE_EVIDENCE" label="Restricted sale document" onFile={attach}/>
   </>}
   {choice==="grant"&&<>
    <label className="field">Recipient service<select name="domain"><option value="marketplace">Marketplace</option><option value="professional-services">Professional Services</option></select></label>
    <div className="tender-grid"><Field label="Recipient name" name="recipient" maxLength={120} required/><Field label="Recipient service reference" name="id" required/>
    <Field name="purpose" label="Access purpose code" placeholder="title.review" pattern={"[a-z][a-z0-9_.:\\-]{2,99}"} required/>
    <Field name="days" label="Days of access" type="number" min={1} max={30} required/></div>
    <fieldset className="tender-grid"><legend>Share only selected categories, including future files</legend>
     {categories.map(c=><label key={c} className="check-label"><input type="checkbox" name="access" value={c}/>{words(c)}</label>)}</fieldset>
   </>}
   <label className="check-label"><input type="checkbox" required/>I reviewed the sale and the access consequences</label>
   <div className="cluster"><Button type="submit" disabled={busy||step||choice==="document"&&!file}>Confirm {({open:"room opening",grant:"room access",document:"room document",remove:"file removal",revoke:"revocation"})[choice]}</Button>
   <Button variant="ghost" disabled={busy} onClick={()=>edit()}>Cancel room changes</Button></div>
  </form>}
  {busy&&<p role="status">Checking data room…</p>}
  {step?<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);
    try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}
    finally{work(false);}
  }}/>:<Problem value={error}/>}
  {note&&<p role="status">{note}</p>}
 </section>;
}
