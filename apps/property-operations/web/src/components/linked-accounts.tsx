"use client";

import {useRef,useState} from "react";
import {useQuery} from "@tanstack/react-query";
import {call} from "@/lib/browser-api";
import type {Challenge} from "@/lib/contracts";
import {available,products,scopes,lists,linkCommands,decisions,type Identity,type RecordRow,type Decision,type Proposal,type Association} from "@/lib/linked-contracts";
import {Button,CodeForm,Field,Problem} from "./ui";
import {words} from "./dashboard";

const titles={connected:"Linked accounts",requests:"Requests",history:"Consent history",notices:"Notices",new:"Request a link"};
const date=(v:string)=>new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});

export function LinkedAccounts({accountId}:{accountId:string}){
 const [open,setOpen]=useState(false);
 const [tab,setTab]=useState<keyof typeof titles>("connected");
 const [pages,setPages]=useState<string[]>([]);
 const [ended,setEnded]=useState(false);
 const [busy,setBusy]=useState(false);
 const [issue,setIssue]=useState<unknown>();
 const [note,setNote]=useState("");
 const before=pages.at(-1);
 const id=useQuery({queryKey:["ownesto-id",accountId],enabled:open,
   queryFn:({signal})=>call<Identity>("links-identity",{},signal)});
 const rows=useQuery({queryKey:["links",accountId,tab,before,ended],enabled:open&&tab in lists&&!!id.data?.can_link,
   queryFn:({signal})=>call<{items:RecordRow[];before:string|null}>("links-"+tab,{before,ended},signal)});
 const intent=useRef<{input:string;value:string}|undefined>(undefined);
 function go(next:keyof typeof titles){
   setTab(next);setPages([]);setNote("");setIssue(undefined);
 }
 async function run(task:()=>Promise<void>){
   if(busy)return;
   setBusy(true);setIssue(undefined);setNote("");
   try{await task();}catch(e){setIssue(e);}finally{setBusy(false);}
 }
 function command(name:string,fields:object){
   return run(async()=>{
     const input=JSON.stringify([name,fields]);
     if(intent.current?.input!==input)intent.current={input,value:crypto.randomUUID()};
     const result=await call<Association|Proposal>("links-"+name,{...fields,intent:intent.current.value});
     intent.current=undefined;
     if(name==="ask"){
       go("requests");
       setNote("Request recorded. The other account has ten minutes to decide. Its existence stays private.");
     }else{
       setNote("Recorded · "+words(result.state));
       await rows.refetch();
     }
   });
 }
 return <section className="panel stack">
   <div className="split"><div><h2>Ownesto ID</h2><p>Manage consent across your Ownesto accounts.</p></div>
     <Button variant="secondary" disabled={busy} aria-expanded={open} onClick={()=>{setOpen(!open);go("connected");}}>{open?"Close linked accounts":"Manage linked accounts"}</Button>
   </div>
   {open&&<>
     <Problem value={issue??id.error??(tab==="new"?undefined:rows.error)}/>
     {note&&<p role="status">{note}</p>}
     {id.isFetching&&<p role="status">Checking your ID…</p>}
     {id.data&&<><strong>{id.data.status==="PENDING"?"Your ID is pending":id.data.ownesto_id}</strong>
       <p>Your public ID cannot sign you in. Linking shares only the approved information. Each app keeps its own sign-in.</p>
       {!id.data.can_link&&<p>Linking is currently unavailable.</p>}</>}
     <div><Button variant="ghost" disabled={busy} onClick={()=>{void id.refetch();if(tab!=="new"&&id.data?.can_link)void rows.refetch();}}>Refresh account links</Button></div>
     {id.data?.can_link&&!id.isError&&<>
       <details><summary>Confirm recent sign-in</summary>
         <form className="stack" onSubmit={e=>{
           e.preventDefault();
           const fields=new FormData(e.currentTarget);e.currentTarget.reset();
           void run(async()=>{await call("step-up",{method:fields.get("method"),code:fields.get("code")});setNote("Security check confirmed. Review your action and try again.");});
         }}>
           <label className="field">Method<select name="method"><option value="TOTP">Authenticator</option><option value="RECOVERY_CODE">Recovery code</option></select></label>
           <Field name="code" label="Security code" autoComplete="one-time-code" required/>
           <Button type="submit" disabled={busy}>Confirm security code</Button>
         </form>
       </details>
       <div className="cluster">{(Object.keys(titles) as (keyof typeof titles)[]).map(t=>
         <Button key={t} variant={t===tab?"primary":"secondary"} disabled={busy} aria-pressed={t===tab} onClick={()=>go(t)}>{titles[t]}</Button>)}</div>
       {tab==="new"?<Ask busy={busy} run={run} command={command}/>:<>
         {tab==="connected"&&<label><input type="checkbox" checked={ended} disabled={busy} onChange={e=>{setEnded(e.target.checked);setPages([]);}}/> Include ended links</label>}
         {rows.isFetching&&<p role="status">Updating…</p>}
         {rows.data?.items.length===0&&<p>No records here.</p>}
         {rows.data?.items.map(r=><ConsentRecord key={r.id+("version" in r?r.version:"")} item={r}
           busy={busy||rows.isFetching||rows.isError} command={command}/>)}
         <div className="cluster">
           {!!pages.length&&<Button disabled={busy} variant="secondary" onClick={()=>setPages(p=>p.slice(0,-1))}>Previous</Button>}
           {rows.data?.before&&<Button disabled={busy} variant="secondary" onClick={()=>setPages(p=>[...p,rows.data.before!])}>Next</Button>}
         </div>
       </>}
     </>}
   </>}
 </section>;
}

