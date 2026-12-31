"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {ApiProblem,call} from "@/lib/browser-api";
import type {OwnerParty,Invitation,Consent,ConsentStatus,Parties} from "@/lib/rights-data";
import type {PersonalProperty} from "@/lib/portfolio-contracts";
import {delegable} from "@/lib/owner-grants";
import {AgreementFile} from "./agreements";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

type Task="add"|"remove"|"accept"|"decline"|"ask"|"approve"|"reject";
const labels={add:"Add a party",remove:"Remove party",accept:"Accept role",decline:"Decline role",ask:"Request consent",approve:"Approve request",reject:"Reject request"};
const roles=["CO_OWNER","AUTHORIZED_REPRESENTATIVE","ESTATE_EXECUTOR","BENEFICIAL_OWNER"];
const purposes=["LISTING_PUBLISH","SALE","MANAGER_ASSIGNMENT","OWNERSHIP_TRANSFER","PRICE_CHANGE","LEASE"];
const types=["property","listing","sale_transaction","manager_assignment","agreement","price_schedule"];
const choices=(values:string[])=>values.map(v=><option key={v} value={v}>{words(v.toUpperCase())}</option>);
const dated=(v:string)=>new Date(v).toLocaleString("en-NG");
function grant(p:OwnerParty|Invitation){
 return <><p>{words(p.party_role)}{p.share_bps!=null?" · "+(p.share_bps/100).toFixed(2)+"%":""}</p>
   {!!p.capabilities.length&&<p>Permissions · {p.capabilities.join(", ")}</p>}
   {p.valid_until&&<p>Valid until {dated(p.valid_until)}</p>}</>;
}
export function Rights({workspaceId}:{workspaceId:string}){
 const [view,tab]=useState("invites"),[pages,move]=useState<string[]>([]),[site,pick]=useState<PersonalProperty>();
 const [task,edit]=useState<Task>(),[member,select]=useState<OwnerParty>(),[invitation,choose]=useState<Invitation>(),[decision,review]=useState<Consent>();
 const [selected,setSelected]=useState(false),[revision,bump]=useState(0);
 const [role,assign]=useState(roles[0]),[target,setTarget]=useState("property"),[media,file]=useState<string>();
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const attempt=useRef({key:"",id:""}),pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 const scope={workspaceId},cursor=pages.at(-1),options={retry:false,refetchOnWindowFocus:false};
 const invites=useQuery({...options,queryKey:["rights-invites",workspaceId],enabled:view==="invites"&&!task,queryFn:({signal})=>call<Invitation[]>("rights-invites",scope,signal)});
 const mine=useQuery({...options,queryKey:["rights-mine",workspaceId],enabled:view==="mine"&&!task,queryFn:({signal})=>call<Consent[]>("rights-mine",scope,signal)});
 const sites=useQuery({...options,queryKey:["rights-sites",workspaceId,cursor],enabled:view==="sites"&&!site,
   queryFn:({signal})=>call<{items:PersonalProperty[];next_cursor:string|null}>("owner-properties",{...scope,cursor},signal)});
 const parties=useQuery({...options,queryKey:["rights-parties",workspaceId,site?.id],enabled:!!site&&view==="sites"&&!task,
   queryFn:({signal})=>call<Parties>("rights-parties",{...scope,propertyId:site!.id},signal)});
 const history=useQuery({...options,queryKey:["rights-history",workspaceId,site?.id],enabled:!!site&&view==="history"&&!task,
   queryFn:({signal})=>call<Consent[]>("rights-history",{...scope,propertyId:site!.id},signal)});
 const active=view==="invites"?invites:view==="mine"?mine:view==="history"?history:site?parties:sites;
 const locked=busy||active.isFetching,step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const rep=role==="AUTHORIZED_REPRESENTATIVE"||role==="ESTATE_EXECUTOR";
 function change(action?:Task){
   edit(action);select(undefined);choose(undefined);review(undefined);file(undefined);setSelected(false);assign(roles[0]);setTarget("property");fail(undefined);tell("");
 }
 function consent(r:Consent){
  return <div key={r.id} className="customer-row stack">
    <h3>{words(r.action_type)} · {words(r.decision)}</h3>
    <p>{r.property_title??site?.title} · {r.property_id}</p>
    <p>{words(r.target_type.toUpperCase())} · {r.target_id}</p>
    <p>Party · {r.party_id}</p><p>Expires · {dated(r.expires_at)}</p>
    {r.decided_at&&<p>Decided · {dated(r.decided_at)}</p>}{r.decision_note&&<p>{r.decision_note}</p>}
    {!task&&view==="mine"&&r.decision==="PENDING"&&<div className="cluster">
     <Button onClick={()=>{change("approve");review(r);}}>Approve request</Button>
     <Button variant="secondary" onClick={()=>{change("reject");review(r);}}>Reject request</Button></div>}
  </div>;
 }
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault();if(!task||locked||step||pending.current)return;
  const form=new FormData(e.currentTarget),v=(k:string)=>String(form.get(k)??"").trim();
  const data:Record<string,unknown>={...scope,propertyId:site?.id??invitation?.property_id??decision?.property_id};
  let name="";
  if(task==="add"){
    name="rights-add";
    const share=v("share")?Math.round(Number(v("share"))*100):undefined;
    if(share!=null&&(!Number.isSafeInteger(share)||share<1||share>9999))return tell("Enter a share between 0.01% and 99.99%.");
    if(v("expiry")&&Date.parse(v("expiry"))<=Date.now())return tell("Choose a future expiry.");
    data.reviewedStatus=parties.data?.primary.status;
    data.input={party_role:role,display_name:v("name"),email:v("email")||undefined,share_bps:share,
      capabilities:form.getAll("permissions"),valid_until:v("expiry")?new Date(v("expiry")).toISOString():undefined,evidence_media_id:media};
  }else if(member){
    name="rights-remove";Object.assign(data,{partyId:member.id,role:member.party_role,status:member.status});
  }else if(invitation){
    name="rights-respond";Object.assign(data,{partyId:invitation.party_id,accept:task==="accept"});
  }else if(task==="ask"){
    name="rights-request";data.input={action_type:v("purpose"),target_type:target,target_id:target==="property"?site!.id:v("target")};
  }else if(decision){
    name="rights-decide";Object.assign(data,{consentId:decision.id,targetId:decision.target_id,input:{decision:task==="approve"?"APPROVED":"REJECTED",note:v("reason")||undefined}});
  }else return;
  const key=JSON.stringify([name,data]);if(key!==attempt.current.key)attempt.current={key,id:v7()};
  const ctrl=new AbortController();pending.current=ctrl;work(true);fail(undefined);tell("");
  try{
   const r=await call<OwnerParty|ConsentStatus|Consent>(name,{...data,intent:attempt.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   attempt.current={key:"",id:""};change();
   tell("threshold" in r?words(r.threshold)+" · "+(r.satisfied?"Consent requirement met":"Awaiting consent"):
     "decision" in r?"Decision · "+words(r.decision):r.display_name+" · "+words(r.status));
  }catch(err){if(!ctrl.signal.aborted)fail(err);}
  finally{pending.current=null;work(false);}
 }
 return <section className="stack customer">
  <header className="split"><p className="caption muted">Personal workspace · Authority and consent</p>
   {!task&&<Button variant="secondary" disabled={locked} onClick={()=>{tell("");void active.refetch();}}>Refresh rights</Button>}</header>
  {!task&&!site&&<div className="cluster">
   {Object.entries({invites:"Role invitations",mine:"My decisions",sites:"Property parties"}).map(([v,label])=>
    <Button key={v} disabled={busy} aria-pressed={view===v} variant={view===v?"primary":"secondary"} onClick={()=>{change();move([]);tab(v);}}>{label}</Button>)}
  </div>}
  {site&&<div className="stack"><h2>{site.title}</h2><p>Property · {site.id}</p>{!task&&<div className="cluster">
   <Button variant="ghost" disabled={busy} onClick={()=>{change();tab("sites");pick(undefined);}}>Back to properties</Button>
   <Button variant="secondary" disabled={busy} onClick={()=>{change();tab(view==="sites"?"history":"sites");}}>{view==="sites"?"Consent history":"View parties"}</Button>
  </div>}</div>}
  {locked&&<p role="status">Checking property rights…</p>}
  {!task&&active.error&&<Problem value={active.error}/>}
  {!task&&!active.error&&!active.isFetching&&<div className="panel stack">
    {view==="invites"&&invites.data&&<>
     <h2>Invitations to your verified email</h2>
     {!invites.data.length&&<p>No pending role invitations.</p>}
     {invites.data.map(r=><div key={r.party_id} className="customer-row stack">
      <h3>{r.property_title}</h3><p>{r.property_id}</p>{grant(r)}
      <div className="cluster"><Button onClick={()=>{change("accept");choose(r);}}>Accept role</Button>
        <Button variant="secondary" onClick={()=>{change("decline");choose(r);}}>Decline role</Button></div></div>)}
    </>}
    {view==="mine"&&mine.data&&<>
     <h2>Consent requests awaiting your decision</h2>
     {!mine.data.length&&<p>No pending decisions.</p>}{mine.data.map(consent)}
    </>}
    {view==="sites"&&!site&&sites.data&&<>
     <h2>Select a property</h2>
     {sites.data.items.length===0&&<p>No properties on this page.</p>}
     {sites.data.items.map(p=>
      <div key={p.id} className="customer-row split"><div><h3>{p.title}</h3><p>{p.id}</p></div>
       <Button variant="secondary" onClick={()=>{change();pick(p);}}>Review {p.title}</Button></div>)}
     <div className="cluster">
       {pages.length>0&&<Button variant="ghost" onClick={()=>move(pages.slice(0,-1))}>Previous properties</Button>}
       {sites.data.next_cursor&&<Button variant="secondary" onClick={()=>move([...pages,sites.data.next_cursor!])}>More properties</Button>}
     </div>
    </>}
    {site&&view==="sites"&&parties.data&&<>
      <div className="split"><h2>Authority · {words(parties.data.primary.status)}</h2>
       {["ACTIVE","DRAFT"].includes(site.status)&&!["UNDER_VERIFICATION","TRANSFER_PENDING","TRANSFERRED","REJECTED"].includes(parties.data.primary.status)
        ?<Button onClick={()=>change("add")}>Add a party</Button>:<p>The property or claim status prevents new invitations.</p>}
      </div>
      {parties.data.parties.map(p=><div key={p.id} className="customer-row stack">
       <h3>{p.display_name} · {words(p.status)}</h3>{grant(p)}<p>Party · {p.id}</p>
       {p.invite_email&&<p>{p.invite_email}</p>}
       {p.party_role!=="OWNER"&&["ACTIVE","INVITED"].includes(p.status)&&<div><Button variant="secondary" onClick={()=>{change("remove");select(p);}}>Remove {p.display_name}</Button></div>}
      </div>)}
    </>}
    {site&&view==="history"&&history.data&&<>
      <div className="split"><h2>Consent history</h2><Button onClick={()=>change("ask")}>Request consent</Button></div>
      {!history.data.length&&<p>No consent requests recorded.</p>}{history.data.map(consent)}
    </>}
  </div>}
  {task&&<section className="panel stack">
    <h2>{labels[task]}</h2>
    <form className="stack" onSubmit={submit}>
     <fieldset disabled={locked} className="stack" style={{border:0,margin:0,padding:0,minWidth:0}}>
      {task==="add"&&<>
       <p>Changes to co-owners or beneficial owners can trigger re-verification of your authority.</p>
       <label className="field">Role on property<select value={role} onChange={e=>{assign(e.target.value);file(undefined);setSelected(false);}}>{choices(roles)}</select></label>
       <Field label="Full name" name="name" required maxLength={160}/>
       <Field label={role==="BENEFICIAL_OWNER"?"Email for invitation (optional)":"Invitee email"} type="email" name="email" required={role!=="BENEFICIAL_OWNER"}/>
       {rep?<fieldset className="stack"><legend>Delegated permissions</legend>
         <p>Grant only the capabilities needed for the mandate.</p>
         <div className="tender-grid">{delegable.map(k=><label key={k} className="check-label"><input name="permissions" type="checkbox" value={k}/>{k}</label>)}</div>
        </fieldset>:<><Field label="Share in percent (optional)" type="number" step="0.01" min="0.01" max="99.99" name="share"/>
        <p>Declared shares must leave a remainder for the primary owner.</p></>}
       <Field label="Authority expires (local time)" name="expiry" type="datetime-local" required={role==="AUTHORIZED_REPRESENTATIVE"}/>
       <AgreementFile key={role+revision} ownership={{propertyId:site!.id}} workspaceId={workspaceId} kind={rep?"POWER_OF_ATTORNEY":"DEED_OF_ASSIGNMENT"} label="Supporting authority document (optional)" onFile={id=>{setSelected(true);file(id);}}/>
       {selected&&<Button variant="ghost" onClick={()=>{setSelected(false);file(undefined);bump(revision+1);}}>Remove supporting document</Button>}
      </>}
      {member&&<><h3>{member.display_name}</h3>{grant(member)}<p>Removal withdraws pending consents and may trigger re-verification. It does not transfer the property.</p></>}
      {invitation&&<><h3>{invitation.property_title}</h3><p>{invitation.property_id}</p>{grant(invitation)}
       <p>Review the exact property and share with the sender. Contact the owner if these terms are unclear.</p></>}
      {task==="ask"&&<>
       <label className="field">Proposed action<select name="purpose" required defaultValue=""><option disabled value="">Choose action</option>{choices(purposes)}</select></label>
       <label className="field">Record type<select value={target} onChange={e=>setTarget(e.target.value)}>{choices(types)}</select></label>
       {target!=="property"&&<Field name="target" label="Exact record reference" required/>}
       <p>Confirm the record belongs to this property. This asks the other principals for consent without carrying out the action.</p>
      </>}
      {decision&&<>{consent(decision)}<p>Check the referenced terms independently. Your decision cannot be changed after submission.</p>
       <Field label="Decision note" name="reason" maxLength={1000}/></>}
      <label className="check-label"><input required type="checkbox"/>I have checked the property, terms and authority</label>
      <div className="cluster"><Button type="submit" disabled={locked||step||selected&&!media}>Confirm {labels[task].toLowerCase()}</Button>
       <Button variant="ghost" onClick={()=>change()}>Go back without changes</Button></div>
     </fieldset>
    </form>
    {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
      work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the details before submitting again.");}
      catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
    }}/>}
  </section>}
  {!step&&<Problem value={error}/>} {note&&<p role="status">{note}</p>}
 </section>;
}
