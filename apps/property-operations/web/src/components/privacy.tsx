"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {PrivacyCase,PrivacyPreferences} from "@/lib/privacy-data";
import type {ReportDetail} from "@/lib/report-contracts";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";

const purposes=["MARKETING_EMAIL","MARKETING_SMS","MARKETING_PUSH","PRODUCT_ANALYTICS","AI_INSIGHTS","PARTNER_FINANCING","PARTNER_INSURANCE","PUBLIC_OWNER_PROFILE"];
const kinds=["ACCESS","EXPORT","CORRECTION","DELETION","OBJECTION","RESTRICTION"];
function futureExpiry(value:string){return Date.parse(value)>Date.now();}
const local=(t:string)=>new Date(t).toLocaleString("en-NG");
type View="closed"|"requests"|"new"|"preferences"|"decision"|"case";
export function Privacy(){
 const [view,change]=useState<View>("closed"),[cases,list]=useState<PrivacyCase[]>([]),[row,select]=useState<PrivacyCase>();
 const [data,save]=useState<PrivacyPreferences>(),[purpose,choose]=useState(""),[type,kind]=useState("ACCESS");
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState(""),[report,show]=useState<ReportDetail>();
 const ctrl=useRef<AbortController|null>(null),attempt=useRef({key:"",id:""});
 useEffect(()=>()=>ctrl.current?.abort(),[]);
 const before=data?.items.find(i=>i.purpose===purpose);
 const withdraw=before?.decision==="GRANTED";
 const step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 function go(v:View){change(v);fail(undefined);tell("");show(undefined);if(v==="closed"){save(undefined);list([]);select(undefined);choose("");}}
 async function run<T>(action:string,value:Record<string,unknown>,apply:(result:T)=>void,write=false){
  if(ctrl.current)return;
  work(true);fail(undefined);tell("");show(undefined);
  const c=new AbortController();ctrl.current=c;
  const key=JSON.stringify([action,value]);
  if(write&&key!==attempt.current.key)attempt.current={key,id:v7()};
  try{
   const result=await call<T>(action,write?{...value,intent:attempt.current.id}:value,c.signal);
   if(!c.signal.aborted){if(write)attempt.current={key:"",id:""};apply(result);}
  }catch(e){if(!c.signal.aborted)fail(e);}
  finally{ctrl.current=null;work(false);}
 }
 function requests(){void run<PrivacyCase[]>("privacy-list",{},v=>{go("requests");list(v);});}
 function preferences(){void run<PrivacyPreferences>("privacy-preferences",{},v=>{go("preferences");save(v);});}
 function details(v:PrivacyCase){go("case");select(v);}
 function read(r:PrivacyCase){void run<PrivacyCase>("privacy-read",{requestId:r.id},details);}
 function decide(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!data)return;
  const f=new FormData(e.currentTarget),end=String(f.get("expires")??"");
  if(end&&!futureExpiry(end))return tell("Choose a future expiry.");
  const input={purpose,decision:withdraw?"WITHDRAWN":"GRANTED",policy_version:withdraw?before.policy_version:data.notice?.version,expires_at:end?new Date(end).toISOString():undefined};
  void run<PrivacyPreferences["items"][number]>("privacy-consent",{input,previous:before?.decided_at??null},result=>{
    save({...data,items:[...data.items.filter(r=>r.purpose!==purpose),result]});go("preferences");
    tell(words(result.purpose)+" · "+words(result.decision));
  },true);
 }
 return <section className="panel stack">
  <h2>Privacy</h2><p>Personal owner account · Your privacy choices and data requests</p>
  <div className="cluster">
   <Button variant="secondary" disabled={busy} onClick={preferences}>Privacy choices</Button>
   <Button variant="secondary" disabled={busy} onClick={requests}>Data requests</Button>
   {view!=="closed"&&<Button variant="ghost" disabled={busy} onClick={()=>go("closed")}>Close privacy details</Button>}
  </div>
  {view==="preferences"&&data&&<>
    {!data.notice&&<p>The current privacy notice is unavailable. You can still withdraw existing consent.</p>}
    {purposes.map(p=>{
      const r=data.items.find(c=>c.purpose===p);
      return <div key={p} className="customer-row split"><div><h3>{words(p)}</h3>
       {r?<><p>{words(r.decision)} · {local(r.decided_at)} · Notice {r.policy_version}</p>
         {r.expires_at&&<p>Expiry · {local(r.expires_at)}</p>}</>:<p>No decision recorded</p>}</div>
       {(data.notice||r?.decision==="GRANTED")&&<Button variant="secondary" disabled={busy} onClick={()=>{choose(p);go("decision");}}>
        {r?.decision==="GRANTED"?"Withdraw":"Review"} {words(p)}</Button>}
      </div>;
    })}
  </>}
  {view==="decision"&&data&&<form className="stack" onSubmit={decide}>
    <h3>{withdraw?"Withdraw":"Grant"} consent · {words(purpose)}</h3>
    {withdraw?<p>Withdraw the decision recorded against notice {before.policy_version}. This does not delete existing records.</p>:data.notice&&<>
     <h4>Privacy notice · {data.notice.version}</h4>
     <p style={{whiteSpace:"pre-wrap"}}>{data.notice.text}</p>
     <Field type="datetime-local" label="Expiry in local time (optional)" name="expires"/>
    </>}
    <label className="check-label"><input required type="checkbox"/>I confirm this privacy choice for the selected purpose</label>
    <div><Button type="submit" disabled={busy||!withdraw&&!data.notice}>Confirm {withdraw?"withdrawal":"consent"}</Button></div>
  </form>}
  {view==="requests"&&<>
    <div><Button disabled={busy} onClick={()=>{kind("ACCESS");go("new");}}>New data request</Button></div>
    {!cases.length&&<p>No data requests on this account.</p>}
    {cases.map(r=><div key={r.id} className="customer-row split">
      <div><h3>{words(r.request_type)} · {words(r.status)}</h3><p>Submitted {local(r.created_at)}</p></div>
      <Button variant="secondary" disabled={busy} onClick={()=>read(r)}>Review request {r.id.slice(-8)}</Button>
    </div>)}
  </>}
  {view==="new"&&<form className="stack" onSubmit={e=>{
    e.preventDefault();const f=new FormData(e.currentTarget);
    void run<PrivacyCase>("privacy-open",{input:{request_type:type,details:String(f.get("details")??"").trim()||undefined}},details,true);
  }}>
    <label className="field">Request type<select value={type} onChange={e=>kind(e.target.value)}>{kinds.map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>
    <p>{type==="DELETION"?"Deletion requires review. Some records may be retained, and this request does not close your account immediately.":"The service may ask you to verify your identity before processing."}</p>
    <label className="field">What should the review team know?<textarea name="details" maxLength={4000} rows={4}/></label>
    <p>Leave out verification codes, identity documents and bank details.</p>
    <label className="check-label" key={type}><input required type="checkbox"/>I confirm this {words(type).toLowerCase()} request</label>
    <div><Button disabled={busy} type="submit">Submit data request</Button></div>
  </form>}
  {view==="case"&&row&&<>
    <h3>{words(row.request_type)} · {words(row.status)}</h3>
    <p>Reference · {row.id}</p><p>Submitted {local(row.created_at)} · Due {local(row.due_at)}</p>
    {row.verified_at&&<p>Requester confirmed {local(row.verified_at)}</p>}
    {row.details&&<p>{row.details}</p>}{row.decision_reason&&<p>{row.decision_reason}</p>}
    {row.decided_at&&<p>Decision · {local(row.decided_at)}</p>}
    {!!row.retained_categories.length&&<p>Retained records · {row.retained_categories.map(words).join(", ")}</p>}
    <div className="cluster">
      {row.status==="SUBMITTED"&&<Button disabled={busy||step} onClick={()=>run<PrivacyCase>("privacy-verify",{requestId:row.id,revision:row.version},details,true)}>Verify requester</Button>}
      <Button variant="secondary" disabled={busy} onClick={()=>read(row)}>Refresh data request</Button>
      {row.report_id&&<Button variant="secondary" disabled={busy} onClick={()=>run<ReportDetail>("privacy-report",{requestId:row.id,reportId:row.report_id},show)}>Check private export</Button>}
    </div>
    {report&&<><p>Private export · {words(report.status)}</p>
      {report.status==="READY"&&report.download_url&&report.download_expires_at&&<a href={report.download_url} target="_blank" rel="noopener noreferrer" className="button primary">Open private PDF · expires {local(report.download_expires_at)}</a>}</>}
  </>}
  {busy&&<p role="status">Checking privacy records…</p>}
  {step?<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Select Verify requester again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>:<Problem value={error}/>}
  {note&&<p role="status">{note}</p>}
 </section>;
}