type Command=(name:string,fields:object)=>Promise<void>;
function ConsentRecord({item:r,busy,command}:{item:RecordRow;busy:boolean;command:Command}){
 const [pending,setPending]=useState<Decision>();
 const [reason,setReason]=useState("");
 return <article className="stack">
   <hr className="separator"/>
   <h3>{products[r.product]} {r.ownesto_id&&<code>{r.ownesto_id}</code>}</h3>
   {"scopes" in r&&r.scopes&&<p>{r.scopes.map(s=>scopes[s]).join(" · ")}</p>}
   {"reason" in r&&r.reason&&<p>{r.reason}</p>}
   {"action" in r?<><p>{words(r.action)} · {date(r.occurred_at)}</p><p>{"message" in r?r.message:words(r.by)}</p></>:<>
     <p>{r.masked_name} · {words(r.state)}</p>
     {"direction" in r?<><p>{words(r.direction)} · {r.purpose}</p><p>{date(r.created_at)} · Expires {date(r.expires_at)}</p></>:
       <p>Sharing {words(r.sharing)} · Approved {date(r.approved_at)}</p>}
     {pending&&decisions(r).includes(pending)?<fieldset className="stack" disabled={busy}>
       <legend>{linkCommands[pending]}</legend>
       <p>{({approve:"Both accounts may share exactly the information listed above.",restore:"Resume sharing with this account.",
         reject:"This request will be declined.",cancel:"This request will be withdrawn.",report:"Decline and report the request. This account cannot ask again.",
         revoke:"End this link and stop sharing immediately.",flag:"Suspend this link and request a review."})[pending]}</p>
       {pending==="flag"&&<label className="field">Reason (optional)<select value={reason} onChange={e=>setReason(e.target.value)}>
         <option value="">Report without a reason</option>
         {["NOT_ME","ACCOUNT_COMPROMISED","FRAUD","UNWANTED"].map(r=><option key={r} value={r}>{words(r)}</option>)}
       </select></label>}
       <div className="cluster"><Button onClick={()=>command(pending,{recordId:r.id,version:r.version,
         consent_hash:pending==="approve"&&"consent_hash" in r?r.consent_hash:undefined,reason:reason.trim()||undefined})}>Confirm decision</Button>
         <Button variant="ghost" onClick={()=>{setPending(undefined);setReason("");}}>Go back</Button></div>
     </fieldset>:<div className="cluster">{decisions(r).map(d=><Button variant="secondary" disabled={busy} key={d} onClick={()=>setPending(d)}>{linkCommands[d]}</Button>)}</div>}
   </>}
 </article>;
}

function Ask({busy,command,run}:{busy:boolean;command:Command;run:(task:()=>Promise<void>)=>Promise<void>}){
 const [app,setApp]=useState<keyof typeof products>("marketplace");
 const [via,setVia]=useState("ownesto_id");
 const [value,setValue]=useState("");
 const [proof,setProof]=useState("");
 const [code,setCode]=useState<Challenge>();
 const [chosen,setChosen]=useState<string[]>([]);
 const contact={[via]:value.trim()};
 function reset(){setCode(undefined);setProof("");}
 return <fieldset className="stack" disabled={busy}>
   <p>Request access only between accounts you control. Choose what they may share. Nothing is shared until the other account approves.</p>
   <div className="cluster">
     <label className="field">Other application<select value={app} onChange={e=>{setApp(e.target.value as keyof typeof products);setChosen([]);reset();}}>
       {Object.entries(products).map(([v,k])=><option key={v} value={v}>{k}</option>)}
     </select></label>
     <label className="field">Find by<select value={via} onChange={e=>{setVia(e.target.value);reset();setValue("");}}>
       <option value="ownesto_id">Ownesto ID</option><option value="email">Email</option><option value="phone">Phone</option>
     </select></label>
   </div>
   <Field value={value} onChange={e=>{setValue(e.target.value);reset();}} label={via==="ownesto_id"?"Other account ID":via==="phone"?"Phone with country code":"Contact email"}
     type={via==="phone"?"tel":via==="email"?"email":"text"} maxLength={via==="email"?254:via==="phone"?20:10}/>
   {via!=="ownesto_id"&&!proof&&<>
     <div><Button variant="secondary" disabled={!value.trim()} onClick={()=>run(async()=>{
       setCode(await call<Challenge>("links-send-code",contact));
     })}>{code?"Resend contact code":"Send contact code"}</Button></div>
     {code&&<CodeForm key={code.challenge_id} busy={busy} submit={otp=>run(async()=>{
       const result=await call<{contact_challenge_id:string}>("links-verify-code",{challenge_id:code.challenge_id,code:otp});
       setProof(result.contact_challenge_id);
     })}/>}
   </>}
   {proof&&<p role="status">Contact confirmed for this request.</p>}
   <form className="stack" onSubmit={e=>{
     e.preventDefault();
     const purpose=new FormData(e.currentTarget).get("purpose");
     void command("ask",{target_product:app,recipient:{...contact,contact_challenge_id:proof||undefined},scopes:chosen,purpose});
   }}>
     <Field name="purpose" label="Why link these accounts?" required minLength={3} maxLength={200}/>
     <fieldset className="stack"><legend>Information to share</legend>
     {available(app).map(s=><label key={s}><input type="checkbox" checked={chosen.includes(s)}
        onChange={e=>setChosen(e.target.checked?[...chosen,s]:chosen.filter(k=>k!==s))}/> {scopes[s]}</label>)}
     </fieldset>
     <div><Button type="submit" disabled={!chosen.length||!value.trim()||via!=="ownesto_id"&&!proof}>Send link request</Button></div>
   </form>
 </fieldset>;
}
