"use client";
import {useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {CompanyItem,CompanyDetail,CompanyPlaces,Family,Move,GrantReview} from "@/lib/company-work";
import {companyRules} from "@/lib/company-rules";
import type {ProfessionalOffering} from "@/lib/professional-contracts";
import type {Workspace} from "@/lib/contracts";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

const labels={professional_appointment:"Request appointment",data_room:"Open data room",data_room_grant:"Grant document access",professional_finding:"Record finding",due_diligence_item:"Add condition"};
const notes={professional_appointment:"Review a practitioner’s appointment. The professional records acceptance, work and report submission.",data_room:"Control access to documents for a sale, lease or development. Grant access from a professional appointment.",data_room_grant:"Choose an open room for this property. Access expires within 90 days and requires a separate company approval.",professional_finding:"Review evidence supplied by the professional. Linking a finding leaves the condition open.",due_diligence_item:"Track a condition on an open sale, land transaction or commercial deal."};
const allowed=(values:readonly string[],v:string)=>values.includes(v);
const time=(v:string)=>new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
type Place=CompanyPlaces["items"][number];
export function CompanyAdvice({workspace,card,back}:{workspace:Workspace;card?:ProfessionalOffering;back:()=>void}){
 const workspaceId=workspace.id;
 const [after,page]=useState<string>(),[place,pick]=useState<Place>();
 const records=useQuery({queryKey:["company-places",workspaceId,after],enabled:!place,
  queryFn:({signal})=>call<CompanyPlaces>("company-advice-places",{workspaceId,after},signal)});
 if(place)return <Work area={place} workspaceId={workspaceId} card={card} close={()=>pick(undefined)}/>;
 return <section className="panel stack">
  <div className="split"><h2>Company advice and diligence</h2><Button variant="ghost" onClick={back}>{card?"Back to service":"Back to professionals"}</Button></div>
  <p>{workspace.name} · Select a registered property to see its authorised records.</p>
  <Problem value={records.error}/>
  {records.isPending&&<p role="status">Checking your property access…</p>}
  {records.isError&&<Button onClick={()=>records.refetch()}>Try again</Button>}
  {records.data&&<>
   {!records.data.items.some(p=>!card||p.write.includes("professional_appointment"))&&<p>No accessible properties for this task on this page.</p>}
   {records.data.items.filter(p=>!card||p.write.includes("professional_appointment")).map(p=><Button key={p.id} variant="secondary" onClick={()=>pick(p)}>Open records for {p.name}</Button>)}
   {after&&<Button variant="ghost" onClick={()=>page(undefined)}>First properties</Button>}
   {records.data.next&&<Button onClick={()=>page(records.data?.next)}>More properties</Button>}
  </>}
 </section>;
}
function Work({area,workspaceId,card,close}:{area:Place;workspaceId:string;card?:ProfessionalOffering;close:()=>void}){
 const [family,select]=useState<Family>(area.read.includes("professional_appointment")?"professional_appointment":"due_diligence_item");
 const [parent,within]=useState<CompanyItem>(),[record,open]=useState<string>(),[action,choose]=useState(card?"CREATE":"");
 const [offset,page]=useState(0),[filter,setFilter]=useState(""),[busy,wait]=useState(false),[error,fail]=useState<unknown>(),[notice,tell]=useState("");
 const [requesting,request]=useState(false),[review,showReview]=useState<GrantReview>();
 const [secure,unlock]=useState(false);
 const last=useRef({key:"",intent:""}),head=useRef<HTMLHeadingElement>(null);
 const rule=companyRules[family],key={workspaceId,place:area.id,source:area.source,family,parent:parent?.id};
 const list=useQuery({queryKey:["company-advice-list",key,filter,offset],enabled:!record&&!action,queryFn:({signal})=>call<{items:CompanyItem[]}>("company-advice-list",{...key,offset,state:filter||undefined},signal)});
 const view=useQuery({queryKey:["company-advice-read",key,record],enabled:!!record,refetchOnWindowFocus:false,staleTime:0,
  queryFn:({signal})=>call<CompanyDetail>("company-advice-read",{...key,record},signal)});
 const r=view.data?.record,create=action==="CREATE",write=area.write.includes(family);
 const move:Move|undefined=Object.entries(rule.moves).find(([name])=>name===action)?.[1];
 const proof=(create&&rule.secure&&!requesting)||move?.mfa||error instanceof ApiProblem&&["MFA_REQUIRED","STEP_UP_REQUIRED"].includes(error.code);
 const people=card?.practitioners.filter(p=>allowed(rule.kinds,p.profession))??[];
 function reset(){request(false);showReview(undefined);choose("");fail(undefined);tell("");unlock(false);}
 function go(k:Family,root?:CompanyItem,id?:string){reset();page(0);setFilter("");open(id);within(root);select(k);head.current?.focus();}
 const canAdd=write&&(family==="professional_appointment"?!!card:family==="data_room_grant"?["ACCEPTED","IN_PROGRESS","REPORT_SUBMITTED"].includes(parent?.state??""):family==="professional_finding"?["IN_PROGRESS","REPORT_SUBMITTED"].includes(parent?.state??""):true);
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  if(busy||!action||proof&&!secure)return;
  const form=e.currentTarget,data=new FormData(form);
  const text=(key:string)=>String(data.get(key)??"").trim()||undefined;
  const person=people[Number(text("person"))];
  const evidence=text("evidence")?.split(/[\s,]+/);
  const payload={...key,reason:text("reason"),confirmed:true,evidence,...(create?{
   title:text("title"),kind:person?.profession??text("kind"),purpose:text("purpose"),person:person?.account_id,offering:person?card?.id:undefined,
   subject:text("subject"),approval:text("approval"),ends:text("ends")?new Date(text("ends")!).toISOString():undefined
  }:{record,version:r?.version,action,reference:text("reference")})};
  const signature=JSON.stringify([requesting,payload]);
  if(last.current.key!==signature)last.current={key:signature,intent:v7()};
  wait(true);fail(undefined);
  try{
   if(requesting){
    const preview=review?{id:review.id,version:review.version,digest:review.digest}:undefined;
    const result=await call<GrantReview>(preview?"company-advice-request":"company-advice-policy",{...payload,intent:last.current.intent,preview});
    showReview(result);
    const box=form.querySelector<HTMLInputElement>('input[name="reviewed"]');
    if(box)box.checked=false;
    if(result.request){request(false);unlock(false);last.current={key:"",intent:""};}
    return;
   }
   const item=await call<CompanyItem>(create?"company-advice-create":"company-advice-move",{...payload,intent:last.current.intent});
   reset();tell(item.title+" · "+words(item.state));last.current={key:"",intent:""};
   if(record===item.id)await view.refetch();else open(item.id);
   head.current?.focus();
  }catch(e){fail(e);unlock(false);}finally{wait(false);}
 }
 return <section className="panel stack wrap-anywhere">
  <div className="split"><div><p className="caption muted">{area.name}{parent?" · "+parent.title:""}</p><h2 ref={head} tabIndex={-1}>{rule.title}</h2></div>
   <Button variant="ghost" disabled={busy} onClick={()=>record?go(family,parent):parent?go("professional_appointment",undefined,parent.id):close()}>{record?"Back to records":parent?"Back to appointment":"Change property"}</Button></div>
  <p>{notes[family]}</p>
  {notice&&<p role="status">{notice}</p>}
  <Problem value={error??(record?view.error:action?null:list.error)}/>
  {!record&&!action&&<>
   {!parent&&<div className="cluster">{area.read.filter(k=>!companyRules[k].nested).map(k=><Button key={k} variant={k===family?"primary":"secondary"} onClick={()=>go(k)}>{companyRules[k].title}</Button>)}</div>}
   <div className="split">
    <label className="field">Record status<select value={filter} onChange={e=>{setFilter(e.target.value);page(0);}}><option value="">All statuses</option>{rule.states.map(s=><option key={s} value={s}>{words(s)}</option>)}</select></label>
    {canAdd&&<Button onClick={()=>{reset();choose("CREATE");}}>{labels[family]}</Button>}
   </div>
   {family==="professional_appointment"&&!card&&write&&<p className="muted">To request an appointment, open a directory service with a named practitioner.</p>}
   {list.isPending&&<p role="status">Loading {rule.title.toLowerCase()}…</p>}
   {list.isError&&<Button onClick={()=>list.refetch()}>Reload records</Button>}
   {list.data?.items.length===0&&<p>No matching records on this page.</p>}
   <ul className="section-list">{list.data?.items.map(item=><li className="split" key={item.id}>
    <div><strong>{item.title}</strong><p className="caption muted">{words(item.kind)} · {words(item.state)} · {time(item.created_at)}</p></div>
    <Button variant="secondary" onClick={()=>{reset();open(item.id);}}>Review<span className="sr-only"> {item.title}</span></Button></li>)}</ul>
   <div className="cluster">{offset>0&&<Button variant="ghost" onClick={()=>page(offset-20)}>Previous records</Button>}{list.data?.items.length===20&&<Button onClick={()=>page(offset+20)}>Next records</Button>}</div>
  </>}
  {record&&view.isFetching&&<p role="status">Checking the latest revision…</p>}
  {record&&view.isError&&<Button onClick={()=>view.refetch()}>Retry review</Button>}
  {r&&view.isSuccess&&!view.isFetching&&<>
   <header className="advice-head"><div><p className="caption muted">{words(r.kind)} · Revision {r.version}</p><h3>{r.title}</h3></div><strong>{words(r.state)}</strong></header>
   {r.attributes?.purpose&&<p>{r.attributes.purpose}</p>}{r.ends_at&&<p>Expires {time(r.ends_at)}</p>}
   <p className="caption muted">Record · {r.id}</p>
   {r.subject_id&&<p>Related record · {r.subject_id}</p>}{r.approval_id&&<p>Company approval · {r.approval_id}</p>}
   {r.counterparty_reference&&<p>Professional · {r.counterparty_reference}</p>}{r.external_reference&&<p>External record · {r.external_reference}</p>}
   {r.evidence_refs?.map((id,i)=><p key={i}>Evidence · {id}</p>)}
   <details className="advice-refs"><summary>Action history</summary>
   <ol className="section-list">{view.data.history.map((e,i)=><li key={i}>{time(e.created_at)} · {words(e.action)} · {words(e.to_state)}</li>)}</ol>
   {!view.data.history.length&&<p>No history returned.</p>}</details>
   {view.data.separated&&<p className="alert">An independent colleague must make the next approval decision.</p>}
   {!action&&<div className="cluster">
    {family==="professional_appointment"&&area.read.filter(k=>companyRules[k].nested).map(k=><Button key={k} variant="secondary" onClick={()=>go(k,r)}>{companyRules[k].title}</Button>)}
    {view.data.moves.map(name=><Button key={name} variant="secondary" onClick={()=>{reset();choose(name);}}>{words(name)}</Button>)}
    <Button variant="ghost" onClick={()=>view.refetch()}>Refresh record</Button>
   </div>}
  </>}
  {action&&(create||r&&view.isSuccess&&!view.isFetching)&&<>
   <form key={family+action+r?.version} className="stack advice-decision" onSubmit={submit} onChange={event=>{const box=event.currentTarget.querySelector<HTMLInputElement>('input[name="reviewed"]');if(box&&event.nativeEvent.target!==box){box.checked=false;showReview(undefined);}}}>
    <h3>{requesting?"Request access approval":create?labels[family]:words(action)}</h3>
    <fieldset className="stack min-w-0" disabled={busy}>
    {create&&<>
     {family==="professional_appointment"?<label className="field">Named practitioner<select required name="person" defaultValue=""><option value="">Choose a practitioner</option>{people.map((p,i)=><option key={i} value={i}>{p.name} · {words(p.profession)} · {p.region}</option>)}</select>{!people.length&&"No practitioner here has a supported appointment category."}</label>:
      <label className="field">Category<select required name="kind" defaultValue=""><option value="">Choose a category</option>{rule.kinds.map(k=><option key={k} value={k}>{words(k)}</option>)}</select></label>}
     <Field name="title" label="Record title" required minLength={3} maxLength={200}/>
     {["professional_appointment","data_room_grant"].includes(family)&&<Field name="purpose" label="Purpose" required minLength={5} maxLength={300}/>}
     {family==="due_diligence_item"&&<Field name="subject" label="Open sale, land or commercial transaction reference" required/>}
     {family==="data_room_grant"&&<>
      <Field name="subject" label="Open data room reference" required/>
      <Field name="ends" label="Access ends (local time)" type="datetime-local" required/>
      {area.request&&<Button variant="secondary" onClick={e=>{
       const box=e.currentTarget.form?.querySelector<HTMLInputElement>('input[name="reviewed"]');
       if(box)box.checked=false;
       request(!requesting);showReview(undefined);unlock(false);fail(undefined);
      }}>{requesting?"Use existing approval":"Request a new approval"}</Button>}
      {!requesting&&<Field name="approval" defaultValue={review?.request} label="Approval for this appointment, room, access and expiry" required/>}
     </>}
    </>}
    {move?.reference&&<Field name="reference" label={action==="LINK_CONDITION"?"Open condition reference":"Review reference"} required minLength={3} maxLength={300}/>}
    {(move?.evidence||create&&family==="professional_finding")&&<Field name="evidence" label="Media evidence references, separated by commas" required/>}
    <label className="field">Reason for the audit record<textarea name="reason" minLength={3} maxLength={2000} required/></label>
    {review&&<div className="panel stack" role="status">
     <h4>{review.room} · Policy revision {review.version}</h4>
     {review.levels.map((level,i)=><p key={i}>Level {i+1} · {level.count} × {level.capability} · MFA required</p>)}
     {review.request&&review.deadline?<p>Pending approval · {review.request} · Decision due {time(review.deadline)}. Access remains closed. After independent approval, confirm your identity and grant access separately.</p>:<p>Check the appointment, room, access level and exact expiry. A colleague must approve this request before you can grant access.</p>}
    </div>}
    <label><input name="reviewed" type="checkbox" required/> I have checked the decision and the property, {area.name}</label>
    </fieldset>
    <div className="cluster"><Button type="submit" disabled={busy||proof&&!secure}>{requesting?(review?"Send approval request":"Check approval policy"):create?labels[family]:"Confirm "+words(action).toLowerCase()}</Button>
    <Button variant="ghost" disabled={busy} onClick={reset}>Discard changes</Button></div>
   </form>
   {proof&&!secure&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    wait(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);unlock(true);tell("Security confirmed. Check the decision before submitting.");}catch(e){fail(e);}finally{wait(false);}
   }}/>}
  </>}
 </section>;
}
