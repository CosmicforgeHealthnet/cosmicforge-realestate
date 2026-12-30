"use client";

import type {Challenge} from "@/lib/contracts";
import {useEffect,useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {call,ApiProblem} from "@/lib/browser-api";
import type {AccountSession,SecurityEvents,SignInDevice,Factors} from "@/lib/account-security";
import {Button,CodeForm,Problem} from "./ui";
import {words} from "./dashboard";

const sections={sessions:"Active sessions",devices:"Sign-in devices",events:"Security activity",methods:"Sign-in methods"};
type Section=keyof typeof sections;
type Decision={action:string;payload:object;title:string;effect:string;result:string};
const time=(date:string)=>new Date(date).toLocaleString("en-NG");
function useSecurity<T>(accountId:string,current:Section|undefined,scope:Section,cursor?:string){
  return useQuery({queryKey:["security",accountId,scope,cursor],enabled:current===scope,gcTime:0,
    queryFn:({signal})=>call<T>("security-"+scope,{cursor},signal)});
}

export function AccountSecurity({accountId}:{accountId:string}){
 const [section,choose]=useState<Section>();
 const [cursor,page]=useState<string>();
 const [pending,select]=useState<Decision>();
 const [notice,report]=useState("");
 const [problem,fail]=useState<unknown>();
 const [busy,working]=useState(false);
 const [proof,verify]=useState(false);
 const lock=useRef(false);
 const sessions=useSecurity<AccountSession[]>(accountId,section,"sessions");
 const devices=useSecurity<SignInDevice[]>(accountId,section,"devices");
 const events=useSecurity<SecurityEvents>(accountId,section,"events",cursor);
 const methods=useSecurity<Factors>(accountId,section,"methods");
 const current=section?{sessions,devices,events,methods}[section]:undefined;
 function open(next?:Section){
   select(undefined);fail(undefined);report("");verify(false);page(undefined);choose(next);
 }
 function review(decision:Decision){
   report("");fail(undefined);select(decision);
 }
 async function confirm(credentials?:{method:string;code:string;challenge_id?:string}){
   if(lock.current||!pending)return;
   lock.current=true;working(true);fail(undefined);report("");
   try{
     if(credentials){
       await call("step-up",credentials);
       verify(false);
       report("Security check confirmed. Review the action before continuing.");
     }else{
       await call(pending.action,pending.payload);
       report(pending.result);
       select(undefined);
       await current?.refetch();
     }
   }catch(error){
     fail(error);
     if(error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED")verify(true);
     if(!credentials&&!(error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED")){
       select(undefined);
       await current?.refetch();
     }
   }finally{lock.current=false;working(false);}
 }
 return <section className="panel stack" aria-label="Account security">
   <h2>Account security</h2>
   <p className="muted">Review your personal sign-ins. Trusting a device keeps your second factor in place.</p>
   <div className="cluster">{(Object.keys(sections) as Section[]).map(key=>
     <Button key={key} variant={section===key?"primary":"secondary"} aria-pressed={section===key}
       disabled={busy} onClick={()=>open(key===section?undefined:key)}>{sections[key]}</Button>)}</div>
   {section&&current&&<>
     <Problem value={problem??current.error}/>
     {notice&&<p role="status">{notice}</p>}
     {current.isFetching&&<p role="status">Checking your account…</p>}
     {pending?<div className="proposal-brief stack">
       <strong>{pending.title}</strong><p>{pending.effect}</p>
       {proof?<ContactStepUp busy={busy} onConfirm={(method,code,challenge_id)=>void confirm({method,code,challenge_id})}/>:
         <Button disabled={busy} onClick={()=>void confirm()}>Confirm change</Button>}
       <Button variant="ghost" disabled={busy} onClick={()=>open(section)}>Cancel change</Button>
     </div>:!current.isError&&<>
       {section==="sessions"&&sessions.data&&<>
         {sessions.data.length===0&&<p>No active sessions returned.</p>}
         {sessions.data.map(row=>{
           const label=(row.device_name||row.device_platform||"Session")+" · "+row.session_id.slice(-6);
           return <div key={row.session_id} className="split">
             <div><strong>{label}{row.current?" · This session":""}</strong>
               <p>{words(row.auth_method)}{row.mfa_method&&" · "+words(row.mfa_method)}</p>
               <p>Last refreshed {time(row.last_refreshed_at)}</p><p>Expires {time(row.expires_at)}</p>
             </div>
             {!row.current&&<Button variant="secondary" disabled={busy||current.isFetching} onClick={()=>review({
               action:"security-end-session",payload:{sessionId:row.session_id,refreshed:row.last_refreshed_at},
               title:"End "+label+"?",effect:"The selected session will lose access. Your current session stays open.",result:"Session ended."})}>End session</Button>}
           </div>;
         })}
         {sessions.data.length===100&&<p>Showing up to 100 active sessions.</p>}
       </>}
       {section==="devices"&&devices.data&&<>
         {!devices.data.length&&<p>No known sign-in devices.</p>}
         {devices.data.map(row=>{
           const label=(row.name||row.platform)+" · "+row.device_id.slice(-6);
           const payload={deviceId:row.device_id,lastSeen:row.last_seen_at,trusted:row.trusted};
           return <div className="stack" key={row.device_id}>
             <div><strong>{label}{row.current?" · Current device":""}</strong>
               <p>{row.trusted?"Trusted":"Untrusted"} · Last seen {time(row.last_seen_at)}</p></div>
             <div className="cluster">
               {!row.trusted&&<Button disabled={busy||current.isFetching} variant="secondary" onClick={()=>review({payload,
                 action:"security-trust",title:"Trust "+label+"?",effect:"Only trust a device you control. Verification still applies.",result:"Device marked trusted."})}>Trust device</Button>}
               {!row.current&&<Button disabled={busy||current.isFetching} variant="secondary" onClick={()=>review({payload,
                 action:"security-remove",title:"Remove "+label+"?",effect:"All sessions on this device will be signed out.",result:"Device access revoked."})}>Remove device</Button>}
             </div>
           </div>;
         })}
         {devices.data.length===100&&<p>Showing up to 100 known devices.</p>}
       </>}
       {section==="events"&&events.data&&<>
         {!events.data.items.length&&<p>No security activity on this page.</p>}
         <ul className="section-list">{events.data.items.map(row=><li key={row.event_id} className="split">
           <strong>{words(row.event_type)}</strong><time dateTime={row.occurred_at}>{time(row.occurred_at)}</time>
         </li>)}</ul>
         {cursor&&<Button variant="ghost" onClick={()=>page(undefined)}>Latest activity</Button>}
         {events.data.cursor&&<Button variant="secondary" onClick={()=>page(events.data.cursor!)}>Older activity</Button>}
       </>}
       {section==="methods"&&methods.data&&<>
         <strong>Authenticator app · {methods.data.totp_enabled?"Enabled":"Off"}</strong>
         <p>Unused recovery codes · {methods.data.recovery_codes_remaining}</p>
         <p>Alternative methods · {methods.data.fallback_methods.map(words).join(", ")||"None available"}</p>
       </>}
     </>}
     {!pending&&<Button variant="ghost" disabled={busy||current.isFetching} onClick={()=>{fail(undefined);report("");void current.refetch();}}>Refresh security details</Button>}
   </>}
 </section>;
}

export function ContactStepUp({busy,onConfirm,action}:{action?:string;busy:boolean;onConfirm:(method:string,code:string,challenge_id?:string)=>void}){
 const [method,choose]=useState("TOTP");
 const [ticket,accept]=useState<Challenge>();
 const [sending,working]=useState(false);
 const [error,fail]=useState<unknown>();
 const [now,tick]=useState(()=>Date.now());
 const pending=useRef<AbortController|null>(null);
 useEffect(()=>()=>pending.current?.abort(),[]);
 useEffect(()=>{
   if(!ticket)return;
   const timer=setInterval(()=>tick(Date.now()),1000);
   return()=>clearInterval(timer);
 },[ticket]);
 const remote=method==="EMAIL"||method==="SMS";
 const expired=ticket&&Date.parse(ticket.expires_at)<=now;
 async function send(){
  if(pending.current||busy)return;
  const controller=new AbortController();pending.current=controller;
  accept(undefined);fail(undefined);working(true);
  try{
   const result=await call<Challenge>("step-up-challenge",{method},controller.signal);
   if(!controller.signal.aborted){tick(Date.now());accept(result);}
  }catch(e){if(!controller.signal.aborted)fail(e);}
  finally{pending.current=null;if(!controller.signal.aborted)working(false);}
 }
 return <div className="stack">
  <label className="field">Security method
   <select disabled={busy||sending} value={method} onChange={event=>{choose(event.target.value);accept(undefined);fail(undefined);}}>
    <option value="TOTP">Authenticator app</option><option value="RECOVERY_CODE">Recovery code</option>
    <option value="EMAIL">Verified email</option><option value="SMS">Verified phone</option>
   </select>
  </label>
  {remote&&<>
    <p className="muted">Your sign-in method and account policy determine whether you can receive a code here.</p>
    <Button variant="secondary" disabled={busy||sending} onClick={send}>{sending?"Requesting…":ticket?"Send another security code":"Send security code"}</Button>
    <Problem value={error}/>
    {ticket&&<p role="status">{expired?"Code expired. Request another.":"Enter the code for "+(ticket.destination_hint||method)+" before "+time(ticket.expires_at)+"."}</p>}
  </>}
  {(!remote||ticket&&!expired)&&<CodeForm action={action} key={ticket?.challenge_id??method} busy={busy||sending} recovery={method==="RECOVERY_CODE"}
    submit={code=>onConfirm(method,code,ticket?.challenge_id)}/>}
 </div>;
}
