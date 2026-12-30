"use client";
import {useEffect,useRef,useState,type FormEvent} from "react";
import {useQuery} from "@tanstack/react-query";
import {v7} from "uuid";
import {call,ApiProblem} from "@/lib/browser-api";
import type {Authority} from "@/lib/governance";
import type {CompanyPolicy,PolicyPage} from "@/lib/policy-data";
import {policyActions} from "@/lib/approval-actions";
import {Button,Field,Problem} from "./ui";
import {ContactStepUp} from "./account-security";
import {words} from "./dashboard";

const scopes=["COMPANY","REGION","BRANCH","DEPARTMENT","TEAM","PORTFOLIO","PROPERTY","DEVELOPMENT","UNIT","FACILITY","DEVELOPMENT_PHASE","PARCEL","BUILDING","BLOCK","FLOOR","ROOM_TYPE","ROOM","COMMON_AREA","ASSET"];
const date=(v:string)=>new Date(v).toLocaleString("en-NG",{dateStyle:"medium",timeStyle:"short"});
function threshold(code:string,n:number){
 const places=new Intl.NumberFormat("en-NG",{style:"currency",currency:code}).resolvedOptions().maximumFractionDigits??2;
 const digits=String(n).padStart(places+1,"0"),split=digits.length-places;
 return code+" "+Number(digits.slice(0,split)).toLocaleString("en-NG")+(places?"."+digits.slice(split):"");
}
const stamp=(v?:string)=>v?new Date(Date.parse(v)-new Date(v).getTimezoneOffset()*60000).toISOString().slice(0,16):"";
const actionNames=Object.keys(policyActions);
type Policy=CompanyPolicy["policy"];

function PolicyEditor({previous,org,submit,disabled}:{previous?:Policy;org:string;submit:(v:object)=>void;disabled:boolean}){
 const [action,choose]=useState(previous?.action??"COMMERCIAL_EXPENSE_APPROVAL");
 const [scope,setScope]=useState(previous?.scope.kind??"COMPANY");
 const [levels,set]=useState(previous?.levels.map((_,i)=>i)??[0]);
 const [note,tell]=useState("");
 const required=policyActions[action];
 function save(e:FormEvent<HTMLFormElement>){
  e.preventDefault();
  const data=new FormData(e.currentTarget),v=(k:string)=>String(data.get(k)??"").trim();
  const effective=v("start")?new Date(v("start")).toISOString():undefined;
  const expires=v("end")?new Date(v("end")).toISOString():undefined;
  const steps=levels.map(n=>({capability:v("cap"+n),count:Number(v("count"+n)),require_mfa:true}));
  if(required&&!steps.some(l=>l.capability===required))return tell("Include an independent "+required+" level for this action.");
  if(expires&&Date.parse(expires)<=(effective?Date.parse(effective):Date.now()))return tell("Choose an expiry after the effective date.");
  if(!!v("limit")!==!!v("currency")||!Number.isSafeInteger(Number(v("limit"))))return tell("Enter a currency and whole minor units together, or leave both blank.");
  tell("");
  submit({reference:previous?.id,version:previous?.version,input:{scope_kind:scope,scope_id:previous?.scope.id??(scope==="COMPANY"?org:v("target")),
    action,risk:v("risk"),levels:steps,channel:v("channel")||undefined,threshold_minor:v("limit")?Number(v("limit")):undefined,
    currency:v("currency")||undefined,actor_role_key:v("role")||undefined,effective_at:effective,expires_at:expires}});
 }
 return <form className="stack" onSubmit={save} onChange={e=>{
   const f=e.currentTarget.elements.namedItem("confirm") as HTMLInputElement|null;
   if(f&&e.nativeEvent.target!==f)f.checked=false;
 }}>
  <h3>{previous?"Create revision "+(previous.version+1):"New approval policy"}</h3>
  <p>Every level requires recent MFA. Requesters cannot approve their own requests. Each level needs different approvers.</p>
  <div className="tender-grid">
   <label className="field">Governed action<select disabled={!!previous} value={action} onChange={e=>choose(e.target.value)}>
    {actionNames.map(a=><option key={a} value={a}>{words(a.replace(/^COMMERCIAL_/,""))}</option>)}</select></label>
   <label className="field">Risk<select name="risk" defaultValue={previous?.risk??"HIGH"}><option value="HIGH">High</option><option value="CRITICAL">Critical</option></select></label>
   <label className="field">Applies to<select disabled={!!previous} value={scope} onChange={e=>setScope(e.target.value)}>
    {scopes.map(s=><option value={s} key={s}>{words(s)}</option>)}</select></label>
   {scope!=="COMPANY"&&<Field name="target" label="Company record reference" defaultValue={previous?.scope.id} readOnly={!!previous} required/>}
   <Field name="channel" label="Channel (optional)" maxLength={64} defaultValue={previous?.channel}/>
   <Field name="role" label="Requester role key (optional)" defaultValue={previous?.actor_role_key}/>
   <Field name="limit" label="Threshold in minor units" pattern="[0-9]{1,16}" inputMode="numeric" defaultValue={previous?.threshold_minor}/>
   <Field name="currency" label="Currency code" pattern="[A-Z]{3}" placeholder="NGN" defaultValue={previous?.currency}/>
   <Field name="start" type="datetime-local" label="Effective from (now if blank)"/>
   <Field name="end" type="datetime-local" label="Expires (optional)" defaultValue={stamp(previous?.expires_at)}/>
  </div>
  {required&&<p>Required approval · {required}</p>}
  {levels.map((n,i)=><fieldset className="tender-line stack" key={n}><legend>Approval level {i+1}</legend>
   <div className="tender-grid">
    <Field name={"cap"+n} key={previous?"revision":action} label="Approver permission" defaultValue={previous?.levels[n]?.capability??(n===0?required:"")} pattern="[a-z][a-z0-9_]*:[a-z0-9_]+" required/>
    <Field name={"count"+n} label="Approvers required" type="number" min={1} max={20} defaultValue={previous?.levels[n]?.count??1} required/>
   </div>
   {levels.length>1&&<Button variant="ghost" onClick={()=>set(levels.filter(l=>l!==n))}>Remove level {i+1}</Button>}
  </fieldset>)}
  {levels.length<10&&<Button variant="secondary" onClick={()=>set([...levels,Math.max(...levels)+1])}>Add approval level</Button>}
  {note&&<p role="alert">{note}</p>}
  <label className="check"><input type="checkbox" name="confirm" required/>I reviewed the scope and requirements. Saving activates this version and retires earlier versions immediately.</label>
  <Button disabled={disabled} type="submit">{previous?"Activate new revision":"Save and activate policy"}</Button>
 </form>;
}

