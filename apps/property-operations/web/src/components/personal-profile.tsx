"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {v7} from "uuid";
import {UserRound,ContactRound} from "lucide-react";
import {call} from "@/lib/browser-api";
import type {OwnerEligibility,OwnerProfile,OwnerContact} from "@/lib/owner-profile";
import {words} from "./dashboard";
import {Button,Field,Problem} from "./ui";

const needs=["SCREEN_READER","LARGE_TEXT","HIGH_CONTRAST","CAPTIONS","ASSISTED_USE","SIMPLE_LANGUAGE"] as const;
const channels={EMAIL:"Email",SMS:"Text message",PUSH:"Push notification",IN_APP:"In the app"};
const kinds={EMAIL:"Additional email",PHONE:"Additional phone",EMERGENCY:"Emergency contact",TRUSTED:"Trusted contact"};
function requirement(code:string){
 if(code==="IDENTITY_VERIFIED")return "Complete identity verification";
 if(code==="ACCOUNT_ACTIVE")return "Activate your owner account";
 return words(code);
}
function Eligibility({status:s}:{status:OwnerEligibility}){
 return <div className="stack">
  <h3>Personal account checks</h3>
  <div className="tender-grid"><p>Account · {words(s.status)}</p><p>Identity · {words(s.identity_verification_status)}</p></div>
  {s.closure_effective_at&&<p role="alert">Account closure takes effect {new Date(s.closure_effective_at).toLocaleString()}.</p>}
  {s.identity_verification_expires_at&&<p>Identity expiry · {new Date(s.identity_verification_expires_at).toLocaleString()}</p>}
  <p>Each transaction has additional checks for the property and your authority to act.</p>
  {s.gates.map(g=><div key={g.action} className="split customer-row">
   <strong>{g.action==="LISTING_PUBLISH"?"Publish a listing":words(g.action)}</strong>
   <span>{g.allowed?"Account checks met":g.missing.map(requirement).join(" · ")}</span></div>)}
  <p className="caption muted">Activation · {words(s.activation_rule)} · Policy {s.policy_version}</p>
 </div>;
}
export function PersonalProfile(){
 const [status,check]=useState<OwnerEligibility>(),[revision,refresh]=useState(0);
 const [profile,show]=useState<OwnerProfile>(),[contacts,list]=useState<OwnerContact[]>(),[adding,compose]=useState(false),[remove,choose]=useState<OwnerContact>();
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 useEffect(()=>()=>pending.current?.abort(),[]);
 function close(){check(undefined);show(undefined);list(undefined);compose(false);choose(undefined);fail(undefined);tell("");}
 async function run(action:string,body?:object){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const key=JSON.stringify([action,body]);
  if(body&&key!==intent.current.key)intent.current={key,id:v7()};
  work(true);fail(undefined);tell("");
  try{
   const data=await call<OwnerEligibility|OwnerProfile|OwnerContact|OwnerContact[]|{removed:boolean;id:string}>(action,body?{...body,intent:intent.current.id}:{},ctrl.signal);
   if(ctrl.signal.aborted)return;
   if(body)intent.current={key:"",id:""};
   if(Array.isArray(data))list(data);
   else if("gates" in data)check(data);
   else if("account_id" in data){refresh(n=>n+1);show(data);if(body)tell("Personal property profile saved.");}
   else if("removed" in data){choose(undefined);list(rows=>rows?.filter(r=>r.id!==data.id));tell("Contact removed.");}
   else{compose(false);list(rows=>[data,...(rows??[]).filter(r=>r.id!==data.id)]);tell("Contact added.");}
  }catch(e){if(!ctrl.signal.aborted)fail(e);}
  finally{pending.current=null;work(false);}
 }
 function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  const data=new FormData(e.currentTarget),v=(k:string)=>String(data.get(k)??"").trim()||null;
  if(profile){
   const languages=(v("languages")??"").split(",").map(s=>s.trim()).filter(Boolean);
   if(languages.length>10||languages.some(s=>!/^([a-z]{2})(-[A-Z]{2})?$/.test(s)))return tell("Enter up to ten language codes such as en-NG, ha, ig or yo.");
   try{new Intl.DateTimeFormat("en",{timeZone:v("timezone")??""});}catch{return tell("Use a time zone such as Africa/Lagos.");}
   return run("owner-profile-save",{ownerId:profile.account_id,version:profile.version,input:{
    preferred_name:v("name"),bio:v("bio"),avatar_media_id:v("avatar"),public_profile:data.has("visible"),
    timezone:v("timezone"),languages,accessibility_needs:data.getAll("needs"),preferred_channel:v("channel"),marketing_opt_in:data.has("marketing")}});
  }
  if(remove)return run("owner-contact-remove",{reference:remove.id});
  const email=v("email"),phone=v("phone"),kind=v("kind");
  if(!email&&!phone||kind==="EMAIL"&&!email||kind==="PHONE"&&!phone)return tell("Provide the email or international phone number for this contact type.");
  return run("owner-contact-add",{input:{contact_type:kind,label:v("label"),name:v("person"),relationship:v("relationship"),email,phone}});
 }
 return <section className="panel stack customer">
  <div className="split"><div><p className="caption muted">Personal workspace</p><h2>Owner profile</h2></div>
  {(profile||contacts||status)&&<Button disabled={busy} variant="ghost" onClick={close}>Close personal details</Button>}</div>
  {!profile&&!contacts&&!status&&<>
   <p>Manage your property profile and private contact list. Your sign-in details stay separate.</p>
   <div className="cluster">
   <Button variant="secondary" disabled={busy} onClick={()=>run("owner-profile")}><UserRound size={18} aria-hidden/>Edit owner profile</Button>
   <Button variant="secondary" disabled={busy} onClick={()=>run("owner-contacts")}><ContactRound size={18} aria-hidden/>Private contacts</Button>
   <Button variant="secondary" disabled={busy} onClick={()=>run("owner-eligibility")}>Check account eligibility</Button></div>
  </>}
  {status&&<><Eligibility status={status}/><Button disabled={busy} variant="secondary" onClick={()=>{check(undefined);run("owner-eligibility");}}>Refresh account checks</Button></>}
  {profile&&<form key={revision} className="stack" onSubmit={save}>
    <p>{profile.display_name} · {profile.version?"Revision "+profile.version:"First setup"}</p>
    <div className="tender-grid">
     <Field name="name" label="Preferred name" maxLength={120} defaultValue={profile.preferred_name??""}/>
     <Field name="languages" label="Language codes" placeholder="en-NG, ha, ig, yo" defaultValue={profile.languages.join(", ")}/>
     <Field name="timezone" label="Owner time zone" required maxLength={64} defaultValue={profile.timezone}/>
     <label className="field">Preferred communication<select name="channel" defaultValue={profile.preferred_channel}>
      {Object.entries(channels).map(([v,label])=><option key={v} value={v}>{label}</option>)}</select></label>
    </div>
    <label className="field">About you<textarea name="bio" rows={3} maxLength={2000} defaultValue={profile.bio??""}/></label>
    <Field name="avatar" label="Profile photo reference (optional)" defaultValue={profile.avatar_media_id??""} placeholder="Your approved image reference"/>
    <fieldset className="stack tender-line"><legend>Accessibility preferences</legend>
     <p>These preferences stay with your profile. This device has separate display settings.</p>
     <div className="tender-grid">{needs.map(k=><label key={k} className="check-label"><input name="needs" type="checkbox" value={k} defaultChecked={profile.accessibility_needs.includes(k)}/>{words(k)}</label>)}</div>
    </fieldset>
    <label className="check-label"><input name="visible" type="checkbox" defaultChecked={profile.public_profile}/>Make my owner profile public</label>
    <label className="check-label"><input name="marketing" type="checkbox" defaultChecked={profile.marketing_opt_in}/>Receive marketing updates</label>
    <div className="cluster"><Button disabled={busy} type="submit">Save owner profile</Button>
    <Button disabled={busy} variant="secondary" onClick={()=>run("owner-profile")}>Reload saved profile</Button></div>
  </form>}
  {contacts&&<>
   <h3>Private contacts</h3>
   <p>These contacts are for reference only. They cannot sign in, recover your account or act on your behalf.</p>
   {adding?<form className="stack" onSubmit={save}>
    <label className="field">Contact type<select name="kind" defaultValue="EMERGENCY">{Object.entries(kinds).map(([value,label])=><option value={value} key={value}>{label}</option>)}</select></label>
    <div className="tender-grid">
    <Field name="person" label="Contact name" maxLength={120}/><Field name="relationship" label="Relationship" maxLength={60}/>
    <Field name="label" label="Contact label" maxLength={60}/><Field name="email" label="Contact email" type="email" autoComplete="off"/>
    <Field name="phone" label="Contact phone" type="tel" placeholder="+234…" autoComplete="off" pattern="[+][1-9][0-9]{6,14}"/></div>
    <div className="cluster"><Button disabled={busy} type="submit">Save private contact</Button>
    <Button variant="ghost" disabled={busy} onClick={()=>{compose(false);tell("");fail(undefined);}}>Cancel contact</Button></div>
   </form>:remove?<form className="stack" onSubmit={save}>
    <p>Remove {remove.name||remove.label||remove.email||remove.phone} from your private contacts?</p>
    <div className="cluster"><Button type="submit" disabled={busy}>Confirm contact removal</Button>
    <Button disabled={busy} variant="secondary" onClick={()=>choose(undefined)}>Keep contact</Button></div></form>:<>
    {!contacts.length&&<p>No additional contacts saved.</p>}
    {contacts.map(c=><div key={c.id} className="split customer-row"><div>
     <h3>{c.name||c.label||kinds[c.contact_type]}</h3><p>{[kinds[c.contact_type],c.relationship,c.label].filter(Boolean).join(" · ")}</p>
     <p>{[c.email,c.phone].filter(Boolean).join(" · ")}</p>
     <p className="caption muted">{c.verified?"Contact confirmed":"Unconfirmed contact"}</p></div>
     <Button variant="secondary" disabled={busy} onClick={()=>{choose(c);tell("");fail(undefined);}}>Remove contact</Button></div>)}
    <div className="cluster"><Button disabled={busy} onClick={()=>{compose(true);tell("");fail(undefined);}}>Add private contact</Button>
     <Button variant="secondary" disabled={busy} onClick={()=>run("owner-contacts")}>Reload contacts</Button></div>
   </>}
  </>}
  {busy&&<p role="status">Checking personal details…</p>}<Problem value={error}/>{note&&<p role="status">{note}</p>}
 </section>;
}