export function Policies({workspaceId,m,back}:{workspaceId:string;m:Authority;back:()=>void}){
 const [offset,move]=useState(0),[item,show]=useState<CompanyPolicy>(),[edit,compose]=useState(false),[toggle,confirm]=useState(false);
 const [busy,work]=useState(false),[error,fail]=useState<unknown>(),[note,tell]=useState("");
 const pending=useRef<AbortController|null>(null),intent=useRef({key:"",id:""});
 useEffect(()=>()=>pending.current?.abort(),[]);
 const writable=m.grants.filter(g=>g.capability==="policies:write"&&g.amount_limit_minor==null);
 const company=writable.filter(g=>g.scope_kind==="COMPANY"&&g.scope_id===m.org);
 const p=item?.policy,step=error instanceof ApiProblem&&error.code==="STEP_UP_REQUIRED";
 const rows=useQuery({queryKey:["policies",workspaceId,offset],gcTime:0,enabled:!item&&!edit,retry:false,
  queryFn:({signal})=>call<PolicyPage>("policy-list",{workspaceId,offset},signal)});
 function clear(){fail(undefined);tell("");compose(false);confirm(false);}
 async function run(action:string,body:object){
  if(pending.current)return;
  const ctrl=new AbortController();pending.current=ctrl;
  const key=JSON.stringify([action,body]);
  if(intent.current.key!==key)intent.current={key,id:v7()};
  work(true);fail(undefined);tell("");
  try{
   const data=await call<CompanyPolicy>("policy-"+action,{workspaceId,...body,intent:action==="detail"?undefined:intent.current.id},ctrl.signal);
   if(ctrl.signal.aborted)return;
   clear();show(data);intent.current={key:"",id:""};
  }catch(e){
   if(ctrl.signal.aborted)return;
   fail(e);
   if(e instanceof ApiProblem&&["PERMISSION_DENIED","MEMBERSHIP_REVOKED"].includes(e.code)){compose(false);confirm(false);show(undefined);}
  }finally{pending.current=null;work(false);}
 }
 return <section className="panel stack customer">
  <div className="split"><h2>Approval policies</h2><Button variant="ghost" disabled={busy} onClick={()=>{
   clear();if(edit||toggle)return;if(p){show(undefined);rows.refetch();}else back();
  }}>{edit||toggle?"Cancel changes":p?"All policies":"Back to my authority"}</Button></div>
  {busy&&<p role="status">Checking policy…</p>}
  {edit?<PolicyEditor previous={p} org={m.org} disabled={busy||step} submit={v=>run("save",v)}/>:p?<>
   <h3>{words(p.action)} · Revision {p.version}</h3>
   <p>{p.active?"Active":"Inactive"} · {words(p.risk)} risk · {words(p.scope.kind)} · {p.scope.id}</p>
   <p>Effective {date(p.effective_at)}{p.expires_at?" until "+date(p.expires_at):""}</p>
   {p.threshold_minor!=null&&<div className="supply-amount"><p>Threshold</p><strong>{threshold(p.currency!,p.threshold_minor)}</strong><p>{p.threshold_minor.toLocaleString("en-NG")} minor units</p></div>}
   {p.actor_role_key&&<p>Requester role · {p.actor_role_key}</p>}{p.channel&&<p>Channel · {p.channel}</p>}
   {p.levels.map((l,i)=><div className="customer-row" key={i}><strong>Level {i+1} · {l.capability}</strong><p>{l.count} required {l.require_mfa?"· Recent MFA required":""}</p></div>)}
   <p>Version reference · {p.id}</p>
   {toggle?<form className="stack" onSubmit={e=>{e.preventDefault();run("status",{reference:p.id,version:p.version,active:!p.active});}}>
    <label className="check"><input type="checkbox" required/>I reviewed this version and want to {p.active?"deactivate":"activate"} it for future decisions.</label>
    <Button disabled={busy||step} type="submit">Confirm policy change</Button>
   </form>:<div className="cluster">
    <Button variant="secondary" disabled={busy} onClick={()=>run("detail",{reference:p.id})}>Refresh policy</Button>
    {writable.some(g=>!g.deny)&&Object.hasOwn(policyActions,p.action)&&<Button disabled={busy} onClick={()=>{clear();compose(true);}}>Revise policy</Button>}
    {company.some(g=>!g.deny)&&!company.some(g=>g.deny)&&<Button variant="secondary" disabled={busy} onClick={()=>{clear();confirm(true);}}>{p.active?"Deactivate policy":"Activate policy"}</Button>}
   </div>}
  </>:<>
   <p>Review who must approve high-risk actions, the spending threshold and when each rule takes effect.</p>
   {writable.some(g=>!g.deny)&&<Button disabled={busy} onClick={()=>{clear();compose(true);}}>New policy</Button>}
   {rows.isError?<><Problem value={rows.error}/><Button onClick={()=>rows.refetch()}>Retry</Button></>:!rows.data?<p role="status">Reading policies…</p>:<>
    {!rows.data.items.length&&<p>No visible policies on this page.</p>}
    {rows.data.items.map(({policy:v})=><div key={v.id} className="split customer-row">
     <div><h3>{words(v.action)}</h3><p>{v.active?"Active":"Inactive"} · Revision {v.version} · {words(v.scope.kind)} · {words(v.risk)} risk</p></div>
     <Button variant="secondary" disabled={busy} onClick={()=>run("detail",{reference:v.id})}>View policy</Button></div>)}
    <div className="cluster">{offset>0&&<Button variant="secondary" onClick={()=>move(offset-25)}>Previous policies</Button>}
    {!!rows.data.items.length&&<Button variant="secondary" onClick={()=>move(offset+25)}>Next policies</Button>}</div>
   </>}
  </>}
  <Problem value={error}/>{note&&<p role="status">{note}</p>}
  {step&&<ContactStepUp busy={busy} onConfirm={async(method,code,challenge_id)=>{
    work(true);try{await call("step-up",{method,code,challenge_id});fail(undefined);tell("Security confirmed. Check the policy before submitting again.");}
    catch(e){tell(e instanceof ApiProblem?e.hint:"Confirmation unavailable. Try again.");}finally{work(false);}
  }}/>}
 </section>;
}
